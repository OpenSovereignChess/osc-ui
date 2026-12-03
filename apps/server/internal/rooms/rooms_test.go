package rooms_test

import (
	"errors"
	"testing"

	"github.com/opensovereignchess/osc-ui/apps/server/internal/protocol"
	"github.com/opensovereignchess/osc-ui/apps/server/internal/rooms"
	"github.com/opensovereignchess/osc-ui/apps/server/internal/testutil"
)

func newTestStore(t *testing.T) (store *rooms.Store, creator, user1, user2, user3 string) {
	t.Helper()
	db := testutil.OpenSQLite(t)
	return rooms.NewStore(db),
		testutil.CreateUser(t, db, "creator"),
		testutil.CreateUser(t, db, "user1"),
		testutil.CreateUser(t, db, "user2"),
		testutil.CreateUser(t, db, "user3")
}

func TestJoinAutoSeatsPlayersThenObservers(t *testing.T) {
	store, creator, user1, user2, user3 := newTestStore(t)
	room, err := store.Create(creator)
	if err != nil {
		t.Fatalf("create room: %v", err)
	}

	_, player1, err := store.Join(room.Code, user1)
	if err != nil {
		t.Fatalf("join player1: %v", err)
	}
	_, player2, err := store.Join(room.Code, user2)
	if err != nil {
		t.Fatalf("join player2: %v", err)
	}
	_, observer, err := store.Join(room.Code, user3)
	if err != nil {
		t.Fatalf("join observer: %v", err)
	}

	if player1.Seat != protocol.SeatPlayer1 {
		t.Fatalf("expected player1, got %s", player1.Seat)
	}
	if player2.Seat != protocol.SeatPlayer2 {
		t.Fatalf("expected player2, got %s", player2.Seat)
	}
	if observer.Seat != protocol.SeatObserver {
		t.Fatalf("expected observer, got %s", observer.Seat)
	}
}

func TestApplyMoveValidatesTurnAndSequence(t *testing.T) {
	store, creator, user1, user2, _ := newTestStore(t)
	room, err := store.Create(creator)
	if err != nil {
		t.Fatalf("create room: %v", err)
	}
	_, player1, _ := store.Join(room.Code, user1)
	_, player2, _ := store.Join(room.Code, user2)

	_, err = store.ApplyMove(
		room.Code,
		player2.UserID,
		protocol.ClientMove{Seq: 1, Orig: "a2", Dest: "a3"},
	)
	if !errors.Is(err, rooms.ErrWrongTurn) {
		t.Fatalf("expected wrong turn, got %v", err)
	}

	_, err = store.ApplyMove(
		room.Code,
		player1.UserID,
		protocol.ClientMove{Seq: 2, Orig: "a2", Dest: "a3"},
	)
	if !errors.Is(err, rooms.ErrBadSequence) {
		t.Fatalf("expected bad sequence, got %v", err)
	}

	move, err := store.ApplyMove(
		room.Code,
		player1.UserID,
		protocol.ClientMove{Seq: 1, Orig: "e2", Dest: "e4"},
	)
	if err != nil {
		t.Fatalf("apply move: %v", err)
	}
	if move.Seat != protocol.SeatPlayer1 || move.Seq != 1 {
		t.Fatalf("unexpected move: %+v", move)
	}

	state, err := store.Snapshot(room.Code, player2.UserID)
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	if state.Turn != protocol.SeatPlayer2 || state.Seq != 1 || len(state.Moves) != 1 {
		t.Fatalf("unexpected state: %+v", state)
	}
}

func TestApplyMovePreservesTypedActions(t *testing.T) {
	store, creator, user1, user2, _ := newTestStore(t)
	room, err := store.Create(creator)
	if err != nil {
		t.Fatalf("create room: %v", err)
	}
	_, player1, _ := store.Join(room.Code, user1)
	_, player2, _ := store.Join(room.Code, user2)

	if _, err := store.ApplyMove(room.Code, player1.UserID, protocol.ClientMove{Seq: 1, Kind: "castle", Orig: "i1", Dest: "j1"}); err == nil {
		t.Fatal("blocked castle accepted")
	}
	for i, move := range []protocol.ClientMove{
		{Seq: 1, Kind: "move", Orig: "l2", Dest: "l4"},
		{Seq: 2, Kind: "move", Orig: "l15", Dest: "l13"},
		{Seq: 3, Kind: "move", Orig: "l4", Dest: "l5"},
		{Seq: 4, Kind: "move", Orig: "l13", Dest: "l12"},
	} {
		user := player1.UserID
		if i%2 == 1 {
			user = player2.UserID
		}
		if _, err := store.ApplyMove(room.Code, user, move); err != nil {
			t.Fatal(err)
		}
	}
	defect, err := store.ApplyMove(
		room.Code,
		player1.UserID,
		protocol.ClientMove{Seq: 5, Kind: "defect", Color: "red"},
	)
	if err != nil {
		t.Fatalf("apply defection: %v", err)
	}
	if defect.Kind != "defect" || defect.Color != "red" {
		t.Fatalf("unexpected defection: %+v", defect)
	}

	state, err := store.Snapshot(room.Code, player1.UserID)
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	if len(state.Moves) != 5 || state.Moves[4].Color != "red" {
		t.Fatalf("unexpected move history: %+v", state.Moves)
	}
}

func TestObserversCannotMove(t *testing.T) {
	store, creator, user1, user2, user3 := newTestStore(t)
	room, err := store.Create(creator)
	if err != nil {
		t.Fatalf("create room: %v", err)
	}
	_, _, _ = store.Join(room.Code, user1)
	_, _, _ = store.Join(room.Code, user2)
	_, observer, _ := store.Join(room.Code, user3)

	_, err = store.ApplyMove(
		room.Code,
		observer.UserID,
		protocol.ClientMove{Seq: 1, Orig: "a2", Dest: "a3"},
	)
	if !errors.Is(err, rooms.ErrNotPlayer) {
		t.Fatalf("expected observer rejection, got %v", err)
	}
}

func TestLeaveKeepsEmptyRoomJoinable(t *testing.T) {
	store, creator, user1, _, _ := newTestStore(t)
	room, err := store.Create(creator)
	if err != nil {
		t.Fatalf("create room: %v", err)
	}
	_, player, _ := store.Join(room.Code, user1)

	left, shouldBroadcast := store.Leave(room.Code, player.ID)
	if left == nil {
		t.Fatal("expected left player")
	}
	if shouldBroadcast {
		t.Fatal("expected no broadcast for empty room")
	}

	_, joined, err := store.Join(room.Code, user1)
	if err != nil {
		t.Fatalf("expected room to remain joinable, got %v", err)
	}
	if joined.Seat != protocol.SeatPlayer1 {
		t.Fatalf("expected player1 after rejoin, got %s", joined.Seat)
	}
}

func TestSnapshotUsesEmptyMoveList(t *testing.T) {
	store, creator, user1, _, _ := newTestStore(t)
	room, err := store.Create(creator)
	if err != nil {
		t.Fatalf("create room: %v", err)
	}
	_, player, _ := store.Join(room.Code, user1)

	state, err := store.Snapshot(room.Code, player.UserID)
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	if state.Moves == nil {
		t.Fatal("expected empty move slice, got nil")
	}
	if len(state.Moves) != 0 {
		t.Fatalf("expected no moves, got %d", len(state.Moves))
	}
}
