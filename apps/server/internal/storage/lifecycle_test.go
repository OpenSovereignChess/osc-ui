package storage

import (
	"encoding/json"
	"errors"
	"reflect"
	"testing"

	"github.com/opensovereignchess/osc-ui/apps/server/internal/protocol"
	"github.com/opensovereignchess/osc-ui/apps/server/internal/rooms"
	"github.com/opensovereignchess/osc-ui/apps/server/internal/rules"
)

func requireResult(t *testing.T, game *protocol.GameState, reason string, winner protocol.Seat) {
	t.Helper()
	if game == nil || game.Result == nil || game.Result.Reason != reason ||
		game.Result.Winner != winner || game.Result.CompletedAt == "" || game.DrawOffer != "" {
		t.Fatalf("expected %s (%s), got %+v", reason, winner, game)
	}
}

func TestBoardCompletionCommitsWithFinalMove(t *testing.T) {
	for _, tc := range []struct {
		reason string
		winner protocol.Seat
		turn   rules.Side
		orig   string
		dest   string
		pieces map[string]rules.Piece
	}{
		{"checkmate", protocol.SeatPlayer2, rules.Player2, "b3", "a3", map[string]rules.Piece{
			"b1": {Color: rules.Ash, Role: rules.Pawn}, "b2": {Color: rules.Ash, Role: rules.Pawn},
			"b3": {Color: rules.Black, Role: rules.Rook},
		}},
		{"stalemate", "", rules.Player2, "f3", "d2", map[string]rules.Piece{
			"a2": {Color: rules.Ash, Role: rules.Pawn}, "b2": {Color: rules.Ash, Role: rules.Pawn},
			"f3": {Color: rules.Black, Role: rules.Knight},
		}},
		{"dead_position", "", rules.Player1, "a1", "a2", map[string]rules.Piece{
			"a2": {Color: rules.Black, Role: rules.Rook},
		}},
	} {
		t.Run(tc.reason, func(t *testing.T) {
			db, path, one, two := authoritativeGame(t)
			p := rules.Position{Owned: [2]rules.Color{rules.White, rules.Black}, Turn: tc.turn}
			p.Board[square(t, "a1")] = rules.Piece{Color: rules.White, Role: rules.King}
			p.Board[square(t, "i16")] = rules.Piece{Color: rules.Black, Role: rules.King}
			for at, pc := range tc.pieces {
				p.Board[square(t, at)] = pc
			}
			setPosition(t, db, p)
			user := one
			if tc.turn == rules.Player2 {
				user = two
			}
			applied, err := db.ApplyMove(testContext, "RULES", user, protocol.ClientMove{Seq: 1, Orig: tc.orig, Dest: tc.dest})
			if err != nil {
				t.Fatal(err)
			}
			requireResult(t, applied.Position.Game, tc.reason, tc.winner)
			if len(applied.Position.LegalActions) != 0 {
				t.Fatal("completed position has legal options")
			}
			if err := db.Close(); err != nil {
				t.Fatal(err)
			}
			db, err = OpenSQLite(path)
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			state, err := db.Snapshot(testContext, "RULES", one)
			if err != nil || state.Seq != 1 || len(state.Moves) != 1 || !reflect.DeepEqual(state.Position.Game, applied.Position.Game) {
				t.Fatalf("saved result changed: %+v %v", state, err)
			}
			if _, err := db.ApplyMove(testContext, "RULES", one, protocol.ClientMove{Seq: 2}); !errors.Is(err, rooms.ErrGameInactive) {
				t.Fatalf("move after completion: %v", err)
			}
			if games, err := db.ListMyGames(testContext, one); err != nil || len(games.Games) != 0 ||
				len(games.CompletedGames) != 1 || games.CompletedGames[0].Result != *state.Position.Game.Result {
				t.Fatalf("completed game not reflected in profile: %+v %v", games, err)
			}
		})
	}
}

var knightCycle = [][2]string{{"f1", "e3"}, {"f16", "e14"}, {"e3", "f1"}, {"e14", "f16"}}

func playKnightCycle(t *testing.T, db *SQLite, one, two string, start, end int) protocol.Move {
	t.Helper()
	var applied protocol.Move
	for i := start; i < end; i++ {
		user := one
		if i%2 == 1 {
			user = two
		}
		squares := knightCycle[i%len(knightCycle)]
		var err error
		applied, err = db.ApplyMove(testContext, "RULES", user, protocol.ClientMove{Seq: i + 1, Orig: squares[0], Dest: squares[1]})
		if err != nil {
			t.Fatalf("move %d: %v", i+1, err)
		}
	}
	return applied
}

func TestThreefoldRepetitionEndsOnThePlayedMove(t *testing.T) {
	db, _, one, two := authoritativeGame(t)
	if before := playKnightCycle(t, db, one, two, 0, 7); before.Position.Game.Result != nil {
		t.Fatalf("ended before third occurrence: %+v", before.Position.Game)
	}
	final := playKnightCycle(t, db, one, two, 7, 8)
	requireResult(t, final.Position.Game, "repetition", "")
	state, err := db.Snapshot(testContext, "RULES", one)
	if err != nil || state.Seq != 8 || len(state.Moves) != 8 || state.Moves[7].Dest != "f16" ||
		!reflect.DeepEqual(state.Position.Game, final.Position.Game) {
		t.Fatalf("final move and draw were not recorded together: %+v %v", state, err)
	}
	if _, err := db.ApplyMove(testContext, "RULES", one, protocol.ClientMove{Seq: 9, Orig: "f1", Dest: "e3"}); !errors.Is(err, rooms.ErrGameInactive) {
		t.Fatalf("move after automatic draw: %v", err)
	}
}

