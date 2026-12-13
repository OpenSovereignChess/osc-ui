# SQLite-only persistence and server-authoritative rules

## Goal and order

Maintain one authoritative Sovereign Chess rules implementation in Go. The browser
renders server-provided positions and legal actions instead of executing game rules.
Optimize for a solo developer: one server, SQLite, readable code, and a responsive UI.

**First milestone: remove the alternate Go in-memory persistence implementations.**
Do not begin the rules port or change gameplay behavior as part of that cleanup.

## Tracking progress

- `[ ]` = not complete; `[x]` = implemented and verified.
- Work through phases in order. Check a phase off only when its exit criteria pass.
- Check individual tasks as they land; add a completion date and commit/reference
  to the completion log below. Record scope changes under Decisions.
- This document is a plan, not a claim that the future architecture already exists.

| Phase | Scope | Complete |
| --- | --- | --- |
| 1 | SQLite-only persistence and tests | [x] |
| 2 | Pure Go rules engine and correctness tests | [x] |
| 3 | Authoritative move acceptance and durable position state | [x] |
| 4 | Online frontend consumes authoritative snapshots | [x] |
| 5 | Server-backed analysis and removal of TypeScript rules | [x] |
| 6 | Remaining game rules and completion features (opening color choice deferred) | [x] |

## Decisions

- SQLite is the only implementation of durable game and anonymous-session storage.
- Live WebSocket connections, send channels, and presence remain in memory. These
  are transient resources, not a second game database; restart/reconnect restores
  durable seats and games from SQLite.
- Keep `apps/server/internal`: this is conventional Go naming with compiler-enforced
  import restrictions. Packages below it can be imported only from within the
  `apps/server` directory tree. Renaming it to `src` or `lib` would remove that
  boundary without simplifying the application.
- Keep small consumer-owned interfaces where useful for dependency direction and
  focused failure tests. One production backend does not require deleting every
  interface or introducing a replacement abstraction framework.
- Keep the TypeScript engine temporarily as a migration reference and for existing
  consumers, not as a permanently maintained second rules engine.
- Full current-position updates precede board diffs; server-confirmed moves precede
  optimistic moves; server-backed analysis precedes WebAssembly.
- No Redis, additional service, ORM, generic repository framework, or authoritative
  in-memory position cache is needed for this plan.
- Phase 2 implements atomic defection-and-king-move in the pure engine now because
  the own-color-square exception is validation-critical. Its protocol/UI workflow
  remains for later phases. Opening color choice and draw/game lifecycle features
  remain deferred. Complete engine state uses versioned JSON, not setup FEN.
- Phase 3 converts schema-0/1 legacy histories through Go, preserving original
  records, rooms, seats and sessions. A read-only preflight shares the startup
  migration's conversion logic. Incompatible games are deleted at startup, with
  cascading moves/seats; users and sessions remain intact. Database errors roll
  back the entire migration. Keep a pre-migration backup for history requests to
  support@playsovereignchess.com; missing-room pages carry a temporary recovery
  notice. No games are frozen and no moves are skipped. This supersedes the
  earlier abort-on-incompatibility and read-only legacy policies.
  Deployment inventory/backup instructions are in
  [the rollout guide](server-rules-rollout.md).
- Phase 3 brings forward a minimal setup-snapshot/notation rendering bridge from
  Phase 4 to avoid executing incompatible Go-accepted actions in TypeScript.
  WebSocket `?rules=1` gates bridge-capable clients. Legal hints/status remain
  temporary TS consumers; this does not complete Phase 4. Compound defection
  remains unexposed by the deployed action protocol and incomplete actions reject.
- Phase 4 adds server-generated presentation previews to legal options. A dropped
  piece can stay visually at its destination while pending, but confirmed board
  state, turn/control, history and telemetry change only on server acceptance.
  Full authoritative snapshots remain the update protocol; previews are not a
  second browser rules engine or authoritative board diffs. Explicit rook and
  compound-defection destinations are exposed as complete, labeled actions now;
  a dedicated staged defection interaction remains optional follow-up work.
  See [the online snapshot contract](online-snapshots.md) for protocol, recovery,
  deployment ordering, verification and latency/payload baselines.
