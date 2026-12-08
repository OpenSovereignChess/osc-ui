package gameops

import (
	"fmt"

	"github.com/opensovereignchess/osc-ui/apps/server/internal/protocol"
	"github.com/opensovereignchess/osc-ui/apps/server/internal/rules"
)

// History reconstructs display positions, never the authoritative current state.
// Only publish the reconstructed history if it agrees with the saved position.
func History(initial, current rules.Position, moves []protocol.Move, actions []string) (*protocol.PositionView, []protocol.Move, error) {
	if len(moves) != len(actions) || uint64(len(moves))+initial.Ply != current.Ply {
		return nil, nil, fmt.Errorf("inconsistent history length")
	}
	p := initial
	views := make([]protocol.Move, len(moves))
	for i, move := range moves {
		if move.Seq < 0 || uint64(move.Seq) != p.Ply+1 || move.Seat != Seat(p) {
			return nil, nil, fmt.Errorf("inconsistent history revision/seat at move %d", move.Seq)
		}
		action, err := rules.DecodeAction([]byte(actions[i]))
		if err != nil {
			return nil, nil, fmt.Errorf("decode history action %d: %w", move.Seq, err)
		}
		clientAction := ClientAction(p, action)
		p, err = p.Apply(action)
		if err != nil {
			return nil, nil, fmt.Errorf("replay history action %d: %w", move.Seq, err)
		}
		views[i] = move
		views[i].Rook, views[i].KingTo = clientAction.Rook, clientAction.KingTo
		views[i].Position = historyView(p)
		views[i].Position.LastAction = &clientAction
		views[i].Position.Notation = move.Notation
	}
	if p != current {
		return nil, nil, fmt.Errorf("history does not match current position")
	}
	return historyView(initial), views, nil
}
