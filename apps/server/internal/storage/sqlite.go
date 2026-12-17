package storage

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/base32"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/opensovereignchess/osc-ui/apps/server/internal/gameops"
	"github.com/opensovereignchess/osc-ui/apps/server/internal/protocol"
	"github.com/opensovereignchess/osc-ui/apps/server/internal/rooms"
	"github.com/opensovereignchess/osc-ui/apps/server/internal/rules"
	_ "modernc.org/sqlite"
)

type SQLite struct {
	db *sql.DB
}

func OpenSQLite(path string) (*SQLite, error) {
	// Reserve the writer before reading a revision, including across independent
	// connections. A competing submission then observes the committed revision
	// rather than failing a deferred-transaction upgrade with SQLITE_BUSY.
	name, query, _ := strings.Cut(path, "?")
	params, err := url.ParseQuery(query)
	if err != nil {
		return nil, err
	}
	params.Set("_txlock", "immediate")
	params.Add("_pragma", "foreign_keys(1)")
	params.Add("_pragma", "busy_timeout(5000)")
	db, err := sql.Open("sqlite", name+"?"+params.Encode())
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	store := &SQLite{db: db}
	if err := store.init(context.Background()); err != nil {
		_ = db.Close()
		return nil, err
	}
	return store, nil
}

func (s *SQLite) Close() error {
	return s.db.Close()
}

func (s *SQLite) init(ctx context.Context) error {
	for _, pragma := range []string{`PRAGMA journal_mode = WAL`, `PRAGMA foreign_keys = ON`, `PRAGMA busy_timeout = 5000`} {
		if _, err := s.db.ExecContext(ctx, pragma); err != nil {
			return err
		}
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer rollback(tx)
	var version int
	if err := tx.QueryRowContext(ctx, `PRAGMA user_version`).Scan(&version); err != nil {
		return err
	}
	if version > 3 {
		return fmt.Errorf("unsupported database schema version %d", version)
	}
	if version == 3 {
		return tx.Commit()
	}
	if version < 2 {
		if err := initLegacySchema(ctx, tx); err != nil {
			return err
		}
		if err := migratePositions(ctx, tx); err != nil {
			return err
		}
	}
	if err := migrateLifecycle(ctx, tx); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `PRAGMA user_version = 3`); err != nil {
		return err
	}
	return tx.Commit()
}

// Version 0 is the original unversioned schema.
func initLegacySchema(ctx context.Context, tx *sql.Tx) error {
	statements := []string{
		`CREATE TABLE IF NOT EXISTS users (
			id TEXT PRIMARY KEY,
			kind TEXT NOT NULL,
			display_name TEXT,
			created_at TEXT NOT NULL,
			last_seen_at TEXT NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS sessions (
			id TEXT PRIMARY KEY,
			user_id TEXT NOT NULL REFERENCES users(id),
			token_hash TEXT NOT NULL UNIQUE,
			created_at TEXT NOT NULL,
			last_seen_at TEXT NOT NULL,
			expires_at TEXT
		)`,
		`CREATE TABLE IF NOT EXISTS games (
			id TEXT PRIMARY KEY,
			room_code TEXT NOT NULL UNIQUE,
			status TEXT NOT NULL,
			turn_seat TEXT NOT NULL,
			seq INTEGER NOT NULL DEFAULT 0,
			created_by_user_id TEXT REFERENCES users(id),
			created_at TEXT NOT NULL,
			updated_at TEXT NOT NULL,
			completed_at TEXT
		)`,
		`CREATE TABLE IF NOT EXISTS game_seats (
			game_id TEXT NOT NULL REFERENCES games(id) ON DELETE CASCADE,
			seat TEXT NOT NULL,
			user_id TEXT NOT NULL REFERENCES users(id),
			claimed_at TEXT NOT NULL,
			PRIMARY KEY (game_id, seat),
			UNIQUE (game_id, user_id)
		)`,
		`CREATE TABLE IF NOT EXISTS moves (
			game_id TEXT NOT NULL REFERENCES games(id) ON DELETE CASCADE,
			seq INTEGER NOT NULL,
			seat TEXT NOT NULL,
			kind TEXT NOT NULL DEFAULT '',
			orig TEXT NOT NULL DEFAULT '',
			dest TEXT NOT NULL DEFAULT '',
			promotion TEXT NOT NULL DEFAULT '',
			color TEXT NOT NULL DEFAULT '',
			created_at TEXT NOT NULL,
			PRIMARY KEY (game_id, seq)
		)`,
	}
	for _, statement := range statements {
		if _, err := tx.ExecContext(ctx, statement); err != nil {
			return err
		}
	}
	return nil
}

