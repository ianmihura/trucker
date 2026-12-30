package bot

import (
	"encoding/json"
	"math/rand/v2"
	"slices"
	"testing"
	"time"

	"trucker/internal/game"
	"trucker/internal/protocol"
)

// All brains play full matches with a muestra. The match must accept every
// action, and no snapshot may show the muestra before the reveal.
func TestBrainsPlayWithMuestra(t *testing.T) {
	brains := []Brain{SharpBrain{}, TightBrain{}, BlufferBrain{}, AggressiveBrain{}}
	carried := 0
	for seed := range uint64(15) {
		players := make([]*game.PlayerState, len(brains))
		bots := make([]*Bot, len(brains))
		var sent []byte
		for i, b := range brains {
			id := string(rune('a' + i))
			players[i] = &game.PlayerState{ID: id, Seat: game.Seat(i), Chips: 1000}
			bots[i] = NewBot(id, 0, b, func(raw []byte) { sent = raw }, nil, nil, 0)
			bots[i].seat = game.At(game.Seat(i))
		}
		m := game.NewMatch(players, 10, 20, 1000, true, rand.New(rand.NewPCG(seed, 1)))

		for hand := range 30 {
			if m.StateID == game.StateEnd {
				break
			}
			m.StartHand()
			for step := 0; m.Stage != game.Settled; step++ {
				if step > 500 {
					t.Fatalf("seed %d: hand does not end in %v/%v", seed, m.StateID, m.Stage)
				}
				if m.EnvidoPhase() == game.EnvidoCarried {
					carried++
				}
				if m.StateID == game.StateEnvidoReveal {
					m.Deadline = time.Now().Add(-time.Second)
					m.TickEnvidoReveal()
					continue
				}
				seat := m.ActorSeat.Seat
				raw, err := protocol.Project(m, m.ActorSeat, nil)
				if err != nil {
					t.Fatal(err)
				}
				var env protocol.EnvelopeStateUpdate
				json.Unmarshal(raw, &env)
				if !env.Payload.WithMuestra || (env.Payload.Muestra == nil) != (m.Stage == game.PreFlop) {
					t.Fatalf("seed %d: muestra %v at %v", seed, env.Payload.Muestra, m.Stage)
				}

				sent = nil
				bots[seat].handleMsg(raw)
				// Brains never open envido before the muestra, so do it for them.
				if m.Stage == game.PreFlop && hand%2 == 0 && slices.ContainsFunc(env.Payload.ValidActions,
					func(a protocol.ActionInfo) bool { return a.Kind == "raise_envido" }) {
					sent = encodeAction(game.Action{Kind: game.RaiseEnvido, Amount: m.BB})
				}
				a, err := protocol.ParseAction(sent, players[seat].ID)
				if err != nil {
					t.Fatalf("seed %d: %v (%s)", seed, err, sent)
				}
				a.Seat = seat
				if a.Kind == game.Raise {
					// No raising by the minimum: at least double, or all-in against everyone.
					bet := a.Amount >= 2*m.CurrentBet
					for _, p := range m.Players {
						bet = bet || p != nil && a.Amount == p.Chips+p.BetThisRound
					}
					if !bet {
						t.Fatalf("seed %d: %T raised %d to %d", seed, brains[seat], m.CurrentBet, a.Amount)
					}
				}
				if _, err := m.Apply(a); err != nil {
					t.Fatalf("seed %d: %T sent %s in %v/%v: %v", seed, brains[seat], sent, m.StateID, m.Stage, err)
				}
			}
		}
	}
	if carried == 0 {
		t.Error("no hand carried an envido pot past the pre-flop")
	}
}
