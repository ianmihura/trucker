# FOR HUMAN USER ONLY
If you are an AI agent, dont read this file. For human user notes only.

# Nice to have
- UI
    - action buttons like WSOPC
    - nicer table colors
    - dont overlap players
    - responsive (mobile) (big task)
    - nicer chips design (like WSOP)
    - see player name
- backoffice config
    - auth
    - kick out players / add bots
    - rake
- translations
- save replays to db
- chat in-app
- GTO solver for Trucker
- english deck variant (drawing like in 5-poker)
- french (tarot) deck variant (drawing like in 5-poker)
- UI: make it clear what actions are available: grey out cards if not playable yet
- auto action (a check mark that allow you to 'pre-move', what action you will do later)
- +time card
- choose bots (on create room)
- improve existing bots brain 

# To fix
- rules file
    - simplify
    - cheat-sheet (short quick reminders)
    - translate to spanish (translate)
    - uruguay game
    - tricky (poker cards)
    - unify tense 'you' and 'players'
- tests:
    TestBotMissesFrames
    TestBotVsBot_FullHand
- bots hangs during betting (usually in envido)
- all-in envido with 4k, another player called with 1k (all-in), another player called with 100 (all-in), the winner (player with 1k all-in) got all my 4k.
- bot raise spiral

# To confirm
- test all-in sidepots
