package storage

import (
	"context"
	"database/sql"

	"github.com/opensovereignchess/osc-ui/apps/server/internal/rules"
)

func initialState() string {
	data, err := rules.Initial().Encode()
	if err != nil {
		panic(err)
	}
	return string(data)
}

// Version 2 converts every legacy game through the authoritative engine. Any
// incompatible history aborts the entire migration, including DDL. No original
// users, sessions, seats, protocol move fields or game metadata are rewritten.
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
	return (LegacyConversionReport{Games: games}).Err()
}
