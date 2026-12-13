package storage

import (
	"bytes"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/opensovereignchess/osc-ui/apps/server/internal/gameops"
	"github.com/opensovereignchess/osc-ui/apps/server/internal/protocol"
	"github.com/opensovereignchess/osc-ui/apps/server/internal/rules"
)

// An actual pre-versioning database, not a database initialized by current code.
const legacySchema = `
CREATE TABLE users (id TEXT PRIMARY KEY, kind TEXT NOT NULL, display_name TEXT, created_at TEXT NOT NULL, last_seen_at TEXT NOT NULL);
CREATE TABLE sessions (id TEXT PRIMARY KEY, user_id TEXT NOT NULL REFERENCES users(id), token_hash TEXT NOT NULL UNIQUE, created_at TEXT NOT NULL, last_seen_at TEXT NOT NULL, expires_at TEXT);
CREATE TABLE games (id TEXT PRIMARY KEY, room_code TEXT NOT NULL UNIQUE, status TEXT NOT NULL, turn_seat TEXT NOT NULL, seq INTEGER NOT NULL DEFAULT 0, created_by_user_id TEXT REFERENCES users(id), created_at TEXT NOT NULL, updated_at TEXT NOT NULL, completed_at TEXT);
CREATE TABLE game_seats (game_id TEXT NOT NULL REFERENCES games(id) ON DELETE CASCADE, seat TEXT NOT NULL, user_id TEXT NOT NULL REFERENCES users(id), claimed_at TEXT NOT NULL, PRIMARY KEY(game_id,seat), UNIQUE(game_id,user_id));
CREATE TABLE moves (game_id TEXT NOT NULL REFERENCES games(id) ON DELETE CASCADE, seq INTEGER NOT NULL, seat TEXT NOT NULL, kind TEXT NOT NULL DEFAULT '', orig TEXT NOT NULL DEFAULT '', dest TEXT NOT NULL DEFAULT '', promotion TEXT NOT NULL DEFAULT '', color TEXT NOT NULL DEFAULT '', created_at TEXT NOT NULL, PRIMARY KEY(game_id,seq));
INSERT INTO users VALUES ('one','anonymous','Player','created','seen');
INSERT INTO sessions VALUES ('session','one','token','created','seen',NULL);
INSERT INTO games VALUES ('empty','EMPTY','active','player1',0,'one','created','updated',NULL);
INSERT INTO games VALUES ('legal','LEGAL','active','player2',1,'one','created','updated',NULL);
INSERT INTO games VALUES ('illegal','ILLEGAL','active','player2',1,'one','created','updated',NULL);
INSERT INTO game_seats VALUES ('empty','player1','one','claimed');
INSERT INTO game_seats VALUES ('legal','player1','one','claimed');
INSERT INTO game_seats VALUES ('illegal','player1','one','claimed');
INSERT INTO moves VALUES ('legal',1,'player1','','e2','e4','','','moved');
INSERT INTO moves VALUES ('illegal',1,'player1','','a2','a12','queen','','moved');
`

func legacyDatabase(t *testing.T) (string, *sql.DB) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "legacy.db")
	raw, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = raw.Close() })
	if _, err := raw.Exec(legacySchema); err != nil {
		t.Fatal(err)
	}
	return path, raw
}

func compatibleLegacyDatabase(t *testing.T) (string, *sql.DB) {
	t.Helper()
	path, raw := legacyDatabase(t)
	if _, err := raw.Exec(`
		UPDATE moves SET orig='e2', dest='e4', promotion='' WHERE game_id='illegal';
		INSERT INTO moves VALUES ('legal',2,'player2','move','e15','e13','','','second');
		INSERT INTO moves VALUES ('legal',3,'player1','move','e4','e5','','','third');
		UPDATE games SET seq=3 WHERE id='legal';
	`); err != nil {
		t.Fatal(err)
	}
	return path, raw
}

// Compare every original field, excluding only columns introduced by migration.
func originalLegacyData(t *testing.T, db *sql.DB) []string {
	t.Helper()
	var data []string
	for _, table := range []struct{ name, columns string }{
		{"users", "id,kind,display_name,created_at,last_seen_at"},
		{"sessions", "id,user_id,token_hash,created_at,last_seen_at,expires_at"},
		{"games", "id,room_code,status,turn_seat,seq,created_by_user_id,created_at,updated_at,completed_at"},
		{"game_seats", "game_id,seat,user_id,claimed_at"},
		{"moves", "game_id,seq,seat,kind,orig,dest,promotion,color,created_at"},
	} {
		var value string
		query := fmt.Sprintf("SELECT json_group_array(json_array(%s)) FROM (SELECT * FROM %s ORDER BY 1,2)", table.columns, table.name)
		if err := db.QueryRow(query).Scan(&value); err != nil {
			t.Fatal(err)
		}
		data = append(data, value)
	}
	return data
}

