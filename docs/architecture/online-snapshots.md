# Online snapshot contract (Phase 4)

Online play uses `createOnlineGameSession.ts`. It never parses setup FEN, executes
an action, generates legal destinations, evaluates control/check/status, or asks
the TypeScript engine for promotion, castling or defection options. The local
session and TypeScript engine were removed in Phase 5. Analysis uses the same
Go engine through the [stateless analysis endpoint](../../apps/server/README.md#analysis-and-editor).
Shared modules can still import that package; online initialization starts with
an empty board and performs no browser rules calls.

## Wire contract

Connect to `/api/rooms/{code}/ws?rules=2`. Deploy the server before the frontend:
the Phase 3 server rejects version 2. The new server also accepts `rules=1` and
retains `position.fen` for the deployed Phase 3 rendering bridge. No database or
engine-state schema migration is needed for Phase 4.

`room_state.position` and `move_applied.position` contain:

- `revision`: current committed revision, equal to `room_state.seq`/move `seq`;
- `pieces`: square -> `{color, role}` (the full confirmed board);
- `turn`, `owned`, `controlled`: player seats remain distinct from army colors;
- `check`: checked king square, omitted when not checked;
- `status`: `ongoing`, `check`, `checkmate`, or `stalemate`;
- `turnElapsedMs`, when the live turn start is known;
  the display advances the server's elapsed sample using a monotonic clock;
- `lastAction` and `notation`, when available;
- `legalActions`: all options for the side to move, omitted when empty.

An option contains `action`, an optional server-generated `label` for special
buttons, and a presentation-only `preview`. The action is the complete
`make_move` payload, including `seq=revision+1`. Promotion choices are separate
explicit actions. Castles identify `rook`; atomic defections identify `kingTo`
when necessary. The browser sends the chosen action, never a partially completed
regime change. The generic Actions panel offers the compound options with their
Go-generated notation; a dedicated staged interaction can be added separately.

`preview` maps affected squares to rendered pieces or `null` (remove). It is
computed by Go from the legal resulting position. It handles captures, king
promotion/removal, rook relocation and compound defections without browser rule
interpretation. This is **not** an authoritative board-diff protocol: accepted
updates always contain the full position.

`room_state.initialPosition` and each historical move's `position` contain the
same display data, without legal options/previews. History is reconstructed in
Go and checked against the saved current state. Damaged history can disable
navigation/capture totals without disabling live play. Compound action fields
are recovered from existing `action_json`, not new SQLite columns.

## Interaction and recovery

- Selection, dragging, hints, orientation, promotion presentation and cached
  history navigation stay local. Selecting a piece makes no server request.
- One action can be pending. The board holds the server-provided preview at the
  destination, with a pending badge and disabled submissions. Confirmed pieces,
  turn/control/status, history, captures and clock ownership remain unchanged.
- A pawn also remains visually at its drop square while choosing a promotion;
  the browser does not guess its promoted role or resulting regime.
- Acceptance atomically replaces presentation with the confirmed snapshot.
  A matching rejection restores confirmed presentation and displays its reason;
  unrelated/late rejections do not cancel a different action.
- Duplicate/older revisions do not append history or regress room metadata.
  A revision gap or matching revision-mismatch rejection requests `join_room`
  for a fresh snapshot and blocks submissions until it arrives. An equal-revision
  snapshot queued before a submission cannot acknowledge that pending action.
- An eight-second pending timeout means *uncertain outcome*, not rejection: clear
  the preview and request a snapshot before allowing another action. If a refresh
  does not return within ten seconds, close/reconnect the socket.
- Disconnect clears transient pending/promotion state and disables input. Automatic
  reconnect backs off from one to ten seconds and waits for `room_state` before
  enabling play. Replaced sockets' queued events are ignored.
- Browsing disables submissions. Live updates append independently without moving
  a historical cursor, including across reconnect when that position is available.
  Returning to live restores current permissions.

SQLite remains authoritative; these browser caches are display/history caches,
not alternate rules or durable game stores.

## Completion and draw offers (Phase 6)

The live `position.game` contains a lifecycle `version`, an optional `drawOffer`
seat, and an optional `result` with a reason, completion time and winning seat
(omitted for a draw).
Completed positions have no legal options. History positions omit `game` and
still describe the board at that ply.

Clients send `game_command` with `version=game.version+1` and one of `offer_draw`,
`accept_draw`, `decline_draw`, or `resign` in `kind`. A committed command broadcasts
`game_updated` with `{seq, game}` at the same position revision. A move advances
both revisions and carries its committed `game` in `move_applied.position`,
including any automatic draw triggered by that move.
`game_rejected` contains `version`, `code` and `reason`. The client shares its
single in-flight action and timeout recovery between moves and commands.
Completed results reach all clients, including observers browsing history.

Schema 3 adds durable offers, draw counters, and results alongside complete board
state. Startup backfills draw counters for active schema-2 rooms from verified
move history and adjudicates each saved current position. It does not truncate
previously accepted history. If historical actions are unavailable or inconsistent
but the saved position is valid, draw tracking starts at the saved position.
Existing completed games with no recorded result stay completed. The wire additions
are compatible with `rules=2`; stop old server processes before migrating and use
the new frontend to display and submit lifecycle actions.

## Verification and baseline (2026-12-08)

Checked-in tests cover snapshot/action/preview round-trips, Go/browser fixtures
(including the Go-only pin correction and compound defection), prohibited browser
rules calls, pending/rejection/timeout handling, observer/turn permissions, stale
updates, history browsing and reconnect. The real RFC6455 integration test uses
two players and an observer over HTTP/WebSocket with temporary SQLite storage.

```sh
go test ./apps/server/...
go test -race ./apps/server/...
go vet ./apps/server/...
go test ./apps/server/internal/gameops -run '^$' -bench BenchmarkSnapshot -benchmem -count=3
go test ./apps/server/internal/httpapi -run TestSnapshotReal -v
pnpm check
pnpm test
pnpm build
```

Local linux/amd64, i9-12900K baseline, before any payload/engine optimization:

| Measurement | Result |
| --- | ---: |
| Initial full snapshot generation, including legal options/previews | 178–194 µs/op |
| Representative midgame snapshot generation | 277–282 µs/op |
| Initial position JSON (without room/history envelope) | 7,078 bytes |
| Midgame position JSON (without room/history envelope) | 4,685 bytes |
| Initial `room_state`, including initial history position | 12,025 bytes |
| Maximum `move_applied` in the 20-move socket test | 11,953 bytes |
| Send through committed SQLite acceptance to receipt on all three local sockets | approximately 7.2 ms/move average |

These are local development measurements, not production network or paint-latency
promises. Full snapshots remain small enough here; no cache, compression or
specialized engine optimization was introduced.

A headless Chrome smoke test used trusted drag/click events, separate player and
observer cookie contexts, a production Go binary, the web dev server, and only a
temporary database. With inbound acceptance/rejection delivery delayed 1,200 ms,
the dropped piece stayed at its destination; rejection restored the origin and
acceptance did not snap back. Also verified peer updates, click-to-move, historical
cursor preservation, automatic reconnect/seat/history recovery and no browser
runtime exceptions. No production database was opened or modified.