func TestMoveCountThresholdsAndMatePrecedence(t *testing.T) {
	for _, tc := range []struct {
		name  string
		quiet int
		orig  string
		dest  string
		end   string
	}{
		{"below threshold", 98, "b3", "c3", ""},
		{"fifty", 99, "b3", "c3", "move_count"},
		{"mate", 99, "b3", "a3", "checkmate"},
		{"pawn resets", 99, "p15", "p14", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db, _, _, two := authoritativeGame(t)
			p := rules.Position{Owned: [2]rules.Color{rules.White, rules.Black}, Turn: rules.Player2, Ply: 151}
			for at, piece := range map[string]rules.Piece{
				"a1": {Color: rules.White, Role: rules.King}, "i16": {Color: rules.Black, Role: rules.King},
				"b1": {Color: rules.Ash, Role: rules.Pawn}, "b2": {Color: rules.Ash, Role: rules.Pawn},
				"b3": {Color: rules.Black, Role: rules.Rook}, "p15": {Color: rules.Black, Role: rules.Pawn},
			} {
				p.Board[square(t, at)] = piece
			}
			setPosition(t, db, p)
			draws := rules.NewDrawHistory(p)
			draws.QuietPlies = tc.quiet
			data, err := json.Marshal(draws)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := db.db.Exec(`UPDATE games SET draw_history=?`, string(data)); err != nil {
				t.Fatal(err)
			}
			move, err := db.ApplyMove(testContext, "RULES", two, protocol.ClientMove{Seq: 152, Orig: tc.orig, Dest: tc.dest})
			if err != nil {
				t.Fatal(err)
			}
			if tc.end != "" {
				var winner protocol.Seat
				if tc.end == "checkmate" {
					winner = protocol.SeatPlayer2
				}
				requireResult(t, move.Position.Game, tc.end, winner)
				return
			}
			if move.Position.Game.Result != nil {
				t.Fatalf("unexpected result: %+v", move.Position.Game.Result)
			}
		})
	}
}

func TestSchemaTwoBackfillsRepetitionFromVerifiedHistory(t *testing.T) {
	db, path, one, two := authoritativeGame(t)
	playKnightCycle(t, db, one, two, 0, 7)
	if _, err := db.db.Exec(`
		ALTER TABLE games DROP COLUMN lifecycle_version;
		ALTER TABLE games DROP COLUMN draw_offer;
		ALTER TABLE games DROP COLUMN draw_history;
		ALTER TABLE games DROP COLUMN result_reason;
		ALTER TABLE games DROP COLUMN winner_seat;
		PRAGMA user_version=2;
	`); err != nil {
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
	playKnightCycle(t, db, one, two, 7, 8)
	state, err := db.Snapshot(testContext, "RULES", one)
	if err != nil || len(state.Moves) != 8 || state.Position.Game.Version != 8 {
		t.Fatalf("missing backfilled repetitions or history: %+v %v", state, err)
	}
	requireResult(t, state.Position.Game, "repetition", "")
}

func TestDrawOfferSurvivesOffererMoveAndExpiresOnOpponentMove(t *testing.T) {
	db, _, one, two := authoritativeGame(t)
	playKnightCycle(t, db, one, two, 0, 2)
	command := protocol.GameCommand{Kind: "offer_draw", Version: 3}
	if _, err := db.ApplyGameCommand(testContext, "RULES", one, command); err != nil {
		t.Fatal(err)
	}
	playKnightCycle(t, db, one, two, 2, 3)
	if _, err := db.ApplyMove(testContext, "RULES", two, protocol.ClientMove{Seq: 4, Orig: "e14", Dest: "e14"}); err == nil {
		t.Fatal("expected illegal move")
	}
	state, err := db.Snapshot(testContext, "RULES", two)
	if err != nil || state.Position.Game.DrawOffer != protocol.SeatPlayer1 || state.Position.Game.Version != 4 {
		t.Fatalf("offer changed before opponent's accepted move: %+v %v", state, err)
	}
	playKnightCycle(t, db, one, two, 3, 4)
	command = protocol.GameCommand{Kind: "accept_draw", Version: 6}
	if _, err := db.ApplyGameCommand(testContext, "RULES", two, command); !errors.Is(err, rooms.ErrGameCommand) {
		t.Fatalf("accepted an expired offer: %v", err)
	}
}

func TestResignationAndMoveCompeteAcrossConnections(t *testing.T) {
	db, path, one, two := authoritativeGame(t)
	other, err := OpenSQLite(path)
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()

	start := make(chan struct{})
	move := make(chan error, 1)
	resign := make(chan error, 1)
	go func() {
		<-start
		_, err := db.ApplyMove(testContext, "RULES", one, protocol.ClientMove{Seq: 1, Orig: "e2", Dest: "e4"})
		move <- err
	}()
	go func() {
		<-start
		_, err := other.ApplyGameCommand(testContext, "RULES", two, protocol.GameCommand{Kind: "resign", Version: 1})
		resign <- err
	}()
	close(start)
	moveErr, resignErr := <-move, <-resign
	state, err := db.Snapshot(testContext, "RULES", one)
	if err != nil {
		t.Fatal(err)
	}
	switch {
	case resignErr == nil && errors.Is(moveErr, rooms.ErrGameInactive):
		requireResult(t, state.Position.Game, "resignation", protocol.SeatPlayer1)
		if state.Seq != 0 || len(state.Moves) != 0 {
			t.Fatal("move committed after resignation")
		}
	case moveErr == nil && errors.Is(resignErr, rooms.ErrBadSequence):
		if state.Seq != 1 || len(state.Moves) != 1 || state.Position.Game.Result != nil {
			t.Fatal("stale resignation changed the game")
		}
	default:
		t.Fatalf("expected exactly one accepted action, got move=%v resign=%v", moveErr, resignErr)
	}
}
