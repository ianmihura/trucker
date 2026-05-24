# Delete Dead Code

Remove several pieces of dead or stale code that add mental overhead with no runtime value.

---

## 1. `web/static/i18n.js` — delete entirely

The file imports `vue`, `pinia`, and `date-fns/locale`. None of those packages are used anywhere in this project. It is never loaded by `web/templates/layout.html`. Delete the file.

## 2. `web/static/anim.js` — delete or implement

`cardPlay` is a no-op function body. `toast` is defined but never called from anywhere in the templates or store. Pick one: implement them for real, or delete the file and remove any `<script>` reference in `layout.html`.

## 3. `Announce` action kind — delete all references

`Announce` (ActionKind 7 in `internal/game/action.go`) was designed for a manual envido announcement orbit (`AnnouncingState`) that was replaced by auto-announce in `closeEnvidoBetting()`. No state in the FSM ever emits `Announce` in `ValidActions`, so it can never be submitted by a player.

Remove:
- The `Announce` constant from `internal/game/action.go`
- `Action.Score int` field (only used by Announce)
- The stale `// On close (all bets matched), transitions to AnnouncingState.` comment in `internal/game/envido_bet.go`
- Any `case Announce:` or `contains(..., game.Announce)` branches in the bot brains (`internal/bot/brain_semi.go:122-127`, `internal/bot/brain_bluffer.go:140-145`, `internal/bot/brain_aggressive.go:85`)

After removal, verify `go build ./...` and `go test ./...` pass.

## 4. `PlayerState.activeHand()` and `PlayerIDString` — audit and delete

- `activeHand()` in `internal/game/player.go` — check whether any non-test code calls it. If only tests use it, inline the logic in the test and delete the method.
- `PlayerIDString(int)` (or however it is named in `internal/game/player.go:4`) — grep for all call sites. If none exist outside the file itself, delete it.

---

## Expected outcome

- ~150 LOC removed, zero behaviour change.
- No `Announce` references remain in any `.go` or `.js` file.
- `go build ./...` and `go test ./...` are green.
