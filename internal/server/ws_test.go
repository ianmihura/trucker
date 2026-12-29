package server_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"

	"trucker/internal/hub"
	"trucker/internal/server"
)

func TestWSSmokeTest(t *testing.T) {
	h := hub.NewHub()
	ss := server.NewSessionStore()
	ws := server.NewWSServer(h, ss)

	room := h.CreateRoom(hub.RoomConfig{Name: "Test Room", SB: 10, BB: 20, Stack: 1000, Tempo: "standard", Capacity: 4}, false, false)

	token := ss.CreateSession("p1", "Alice")

	srv := httptest.NewServer(http.HandlerFunc(ws.WSHandler))
	defer srv.Close()

	url := "ws" + strings.TrimPrefix(srv.URL, "http") + "/ws?room=" + room.ID + "&token=" + token
	conn, _, err := websocket.DefaultDialer.Dial(url, nil)
	if err != nil {
		t.Fatalf("WS connect failed: %v", err)
	}
	defer conn.Close()

	conn.SetReadDeadline(time.Now().Add(2 * time.Second))
	_, msg, err := conn.ReadMessage()
	if err != nil {
		t.Fatalf("no message received: %v", err)
	}

	var payload map[string]interface{}
	if err := json.Unmarshal(msg, &payload); err != nil {
		t.Fatalf("invalid JSON: %v\n%s", err, msg)
	}
	if payload["type"] != "STATE_UPDATE" {
		t.Errorf("want STATE_UPDATE, got %v", payload["type"])
	}
}
