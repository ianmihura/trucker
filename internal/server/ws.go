package server

import (
	"errors"
	"log"
	"net/http"
	"time"

	"github.com/gorilla/websocket"

	"trucker/internal/hub"
	"trucker/internal/store"
)

var upgrader = websocket.Upgrader{
	ReadBufferSize:  1024,
	WriteBufferSize: 1024,
	CheckOrigin: func(r *http.Request) bool {
		return true // configure properly for production
	},
}

// closeNoSession tells the client to log in again instead of reconnecting.
const closeNoSession = 4401

type WSServer struct {
	Hub   *hub.Hub
	Store *store.Store
}

func NewWSServer(h *hub.Hub, s *store.Store) *WSServer {
	return &WSServer{Hub: h, Store: s}
}

// WSHandler is the http.HandlerFunc for the WS endpoint.
func (s *WSServer) WSHandler(w http.ResponseWriter, r *http.Request) {
	roomID := r.URL.Query().Get("room")
	if _, ok := s.Hub.RoomSummary(roomID); !ok {
		http.Error(w, "room not found", http.StatusNotFound)
		return
	}
	user, err := userFromCookie(r, s.Store)
	if err != nil && !errors.Is(err, store.ErrNoSession) {
		http.Error(w, "database error", http.StatusServiceUnavailable)
		return
	}

	conn, upgradeErr := upgrader.Upgrade(w, r, nil)
	if upgradeErr != nil {
		log.Printf("WS upgrade failed: %v", upgradeErr)
		return
	}
	if err != nil {
		conn.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(closeNoSession, "no session"), time.Now().Add(time.Second))
		conn.Close()
		return
	}
	if err := s.Hub.JoinRoom(roomID, user.ID, user.Username, conn); err != nil {
		conn.Close()
		log.Printf("JoinRoom failed for player %s room %s: %v", user.ID, roomID, err)
	}
}
