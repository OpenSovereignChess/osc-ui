package storage

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"reflect"
	"sync"
	"testing"

	"github.com/opensovereignchess/osc-ui/apps/server/internal/gameops"
	"github.com/opensovereignchess/osc-ui/apps/server/internal/protocol"
	"github.com/opensovereignchess/osc-ui/apps/server/internal/rooms"
	"github.com/opensovereignchess/osc-ui/apps/server/internal/rules"
)

var testContext = context.Background()

func authoritativeGame(t *testing.T) (*SQLite, string, string, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "game.db")
	db, err := OpenSQLite(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	one, err := db.CreateAnonymousSession(testContext, "one")
	if err != nil {
		t.Fatal(err)
	}
	two, err := db.CreateAnonymousSession(testContext, "two")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.CreateGame(testContext, "RULES", one); err != nil {
		t.Fatal(err)
	}
	for _, user := range []string{one, two} {
		if _, _, err := db.ClaimSeat(testContext, "RULES", user); err != nil {
			t.Fatal(err)
		}
	}
	return db, path, one, two
}

func persisted(t *testing.T, db *SQLite) rules.Position {
	t.Helper()
	var state string
	if err := db.db.QueryRow(`SELECT current_state FROM games WHERE room_code='RULES'`).Scan(&state); err != nil {
		t.Fatal(err)
	}
	p, err := rules.Decode([]byte(state))
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func setPosition(t *testing.T, db *SQLite, p rules.Position) {
	t.Helper()
	state, err := p.Encode()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.db.Exec(`UPDATE games SET current_state=?, seq=?, turn_seat=?, lifecycle_version=?, draw_history='' WHERE room_code='RULES'`, string(state), p.Ply, gameops.Seat(p), p.Ply); err != nil {
		t.Fatal(err)
	}
}

func square(t *testing.T, s string) rules.Square {
	t.Helper()
	sq, err := rules.ParseSquare(s)
	if err != nil {
		t.Fatal(err)
	}
	return sq
}

func TestAuthoritativeRejectionsAreDurableNoOps(t *testing.T) {
	db, _, one, two := authoritativeGame(t)
	for _, tc := range []struct {
		move protocol.ClientMove
		code string
	}{
		{protocol.ClientMove{Seq: 1, Orig: "a2", Dest: "a3"}, "not_controlled"},
		{protocol.ClientMove{Seq: 1, Orig: "e2", Dest: "e8"}, "movement"},
		{protocol.ClientMove{Seq: 1, Orig: "e2", Dest: "e4", Promotion: "queen"}, "unexpected_promotion"},
		{protocol.ClientMove{Seq: 1, Orig: "e2", Dest: "e4", Color: "red"}, "malformed_action"},
		{protocol.ClientMove{Seq: 1, Orig: "e02", Dest: "e4"}, "malformed_action"},
		{protocol.ClientMove{Seq: 1, Kind: "castle", Orig: "i1", Dest: "j1"}, "castling_rights"},
		{protocol.ClientMove{Seq: 1, Kind: "defect", Color: "navy"}, "defection_color"},
	} {
		t.Run(tc.code+tc.move.Orig, func(t *testing.T) {
			before := persisted(t, db)
			stateBefore, err := db.Snapshot(testContext, "RULES", one)
			if err != nil {
				t.Fatal(err)
			}
			gamesBefore, err := db.ListActiveGames(testContext, one)
			if err != nil {
				t.Fatal(err)
			}
			_, err = db.ApplyMove(testContext, "RULES", one, tc.move)
			var ruleError *rules.RuleError
			if !errors.As(err, &ruleError) || ruleError.Code != tc.code {
				t.Fatalf("got %v, want %s", err, tc.code)
			}
			stateAfter, err := db.Snapshot(testContext, "RULES", one)
			if err != nil {
				t.Fatal(err)
			}
			gamesAfter, err := db.ListActiveGames(testContext, one)
			if err != nil || !reflect.DeepEqual(gamesBefore, gamesAfter) || !reflect.DeepEqual(stateBefore, stateAfter) || before != persisted(t, db) {
				t.Fatal("rejection changed durable state")
			}
		})
	}
	if _, err := db.ApplyMove(testContext, "RULES", two, protocol.ClientMove{Seq: 1, Orig: "e15", Dest: "e13"}); !errors.Is(err, rooms.ErrWrongTurn) {
		t.Fatal(err)
	}
	if _, err := db.ApplyMove(testContext, "RULES", "unknown", protocol.ClientMove{Seq: 1, Orig: "e2", Dest: "e4"}); !errors.Is(err, rooms.ErrNotPlayer) {
		t.Fatal(err)
	}
}

func TestConcurrentRevisionAcrossConnections(t *testing.T) {
	db, path, one, _ := authoritativeGame(t)
	other, err := OpenSQLite(path)
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	start := make(chan struct{})
	results := make(chan error, 2)
	var wg sync.WaitGroup
	for _, conn := range []*SQLite{db, other} {
		wg.Add(1)
		go func(conn *SQLite) {
			defer wg.Done()
			<-start
			_, err := conn.ApplyMove(testContext, "RULES", one, protocol.ClientMove{Seq: 1, Orig: "e2", Dest: "e4"})
			results <- err
		}(conn)
	}
	close(start)
	wg.Wait()
	close(results)
	accepted, rejected := 0, 0
	for err := range results {
		if err == nil {
			accepted++
		} else if errors.Is(err, rooms.ErrBadSequence) {
			rejected++
		} else {
			t.Fatal(err)
		}
	}
	if accepted != 1 || rejected != 1 {
		t.Fatalf("accepted=%d rejected=%d", accepted, rejected)
	}
	state, err := db.Snapshot(testContext, "RULES", one)
	if err != nil || state.Seq != 1 || len(state.Moves) != 1 || persisted(t, db).Ply != 1 {
		t.Fatalf("%+v %v", state, err)
	}
}

func TestTransactionFailuresRollbackAndNeverBroadcast(t *testing.T) {
	for _, failure := range []string{"history_insert", "position_update", "commit"} {
		t.Run(failure, func(t *testing.T) {
			db, _, one, _ := authoritativeGame(t)
			store := rooms.NewStore(db)
			_, client, err := store.Join("RULES", one)
			if err != nil {
				t.Fatal(err)
			}
			defer store.Leave("RULES", client.ID)
			before := persisted(t, db)
			gamesBefore, err := db.ListActiveGames(testContext, one)
			if err != nil {
				t.Fatal(err)
			}
			trigger := `CREATE TRIGGER fail_move BEFORE INSERT ON moves BEGIN SELECT RAISE(ABORT,'injected failure'); END`
			if failure == "position_update" {
				trigger = `CREATE TRIGGER fail_move BEFORE UPDATE ON games BEGIN SELECT RAISE(ABORT,'injected failure'); END`
			}
			if failure == "commit" {
				if _, err := db.db.Exec(`CREATE TABLE commit_guard (user_id TEXT REFERENCES users(id) DEFERRABLE INITIALLY DEFERRED)`); err != nil {
					t.Fatal(err)
				}
				trigger = `CREATE TRIGGER fail_move AFTER UPDATE ON games BEGIN INSERT INTO commit_guard VALUES ('nonexistent'); END`
			}
			if _, err := db.db.Exec(trigger); err != nil {
				t.Fatal(err)
			}
			if _, err := store.ApplyMove("RULES", one, protocol.ClientMove{Seq: 1, Orig: "e2", Dest: "e4"}); err == nil {
				t.Fatal("injected failure accepted")
			}
			state, err := db.Snapshot(testContext, "RULES", one)
			if err != nil || state.Seq != 0 || len(state.Moves) != 0 || persisted(t, db) != before {
				t.Fatalf("rollback failed: %+v %v", state, err)
			}
			gamesAfter, err := db.ListActiveGames(testContext, one)
			if err != nil || !reflect.DeepEqual(gamesBefore, gamesAfter) {
				t.Fatal("failure changed metadata")
			}
			select {
			case message := <-client.Send:
				t.Fatalf("broadcast before commit: %s", message)
			default:
			}
			if _, err := db.db.Exec(`DROP TRIGGER fail_move`); err != nil {
				t.Fatal(err)
			}
			if _, err := store.ApplyMove("RULES", one, protocol.ClientMove{Seq: 1, Orig: "e2", Dest: "e4"}); err != nil {
				t.Fatal(err)
			}
			select {
			case <-client.Send:
			default:
				t.Fatal("committed move not broadcast")
			}
		})
	}
}

func TestRefreshSnapshotsAreOrderedWithCommittedMoves(t *testing.T) {
	for i := 0; i < 20; i++ {
		db, _, one, _ := authoritativeGame(t)
		store := rooms.NewStore(db)
		_, client, err := store.Join("RULES", one)
		if err != nil {
			t.Fatal(err)
		}
		start := make(chan struct{})
		results := make(chan error, 2)
		go func() {
			<-start
			_, err := store.ApplyMove("RULES", one, protocol.ClientMove{Seq: 1, Orig: "e2", Dest: "e4"})
			results <- err
		}()
		go func() { <-start; results <- store.SendSnapshot("RULES", one, client.ID) }()
		close(start)
		for n := 0; n < 2; n++ {
			if err := <-results; err != nil {
				t.Fatal(err)
			}
		}
		revision := 0
		for n := 0; n < 2; n++ {
			var envelope protocol.Envelope
			if err := json.Unmarshal(<-client.Send, &envelope); err != nil {
				t.Fatal(err)
			}
			next := 0
			if envelope.Type == protocol.TypeMoveApplied {
				move, err := protocol.Decode[protocol.Move](envelope.Payload)
				if err != nil {
					t.Fatal(err)
				}
				next = move.Seq
			} else {
				state, err := protocol.Decode[protocol.RoomState](envelope.Payload)
				if err != nil || state.Position == nil {
					t.Fatalf("snapshot: %+v %v", state, err)
				}
				next = state.Seq
			}
			if next < revision {
				t.Fatal("stale refresh followed committed broadcast")
			}
			revision = next
		}
		store.Leave("RULES", client.ID)
	}
}

func TestCurrentStateIsUsedWithoutReplayingHistory(t *testing.T) {
	db, path, one, two := authoritativeGame(t)
	if _, err := db.ApplyMove(testContext, "RULES", one, protocol.ClientMove{Seq: 1, Orig: "e2", Dest: "e4"}); err != nil {
		t.Fatal(err)
	}
	// A corrupt archival action must not become a second source of current
	// position state or be replayed during restart/move acceptance.
	if _, err := db.db.Exec(`UPDATE moves SET orig='invalid', action_json='invalid'`); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	db, err := OpenSQLite(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.ApplyMove(testContext, "RULES", two, protocol.ClientMove{Seq: 2, Orig: "e15", Dest: "e13"}); err != nil {
		t.Fatal("acceptance replayed history:", err)
	}
	if persisted(t, db).Ply != 2 {
		t.Fatal("current position not advanced")
	}
}

func TestInvalidPersistedStateFailsClosed(t *testing.T) {
	for _, state := range []any{nil, `{}`, initialState()} {
		db, _, one, _ := authoritativeGame(t)
		if _, err := db.db.Exec(`UPDATE games SET current_state=?, seq=2`, state); err != nil {
			t.Fatal(err)
		}
		if _, err := db.ApplyMove(testContext, "RULES", one, protocol.ClientMove{Seq: 3, Orig: "e2", Dest: "e4"}); err == nil {
			t.Fatal("invalid stored state accepted")
		}
		if _, err := db.Snapshot(testContext, "RULES", one); err == nil {
			t.Fatal("invalid stored state published")
		}
		var count int
		if err := db.db.QueryRow(`SELECT count(*) FROM moves`).Scan(&count); err != nil || count != 0 {
			t.Fatal("invalid state advanced history")
		}
	}
}

func TestDurablePromotionAndCastleState(t *testing.T) {
	db, path, one, two := authoritativeGame(t)
	p := rules.Position{Owned: [2]rules.Color{rules.White, rules.Black}}
	p.Board[square(t, "i1")] = rules.Piece{Color: rules.White, Role: rules.King}
	p.Board[square(t, "i16")] = rules.Piece{Color: rules.Black, Role: rules.King}
	p.Board[square(t, "h6")] = rules.Piece{Color: rules.Navy, Role: rules.Pawn}
	p.Board[square(t, "e5")] = rules.Piece{Color: rules.White, Role: rules.Knight}
	setPosition(t, db, p)
	if _, err := db.ApplyMove(testContext, "RULES", one, protocol.ClientMove{Seq: 1, Orig: "h6", Dest: "h7"}); err == nil {
		t.Fatal("missing promotion accepted")
	}
	next, err := db.ApplyMove(testContext, "RULES", one, protocol.ClientMove{Seq: 1, Orig: "h6", Dest: "h7", Promotion: "king"})
	if err != nil || next.Position == nil {
		t.Fatalf("promotion: %+v %v", next, err)
	}
	promoted := persisted(t, db)
	if promoted.Board[square(t, "i1")].Role != rules.Empty || promoted.Board[square(t, "h7")].Role != rules.King || promoted.Owned[0] != rules.Navy || promoted.UnmovedKings[0] {
		t.Fatal("incomplete promoted state")
	}
	// Persistence restores full rights and ownership without consulting history.
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	db, err = OpenSQLite(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if persisted(t, db) != promoted {
		t.Fatal("restart lost state")
	}
	p = rules.Position{Owned: [2]rules.Color{rules.White, rules.Black}, Turn: rules.Player2, Ply: 1}
	p.Board[square(t, "i1")] = rules.Piece{Color: rules.White, Role: rules.King}
	p.Board[square(t, "i16")] = rules.Piece{Color: rules.Black, Role: rules.King}
	p.Board[square(t, "l16")] = rules.Piece{Color: rules.Black, Role: rules.Rook}
	p.UnmovedKings[1], p.UnmovedRooks[square(t, "l16")] = true, true
	setPosition(t, db, p)
	castle, err := db.ApplyMove(testContext, "RULES", two, protocol.ClientMove{Seq: 2, Kind: "castle", Orig: "i16", Dest: "j16"})
	if err != nil || castle.Kind != "castle" {
		t.Fatalf("castle: %+v %v", castle, err)
	}
	castled := persisted(t, db)
	if castled.UnmovedKings[1] || castled.UnmovedRooks[square(t, "l16")] || castled.Board[square(t, "i16")].Role != rules.Rook || castled.Board[square(t, "j16")].Role != rules.King {
		t.Fatal("incomplete castle state")
	}
	var action string
	if err := db.db.QueryRow(`SELECT action_json FROM moves WHERE seq=2`).Scan(&action); err != nil {
		t.Fatal(err)
	}
	decoded, err := rules.DecodeAction([]byte(action))
	if err != nil || decoded.Castle == nil || decoded.Castle.Rook != square(t, "l16") {
		t.Fatalf("lost explicit action: %s %v", action, err)
	}
}
