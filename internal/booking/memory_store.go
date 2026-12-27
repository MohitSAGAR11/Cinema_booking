package booking

type MemoryStore struct {
	// seat key --> booking
	bookings map[string]Booking // map[seat key] ==> "seat:dune:A2" --> booking 01
}

func NewMemoryStore() *MemoryStore {
	return &MemoryStore{
		bookings: map[string]Booking{},
	}
}

func (s *MemoryStore) Book(b Booking) error {
	// seat taken -- error if not do the booking
	if _, exists := s.bookings[seatKey(b.MovieID, b.SeatID)]; exists {
		return ErrSeatAlreadybooked
	}

	s.bookings[seatKey(b.MovieID, b.SeatID)] = b
	return nil
}

func (s *MemoryStore) ListBookings(m Movie) ([]Booking, error) {
	result := []Booking{}
	for _, id := range seatIDs(m) {
		if b, ok := s.bookings[seatKey(m.ID, id)]; ok {
			result = append(result, b)
		}
	}
	return result, nil
}
