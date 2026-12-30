package server_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"

	"trucker/internal/hub"
	"trucker/internal/protocol"
	"trucker/internal/server"
	"trucker/internal/storetest"
)

func TestWebSocket(t *testing.T) {
	t.Parallel()
	h := hub.NewHub(nil)
	st := storetest.Open(t)
	room := h.CreateRoom(hub.RoomConfig{Name: "Test Room", SB: 10, BB: 20, Stack: 1000, Tempo: "standard", Capacity: 4}, false, false)
	defer room.Stop()

	ctx := context.Background()
	user, err := st.CreateUser(ctx, "Alice", "contraseña")
	if err != nil {
		t.Fatal(err)
	}
	token, err := st.CreateSession(ctx, user.ID)
	if err != nil {
		t.Fatal(err)
	}

	srv := httptest.NewServer(http.HandlerFunc(server.NewWSServer(h, st).WSHandler))
	defer srv.Close()
	dial := func(room, token string) (*websocket.Conn, *http.Response, error) {
		return websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(srv.URL, "http")+"/ws?room="+room, http.Header{"Cookie": {"session=" + token}})
	}

	if _, resp, err := dial("nope", token); err == nil || resp.StatusCode != 404 {
		t.Errorf("a missing room: %v", err)
	}

	conn, _, err := dial(room.ID, "wrong")
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	conn.SetReadDeadline(time.Now().Add(2 * time.Second))
	_, _, err = conn.ReadMessage()
	if closed := (*websocket.CloseError)(nil); !errors.As(err, &closed) || closed.Code != 4401 {
		t.Errorf("a wrong token got %v, want close code 4401", err)
	}

	conn, _, err = dial(room.ID, token)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	conn.SetReadDeadline(time.Now().Add(2 * time.Second))
	// The name in the message is a lie. The account name must win.
	conn.WriteMessage(websocket.TextMessage, []byte(`{"action":"sit","payload":{"seat":1,"player_name":"Bob"}}`))
	for {
		var msg protocol.EnvelopeStateUpdate
		_, raw, err := conn.ReadMessage()
		if err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(raw, &msg); err != nil || msg.Type != "STATE_UPDATE" {
			t.Fatalf("got %s", raw)
		}
		if seat := msg.Payload.Seats[1]; seat.Occupied {
			if seat.Name != "Alice" || !msg.Payload.YourSeat.Is(1) {
				t.Errorf("seated as %q in %+v", seat.Name, msg.Payload.YourSeat)
			}
			return
		}
	}
}
