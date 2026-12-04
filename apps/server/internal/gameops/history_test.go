package gameops

import (
	"encoding/json"
	"testing"

	"github.com/opensovereignchess/osc-ui/apps/server/internal/protocol"
	"github.com/opensovereignchess/osc-ui/apps/server/internal/rules"
)

func TestHistoryReconstructsEveryPositionAndChecksSavedState(t *testing.T) {
	initial := rules.Initial()
	p := initial
	moves := []protocol.Move{}
	actions := []string{}
	expected := []string{}
	for i, m := range []protocol.ClientMove{
		{Orig: "l2", Dest: "l4"},
		{Orig: "l15", Dest: "l13"},
		{Orig: "l4", Dest: "l5"},
		{Orig: "l13", Dest: "l12"},
		{Kind: "defect", Color: "red"},
	} {
		next, action, notation, err := Apply(p, m)
		if err != nil {
			t.Fatal(err)
		}
		encoded, err := json.Marshal(action)
		if err != nil {
			t.Fatal(err)
		}
		moves = append(moves, protocol.Move{Seq: i + 1, Seat: Seat(p), Kind: m.Kind, Orig: m.Orig, Dest: m.Dest, Color: m.Color, Notation: notation})
		actions = append(actions, string(encoded))
		expected = append(expected, View(next).FEN)
		p = next
	}
	start, history, err := History(initial, p, moves, actions)
	if err != nil || start == nil || start.FEN != View(initial).FEN || len(history) != len(moves) {
		t.Fatalf("history: %+v %+v %v", start, history, err)
	}
	for i, move := range history {
		if move.Position == nil || move.Position.FEN != expected[i] || move.Notation != moves[i].Notation || moves[i].Position != nil {
			t.Fatalf("incorrect step %d: %+v", i, move)
		}
	}
	for _, failure := range []string{"length", "sequence", "seat", "malformed_action", "illegal_action", "saved_state"} {
		t.Run(failure, func(t *testing.T) {
			badMoves := append([]protocol.Move(nil), moves...)
			badActions := append([]string(nil), actions...)
			current := p
			switch failure {
			case "length":
				badActions = badActions[:len(badActions)-1]
			case "sequence":
				badMoves[1].Seq++
			case "seat":
				badMoves[1].Seat = protocol.SeatPlayer1
			case "malformed_action":
				badActions[1] = "invalid"
			case "illegal_action":
				badActions[1] = badActions[0]
			case "saved_state":
				current.UnmovedKings[0] = false
			}
			start, history, err := History(initial, current, badMoves, badActions)
			if err == nil || start != nil || history != nil {
				t.Fatalf("published inconsistent history: %+v %+v %v", start, history, err)
			}
		})
	}
}
