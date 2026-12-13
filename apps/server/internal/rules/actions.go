package rules

import "math"

func (a Action) validateShape() error {
	switch a.Kind {
	case MoveAction:
		if a.Move == nil || a.Castle != nil || a.Defection != nil || !a.Move.From.Valid() || !a.Move.To.Valid() || a.Move.From == a.Move.To || a.Move.Promotion != Empty && !a.Move.Promotion.promotion() {
			return illegal("malformed_action")
		}
	case CastleAction:
		if a.Castle == nil || a.Move != nil || a.Defection != nil || !a.Castle.From.Valid() || !a.Castle.To.Valid() || !a.Castle.Rook.Valid() || a.Castle.From == a.Castle.To {
			return illegal("malformed_action")
		}
	case DefectAction:
		if a.Defection == nil || a.Move != nil || a.Castle != nil || !a.Defection.Color.valid() || a.Defection.KingTo != nil && !a.Defection.KingTo.Valid() {
			return illegal("malformed_action")
		}
	default:
		return illegal("unknown_action")
	}
	return nil
}

func (p Position) normal(m Move) (Position, error) {
	pc := p.Board[m.From]
	if pc.Role == Empty || !p.Controls(p.Turn, pc.Color) {
		return p, illegal("not_controlled")
	}
	removedKing := Square(-1)
	if pc.Role == Pawn && m.Promotion == King {
		removedKing, _ = p.KingSquare(p.Turn)
	}
	if err := p.destination(m.From, m.To, pc, removedKing); err != nil {
		return p, err
	}
	if !p.geometry(m.From, m.To, pc.Role, p.Board[m.To].Role != Empty) {
		return p, illegal("movement")
	}
	promotes := pc.Role == Pawn && promotionSquare(m.To)
	if promotes && !m.Promotion.promotion() {
		return p, illegal("promotion_required")
	}
	if !promotes && m.Promotion != Empty {
		return p, illegal("unexpected_promotion")
	}
	next := p
	next.Board[m.From] = Piece{}
	next.UnmovedRooks[m.From], next.UnmovedRooks[m.To] = false, false
	if pc.Role == King {
		next.UnmovedKings[p.Turn] = false
	}
	if m.Promotion != Empty {
		pc.Role = m.Promotion
		if m.Promotion == King {
			k, _ := p.KingSquare(p.Turn)
			next.Board[k] = Piece{}
			next.Owned[p.Turn] = pc.Color
			next.UnmovedKings[p.Turn] = false
		}
	}
	next.Board[m.To] = pc
	if next.InCheck(p.Turn) {
		return p, illegal("king_exposed")
	}
	return next, nil
}

func (p Position) castle(c Castle) (Position, error) {
	king, ok := p.KingSquare(p.Turn)
	rook := p.Board[c.Rook]
	if !ok || c.From != king || !p.UnmovedKings[p.Turn] || !p.UnmovedRooks[c.Rook] || rook.Role != Rook || !p.Controls(p.Turn, rook.Color) {
		return p, illegal("castling_rights")
	}
	if king.Rank() != c.Rook.Rank() || c.To.Rank() != king.Rank() {
		return p, illegal("castling_rank")
	}
	dir := sign(c.Rook.File() - king.File())
	if dir == 0 || sign(c.To.File()-king.File()) != dir || abs(c.To.File()-king.File()) >= abs(c.Rook.File()-king.File()) {
		return p, illegal("castling_destination")
	}
	rookTo := Square(int(c.To) - dir)
	if abs(c.To.File()-king.File()) > 8 || abs(rookTo.File()-c.Rook.File()) > 8 {
		return p, illegal("castling_range")
	}
	for s := Square(int(king) + dir); s != c.Rook; s = Square(int(s) + dir) {
		if p.Board[s].Role != Empty {
			return p, illegal("castling_blocked")
		}
	}
	if p.InCheck(p.Turn) {
		return p, illegal("castling_in_check")
	}
	// Remove the old king for every transit attack test so it cannot shield
	// its own path. Transit control changes are included in the safety test.
	for s := Square(int(king) + dir); ; s = Square(int(s) + dir) {
		transit := p
		transit.Board[king] = Piece{}
		transit.Board[s] = p.Board[king]
		if transit.InCheck(p.Turn) {
			return p, illegal("castling_through_check")
		}
		if s == c.To {
			break
		}
	}
	next := p
	next.Board[king], next.Board[c.Rook] = Piece{}, Piece{}
	next.Board[c.To], next.Board[rookTo] = p.Board[king], rook
	next.UnmovedKings[p.Turn] = false
	next.UnmovedRooks[c.Rook] = false
	if err := next.Validate(); err != nil {
		return p, err
	}
	if next.InCheck(p.Turn) {
		return p, illegal("king_exposed")
	}
	return next, nil
}

