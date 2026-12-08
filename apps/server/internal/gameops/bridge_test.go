package gameops

import (
	"encoding/json"
	"os"
	"testing"

	"github.com/opensovereignchess/osc-ui/apps/server/internal/protocol"
	"github.com/opensovereignchess/osc-ui/apps/server/internal/rules"
)

// The same fixtures are consumed by the web session tests. Regenerate with
// OSC_UPDATE_BRIDGE_FIXTURES=1 go test ./apps/server/internal/gameops -run TestClientBridgeFixtures
func TestClientBridgeFixtures(t *testing.T) {
	type fixture struct {
		Name   string                 `json:"name"`
		Before *protocol.PositionView `json:"before"`
		Move   protocol.Move          `json:"move"`
	}
	sq := func(name string) rules.Square {
		s, err := rules.ParseSquare(name)
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	base := rules.Position{Owned: [2]rules.Color{rules.White, rules.Black}}
	base.Board[sq("i1")] = rules.Piece{Color: rules.White, Role: rules.King}
	base.Board[sq("i16")] = rules.Piece{Color: rules.Black, Role: rules.King}
	castle := base
	castle.Board[sq("l1")] = rules.Piece{Color: rules.Navy, Role: rules.Rook}
	castle.Board[sq("e5")] = rules.Piece{Color: rules.White, Role: rules.Knight}
	castle.UnmovedKings[0], castle.UnmovedRooks[sq("l1")] = true, true
	promotion := base
	promotion.Board[sq("h6")] = rules.Piece{Color: rules.Navy, Role: rules.Pawn}
	promotion.Board[sq("e5")] = rules.Piece{Color: rules.White, Role: rules.Knight}
	// The Go pin-filter correction: moving toward the pinner is legal, but the
	// old TS legalMovesOf rejects this action. Snapshots must still render it.
	pinned := base
	pinned.Board[sq("i3")] = rules.Piece{Color: rules.White, Role: rules.Rook}
	pinned.Board[sq("i8")] = rules.Piece{Color: rules.Black, Role: rules.Rook}
	compound := base
	compound.Board[sq("i1")] = rules.Piece{}
	compound.Board[sq("e5")] = rules.Piece{Color: rules.White, Role: rules.King}
	fixtures := []fixture{}
	for _, tc := range []struct {
		name string
		p    rules.Position
		m    protocol.ClientMove
	}{
		{"opening", rules.Initial(), protocol.ClientMove{Seq: 1, Orig: "e2", Dest: "e4"}},
		{"controlled-rook-castle", castle, protocol.ClientMove{Seq: 1, Kind: "castle", Orig: "i1", Dest: "j1"}},
		{"king-promotion", promotion, protocol.ClientMove{Seq: 1, Orig: "h6", Dest: "h7", Promotion: "king"}},
		{"defection", castle, protocol.ClientMove{Seq: 1, Kind: "defect", Color: "navy"}},
		{"compound-defection", compound, protocol.ClientMove{Seq: 1, Kind: "defect", Color: "navy", KingTo: "e6"}},
		{"go-only-pin-correction", pinned, protocol.ClientMove{Seq: 1, Orig: "i3", Dest: "i4"}},
	} {
		next, action, notation, err := Apply(tc.p, tc.m)
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		m := tc.m
		move := protocol.Move{Seq: 1, Seat: protocol.SeatPlayer1, Kind: m.Kind, Orig: m.Orig, Dest: m.Dest, Promotion: m.Promotion, Color: m.Color, Notation: notation}
		encoded, err := json.Marshal(action)
		if err != nil {
			t.Fatal(err)
		}
		start, history, err := History(tc.p, next, []protocol.Move{move}, []string{string(encoded)})
		if err != nil || start == nil || start.FEN != View(tc.p).FEN || len(history) != 1 || history[0].Position == nil || history[0].Position.FEN != View(next).FEN {
			t.Fatalf("%s history: %+v %v", tc.name, history, err)
		}
		live := View(next)
		canonical := ClientAction(tc.p, action)
		live.LastAction, live.Notation = &canonical, notation
		history[0].Position = live
		fixtures = append(fixtures, fixture{Name: tc.name, Before: View(tc.p), Move: history[0]})
	}
	data, err := json.MarshalIndent(fixtures, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	data = append(data, '\n')
	path := "testdata/client-bridge.json"
	if os.Getenv("OSC_UPDATE_BRIDGE_FIXTURES") == "1" {
		if err := os.MkdirAll("testdata", 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, data, 0644); err != nil {
			t.Fatal(err)
		}
	}
	stored, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(stored) != string(data) {
		t.Fatal("client bridge fixtures differ from authoritative engine; regenerate and run frontend tests")
	}
}

func TestAdapterRejectsExtraneousFieldsAndCompoundDefection(t *testing.T) {
	for _, m := range []protocol.ClientMove{
		{Kind: "castle", Orig: "i1", Dest: "j1", Promotion: "queen"},
		{Kind: "defect", Color: "navy", Dest: "i2"},
		{Orig: "e2", Dest: "e4", Promotion: "pawn"},
		{Kind: "unknown", Orig: "e2", Dest: "e4"},
	} {
		if _, _, _, err := Apply(rules.Initial(), m); err == nil {
			t.Fatalf("malformed action accepted: %+v", m)
		}
	}
	p := rules.Position{Owned: [2]rules.Color{rules.White, rules.Black}}
	sq, _ := rules.ParseSquare("e5")
	p.Board[sq] = rules.Piece{Color: rules.White, Role: rules.King}
	sq, _ = rules.ParseSquare("i16")
	p.Board[sq] = rules.Piece{Color: rules.Black, Role: rules.King}
	if _, _, _, err := Apply(p, protocol.ClientMove{Kind: "defect", Color: "navy"}); err == nil {
		t.Fatal("accepted incomplete compound defection")
	}
}
