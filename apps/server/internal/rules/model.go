// Package rules implements two-player Sovereign Chess without transport or storage
// dependencies. Positions are values: applying an action never mutates its input.
package rules

import (
	"fmt"
	"strconv"
)

type Color uint16

const (
	NoColor Color = iota
	White
	Ash
	Slate
	Black
	Pink
	Red
	Orange
	Yellow
	Green
	Cyan
	Navy
	Violet
	colorCount
)

var colorNames = [...]string{"", "white", "ash", "slate", "black", "pink", "red", "orange", "yellow", "green", "cyan", "navy", "violet"}

const colorLetters = " wasbproygcnv"

func (c Color) String() string {
	if c >= colorCount {
		return "invalid"
	}
	return colorNames[c]
}
func (c Color) valid() bool { return c > NoColor && c < colorCount }

type Role uint8

const (
	Empty Role = iota
	Pawn
	Knight
	Bishop
	Rook
	Queen
	King
)
const roleLetters = " pnbrqk"

func (r Role) valid() bool     { return r >= Pawn && r <= King }
func (r Role) promotion() bool { return r >= Knight && r <= King }

type Side uint8

const (
	Player1 Side = iota
	Player2
)

func (s Side) Other() Side { return s ^ 1 }
func (s Side) valid() bool { return s <= Player2 }

// Square uses a1=0, p1=15, a16=240. Use int (not uint8) so invalid
// client coordinates are rejected rather than wrapping onto the board.
type Square int

func (s Square) Valid() bool { return s >= 0 && s < 256 }
func (s Square) File() int   { return int(s) % 16 }
func (s Square) Rank() int   { return int(s) / 16 }
func (s Square) String() string {
	if !s.Valid() {
		return "?"
	}
	return string(rune('a'+s.File())) + strconv.Itoa(s.Rank()+1)
}
func ParseSquare(s string) (Square, error) {
	if len(s) < 2 || len(s) > 3 || s[0] < 'a' || s[0] > 'p' {
		return 0, fmt.Errorf("invalid square %q", s)
	}
	r, err := strconv.Atoi(s[1:])
	if err != nil || r < 1 || r > 16 || strconv.Itoa(r) != s[1:] {
		return 0, fmt.Errorf("invalid square %q", s)
	}
	return Square((r-1)*16 + int(s[0]-'a')), nil
}
func square(f, r int) Square { return Square(r*16 + f) }
func onBoard(f, r int) bool  { return f >= 0 && f < 16 && r >= 0 && r < 16 }
func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}
func sign(n int) int {
	if n < 0 {
		return -1
	}
	if n > 0 {
		return 1
	}
	return 0
}

// SquareColor describes the 24 control squares, not the alternating background.
func SquareColor(s Square) Color {
	switch s {
	case 68, 187:
		return Navy // e5, l12
	case 75, 180:
		return Red
	case 85, 170:
		return Green
	case 87, 168:
		return Violet
	case 88, 167:
		return Pink
	case 90, 165:
		return Yellow
	case 102, 153:
		return Ash
	case 105, 150:
		return Slate
	case 117, 138:
		return Cyan
	case 119, 136:
		return Black
	case 120, 135:
		return White
	case 122, 133:
		return Orange
	}
	return NoColor
}
func promotionSquare(s Square) bool {
	return s.File() >= 6 && s.File() <= 9 && s.Rank() >= 6 && s.Rank() <= 9
}

type Piece struct {
	Color Color `json:"color"`
	Role  Role  `json:"role"`
}

type Position struct {
	Board [256]Piece `json:"board"`
	Turn  Side       `json:"turn"`
	Owned [2]Color   `json:"owned"`
	// Rights follow the physical pieces, including currently neutral rooks.
	// Defection changes color but does not move the king or revoke its right.
	UnmovedKings [2]bool   `json:"unmovedKings"`
	UnmovedRooks [256]bool `json:"unmovedRooks"`
	Ply          uint64    `json:"ply"`
}

type ActionKind string

const (
	MoveAction   ActionKind = "move"
	CastleAction ActionKind = "castle"
	DefectAction ActionKind = "defect"
)