func assertUnmigrated(t *testing.T, raw *sql.DB, version int, original []string) {
	t.Helper()
	var got, count int
	if err := raw.QueryRow(`PRAGMA user_version`).Scan(&got); err != nil || got != version {
		t.Fatalf("partial version: %d %v", got, err)
	}
	if err := raw.QueryRow(`SELECT count(*) FROM pragma_table_info('games') WHERE name='current_state'`).Scan(&count); err != nil || count != 0 {
		t.Fatalf("partial game schema: %d %v", count, err)
	}
	if err := raw.QueryRow(`SELECT count(*) FROM pragma_table_info('moves') WHERE name='notation'`).Scan(&count); err != nil || count != 0 {
		t.Fatalf("partial move schema: %d %v", count, err)
	}
	if !reflect.DeepEqual(original, originalLegacyData(t, raw)) {
		t.Fatal("migration/dry run changed original data")
	}
}

func TestLegacyMigrationConvertsAndPreservesData(t *testing.T) {
	for _, version := range []int{0, 1} {
		t.Run(fmt.Sprint(version), func(t *testing.T) {
			path, raw := compatibleLegacyDatabase(t)
			if _, err := raw.Exec(fmt.Sprintf("PRAGMA user_version=%d", version)); err != nil {
				t.Fatal(err)
			}
			original := originalLegacyData(t, raw)
			report, err := DryRunLegacyConversion(testContext, path)
			if err != nil || report.Err() != nil || len(report.Games) != 3 {
				t.Fatalf("dry run: %+v %v", report, err)
			}
			assertUnmigrated(t, raw, version, original)
			db, err := OpenSQLite(path)
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			var gotVersion int
			if err := db.db.QueryRow(`PRAGMA user_version`).Scan(&gotVersion); err != nil || gotVersion != 3 {
				t.Fatalf("version=%d %v", gotVersion, err)
			}
			if !reflect.DeepEqual(original, originalLegacyData(t, db.db)) {
				t.Fatal("migration rewrote original data")
			}
			p := rules.Initial()
			for _, move := range []protocol.ClientMove{
				{Orig: "e2", Dest: "e4"}, {Orig: "e15", Dest: "e13"}, {Orig: "e4", Dest: "e5"},
			} {
				p, _, _, err = gameops.Apply(p, move)
				if err != nil {
					t.Fatal(err)
				}
			}
			state, err := db.Snapshot(testContext, "LEGAL", "one")
			if err != nil || state.Position == nil || state.Position.FEN != gameops.View(p).FEN || state.InitialPosition == nil || state.HistoryUnavailableReason != "" || state.Seq != 3 || len(state.Moves) != 3 || state.You.Seat != protocol.SeatPlayer1 {
				t.Fatalf("converted snapshot: %+v %v", state, err)
			}
			var encoded string
			if err := db.db.QueryRow(`SELECT current_state FROM games WHERE id='legal'`).Scan(&encoded); err != nil {
				t.Fatal(err)
			}
			decoded, err := rules.Decode([]byte(encoded))
			if err != nil || decoded != p {
				t.Fatalf("incomplete converted state: %v", err)
			}
			for _, move := range state.Moves {
				if move.Position == nil || move.Notation == "" {
					t.Fatalf("missing historical view/notation: %+v", move)
				}
			}
			user, ok, err := db.UserByTokenHash(testContext, "token")
			if err != nil || !ok || user != "one" {
				t.Fatalf("session lost: %s %t %v", user, ok, err)
			}
			if err := db.Close(); err != nil {
				t.Fatal(err)
			}
			db, err = OpenSQLite(path)
			if err != nil {
				t.Fatal("migration not idempotent:", err)
			}
			defer db.Close()
			after, err := db.Snapshot(testContext, "LEGAL", user)
			if err != nil || !reflect.DeepEqual(state, after) {
				t.Fatalf("restart lost converted history/state: %+v %v", after, err)
			}
			two, err := db.CreateAnonymousSession(testContext, "second-token")
			if err != nil {
				t.Fatal(err)
			}
			if seat, _, err := db.ClaimSeat(testContext, "LEGAL", two); err != nil || seat != protocol.SeatPlayer2 {
				t.Fatalf("seat recovery: %s %v", seat, err)
			}
			if _, err := db.ApplyMove(testContext, "LEGAL", two, protocol.ClientMove{Seq: 4, Orig: "e13", Dest: "e12"}); err != nil {
				t.Fatal("converted game cannot continue:", err)
			}
			if _, err := db.ApplyMove(testContext, "EMPTY", user, protocol.ClientMove{Seq: 1, Orig: "e2", Dest: "e4"}); err != nil {
				t.Fatal("pristine game cannot continue:", err)
			}
			games, err := db.ListMyGames(testContext, user)
			if err != nil || len(games.Games) != 3 {
				t.Fatalf("legacy games disappeared: %+v %v", games, err)
			}
		})
	}
}

