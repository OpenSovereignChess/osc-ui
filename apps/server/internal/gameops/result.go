package gameops

import (
	"github.com/opensovereignchess/osc-ui/apps/server/internal/protocol"
	"github.com/opensovereignchess/osc-ui/apps/server/internal/rules"
)

// BoardResult adjudicates results shared by online and computer games.
func BoardResult(p rules.Position, status rules.Status, draws rules.DrawHistory, now string) *protocol.GameResult {
	result := &protocol.GameResult{CompletedAt: now}
	switch {
	case status == rules.Checkmate:
		result.Reason, result.Winner = "checkmate", OtherSeat(Seat(p))
	case status == rules.Stalemate:
		result.Reason = "stalemate"
	case p.DeadPosition():
		result.Reason = "dead_position"
	default:
		result.Reason = rules.AutomaticDraw(draws.Current(p))
		if result.Reason == "" {
			return nil
		}
	}
	return result
}

func OtherSeat(seat protocol.Seat) protocol.Seat {
	if seat == protocol.SeatPlayer1 {
		return protocol.SeatPlayer2
	}
	return protocol.SeatPlayer1
}
