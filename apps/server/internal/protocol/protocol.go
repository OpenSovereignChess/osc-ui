package protocol

import (
	"bytes"
	"encoding/json"
	"errors"
)

const (
	TypeJoinRoom     = "join_room"
	TypeMakeMove     = "make_move"
	TypeRoomState    = "room_state"
	TypePlayerJoined = "player_joined"
	TypePlayerLeft   = "player_left"
	TypeMoveApplied  = "move_applied"
	TypeMoveRejected = "move_rejected"
	TypeGameCommand  = "game_command"
	TypeGameUpdated  = "game_updated"
	TypeGameRejected = "game_rejected"
	TypeError        = "error"
)

type Seat string

const (
	SeatPlayer1  Seat = "player1"
	SeatPlayer2  Seat = "player2"
	SeatObserver Seat = "observer"
)

type Envelope struct {
	Type    string          `json:"type"`
	Payload json.RawMessage `json:"payload,omitempty"`
}

type JoinRoom struct {
	RoomCode string `json:"roomCode"`
}

type ClientMove struct {
	Seq       int    `json:"seq"`
	Kind      string `json:"kind,omitempty"`
	Orig      string `json:"orig,omitempty"`
	Dest      string `json:"dest,omitempty"`
	Promotion string `json:"promotion,omitempty"`
	Color     string `json:"color,omitempty"`
	Rook      string `json:"rook,omitempty"`
	KingTo    string `json:"kingTo,omitempty"`
}

// PositionView is a rendering snapshot, never the persisted engine state.
// FEN remains for the Phase 3 client bridge; online clients use the explicit fields.
type PositionView struct {
	FEN           string                 `json:"fen"`
	Revision      uint64                 `json:"revision"`
	Pieces        map[string]RenderPiece `json:"pieces"`
	Turn          Seat                   `json:"turn"`
	Owned         map[Seat]string        `json:"owned"`
	Controlled    map[Seat][]string      `json:"controlled"`
	Check         string                 `json:"check,omitempty"`
	Status        string                 `json:"status"`
	TurnStartedAt string                 `json:"-"`
	TurnElapsedMS *int64                 `json:"turnElapsedMs,omitempty"`
	LastAction    *ClientMove            `json:"lastAction,omitempty"`
	Notation      string                 `json:"notation,omitempty"`
	LegalActions  []LegalOption          `json:"legalActions,omitempty"`
	Game          *GameState             `json:"game,omitempty"`
}

type RenderPiece struct {
	Color string `json:"color"`
	Role  string `json:"role"`
}

// Preview is a presentation-only patch: null removes a piece. The browser must
// not commit it to confirmed state, history, ownership or status before acceptance.
type LegalOption struct {
	Action  ClientMove              `json:"action"`
	Label   string                  `json:"label,omitempty"`
	Preview map[string]*RenderPiece `json:"preview"`
}

// Version orders both moves and game commands. Seq remains the board revision,
// so offering a draw or resigning never creates a fake move in history.
type GameState struct {
	Version   int         `json:"version"`
	DrawOffer Seat        `json:"drawOffer,omitempty"`
	Result    *GameResult `json:"result,omitempty"`
}

type GameResult struct {
	Reason      string `json:"reason"`
	Winner      Seat   `json:"winner,omitempty"`
	CompletedAt string `json:"completedAt,omitempty"`
}

type GameCommand struct {
	Version int    `json:"version"` // Expected next version.
	Kind    string `json:"kind"`
}

type GameUpdate struct {
	Seq  int       `json:"seq"`
	Game GameState `json:"game"`
}

type GameRejected struct {
	Code    string `json:"code"`
	Reason  string `json:"reason"`
	Version int    `json:"version"`
}

type Move struct {
	Position  *PositionView `json:"position,omitempty"`
	Notation  string        `json:"notation,omitempty"`
	Seq       int           `json:"seq"`
	Seat      Seat          `json:"seat"`
	Kind      string        `json:"kind,omitempty"`
	Orig      string        `json:"orig,omitempty"`
	Dest      string        `json:"dest,omitempty"`
	Promotion string        `json:"promotion,omitempty"`
	Color     string        `json:"color,omitempty"`
	Rook      string        `json:"rook,omitempty"`
	KingTo    string        `json:"kingTo,omitempty"`
}

type Player struct {
	ID   string `json:"id"`
	Seat Seat   `json:"seat"`
}

type RoomState struct {
	Position                 *PositionView `json:"position,omitempty"`
	InitialPosition          *PositionView `json:"initialPosition,omitempty"`
	HistoryUnavailableReason string        `json:"historyUnavailableReason,omitempty"`
	RoomCode                 string        `json:"roomCode"`
	You                      Player        `json:"you"`
	Players                  []Player      `json:"players"`
	Turn                     Seat          `json:"turn"`
	Seq                      int           `json:"seq"`
	Moves                    []Move        `json:"moves"`
}

// ActiveGameSummary contains only the information needed by a player's profile.
// A nil YourSeat represents a creator who has not claimed a player seat.
type ActiveGameSummary struct {
	RoomCode     string `json:"roomCode"`
	YourSeat     *Seat  `json:"yourSeat"`
	Turn         Seat   `json:"turn"`
	ClaimedSeats int    `json:"claimedSeats"`
	Seq          int    `json:"seq"`
	CreatedAt    string `json:"createdAt"`
	UpdatedAt    string `json:"updatedAt"`
}

type CompletedGameSummary struct {
	RoomCode  string     `json:"roomCode"`
	YourSeat  Seat       `json:"yourSeat"`
	UpdatedAt string     `json:"updatedAt"`
	Result    GameResult `json:"result"`
}

// RoomEntry describes whether a visit can connect without claiming a new seat.
type RoomEntry struct {
	RoomCode     string `json:"roomCode"`
	YourSeat     *Seat  `json:"yourSeat"`
	ClaimedSeats int    `json:"claimedSeats"`
	Completed    bool   `json:"completed,omitempty"`
}

type MyGamesResponse struct {
	Games          []ActiveGameSummary    `json:"games"`
	CompletedGames []CompletedGameSummary `json:"completedGames"`
}

type PlayerEvent struct {
	Player Player `json:"player"`
}

type MoveRejected struct {
	Code   string `json:"code"`
	Reason string `json:"reason"`
	Seq    int    `json:"seq"`
}

type Error struct {
	Message string `json:"message"`
}

func Decode[T any](payload json.RawMessage) (T, error) {
	var value T
	if len(payload) == 0 {
		return value, errors.New("missing payload")
	}
	decoder := json.NewDecoder(bytes.NewReader(payload))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&value); err != nil {
		return value, err
	}
	return value, nil
}

func Encode(messageType string, payload any) ([]byte, error) {
	body, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	return json.Marshal(Envelope{Type: messageType, Payload: body})
}
