package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"trucker/internal/game"
)

// Room is what the database knows about a room besides its events.
type Room struct {
	ID            string
	Name          string
	Tempo         string
	BotAggression float64
}

// roomLife is how long an idle room can still come back after a restart.
const roomLife = 24 * time.Hour

// errLost means that another server runs the room now.
var errLost = errors.New("another server has the room")

// ClaimRooms takes over the open rooms. During a deploy the old server still
// runs: from here on its writes fail, and it drops those rooms.
func (s *Store) ClaimRooms(ctx context.Context) ([]Room, error) {
	if _, err := s.pool.Exec(ctx, `UPDATE rooms SET closed_at = now() WHERE closed_at IS NULL AND updated_at < $1`,
		time.Now().Add(-roomLife)); err != nil {
		return nil, err
	}
	rows, err := s.pool.Query(ctx,
		`UPDATE rooms SET owner = $1 WHERE closed_at IS NULL RETURNING id, name, tempo, bot_aggression`, s.owner)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[Room])
}

// Events returns the log of a room.
func (s *Store) Events(ctx context.Context, roomID string) ([]game.Event, error) {
	rows, err := s.pool.Query(ctx, `SELECT kind, payload FROM room_events WHERE room_id = $1 ORDER BY seq`, roomID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (e game.Event, err error) {
		var kind string
		var payload []byte
		if err = row.Scan(&kind, &payload); err != nil {
			return e, err
		}
		if err = json.Unmarshal(payload, &e); err != nil {
			return e, err
		}
		e.Kind, err = game.ParseEventKind(kind)
		return e, err
	})
}

// RoomLog writes one room to the database, in order and in the background, so
// play does not wait for the network. Only the room goroutine may use it. All
// methods do nothing on a nil log, which is a room that is not saved.
type RoomLog struct {
	store *Store
	id    string
	seq   int // events so far
	ops   chan func(context.Context) error
}

// NewRoom saves a new room and returns its log. onLost runs, on another
// goroutine, if the room can no longer be saved here.
func (s *Store) NewRoom(room Room, onLost func()) *RoomLog {
	l := s.OpenLog(room.ID, 0, onLost)
	l.ops <- func(ctx context.Context) error {
		_, err := s.pool.Exec(ctx,
			`INSERT INTO rooms (id, name, tempo, bot_aggression, owner) VALUES ($1, $2, $3, $4, $5) ON CONFLICT DO NOTHING`,
			room.ID, room.Name, room.Tempo, room.BotAggression, s.owner)
		return err
	}
	return l
}

// OpenLog continues the log of a claimed room that has seq events.
func (s *Store) OpenLog(roomID string, seq int, onLost func()) *RoomLog {
	// A full queue stops the room until the database is back.
	l := &RoomLog{store: s, id: roomID, seq: seq, ops: make(chan func(context.Context) error, 1024)}
	s.logs.Go(func() { l.run(onLost) })
	return l
}

// Append adds events to the log. All of them are saved, or none.
func (l *RoomLog) Append(events []game.Event) {
	if l == nil || len(events) == 0 {
		return
	}
	kinds := make([]string, len(events))
	payloads := make([]string, len(events))
	for i, e := range events {
		b, err := json.Marshal(e)
		if err != nil {
			panic(fmt.Errorf("event %v does not encode: %w", e.Kind, err))
		}
		kinds[i], payloads[i] = e.Kind.String(), string(b)
	}
	first, now := l.seq+1, time.Now()
	l.seq += len(events)

	l.ops <- func(ctx context.Context) error {
		// The update locks the row, so a claim comes fully before or fully after.
		// A conflict means that a retry follows a write that did get through.
		var owned int
		err := l.store.pool.QueryRow(ctx, `
			WITH own AS (
				UPDATE rooms SET updated_at = now() WHERE id = $1 AND owner = $2 RETURNING id
			), ins AS (
				INSERT INTO room_events (room_id, seq, kind, payload, created_at)
				SELECT own.id, $3::int + e.n - 1, e.kind, e.payload::jsonb, $6
				FROM own, unnest($4::text[], $5::text[]) WITH ORDINALITY AS e (kind, payload, n)
				ON CONFLICT DO NOTHING
			)
			SELECT count(*) FROM own`,
			l.id, l.store.owner, first, kinds, payloads, now).Scan(&owned)
		if err == nil && owned == 0 {
			return errLost
		}
		return err
	}
}

// Rename saves the settings that are not part of the match.
func (l *RoomLog) Rename(name, tempo string) {
	if l == nil {
		return
	}
	l.ops <- func(ctx context.Context) error {
		_, err := l.store.pool.Exec(ctx, `UPDATE rooms SET name = $3, tempo = $4 WHERE id = $1 AND owner = $2`,
			l.id, l.store.owner, name, tempo)
		return err
	}
}

// End is the last call on a log. A closed room does not come back after a restart.
func (l *RoomLog) End(closeRoom bool) {
	if l == nil {
		return
	}
	if closeRoom {
		l.ops <- func(ctx context.Context) error {
			_, err := l.store.pool.Exec(ctx, `UPDATE rooms SET closed_at = now() WHERE id = $1 AND owner = $2`, l.id, l.store.owner)
			return err
		}
	}
	close(l.ops)
}

func (l *RoomLog) run(onLost func()) {
	lost := false
	for op := range l.ops {
		if lost {
			continue // keep emptying the queue, so the room never waits
		}
		if err := l.retry(op); err != nil {
			slog.Error("room is no longer saved", "room", l.id, "error", err)
			lost = true
			onLost()
		}
	}
}

// retry repeats op while the database is out of reach.
func (l *RoomLog) retry(op func(context.Context) error) error {
	for wait := time.Second; ; wait = min(wait*2, 30*time.Second) {
		ctx, cancel := context.WithTimeout(l.store.ctx, 10*time.Second)
		err := op(ctx)
		cancel()
		if err == nil || errors.Is(err, errLost) || l.store.ctx.Err() != nil {
			return err
		}
		// Bad data or a broken constraint: the same write fails every time.
		if pgErr := (*pgconn.PgError)(nil); errors.As(err, &pgErr) && (pgErr.Code[:2] == "22" || pgErr.Code[:2] == "23") {
			return err
		}
		slog.Warn("saving a room failed, will retry", "room", l.id, "error", err)
		select {
		case <-time.After(wait):
		case <-l.store.ctx.Done():
			return err
		}
	}
}
