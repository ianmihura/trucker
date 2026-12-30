package store_test

import (
	"context"
	"reflect"
	"sync"
	"testing"
	"time"

	"trucker/internal/game"
	"trucker/internal/store"
	"trucker/internal/storetest"
)

func TestMigrateTwiceAtOnce(t *testing.T) {
	t.Parallel()
	url := storetest.URL(t)
	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() {
			s, err := store.Open(context.Background(), url)
			if err != nil {
				t.Error(err)
				return
			}
			s.Close(context.Background())
		})
	}
	wg.Wait()
}

func events(kinds ...game.EventKind) []game.Event {
	out := make([]game.Event, len(kinds))
	for i, k := range kinds {
		out[i] = game.Event{Kind: k, Seat: game.At(game.Seat(i)), Winners: game.Seats{0, 2}}
	}
	return out
}

func TestRoomLogKeepsOrder(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	url := storetest.URL(t)
	a := storetest.OpenURL(t, url)
	log := a.NewRoom(store.Room{ID: "r1", Name: "Mesa", Tempo: "slow", BotAggression: 0.6}, func() { t.Error("lost") })
	var want []game.Event
	for range 20 {
		batch := events(game.EvRaised, game.EvCalled, game.EvHandWon)
		want = append(want, batch...)
		log.Append(batch)
	}
	log.Rename("Otra", "fast")
	log.End(false)
	a.Close(ctx) // waits for the queue

	b := storetest.OpenURL(t, url)
	rooms, err := b.ClaimRooms(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if want := []store.Room{{ID: "r1", Name: "Otra", Tempo: "fast", BotAggression: 0.6}}; !reflect.DeepEqual(rooms, want) {
		t.Errorf("rooms %+v, want %+v", rooms, want)
	}
	got, err := b.Events(ctx, "r1")
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %d events, want %d: %+v", len(got), len(want), got)
	}
}

// In a deploy the new server takes the rooms while the old one still runs.
func TestClaimStopsTheOldServer(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	url := storetest.URL(t)
	old, fresh := storetest.OpenURL(t, url), storetest.OpenURL(t, url)

	lost := make(chan struct{})
	log := old.NewRoom(store.Room{ID: "r1"}, func() { close(lost) })
	log.Append(events(game.EvChecked))
	waitForEvents(t, old, "r1", 1)

	if rooms, err := fresh.ClaimRooms(ctx); err != nil || len(rooms) != 1 {
		t.Fatalf("claimed %v, %v", rooms, err)
	}
	log.Append(events(game.EvFolded))
	select {
	case <-lost:
	case <-time.After(5 * time.Second):
		t.Fatal("the old server does not know that it lost the room")
	}
	log.Append(events(game.EvFolded))
	log.End(true) // must not close the room of the new server

	next := fresh.OpenLog("r1", 1, func() { t.Error("the new server lost the room") })
	next.Append(events(game.EvCalled))
	next.End(false)
	got := waitForEvents(t, fresh, "r1", 2)
	if got[1].Kind != game.EvCalled {
		t.Errorf("event 2 is %v", got[1].Kind)
	}
	if rooms, err := fresh.ClaimRooms(ctx); err != nil || len(rooms) != 1 {
		t.Errorf("the room is gone: %v, %v", rooms, err)
	}
}

func TestOldAndClosedRoomsStayClosed(t *testing.T) {
	t.Parallel()
	url := storetest.URL(t)
	s := storetest.OpenURL(t, url)
	for _, id := range []string{"open", "idle", "closed"} {
		log := s.NewRoom(store.Room{ID: id}, func() { t.Error("lost") })
		log.Append(events(game.EvChecked))
		log.End(id == "closed")
	}
	s.Close(context.Background())
	storetest.Exec(t, url, `UPDATE rooms SET updated_at = now() - interval '25 hours' WHERE id = 'idle'`)

	rooms, err := storetest.OpenURL(t, url).ClaimRooms(context.Background())
	if err != nil || len(rooms) != 1 || rooms[0].ID != "open" {
		t.Errorf("claimed %+v, %v", rooms, err)
	}
}

func waitForEvents(t *testing.T, s *store.Store, room string, n int) []game.Event {
	t.Helper()
	for range 100 {
		got, err := s.Events(context.Background(), room)
		if err != nil {
			t.Fatal(err)
		}
		if len(got) >= n {
			return got
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("room %s never had %d events", room, n)
	return nil
}
