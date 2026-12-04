# Phase 3: authoritative acceptance rollout

## Durable state and revision contract

`storage.SQLite.ApplyMove` is the only durable move-acceptance path. An immediate
SQLite write transaction reads the game and durable seat, checks read-only/status,
expected revision and turn, decodes the complete current engine state, and calls
`gameops.Apply`. That stateless adapter translates the deployed coordinate/color
protocol into a typed `rules.Action`; all legality remains in `rules.Apply`.

The transaction inserts the original protocol action, complete typed `action_json`
(including the resolved physical castling rook), and Go notation, then updates
`games.current_state`, `seq`, turn and timestamp. The engine JSON has its own state
version and includes ownership, ply and physical king/rook rights. Setup FEN is
**not** the durable representation. Acceptance never replays historical actions.
Stored turn/revision must agree with the engine state or the operation fails closed.

The existing `seq` field is the position revision: clients submit `seq=current+1`,
so their expected current revision is `seq-1`. One of two submissions against the
same revision can commit. Immediate transactions also serialize independent SQLite
connections without deferred write-upgrade races. No authoritative position cache
or new persistence backend is introduced.

`rooms.Store` serializes commit-to-broadcast and snapshot-to-send ordering using a
small operation mutex, separate from the live-client/channel mutex. It does not
cache games. Only committed actions broadcast; rejected/failed transactions send
no accepted update. Snapshot reads use a single read transaction for coherent
revision, history, seats and position. One live server remains the deployment model;
cross-process presence/broadcast distribution is not supported.

Rejections contain `code`, `reason`, and submitted `seq`. Identity/turn/revision
codes include `not_player`, `wrong_turn`, `revision_mismatch`, `legacy_read_only`,
and `game_inactive`; pure-engine `RuleError.Code` values describe illegal actions.
Malformed/unknown action fields produce `malformed_action`. Unexpected database
failures produce `internal_error`, not a fake sequence conflict.

## Legacy policy and inspection

Schema version 0 denotes the original unversioned database (version 1 is also
accepted as the original schema). Version 2 is installed in one migration
transaction before serving requests. DDL, state initialization, read-only notices
and `PRAGMA user_version=2` either all commit or all roll back. Unsupported newer
versions fail startup. There is no deletion, automatic restart, or speculative
replay of old games.

- A pristine game (`seq=0`, player1 turn, no history) receives `rules.Initial()`.
- Every other legacy game keeps its users, sessions, seats, status, timestamps and
  history unchanged, has no authoritative current position, and receives an
  explicit read-only notice. This includes histories that look legal: their
  original acceptance never enforced the complete legality contract.
- Legacy games remain in their owners'/creators' lists. Joining restores durable
  seats, but the web session disables play, displays the notice, and does not
  replay an unvalidated history. Raw historical entries remain in `room_state`
  and SQLite. A richer legacy-history viewer is not part of this phase.
- Users create a new room to resume play. No legacy game is silently repurposed.

On 2026-12-01, a **read-only inspection of the available local `osc.db`**, not a
production deployment, found schema version 0, 9 active games, 47 historical
moves, 8 nonempty histories (1–17 plies), and 1 pristine game. Samples included
normal actions and promotions, including king promotion. The database was left
unchanged. No production database was available or modified. Before deployment,
repeat the inventory on the actual target database, for example:

```sql
PRAGMA user_version;
SELECT status, seq, COUNT(*) FROM games GROUP BY status, seq;
SELECT kind, promotion, COUNT(*) FROM moves GROUP BY kind, promotion;
SELECT COUNT(*) FROM games g WHERE seq = 0 AND turn_seat = 'player1'
  AND NOT EXISTS (SELECT 1 FROM moves m WHERE m.game_id = g.id);
```

## Coordinated browser/server deployment

Go deliberately fixes TypeScript legality and castling/regime behavior. Continuing
to execute accepted actions through the old TS engine can throw, truncate replay,
or move the wrong physical rook. Phase 3 therefore brings forward **only a small
rendering compatibility bridge** from Phase 4:

- `room_state.position.fen` is the current client-readable six-field setup view.
  `initialPosition.fen` and each `moves[].position.fen` provide historical views.
