# Server

Go realtime server for Open Sovereign Chess.

## First gameplay milestone

Start with invite-only casual play:

- create a SQLite-backed room
- issue a long-lived anonymous user cookie when someone creates or joins
- share a room code or link
- allow two browsers to join
- persist player seat claims and move history for reconnects/server restarts
- keep only live websocket presence and broadcast channels in process memory

The web client will use the existing TypeScript rules engine for the first
playable version. The server should validate message shape, room membership,
turn ownership, and move sequence numbers, but it will not initially perform
full Sovereign Chess move validation. Treat this mode as casual/untrusted until
the Go rules implementation is connected to transactional move acceptance in
Phase 3. The isolated engine now exists in `internal/rules`; it is not yet used
by the live acceptance path. See [engine API, rule sources, intentional TypeScript
differences and benchmarks](internal/rules/README.md).

## Profile game list

`GET /api/me/games` returns active-game summaries for the current `osc_session`
identity. Games are included when the user owns a player seat or created the
room, even if the initial connection failed before claiming a seat. Watching a
game alone does not add it to the list. Claimed seats are durable, not online
presence counts.

Responses use `Cache-Control: private, no-store`. Missing, invalid, or expired
cookies return `{"games":[]}` without creating a session. The endpoint exposes
no opponent user IDs or move histories. Profile history remains a UI placeholder;
completion detection and results are not implemented yet.

## Later responsibilities

- completed match views and retention/cleanup policies
- authoritative Go move validation
- clocks
- basic matchmaking, if invite-only rooms are not enough
- accounts only when they unlock a concrete product need

## Suggested internal layout

```text
cmd/server/          process entrypoint, flags, and config
internal/httpapi/    HTTP routes, health checks, websocket upgrade handlers
internal/rooms/      live websocket presence and broadcasting
internal/protocol/   JSON message envelopes and payloads
internal/storage/    SQLite persistence for users, sessions, games, seats, moves
internal/rules/      pure Go engine (not yet wired into move acceptance)
```

Keep the server small and authoritative over room state. Avoid distributed
presence, queues, Redis, ratings, and account systems until the simple room flow
needs them.

## Persistence

SQLite is used for game and anonymous-session persistence backend. Configure the database location with either
`-db` or `OSC_DB_PATH`:

```sh
OSC_DB_PATH=/var/lib/osc/osc.db /srv/osc-server/server
```

Anonymous users are durable browser/device users. The server stores users and
session token hashes in SQLite, then sends an `HttpOnly` `osc_session` cookie.
Seat ownership is stored in `game_seats`; disconnecting does not free a player
seat, so reloading or reconnecting from the same browser restores the same seat.

Database failures are errors; there is no in-memory fallback.

Integration tests use temporary SQLite files and real anonymous users/sessions,
including restart, identity/seat recovery, action ordering, and rejection checks.
From the repository root:

```sh
go test ./apps/server/...
go test -race ./apps/server/...
```
