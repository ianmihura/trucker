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

        _processToasts(events) {
            const actionKinds = new Set(['Folded','Called','Raised','Checked','EnvidoOpened']);
            const actionExpires = Date.now() + 2500;
            const envidoExpires = Date.now() + 3500;
            let next = null;
            let bestAnnounced = -1;
            for (const ev of events) {
                if (ev.kind === 'Announced') {
                    const score = ev.score ?? 0;
                    const text = score > bestAnnounced ? `${score} puntos` : 'Son buenas';
                    bestAnnounced = Math.max(bestAnnounced, score);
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
});