- `move_applied.position.fen` is the committed resulting view; `notation` comes
  from Go. New updates append to the browser's cached history.
- The web session installs the server setup view directly for accepted moves and
  reconnects. It never validates/applies those actions through TS and never needs
  to replay history to restore the board. Offline/local consumers retain their
  old execution path pending Phases 4–5.
- `/api/rooms/{code}/ws?rules=1` declares bridge support. Older clients without the
  marker receive HTTP 426 and must refresh. This is a compatibility gate, not a
  security credential; legality never relies on it.
- Compound defection is not added to the wire protocol yet. A stationary defection
  that requires an immediate king move is rejected atomically, never half-applied.

Deploy the new browser assets first (they tolerate old server messages during the
transition), then stop **all** old server processes, make a consistent SQLite
backup (SQLite backup API or CLI `.backup`, including WAL contents), inventory the
target database, and start the new server. Refresh/reconnect old tabs. Verify the
migration and a new two-player/observer game, rejection, restart and seat recovery.
Never run the old acceptance binary against a schema-2 database: it would bypass
state updates and legality. Rollback to a backup is only safe before new writes;
after play resumes use a forward fix or a reviewed recovery preserving new data.

This bridge is not Phase 4 completion. Legal destinations, promotion menus,
castle/defection options and check/status telemetry still come from TS, may omit
Go-legal actions or suggest server-rejected actions, and are non-authoritative.
Capture telemetry is rebuilt by reading the supplied historical boards, without
TS move execution. If historical positions are unavailable, capture history is
marked unavailable rather than displayed as a partial list. Phase 4 must replace
the remaining TS consumers with server legal options/status, implement pending/
disconnect and stale-revision handling, and measure payload/latency.

## Online history navigation

Each join/refresh reconstructs historical views in Go from the initial position
and ordered `moves.action_json`. Reconstruction checks revisions, seats and the
complete final state against `games.current_state`; it never replaces that saved
state or runs during move acceptance. No additional migration is needed: schema 2
already stores the actions required for reconstruction.

The browser caches the supplied positions. First/previous/next, move selection and
Return to live require no requests or TS rule execution. Browsing disables move
submission and hides the live turn timer. Incoming moves extend history and update
the live revision without moving a historical cursor; a cursor already at live
continues following updates. Reload/reconnect opens at the current live position.

If history is missing, invalid or inconsistent, `historyUnavailableReason` explains
why navigation is unavailable. The saved current position and live play remain
available; partial reconstructed history is never published. Legacy read-only
histories remain unvalidated and are not reconstructed.

## Verification

```sh
go test ./apps/server/...
go test -race ./apps/server/...
go vet ./apps/server/...
pnpm check
pnpm test
pnpm build
```

Regression coverage includes:

- real pre-versioning SQLite migration, history/session/seat preservation, explicit
  read-only behavior, pristine initialization, idempotence, rollback of partial
  DDL, and unsupported-schema startup failure;
- illegal and malformed moves as durable no-ops, mandatory/new-king promotion,
  castling rights and typed rook history, full-state restart, corrupted-state
  fail-closed behavior, and acceptance without history replay;
- competing same-revision submissions through independent database connections;
- history insert, position update, and actual deferred-FK **commit** failures,
  including no broadcast and unchanged history/current position/timestamps;
- concurrent reconnect snapshots and post-commit broadcasts staying ordered;
- historical positions surviving restart, malformed/inconsistent history leaving
  the live snapshot usable, and legacy histories remaining unreconstructed;
- handler rejection codes, old-client gating, cookie/seat/history recovery;
- five shared Go-generated/browser-consumed snapshot fixtures: opening, controlled
  rook castle, king promotion, defection and a Go-legal action the old TS engine
  rejects. Browser tests forbid TS execution during restoration/navigation and
  verify independent history/live cursors, captures, permissions and live updates.

A temporary-database production-binary smoke test on 2026-12-01 also verified real
WebSocket joins for both players and an observer, illegal/wrong-turn/observer
rejections, identical accepted position updates, HTTP 426 for old clients, process
restart with original cookies, restored seats/history/position, subsequent move
acceptance and refresh snapshots. The original local database was not used for it.
