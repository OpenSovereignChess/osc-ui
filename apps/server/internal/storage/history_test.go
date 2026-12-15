package storage

import (
	"reflect"
	"testing"
	"time"

	"github.com/opensovereignchess/osc-ui/apps/server/internal/gameops"
	"github.com/opensovereignchess/osc-ui/apps/server/internal/protocol"
	"github.com/opensovereignchess/osc-ui/apps/server/internal/rules"
)

func TestSnapshotIncludesHistoryPositionsAfterRestart(t *testing.T) {
	db, path, one, two := authoritativeGame(t)
	const firstClaim = "2025-01-01T12:00:00Z"
	if _, err := db.db.Exec(`UPDATE game_seats SET claimed_at = ? WHERE seat = ?`, firstClaim, protocol.SeatPlayer1); err != nil {
		t.Fatal(err)
	}
	initial, err := db.Snapshot(testContext, "RULES", one)
	if err != nil || initial.InitialPosition == nil || initial.InitialPosition.FEN != gameops.View(rules.Initial()).FEN || len(initial.Moves) != 0 {
		t.Fatalf("initial snapshot: %+v %v", initial, err)
	}
	if initial.Position.TurnStartedAt != firstClaim {
		t.Fatalf("initial turn started at %q, want %q", initial.Position.TurnStartedAt, firstClaim)
	}
	positions := []*protocol.PositionView{}
	for i, move := range []protocol.ClientMove{
		{Seq: 1, Orig: "e2", Dest: "e4"},
		{Seq: 2, Orig: "e15", Dest: "e13"},
		{Seq: 3, Orig: "e4", Dest: "e5"},
	} {
		user := one
		if i%2 == 1 {
			user = two
		}
		applied, err := db.ApplyMove(testContext, "RULES", user, move)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := time.Parse(time.RFC3339Nano, applied.Position.TurnStartedAt); err != nil {
			t.Fatalf("move %d has no valid turn timestamp: %v", move.Seq, err)
		}
		positions = append(positions, applied.Position)
	}
	before, err := db.Snapshot(testContext, "RULES", one)
	if err != nil || before.InitialPosition == nil || before.HistoryUnavailableReason != "" || len(before.Moves) != len(positions) {
		t.Fatalf("history snapshot: %+v %v", before, err)
	}
	for i, move := range before.Moves {
		// History contains the same display data, without unusable legal options.
		expected := *positions[i]
		expected.LegalActions = nil
		expected.Game = nil
		expected.TurnStartedAt = ""
		if move.Seq != i+1 || move.Notation == "" || len(move.Position.LegalActions) != 0 || !reflect.DeepEqual(move.Position, &expected) {
			t.Fatalf("history position %d: %+v", i, move)
		}
	}
	if !reflect.DeepEqual(before.Position, positions[len(positions)-1]) {
		t.Fatal("live position differs from final history step")
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	db, err = OpenSQLite(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	after, err := db.Snapshot(testContext, "RULES", one)
	if err != nil || !reflect.DeepEqual(before, after) {
		t.Fatalf("history changed after restart: %+v %v", after, err)
	}
	if _, err := db.ApplyGameCommand(testContext, "RULES", two, protocol.GameCommand{Version: 4, Kind: "offer_draw"}); err != nil {
		t.Fatal(err)
	}
	afterOffer, err := db.Snapshot(testContext, "RULES", two)
	if err != nil || afterOffer.Position.TurnStartedAt != before.Position.TurnStartedAt {
		t.Fatalf("draw offer changed the turn timestamp: %+v %v", afterOffer, err)
	}
}

func TestUnavailableHistoryDoesNotReplaceSavedLivePosition(t *testing.T) {
	for _, corruption := range []string{
		`UPDATE moves SET action_json='invalid'`,
		`UPDATE moves SET action_json=NULL`,
		`UPDATE moves SET seq=3`,
		`DELETE FROM moves`,
		`UPDATE games SET current_state=json_set(current_state, '$.unmovedKings[0]', json('false')), draw_history=''`,
	} {
		t.Run(corruption, func(t *testing.T) {
			db, _, one, two := authoritativeGame(t)
			applied, err := db.ApplyMove(testContext, "RULES", one, protocol.ClientMove{Seq: 1, Orig: "e2", Dest: "e4"})
			if err != nil {
				t.Fatal(err)
			}
			if _, err := db.db.Exec(corruption); err != nil {
				t.Fatal(err)
			}
			expected := gameops.View(persisted(t, db))
			expected.Game = &protocol.GameState{Version: 1}
			state, err := db.Snapshot(testContext, "RULES", one)
			if len(state.Moves) == 1 && state.Moves[0].Seq == 1 {
				expected.TurnStartedAt = applied.Position.TurnStartedAt
			}
			if err != nil || state.InitialPosition != nil || state.HistoryUnavailableReason == "" || !reflect.DeepEqual(state.Position, expected) || state.Seq != 1 {
				t.Fatalf("live snapshot affected by history: %+v %v", state, err)
			}
			for _, move := range state.Moves {
				if move.Position != nil {
					t.Fatal("published partial history")
				}
			}
			if _, err := db.ApplyMove(testContext, "RULES", two, protocol.ClientMove{Seq: 2, Orig: "e15", Dest: "e13"}); err != nil {
				t.Fatal("history failure blocked live acceptance:", err)
			}
		})
	}
}
