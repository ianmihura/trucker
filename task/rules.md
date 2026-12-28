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

Players occupy numbered **seats** around a table (2 to 9 seats). Seats are fixed for the match; players do not move.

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
4. If two or more players tie for highest card, the trick is a **parda** (tie, no winner).

### Actor order within a trick

- **Trick 1**: the SB acts first.
- **Trick 2**: the winner of Trick 1 acts first. If Trick 1 was a parda, the SB acts first.
- **Trick 3**: the winner of Trick 2 acts first. If Trick 2 was a parda, the SB acts first.

### Winning the hand

- A player who wins **two tricks** wins the hand.
- **Early win rule**: if the same player wins Trick 1 and Trick 2, the hand is over immediately; Trick 3 is skipped.
- **Parda chain**: if Trick 1 is a parda, the winner of Trick 2 wins the hand. If Tricks 1 and 2 are both pardas, the winner of Trick 3 wins. If all three tricks are pardas, all remaining (non-folded) players **split** the main pot.
- **Pardas**: if Trick 1 is won by a player, parda in any other trick means the match is won by the winner of the first trick.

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

If all three of your cards share the same suit, you have a **Flor**. Flor beats any normal envido score. When two players both have Flor, the one with the higher Flor score wins (score = 20 + sum of all three card ranks).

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
If a player cannot afford the full call (they go all-in), a **side pot** is created for the excess. An all-in player can only win chips from players they matched; remaining players contest the side pot among themselves. This applies to the main pot only (envido does not use side pots in the current rules).

---

## Turn Timer and Auto-actions

Each game phase has a time limit. If a player's timer expires (or if a player calls the clock on them), an **auto-action** is taken on their behalf:

- **During trick play**: play any random card (usually lowest-ranked card) automatically.
- **During a betting round (truco or envido)**: if the player owes chips (must call), they are auto-folded; otherwise they auto-check.

The timer resets at every action. The time limits per phase are configurable.

---

## Game End

A match ends when only one player has chips remaining. That player is the winner. After each hand, players with zero chips are eliminated from future hands.

---

# Variant: Uruguay:

Trucker Uruguayo is a variant, but similar, to normal one (Argentinian).
Only key difference is the presence of an additional card called 'muestra' dealt to the middle of the table (all can see). This card changes the values of some cards for truco, envido and flor:
- truco cards get upgraded to 'pieza' with this muestra card to UY cards (see internal/card/card.go:UY()). hierarchy is already prepared for these values.
- there are more possibilities of having flor:
    - (same as now) 3 cards of the same suit
    - 1 'pieza' card and 2 other cards that share a suit between themselves
    - 2 'piezas'
- envido is now more complex(remember a hand has envido only if it does not have flor):
    - if player has no 'pieza' (same as now) envido is the same as now
    - if a player has a 'pieza', envido is the value of the pieza (see below) + the value of the other highest card + 20.
        2p: 10,
        4p: 9,
        5p: 8,
        10p and 11p: 7
        Example:
            * 2p + 7e (highest envido) = 37
            * 10p + 2c = 29
            * 4p + 10c = 29
There is also some betting pace changes especially pre-flop:
- first betting round pre-flop before the muestra is revealed (players can bet truco and/or envido). envido is not announced at this stage (when betting is closed). players that fold either truco or envido here cannot continue playing it on further stages. players can fold either one independently. players who wish to play truco must match the BB and any other raise. players who wish to play envido must match the BB and any other raise (players cannot check through the envido: envido betting is forced at this stage)
- betting closed, muestra revealed
    - if no player got into the envido pot, envido BB is returned to the BB player
    - if 2 or more player are in the envido pot, the game goes into a second round of envido betting, starting with SB. players may check through (no blinds at this stage).
    - otherwise, envido works the same as before (announcing, betting/raise order, etc)
- envido settled, SB (or next not-folded) is next to act, can either bet truco or play a card.
- all next stages are the same as before.


variants of ante play (pre-flop)
1. as above (both same time)
2. 
