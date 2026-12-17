# Play against computer: MVP plan

Add a casual **Play against computer** option to the Play page. Keep the
existing create/join flow for live opponents. Use the Go rules engine over
stateless HTTP and save one game per tab so a refresh preserves progress.
Computer games never create rooms or appear in **My Games**.

## Player experience

- **Play against computer** opens a dedicated board at `/play/computer`. Start
  from the standard position, with the human playing first and one computer
  difficulty. No account or invitation is required.
- Use the existing board, legal move indicators, action controls, and move
  notation. Both sides can use all legal Sovereign Chess actions, including
  castling, all promotion choices, and compound defections.
- Show the accepted human move immediately, then show **Computer is thinking**
  and disable board moves until its reply arrives. If the request fails, keep
  the accepted move visible and offer **Retry**. If the human move request
  itself fails, leave the last confirmed board intact and let the player retry.
- Apply the same board-based endings as live play: checkmate, stalemate,
  dead position, automatic threefold repetition, and the 50-move rule. Show
  the result and stop requesting moves as soon as the game ends. Offer
  **New game**; confirm before replacing an unfinished game.
- Defer side selection, clocks, difficulty settings, undo, draw offers,
  custom setups, and a game archive.

## Save the tab, not a database record

Use `sessionStorage` on the computer route. It covers refresh and same-tab
navigation without creating a saved-games feature. Save a versioned record
after each server-confirmed action, including the encoded position, draw
history, current board view and result, and compact move records for notation.
Earlier moves remain listed after a reload; historical board snapshots are
kept only in memory.
Use the full rules state: setup FEN alone loses information such as physical
castling rights, and the current position alone cannot establish repetition.

Restore the last confirmed position on reload. If it is the computer's turn,
request its reply again; if it is the human's turn or the game is over, render
the saved state. Keep the result visible on reload until the player starts a new
game or the tab's session ends. There is no cross-device recovery or archive.
If browser storage is unavailable, let the user play and tell them refresh
will lose progress. If a save is corrupt or incompatible, explain that it
couldn't be restored and offer a new game.

**Comparable products:** Lichess's [regular computer-game setup stores the
game at creation](https://github.com/lichess-org/lila/blob/master/modules/setup/src/main/Processor.scala),
while its [Analysis practice mode is described as unsaved](https://lichess.org/forum/lichess-feedback/after-starting-a-game-vs-stockfish-id-appreciate-the-option-to-end-the-game-without-resigning).
[Chess.com documents](https://support.chess.com/en/articles/8609271-can-i-save-my-games-against-the-bots)
that completed bot games of at least four plies are automatically saved to
private Game History, with a manual save option for shorter games. That
documentation does not establish in-progress browser refresh behavior. For
this feature, refresh recovery and game history are separate decisions.

## HTTP and package boundaries

- Add a stateless endpoint such as `POST /api/computer` with three operations:
  start, apply a human action, and make a computer action. Start returns the
  initial state and view. Each subsequent request carries the last server
  state and returns one accepted action with updated state, notation, view,
  and any result. Keeping the two turns separate lets the browser save the
  human move before the reply starts. There is no WebSocket: the only update
  the browser needs is the response to a request it initiated.
- Follow the [Analysis handler](../../apps/server/internal/httpapi/analysis.go)
  for state decoding, structured errors, body limits, and concurrency
  limits. Validate the operation, side to move, position, draw counters, and
  action; reject moves on terminal positions. Treat the browser-carried state
  as untrusted input. This private, unranked mode doesn't need tamper-proof
  history; its state is never used for online games.
- Put the computer player in
  `apps/server/internal/computer`. Give it a small Go interface along the
  lines of `ChooseAction(ctx, position, rng)` returning a `rules.Action` or no
  move. It depends on `internal/rules` and the standard library. HTTP, wire
  types, browser session handling, and persistence stay outside the package.
  This lets a future service reuse the bot and rules without taking the room
  server with it.
- Use `internal/gameops` for wire actions, notation, and board views. Extract
  the shared board-result decision from
  [`storage/lifecycle.go`](../../apps/server/internal/storage/lifecycle.go)
  so computer and online play use the same adjudication and precedence.
  Keep SQLite transactions and room-only commands in the existing online path.
- Add a computer session in `apps/web/src/game/computer`, using
  [Analysis's session](../../apps/web/src/game/analysis/createAnalysisSession.ts)
  as the model for request and cancellation handling. Allow one request in
  flight and discard responses if the game was replaced or the page unmounted.
  A retried computer request can choose a different move if no reply was
  accepted; only one reply enters the displayed and saved game.

## Computer move selection

Generate candidates with `rules.LegalActions` and evaluate positions with
`rules.Apply`. Draw randomly with weights: a better score means a higher
chance of selection, and every legal action keeps a nonzero chance. Use a
seedable random source so tests can verify weighting without flaky outcomes.

Start with these tunable signals:

| Signal | Proposed first pass |
| --- | --- |
| Capture | Reward the value of an opponent piece taken by the action. Use pawn 1, knight/bishop 3, rook 5, queen 9. |
| Gain control of an army | Reward the combined value of the surviving non-king pieces the bot gains control of. Give this twice the weight of capturing the same material. |
| Lose control of an army | Penalize the combined value of the surviving non-king pieces the bot loses control of, at the same doubled weight. Include armies the opponent can take away on their next turn in the reply risk. |
| Material safety | Penalize pieces the opponent can physically capture on their next turn. Count control losses separately so the same piece isn't charged twice. |
| Check | Give a small bonus when the resulting position puts the opponent's king in check. |

Use `rules.Position.Controllers` before and after each action to detect changes
in control, including indirect changes through control chains and regime
changes. An uncontested army of a rook and two pawns is worth a 14-point
control gain; capturing a queen is worth 9 points. An army with no surviving
non-king pieces adds no bonus or penalty.

For each candidate, add capture value, twice the value of armies gained, and
a one-point check bonus; subtract twice the value of armies lost. Then
subtract the worst loss from any single legal opponent reply: the value of
pieces captured plus twice the value of surviving pieces lost through changes
in control. This is a one-reply safety check, with no attempt to price
recaptures or longer exchanges. Give each action weight
`1 + score - lowest score`.

The selector evaluates up to 8,192 replies. On the reference benchmark
(i9-12900K), the opening evaluated 400 replies in about 5 ms and a
32-ply middlegame evaluated 5,381 replies in about 49 ms. If the reply scan
reaches the budget, sample using
the cheaper scores (capture, check, and immediate control changes) for **all**
actions so move enumeration order does not decide which moves get the safety
penalty. Bound computer work separately so it doesn't monopolize resources
shared with Analysis or live play.

## Implementation and acceptance

1. Build the selector and test that it always returns legal actions, including
   variant-specific actions. Use fixed positions to verify the capture, check,
   and immediate-loss preferences. Verify that gaining control outweighs
   capturing the same material, and that losing control lowers the score even
   without a capture, including when an opponent reply can take control away.
   Verify that the budget fallback can still make a legal move.
2. Add the HTTP operations and shared adjudication. Verify that bad state,
   illegal moves, and wrong-turn operations are rejected; each successful
   request advances exactly one ply; and terminal positions never trigger a
   bot reply. Cover repetition and move-count across round trips.
3. Wire the Play page, board session, and tab save. Verify reload on the
   human turn, while the computer reply is pending, and after the result.
   Verify retry and new-game behavior under slow or failed requests.
4. Confirm that computer play creates no database records, opens no room
   socket, and never appears in **My Games**. Regression-test create/join and
   the existing online game results.