- The official expanded rules preserve castling eligibility after a stationary
  defection. Rights track physical unmoved kings/rooks, including neutral rooks;
  castling uses currently controlled eligible rooks. Specification-based fixes
  and intentional TypeScript differences are documented in
  `apps/server/internal/rules/README.md`.
- Phase 5 keeps analysis stateless: the browser returns the complete Go state
  for each action and caches visited views for navigation. FEN remains a
  shareable setup, with defaults for older links missing trailing fields.
  Editor imports validate format in Go and can load incomplete drafts; analysis
  validates that a draft is playable. Local board edits clear castling rights
  on export. See the [analysis API](../../apps/server/README.md#analysis-and-editor).
- Analysis bounds request size and concurrent work. At current traffic levels,
  there is no separate requests-per-second budget.
- Phase 6 keeps the current opening seat-to-color assignment. Opening color
  choice is deferred. [The online completion rules](../game-rules.md#online-game-completion)
  define automatic draws at threefold repetition and 50 moves per side without
  a pawn move or capture, and which dead positions can be proven.

## Starting point before Phase 1

- `apps/server/cmd/server/main.go` already opens SQLite and explicitly supplies it
  for both rooms and anonymous sessions. This is primarily cleanup of alternate
  constructors and tests, not a production storage migration.
- `apps/server/internal/rooms/memory.go` duplicates durable game behavior.
- `apps/server/internal/storage/memory_sessions.go` duplicates session storage.
- `rooms.NewStore()`, `httpapi.NewHandler()`, and `NewHandlerWithRooms(...)` currently
  allow implicit in-memory dependencies. Many tests use these paths.
- SQLite move acceptance checks membership, turn, sequence, and basic action shape;
  it does not yet validate Sovereign Chess legality.
- The browser executes accepted actions and replays history through `@osc/rules`.

## Phase 1 — Remove alternate Go persistence implementations

### Tasks

- [x] Make dependencies explicit: use `rooms.NewStore(repo)` and
  `httpapi.NewHandler(roomStore, sessions)` (or equally clear required-dependency
  constructors). Remove zero-argument/default-memory alternatives and update callers.
- [x] Keep database opening/closing in `cmd/server/main.go` and test setup, not in
  constructors. A database failure must not silently fall back to memory.
- [x] Add small SQLite test fixtures using `t.TempDir()` database files and
  `t.Cleanup`. Seed real anonymous users/sessions before referencing their IDs;
  the old tests' arbitrary user strings do not satisfy SQLite foreign keys.
- [x] Move room integration tests to external `package rooms_test` where they need
  to import `storage`, because `storage` already imports `rooms`. Avoid an import
  cycle or moving production interfaces just to support test setup.
- [x] Migrate room, HTTP, room-entry, and profile-list tests to SQLite fixtures.
  Preserve behavioral coverage rather than merely removing tests with memory usage.
- [x] Keep tiny test-local failure stubs/wrappers for explicit error-path tests;
  do not replace the deleted backend with a new full fake repository.
- [x] Relocate the still-used `ValidateMoveShape` helper out of `rooms/memory.go`
  before deleting that file. Keep its behavior unchanged in this phase.
- [x] Delete `MemoryRepository`, `MemorySessions`, their constructors, and helpers
  that become unused. Remove the `rooms` turn-toggle helper if only memory used it.
- [x] Retain `rooms.Store` live-client bookkeeping, channel synchronization, and
  durable-seat semantics. Do not persist sockets or clear seats on disconnect.
- [x] Verify restart persistence, cookie-based identity recovery, seat restoration,
  observers, move order, wrong-turn/sequence rejection, and rejected-action no-op behavior.
- [x] Update `apps/server/README.md` and architecture notes to describe SQLite-only
  persistence and explicit constructors. Reconcile the duplicated-memory follow-up
  in `docs/uncommitted-review-followups.md` without marking future rules work done.
- [x] Run `go test ./apps/server/...` and `go test -race ./apps/server/...` from the
  repository root. Check production startup with a temporary database path.

### Exit criteria

- [x] No production in-memory game/session repository or implicit fallback remains.
- [x] Tests exercise SQLite for durable behavior; only transient presence and
  focused error stubs remain in memory.
- [x] Public HTTP/WebSocket behavior and the existing SQLite schema are unchanged.
- [x] Existing persistence and server tests pass, including the race detector.

Keep this a bounded cleanup: no Go rules port, protocol redesign, large service
refactor, or frontend changes. Phase 1 removes the duplicate acceptance pipeline;
a new rules/service boundary is introduced only when Phase 3 needs it.

## Phase 2 — Implement the pure Go rules engine

- [x] Create `apps/server/internal/rules`, independent of transport, users, and SQL.
- [x] Define position, pieces, ownership/control, and typed actions. Allow the model
  to accommodate compound defection-and-king-move actions without implementing a
  general multi-step workflow system.
- [x] Implement setup, complete state serialization, movement/attacks, army control,
  legal actions, application, castling, promotion, defection, notation, and status.
- [x] Prefer readable board representation and resulting-position king-safety
  checks. Start with a 256-square array/bounded loops unless benchmarks justify
  bitboards or specialized pin/check optimizations.
- [x] Port useful TypeScript test scenarios; add specification-based tests from
  `docs/game-rules.md` and the expanded official rules linked by the site.
- [x] Add validation-critical regression tests: mandatory promotion, new-king safety,
  control changes exposing check, defection legality, castling with controlled rooks,
  captured-rook rights, and malformed actions.
- [x] Use differential tests against TypeScript where behavior should agree. Document
  intentional differences: existing TypeScript behavior is not the specification.
- [x] Benchmark initial and representative midgame legal-action generation.

**Exit: [x]** a deterministic, tested engine suitable for authoritative validation.
Do not call the port complete while it knowingly accepts illegal king exposure or
incomplete promotion. Broader rule/product features can remain for Phase 6.

Verified 2026-11-27: server tests/race detector/vet, specification regressions,
21 checked-in TypeScript differential fixtures (with explicit pin-filter fixes),
state/action fuzz smoke tests, and initial/midgame benchmarks. See
`apps/server/internal/rules/README.md` for API, sources, differences, commands and
baseline timings. No server acceptance, schema, protocol or frontend changes
were made; online games are not yet rules-authoritative.

## Phase 3 — Make server move acceptance authoritative

- [x] Introduce the smallest game-operation boundary needed to connect rules and
  SQLite. Keep rule logic in `rules`; do not put it in handlers or duplicate it
  between validation and persistence paths.
- [x] Persist complete current engine state alongside accepted action history.
  Include all legality-relevant state; a board-only FEN is not sufficient.
- [x] Add a versioned schema migration before altering existing databases; preserve
  current users, sessions, seats, and history.
- [x] In one transaction, check identity/seat, turn, and expected revision; load the
  position; validate/apply the action; save state, revision, and history.
- [x] Return structured rejection reasons. Rejections change no durable game state.
- [x] Broadcast accepted state only after commit. Test competing submissions against
  the same revision, transaction failure, restart, and reconnect.
- [x] Inspect existing histories before rollout. Decide whether incompatible legacy
  games are migrated, made read-only, restarted, or deleted with a notice.
  Rollout decision: explicitly approved deletion of incompatible games, retaining
  the immediate pre-migration backup for support/history requests; do not replay
  illegal histories.
- [x] Until Phase 4 removes browser execution, verify that supported accepted actions
  can still be consumed by the deployed client. Coordinate incompatible rule/action
  changes with the frontend rollout rather than leaving mismatched engines live.

**Exit: [x]** illegal client actions cannot change games; accepted games survive restart
without replaying the entire history on every action. SQLite remains authoritative;
no position cache is required initially.

Verified 2026-12-01: server tests/race detector/vet, migration and rollback regressions,
independent-connection revision conflicts, actual commit-failure no-broadcast tests,
restart/reconnect snapshot ordering, shared Go/browser compatibility fixtures,
frontend checks/tests/build, and a temporary-database production-binary real
WebSocket/restart smoke test. See [the rollout guide](server-rules-rollout.md) for
schema/state/revision contracts, local history inspection, legacy policy, coordinated
deployment, and the deliberately limited rendering bridge. No production data was
modified. Full server legal options, pending/stale-update handling and removal of
remaining browser rule-derived hints/status remain Phase 4 work.

## Phase 4 — Switch online play to server snapshots

- [x] Extend protocol messages with position revision, pieces, turn, ownership/control,
  check/status, last action, notation, and legal actions with promotion choices.
- [x] Send legal options with position updates, not on every selection. Explicit
  compound actions must not require browser-side rule interpretation.
- [x] Add an online session that consumes snapshots instead of executing actions
  through `apps/web/src/game/session/createLocalGameSession.ts` and `@osc/rules`.
- [x] Keep selection, drag, highlighting, orientation, and promotion presentation local.
- [x] Allow one pending submission, display pending feedback, and disable submissions
  while disconnected. Commit board state only on server acceptance.
- [x] Hold a dropped piece visually at its destination using a Go-generated pending
  preview; reconcile without a snap back on acceptance, restore confirmed state
  on rejection, and resynchronize uncertain outcomes after timeout/disconnect.
- [x] Include Go-generated history positions on initial load/reconnect, cache them
  for navigation, and append live updates without moving a historical cursor.
  Browsing disables submissions; returning to live restores current permissions.
- [x] Ignore stale revisions; refresh on revision mismatch and reconnect.
- [x] Test two players and observers, rejection recovery, reconnect, promotion,
  castling, defection, and out-of-order/stale updates.
- [x] Measure payload size, engine time, and end-to-end move latency before optimizing.

**Exit: [x]** online play needs no browser rules execution and remains responsive.
The existing framework-neutral board packages are unchanged.

Verified 2026-12-08: Go tests/race detector/vet; frontend checks/tests/build;
shared Go/browser fixtures; snapshot and pending/recovery regressions; real
WebSocket two-player/observer refresh/reconnect tests; and headless Chrome trusted
drag/click tests with 1,200 ms delayed confirmations/rejections, history browsing
and automatic reconnect, using a temporary database. Baselines and deployment
notes are in [the online snapshot contract](online-snapshots.md). Phase 5 remains
necessary for analysis/editor consumers and deletion of the TypeScript package.

## Phase 5 — Migrate analysis and delete TypeScript rules

- [x] Add a bounded, stateless analysis endpoint using the same Go engine. Validate
  supplied positions, cap request size and concurrency, and do not create durable
  rooms for analysis.
- [x] Cache visited analysis snapshots in the browser for instant history navigation.
  Keep free-form editor placement local; use Go for rule validation/evaluation.
- [x] Migrate FEN/setup validation, notation, promotion options, and rule-derived
  telemetry consumers. Inventory all `@osc/rules` imports before removal.
- [x] Keep small TypeScript rendering/protocol models and board-coordinate helpers;
  these are not a second rules engine.
- [x] Delete `packages/rules`, its workspace dependency/configuration, and obsolete
  browser replay code once no production consumers remain.
- [x] Verify online play, analysis, editor workflows, frontend checks, tests, and build.

**Exit: [x]** one maintained rules implementation in Go. Server-backed analysis explicitly
requires connectivity. Revisit a browser Go/WebAssembly build only if offline use
or measured analysis latency justifies the additional tooling.

## Phase 6 — Complete remaining rules and game lifecycle

- [ ] Deferred: implement opening color choice, keeping player identity separate
  from army color.
- [x] Expose defection-and-immediate-king-move end to end as complete labeled
  action options (brought forward to Phase 4). A dedicated staged interaction is
  optional UX follow-up, not a second rules implementation.
- [x] Audit checkmate and stalemate against all legal actions, including regime changes.
- [x] Persist completed results and prevent further actions after game completion.
- [x] Add agreed draws and resignation.
- [x] Define and implement the applicable traditional draw rules (repetition,
  move-count draws, dead positions) rather than blindly copying orthodox thresholds.
- [x] Add specification-based regression tests covering legal escapes, SQLite
  adjudication and migration, and online completion over WebSockets.

Validation-critical portions of these rules must be implemented earlier when needed
by Phase 2. This phase finishes the remaining interactions and lifecycle behavior,
not permission to ship knowingly illegal acceptance.

## Completion log

| Date | Task/phase | Commit or verification reference |
| --- | --- | --- |
| 2026-11-16 | Phase 1: SQLite-only persistence, explicit constructors, migrated tests and docs | `go test ./apps/server/...`; `go test -race ./apps/server/...`; regression tests in `httpapi/persistence_test.go` and `rooms/presence_test.go` |
| 2026-11-16 | Phase 1 production smoke verification | Built `./apps/server/cmd/server`; temporary-file SQLite startup/shutdown, HTTP create/list with cookie recovery after process restart, invalid database path fails fast; real WebSocket two-player/observer joins, rejected moves, ordered broadcasts, and cookie/seat/history recovery after process restart all passed. |
| 2026-11-27 | Phase 2: isolated pure Go rules engine, complete versioned state, typed/compound actions, specification and differential regressions | `go test ./apps/server/...`; `go test -race ./apps/server/...`; `go vet ./apps/server/...`; `internal/rules` tests and 21 regenerated TypeScript reference fixtures. |
| 2026-11-27 | Phase 2 fuzz/benchmark verification | `FuzzDecode` and `FuzzAction`, five seconds each with four workers; `BenchmarkLegalActions` three runs: initial 109–111 µs/op, midgame 283–286 µs/op on linux/amd64 i9-12900K; details in `apps/server/internal/rules/README.md`. |
| 2026-12-01 | Phase 3: authoritative transactional acceptance, complete current state, schema-2 migration, read-only legacy policy, ordered committed position broadcasts and client compatibility bridge | `go test ./apps/server/...`; `go test -race ./apps/server/...`; `go vet ./apps/server/...`; `pnpm check`; `pnpm test` (174 tests); `pnpm build`; regressions in `storage/authoritative_test.go`, `storage/migrations_test.go`, `httpapi/authoritative_test.go`, `gameops/bridge_test.go` and web `session/serverBridge.test.ts`. |
| 2026-12-01 | Phase 3 rollout inspection and production-binary smoke verification | Available local `osc.db` inspected read-only (9 games, 47 moves), left unchanged; real WebSocket two-player/observer rejection and accepted snapshots, old-client gate, cookie/seat/history/position recovery after process restart, subsequent acceptance and refresh passed using a temporary database. See `server-rules-rollout.md`. |
| 2026-12-08 | Phase 4: explicit online snapshots/options, presentation-only pending previews, stale/rejection/reconnect recovery and independent history cursor | `go test ./apps/server/...`; `go test -race ./apps/server/...`; `go vet ./apps/server/...`; `pnpm check`; `pnpm test`; `pnpm build`; `gameops/snapshot_test.go`, `httpapi/snapshot_socket_test.go`, `storage/compound_test.go`, and web `createOnlineGameSession.test.ts`. |
| 2026-12-08 | Phase 4 browser and performance verification | Headless Chrome trusted drag/click with 1,200 ms delayed acceptance/rejection, two players/observer, historical cursor and automatic reconnect; temporary SQLite only. Snapshot benchmarks and 20-move real-WebSocket measurements recorded in `online-snapshots.md`. |
| 2026-12-11 | Phase 5: bounded analysis, server-validated setup imports, cached history, and TypeScript engine removal | `go test ./apps/server/...`; `go test -race ./apps/server/...`; `go vet ./apps/server/...`; `pnpm check`; `pnpm lint`; `pnpm test` (169 tests); `pnpm build`; regressions in `httpapi/analysis_test.go`, web `analysis/createAnalysisSession.test.ts`, and `rules/fen.test.ts`. |
| 2026-12-11 | Phase 5 browser verification | Headless Chromium against the static build and a Go server with temporary SQLite: analysis drag, cached navigation, controlled-rook castling, compound defection, promotion and connection failure/retry; editor placement/drag/erase, draft import and FEN round-trip; two online players and an observer received a real move and reload restored history. |
| 2026-12-12 | Phase 6: online game completion, draw rules and schema-3 backfill; opening choice deferred | `go test ./apps/server/...`; `go test -race ./apps/server/...`; `go vet ./apps/server/...`; `pnpm check`; `pnpm lint`; `pnpm test`; `pnpm build`. Regressions in `rules/draw_test.go`, `rules/status_test.go`, `storage/lifecycle_test.go`, `httpapi/lifecycle_test.go` and `createOnlineGameSession.test.ts`. |
| 2026-12-12 | Phase 6 browser verification | Headless Chromium, static build and a Go server with temporary SQLite: two players and observer, draw offer surviving reload, agreed draw while observer browsed history, completed-game reload, resignation, and automatic threefold repetition with the triggering move in history. |
