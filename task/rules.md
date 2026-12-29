# Trucker — Game Rules

This document describes how a match works, in plain terms. It is intended for anyone writing automated tests or implementing logic for the game.

---

## The Deck

The game uses a **Spanish deck** of 40 cards. There are four suits:

- **Espada** (sword)
- **Basto** (club)
- **Copa** (cup)
- **Oro** (coin)

Ranks go **1 through 7** and **10, 11, 12** (there is no 8 or 9). Each combination of rank and suit is unique. The full deck has 40 cards.

---

## Overview

A **match** is a continuous series of **hands** (rounds) played until one player holds all the chips. Within each hand there are **two independent games running in parallel**:

- **Truco**: a trick-taking contest where you play one card per trick over up to three tricks. The player who wins more tricks wins the main pot.
- **Envido**: an optional side bet resolved in a single announcement round based on the point value of your cards. The player with the highest score wins the envido pot.

These two games share the same cards but have separate pots and separate betting phases. You can fold out of one without forfeiting the other.

---

## Seating and Positions

Players occupy numbered **seats** around a table (2 to 10 seats). Seats are fixed for the match; players do not move.

At the start of each hand a **dealer** position is assigned. The dealer rotates to the next occupied seat each hand (moving anticlockwise).

Two special roles are derived from the dealer:

- **Small Blind (SB)**: the seat immediately after the dealer (anticlockwise).
- **Big Blind (BB)**: the seat immediately after the Small Blind.
- **Exception (heads-up, 2 players only)**: the dealer is the Small Blind.

The SB and BB must post forced bets (blinds) before cards are dealt. Action order throughout the hand flows anticlockwise: SB → BB → next seat → ...

---

## Flow of a Hand

Each hand goes through these phases in order:

1. **Blind Posting** — forced bets are placed
2. **Pre-flop Betting (Truco)** — players act before any card is played
3. **Trick Play** — three tricks of one card each (Hand 1, Hand 2, Hand 3)
4. **Settlement** — pots are awarded and the next hand begins

**Envido** is a side-game that can interrupt the flow before trick 1 completes.

---

## Blind Posting

Before any cards are dealt, the BB posts **three forced bets**:

1. **Small Blind** — the SB places `sb` chips into the **main pot** (truco pot).
2. **Big Blind (main)** — the BB places `bb` chips into the **main pot**.
3. **Big Blind (envido)** — the BB places `bb` chips into the **envido pot**.

The room's pace sets how often `sb` and `bb` double: every 5 minutes, every 15 minutes, or never. They change only at the start of a hand.

These are non-optional. If a player does not have enough chips they go **all-in** for whatever they have.

After blind posting, cards are dealt: each player receives **3 cards** from a shuffled deck.

---

## Pre-flop Betting (Truco)

Before any card is played, there is an opening betting round on the **main pot**.

The **current bet** starts at `bb` (the Big Blind amount). The player immediately after the BB acts first.

Each player in turn may:

- **Call** — match the current bet by placing chips equal to the difference between the current bet and what they have already put in.
- **Raise** — increase the current bet to a higher amount. The raise must be strictly greater than the current bet. After a raise, the orbit continues until the raise amount has been called by everyone (or only one player remains).
- **Check** — do nothing, but only when you already owe nothing (i.e. your contribution equals the current bet). The BB gets the first check opportunity since they already posted the full `bb`.
- **Fold** — give up the hand entirely. You lose what you put in and cannot play cards or win the main pot. Your envido stakes are also lost.

The pre-flop round **closes** when:
- The BB acts without raising and no prior raise was made (everyone got a chance to act), **or**
- The action returns to whoever last raised.

Once pre-flop closes, the game moves to Hand 1 (trick play). The first player to act in Hand 1 is the SB.

---

## Truco — The Card Hierarchy

Cards have a strict power ranking for winning tricks. From highest to lowest:

| Power | Card(s) |
|-------|---------|
| 14 | Ace (1) of Espada |
| 13 | Ace (1) of Basto |
| 12 | 7 of Espada |
| 11 | 7 of Oro |
| 10 | Any 3 (all suits) |
| 9 | Any 2 |
| 8 | Ace of Copa or Oro |
| 7 | Any 12 |
| 6 | Any 11 |
| 5 | Any 10 |
| 4 | 7 of Copa, 7 of Basto |
| 3 | Any 6 |
| 2 | Any 5 |
| 1 (lowest) | Any 4 |

Cards of the same power **tie** (called a **parda**).

---

## Trick Play

A **trick** works as follows:

