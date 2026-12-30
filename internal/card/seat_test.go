package card

import (
	"encoding/json"
	"testing"
)

func TestOptSeatJSON(t *testing.T) {
	for seat, want := range map[OptSeat]string{NoSeat: "255", At(0): "0", At(9): "9"} {
		b, err := json.Marshal(seat)
		if err != nil || string(b) != want {
			t.Errorf("%+v encodes as %s, want %s (%v)", seat, b, want, err)
		}
		got := At(3)
		if err := json.Unmarshal(b, &got); err != nil || got != seat {
			t.Errorf("%s decodes as %+v, want %+v (%v)", b, got, seat, err)
		}
	}
}
