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

// Agent is the uniform interface the room uses to deliver snapshots.
type Agent interface {
	PlayerID() string
	Send(payload []byte)
	Close()
}

type PlayerAgent struct {
	playerID string
	name     string
	RoomID   string
	Conn     *websocket.Conn
	outbound chan []byte
}

func NewAgent(playerID, name string, conn *websocket.Conn) *PlayerAgent {
	return &PlayerAgent{
		playerID: playerID,
		name:     name,
		Conn:     conn,
		outbound: make(chan []byte, 16),
	}
}

func (a *PlayerAgent) PlayerID() string { return a.playerID }

func (a *PlayerAgent) Send(payload []byte) {
	select {
	case a.outbound <- payload:
	default:
	}
}

func (a *PlayerAgent) Close() { close(a.outbound) }

func (a *PlayerAgent) ReadPump(room *Room) {
	defer func() {
		room.RemoveAgent(a)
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
				log.Printf("WS read error for %s: %v", a.playerID, err)
			}
			break
		}
		select {
		case room.Inbox <- InboundMessage{Kind: MsgPlayerAction, PlayerID: a.playerID, PlayerName: a.name, Payload: msg}:
		case <-room.Done:
			return
		}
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
		case msg, ok := <-a.outbound:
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