1. The **actor** (the player whose turn it is) plays one card from their hand face-up.
2. Play continues anticlockwise until every non-folded player has played one card.
3. The played cards are compared using the card hierarchy. The highest card wins.
4. If two or more players tie for highest card, the trick is a **parda** (a tie between those players).

### Actor order within a trick

- **Trick 1**: the SB acts first.
- **Trick 2**: the winner of Trick 1 acts first. If Trick 1 was a parda, the SB acts first.
- **Trick 3**: the winner of Trick 2 acts first. If Trick 2 was a parda, the SB acts first.

### Winning the hand

- Winning a trick gives **1 point**. In a parda, each player who tied for the highest card gets **half a point**.
- After Trick 3, the player with the most points wins the main pot. If several players have the most points, they **split** it.
- **Early win rule**: if a player leads by more than 1 point after Trick 2, the hand is over and Trick 3 is skipped. This happens when the same player wins Tricks 1 and 2.

### Folding during trick play

Any player may fold on their turn instead of playing a card. Folding means:

- You are out of the hand entirely; you cannot win the main pot.
- Any past card you played no longer count (eg. you won first trick, now the next best card of that trick is considered the winner).
- If only one player remains un-folded, that player wins the main pot immediately; the remaining tricks are not played.
- If you won the envido, you still keep those profits.

---

## Mid-hand Truco Bets

At any point during trick play, the **actor** (the player whose turn it is) may raise the truco bet before playing a card.

This interrupts card play and opens a new betting round on the main pot. All non-folded players must call, raise further, or fold.

Once the bet is called or all but one fold, the original actor who opened betting continues his play.

---

## Envido — The Side Bet

Envido is an independent contest played on the **envido pot**. It runs in parallel and appart from Truco, can only be played once per game and is played before or during the first trick.

### Envido scoring

Your envido score is determined by the **suit distribution** of your three cards:

- **Two or three cards share a suit**: score = **20 + sum of the two highest same-suit cards' ranks**. Face cards (10, 11, 12) count **0**; other cards count their **rank** (1–7).
- **All three cards are different suits**: score = the **highest single card rank** (no +20 bonus; face cards count 0 and contribute nothing).
- The maximum possible score is **33** (e.g. two 6s and a 7 of the same suit: 20 + 7 + 6 = 33).

Examples:
- Hand: 7♠, 6♠, 4♦ → same-suit pair: 20 + 7 + 6 = **33**
- Hand: 3♣, 5♦, 12♥ → all different suits, face card counts 0: best single = **5**
- Hand: 1♦, 7♦, 3♠ → same-suit pair (diamonds): 20 + 7 + 1 = **28**

### Flor (Flower)

If all three of your cards share the same suit, you have a **Flor**. Flor beats any normal envido score. When two players both have Flor, the one with the higher Flor score wins (score = 20 + sum of all three card values, where face cards count 0).

A room can be played **without flor** (only without muestra). Three cards of one suit then score as a normal envido: 20 + the two highest.

### When envido can be raised

Envido can be raised by the current player to act in their turn before or during the first trick. After the first trick resolves, the envido window closes permanently.

Envido is optional and may be skipped. If there are no active bets in the envido pot beside the blind, then the BB player takes back their bet at the end of the hand, even if they folded.

### Envido betting

When a player raises envido, a separate betting round opens on the **envido pot**, and the main truco game (playing and betting on truco) are paused. All players who have not folded from truco can participate.

Each player in turn may:
- **Call** — match the current envido bet.
- **Raise** — increase the envido bet.
- **Check** — do nothing when you owe nothing.
- **Fold envido** — withdraw from the envido contest. This does **not** fold you from truco; you keep your cards and continue playing tricks. Your stake in the envido pot is forfeited.

If all but one player folds from envido, that player's stake is refunded immediately and the envido pot closes. The winner takes the envido pot.

### Envido resolution

If at least 2 players are in the pot when the pot closes, (all bets called), every remaining envido contestant must announce their score, starting by the SB. Players announce their score without showing their hand. Players announce a their score only if it is higher that what is already declared (beating already declared highest) or announce "i'm beat" if their score does not beat the current highest score (thus allowing for some secrecy if you loose). Tie in envido score is won by player order (further to the left, nearer to SB, wins): eg, if dealer and SB have same score, SB wins. If BB and UTG have same score, BB wins.
Eg: BB has 33 and UTG has 33 as well:
- BB announces "33 points"
- UTG announce "i'm beat" (they are beat because BB is further to the left)

At the end of the match the player who won the envido must show all their cards to prove their score. Failure to do so (or if they announced incorrect value, either higher or lower) will imply that the envido pot goes to the next best player. In that case the cheater (player who declared wrong envido, or didnt show their cards) must pay a fee of 1 BB to every player of the table.

