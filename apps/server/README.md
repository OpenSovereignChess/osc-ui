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

Move acceptance is authoritative: SQLite checks the durable seat and expected
revision, then `internal/gameops` adapts the action to `internal/rules`. One
transaction saves the complete versioned engine position, revision/turn, typed
action and notation. Rejections are durable no-ops. Accepted position updates
are broadcast only after commit, ordered with reconnect snapshots.

Online play renders complete server snapshots and legal options without executing
browser rules. Pending moves use server-generated presentation previews, while
confirmed state changes only on acceptance. See the
[engine API and intentional TypeScript differences](internal/rules/README.md)
and [online snapshot contract](../../docs/architecture/online-snapshots.md).

Room WebSockets require an `Origin` that exactly matches a frontend origin in
`OSC_WS_ORIGINS` (or `-ws-origins`). Supply a comma-separated list of HTTP(S)
origins, with scheme and port where applicable, and no trailing slash. The
server defaults to `http://localhost:4321,http://127.0.0.1:4321` for local
development. The included systemd unit sets `https://playsovereignchess.com`;
set the production frontend origin explicitly when deploying without that unit.

## Analysis and editor

`POST /api/analysis` takes `application/json` and needs no cookie or room:

| Request body | Response |
| --- | --- |
| `{}` or `{"fen":"…"}` | `{state, position}` for the standard setup or a validated custom setup |
| `{"state":{…},"action":{…}}` | `{state, position}` after one legal action, using the same explicit action fields as online play |
| `{"editor":true,"fen":"…"}` | `{fen, pieces}` for a syntactically valid draft, including incomplete boards |

Treat `state` as an opaque, versioned value to send back for the next action.
Analysis applies the action to that supplied state; it does not use room
revision checks or require the online `seq` field.
`position` includes legal options, status and render pieces; after an action it
also includes the accepted action and notation. FEN is the shareable setup,
which may omit information needed to continue an exact position. Older FEN links
with omitted trailing fields get the setup defaults (`1 w b - 0`).

The endpoint is stateless. It allows at most 16 KiB per request and four
concurrent requests. A saturated endpoint returns
`429` with `Retry-After: 1`. Invalid positions/actions return `422` with `code`
and `message`. Deploy the server before the web client and route `/api/analysis`
to it if the reverse proxy lists API paths individually. Existing online clients
and the SQLite schema are unchanged.

Analysis requires a server connection to load or advance a position. The
browser can still browse positions it has already visited. The editor places,
moves, erases and exports pieces locally; FEN import uses the server. A loaded
setup keeps its metadata, with castling rights cleared after piece edits.

## Computer play

`POST /api/computer` accepts JSON and returns `{state, position}`. Send
`{"operation":"start"}` to start the standard game with the human as Player 1.
Send `{"operation":"human","state":{…},"action":{…}}` with one of the returned
legal actions (including its `seq`), then
`{"operation":"computer","state":{…}}` with the updated state to get the
computer's reply. Each accepted turn advances one ply. Pass `state` back
unchanged; it includes the full rules position and draw counters. The board
snapshot includes the last action, notation, and any result. Only an active
human turn returns legal options.

The endpoint uses no room, cookie, or database. The browser saves progress in
the tab's session storage. Requests are limited to 16 KiB and two concurrent
requests, independently of Analysis. Saturated requests return `429` with
`Retry-After: 1`. The bundled Caddyfile already proxies this endpoint; include
`/api/computer` if your proxy routes API paths individually.

## Profile game list

`GET /api/me/games` returns `games` (active summaries) and `completedGames` (results)
for the current `osc_session` identity. Active games are included when the user
owns a player seat or created the room. Completed games require a player seat.
Watching a game alone does not add it to either list. Claimed seats are durable,
not online presence counts.

Responses use `Cache-Control: private, no-store`. Missing, invalid, or expired
cookies return `{"games":[],"completedGames":[]}` without creating a session.
The endpoint exposes no opponent user IDs or move histories.

## Later responsibilities

- completed match views and retention/cleanup policies
- clocks
- basic matchmaking, if invite-only rooms are not enough
- accounts only when they unlock a concrete product need

## Suggested internal layout

```text
cmd/server/          process entrypoint, flags, and config
internal/httpapi/    HTTP routes, health checks, websocket upgrade handlers
internal/rooms/      live websocket presence and broadcasting
internal/protocol/   JSON message envelopes and payloads
internal/storage/    SQLite transactions, schema migrations and durable state
internal/gameops/    stateless protocol-to-rules action/position adapter
internal/computer/   weighted random move selection using the rules engine
internal/rules/      pure authoritative Go engine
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

Database failures are errors; there is no in-memory fallback or position cache.
Schema `PRAGMA user_version=2` adds complete `games.current_state` JSON plus
`moves.action_json` and notation. Opening an older database migrates atomically;
newer unsupported schemas fail closed. Legacy schema-0/1 games are converted by
replaying their original actions through Go, preserving rooms, seats, sessions,
metadata and original move fields for compatible games. Incompatible games are
deleted automatically, with cascading moves/seats; users and sessions are kept.
Database errors roll back the entire migration, including deletions. Keep the
immediate pre-migration backup for history requests to
support@playsovereignchess.com. Schema 3 adds durable game results and draw offers,
and initializes draw counters for existing active rooms.

Before deploying, back up the database and run the read-only preflight using the
same source revision as the new server:

```sh
go run ./apps/server/cmd/legacy-dry-run -db /path/to/pre-rollout-backup.db
```

The command requires an existing path (`-db` or `OSC_DB_PATH`), reports every game,
and exits nonzero if any game cannot convert. It does not modify the database.
Review the `FAIL` list: these games will be deleted at startup, not block it.
Starting the new server performs conversion and deletion automatically. See the
[rollout guide](../../docs/architecture/server-rules-rollout.md) for deployment
ordering, final preflight, failure handling and rollback precautions.

Online WebSocket clients use `/api/rooms/{code}/ws?rules=2`. The server also
accepts `rules=1` and retains `position.fen` for the Phase 3 bridge; other versions
receive HTTP 426. Deploy the server before the new frontend. `seq` is the current
position revision; a move submits `seq=current+1` (expected revision is the
submitted `seq-1`). Rejections contain `code`, human-readable `reason`, and the
submitted `seq`. `move_applied` includes notation and the full committed position;
`room_state` includes the current position and history. Live positions include
explicit pieces, turn, ownership/control, check/status and legal options with
promotion choices and presentation-only previews. Castles specify the physical
`rook`; compound defections specify `kingTo`. Incomplete stationary defection
still rejects when an immediate king move is required. Setup FEN is never used
as durable engine state.

Joining includes the initial position and a position for every accepted move.
Players and observers can browse cached history without changing the live game;
return to live before submitting a move. Missing or inconsistent history disables
navigation, not live play. These views are reconstructed from the existing action
log. See the [snapshot contract](../../docs/architecture/online-snapshots.md#completion-and-draw-offers-phase-6)
for game commands, results and the schema-3 backfill.

Integration tests use temporary SQLite files and real anonymous users/sessions,
including restart, identity/seat recovery, action ordering, and rejection checks.
From the repository root:

```sh
go test ./apps/server/...
go test -race ./apps/server/...
```
