package server

import (
	"log"
	"net/http"

	"github.com/gorilla/websocket"

	"trucker/internal/hub"
)

var upgrader = websocket.Upgrader{
	ReadBufferSize:  1024,
	WriteBufferSize: 1024,
	CheckOrigin: func(r *http.Request) bool {
		return true // configure properly for production
	},
}

type WSServer struct {
	Hub      *hub.Hub
	Sessions *SessionStore
}

func NewWSServer(h *hub.Hub, s *SessionStore) *WSServer {
	return &WSServer{Hub: h, Sessions: s}
}

func (s *WSServer) Upgrade(w http.ResponseWriter, r *http.Request, roomID string) {
	// Extract session from cookie.
	session, err := SessionFromCookie(r, s.Sessions)
	if err != nil {
		// Fallback to query param if needed (e.g. for testing)
		token := r.URL.Query().Get("token")
		if token != "" {
			if data, ok := s.Sessions.GetSession(token); ok {
				session = data
				err = nil
			}
		}
	}

	if err != nil {
		http.Error(w, "invalid session", http.StatusUnauthorized)
		return
	}

	playerID := session.PlayerID

	conn, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		log.Printf("WS upgrade failed: %v", err)
		return
	}

	if err := s.Hub.JoinRoom(roomID, playerID, conn); err != nil {
		conn.Close()
		log.Printf("JoinRoom failed for player %s room %s: %v", playerID, roomID, err)
	}
}

// WSHandler is the http.HandlerFunc for the WS endpoint.
func (s *WSServer) WSHandler(w http.ResponseWriter, r *http.Request) {
	roomID := r.URL.Query().Get("room")
	if roomID == "" || roomID == "undefined" {
		http.Error(w, "missing or invalid room param", http.StatusBadRequest)
		return
	}
	s.Upgrade(w, r, roomID)
}
