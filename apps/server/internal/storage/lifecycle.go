package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/opensovereignchess/osc-ui/apps/server/internal/gameops"
	"github.com/opensovereignchess/osc-ui/apps/server/internal/protocol"
	"github.com/opensovereignchess/osc-ui/apps/server/internal/rooms"
	"github.com/opensovereignchess/osc-ui/apps/server/internal/rules"
)

type savedGame struct {
	id, status, state, drawHistory string
	turn                           protocol.Seat
	seq                            int
	game                           protocol.GameState
}

func loadGame(ctx context.Context, tx *sql.Tx, code string) (savedGame, error) {
	var g savedGame
	var result protocol.GameResult
	err := tx.QueryRowContext(ctx, `
		SELECT id, status, turn_seat, seq, COALESCE(current_state, ''),
			lifecycle_version, draw_offer, draw_history, result_reason, winner_seat, COALESCE(completed_at, '')
		FROM games WHERE room_code = ?
	`, normalizeCode(code)).Scan(&g.id, &g.status, &g.turn, &g.seq, &g.state,
		&g.game.Version, &g.game.DrawOffer, &g.drawHistory, &result.Reason, &result.Winner, &result.CompletedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return savedGame{}, rooms.ErrRoomNotFound
	}
	if err != nil {
		return savedGame{}, err
	}
	if g.status != "active" {
		result = recordedResult(result)
		g.game.Result = &result
	}
	return g, nil
}

func recordedResult(result protocol.GameResult) protocol.GameResult {
	if result.Reason == "" {
		result.Reason = "legacy"
	}
	return result
}

func (g savedGame) position() (rules.Position, rules.DrawHistory, error) {
	p, err := decodePosition(g.state, g.seq, g.turn)
	if err != nil {
		return p, rules.DrawHistory{}, err
	}
	if g.drawHistory == "" {
		return p, rules.NewDrawHistory(p), nil
	}
	var draws rules.DrawHistory
	if err := json.Unmarshal([]byte(g.drawHistory), &draws); err != nil {
		return p, draws, fmt.Errorf("invalid persisted draw history: %w", err)
	}
	count, quiet := draws.Current(p)
	if count < 1 || quiet < 0 || quiet > g.seq {
		return p, draws, errors.New("inconsistent persisted draw history")
	}
	return p, draws, nil
}

func otherSeat(seat protocol.Seat) protocol.Seat {
	if seat == protocol.SeatPlayer1 {
		return protocol.SeatPlayer2
	}
	return protocol.SeatPlayer1
}

func boardResult(p rules.Position, status rules.Status, draws rules.DrawHistory, now string) *protocol.GameResult {
	result := &protocol.GameResult{CompletedAt: now}
	switch {
	case status == rules.Checkmate:
		result.Reason, result.Winner = "checkmate", otherSeat(gameops.Seat(p))
	case status == rules.Stalemate:
		result.Reason = "stalemate"
	case p.DeadPosition():
		result.Reason = "dead_position"
	default:
		result.Reason = rules.AutomaticDraw(draws.Current(p))
		if result.Reason == "" {
			return nil
		}
	}
	return result
}

// writeLifecycle runs in the same immediate transaction as any board change.
func writeLifecycle(ctx context.Context, tx *sql.Tx, g savedGame, now string) error {
	status := "active"
	result := protocol.GameResult{}
	var completedAt any
	if g.game.Result != nil {
		status = "completed"
		result = *g.game.Result
		completedAt = result.CompletedAt
		g.game.DrawOffer = ""
	}
	_, err := tx.ExecContext(ctx, `
		UPDATE games SET status = ?, lifecycle_version = ?, draw_offer = ?, result_reason = ?,
			winner_seat = ?, completed_at = ?, updated_at = ? WHERE id = ?
	`, status, g.game.Version, g.game.DrawOffer, result.Reason, result.Winner, completedAt, now, g.id)
	return err
}

func gameCommandError(message string) error {
	return fmt.Errorf("%w: %s", rooms.ErrGameCommand, message)
}

func (s *SQLite) ApplyGameCommand(ctx context.Context, code, userID string, command protocol.GameCommand) (protocol.GameUpdate, error) {
	var update protocol.GameUpdate
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return update, err
	}
	defer rollback(tx)
	g, err := loadGame(ctx, tx, code)
	if err != nil {
		return update, err
	}
	seat, found, err := seatForUser(ctx, tx, g.id, userID)
	if err != nil {
		return update, err
	}
	if !found || seat == protocol.SeatObserver {
		return update, rooms.ErrNotPlayer
	}
	if g.status != "active" {
		return update, rooms.ErrGameInactive
	}
	if command.Version != g.game.Version+1 {
		return update, rooms.ErrBadSequence
	}
	var players int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM game_seats WHERE game_id = ?`, g.id).Scan(&players); err != nil {
		return update, err
	}
	if players != 2 {
		return update, gameCommandError("both player seats must be filled")
	}
	if _, _, err := g.position(); err != nil {
		return update, err
	}
	now := nowString()
	switch command.Kind {
	case "offer_draw":
		if g.seq < 2 || g.game.DrawOffer != "" {
			return update, gameCommandError("cannot offer a draw now")
		}
		g.game.DrawOffer = seat
	case "accept_draw", "decline_draw":
		if g.game.DrawOffer != otherSeat(seat) {
			return update, gameCommandError("no draw offer from your opponent")
		}
		g.game.DrawOffer = ""
		if command.Kind == "accept_draw" {
			g.game.Result = &protocol.GameResult{Reason: "agreement", CompletedAt: now}
		}
	case "resign":
		g.game.Result = &protocol.GameResult{Reason: "resignation", Winner: otherSeat(seat), CompletedAt: now}
	default:
		return update, gameCommandError("unknown game command")
	}
	if g.game.Result != nil {
		g.game.DrawOffer = ""
	}
	g.game.Version = command.Version
	if err := writeLifecycle(ctx, tx, g, now); err != nil {
		return update, err
	}
	if err := tx.Commit(); err != nil {
		return update, err
	}
	return protocol.GameUpdate{Seq: g.seq, Game: g.game}, nil
}