func (p Position) defect(d Defection) (Position, error) {
	if d.Color == p.Owned[p.Turn] || !p.Controls(p.Turn, d.Color) {
		return p, illegal("defection_color")
	}
	k, _ := p.KingSquare(p.Turn)
	next := p
	next.Owned[p.Turn] = d.Color
	next.Board[k] = Piece{d.Color, King}
	if SquareColor(k) == d.Color {
		if d.KingTo == nil {
			return p, illegal("defection_move_required")
		}
		// The temporary own-color square is never exposed as a valid position.
		return next.normal(Move{From: k, To: *d.KingTo})
	}
	if d.KingTo != nil {
		return p, illegal("unexpected_defection_move")
	}
	if next.InCheck(p.Turn) {
		return p, illegal("king_exposed")
	}
	return next, nil
}

func (p Position) candidate(a Action) (Position, error) {
	switch a.Kind {
	case MoveAction:
		return p.normal(*a.Move)
	case CastleAction:
		return p.castle(*a.Castle)
	case DefectAction:
		return p.defect(*a.Defection)
	default:
		return p, illegal("unknown_action")
	}
}

// Apply is the authoritative validation entry point. Rejections return the
// original position, including turn, ply, ownership and every castling right.
func (p Position) Apply(a Action) (Position, error) {
	if err := p.Validate(); err != nil {
		return p, err
	}
	if err := a.validateShape(); err != nil {
		return p, err
	}
	if p.Ply == math.MaxUint64 {
		return p, illegal("ply_overflow")
	}
	next, err := p.candidate(a)
	if err != nil {
		return p, err
	}
	next.Turn = p.Turn.Other()
	next.Ply = p.Ply + 1
	return next, nil
}
func (p Position) IsLegal(a Action) bool { _, err := p.Apply(a); return err == nil }

// LegalActions is deterministic: board order, destination order, promotion
// role order, then castles and defections in color order. No maps or caches.
func (p Position) LegalActions() []Action {
	if p.Validate() != nil || p.Ply == math.MaxUint64 {
		return nil
	}
	actions := make([]Action, 0, 64)
	owners := p.Controllers()
	add := func(a Action) {
		if _, err := p.candidate(a); err == nil {
			actions = append(actions, a)
		}
	}
	for from, pc := range p.Board {
		if pc.Role == Empty || owners[pc.Color] != int(p.Turn) {
			continue
		}
		for to := Square(0); to < 256; to++ {
			if !p.geometry(Square(from), to, pc.Role, p.Board[to].Role != Empty) {
				continue
			}
			if pc.Role == Pawn && promotionSquare(to) {
				for role := Knight; role <= King; role++ {
					add(Moving(Square(from), to, role))
				}
			} else {
				add(Moving(Square(from), to, Empty))
			}
		}
	}
	k, _ := p.KingSquare(p.Turn)
	if p.UnmovedKings[p.Turn] {
		for rook, pc := range p.Board {
			if pc.Role != Rook || !p.UnmovedRooks[rook] || owners[pc.Color] != int(p.Turn) || Square(rook).Rank() != k.Rank() {
				continue
			}
			dir := sign(Square(rook).File() - k.File())
			if dir == 0 {
				continue
			}
			for to := Square(int(k) + dir); to != Square(rook); to = Square(int(to) + dir) {
				add(Castling(k, to, Square(rook)))
			}
		}
	}
	for color := White; color < colorCount; color++ {
		if color == p.Owned[p.Turn] || owners[color] != int(p.Turn) {
			continue
		}
		if SquareColor(k) == color {
			for dy := -1; dy <= 1; dy++ {
				for dx := -1; dx <= 1; dx++ {
					if (dx != 0 || dy != 0) && onBoard(k.File()+dx, k.Rank()+dy) {
						to := square(k.File()+dx, k.Rank()+dy)
						add(Defecting(color, &to))
					}
				}
			}
		} else {
			add(Defecting(color, nil))
		}
	}
	return actions
}

type Status string

const (
	Ongoing   Status = "ongoing"
	Check     Status = "check"
	Checkmate Status = "checkmate"
	Stalemate Status = "stalemate"
)

// Status describes the board and includes all legal regime changes. Online
// results also consider draw history and commands outside the move sequence.
func (p Position) Status() Status {
	status, _ := p.StatusAndLegalActions()
	return status
}

// StatusAndLegalActions lets snapshot consumers obtain both without generating
// legal actions twice or duplicating completion-rule logic outside this package.
func (p Position) StatusAndLegalActions() (Status, []Action) {
	actions := p.LegalActions()
	check := p.InCheck(p.Turn)
	if len(actions) == 0 {
		if check {
			return Checkmate, actions
		}
		return Stalemate, actions
	}
	if check {
		return Check, actions
	}
	return Ongoing, actions
}
