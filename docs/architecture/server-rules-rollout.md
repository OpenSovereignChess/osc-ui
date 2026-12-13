# Phase 3: authoritative acceptance rollout

This records the Phase 3 transition to schema 2. Current servers also apply the
[Phase 6 schema-3 migration](online-snapshots.md#completion-and-draw-offers-phase-6)
at startup, after legacy conversion when needed.

## Durable state and revision contract

`storage.SQLite.ApplyMove` is the only durable move-acceptance path. An immediate
SQLite write transaction reads the game and durable seat, checks status,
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
codes include `not_player`, `wrong_turn`, `revision_mismatch`,
and `game_inactive`; pure-engine `RuleError.Code` values describe illegal actions.
Malformed/unknown action fields produce `malformed_action`. Unexpected database
failures produce `internal_error`, not a fake sequence conflict.

## Legacy conversion and inspection

Schema version 0 denotes the original unversioned database (version 1 is also
accepted as the original schema). Keep the target at **version 2**, which already
identifies the authoritative-state schema; no intermediate version-1 deployment
is needed. `storage.OpenSQLite` migrates before the HTTP listener starts. DDL,
conversion of compatible games, deletion of incompatible games, and
`PRAGMA user_version=2` commit in one transaction or all roll back on database errors. Unsupported newer versions fail startup. Once at version 2,
startup checks the version without replaying games.

The migration adds `games.current_state`, `moves.action_json`, and
`moves.notation`. No legacy read-only column or mode is created.

- Every game is reconstructed from `rules.Initial()` and its ordered original
  protocol actions using `gameops.Apply`, exactly as used for new move acceptance.
  A pristine game therefore receives the initial state without any replay steps.
- Conversion validates contiguous revisions, player turns, every action, and the
  final revision/turn against the saved game metadata. It saves complete engine
  JSON (including physical castling rights), typed actions and Go notation.
- Compatible games retain their seats, status, timestamps and original move
  fields. Active games continue in their existing rooms with restored seats and
  browsable history. Completed games retain their existing status.
- **Games that fail rules/history conversion are deleted automatically at
  startup**, along with their moves and seats. Users and sessions are preserved.
  The preflight identifies every affected room and offending move or metadata;
  startup logs rooms marked for deletion on commit. No moves are skipped and no
  games are frozen or restarted. Database/read/write errors still abort startup
  and roll back the entire migration, including deletions and DDL.
- Keep a consistent pre-migration backup for history requests sent to
  **support@playsovereignchess.com**. Recover requested history from a separate
  copy of that backup; do not restore incompatible games into the live database.
  Missing-room links show a 404-style page with a prominent temporary rules-update
  and history-recovery notice. Remove the notice after the recovery period.

### Dry run versus actual conversion

Build the read-only preflight command from the same source revision as the server:

```sh
go build -o /tmp/osc-legacy-dry-run ./apps/server/cmd/legacy-dry-run
/tmp/osc-legacy-dry-run -db /path/to/pre-rollout-backup.db
# Alternatively: go run ./apps/server/cmd/legacy-dry-run -db /path/to/backup.db
```

`-db` accepts an existing filesystem path; `OSC_DB_PATH` is also supported. There
is deliberately no default path. The command opens SQLite with `mode=ro` and
`query_only`, reads one coherent transaction (including WAL), and never calls the
startup initializer. It prints `OK`/`FAIL` for each game and exits nonzero on any
conversion or database failure. `FAIL` games are explicitly marked for deletion
at startup; review this list even though their failure will not block migration.
It cannot create a missing database, delete games, write converted state or update
the schema version.

The startup migration calls the **same conversion implementation**, but writes
its results inside the migration transaction. There is no second apply command:
starting the new server against the existing version-0/1 database performs the
actual conversion. The dry run checks Go compatibility, not equality with every
historical TypeScript rendering; manually review important games if that matters.
A successful conversion does not prove the old server enforced the rules.

A database already at version 2 is not reconverted. If an earlier Phase 3 build
already froze games, this deployment does not unfreeze that database: use its
pre-rollout backup only if no newer writes would be lost, or arrange a reviewed
forward recovery. The preflight explicitly reports that schema 2 has no pending
legacy migration.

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
target database, and run the final dry run on that backup while the old server
remains stopped. An earlier rehearsal is useful, but further old-server moves can
invalidate it. Review the final `FAIL` list and proceed only if you accept deleting
those games and have retained the backup for support requests. Database/open
errors must be resolved before proceeding. Then start the new server against the **original database path** (`-db` or `OSC_DB_PATH`); startup
performs the actual migration. Refresh/reconnect old tabs. Verify schema version 2,
continuation/history of converted games, missing-room pages for deleted games,
and a new two-player/observer game,
rejection, restart and seat recovery. Post-migration checks should show version 2
and zero rows missing converted data:

```sql
PRAGMA user_version;
SELECT COUNT(*) FROM games WHERE current_state IS NULL;
SELECT COUNT(*) FROM moves WHERE action_json IS NULL OR notation = '';
```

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
available; partial reconstructed history is never published. Converted legacy
games use the same history reconstruction as games created after deployment.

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

- real version-0/1 SQLite conversion, complete state and historical views,
  history/session/seat/metadata preservation, continued play after restart,
  pristine initialization, idempotence, all-game failure reports, deletion of
  incompatible histories with cascading moves/seats, rollback of deletions,
  conversion writes and partial DDL, and unsupported-schema
  startup failure;
- read-only dry runs matching actual conversion results, preserving database/WAL
  bytes and schema, refusing to create missing files, and nonzero CLI failures;
- illegal and malformed moves as durable no-ops, mandatory/new-king promotion,
  castling rights and typed rook history, full-state restart, corrupted-state
  fail-closed behavior, and acceptance without history replay;
- competing same-revision submissions through independent database connections;
- history insert, position update, and actual deferred-FK **commit** failures,
  including no broadcast and unchanged history/current position/timestamps;
- concurrent reconnect snapshots and post-commit broadcasts staying ordered;
- historical positions surviving restart, malformed/inconsistent history leaving
  the live snapshot usable, and converted legacy histories remaining browsable;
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
