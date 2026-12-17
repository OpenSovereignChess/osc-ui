package rules

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"
)

const (
	repetitionsToDraw = 3
	quietPliesToDraw  = 2 * 50
)

// DrawHistory counts positions in the current pawn/capture-free stretch. A
// noncapturing pawn move advances toward the center and cannot be reversed;
// captures and promotions cannot restore the previous material and pawn layout.
type DrawHistory struct {
	QuietPlies int            `json:"quietPlies"`
	Counts     map[string]int `json:"counts"`
}

func NewDrawHistory(p Position) DrawHistory {
	return DrawHistory{Counts: map[string]int{p.repetitionKey(): 1}}
}

func (h *DrawHistory) Record(before Position, action Action, after Position) {
	if before.resetsMoveCount(action) {
		*h = NewDrawHistory(after)
		return
	}
	h.QuietPlies++
	h.Counts[after.repetitionKey()]++
}

func (h DrawHistory) Current(p Position) (repetitions, quietPlies int) {
	return h.Counts[p.repetitionKey()], h.QuietPlies
}

// ValidFor checks structural consistency for draw history carried by a client.
// It cannot certify that the counts came from a particular sequence of moves.
func (h DrawHistory) ValidFor(p Position) bool {
	if h.QuietPlies < 0 || h.QuietPlies > quietPliesToDraw ||
		uint64(h.QuietPlies) > p.Ply || len(h.Counts) > h.QuietPlies+1 {
		return false
	}
	current := p.repetitionKey()
	if h.Counts[current] < 1 {
		return false
	}
	total := 0
	for key, count := range h.Counts {
		if len(key) != sha256.Size*2 || strings.ContainsFunc(key, func(c rune) bool {
			return !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f')
		}) || count < 1 || count > repetitionsToDraw ||
			(count == repetitionsToDraw && key != current) {
			return false
		}
		total += count
	}
	return total == h.QuietPlies+1
}

func AutomaticDraw(repetitions, quietPlies int) string {
	switch {
	case repetitions >= repetitionsToDraw:
		return "repetition"
	case quietPlies >= quietPliesToDraw:
		return "move_count"
	default:
		return ""
	}
}

func (p Position) resetsMoveCount(action Action) bool {
	switch action.Kind {
	case MoveAction:
		return p.Board[action.Move.From].Role == Pawn || p.Board[action.Move.To].Role != Empty
	case DefectAction:
		return action.Defection.KingTo != nil && p.Board[*action.Defection.KingTo].Role != Empty
	default:
		return false
	}
}

// No en passant state exists. Control is entirely determined by board and
// ownership. Keep rights for neutral rooks, since they can become controlled.
// A right is irrelevant if no eligible king and rook can ever share a castle:
// without using up its right, neither piece can change its square.
func (p Position) repetitionKey() string {
	var data [259]byte
	data[0], data[1], data[2] = byte(p.Turn), byte(p.Owned[0]), byte(p.Owned[1])
	var kings [2]Square
	for side, unmoved := range p.UnmovedKings {
		if unmoved {
			kings[side], _ = p.KingSquare(Side(side))
		}
	}
	for s, piece := range p.Board {
		data[s+3] = byte(piece.Color)<<3 | byte(piece.Role)
		if !p.UnmovedRooks[s] {
			continue
		}
		rook := Square(s)
		for side, king := range kings {
			if p.UnmovedKings[side] && king.Rank() == rook.Rank() && abs(king.File()-rook.File()) >= 2 {
				data[side+1] |= 0x80
				data[s+3] |= 0x80
			}
		}
	}
	key := sha256.Sum256(data[:])
	return hex.EncodeToString(key[:])
}

// DeadPosition proves draws with bare kings or exclusively locked neutral
// material. It does not assume any orthodox minor-piece material table.
func (p Position) DeadPosition() bool {
	var material, locked [colorCount]bool
	for s, piece := range p.Board {
		if piece.Role == Empty || piece.Role == King {
			continue
		}
		if piece.Color == p.Owned[0] || piece.Color == p.Owned[1] {
			return false
		}
		material[piece.Color] = true
		locked[SquareColor(Square(s))] = true
	}
	hasMaterial := false
	owners := p.Controllers()
	for color := White; color < colorCount; color++ {
		if !material[color] {
			continue
		}
		// All non-king pieces must be neutral, and each of their colors
		// must have a control square occupied by another such piece.
		// None can be the first to gain control: its other square is
		// blocked, and no neutral piece can move or be captured.
		if owners[color] >= 0 || !locked[color] {
			return false
		}
		hasMaterial = true
	}
	if !hasMaterial {
		// Even asymmetric king checks have an escape on an empty board.
		return true
	}

	for s, piece := range p.Board {
		if piece.Role == King {
			p.Board[s] = Piece{}
		}
	}
	p.UnmovedKings = [2]bool{}
	p.Turn = Player2
	// Locked pieces can block king escapes. Rule out every possible mating
	// geometry with these fixed obstacles, even ones unreachable from here.
	// The checking king must be adjacent and on the defender's color square:
	// otherwise the checking king would itself have been left in check.
	for from, piece := range p.Board {
		defender := SquareColor(Square(from))
		if piece.Role != Empty || defender == NoColor || material[defender] {
			continue
		}
		for attacker := White; attacker < colorCount; attacker++ {
			if attacker == defender || material[attacker] {
				continue
			}
			p.Owned = [2]Color{attacker, defender}
			p.Board[from] = Piece{attacker, King}
			for to, target := range p.Board {
				if target.Role != Empty || !p.geometry(Square(from), Square(to), King, true) {
					continue
				}
				p.Board[to] = Piece{defender, King}
				mate := p.Validate() == nil && p.InCheck(Player2) && len(p.LegalActions()) == 0
				p.Board[to] = Piece{}
				if mate {
					return false
				}
			}
			p.Board[from] = Piece{}
		}
	}
	return true
}
