package storage

import (
	"testing"

	"github.com/opensovereignchess/osc-ui/apps/server/internal/protocol"
	"github.com/opensovereignchess/osc-ui/apps/server/internal/rules"
)

func TestSnapshotCompoundDefectionIsAtomicAndDurable(t *testing.T) {
	db, path, one, _ := authoritativeGame(t)
	p := rules.Position{Owned: [2]rules.Color{rules.White, rules.Black}}
	p.Board[square(t, "e5")] = rules.Piece{Color: rules.White, Role: rules.King}
	p.Board[square(t, "i16")] = rules.Piece{Color: rules.Black, Role: rules.King}
	setPosition(t, db, p)
	snapshot, err := db.Snapshot(testContext, "RULES", one)
	if err != nil {
		t.Fatal(err)
	}
	var selected *protocol.ClientMove
	for _, option := range snapshot.Position.LegalActions {
		if option.Action.Kind == "defect" && option.Action.Color == "navy" && option.Action.KingTo == "e6" {
			action := option.Action
			selected = &action
		}
	}
	if selected == nil {
		t.Fatal("snapshot omitted complete compound option")
	}
	incomplete := *selected
	incomplete.KingTo = ""
	if _, err := db.ApplyMove(testContext, "RULES", one, incomplete); err == nil || persisted(t, db) != p {
		t.Fatal("incomplete action changed state")
	}
	applied, err := db.ApplyMove(testContext, "RULES", one, *selected)
	if err != nil || applied.KingTo != "e6" || applied.Position.LastAction.KingTo != "e6" || applied.Position.Revision != 1 {
		t.Fatalf("compound action: %+v %v", applied, err)
	}
	next := persisted(t, db)
	if next.Owned[0] != rules.Navy || next.Board[square(t, "e5")].Role != rules.Empty || next.Board[square(t, "e6")] != (rules.Piece{Color: rules.Navy, Role: rules.King}) {
		t.Fatal("incomplete compound state")
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	db, err = OpenSQLite(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if persisted(t, db) != next {
		t.Fatal("restart lost compound state")
	}
	var saved string
	if err := db.db.QueryRow(`SELECT action_json FROM moves WHERE seq=1`).Scan(&saved); err != nil {
		t.Fatal(err)
	}
	action, err := rules.DecodeAction([]byte(saved))
	if err != nil || action.Defection == nil || action.Defection.KingTo == nil || *action.Defection.KingTo != square(t, "e6") {
		t.Fatalf("lost compound history: %s %v", saved, err)
	}
}
