document.addEventListener('alpine:init', () => {
    Alpine.store('game', {
        snapshot: null,
        connected: false,
        roomID: null,
        error: null,
        socket: null,
        toasts: {},  // what each player last said, keyed by seat index
        results: {}, // what each player won, keyed by seat index
        revealedHands: {}, // keyed by seat index; cleared on NewHandStarted
        log: [], // game event stream, oldest first
        logID: 0,
        logOpen: false, // phones show the log in a drawer
        before: null, // the snapshot before the latest events; it tells truco from retruco, and no quiero from al mazo
        seatNames: {}, // last known names; eliminated players leave the snapshot before their events are logged

        init(roomID) {
            if (!roomID || roomID === 'undefined' || roomID === '') {
                console.error('[Trucker] Cannot initialize game store: roomID is invalid', roomID);
                this.error = "Error de conexión: sala inválida";
                return;
            }
            this.roomID = roomID;
            this.connect();
            setInterval(() => {
                const now = Date.now();
                for (const key of ['toasts', 'results']) {
                    const live = Object.entries(this[key]).filter(([, t]) => t.expires > now);
                    if (live.length < Object.keys(this[key]).length) this[key] = Object.fromEntries(live);
                }
            }, 250);
        },

        connect() {
            const protocol = window.location.protocol === 'https:' ? 'wss:' : 'ws:';
            const url = `${protocol}//${window.location.host}/ws?room=${this.roomID}`;
            
            console.log(`Connecting to ${url}...`);
            this.socket = new WebSocket(url);

            this.socket.onopen = () => {
                console.log('Connected to game server');
                this.connected = true;
                this.error = null;
            };

            this.socket.onmessage = (event) => {
                const msg = JSON.parse(event.data);
                if (msg.type === 'STATE_UPDATE') {
                    this.before = this.snapshot;
                    this.snapshot = msg.payload;
                    this.startTimer();
                    const events = msg.payload.events || [];
                    this._processToasts(events);
                    this._processResults(events);
                    this._processReveal(events);
                    this._processLog(events);
                    Alpine.store('table').syncRaiseAmount();
                } else if (msg.type === 'ERROR') {
                    this.error = msg.payload.message;
                    setTimeout(() => { this.error = null; }, 5000);
                }
            };

            this.socket.onclose = () => {
                console.log('Disconnected from game server');
                this.connected = false;
                // Reconnect after 3 seconds
                setTimeout(() => this.connect(), 3000);
            };

            this.socket.onerror = (err) => {
                console.error('WebSocket error:', err);
            };
        },

        // Folded truco, but still playing for the envido pot.
        envidoOnly(seat) {
            return !!seat.folded && !seat.envido_folded && !this.snapshot?.pots?.envido_settled;
        },

        // The first raise is truco, any raise over it is retruco. Pre-flop, matching the blind is not a truco.
        trucoWord(s) {
            const called = s?.state === 'TrucoBetting' && !(s.stage === 'PreFlop' && s.current_bet <= s.bb);
            return called ? 'Retruco' : 'Truco';
        },

        // Leaving the hand is 'no quiero' only as the answer to a bet.
        _foldText(ev) {
            const seat = this.before?.seats?.[ev.seat];
            const owes = this.before?.state === 'TrucoBetting' && this.before.current_bet > (seat?.bet_this_round || 0);
            return ev.envido || owes ? 'No quiero' : 'Me voy al mazo';
        },

        _toastText(ev) {
            switch (ev.kind) {
                case 'Folded':       return this._foldText(ev);
                case 'Called':       return `Quiero $${ev.amount || 0}`;
                case 'Raised':       return `${ev.envido ? 'Envido' : this.trucoWord(this.before)} $${ev.amount || 0}`;
                case 'Checked':      return 'Paso';
                case 'EnvidoOpened': return `Envido $${ev.amount || 0}`;
                default:             return null;
            }
        },

        _interpretEnvidoScore(score, bestAnnounced) {
            if (!score || score.kind === 'undeclared') return null
            const pts = score.points ?? 0
            if (score.kind === 'flor') {
                const strength = pts + 200
                const text = strength > bestAnnounced ? `Flor de ${pts}` : 'Son buenas'
                return { text, strength }
            }
            const text = pts > bestAnnounced ? `${pts} puntos` : 'Son buenas'
            return { text, strength: pts }
        },

        _processToasts(events) {
            const actionKinds = new Set(['Folded','Called','Raised','Checked','EnvidoOpened']);
            const actionExpires = Date.now() + 2500;
            const envidoExpires = Date.now() + 3500;
            let next = null;
            let bestAnnounced = -1;
            for (const ev of events) {
                if (ev.kind === 'Announced') {
                    const interpreted = this._interpretEnvidoScore(ev.score, bestAnnounced);
                    if (!interpreted) continue;
                    const { text, strength } = interpreted;
                    bestAnnounced = Math.max(bestAnnounced, strength);
                    if (next === null) next = { ...this.toasts };
                    next[ev.seat] = { text, expires: envidoExpires, envido: true };
                    continue;
                }
                if (!actionKinds.has(ev.kind)) continue;
                const text = this._toastText(ev);
                if (text === null) continue;
                if (next === null) next = { ...this.toasts };
                const isEnvido = !!ev.envido;
                next[ev.seat] = { text, expires: isEnvido ? envidoExpires : actionExpires, envido: isEnvido };
            }
            if (next !== null) this.toasts = next;
        },

        _processResults(events) {
            const next = {};
            const expires = Date.now() + 4000;
            for (const ev of events) {
                if (ev.kind !== 'PotAwarded' || !ev.amount) continue;
                const won = next[ev.seat]?.won || 0;
                if (ev.refund) {
                    if (!won) next[ev.seat] = { text: `recupera la ciega de $${ev.amount}`, expires };
                    continue;
                }
                // Side pots land as several awards; show one total.
                next[ev.seat] = { text: `gana $${won + ev.amount}`, won: won + ev.amount, expires };
            }
            if (Object.keys(next).length) this.results = { ...this.results, ...next };
        },

        _processReveal(events) {
            for (const ev of events) {
                if (ev.kind === 'NewHandStarted') {
                    if (Object.keys(this.revealedHands).length > 0) this.revealedHands = {};
                    continue;
                }
                if (ev.kind === 'EnvidoReveal' && ev.cards?.length > 0) {
                    this.revealedHands = { ...this.revealedHands, [ev.seat]: ev.cards };
                }
            }
        },

        _logText(ev) {
            const pot = ev.envido ? ' en ENVIDO' : '';
            switch (ev.kind) {
                case 'CardPlayed':       return `jugó ${ev.card.rank} de ${ev.card.suit}`;
                case 'Checked':          return `paso${pot}`;
                case 'Called':           return `quiero $${ev.amount || 0}${pot}`;
                case 'Raised':           return `${ev.envido ? 'envido' : this.trucoWord(this.before).toLowerCase()} $${ev.amount || 0}`;
                case 'EnvidoOpened':     return `envido $${ev.amount || 0}`;
                case 'Folded':           return `${this._foldText(ev).toLowerCase()}${pot}`;
                case 'PlayerSat':        return 'se sentó';
                case 'PlayerEliminated': return 'se quedó sin fichas';
                case 'GameOver':         return 'ganó la partida';
                default:                 return null;
            }
        },

        _processLog(events) {
            for (const s of this.snapshot.seats) {
                if (s.occupied) this.seatNames[s.index] = s.name;
            }
            const tricks = { Hand1: 'Primera mano', Hand2: 'Segunda mano', Hand3: 'Tercera mano' };
            const added = [];
            let bestAnnounced = -1;
            const push = (entry) => added.push({ id: ++this.logID, ...entry });
            const lastHeading = () => [...this.log, ...added].findLast(e => e.heading)?.heading;
            for (const ev of events) {
                if (ev.kind === 'NewHandStarted') {
                    push({ heading: 'Nueva ronda' });
                } else if (ev.kind === 'PhaseChanged') {
                    // Also sent when a bet ends mid-trick, so skip a repeated heading.
                    const heading = tricks[ev.stage];
                    if (heading && heading !== lastHeading()) push({ heading });
                } else if (ev.kind === 'TrickWon') {
                    const seat = ev.winners?.[0];
                    if (this.seatNames[seat]) push({ name: this.seatNames[seat], text: 'ganó la mano', win: true });
                    else push({ name: '', text: 'Parda' });
                } else if (ev.kind === 'Announced') {
                    const said = this._interpretEnvidoScore(ev.score, bestAnnounced);
                    if (!said) continue;
                    bestAnnounced = Math.max(bestAnnounced, said.strength);
                    push({ name: this.seatNames[ev.seat], text: `dijo "${said.text}"`, envido: true });
                } else if (ev.kind === 'BlindsRaised') {
                    push({ name: 'Ciegas:', text: `suben a $${this.snapshot.sb}/$${this.snapshot.bb}` });
                } else if (ev.kind === 'MuestraRevealed') {
                    push({ name: 'Muestra:', text: `${ev.card.rank} de ${ev.card.suit}` });
                } else if (ev.kind === 'PotAwarded' && ev.refund) {
                    push({ name: this.seatNames[ev.seat], text: `recuperó la ciega de $${ev.amount || 0} del envido`, envido: true });
                } else if (ev.kind === 'PotAwarded') {
                    // Side pots land as several awards; show one total per seat and pot.
                    const same = events.filter(e => e.kind === ev.kind && e.seat === ev.seat && !!e.envido === !!ev.envido);
                    if (same[0] !== ev) continue;
                    const amount = same.reduce((sum, e) => sum + (e.amount || 0), 0);
                    if (amount) push({ name: this.seatNames[ev.seat], text: `ganó $${amount}${ev.envido ? ' en ENVIDO' : ''}`, win: true });
                } else {
                    const text = this._logText(ev);
                    if (text) push({ name: this.seatNames[ev.seat] || `Asiento ${ev.seat + 1}`, text, envido: !!ev.envido });
                }
            }
            if (!added.length) return;
            // Keep the current hand and the two before it.
            const log = [...this.log, ...added];
            const starts = log.flatMap((e, i) => e.heading === 'Nueva ronda' ? [i] : []);
            this.log = log.slice(starts.at(-3) ?? 0);
        },

        send(action, payload = {}) {
            if (!this.socket || this.socket.readyState !== WebSocket.OPEN) return;
            
            const msg = {
                action: action,
                payload: payload
            };
            this.socket.send(JSON.stringify(msg));
        },

        timeLeft: 0,
        timerInterval: null,
        startTimer() {
            if (this.timerInterval) clearInterval(this.timerInterval);
            this.timerInterval = setInterval(() => {
                if (!this.snapshot?.deadline) {
                    this.timeLeft = 0;
                    return;
                }
                const deadline = new Date(this.snapshot.deadline).getTime();
                const now = new Date().getTime();
                this.timeLeft = Math.max(0, (deadline - now) / 1000);
            }, 100);
        }
    });

    // Betting controls state extracted from room.html. The only mutable field
    // is raiseAmount; everything else is derived live from $store.game.snapshot.
    Alpine.store('table', {
        raiseAmount: 0,

        get snap()        { return Alpine.store('game').snapshot; },
        get actions()     { return (this.snap?.valid_actions || []).filter(a => a.kind !== 'play_card'); },
        get seats()       { return this.snap?.seats || []; },
        get mySeat()      { return this.snap?.your_seat ?? 255; },
        get me()          { return this.seats.find(s => s.index === this.mySeat); },
        get isMyTurn()    { return this.mySeat === (this.snap?.actor_seat ?? 255); },
        get callAmount()  { return Math.max(0, (this.snap?.current_bet || 0) - (this.me?.bet_this_round || 0)); },
        get raiseAction() { return this.actions.find(a => this.isRaise(a.kind)); },
        get raiseMin()    { return this.raiseAction?.payload?.min ?? 0; },
        get raiseMax()    { return this.raiseAction?.payload?.max ?? 0; },
        get pot()         { return this.snap?.pots?.main || 0; },
        get hasRaise()    { return !!this.raiseAction; },
        get canPlayCard() { return this.isMyTurn && (this.snap?.valid_actions || []).some(a => a.kind === 'play_card'); },

        // The buttons in display order. Invalid ones are greyed out. A plain raise takes
        // the envido or truco button, whichever bet is on.
        get inEnvido() { return this.snap?.state === 'EnvidoBetting'; },
        get allKinds() {
            return ['fold', 'check', 'call',
                this.inEnvido ? 'raise' : 'raise_envido',
                !this.inEnvido && this.has('raise') ? 'raise' : 'raise_truco'];
        },
        has(kind) { return this.actions.some(a => a.kind === kind); },

        isRaise(kind) { return ['raise','raise_envido','raise_truco'].includes(kind); },
        clamp(v) { return Math.max(this.raiseMin, Math.min(this.raiseMax, Math.round(v))); },
        preset(mult) { this.raiseAmount = this.clamp(this.pot * mult); },
        oneBB() { this.raiseAmount = this.clamp(this.snap?.bb || this.raiseMin); },
        allIn() { this.raiseAmount = this.raiseMax; },
        clampInPlace() { this.raiseAmount = this.clamp(this.raiseAmount || this.raiseMin); },

        send(action) {
            const game = Alpine.store('game');
            if (this.isRaise(action.kind)) {
                game.send(action.kind, { amount: this.clamp(this.raiseAmount) });
            } else {
                game.send(action.kind, {});
            }
        },

        btnTop(action) {
            if (action.kind === 'call')          return 'Quiero';
            if (action.kind === 'raise')         return this.inEnvido ? 'Envido' : Alpine.store('game').trucoWord(this.snap);
            if (action.kind === 'raise_envido')  return 'Envido';
            if (action.kind === 'raise_truco')   return 'Truco';
            if (action.kind === 'fold')          return this.inEnvido || this.callAmount > 0 ? 'No quiero' : 'Al mazo';
            if (action.kind === 'check')         return 'Paso';
            return action.label || action.kind;
        },

        btnSub(action) {
            if (!this.has(action.kind)) return null;
            if (action.kind === 'call' && this.callAmount > 0) return '$' + this.callAmount;
            if (this.isRaise(action.kind))                     return '$' + this.raiseAmount;
            return null;
        },

        // Called by $store.game whenever a new snapshot arrives. Keeps raiseAmount
        // at or above the (possibly increased) raiseMin so the input never
        // displays an invalid value after a round change.
        syncRaiseAmount() {
            if (this.raiseAmount < this.raiseMin) this.raiseAmount = this.raiseMin;
        },
    });
});