func TestLegacyConversionPreservesSpecialActions(t *testing.T) {
	for _, tc := range []struct {
		name  string
		moves []protocol.ClientMove
	}{
		{"king-promotion", []protocol.ClientMove{
			{Orig: "h2", Dest: "h4"}, {Orig: "e15", Dest: "e13"},
			{Orig: "h4", Dest: "h5"}, {Orig: "e13", Dest: "e12"},
			{Orig: "h5", Dest: "h6"}, {Orig: "e12", Dest: "e11"},
			{Orig: "h6", Dest: "h7", Promotion: "king"},
		}},
		{"defection", []protocol.ClientMove{
			{Orig: "e2", Dest: "e4"}, {Orig: "e15", Dest: "e13"},
			{Orig: "e4", Dest: "e5"}, {Orig: "e13", Dest: "e12"},
			{Kind: "defect", Color: "navy"},
		}},
		{"castle", []protocol.ClientMove{
			{Orig: "k1", Dest: "j3"}, {Orig: "e15", Dest: "e13"},
			{Orig: "i2", Dest: "i4"}, {Orig: "e13", Dest: "e12"},
			{Orig: "j1", Dest: "h3"}, {Orig: "e12", Dest: "e11"},
			{Kind: "castle", Orig: "i1", Dest: "k1"},
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path, raw := compatibleLegacyDatabase(t)
			if _, err := raw.Exec(`DELETE FROM moves WHERE game_id='legal'`); err != nil {
				t.Fatal(err)
			}
			p := rules.Initial()
			var expectedAction rules.Action
			for i, move := range tc.moves {
				seat := gameops.Seat(p)
				var err error
				p, expectedAction, _, err = gameops.Apply(p, move)
				if err != nil {
					t.Fatalf("fixture move %d: %v", i+1, err)
				}
				if _, err := raw.Exec(`INSERT INTO moves VALUES ('legal',?,?,?,?,?,?,?, 'original')`, i+1, seat, move.Kind, move.Orig, move.Dest, move.Promotion, move.Color); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := raw.Exec(`UPDATE games SET seq=?, turn_seat=? WHERE id='legal'`, len(tc.moves), gameops.Seat(p)); err != nil {
				t.Fatal(err)
			}
			report, err := DryRunLegacyConversion(testContext, path)
			if err != nil || report.Err() != nil {
				t.Fatalf("special-action preflight: %+v %v", report, err)
			}
			db, err := OpenSQLite(path)
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			var encoded, actionJSON string
			if err := db.db.QueryRow(`SELECT current_state FROM games WHERE id='legal'`).Scan(&encoded); err != nil {
				t.Fatal(err)
			}
			decoded, err := rules.Decode([]byte(encoded))
			if err != nil || decoded != p {
				t.Fatalf("lost special-action state: %v", err)
			}
			if err := db.db.QueryRow(`SELECT action_json FROM moves WHERE game_id='legal' AND seq=?`, len(tc.moves)).Scan(&actionJSON); err != nil {
				t.Fatal(err)
			}
			action, err := rules.DecodeAction([]byte(actionJSON))
			if err != nil || !reflect.DeepEqual(action, expectedAction) {
				t.Fatalf("lost typed action: %+v %v", action, err)
			}
			state, err := db.Snapshot(testContext, "LEGAL", "one")
			if err != nil || state.InitialPosition == nil || state.HistoryUnavailableReason != "" || len(state.Moves) != len(tc.moves) || state.Position.FEN != gameops.View(p).FEN {
				t.Fatalf("special-action history unavailable: %+v %v", state, err)
			}
		})
	}
}

func TestDryRunReportsAndMigrationDeletesAllIncompatibleGames(t *testing.T) {
	for _, version := range []int{0, 1} {
		t.Run(fmt.Sprint(version), func(t *testing.T) {
			path, raw := legacyDatabase(t)
			if _, err := raw.Exec(fmt.Sprintf("PRAGMA user_version=%d", version)); err != nil {
				t.Fatal(err)
			}
			if _, err := raw.Exec(`UPDATE games SET turn_seat='player2' WHERE id='empty'`); err != nil {
				t.Fatal(err)
			}
			original := originalLegacyData(t, raw)
			report, err := DryRunLegacyConversion(testContext, path)
			if err != nil || report.Err() == nil || len(report.Games) != 3 {
				t.Fatalf("dry run: %+v %v", report, err)
			}
			if report.Games[0].Error == "" || report.Games[1].Error == "" || report.Games[2].Error != "" || !strings.Contains(report.Games[1].Error, "move 1") {
				t.Fatalf("incomplete per-game report: %+v", report)
			}
			assertUnmigrated(t, raw, version, original)
			db, err := OpenSQLite(path)
			if err != nil {
				t.Fatal(err)
			}
			for _, table := range []string{"games", "moves", "game_seats", "users", "sessions"} {
				var count int
				if err := db.db.QueryRow("SELECT COUNT(*) FROM " + table).Scan(&count); err != nil || count != 1 {
					t.Fatalf("%s: count=%d err=%v", table, count, err)
				}
			}
			state, err := db.Snapshot(testContext, "LEGAL", "one")
			if err != nil || state.Position == nil || state.Seq != 1 || state.You.Seat != protocol.SeatPlayer1 {
				t.Fatalf("compatible game lost: %+v %v", state, err)
			}
			var gotVersion int
			if err := db.db.QueryRow(`PRAGMA user_version`).Scan(&gotVersion); err != nil || gotVersion != 3 {
				t.Fatalf("version=%d %v", gotVersion, err)
			}
			if !reflect.DeepEqual(original[:2], originalLegacyData(t, db.db)[:2]) {
				t.Fatal("deleting games changed users/sessions")
			}
			db.Close()
			// Restart must not attempt conversion or deletion again.
			db, err = OpenSQLite(path)
			if err != nil {
				t.Fatal(err)
			}
			db.Close()
		})
	}
}

func TestLegacyConversionRejectsInconsistentHistory(t *testing.T) {
	for _, corruption := range []string{
		`UPDATE moves SET seq=5 WHERE game_id='legal' AND seq=3`,
		`UPDATE moves SET seat='player1' WHERE game_id='legal' AND seq=2`,
		`UPDATE games SET turn_seat='player1' WHERE id='legal'`,
		`UPDATE games SET seq=2 WHERE id='legal'`,
		`DELETE FROM moves WHERE game_id='legal'`,
		`UPDATE games SET seq=-1 WHERE id='empty'`,
		`UPDATE moves SET kind='unknown' WHERE game_id='legal' AND seq=3`,
	} {
		t.Run(corruption, func(t *testing.T) {
			path, raw := compatibleLegacyDatabase(t)
			if _, err := raw.Exec(corruption); err != nil {
				t.Fatal(err)
			}
			original := originalLegacyData(t, raw)
			report, err := DryRunLegacyConversion(testContext, path)
			if err != nil || report.Err() == nil {
				t.Fatalf("inconsistent history accepted: %+v %v", report, err)
			}
			assertUnmigrated(t, raw, 0, original)
			db, err := OpenSQLite(path)
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			for _, game := range report.Games {
				exists, err := db.Exists(testContext, game.RoomCode)
				if err != nil || exists != (game.Error == "") {
					t.Fatalf("dry run and migration disagree for %s: exists=%t err=%v", game.RoomCode, exists, err)
				}
			}
		})
	}
}

func TestDryRunReadsWALWithoutChangingDatabase(t *testing.T) {
	path, raw := compatibleLegacyDatabase(t)
	if _, err := raw.Exec(`PRAGMA journal_mode=WAL; UPDATE games SET status='completed', completed_at='finished' WHERE id='legal'`); err != nil {
		t.Fatal(err)
	}
	original := originalLegacyData(t, raw)
	before := make(map[string][]byte)
	for _, file := range []string{path, path + "-wal"} {
		var err error
		before[file], err = os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
	}
	report, err := DryRunLegacyConversion(testContext, path)
	if err != nil || report.Err() != nil || len(report.Games) != 3 || report.Games[2].Moves != 3 {
		t.Fatalf("WAL dry run: %+v %v", report, err)
	}
	for file, contents := range before {
		after, err := os.ReadFile(file)
		if err != nil || !bytes.Equal(contents, after) {
			t.Fatalf("dry run changed %s: %v", file, err)
		}
	}
	assertUnmigrated(t, raw, 0, original)
	db, err := OpenSQLite(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if !reflect.DeepEqual(original, originalLegacyData(t, db.db)) {
		t.Fatal("migration changed completed game metadata")
	}
	if _, err := db.Snapshot(testContext, "LEGAL", "one"); err != nil {
		t.Fatal("completed game history unavailable:", err)
	}
}

func TestConversionWriteFailureRollsBackAllGames(t *testing.T) {
	path, raw := compatibleLegacyDatabase(t)
	if _, err := raw.Exec(`CREATE TRIGGER reject_conversion BEFORE UPDATE ON games WHEN NEW.id='legal' BEGIN SELECT RAISE(FAIL, 'injected conversion write failure'); END`); err != nil {
		t.Fatal(err)
	}
	original := originalLegacyData(t, raw)
	if db, err := OpenSQLite(path); err == nil {
		db.Close()
		t.Fatal("failed conversion write committed")
	}
	assertUnmigrated(t, raw, 0, original)
}

func TestLegacyDeletionFailureRollsBackConversionAndDeletion(t *testing.T) {
	for _, trigger := range []string{
		`CREATE TRIGGER reject_delete BEFORE DELETE ON games BEGIN SELECT RAISE(FAIL, 'injected deletion failure'); END`,
		`CREATE TRIGGER reject_write BEFORE UPDATE ON games WHEN NEW.id='legal' BEGIN SELECT RAISE(FAIL, 'injected write after deletion failure'); END`,
	} {
		t.Run(trigger, func(t *testing.T) {
			path, raw := legacyDatabase(t)
			if _, err := raw.Exec(trigger); err != nil {
				t.Fatal(err)
			}
			original := originalLegacyData(t, raw)
			if db, err := OpenSQLite(path); err == nil {
				db.Close()
				t.Fatal("failed migration committed")
			}
			assertUnmigrated(t, raw, 0, original)
		})
	}
}

func TestLegacyReadFailureDoesNotDeleteGames(t *testing.T) {
	path, raw := legacyDatabase(t)
	if _, err := raw.Exec(`ALTER TABLE moves RENAME COLUMN orig TO broken_orig`); err != nil {
		t.Fatal(err)
	}
	if _, err := DryRunLegacyConversion(testContext, path); err == nil {
		t.Fatal("database read failure classified as incompatible history")
	}
	if db, err := OpenSQLite(path); err == nil {
		db.Close()
		t.Fatal("database read failure ignored")
	}
	var count, version int
	if err := raw.QueryRow(`SELECT COUNT(*) FROM games`).Scan(&count); err != nil || count != 3 {
		t.Fatalf("read failure deleted games: %d %v", count, err)
	}
	if err := raw.QueryRow(`PRAGMA user_version`).Scan(&version); err != nil || version != 0 {
		t.Fatalf("read failure migrated database: %d %v", version, err)
	}
}

func TestDryRunDoesNotCreateDatabase(t *testing.T) {
	path := filepath.Join(t.TempDir(), "missing.db")
	if _, err := DryRunLegacyConversion(testContext, path); err == nil {
		t.Fatal("nonexistent database accepted")
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("dry run created database", err)
	}
	if _, err := DryRunLegacyConversion(testContext, ""); err == nil {
		t.Fatal("empty path accepted")
	}
}

func TestMigrationFailureRollsBackSchemaAndFutureVersionFailsClosed(t *testing.T) {
	path, raw := legacyDatabase(t)
	if _, err := raw.Exec(`ALTER TABLE moves ADD COLUMN action_json TEXT`); err != nil {
		t.Fatal(err)
	}
	original := originalLegacyData(t, raw)
	if db, err := OpenSQLite(path); err == nil {
		db.Close()
		t.Fatal("broken migration succeeded")
	}
	assertUnmigrated(t, raw, 0, original)
	if _, err := raw.Exec(`PRAGMA user_version=999`); err != nil {
		t.Fatal(err)
	}
	if db, err := OpenSQLite(path); err == nil {
		db.Close()
		t.Fatal("future schema opened")
	}
	if _, err := DryRunLegacyConversion(testContext, path); err == nil {
		t.Fatal("future schema dry run succeeded")
	}
}
