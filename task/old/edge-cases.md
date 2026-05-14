# Edge Cases & Test Scenarios

This file lists happy paths and edge cases for integration testing. Each item should become one or more test cases. Player counts 2–9 are called out explicitly where behaviour differs.

Mark items **[VALIDATED]** or **[REJECTED: reason]** before converting to tests.

---

## 1. Seating & Hand Start

| # | Scenario | Expected |
|---|----------|----------|
| S-01 | 2nd player sits → hand starts automatically | EvNewHandStarted fires; cards dealt; blinds posted |
| S-02 | Player sits at an already-occupied seat | Error; no state change |
| S-03 | Same player tries to sit twice | Error; no state change |
| S-04 | 3rd player sits while hand is in progress | Player added as Folded; joins next hand |
| S-05 | Player sits after hand ends, before next hand starts | Player participates in next hand normally |
| S-06 | Player disconnects and reconnects mid-hand | State snapshot delivered on reconnect; hand continues |
| S-07 | All seats filled (9 players) then one more tries to sit | Error |
| S-08 | First player sits alone (only 1 player) | No hand starts; waits for 2nd player |
| S-09 | Player can un-sit | Free up a seat |
| S-10 | Player with 0 chips is not un-seated automatically | OK |

---

## 2. Blind Posting

| # | Scenario | Expected |
|---|----------|----------|
| B-01 | Normal hand start: SB has enough chips | SB posts sb, BB posts bb (main) + bb (envido), all deducted correctly |
| B-02 | SB only has `sb/2` chips (partial all-in) | SB posts whatever they have; no error; hand continues |
| B-03 | BB only has `1` chip (less than bb) | BB goes all-in on main blinds; cannot play envido blind (stays as 0) |
| B-04 | BB has exactly `bb` chips (not `2×bb`) | Posts bb to main, 0 to envido (all-in on main blind); envido blind = 0 |
| B-05 | Both SB and BB have 1 chip each | Both all-in; hand resolves immediately at end |
| B-06 | Dealer rotates correctly each hand | After hand N ends, dealer = next occupied seat anticlockwise |
| B-07 | Dealer rotation skips empty seats (3-of-4 seats filled) | Dealer skips the empty seat |
| B-08 | Heads-up (2 players): dealer = SB | Confirmed; BB is the other player |
| B-09 | Heads-up: dealer rotates after each hand | Seat that was SB becomes BB next hand |
| B-10 | 3+ players: SB is right of dealer, BB is right of SB | Confirmed seat ordering |

---

## 3. Pre-flop Truco Betting

