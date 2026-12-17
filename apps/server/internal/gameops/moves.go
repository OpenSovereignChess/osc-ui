// Package gameops adapts the deployed action protocol to the pure rules engine.
// SQLite owns the transaction; this boundary owns no state or cache.
package gameops

import (
	"github.com/opensovereignchess/osc-ui/apps/server/internal/protocol"
	"github.com/opensovereignchess/osc-ui/apps/server/internal/rules"
)

func malformed() error { return &rules.RuleError{Code: "malformed_action"} }

// Action accepts explicit snapshot actions and resolves legacy castle coordinates.
func Action(p rules.Position, m protocol.ClientMove) (rules.Action, error) {
	kind := m.Kind
	if kind == "" {
		kind = "move"
	}
	if kind == "defect" {
		if m.Orig != "" || m.Dest != "" || m.Promotion != "" || m.Rook != "" {
			return rules.Action{}, malformed()
		}
		for c := rules.White; c <= rules.Violet; c++ {
			if c.String() == m.Color {
				var kingTo *rules.Square
				if m.KingTo != "" {
					to, err := rules.ParseSquare(m.KingTo)
					if err != nil {
						return rules.Action{}, malformed()
					}
					kingTo = &to
				}
				return rules.Defecting(c, kingTo), nil
			}
		}
		return rules.Action{}, malformed()
	}
	if m.Color != "" || m.KingTo != "" {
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
		if m.Rook != "" {
			return rules.Action{}, malformed()
		}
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
		if m.Rook != "" {
			rook, err := rules.ParseSquare(m.Rook)
			if err != nil {
				return rules.Action{}, malformed()
			}
			return rules.Castling(from, to, rook), nil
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

// View includes all options for the side to move, so selection needs no round trip.
func View(p rules.Position) *protocol.PositionView {
	status, actions := p.StatusAndLegalActions()
	return ViewWithActions(p, status, actions)
}

// ViewWithActions renders a previously evaluated position. Pass no actions
// for a historical, completed, or otherwise non-interactive position.
func ViewWithActions(p rules.Position, status rules.Status, actions []rules.Action) *protocol.PositionView {
	view := positionView(p, status)
	for _, action := range actions {
		next, err := p.Apply(action)
		if err != nil {
			panic(err) // LegalActions and Apply must agree.
		}
		option := protocol.LegalOption{Action: ClientAction(p, action), Preview: map[string]*protocol.RenderPiece{}}
		if action.Kind != rules.MoveAction {
			option.Label, _ = p.Notation(action)
		}
		for square, piece := range next.Board {
			if piece == p.Board[square] {
				continue
			}
			var rendered *protocol.RenderPiece
			if piece.Role != rules.Empty {
				r := renderPiece(piece)
				rendered = &r
			}
			option.Preview[rules.Square(square).String()] = rendered
		}
		view.LegalActions = append(view.LegalActions, option)
	}
	return view
}

func LiveView(p rules.Position, game *protocol.GameState) *protocol.PositionView {
	var view *protocol.PositionView
	if game.Result != nil {
		view = historyView(p)
	} else {
		view = View(p)
	}
	view.Game = game
	return view
}

var roleNames = [...]string{"", "pawn", "knight", "bishop", "rook", "queen", "king"}

func renderPiece(p rules.Piece) protocol.RenderPiece {
	return protocol.RenderPiece{Color: p.Color.String(), Role: roleNames[p.Role]}
}

// ClientAction makes special actions explicit; no rook or king-move inference is
// needed in the browser. Seq is the expected next revision, as in Phase 3.
func ClientAction(p rules.Position, a rules.Action) protocol.ClientMove {
	m := protocol.ClientMove{Seq: int(p.Ply) + 1, Kind: string(a.Kind)}
	switch a.Kind {
	case rules.MoveAction:
		m.Orig, m.Dest = a.Move.From.String(), a.Move.To.String()
		m.Promotion = roleNames[a.Move.Promotion]
	case rules.CastleAction:
		m.Orig, m.Dest, m.Rook = a.Castle.From.String(), a.Castle.To.String(), a.Castle.Rook.String()
	case rules.DefectAction:
		m.Color = a.Defection.Color.String()
		if a.Defection.KingTo != nil {
			m.KingTo = a.Defection.KingTo.String()
		}
	}
	return m
}

// Historical snapshots omit legal options and previews, which cannot be used
// while browsing. Keep all display data, including server-calculated status.
func historyView(p rules.Position) *protocol.PositionView {
	return positionView(p, p.Status())
}

func positionView(p rules.Position, status rules.Status) *protocol.PositionView {
	view := &protocol.PositionView{
		FEN:      p.FEN(),
		Revision: p.Ply, Turn: Seat(p), Status: string(status),
		Pieces: Pieces(p), Owned: map[protocol.Seat]string{}, Controlled: map[protocol.Seat][]string{},
	}
	owners := p.Controllers()
	for side := rules.Player1; side <= rules.Player2; side++ {
		seat := protocol.SeatPlayer1
		if side == rules.Player2 {
			seat = protocol.SeatPlayer2
		}
		view.Owned[seat] = p.Owned[side].String()
		view.Controlled[seat] = []string{}
		for color := rules.White; color <= rules.Violet; color++ {
			if owners[color] == int(side) {
				view.Controlled[seat] = append(view.Controlled[seat], color.String())
			}
		}
	}
	if p.InCheck(p.Turn) {
		king, _ := p.KingSquare(p.Turn)
		view.Check = king.String()
	}
	return view
}

// Pieces renders a board without deriving rule data; it also supports editor drafts.
func Pieces(p rules.Position) map[string]protocol.RenderPiece {
	pieces := map[string]protocol.RenderPiece{}
	for square, piece := range p.Board {
		if piece.Role != rules.Empty {
			pieces[rules.Square(square).String()] = renderPiece(piece)
		}
	}
	return pieces
}