func (s *SQLite) CreateAnonymousSession(ctx context.Context, tokenHash string) (string, error) {
	now := nowString()
	userID := prefixedID("usr")
	sessionID := prefixedID("ses")

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return "", err
	}
	defer rollback(tx)

	if _, err := tx.ExecContext(ctx, `INSERT INTO users (id, kind, created_at, last_seen_at) VALUES (?, 'anonymous', ?, ?)`, userID, now, now); err != nil {
		return "", err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO sessions (id, user_id, token_hash, created_at, last_seen_at) VALUES (?, ?, ?, ?, ?)`, sessionID, userID, tokenHash, now, now); err != nil {
		return "", err
	}
	if err := tx.Commit(); err != nil {
		return "", err
	}
	return userID, nil
}

func (s *SQLite) UserByTokenHash(ctx context.Context, tokenHash string) (string, bool, error) {
	var userID string
	err := s.db.QueryRowContext(ctx, `
		SELECT users.id
		FROM sessions
		JOIN users ON users.id = sessions.user_id
		WHERE sessions.token_hash = ?
			AND (sessions.expires_at IS NULL OR sessions.expires_at > ?)
	`, tokenHash, nowString()).Scan(&userID)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	now := nowString()
	if _, err := s.db.ExecContext(ctx, `UPDATE users SET last_seen_at = ? WHERE id = ?`, now, userID); err != nil {
		return "", false, err
	}
	if _, err := s.db.ExecContext(ctx, `UPDATE sessions SET last_seen_at = ? WHERE token_hash = ?`, now, tokenHash); err != nil {
		return "", false, err
	}
	return userID, true, nil
}

func (s *SQLite) CreateGame(ctx context.Context, roomCode string, createdByUserID string) (*rooms.Room, error) {
	now := nowString()
	code := normalizeCode(roomCode)
	result, err := s.db.ExecContext(ctx, `
		INSERT OR IGNORE INTO games (id, room_code, status, turn_seat, seq, created_by_user_id, created_at, updated_at, current_state)
		VALUES (?, ?, 'active', ?, 0, ?, ?, ?, ?)
	`, prefixedID("gam"), code, protocol.SeatPlayer1, createdByUserID, now, now, initialState())
	if err != nil {
		return nil, err
	}
	rows, err := result.RowsAffected()
	if err != nil {
		return nil, err
	}
	if rows == 0 {
		return nil, rooms.ErrBadSequence
	}
	return &rooms.Room{Code: code}, nil
}

func (s *SQLite) ListMyGames(ctx context.Context, userID string) (protocol.MyGamesResponse, error) {
	games := protocol.MyGamesResponse{Games: []protocol.ActiveGameSummary{}, CompletedGames: []protocol.CompletedGameSummary{}}
	rows, err := s.db.QueryContext(ctx, `
		SELECT g.room_code, mine.seat, g.turn_seat,
			(SELECT COUNT(*) FROM game_seats WHERE game_id = g.id),
			g.seq, g.created_at, g.updated_at, g.status, g.result_reason, g.winner_seat, COALESCE(g.completed_at, '')
		FROM games g
		LEFT JOIN game_seats mine ON mine.game_id = g.id AND mine.user_id = ?
		WHERE g.status = 'active' AND (mine.seat IS NOT NULL OR g.created_by_user_id = ?)
			OR g.status = 'completed' AND mine.seat IS NOT NULL
	`, userID, userID)
	if err != nil {
		return games, err
	}
	defer rows.Close()

	for rows.Next() {
		var game protocol.ActiveGameSummary
		var seat sql.NullString
		var status string
		var result protocol.GameResult
		if err := rows.Scan(&game.RoomCode, &seat, &game.Turn, &game.ClaimedSeats, &game.Seq, &game.CreatedAt, &game.UpdatedAt, &status, &result.Reason, &result.Winner, &result.CompletedAt); err != nil {
			return games, err
		}
		if status == "completed" {
			games.CompletedGames = append(games.CompletedGames, protocol.CompletedGameSummary{
				RoomCode: game.RoomCode, YourSeat: protocol.Seat(seat.String),
				UpdatedAt: game.UpdatedAt, Result: recordedResult(result),
			})
			continue
		}
		if seat.Valid {
			ownedSeat := protocol.Seat(seat.String)
			game.YourSeat = &ownedSeat
		}
		games.Games = append(games.Games, game)
	}
	return games, rows.Err()
}

func (s *SQLite) Exists(ctx context.Context, roomCode string) (bool, error) {
	var exists int
	err := s.db.QueryRowContext(ctx, `SELECT 1 FROM games WHERE room_code = ?`, normalizeCode(roomCode)).Scan(&exists)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return err == nil, err
}

func (s *SQLite) ClaimSeat(ctx context.Context, roomCode string, userID string) (protocol.Seat, bool, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return "", false, err
	}
	defer rollback(tx)

	g, err := loadGame(ctx, tx, roomCode)
	if err != nil {
		return "", false, err
	}

	seat, found, err := seatForUser(ctx, tx, g.id, userID)
	if err != nil || found {
		return seat, false, err
	}
	if g.status != "active" {
		return protocol.SeatObserver, false, nil
	}

	for _, candidate := range []protocol.Seat{protocol.SeatPlayer1, protocol.SeatPlayer2} {
		result, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO game_seats (game_id, seat, user_id, claimed_at) VALUES (?, ?, ?, ?)`, g.id, candidate, userID, nowString())
		if err != nil {
			return "", false, err
		}
		rows, err := result.RowsAffected()
		if err != nil {
			return "", false, err
		}
		if rows == 1 {
			if err := tx.Commit(); err != nil {
				return "", false, err
			}
			return candidate, true, nil
		}
		seat, found, err = seatForUser(ctx, tx, g.id, userID)
		if err != nil || found {
			if err := tx.Commit(); err != nil {
				return "", false, err
			}
			return seat, false, err
		}
	}

	if err := tx.Commit(); err != nil {
		return "", false, err
	}
	return protocol.SeatObserver, false, nil
}

