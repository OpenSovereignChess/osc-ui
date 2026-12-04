package storage

import (
	"database/sql"
	"errors"
	"path/filepath"
	"testing"

	"github.com/opensovereignchess/osc-ui/apps/server/internal/protocol"
	"github.com/opensovereignchess/osc-ui/apps/server/internal/rooms"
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

func TestLegacyMigrationPreservesDataAndExplainsReadOnly(t *testing.T) {
	path, raw := legacyDatabase(t)
	if err := raw.Close(); err != nil {
		t.Fatal(err)
	}
	db, err := OpenSQLite(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var version int
	if err := db.db.QueryRow(`PRAGMA user_version`).Scan(&version); err != nil || version != 2 {
		t.Fatalf("version=%d %v", version, err)
	}
	user, ok, err := db.UserByTokenHash(testContext, "token")
	if err != nil || !ok || user != "one" {
		t.Fatalf("session lost: %s %t %v", user, ok, err)
	}
	for _, code := range []string{"LEGAL", "ILLEGAL"} {
		state, err := db.Snapshot(testContext, code, user)
		if err != nil || state.ReadOnlyReason != legacyNotice || state.Position != nil || state.InitialPosition != nil || state.Seq != 1 || len(state.Moves) != 1 || state.You.Seat != protocol.SeatPlayer1 {
			t.Fatalf("%+v %v", state, err)
		}
		var orig, dest, promotion, created, updated string
		if err := db.db.QueryRow(`SELECT orig,dest,promotion,created_at FROM moves WHERE game_id=?`, normalizeLegacyID(code)).Scan(&orig, &dest, &promotion, &created); err != nil {
			t.Fatal(err)
		}
		if created != "moved" || code == "ILLEGAL" && (orig != "a2" || dest != "a12" || promotion != "queen") {
			t.Fatal("history changed")
		}
		if err := db.db.QueryRow(`SELECT updated_at FROM games WHERE room_code=?`, code).Scan(&updated); err != nil || updated != "updated" {
			t.Fatal("migration rewrote metadata")
		}
		// A legal-looking legacy history is also explicitly read-only, never replayed.
		_, err = db.ApplyMove(testContext, code, user, protocol.ClientMove{Seq: 2, Orig: "e2", Dest: "e4"})
		if !errors.Is(err, rooms.ErrLegacyGame) {
			t.Fatal(err)
		}
	}
	empty, err := db.Snapshot(testContext, "EMPTY", user)
	if err != nil || empty.Position == nil || empty.InitialPosition == nil || empty.ReadOnlyReason != "" || len(empty.Moves) != 0 {
		t.Fatalf("empty migration: %+v %v", empty, err)
	}
	if _, err := db.ApplyMove(testContext, "EMPTY", user, protocol.ClientMove{Seq: 1, Orig: "e2", Dest: "e4"}); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	db, err = OpenSQLite(path)
	if err != nil {
		t.Fatal("migration not idempotent:", err)
	}
	defer db.Close()
	games, err := db.ListActiveGames(testContext, user)
	if err != nil || len(games) != 3 {
		t.Fatalf("legacy games disappeared: %+v %v", games, err)
	}
}

func normalizeLegacyID(code string) string {
	if code == "LEGAL" {
		return "legal"
	}
	return "illegal"
}

func TestMigrationFailureRollsBackSchemaAndFutureVersionFailsClosed(t *testing.T) {
	path, raw := legacyDatabase(t)
	if _, err := raw.Exec(`ALTER TABLE moves ADD COLUMN action_json TEXT`); err != nil {
		t.Fatal(err)
	}
	if db, err := OpenSQLite(path); err == nil {
		db.Close()
		t.Fatal("broken migration succeeded")
	}
	var version, count int
	if err := raw.QueryRow(`PRAGMA user_version`).Scan(&version); err != nil || version != 0 {
		t.Fatalf("partial version: %d %v", version, err)
	}
	if err := raw.QueryRow(`SELECT count(*) FROM pragma_table_info('games') WHERE name='current_state'`).Scan(&count); err != nil || count != 0 {
		t.Fatalf("partial schema: %d %v", count, err)
	}
	if err := raw.QueryRow(`SELECT count(*) FROM moves`).Scan(&count); err != nil || count != 2 {
		t.Fatal("migration lost history")
	}
	if _, err := raw.Exec(`PRAGMA user_version=999`); err != nil {
		t.Fatal(err)
	}
	if db, err := OpenSQLite(path); err == nil {
		db.Close()
		t.Fatal("future schema opened")
	}
}
