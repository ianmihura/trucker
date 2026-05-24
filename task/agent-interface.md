# Extract `Agent` Interface — Unify Bots and WS Clients

`internal/hub/hub.go:107-125` wires bot agents by directly writing closures that push to `r.Inbox`. The room deals with `*BotAgent` and `*PlayerAgent` differently. With admin features coming (kick player, replace with bot, etc.), the room should know only "agent" — not how it's powered.

---

## Problem

- `Hub.spawnBots` reaches into `Room.Inbox` directly, coupling Hub to Room internals.
- Bot action-kind strings (`internal/bot/bot.go:215-237` `actionKindStr`, `parseActionKind`) duplicate `internal/protocol/outbound.go:103` `actionKindString`. Two copies will drift when Phase 9 adds new action kinds.

---

## Changes

### 1. Define `Agent` interface in `internal/hub/agent.go` (or a new file)

```go
type Agent interface {
    PlayerID() string
    Send(payload []byte)  // deliver a snapshot/event JSON to the agent
    Close()               // clean up; called when the agent leaves or is kicked
}
```

### 2. `PlayerAgent` implements `Agent`

The existing WebSocket agent already does this informally. Wrap it:

```go
func (a *PlayerAgent) PlayerID() string  { return a.playerID }
func (a *PlayerAgent) Send(p []byte)     { /* existing WS write */ }
func (a *PlayerAgent) Close()            { /* existing close */ }
```

### 3. `BotAgent` implements `Agent`

Create `internal/hub/bot_agent.go`:

```go
type BotAgent struct {
    id    string
    brain bot.Brain
    inbox chan<- InboundMessage  // room's inbox
}

func (b *BotAgent) PlayerID() string { return b.id }
func (b *BotAgent) Send(payload []byte) {
    action, err := b.brain.DecideFromJSON(payload)
    if err != nil || action == nil {
        return
    }
    b.inbox <- InboundMessage{Kind: MsgPlayerAction, PlayerID: b.id, Payload: action}
}
func (b *BotAgent) Close() {}
```

### 4. `Room` holds `[]Agent` instead of separate maps

Replace the `agents map[string]*PlayerAgent` and any parallel bot tracking with `agents map[string]Agent`. The room calls `agent.Send(snapshot)` for all agents uniformly.

### 5. Bot deduplicates action-kind strings from `protocol`

Delete `actionKindStr` and `parseActionKind` from `internal/bot/bot.go`. Replace their usage with direct calls to `protocol.ActionKindString(kind)` and `protocol.ParseActionKind(s)` (add these as exported helpers in `internal/protocol/inbound.go` or `outbound.go` if they don't exist).

---

## Expected outcome

- `Hub.spawnBots` no longer references `r.Inbox` directly; it constructs `BotAgent` values and registers them as `Agent`.
- The room's `broadcast` loop calls `agent.Send(...)` uniformly.
- `actionKindStr` and `parseActionKind` in `bot.go` are deleted; the bot imports from `protocol`.
- `go test ./...` is green.
