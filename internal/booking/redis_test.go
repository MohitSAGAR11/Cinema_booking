package booking

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"sync/atomic"
	"testing"

	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
)

// testRedis connects to REDIS_ADDR (same default as cmd/main.go) and skips the
// test when nothing answers.
func testRedis(tb testing.TB) *redis.Client {
	tb.Helper()

	addr := os.Getenv("REDIS_ADDR")
	if addr == "" {
		addr = "127.0.0.1:6379"
	}
	rdb := redis.NewClient(&redis.Options{Addr: addr})
	tb.Cleanup(func() { rdb.Close() })
	if err := rdb.Ping(context.Background()).Err(); err != nil {
		tb.Skipf("redis not reachable at %s: %v", addr, err)
	}

	return rdb
}

// testMovie is a screening with a unique id whose keys are removed afterwards.
// Confirmed seats have no TTL, so they would otherwise stay in Redis.
func testMovie(tb testing.TB, rdb *redis.Client, rows, seatsPerRow int) Movie {
	tb.Helper()

	m := Movie{ID: "test-" + uuid.New().String(), Rows: rows, SeatsPerRow: seatsPerRow}
	tb.Cleanup(func() {
		ctx := context.Background()
		iter := rdb.Scan(ctx, 0, seatKey(m.ID, "*"), 1000).Iterator()
		for iter.Next(ctx) {
			if val, err := rdb.Get(ctx, iter.Val()).Result(); err == nil {
				if b, err := parseSession(val); err == nil {
					rdb.Del(ctx, sessionKey(b.ID))
				}
			}
			rdb.Del(ctx, iter.Val())
		}
		if err := iter.Err(); err != nil {
			tb.Errorf("clean up %s: %v", m.ID, err)
		}
	})

	return m
}

// commandCounter counts the commands a client sends.
type commandCounter struct{ n atomic.Int64 }

func (c *commandCounter) DialHook(next redis.DialHook) redis.DialHook { return next }

func (c *commandCounter) ProcessHook(next redis.ProcessHook) redis.ProcessHook {
	return func(ctx context.Context, cmd redis.Cmder) error {
		c.n.Add(1)
		return next(ctx, cmd)
	}
}

func (c *commandCounter) ProcessPipelineHook(next redis.ProcessPipelineHook) redis.ProcessPipelineHook {
	return func(ctx context.Context, cmds []redis.Cmder) error {
		c.n.Add(int64(len(cmds)))
		return next(ctx, cmds)
	}
}

// getSeats calls the seat map endpoint for one movie.
func getSeats(store SessionStore, m Movie) *httptest.ResponseRecorder {
	h := NewHandler(NewService(store))
	h.movies = []Movie{m}
	mux := http.NewServeMux()
	h.Routes(mux)

	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/movies/"+m.ID+"/seats", nil))

	return rec
}

func TestListSeats_RedisDownAnswers500(t *testing.T) {
	// nothing listens on port 1
	rdb := redis.NewClient(&redis.Options{Addr: "127.0.0.1:1", MaxRetries: -1})
	defer rdb.Close()

	rec := getSeats(NewRedisStore(rdb), defaultMovies[0])

	if rec.Code != http.StatusInternalServerError {
		t.Errorf("status = %d, body %s; want 500", rec.Code, rec.Body)
	}
}

func TestListSeats_SendsOneRedisCommand(t *testing.T) {
	rdb := testRedis(t)
	movie := testMovie(t, rdb, 5, 8)
	store := NewRedisStore(rdb)
	for _, seat := range []string{"A1", "C4", "E8"} {
		if _, err := store.Hold(Booking{MovieID: movie.ID, SeatID: seat, UserID: "u"}); err != nil {
			t.Fatalf("hold %s: %v", seat, err)
		}
	}
	counter := &commandCounter{}
	rdb.AddHook(counter)

	rec := getSeats(store, movie)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body %s", rec.Code, rec.Body)
	}
	if got := counter.n.Load(); got != 1 {
		t.Errorf("redis commands = %d, want 1", got)
	}
}
