# Pure Sovereign Chess engine

`rules` is a deterministic value-based Go implementation for **two players**.
It imports only the standard library. Phase 2 added the pure engine; Phase 3
connects it to transactional SQLite acceptance through `internal/gameops`, without
adding transport or persistence dependencies to this package.

## API

- `Initial()` supplies the 112-piece standard setup.
- `ParseFEN` imports the repository's **six-field setup FEN**. `BoardFEN` exports
  only placement. Neither is a durable-state format.
- `Position.Encode()` / `Decode` round-trip a version-1 JSON state containing
  all 256 squares, player-to-color ownership, turn, ply, both physical kings'
  unmoved flags, and every eligible physical rook (including neutral rooks).
  Control is derived from placement and ownership, never independently cached.
- `Validate` checks structural invariants for custom positions: distinct owned
  colors, exactly one king for each player, valid pieces, no unpromoted central
  pawns, no own-color occupancy or duplicate occupied control colors, and
  coherent rook rights. It does not prove historical reachability. Custom
  setups must explicitly provide castling rights; they default to none.
- `Moving`, `Castling`, and `Defecting` construct typed, explicitly tagged
  actions. `DecodeAction` checks JSON shape, required fields, unknown fields,
  bounds and extraneous payloads. Promotion is mandatory on every pawn entry
  into the central 4×4; legal actions contain each of the five choices.
- `Apply` validates once, applies the whole action, recomputes control and checks
  the resulting king's safety. An error returns the original position unchanged.
  `IsLegal` and `LegalActions` use the same candidate application logic.
- `InCheck`, `Status`, and `Notation` include regime changes. `Status` considers
  castles, promotions and defections, not just ordinary moves.
  `StatusAndLegalActions` returns both in one generation pass for snapshot
  consumers, keeping completion-rule logic inside the engine.

Squares are integers (`a1=0`, `p16=255`), deliberately not bytes: out-of-range
input must not wrap. Use `ParseSquare` and `Square.String` for coordinates.
Colors/roles/sides are typed numeric enums; `Player1=0`, `Player2=1` identify
players, while `Owned` identifies their current army colors. Zero `Piece` is
empty. A 256-square array and bounded loops favor clarity over bitboards.

Positions contain no shared mutable storage. Action payloads contain pointers;
callers should treat submitted/returned actions as immutable. The only compound
operation is an atomic defection with `KingTo` when the king itself occupies the
chosen color's square. There is no half-completed turn or workflow state.

## Rule sources and interpretations

Sources reviewed on 2026-11-27:

- [`docs/game-rules.md`](../../../../docs/game-rules.md), the 15 rules.
- [Official expanded rules](https://www.infinitepigames.com/sc-rules), especially
  pages 2–3 (Movement of Pawns, Squares of Color, Regime Change, Castling,
  Escaping Check, Becoming Sovereign). The site's four image pages also include
  a separate four-player Royale variant on page 4; that variant is not implemented.

The expanded rules explicitly allow a double pawn step after previous movement,
control chains, castling with an unmoved controlled rook, and defection without
losing an unmoved king's castling eligibility. Regime changes can escape check
but cannot expose the new king. Test scenarios cover these requirements.

Traditional horizontal castling is retained; both pieces must be unmoved, all
intervening squares empty, and neither king transit nor final position may be
attacked. Each physical piece must stay within the eight-square movement limit.
Final landing/color restrictions apply to **both** pieces. King movement or
replacement revokes that king's right; merely changing its color does not.
Rook movement and capture revoke that physical rook's right permanently.

A pawn's move/capture must strictly reduce distance to at least one center line;
crossing a line with equal distance does not qualify. At a corner with equally
close edges, either inward axis qualifies for the two-step option. Sliders may
pass over forbidden empty color squares, but cannot land there. Rootless control
cycles remain neutral. Owned colors cannot be overridden by square occupancy.

Opening color choice, draw-history rules, resignation/agreement and durable
completion are deliberately deferred to later phases. The compound defection is
implemented in the engine now because accepting a stationary own-color king
would be illegal. Phase 4 exposes complete compound options through the online
snapshot protocol and generic Actions panel; no browser rule inference is needed.

## TypeScript comparison and intentional differences

`testdata/generate-reference.mjs` captures normal legal-action sets, sample
resulting placement/turn/ownership/ply/check and notation from `packages/rules`.
Go tests use the checked-in output without a Node dependency. Regenerate with:

```sh
node --experimental-transform-types apps/server/internal/rules/testdata/generate-reference.mjs
```

There are 21 fixtures: a 16-ply deterministic opening plus king, pin, control
capture, control-chain and promotion scenarios. The pin fixture explicitly lists
four extra specification-legal Go moves: TS's directional pin ray rejects moving
toward/capturing the pinner even when the king remains protected. No mismatch is
silently filtered out of the comparison.

Other deliberate corrections are covered by specification regressions rather
than treating TypeScript as authoritative:

- Missing promotion is rejected; non-king promotion may legally block/capture a
  check. Promotion to king checks safety **after** removing the old king and
  changing ownership, including formerly friendly pieces becoming opponents.
- All normal moves are tested on their resulting board/control, not a pin/check
  shortcut. Control acquisition can stop a checking army immediately.
- Defection is validated, including new-king safety, loss of former ownership,
  and its mandatory immediate king move when necessary.
- Castling chooses currently controlled eligible rooks dynamically, removes
  captured-rook rights, updates control and enforces both pieces' landing rules.
- Ordinary adjacent king moves are distinct from castling in actions/notation.
- Pawn double steps follow the closest edge, including tied edges, rather than
  TS's corner-file precedence. The central promotion box includes all 16 squares.
- Kings cannot be captured. Status includes all regime-change escape options.
- FEN/state/action parsing is strict; partial FENs and invalid analysis boards
  accepted by some TypeScript tests are not valid authoritative positions.

Phase 3 deploys these authoritative validation fixes with a small rendering
snapshot bridge: accepted positions and notation come from Go, never TS replay.
TypeScript still supplies temporary legal hints, which may omit valid Go actions
or suggest actions the server rejects; Phase 4 removes that discrepancy. Compound
defection is still not exposed by the online action protocol. See the
[rollout guide](../../../../docs/architecture/server-rules-rollout.md).

## Verification and baseline

From the repository root:

```sh
go test ./apps/server/...
go test -race ./apps/server/...
go vet ./apps/server/...
go test ./apps/server/internal/rules -run '^$' -bench BenchmarkLegalActions -benchmem
go test ./apps/server/internal/rules -run '^$' -fuzz '^FuzzDecode$' -fuzztime=5s -parallel=4
go test ./apps/server/internal/rules -run '^$' -fuzz '^FuzzAction$' -fuzztime=5s -parallel=4
```

Tests include mandatory/new-king promotion safety, post-regime control changes,
compound defection, controlled/captured/moved rook rights, colored-square
castling, malformed actions, versioned state round-trips, checkmate/stalemate,
notation, and eight deterministic up-to-80-ply trajectories checking every generated
action for validity and resulting king safety. Fuzz targets exercise state and
action decoding/application.

Baseline (Go 1.26.4, linux/amd64, Intel i9-12900K, three runs):

| Legal actions | Time/op | Bytes/op | Allocs/op |
| --- | ---: | ---: | ---: |
| Initial | 109–111 µs | 4,568 | 91 |
| Midgame with control chains/check | 283–286 µs | 7,224 | 228 |

These are local engine timings, not server latency promises. No bitboard or
pin-specific optimization is justified by this baseline.