func (s *SQLite) Snapshot(ctx context.Context, roomCode string, userID string) (protocol.RoomState, error) {
	code := normalizeCode(roomCode)
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return protocol.RoomState{}, err
	}
	defer rollback(tx)
	g, err := loadGame(ctx, tx, code)
	if err != nil {
		return protocol.RoomState{}, err
	}

	players := []protocol.Player{}
	you := protocol.Player{ID: userID, Seat: protocol.SeatObserver}
	rows, err := tx.QueryContext(ctx, `SELECT user_id, seat FROM game_seats WHERE game_id = ? ORDER BY seat`, g.id)
	if err != nil {
		return protocol.RoomState{}, err
	}
	defer rows.Close()
	for rows.Next() {
		var player protocol.Player
		if err := rows.Scan(&player.ID, &player.Seat); err != nil {
			return protocol.RoomState{}, err
		}
		players = append(players, player)
		if player.ID == userID {
			you.Seat = player.Seat
		}
	}
	if err := rows.Err(); err != nil {
		return protocol.RoomState{}, err
	}

	moves, actions, err := loadMoves(ctx, tx, g.id)
	if err != nil {
		return protocol.RoomState{}, err
	}
	p, _, err := g.position()
	if err != nil {
		return protocol.RoomState{}, err
	}
	var historyUnavailableReason string
	initial, history, err := gameops.History(rules.Initial(), p, moves, actions)
	if err != nil {
		// Archival damage must not prevent recovery of the saved live game.
		historyUnavailableReason = "History navigation is unavailable for this game."
	} else {
		moves = history
	}
	view := gameops.LiveView(p, &g.game)
	// Lifecycle updates can change games.updated_at without advancing the turn.
	if err := tx.QueryRowContext(ctx, `
		SELECT COALESCE(CASE WHEN seq = 0 THEN
			(SELECT claimed_at FROM game_seats WHERE game_id = games.id AND seat = ?)
		ELSE
			(SELECT created_at FROM moves WHERE game_id = games.id AND seq = games.seq)
		END, '')
		FROM games WHERE id = ?
	`, protocol.SeatPlayer1, g.id).Scan(&view.TurnStartedAt); err != nil {
		return protocol.RoomState{}, err
	}
	if len(moves) > 0 {
		last := moves[len(moves)-1]
		if last.Position != nil {
			view.LastAction, view.Notation = last.Position.LastAction, last.Notation
		}
	}
	return protocol.RoomState{Position: view, InitialPosition: initial, HistoryUnavailableReason: historyUnavailableReason, RoomCode: code, You: you, Players: players, Turn: g.turn, Seq: g.seq, Moves: moves}, nil
}

