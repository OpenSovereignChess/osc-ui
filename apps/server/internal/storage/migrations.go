package storage

import (
	"context"
	"database/sql"
	"log"

	"github.com/opensovereignchess/osc-ui/apps/server/internal/rules"
)

func initialState() string {
	data, err := rules.Initial().Encode()
	if err != nil {
		panic(err)
	}
	return string(data)
}

// Version 2 converts compatible legacy games and deletes incompatible games
// (with cascading moves/seats). Users and sessions are preserved. Database errors
// roll back all conversion, deletion and DDL together.
func migratePositions(ctx context.Context, tx *sql.Tx) error {
	for _, statement := range []string{
		`ALTER TABLE games ADD COLUMN current_state TEXT`,
		`ALTER TABLE moves ADD COLUMN action_json TEXT`,
		`ALTER TABLE moves ADD COLUMN notation TEXT NOT NULL DEFAULT ''`,
	} {
		if _, err := tx.ExecContext(ctx, statement); err != nil {
			return err
		}
	}
	games, err := convertLegacyGames(ctx, tx, true)
	if err != nil {
		return err
	}
	for _, game := range games {
		if game.Error != "" {
			log.Printf("legacy migration: room %s marked for deletion on commit: %s", game.RoomCode, game.Error)
		}
	}
	return nil
}
