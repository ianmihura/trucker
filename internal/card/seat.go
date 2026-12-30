package card

import "encoding/json"

// Seat is the index of a chair at the table.
type Seat uint8

// OptSeat is a seat that may be missing. The zero value is no seat.
type OptSeat struct {
	Seat Seat
	OK   bool
}

// NoSeat is the missing seat.
var NoSeat = OptSeat{}

// At returns s as a seat that is there.
func At(s Seat) OptSeat { return OptSeat{Seat: s, OK: true} }

// Is reports whether o is the seat s.
func (o OptSeat) Is(s Seat) bool { return o == At(s) }

// noSeatJSON stands for no seat in the event log and in client messages.
const noSeatJSON = 255

func (o OptSeat) MarshalJSON() ([]byte, error) {
	if !o.OK {
		return json.Marshal(noSeatJSON)
	}
	return json.Marshal(uint8(o.Seat))
}

func (o *OptSeat) UnmarshalJSON(b []byte) error {
	var n uint8
	if err := json.Unmarshal(b, &n); err != nil {
		return err
	}
	*o = NoSeat
	if n != noSeatJSON {
		*o = At(Seat(n))
	}
	return nil
}