func (s *SQLite) ApplyMove(ctx context.Context, roomCode string, moveUserID string, move protocol.ClientMove) (protocol.Move, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return protocol.Move{}, err
	}
	defer rollback(tx)

	g, err := loadGame(ctx, tx, roomCode)
	if err != nil {
		return protocol.Move{}, err
	}

	seat, found, err := seatForUser(ctx, tx, g.id, moveUserID)
	if err != nil {
		return protocol.Move{}, err
	}
	if !found || seat == protocol.SeatObserver {
		return protocol.Move{}, rooms.ErrNotPlayer
	}
	if g.status != "active" {
		return protocol.Move{}, rooms.ErrGameInactive
	}
	if move.Seq != g.seq+1 {
		return protocol.Move{}, rooms.ErrBadSequence
	}
	if seat != g.turn {
		return protocol.Move{}, rooms.ErrWrongTurn
	}
	position, draws, err := g.position()
	if err != nil {
		return protocol.Move{}, err
	}
	next, action, notation, err := gameops.Apply(position, move)
	if err != nil {
		return protocol.Move{}, err
	}
	encoded, err := next.Encode()
	if err != nil {
		return protocol.Move{}, err
	}
	actionJSON, err := json.Marshal(action)
	if err != nil {
		return protocol.Move{}, err
	}
	canonical := gameops.ClientAction(position, action)
	now := nowString()
	draws.Record(position, action, next)
	drawHistory, err := json.Marshal(draws)
	if err != nil {
		return protocol.Move{}, err
	}
	g.game.Version++
	if g.game.DrawOffer == gameops.OtherSeat(seat) {
		g.game.DrawOffer = ""
	}
	view := gameops.LiveView(next, &g.game)
	g.game.Result = gameops.BoardResult(next, rules.Status(view.Status), draws, now)
	if g.game.Result != nil {
		g.game.DrawOffer = ""
		view.LegalActions = nil
	}
	view.LastAction, view.Notation = &canonical, notation
	view.TurnStartedAt = now
	applied := protocol.Move{Position: view, Notation: notation, Seq: move.Seq, Seat: seat, Kind: move.Kind, Orig: move.Orig, Dest: move.Dest, Promotion: move.Promotion, Color: move.Color, Rook: canonical.Rook, KingTo: canonical.KingTo}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO moves (game_id, seq, seat, kind, orig, dest, promotion, color, created_at, action_json, notation)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`, g.id, applied.Seq, applied.Seat, applied.Kind, applied.Orig, applied.Dest, applied.Promotion, applied.Color, now, string(actionJSON), notation); err != nil {
		return protocol.Move{}, err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE games SET seq = ?, turn_seat = ?, current_state = ?, draw_history = ? WHERE id = ?`, move.Seq, gameops.Seat(next), string(encoded), string(drawHistory), g.id); err != nil {
		return protocol.Move{}, err
	}
	if err := writeLifecycle(ctx, tx, g, now); err != nil {
		return protocol.Move{}, err
	}
	if err := tx.Commit(); err != nil {
		return protocol.Move{}, err
	}
	return applied, nil
}

func decodePosition(state string, seq int, turn protocol.Seat) (rules.Position, error) {
	p, err := rules.Decode([]byte(state))
	if err != nil {
		return rules.Position{}, fmt.Errorf("invalid persisted position: %v", err)
	}
	if seq < 0 || p.Ply != uint64(seq) || gameops.Seat(p) != turn {
		return rules.Position{}, errors.New("inconsistent persisted position revision/turn")
	}
	return p, nil
}

func loadMoves(ctx context.Context, tx *sql.Tx, gameID string) ([]protocol.Move, []string, error) {
	rows, err := tx.QueryContext(ctx, `SELECT seq, seat, kind, orig, dest, promotion, color, notation, action_json FROM moves WHERE game_id = ? ORDER BY seq`, gameID)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	moves := []protocol.Move{}
	actions := []string{}
	for rows.Next() {
		var move protocol.Move
		var action sql.NullString
		if err := rows.Scan(&move.Seq, &move.Seat, &move.Kind, &move.Orig, &move.Dest, &move.Promotion, &move.Color, &move.Notation, &action); err != nil {
			return nil, nil, err
		}
		moves = append(moves, move)
		actions = append(actions, action.String)
	}
	return moves, actions, rows.Err()
}

func seatForUser(ctx context.Context, tx *sql.Tx, gameID string, userID string) (protocol.Seat, bool, error) {
	var seat protocol.Seat
	err := tx.QueryRowContext(ctx, `SELECT seat FROM game_seats WHERE game_id = ? AND user_id = ?`, gameID, userID).Scan(&seat)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	return seat, err == nil, err
}

func rollback(tx *sql.Tx) {
	_ = tx.Rollback()
}

func normalizeCode(code string) string {
	return strings.ToUpper(strings.TrimSpace(code))
}

func nowString() string {
	return time.Now().UTC().Format(time.RFC3339Nano)
}

func prefixedID(prefix string) string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	return fmt.Sprintf("%s_%s", prefix, strings.TrimRight(base32.StdEncoding.EncodeToString(b[:]), "="))
}
