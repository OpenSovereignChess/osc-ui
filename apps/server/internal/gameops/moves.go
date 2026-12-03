// Package gameops adapts the deployed action protocol to the pure rules engine.
// SQLite owns the transaction; this boundary owns no state or cache.
package gameops

import (
	"fmt"
	"strings"

	"github.com/opensovereignchess/osc-ui/apps/server/internal/protocol"
	"github.com/opensovereignchess/osc-ui/apps/server/internal/rules"
)

func malformed() error { return &rules.RuleError{Code: "malformed_action"} }

// Action resolves the legacy castle coordinates to an explicit physical rook.
// Compound defections are intentionally not exposed until the snapshot UI lands.
func Action(p rules.Position, m protocol.ClientMove) (rules.Action, error) {
	kind := m.Kind
	if kind == "" {
		kind = "move"
	}
	if kind == "defect" {
		if m.Orig != "" || m.Dest != "" || m.Promotion != "" {
			return rules.Action{}, malformed()
		}
		for c := rules.White; c <= rules.Violet; c++ {
			if c.String() == m.Color {
				return rules.Defecting(c, nil), nil
			}
		}
		return rules.Action{}, malformed()
	}
	if m.Color != "" {
		return rules.Action{}, malformed()
	}
	from, err := rules.ParseSquare(m.Orig)
	if err != nil {
		return rules.Action{}, malformed()
	}
	to, err := rules.ParseSquare(m.Dest)
	if err != nil || from == to {
		return rules.Action{}, malformed()
	}
	switch kind {
	case "move":
		roles := map[string]rules.Role{"": rules.Empty, "knight": rules.Knight, "bishop": rules.Bishop, "rook": rules.Rook, "queen": rules.Queen, "king": rules.King}
		role, ok := roles[m.Promotion]
		if !ok {
			return rules.Action{}, malformed()
		}
		return rules.Moving(from, to, role), nil
	case "castle":
		if m.Promotion != "" {
			return rules.Action{}, malformed()
		}
		// The closest piece in the chosen direction must be the eligible rook;
		// the engine validates rights, control, transit and final king safety.
		step := 1
		if to.File() < from.File() {
			step = -1
		}
		for f := from.File() + step; f >= 0 && f < 16; f += step {
			rook := rules.Square(from.Rank()*16 + f)
			if p.Board[rook].Role != rules.Empty {
				return rules.Castling(from, to, rook), nil
			}
		}
		return rules.Action{}, &rules.RuleError{Code: "castling_rights"}
	default:
		return rules.Action{}, malformed()
	}
}

func Apply(p rules.Position, m protocol.ClientMove) (rules.Position, rules.Action, string, error) {
	a, err := Action(p, m)
	if err != nil {
		return p, a, "", err
	}
	next, err := p.Apply(a)
	if err != nil {
		return p, a, "", err
	}
	notation, err := p.Notation(a)
	return next, a, notation, err
}

func Seat(p rules.Position) protocol.Seat {
	if p.Turn == rules.Player1 {
		return protocol.SeatPlayer1
	}
	return protocol.SeatPlayer2
}

// View is a temporary rendering/setup bridge, NOT durable state. Legal hints
// still come from TypeScript until Phase 4. Accepted actions never need TS replay.
func View(p rules.Position) *protocol.PositionView {
	var rights strings.Builder
	for side := rules.Player1; side <= rules.Player2; side++ {
		if !p.UnmovedKings[side] {
			continue
		}
		rank, base := 0, 'A'
		if side == rules.Player2 {
			rank, base = 15, 'a'
		}
		for f := 0; f < 16; f++ {
			if p.UnmovedRooks[rank*16+f] {
				rights.WriteRune(base + rune(f))
			}
		}
	}
	castling := rights.String()
	if castling == "" {
		castling = "-"
	}
	return &protocol.PositionView{FEN: fmt.Sprintf("%s %d %s %s %s %d", p.BoardFEN(), p.Turn+1, colorLetter(p.Owned[0]), colorLetter(p.Owned[1]), castling, p.Ply)}
}

func colorLetter(c rules.Color) string { return string(" wasbproygcnv"[c]) }