type Move struct {
	From      Square `json:"from"`
	To        Square `json:"to"`
	Promotion Role   `json:"promotion,omitempty"`
}
type Castle struct {
	From Square `json:"from"`
	To   Square `json:"to"`
	Rook Square `json:"rook"`
}
type Defection struct {
	Color Color `json:"color"`
	// Present only when the new king is on its own control square. This is
	// one atomic action, not a persisted partially completed turn.
	KingTo *Square `json:"kingTo,omitempty"`
}

// Exactly one payload, matching Kind, must be present.
type Action struct {
	Kind      ActionKind `json:"kind"`
	Move      *Move      `json:"move,omitempty"`
	Castle    *Castle    `json:"castle,omitempty"`
	Defection *Defection `json:"defection,omitempty"`
}

func Moving(from, to Square, promotion Role) Action {
	return Action{Kind: MoveAction, Move: &Move{from, to, promotion}}
}
func Castling(from, to, rook Square) Action {
	return Action{Kind: CastleAction, Castle: &Castle{from, to, rook}}
}
func Defecting(color Color, kingTo *Square) Action {
	return Action{Kind: DefectAction, Defection: &Defection{color, kingTo}}
}

// RuleError codes are stable machine-readable rejection reasons.
type RuleError struct{ Code string }

func (e *RuleError) Error() string { return "rules: " + e.Code }
func illegal(code string) error    { return &RuleError{Code: code} }

// Controllers derives transitive control from the entire current board. Owned
// colors are roots, never overridden by an opponent occupying their square.
// A rootless cycle stays neutral.
func (p Position) Controllers() [colorCount]int {
	var owner [colorCount]int
	for i := range owner {
		owner[i] = -1
	}
	if !p.Owned[0].valid() || !p.Owned[1].valid() {
		return owner
	}
	owner[p.Owned[0]], owner[p.Owned[1]] = 0, 1
	for pass := 0; pass < int(colorCount); pass++ {
		changed := false
		for s, pc := range p.Board {
			c := SquareColor(Square(s))
			if c == NoColor || !pc.Color.valid() || pc.Role == Empty || owner[c] >= 0 {
				continue
			}
			if owner[pc.Color] >= 0 {
				owner[c] = owner[pc.Color]
				changed = true
			}
		}
		if !changed {
			break
		}
	}
	return owner
}
func (p Position) Controls(side Side, color Color) bool {
	return side.valid() && color.valid() && p.Controllers()[color] == int(side)
}
func (p Position) KingSquare(side Side) (Square, bool) {
	if !side.valid() {
		return 0, false
	}
	for s, pc := range p.Board {
		if pc.Role == King && pc.Color == p.Owned[side] {
			return Square(s), true
		}
	}
	return 0, false
}

// Validate checks structural engine invariants, not historical reachability.
// Custom analysis setups may give either player check and choose their rights.
func (p Position) Validate() error {
	if !p.Turn.valid() || !p.Owned[0].valid() || !p.Owned[1].valid() || p.Owned[0] == p.Owned[1] {
		return illegal("invalid_position")
	}
	var occupied [colorCount]bool
	var kings [2]int
	for s, pc := range p.Board {
		if pc.Role == Empty {
			if pc.Color != NoColor || p.UnmovedRooks[s] {
				return illegal("invalid_empty_square")
			}
			continue
		}
		if !pc.Role.valid() || !pc.Color.valid() {
			return illegal("invalid_piece")
		}
		c := SquareColor(Square(s))
		if c != NoColor {
			if c == pc.Color || occupied[c] {
				return illegal("invalid_control_square")
			}
			occupied[c] = true
		}
		if pc.Role == Pawn && promotionSquare(Square(s)) {
			return illegal("unpromoted_pawn")
		}
		if p.UnmovedRooks[s] && pc.Role != Rook {
			return illegal("invalid_castling_right")
		}
		if pc.Role == King {
			if pc.Color == p.Owned[0] {
				kings[0]++
			} else if pc.Color == p.Owned[1] {
				kings[1]++
			} else {
				return illegal("unowned_king")
			}
		}
	}
	if kings != [2]int{1, 1} {
		return illegal("invalid_kings")
	}
	return nil
}
