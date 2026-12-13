package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"path/filepath"
	"strings"

	"github.com/opensovereignchess/osc-ui/apps/server/internal/gameops"
	"github.com/opensovereignchess/osc-ui/apps/server/internal/protocol"
	"github.com/opensovereignchess/osc-ui/apps/server/internal/rules"
)

type LegacyGameConversion struct {
	RoomCode string
	Moves    int
	Error    string
}

type LegacyConversionReport struct {
	SchemaVersion int
	Games         []LegacyGameConversion
}

// Err reports all incompatible games, not just the first failure.
func (r LegacyConversionReport) Err() error {
	var failures []string
	for _, game := range r.Games {
		if game.Error != "" {
			failures = append(failures, fmt.Sprintf("room %s: %s", game.RoomCode, game.Error))
		}
	}
	if len(failures) != 0 {
		return fmt.Errorf("incompatible legacy games (startup will delete these games; dry run made no changes): %s", strings.Join(failures, "; "))
	}
	return nil
}

// DryRunLegacyConversion opens an existing database read-only. It deliberately
// does not use OpenSQLite, which would initialize/migrate the database. A single
// read transaction gives every game the same snapshot, including WAL contents.
// Game conversion failures are in report.Err(); database/open errors are returned
// separately so callers can still print a complete per-game report.
func DryRunLegacyConversion(ctx context.Context, path string) (LegacyConversionReport, error) {
	if path == "" {
		return LegacyConversionReport{}, errors.New("database path is required")
	}
	absolute, err := filepath.Abs(path)
	if err != nil {
		return LegacyConversionReport{}, err
	}
	u := url.URL{Scheme: "file", Path: absolute}
	q := url.Values{"mode": {"ro"}, "_pragma": {"query_only(1)", "busy_timeout(5000)"}}
	u.RawQuery = q.Encode()
	db, err := sql.Open("sqlite", u.String())
	if err != nil {
		return LegacyConversionReport{}, err
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return LegacyConversionReport{}, err
	}
	defer rollback(tx)
	var report LegacyConversionReport
	if err := tx.QueryRowContext(ctx, `PRAGMA user_version`).Scan(&report.SchemaVersion); err != nil {
		return report, err
	}
	switch report.SchemaVersion {
	case 0, 1:
		games, err := convertLegacyGames(ctx, tx, false)
		report.Games = games
		return report, err
	case 2, 3:
		return report, nil // Startup does not reconvert an already migrated database.
	default:
		return report, fmt.Errorf("unsupported database schema version %d", report.SchemaVersion)
	}
}

// Only deterministic history/rules failures permit deletion. Database, read and
// encoding errors must abort the migration rather than discard a game.
var errIncompatibleLegacyGame = errors.New("incompatible legacy game")

type legacyGame struct {
	id, code string
	seq      int
	turn     protocol.Seat
}

type convertedLegacyMove struct {
	seq      int
	action   string
	notation string
}

// Both the dry run and the startup migration use precisely this conversion path.
// Writes, when requested, remain inside the caller's migration transaction.
func convertLegacyGames(ctx context.Context, tx *sql.Tx, save bool) ([]LegacyGameConversion, error) {
	rows, err := tx.QueryContext(ctx, `SELECT id, room_code, seq, turn_seat FROM games ORDER BY room_code`)
	if err != nil {
		return nil, err
	}
	var games []legacyGame
	for rows.Next() {
		var game legacyGame
		if err := rows.Scan(&game.id, &game.code, &game.seq, &game.turn); err != nil {
			rows.Close()
			return nil, err
		}
		games = append(games, game)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return nil, err
	}
	var results []LegacyGameConversion
	for _, game := range games {
		position, moves, conversionErr := convertLegacyGame(ctx, tx, game)
		result := LegacyGameConversion{RoomCode: game.code, Moves: len(moves)}
		if conversionErr != nil {
			if ctx.Err() != nil {
				return results, ctx.Err()
			}
			if !errors.Is(conversionErr, errIncompatibleLegacyGame) {
				return results, conversionErr
			}
			result.Error = conversionErr.Error()
			if save {
				// Foreign keys cascade to moves and game_seats, not users/sessions.
				if _, err := tx.ExecContext(ctx, `DELETE FROM games WHERE id = ?`, game.id); err != nil {
					return results, err
				}
			}
		} else if save {
			for _, move := range moves {
				if _, err := tx.ExecContext(ctx, `UPDATE moves SET action_json = ?, notation = ? WHERE game_id = ? AND seq = ?`, move.action, move.notation, game.id, move.seq); err != nil {
					return results, err
				}
			}
			if _, err := tx.ExecContext(ctx, `UPDATE games SET current_state = ? WHERE id = ?`, position, game.id); err != nil {
				return results, err
			}
		}
		results = append(results, result)
	}
	return results, nil
}

func convertLegacyGame(ctx context.Context, tx *sql.Tx, game legacyGame) (string, []convertedLegacyMove, error) {
	rows, err := tx.QueryContext(ctx, `SELECT seq, seat, kind, orig, dest, promotion, color FROM moves WHERE game_id = ? ORDER BY seq`, game.id)
	if err != nil {
		return "", nil, err
	}
	defer rows.Close()
	p := rules.Initial()
	var moves []convertedLegacyMove
	for rows.Next() {
		var move protocol.ClientMove
		var seat protocol.Seat
		if err := rows.Scan(&move.Seq, &seat, &move.Kind, &move.Orig, &move.Dest, &move.Promotion, &move.Color); err != nil {
			return "", moves, err
		}
		if move.Seq != len(moves)+1 || seat != gameops.Seat(p) {
			return "", moves, fmt.Errorf("%w: move %d: inconsistent revision/seat (expected %d/%s)", errIncompatibleLegacyGame, move.Seq, len(moves)+1, gameops.Seat(p))
		}
		next, action, notation, err := gameops.Apply(p, move)
		if err != nil {
			return "", moves, fmt.Errorf("%w: move %d (%s %s-%s): %w", errIncompatibleLegacyGame, move.Seq, move.Kind, move.Orig, move.Dest, err)
		}
		encoded, err := json.Marshal(action)
		if err != nil {
			return "", moves, err
		}
		moves = append(moves, convertedLegacyMove{seq: move.Seq, action: string(encoded), notation: notation})
		p = next
	}
	if err := rows.Err(); err != nil {
		return "", moves, err
	}
	if game.seq != len(moves) || game.turn != gameops.Seat(p) {
		return "", moves, fmt.Errorf("%w: saved revision/turn %d/%s does not match replay %d/%s", errIncompatibleLegacyGame, game.seq, game.turn, len(moves), gameops.Seat(p))
	}
	encoded, err := p.Encode()
	return string(encoded), moves, err
}
