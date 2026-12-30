# Trucker

A Truco game server in Go. Port: 5656.

## Run locally

```
docker compose up -d db
go run ./cmd/server
```

Open http://localhost:5656.

Without `DATABASE_URL`, the server uses the local database (port 5433). Do not run it locally with the production URL: a server takes over every open room when it starts.

The tests need the local database too: `go test ./...`

## Host with Docker

```
docker compose up -d --build
```

- Serves on port 5656.
- The container restarts unless stopped. `/healthz` is the health check.
- Set `DATABASE_URL` to use another database, and `LOG_LEVEL` to change logging.

## Database

Postgres 18: Neon in production, `docker-compose.yml` locally.

- `users`, `sessions`: logins. Passwords are PBKDF2 hashes. A guest is a session with a name and no user.
- `rooms`, `room_events`: the event log of every room. After a restart, the server rebuilds the open rooms from it. Rooms idle for 24 hours are closed.

To make a user an admin:

```
UPDATE users SET is_admin = true WHERE lower(username) = lower('ana');
```

### Change the schema

1. Add a file to `internal/store/migrations/`, like `0002_add_email.sql`.
2. Start the server locally and run the tests.
3. Deploy. The server applies new files when it starts, in one transaction. If one fails, nothing changes and the server does not start.

Rules:

- Never change tables by hand, and never edit a file that ran in production. Fix it with a new file.
- During a deploy the old server still runs on the new schema. So add first and remove later: to drop or rename a column, first deploy code that does not use it.
- To apply migrations without a deploy: `DATABASE_URL=... go run ./cmd/server migrate`

## Behind a reverse proxy

The game uses WebSockets at `/ws`. The proxy must pass upgrade requests. Caddy does this by default:

```
example.com {
    reverse_proxy localhost:5656
}
```
