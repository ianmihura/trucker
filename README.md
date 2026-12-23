# Trucker

A Truco game server in Go. Port: 5656.

## Run locally

```
go run ./cmd/server/main.go
```

Open http://localhost:5656.

## Host with Docker

```
docker compose up -d --build
```

- Serves on port 5656.
- `./replays` is mounted at `/app/replays`, so replays survive restarts.
- The container restarts unless stopped. `/healthz` is the health check.
- Set `LOG_LEVEL` to change logging.

## Behind a reverse proxy

The game uses WebSockets at `/ws`. The proxy must pass upgrade requests. Caddy does this by default:

```
example.com {
    reverse_proxy localhost:5656
}
```
