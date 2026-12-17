package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"log"

	"github.com/opensovereignchess/osc-ui/apps/server/internal/gameops"
	"github.com/opensovereignchess/osc-ui/apps/server/internal/rules"
)

func initialState() string {
	data, err := rules.Initial().Encode()
	if err != nil {
		panic(err)
	}
	return string(data)
}

func migrateLifecycle(ctx context.Context, tx *sql.Tx) error {
	for _, statement := range []string{
		`ALTER TABLE games ADD COLUMN lifecycle_version INTEGER NOT NULL DEFAULT 0`,
		`ALTER TABLE games ADD COLUMN draw_offer TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE games ADD COLUMN draw_history TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE games ADD COLUMN result_reason TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE games ADD COLUMN winner_seat TEXT NOT NULL DEFAULT ''`,
		`UPDATE games SET lifecycle_version = seq`,
	} {
		if _, err := tx.ExecContext(ctx, statement); err != nil {
			return err
		}
	}
	rows, err := tx.QueryContext(ctx, `SELECT room_code FROM games WHERE status = 'active'`)
	if err != nil {
		return err
	}
	defer rows.Close()
	var codes []string
	for rows.Next() {
		var code string
		if err := rows.Scan(&code); err != nil {
			return err
		}
		codes = append(codes, code)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for _, code := range codes {
		g, err := loadGame(ctx, tx, code)
		if err != nil {
			return err
		}
		p, err := decodePosition(g.state, g.seq, g.turn)
		if err != nil {
			log.Printf("lifecycle migration: room %s has an unreadable current position: %v", code, err)
			continue
		}
		moves, actions, err := loadMoves(ctx, tx, g.id)
		if err != nil {
			return err
		}
		initial := rules.Initial()
		draws := rules.NewDrawHistory(initial)
		if err := gameops.Replay(initial, p, moves, actions, func(_ int, before, after rules.Position, action rules.Action) {
			draws.Record(before, action, after)
		}); err != nil {
			log.Printf("lifecycle migration: room %s starts draw tracking at its saved position: %v", code, err)
			draws = rules.NewDrawHistory(p)
		}
		encoded, err := json.Marshal(draws)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE games SET draw_history = ? WHERE id = ?`, string(encoded), g.id); err != nil {
			return err
		}
		now := nowString()
		g.game.Result = gameops.BoardResult(p, p.Status(), draws, now)
		if g.game.Result != nil {
			if err := writeLifecycle(ctx, tx, g, now); err != nil {
				return err
			}
		}
	}
	return nil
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
