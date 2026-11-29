package rules

// toward compares distance to the brown line between files/ranks 7 and 8.
// Crossing that line does not reduce distance; pawns may not oscillate across it.
func toward(from, to int) bool { return abs(2*to-15) < abs(2*from-15) }

func (p Position) geometry(from, to Square, role Role, capture bool) bool {
	if !from.Valid() || !to.Valid() || from == to {
		return false
	}
	dx, dy := to.File()-from.File(), to.Rank()-from.Rank()
	ax, ay := abs(dx), abs(dy)
	switch role {
	case King:
		return ax <= 1 && ay <= 1
	case Knight:
		return ax == 1 && ay == 2 || ax == 2 && ay == 1
	case Pawn:
		if capture {
			return ax == 1 && ay == 1 && (toward(from.File(), to.File()) || toward(from.Rank(), to.Rank()))
		}
		if ax+ay == 1 {
			return toward(from.File(), to.File()) || toward(from.Rank(), to.Rank())
		}
		if ax+ay != 2 || ax != 0 && ay != 0 {
			return false
		}
		// A double step must be away from a closest edge. At a tied corner,
		// both inward axes qualify. Previous pawn moves do not affect eligibility.
		distances := [4]int{from.File(), 15 - from.File(), from.Rank(), 15 - from.Rank()}
		closest := 16
		for _, d := range distances {
			if d < closest {
				closest = d
			}
		}
		if closest > 1 {
			return false
		}
		allowed := dx == 2 && distances[0] == closest || dx == -2 && distances[1] == closest || dy == 2 && distances[2] == closest || dy == -2 && distances[3] == closest
		mid := square(from.File()+sign(dx), from.Rank()+sign(dy))
		return allowed && p.Board[mid].Role == Empty
	case Bishop:
		if ax != ay {
			return false
		}
	case Rook:
		if ax != 0 && ay != 0 {
			return false
		}
	case Queen:
		if ax != ay && ax != 0 && ay != 0 {
			return false
		}
	default:
		return false
	}
	if ax > 8 || ay > 8 {
		return false
	}
	sx, sy := sign(dx), sign(dy)
	for f, r := from.File()+sx, from.Rank()+sy; f != to.File() || r != to.Rank(); f, r = f+sx, r+sy {
		if p.Board[square(f, r)].Role != Empty {
			return false
		}
	}
	return true
}

// InCheck uses attacks, not the attacker's legal moves (pinned pieces still
// attack). Ownership is always recomputed after the full candidate action.
func (p Position) InCheck(side Side) bool {
	k, ok := p.KingSquare(side)
	if !ok {
		return false
	}
	owners := p.Controllers()
	for s, pc := range p.Board {
		if pc.Role == Empty || !pc.Color.valid() || owners[pc.Color] != int(side.Other()) || pc.Color == SquareColor(k) {
			continue
		}
		if p.geometry(Square(s), k, pc.Role, true) {
			return true
		}
	}
	return false
}

// destination enforces landing/capture rules using control before the move.
// Only landing is restricted: sliders may pass over forbidden empty squares.
func (p Position) destination(from, to Square, pc Piece, removedKing Square) error {
	if !from.Valid() || !to.Valid() || from == to {
		return illegal("invalid_square")
	}
	c := SquareColor(to)
	if c == pc.Color {
		return illegal("own_color_square")
	}
	if c != NoColor {
		for s, other := range p.Board {
			if other.Role != Empty && Square(s) != from && Square(s) != to && Square(s) != removedKing && SquareColor(Square(s)) == c {
				return illegal("occupied_color")
			}
		}
	}
	target := p.Board[to]
	if target.Role != Empty {
		if target.Role == King {
			return illegal("king_capture")
		}
		if !p.Controls(p.Turn.Other(), target.Color) {
			return illegal("not_enemy")
		}
	}
	return nil
}