| # | Scenario | Expected |
|---|----------|----------|
| P-01 | First actor (UTG) calls bb → BB checks → pre-flop closes | Move to Hand1; SB acts first |
| P-02 | UTG folds → BB checks (only 2 players) | BB wins immediately (walkover); MainPot awarded |
| P-03 | UTG raises → BB calls → pre-flop closes | Move to Hand1 with larger pot |
| P-04 | UTG raises → BB re-raises → UTG calls → closes at BB | Hand1 starts |
| P-05 | UTG checks (illegal — owes bb) | Error: "cannot check, must call X" |
| P-06 | Raise amount equal to current bet (not strictly greater) | Same as calling |
| P-07 | Raise amount of 0 | Same as checking (error if they owe money) |
| P-07 | Raise amount of negative | Error |
| P-08 | All players fold except one during pre-flop (3+ players) | Last remaining player wins main pot immediately |
| P-09 | BB raises after all others called | Orbit continues until raise called or all fold |
| P-10 | UTG raises envido during pre-flop (NEW — after fix) | Pauses truco betting; opens envido sub-round; returns to truco betting after envido resolves |
| P-11 | UTG raises envido, SB folds envido, BB folds envido → UTG wins envido pot | UTG gets full envido pot (refunded their raise + BB's envido blind); returns to truco betting; UTG still owes truco call |
| P-12 | UTG wins envido during pre-flop then folds truco | UTG keeps envido winnings; truco pot awarded to other player |
| P-13 | 2-player pre-flop: SB acts first (SB = dealer) | SB (dealer) is first to act pre-flop in heads-up |
| P-14 | Raise during pre-flop where raiser has fewer chips than raise amount | Error: "not enough chips" |

---

## 4. Envido

### 4a. Envido window

| # | Scenario | Expected |
|---|----------|----------|
| E-01 | Nobody raises envido for entire Hand1 → trick 1 resolves | BB reclaims their envido blind (pot refunded) |
| E-02 | First card of trick 1 played by SB → actor is BB → BB raises envido | Valid; envido opens |
| E-03 | Last card of trick 1 (trick about to resolve) → actor raises envido | Valid (window still open before resolution) |
| E-04 | Envido raised, player attempts truco action (play a card, or bet to truco pot) | Error: "envido is currently being played" |
| E-05 | Trick 1 resolves → any player tries to raise envido | Error: "envido betting is closed" |
| E-06 | Envido raised during pre-flop (after fix) | Valid; pauses truco betting |
| E-07 | Out-of-turn envido raise (after fix removing that exception) | Error: "not your turn" |

### 4b. Envido scoring

| # | Scenario | Expected |
|---|----------|----------|
| E-10 | All 3 cards different suits, face cards only (10, 11, 12) | Score = 0 |
| E-11 | All 3 cards different suits, best is rank 7 | Score = 7 |
| E-12 | 2 cards same suit: 7 and 6 → score | 20 + 7 + 6 = 33 (max) |
| E-13 | 2 cards same suit: 1 (ace) and 2 → score | 20 + 2 + 1 = 23 |
| E-14 | 2 cards same suit: a 12 (face) and a 7 → score | 20 + 7 + 0 = 27 |
| E-15 | 3 cards same suit (Flor): ranks 7, 6, 5 → Flor score | 20 + 7 + 6 + 5 = 38 (for tiebreaking only) |
| E-16 | 3 cards same suit (Flor): ranks 12, 11, 10 → Flor score | 20 + 0 + 0 + 0 = 20 |
| E-17 | Flor vs normal score of 33 | Flor wins regardless of Flor's point value |
| E-18 | Flor vs Flor: higher Flor score wins | Higher (20 + sum of all 3) wins |
| E-19 | Flor vs Flor: equal score | SB-relative order tiebreak |
| E-20 | Normal envido tie (eg. both score 33) | Player closest to SB (anticlockwise) wins |
| E-21 | Tie: SB and BB have same score | SB wins |
| E-22 | Tie: BB and UTG have same score | BB wins (closer to SB anticlockwise) |

### 4c. Envido betting mechanics

| # | Scenario | Expected |
|---|----------|----------|
| E-30 | Envido raised, all other players fold envido | Raiser gets entire envido pot (their raise + BB's blind); envido closes |
| E-31 | 2-player: SB raises envido, BB calls | Both announce; higher score wins entire pot |
| E-32 | 3-player: A raises, B calls, C folds envido | A and B announce; C is excluded from pot; C keeps playing truco |
| E-33 | 3-player: A raises, B raises (re-raise), A calls | A and B in pot; B raised last → orbit closes when A calls |
| E-34 | Envido fold does NOT set Folded flag | Player who folded envido still has valid truco actions |
| E-35 | Player folds truco while envido is in progress | Error: "envido is currently being played"; player cannot fold truco; only envido actions available |
| E-36 | Player wins envido, then folds truco later in the hand | Envido chips already in their stack; they keep them |
| E-37 | All-in on envido raise | Capped at player's chip count; pot limited accordingly |
| E-40 | A does all-in on envido; B does all-in for less amount; C does all-in for less amount | create side pots, and execute payouts accordingly |
| E-38 | Envido check when owed 0 | Valid |
| E-39 | Envido check when owed > 0 | Error: "cannot check, must call X" |

### 4d. Envido resolution (auto-announce)

| # | Scenario | Expected |
|---|----------|----------|
| E-40 | 2-player envido closes: scores auto-announced in SB-first order | Both scores emitted as EvAnnounced; higher score wins |
| E-41 | 3-player envido: SB announces first | SB → BB → UTG → etc. order of announcement |
| E-42 | Winner of envido pot is correctly awarded chips | EvPotAwarded with correct seat and amount |
| E-43 | EnvidoPot goes to 0 after award | Subsequent awardEnvidoPot call returns nil |
| E-44 | 3-player envido: SB announces first, BB has lower score, only announces 'im beat', UTG has higher score, announces his score | corret envido announcements |

---

## 5. Trick Play (Card Play)

### 5a. Basic trick mechanics

| # | Scenario | Expected |
|---|----------|----------|
| T-01 | SB plays card first in trick 1 | Valid; card removed from hand, added to played |
| T-02 | Non-actor tries to play card | Error: "not your turn" |
| T-03 | Player plays a card not in their hand | Error: "card not in hand" |
| T-04 | All players play in trick 1; highest card wins | EvTrickWon with correct winner; winner leads trick 2 |
| T-05 | Trick resolves: winner leads next trick (not SB) | EvTurnAdvanced shows winner's seat as next actor |
| T-06 | Trick 1 parda (two identical-power cards) | Trick winner = Parda; SB leads trick 2 |
| T-07 | Trick 2 parda, trick 1 had a unique winner | Hand over immediately; trick 1 winner wins; trick 3 skipped |
| T-08 | Trick 2 parda, trick 1 was also parda | SB leads trick 3 |
| T-09 | Trick 3 parda (all 3 tricks played) | All non-folded players split the main pot |
| T-10 | Early win: same seat wins trick 1 and trick 2 | Hand over after trick 2; EvHandWon fires; trick 3 skipped |
| T-11 | Trick 1 winner A, trick 2 winner B, trick 3 winner A | A wins (2 tricks) |
| T-12 | Trick 1 winner A, trick 2 winner B, trick 3 winner B | B wins (2 tricks) |
| T-13 | Player folds mid-trick; their previously played card zeroed | Trick resolved without their card; next-best wins; recalculate previous tricks winner to see if we already have an early winner |
| T-14 | Folded player's card does not count in trick they already played | Confirmed zero-out in HandWinner |
| T-15 | All but one fold during trick play | Last player wins main pot immediately |

### 5b. Actor order edge cases

| # | Scenario | Expected |
|---|----------|----------|
| T-20 | Trick 2 winner leads trick 3; trick 2 winner sits after SB | Actor for trick 3 is trick 2 winner, not SB |
| T-21 | 3-player: A wins T1, B wins T2, C wins T3 (one win each) | Pot split among A, B, C |

---

## 6. Mid-hand Truco Bets

| # | Scenario | Expected |
|---|----------|----------|
| M-01 | Actor raises truco in Hand1 (before any card played) | Pauses play; TrucoBetting opens; after close, raiser plays card |
| M-02 | Actor raises truco after playing first card of trick 1 | Not possible — raise must happen before card; raise action is separate |
| M-03 | Actor raises truco in Hand2 | Valid; after close, raiser plays in Hand2 |
| M-04 | After truco raise called: next actor = raiser (not SB) | After fix: closeTrucoBetting uses saved raiser seat |
| M-05 | After truco raise called: SB was the raiser | SB still leads (no difference from current buggy behaviour in this case) |
| M-06 | Non-SB raises truco in Hand2, SB calls | After close: raiser plays next, not SB |
| M-07 | Truco raise fold: one player calls, other folds | Folder is out; last remaining wins pot |
| M-08 | Truco raise during envido sub-round | Not possible — only envido actions available during EnvidoBetting |
| M-09 | Multiple sequential truco raises in same trick | Each raise creates a new orbit; last raiser leads after close |
| M-10 | Truco raise amount equals current bet | Error: "raise must exceed current bet" |
| M-11 | Truco raise with not enough chips | Error: "not enough chips" |
| M-12 | Actor raises truco; gets called around; betting closes; its his turn to play a card but he tries to raise again | Error: "you cannot open bet twice in one turn" |
| M-12 | Actor raises truco; gets raised; he re-raises | OK |

---

## 7. Folding

| # | Scenario | Expected |
|---|----------|----------|
| F-01 | Fold pre-flop (2-player): immediate win | Other player wins main pot; envido pot refunded to BB if unanswered |
| F-02 | Fold pre-flop (3+ players): others continue | Remaining players continue; folded player's seat excluded |
| F-03 | Fold during trick play when behind (2-player) | Immediate win for other player |
| F-04 | Fold during trick play (3-player): trick resolves with 2 remaining | 2 remaining play out the hand |
| F-05 | Fold during trick play: already played card zeroed in that trick | Correct winner recomputed without folded player's card |
| F-06 | Fold envido ≠ fold truco | EnvidoFolded=true but Folded=false; player still plays cards |
| F-07 | Player who folded envido wins trick 2 | Valid; they keep playing despite envido fold |
| F-08 | Player folds truco after winning envido | Keeps envido winnings; truco pot awarded to someone else |
| F-09 | Player folds truco while envido is unresolved | Player automatically folds envido, excluded from envido pot even if they hadn't |
| F-10 | Last envido player folds envido | Not possible — must have ≥2 before fold; if all-but-one, refund triggers first |
| F-11 | Pre-flop fold → only 1 non-folded → immediate settle | No tricks played; pot awarded |

---

## 8. All-in & Side Pots

| # | Scenario | Expected |
|---|----------|----------|
| A-01 | Player goes all-in on a call (partial call) | All-in with their chips; side pot for remainder |
| A-02 | All-in player wins hand | Receives up to the amount they matched from each opponent |
| A-03 | All-in player loses hand | Receives nothing; chips go to hand winner |
| A-04 | Two players go all-in for different amounts | Two side-pot tiers; smaller all-in can win smaller pot |
| A-05 | Player all-in for 0 chips (was already at 0) | No chips posted; still plays cards until hand ends |
| A-06 | All-in on envido raise | Envido pot capped; raiser gets at most what they can match back |
| A-07 | Player loses all chips in one hand | Eliminated from subsequent hands |
| A-08 | Two players at 0 chips after hand | Both eliminated; game ends if only 1 left |
| A-09 | Side pot arithmetic: 3 players, all commit different amounts | Each tier correctly computed; remainder distributed to non-all-in winner |

---

## 9. Game Flow (Multi-hand, Game End)

| # | Scenario | Expected |
|---|----------|----------|
| G-01 | After hand ends, new hand starts automatically | Dealer rotates; new blinds posted; new cards dealt |
| G-02 | Player with 0 chips sits out next hand | Absent from Players slice or marked nil for that hand |
| G-03 | 9-player game runs to 1 winner | All but one eliminated; EvGameOver fires |
| G-04 | 2-player: one player wins all chips | EvGameOver fires with winner seat |
| G-05 | Match runs 10 consecutive hands correctly | Dealer rotation, blind amounts, pot sizes all accumulate correctly |
| G-06 | Player with all-in (no chips left but still in hand) has to perform betting action (call/raise) | Skipped for betting action; not skipped for playing action |

---

## 10. Timer & Auto-actions

| # | Scenario | Expected |
|---|----------|----------|
| TM-01 | Timer expires during Playing: lowest card auto-played | EvTurnTimedOut then EvCardPlayed with lowest card |
| TM-02 | Timer expires during TrucoBetting with amount owed | EvTurnTimedOut then EvFolded |
| TM-03 | Timer expires during TrucoBetting with 0 owed | EvTurnTimedOut then EvChecked |
| TM-04 | Timer expires during EnvidoBetting with amount owed | EvTurnTimedOut then EvFolded (envido fold, not truco fold) |
| TM-05 | Timer expires during EnvidoBetting with 0 owed | EvTurnTimedOut then EvChecked |
| TM-06 | Timer resets after every action | Deadline updated; next actor has full time |
| TM-07 | No timer fires when actor = 255 (nobody acting) | CheckTimers returns nil |

---

## 11. Per-player-count Specific Scenarios

### 2 Players (Heads-up)

| # | Scenario | Expected |
|---|----------|----------|
| 2P-01 | Dealer = SB; BB acts last pre-flop | Dealer posts SB; other player posts BB and acts after UTG (which is SB/dealer) |
| 2P-02 | SB (dealer) folds pre-flop | BB wins uncontested; both pots resolved |
| 2P-03 | Both go all-in pre-flop | No betting; straight to tricks; winner takes all |
| 2P-04 | 3 tricks all parda | Pot split 50/50 |
| 2P-05 | Envido: SB raises, BB folds envido | SB gets back SB's raise + BB's envido blind |
| 2P-06 | Envido: BB raises, SB calls → tied score | SB wins tie (closer to SB) |

### 3 Players

| # | Scenario | Expected |
|---|----------|----------|
| 3P-01 | A wins T1, B wins T2, C wins T3 (each 1 win) | Rule decision: likely 3-way split (verify with to-fix.md item) |
| 3P-02 | Player 2 (BB) folds pre-flop | Player 1 (SB) and Player 3 (UTG) continue |
| 3P-03 | Envido: A raises, B calls, C folds envido | A and B contest envido; C keeps playing truco |
| 3P-04 | SB folds truco mid-trick; BB and UTG finish | Correct actor order after fold |
| 3P-05 | Dealer seat rotates through all 3 over 3 hands | Correct |
| 3P-06 | All 3 parda every trick | 3-way pot split |

### 4 Players

| # | Scenario | Expected |
|---|----------|----------|
| 4P-01 | Normal hand: pre-flop, 4 players act in order | UTG → SB → BB → BTN → closes at BB |
| 4P-02 | Two folds pre-flop; 2 remaining go to tricks | Remaining 2 play tricks normally |
| 4P-03 | Trick 1: all 4 play different power cards | Clear winner leads trick 2 |
| 4P-04 | Trick 1: two players tie for highest | Parda; SB leads trick 2 |
| 4P-05 | Player 3 folds mid-trick 2 (has already played) | Card zeroed; trick resolved with 3 remaining cards |

### 5 Players

| # | Scenario | Expected |
|---|----------|----------|
| 5P-01 | Pre-flop: UTG, then 2 more, then SB, then BB | Full 5-player orbit |
| 5P-02 | 3 players fold pre-flop; 2 go to tricks | Normal 2-player trick resolution |
| 5P-03 | Envido with 5 players: 3 fold envido, 2 contest | 2-player envido resolution |

### 6 Players

| # | Scenario | Expected |
|---|----------|----------|
| 6P-01 | Full pre-flop orbit with 6 players | 6-seat action order correct |
| 6P-02 | Seat gap (one empty seat in middle) | Dealer rotation skips empty seat |
| 6P-03 | All 6 players contest envido | All 6 announce in SB-relative order |

### 7, 8, 9 Players

| # | Scenario | Expected |
|---|----------|----------|
| N-01 (7P) | Pre-flop raise by UTG, 5 callers, 1 fold | Orbit continues until last raiser reached |
| N-02 (8P) | 8 players, 7 fold pre-flop | Last player wins immediately |
| N-03 (9P) | Full 9-player game reaches all 3 tricks | All 9 play cards in correct order each trick |
| N-04 (9P) | 5 folds during Hand1; remaining 4 play T2 and T3 | Folded players' cards zeroed in trick resolution |
| N-05 (9P) | All 9 contest envido | Announcements in SB-relative order; winner awarded |
| N-06 (any) | Empty seat in the middle of table | Action order skips empty seat correctly |

---

## 12. Action Validation (Protocol-level)

| # | Scenario | Expected |
|---|----------|----------|
| V-01 | Player sends action for wrong state (e.g. PlayCard during TrucoBetting) | Error: invalid action for state |
| V-02 | Player sends action when it's not their turn | Error: "not your turn" |
| V-03 | Raise with amount field missing | Error: "raise requires positive amount" |
| V-04 | Sit action with invalid seat index (≥ capacity) | Error: "invalid seat" |
| V-05 | PlayCard with card not in hand | Error: "card not in hand" |
| V-06 | Action from a player not seated (unknown playerID) | Seat resolves to 255; error |
| V-07 | Fold from already-folded player | Error: "seat X is folded" |
| V-08 | Check when current bet > player's BetThisRound | Error: "cannot check: must call X" |
| V-09 | Call when nothing owed (BetThisRound = CurrentBet) | Automatically check. |
