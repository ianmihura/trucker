package hub

import (
	"log"
	"time"

	"github.com/gorilla/websocket"
)

const (
	writeWait      = 10 * time.Second
	pongWait       = 60 * time.Second
	pingInterval   = (pongWait * 9) / 10
	maxMessageSize = 512
)

type PlayerAgent struct {
	PlayerID string
	RoomID   string // set during WS upgrade
	Conn     *websocket.Conn
	Send     chan []byte
}

func NewAgent(playerID string, conn *websocket.Conn) *PlayerAgent {
	return &PlayerAgent{
		PlayerID: playerID,
		Conn:     conn,
		Send:     make(chan []byte, 16),
	}
}

func (a *PlayerAgent) ReadPump(room *Room) {
	defer func() {
		room.RemoveAgent(a.PlayerID)
		a.Conn.Close()
	}()

	a.Conn.SetReadLimit(maxMessageSize)
	a.Conn.SetReadDeadline(time.Now().Add(pongWait))
	a.Conn.SetPongHandler(func(string) error {
		a.Conn.SetReadDeadline(time.Now().Add(pongWait))
		return nil
	})

	for {
		_, msg, err := a.Conn.ReadMessage()
		if err != nil {
			if websocket.IsUnexpectedCloseError(err, websocket.CloseGoingAway) {
				log.Printf("WS read error for %s: %v", a.PlayerID, err)
			}
			break
		}
		room.Inbox <- InboundMessage{Kind: MsgPlayerAction, PlayerID: a.PlayerID, Payload: msg}
	}
}

func (a *PlayerAgent) WritePump() {
	ticker := time.NewTicker(pingInterval)
	defer func() {
		ticker.Stop()
		a.Conn.Close()
	}()

	for {
		select {
		case msg, ok := <-a.Send:
			a.Conn.SetWriteDeadline(time.Now().Add(writeWait))
			if !ok {
				a.Conn.WriteMessage(websocket.CloseMessage, []byte{})
				return
			}
			if err := a.Conn.WriteMessage(websocket.TextMessage, msg); err != nil {
				return
			}
		case <-ticker.C:
			a.Conn.SetWriteDeadline(time.Now().Add(writeWait))
			if err := a.Conn.WriteMessage(websocket.PingMessage, nil); err != nil {
				return
			}
		}
	}
}
