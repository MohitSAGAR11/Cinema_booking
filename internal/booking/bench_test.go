package booking

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
)

// scanSeats is how the seat map used to be read, kept as the benchmark baseline:
// SCAN the keyspace for the movie's seats, then one GET per match.
func scanSeats(ctx context.Context, rdb *redis.Client, m Movie) ([]Booking, error) {
	sessions := []Booking{}
	iter := rdb.Scan(ctx, 0, seatKey(m.ID, "*"), 0).Iterator()
	for iter.Next(ctx) {
		val, err := rdb.Get(ctx, iter.Val()).Result()
		if err != nil {
			return nil, err
		}
		session, err := parseSession(val)
		if err != nil {
			return nil, err
		}
		sessions = append(sessions, session)
	}

	return sessions, iter.Err()
}

// seedScreenings holds every other seat in n screenings, alternating between
// the two built-in screen sizes, with the seat and session key a hold writes.
// It returns the first screening. The data is synthetic.
func seedScreenings(b *testing.B, rdb *redis.Client, n int) Movie {
	b.Helper()

	ctx := context.Background()
	run := uuid.New().String()
	var first Movie
	var keys []string
	pipe := rdb.Pipeline()

	for i := range n {
		m := defaultMovies[i%len(defaultMovies)]
		m.ID = fmt.Sprintf("bench-%s-%d", run, i)
		if i == 0 {
			first = m
		}
		for j, seat := range seatIDs(m) {
			if j%2 != 0 {
				continue
			}
			held := Booking{ID: uuid.New().String(), MovieID: m.ID, SeatID: seat, UserID: "bench", Status: StatusHeld}
			val, err := json.Marshal(held)
			if err != nil {
				b.Fatal(err)
			}
			key := seatKey(m.ID, seat)
			// the TTL removes the keys even if the run is killed
			pipe.Set(ctx, key, val, 10*time.Minute)
			pipe.Set(ctx, sessionKey(held.ID), key, 10*time.Minute)
			keys = append(keys, key, sessionKey(held.ID))
		}
	}

	b.Cleanup(func() {
		for chunk := range slices.Chunk(keys, 1000) {
			if err := rdb.Del(ctx, chunk...).Err(); err != nil {
				b.Errorf("clean up: %v", err)
			}
		}
	})
	if _, err := pipe.Exec(ctx); err != nil {
		b.Fatalf("seed: %v", err)
	}

	return first
}

func sortBySeat(bookings []Booking) []Booking {
	slices.SortFunc(bookings, func(a, b Booking) int { return strings.Compare(a.SeatID, b.SeatID) })
	return bookings
}

func benchmarkView(b *testing.B, counter *commandCounter, view func() ([]Booking, error)) {
	counter.n.Store(0)
	views := 0
	for b.Loop() {
		if _, err := view(); err != nil {
			b.Fatal(err)
		}
		views++
	}
	b.ReportMetric(float64(counter.n.Load())/float64(views), "redis-calls/view")
}

// BenchmarkSeatMap reads one screening's seat map while Redis holds more and
// more screenings.
func BenchmarkSeatMap(b *testing.B) {
	rdb := testRedis(b)
	counter := &commandCounter{}
	rdb.AddHook(counter)
	ctx := context.Background()

	for _, screenings := range []int{2, 50, 500} {
		b.Run(fmt.Sprintf("screenings=%d", screenings), func(b *testing.B) {
			movie := seedScreenings(b, rdb, screenings)
			oldWay := func() ([]Booking, error) { return scanSeats(ctx, rdb, movie) }
			newWay := func() ([]Booking, error) { return NewRedisStore(rdb).ListBookings(movie) }

			before, err := oldWay()
			if err != nil {
				b.Fatal(err)
			}
			after, err := newWay()
			if err != nil {
				b.Fatal(err)
			}
			if len(before) == 0 || !slices.Equal(sortBySeat(before), sortBySeat(after)) {
				b.Fatalf("answers differ: %d seats by scan, %d by MGET", len(before), len(after))
			}

			b.Run("scan", func(b *testing.B) { benchmarkView(b, counter, oldWay) })
			b.Run("mget", func(b *testing.B) { benchmarkView(b, counter, newWay) })
		})
	}
}
