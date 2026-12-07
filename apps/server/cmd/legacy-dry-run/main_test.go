package main

import (
	"bytes"
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRunReportsSuccessAndAllFailures(t *testing.T) {
	path := filepath.Join(t.TempDir(), "legacy.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`
		CREATE TABLE games (id TEXT, room_code TEXT, seq INTEGER, turn_seat TEXT);
		CREATE TABLE moves (game_id TEXT, seq INTEGER, seat TEXT, kind TEXT, orig TEXT, dest TEXT, promotion TEXT, color TEXT);
		INSERT INTO games VALUES ('empty','EMPTY',0,'player1'), ('played','PLAYED',1,'player2');
		INSERT INTO moves VALUES ('played',1,'player1','','e2','e4','','');
	`); err != nil {
		t.Fatal(err)
	}
	var out, stderr bytes.Buffer
	if code := run(context.Background(), path, &out, &stderr); code != 0 || stderr.Len() != 0 || !strings.Contains(out.String(), "OK   EMPTY: 0 moves") || !strings.Contains(out.String(), "OK   PLAYED: 1 moves") || !strings.Contains(out.String(), "Ready: 2 games") {
		t.Fatalf("successful preflight: exit=%d stdout=%s stderr=%s", code, &out, &stderr)
	}
	if _, err := db.Exec(`UPDATE games SET turn_seat='player2' WHERE id='empty'; UPDATE moves SET dest='p16'`); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	stderr.Reset()
	if code := run(context.Background(), path, &out, &stderr); code == 0 || !strings.Contains(out.String(), "FAIL EMPTY (will be deleted at startup):") || !strings.Contains(out.String(), "FAIL PLAYED (will be deleted at startup):") || !strings.Contains(stderr.String(), "dry run made no changes") {
		t.Fatalf("failed preflight: exit=%d stdout=%s stderr=%s", code, &out, &stderr)
	}
	if _, err := db.Exec(`PRAGMA user_version=2`); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	stderr.Reset()
	if code := run(context.Background(), path, &out, &stderr); code != 0 || !strings.Contains(out.String(), "startup will not run legacy conversion") || strings.Contains(out.String(), "Ready:") {
		t.Fatalf("already migrated: exit=%d stdout=%s stderr=%s", code, &out, &stderr)
	}
}

func TestRunRefusesMissingDatabase(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "missing.db")
	for _, path := range []string{"", missing} {
		var out, stderr bytes.Buffer
		if code := run(context.Background(), path, &out, &stderr); code == 0 || !strings.Contains(stderr.String(), "dry run failed:") {
			t.Fatalf("missing database: exit=%d stdout=%s stderr=%s", code, &out, &stderr)
		}
	}
	if _, err := os.Stat(missing); !os.IsNotExist(err) {
		t.Fatalf("preflight created database: %v", err)
	}
}
