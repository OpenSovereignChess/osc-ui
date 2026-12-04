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
}

// PositionView is a transitional client setup snapshot, not the persisted engine state.
type PositionView struct {
	FEN string `json:"fen"`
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
}

type Player struct {
	ID   string `json:"id"`
	Seat Seat   `json:"seat"`
}

type RoomState struct {
	Position                 *PositionView `json:"position,omitempty"`
	InitialPosition          *PositionView `json:"initialPosition,omitempty"`
	HistoryUnavailableReason string        `json:"historyUnavailableReason,omitempty"`
	ReadOnlyReason           string        `json:"readOnlyReason,omitempty"`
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

// RoomEntry describes whether a visit can connect without claiming a new seat.
type RoomEntry struct {
	RoomCode     string `json:"roomCode"`
	YourSeat     *Seat  `json:"yourSeat"`
	ClaimedSeats int    `json:"claimedSeats"`
}

type MyGamesResponse struct {
	Games []ActiveGameSummary `json:"games"`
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