---

## The Pots

### Main Pot (Truco)
Holds all chips bet on the truco contest. The winner(s) of the hand take the main pot.

### Envido Pot
Holds all chips bet on the envido contest. Funded by the BB's envido blind and voluntary envido bets. Awarded separately based on envido scores, not trick wins.

### Side Pots (All-in)
If a player cannot afford the full call (they go all-in), a **side pot** is created for the excess. An all-in player can only win chips from players they matched; remaining players contest the side pot among themselves. The envido pot is split the same way: each part goes to the best score among the players who paid for it.

---

## Turn Timer and Auto-actions

Each game phase has a time limit. If a player's timer expires (or if a player calls the clock on them), an **auto-action** is taken on their behalf:

- **During trick play**: play any random card (usually lowest-ranked card) automatically.
- **During a betting round (truco or envido)**: if the player owes chips (must call), they are auto-folded; otherwise they auto-check.

The timer resets at every action. The time limits per phase are configurable.

---

## Game End

A match ends when only one player has chips remaining. That player is the winner. After each hand, players with zero chips are eliminated from future hands.

Broke players keep their seat, with their cards in view, until the next hand starts.

Anyone in the room can then restart the match with the same settings. The table empties, the blinds go back to their first size, and players sit where they want.

## Leaving and going away

- **Leaving**: a player can leave the table at any time. They fold on their next turn, and their remaining chips leave the match. If one player with chips is left, that player wins.
- **Going away**: after two timeouts in a row, a player's turns are played at once with the auto-action, until they come back.

---

# Variant: Uruguay

The same game with one extra card, the **muestra**. It starts face-down in the middle of the table. Some cards of its suit become **piezas**, which changes truco, envido and flor.

## Flow of a hand

```
1. Post blinds, deal 3 cards. The muestra stays hidden.
2. Pre-flop truco betting. Any player may open envido on their turn.
     Envido opens   -> truco pauses, envido bets settle, truco resumes.
     Nobody announces points yet. The envido pot waits.
3. Truco bets settle. The muestra is revealed.
4. If 2+ players are in the envido pot:
     one more envido round (SB first, check allowed) -> announce -> pay.
5. Trick 1. If envido was never opened, players may still open it here.
6. Tricks 2 and 3, as today. Envido is closed.
```

## Who stays in which pot

| Before the muestra, the player... | Truco | Envido |
|---|---|---|
| folds envido, stays in truco | plays | out |
| bets envido, then folds truco | out, plays no cards | plays the round after the muestra, can win the envido pot |
| folds truco, no envido opened yet | out | out: this folds both pots, even if someone opens envido later |
| folds both | out | out |

## Edge cases

| Case | Result |
|---|---|
| BB wants envido | The blind already pays 1 BB. The BB may open envido at 1 BB for free on their turn. Everyone else must call, raise or fold. |
| BB folds truco without opening envido | Out of both pots. The blind stays in the envido pot: if someone opens envido later, its winner takes it. If nobody does, the BB gets it back. |
| Envido is never opened | The BB gets the envido blind back at the end of the hand, even if they folded. Same in the Argentine game. |
| All but one fold envido before the muestra | The last player takes the envido pot at once. Envido is over for the hand. Nobody has to declare their points. |
| All but one fold truco, 2+ in envido | Reveal the muestra, play the last envido round, announce, then pay both pots. No tricks. |
| All but one fold truco, envido not waiting | The hand ends at once, as today. The muestra stays hidden. |
| Envido was opened and settled before the muestra | It cannot be opened again before the muestra. Only players in the pot play the round inmediately after the muestra. |
| All envido players but one are all-in | Dont skip the round after the muestra: seeing the Muestra card is KEY for counting envido points. |
| A player is all-in on truco before envido opens | Out of envido: they never put chips in that pot. |

## Card values

Piezas are cards of the muestra's suit. Order: 2 > 4 > 5 > 11 > 10, all above the ace of espada.

If the muestra is itself a pieza rank, the 12 of that suit takes its rank and its value.

| Pieza | 2 | 4 | 5 | 11 | 10 |
|---|---|---|---|---|---|
| Envido value | 10 | 9 | 8 | 7 | 7 |

- **Flor**: 3 cards of one suit, or 2+ piezas, or 1 pieza and 2 other cards that share a suit.
- **Envido, 1 pieza**: 20 + pieza value + highest other card. Maximum 37 (2 pieza and a 7).
- **Envido, no pieza**: as today.
- **Flor points**: 20 + the values of all three cards. Maximum 47.
