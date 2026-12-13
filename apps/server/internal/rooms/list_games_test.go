package rooms_test

import (
	"context"
	"testing"
	"time"

	"github.com/opensovereignchess/osc-ui/apps/server/internal/protocol"
)

func TestListActiveGamesMembershipAndDurableSeats(t *testing.T) {
	store, creatorID, opponent, spectator, unrelated := newTestStore(t)
	ctx := context.Background()
	room, err := store.Create(creatorID)
	if err != nil {
		t.Fatal(err)
	}
	list, err := store.ListMyGames(ctx, creatorID)
	games := list.Games
	if err != nil || len(games) != 1 {
		t.Fatalf("expected creator's unclaimed game: %+v, %v", games, err)
	}
	initial := games[0]
	if initial.YourSeat != nil || initial.ClaimedSeats != 0 || initial.Seq != 0 {
		t.Fatalf("listing claimed a seat: %+v", initial)
	}
	if _, err := time.Parse(time.RFC3339Nano, initial.CreatedAt); err != nil {
		t.Fatalf("bad creation time: %v", err)
	}
	if initial.CreatedAt != initial.UpdatedAt {
		t.Fatal("creation timestamps should match")
	}

	_, creator, err := store.Join(room.Code, creatorID)
	if err != nil {
		t.Fatal(err)
	}
	_, _, _ = store.Join(room.Code, opponent)
	_, _, _ = store.Join(room.Code, spectator)
	_, _ = store.Create(unrelated)
	list, err = store.ListMyGames(ctx, creatorID)
	games = list.Games
	if err != nil || len(games) != 1 || games[0].YourSeat == nil || *games[0].YourSeat != protocol.SeatPlayer1 || games[0].ClaimedSeats != 2 {
		t.Fatalf("expected one owned game: %+v, %v", games, err)
	}
	store.Leave(room.Code, creator.ID)
	list, err = store.ListMyGames(ctx, opponent)
	games = list.Games
	if err != nil || len(games) != 1 || games[0].YourSeat == nil || *games[0].YourSeat != protocol.SeatPlayer2 || games[0].ClaimedSeats != 2 {
		t.Fatalf("disconnect changed membership: %+v, %v", games, err)
	}
	for _, user := range []string{spectator, "stranger"} {
		list, err := store.ListMyGames(ctx, user)
		if err != nil || list.Games == nil || len(list.Games) != 0 || len(list.CompletedGames) != 0 {
			t.Fatalf("expected empty list for %s: %+v, %v", user, list, err)
		}
	}
	if _, err := store.ApplyMove(room.Code, creatorID, protocol.ClientMove{Seq: 1, Orig: "e2", Dest: "e4"}); err != nil {
		t.Fatal(err)
	}
	list, err = store.ListMyGames(ctx, creatorID)
	games = list.Games
	if err != nil || len(games) != 1 {
		t.Fatalf("list after move: %+v, %v", games, err)
	}
	if games[0].Seq != 1 || games[0].Turn != protocol.SeatPlayer2 || games[0].UpdatedAt == initial.UpdatedAt {
		t.Fatalf("move not reflected: %+v", games[0])
	}
}

func TestListActiveGamesCreatorWithoutSeatInFullGame(t *testing.T) {
	store, creator, first, second, _ := newTestStore(t)
	room, err := store.Create(creator)
	if err != nil {
		t.Fatal(err)
	}
	_, _, _ = store.Join(room.Code, first)
	_, _, _ = store.Join(room.Code, second)
	list, err := store.ListMyGames(context.Background(), creator)
	games := list.Games
	if err != nil || len(games) != 1 || games[0].YourSeat != nil || games[0].ClaimedSeats != 2 {
		t.Fatalf("expected creator with no seat: %+v, %v", games, err)
	}
}
