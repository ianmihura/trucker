document.addEventListener('alpine:init', () => {
    Alpine.store('game', {
        snapshot: null,
        connected: false,
        roomID: null,
        error: null,
        socket: null,
        toasts: {},
        revealedHands: {}, // keyed by seat index; cleared on NewHandStarted

        init(roomID) {
            if (!roomID || roomID === 'undefined' || roomID === '') {
                console.error('[Trucker] Cannot initialize game store: roomID is invalid', roomID);
                this.error = "Connection error: Invalid Room ID";
                return;
            }
            this.roomID = roomID;
            this.connect();
            setInterval(() => {
                const now = Date.now();
                const next = {};
                let changed = false;
                for (const [seat, t] of Object.entries(this.toasts)) {
                    if (t.expires > now) {
                        next[seat] = t;
                    } else {
                        changed = true;
                    }
                }
                if (changed) this.toasts = next;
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
                    this.snapshot = msg.payload;
                    this.startTimer();
                    const events = msg.payload.events || [];
                    this._processToasts(events);
                    this._processReveal(events);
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

        _toastText(ev) {
            switch (ev.kind) {
                case 'Folded':       return 'Fold';
                case 'Called':       return ev.amount ? `Call ${ev.amount}` : 'Call';
                case 'Raised':       return ev.amount ? `Raise ${ev.amount}` : 'Raise';
                case 'Checked':      return 'Check';
                case 'EnvidoOpened': return ev.amount ? `Envido ${ev.amount}` : 'Envido';
                default:             return null;
            }
        },

        _interpretEnvidoScore(score, bestAnnounced) {
            // EnvidoScore encoding:
            // 0-33: regular envido points
            // 100-133: son buenas (envido + 100)
            // 199: generic flor (no specific points)
            // 200-254: flor with points (flor + 200)
            // 255: undeclared
            
            if (score >= 200 && score <= 254) {
                // Flor: display "Flor" but use full score for comparison
                const florPoints = score - 200;
                const text = score > bestAnnounced ? `Flor de ${florPoints}` : 'Son buenas';
                return { text, strength: score };
            } else if (score >= 100 && score <= 133) {
                // Son buenas: always display "Son buenas"
                return { text: 'Son buenas', strength: score };
            } else if (score >= 0 && score <= 33) {
                // Regular envido: display points or "Son buenas"
                const text = score > bestAnnounced ? `${score} puntos` : 'Son buenas';
                return { text, strength: score };
            } else {
                // Fallback for unexpected scores
                const text = score > bestAnnounced ? `${score} puntos` : 'Son buenas';
                return { text, strength: score };
            }
        },

        _processToasts(events) {
            const actionKinds = new Set(['Folded','Called','Raised','Checked','EnvidoOpened']);
            const actionExpires = Date.now() + 2500;
            const envidoExpires = Date.now() + 3500;
            const winExpires = Date.now() + 4000;
            let next = null;
            let bestAnnounced = -1;
            for (const ev of events) {
                // Envido-pot award → show green "wins $X" after the score toasts.
                // For contested hands, delay 2s so the score (pink) shows first.
                // For walkovers, show immediately (no score was announced).
                if (ev.kind === 'PotAwarded' && ev.envido) {
                    const amount = ev.amount ?? 0;
                    if (amount <= 0) continue;
                    if (next === null) next = { ...this.toasts };
                    const seat = ev.seat;
                    const existing = next[seat];
                    if (existing?.envido) {
                        // Contested: score toast is showing — schedule the win toast to follow it.
                        setTimeout(() => {
                            this.toasts = {
                                ...this.toasts,
                                [seat]: { text: `wins $${amount}`, expires: Date.now() + 2500, envido: false, win: true, winAmount: amount },
                            };
                        }, 2000);
                    } else {
                        // Walkover: no score toast, show win immediately.
                        next[seat] = { text: `wins $${amount}`, expires: winExpires, envido: false, win: true, winAmount: amount };
                    }
                    continue;
                }
                // Main-pot award at hand end → "wins $X" toast.
                if (ev.kind === 'PotAwarded' && !ev.envido) {
                    const amount = ev.amount ?? 0;
                    if (amount <= 0) continue;
                    if (next === null) next = { ...this.toasts };
                    // Aggregate within this batch: multi-tier side pots can land
                    // multiple awards on the same seat in one settle.
                    const existing = next[ev.seat];
                    const prev = existing?.win ? existing.winAmount : 0;
                    const total = prev + amount;
                    next[ev.seat] = {
                        text: `wins $${total}`,
                        expires: winExpires,
                        envido: false,
                        win: true,
                        winAmount: total,
                    };
                    continue;
                }
                if (ev.kind === 'Announced') {
                    const score = ev.score ?? 0;
                    const { text, strength } = this._interpretEnvidoScore(score, bestAnnounced);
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
            if (action.kind === 'call')          return 'Call';
            if (action.kind === 'raise')         return 'Raise to';
            if (action.kind === 'raise_envido')  return 'Envido';
            if (action.kind === 'raise_truco')   return 'Truco!';
            return action.label || action.kind;
        },

        btnSub(action) {
            if (action.kind === 'call' && this.callAmount > 0) return this.callAmount;
            if (action.kind === 'raise')                       return this.raiseAmount;
            if (action.kind === 'raise_envido')                return this.raiseAmount;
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
