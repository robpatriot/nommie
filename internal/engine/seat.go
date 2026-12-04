package engine

// Seats is the number of players in a game.
const Seats = 4

// Seat is a position at the table, from 0 to 3. Seats are numbered clockwise,
// so play passes from each seat to the next higher one and from 3 back to 0.
type Seat uint8

// Valid reports whether s is one of the four seats.
func (s Seat) Valid() bool {
	return s < Seats
}

// Next returns the seat to the left of s: the next to act in clockwise order.
func (s Seat) Next() Seat {
	return (s + 1) % Seats
}
