package gameops

import (
	"fmt"

	"github.com/opensovereignchess/osc-ui/apps/server/internal/protocol"
	"github.com/opensovereignchess/osc-ui/apps/server/internal/rules"
)

// History reconstructs display positions, never the authoritative current state.
// Only publish the reconstructed history if it agrees with the saved position.
func History(initial, current rules.Position, moves []protocol.Move, actions []string) (*protocol.PositionView, []protocol.Move, error) {
	views := make([]protocol.Move, len(moves))
	err := Replay(initial, current, moves, actions, func(i int, before, after rules.Position, action rules.Action) {
		move := moves[i]
		clientAction := ClientAction(before, action)
		views[i] = move
		views[i].Rook, views[i].KingTo = clientAction.Rook, clientAction.KingTo
		views[i].Position = historyView(after)
		views[i].Position.LastAction = &clientAction
		views[i].Position.Notation = move.Notation
	})
	if err != nil {
		return nil, nil, err
	}
	return historyView(initial), views, nil
}

// Replay also supports one-time draw history backfill without rendering views.
func Replay(initial, current rules.Position, moves []protocol.Move, actions []string, visit func(int, rules.Position, rules.Position, rules.Action)) error {
	if len(moves) != len(actions) || uint64(len(moves))+initial.Ply != current.Ply {
		return fmt.Errorf("inconsistent history length")
	}
	p := initial
	for i, move := range moves {
		if move.Seq < 0 || uint64(move.Seq) != p.Ply+1 || move.Seat != Seat(p) {
			return fmt.Errorf("inconsistent history revision/seat at move %d", move.Seq)
		}
		action, err := rules.DecodeAction([]byte(actions[i]))
		if err != nil {
			return fmt.Errorf("decode history action %d: %w", move.Seq, err)
		}
		next, err := p.Apply(action)
		if err != nil {
			return fmt.Errorf("replay history action %d: %w", move.Seq, err)
		}
		visit(i, p, next, action)
		p = next
	}
	if p != current {
		return fmt.Errorf("history does not match current position")
	}
	return nil
}
