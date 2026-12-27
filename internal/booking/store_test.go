package booking

import (
	"slices"
	"testing"
	"time"
)

func seatsOf(bookings []Booking) []string {
	ids := make([]string, len(bookings))
	for i, b := range bookings {
		ids[i] = b.SeatID + " " + b.Status
	}

	return ids
}

// holdAndConfirm confirms B2 first and then holds A1, in one screening.
func holdAndConfirm(t *testing.T, store SessionStore, movieID string) {
	t.Helper()

	b2, err := store.Hold(Booking{MovieID: movieID, SeatID: "B2", UserID: "u"})
	if err != nil {
		t.Fatalf("hold B2: %v", err)
	}
	if _, err := store.Confirm(b2.ID, "u"); err != nil {
		t.Fatalf("confirm B2: %v", err)
	}
	if _, err := store.Hold(Booking{MovieID: movieID, SeatID: "A1", UserID: "u"}); err != nil {
		t.Fatalf("hold A1: %v", err)
	}
}

func TestListBookings_HeldAndConfirmedInSeatOrder(t *testing.T) {
	want := []string{"A1 " + StatusHeld, "B2 " + StatusConfirmed}
	stores := map[string]func(t *testing.T) (SessionStore, Movie){
		"concurrent": func(t *testing.T) (SessionStore, Movie) {
			return NewConcurrentStore(), Movie{ID: "m", Rows: 2, SeatsPerRow: 2}
		},
		"redis": func(t *testing.T) (SessionStore, Movie) {
			rdb := testRedis(t)
			return NewRedisStore(rdb), testMovie(t, rdb, 2, 2)
		},
	}

	for name, setup := range stores {
		t.Run(name, func(t *testing.T) {
			store, movie := setup(t)
			holdAndConfirm(t, store, movie.ID)

			got, err := store.ListBookings(movie)

			if err != nil || !slices.Equal(seatsOf(got), want) {
				t.Errorf("ListBookings = %v, %v; want %v", seatsOf(got), err, want)
			}
		})
	}
}

func TestListBookings_EmptyIsNotNil(t *testing.T) {
	rdb := testRedis(t)
	type lister interface {
		ListBookings(Movie) ([]Booking, error)
	}
	stores := map[string]lister{
		"concurrent": NewConcurrentStore(),
		"memory":     NewMemoryStore(),
		"redis":      NewRedisStore(rdb),
	}
	movies := map[string]Movie{
		"no bookings": testMovie(t, rdb, 2, 2),
		"no seats":    testMovie(t, rdb, 0, 0),
	}

	for storeName, store := range stores {
		for movieName, movie := range movies {
			got, err := store.ListBookings(movie)
			if err != nil || got == nil || len(got) != 0 {
				t.Errorf("%s, %s: got %#v, %v; want empty", storeName, movieName, got, err)
			}
		}
	}
}

func TestListBookings_SkipsExpiredHold(t *testing.T) {
	store := NewConcurrentStore()
	movie := Movie{ID: "m", Rows: 1, SeatsPerRow: 1}
	store.bookings[seatKey("m", "A1")] = Booking{
		MovieID: "m", SeatID: "A1", Status: StatusHeld, ExpiresAt: time.Now().Add(-time.Second),
	}

	got, err := store.ListBookings(movie)

	if err != nil || len(got) != 0 {
		t.Errorf("got %v, %v; want the expired hold left out", got, err)
	}
}

func TestSeatIDs_AllPassValidSeat(t *testing.T) {
	for _, m := range defaultMovies {
		ids := seatIDs(m)
		if len(ids) != m.Rows*m.SeatsPerRow {
			t.Errorf("%s: %d seats, want %d", m.ID, len(ids), m.Rows*m.SeatsPerRow)
		}
		for _, id := range ids {
			if !validSeat(m, id) {
				t.Errorf("%s: validSeat rejects %s", m.ID, id)
			}
		}
	}
}

func TestValidSeat_OnlyExactIDs(t *testing.T) {
	m := Movie{Rows: 2, SeatsPerRow: 10}
	cases := map[string]bool{
		"A1": true, "A10": true, "B10": true,
		"A01": false, "A+1": false, "A1 ": false, "A010": false,
		"A-1": false, "A0": false, "A11": false, "C1": false, "a1": false,
	}

	for id, want := range cases {
		if got := validSeat(m, id); got != want {
			t.Errorf("validSeat(%q) = %v, want %v", id, got, want)
		}
	}
}
