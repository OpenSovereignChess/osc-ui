# The 15 Rules of Sovereign Chess

1. Unless otherwise stated, all rules of traditional chess apply.
2. Players always control the pieces which match the color of their king.
3. After the first player moves a White piece, the second player may choose to play as White -- taking the move -- or play as Black.
4. No piece may move more than eight squares in a single turn.
5. No piece may move onto a square of its own color.
6. Pawns move orthogonally (horizontally or vertically) and capture diagonally, as long as the movement is closer to at least one of the brown lines (designating the center of the board).
7. Pawns on the first or second ring of the board may move two squares away from the closest edge.
8. En passant capture is not allowed.
9. When a pawn moves into the middle 4x4 square, it must promote to a higher piece of the same color (which may be a king).
10. If a pawn promotes to a king, the original king is immediately removed from the board.
11. While a player's controlled piece is on a square of color, they control the pieces of that color, except for those which match the color of the opponent's king.
12. Players may only capture pieces controlled by the other player.
13. Only one square of each color may be occupied at a time.
14. A player may castle with pieces that are controlled by the player, by moving the king to any open square directly between itself and a rook, and moving the rook to the adjacent square on the other side.
15. A player may replace their king with a king of a different color they control, which constitutes their move -- unless this leaves the king on a square of its own color, in which case it must then make a move.

Notes:
- The brown lines, mentioned in rule #6, run horizontally and vertically along the centers of the board dividing the board into four equally-sized quadrants.

## Online game completion

The [expanded Sovereign Chess rules](https://www.infinitepigames.com/sc-rules)
include regime changes when determining mate or stalemate and allow a draw by
agreement. Rule 1 carries over traditional rules where the variant is silent.
The site adapts [FIDE Laws of Chess, articles 5 and 9](https://handbook.fide.com/chapter/E012023):
the thresholds at which tournament players can claim a draw end online games
automatically.

- **Checkmate and stalemate:** a side has no legal action, including castling,
  every promotion choice, and stationary and compound defections. In check, the
  other player wins. Otherwise the game is drawn. Mate takes precedence over
  automatic draws.
- **Agreement and resignation:** after both players have moved, either may
  offer a draw. Only the other player can accept or decline; their next accepted
  move also declines the offer. A player can resign at any time once both
  seats are filled. The opponent wins by resignation.
- **Repetition:** the game is drawn when an accepted action produces the same
  position for the third time. Position identity includes the board, side to
  move, regimes and physical castling rights, including still-eligible neutral
  rooks. Control follows from the board and regimes. There is no en passant
  right, and a stationary defection does not use up a king's castling right.
- **Move count:** the game is drawn after 50 moves per player without a pawn
  move or a capture (100 plies). Castling and a noncapturing defection each
  count as one quiet ply. Pawn moves (including any promotion) and captures
  (including during compound defection) reset the count.
- **Dead positions:** the server automatically draws bare kings, and positions
  with only permanently locked neutral material when no mating arrangement
  exists around those pieces. Even bare kings can sometimes give check from
  an opponent's color square, so the check geometry must be considered.
  Orthodox insufficient-material tables do not apply to armies that can
  change hands. The server does not solve general mate reachability for other
  material configurations or for one side on resignation; players can agree
  to a draw in unusual blocked positions the automatic test does not recognize.

The move that triggers an automatic draw is recorded in the move history.
These rules apply to online rooms. Analysis remains a position sandbox, including
after a position at which an online game would have ended. Online opening color
choice (rule 3) is deferred.
