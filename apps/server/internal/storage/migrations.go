package storage

import (
	"context"
	"database/sql"

	"github.com/opensovereignchess/osc-ui/apps/server/internal/rules"
)

const legacyNotice = "This game predates server rule validation and is read-only. Its seats and history are preserved. Create a new room to play with authoritative rules."

func initialState() string {
	data, err := rules.Initial().Encode()
	if err != nil {
		panic(err)
	}
	return string(data)
}

// Version 2 does not infer legality by silently replaying untrusted histories.
// Only pristine games can be initialized safely; all others remain inspectable
// and receive an explicit read-only notice. No users, seats or moves are deleted.
func migratePositions(ctx context.Context, tx *sql.Tx) error {
	for _, statement := range []string{
		`ALTER TABLE games ADD COLUMN current_state TEXT`,
		`ALTER TABLE games ADD COLUMN read_only_reason TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE moves ADD COLUMN action_json TEXT`,
		`ALTER TABLE moves ADD COLUMN notation TEXT NOT NULL DEFAULT ''`,
	} {
		if _, err := tx.ExecContext(ctx, statement); err != nil {
			return err
		}
	}
	if _, err := tx.ExecContext(ctx, `UPDATE games SET current_state = ? WHERE seq = 0 AND turn_seat = 'player1' AND NOT EXISTS (SELECT 1 FROM moves WHERE moves.game_id = games.id)`, initialState()); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, `UPDATE games SET read_only_reason = ? WHERE current_state IS NULL`, legacyNotice)
	return err
}
