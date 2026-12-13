package httpapi

import (
	"net/http/httptest"
	"reflect"
	"testing"

	"github.com/opensovereignchess/osc-ui/apps/server/internal/protocol"
	"github.com/opensovereignchess/osc-ui/apps/server/internal/rooms"
	"github.com/opensovereignchess/osc-ui/apps/server/internal/testutil"
)

func TestGameCompletionWebSocket(t *testing.T) {
	for _, reason := range []string{"agreement", "resignation"} {
		t.Run(reason, func(t *testing.T) {
			db := testutil.OpenSQLite(t)
			store := rooms.NewStore(db)
			server := httptest.NewServer(NewHandler(store, db, snapshotFrontendOrigin))
			defer server.Close()
			tokens := []string{"lifecycle-one", "lifecycle-two", "lifecycle-observer"}
			var user string
			for _, token := range tokens {
				id := testutil.CreateUser(t, db, tokenHash(token))
				if user == "" {
					user = id
				}
			}
			room, err := store.Create(user)
			if err != nil {
				t.Fatal(err)
			}
			var sockets []*snapshotSocket
			defer func() {
				for _, socket := range sockets {
					_ = socket.Close()
				}
			}()
			for _, token := range tokens {
				socket := connectSnapshotSocket(t, server.URL, room.Code, token)
				sockets = append(sockets, socket)
				var state protocol.RoomState
				socket.receive(t, protocol.TypeRoomState, &state)
			}
			for i, action := range []protocol.ClientMove{
				{Seq: 1, Orig: "e2", Dest: "e4"}, {Seq: 2, Orig: "e15", Dest: "e13"},
			} {
				sockets[i].send(t, protocol.TypeMakeMove, action)
				for _, socket := range sockets {
					var move protocol.Move
					socket.receive(t, protocol.TypeMoveApplied, &move)
				}
			}
			reject := func(socket *snapshotSocket, kind string, version int, code string) {
				t.Helper()
				socket.send(t, protocol.TypeGameCommand, protocol.GameCommand{Kind: kind, Version: version})
				var rejection protocol.GameRejected
				socket.receive(t, protocol.TypeGameRejected, &rejection)
				if rejection.Code != code || rejection.Version != version {
					t.Fatal(rejection)
				}
			}
			broadcast := func(socket *snapshotSocket, kind string, version int) protocol.GameUpdate {
				t.Helper()
				socket.send(t, protocol.TypeGameCommand, protocol.GameCommand{Kind: kind, Version: version})
				var update protocol.GameUpdate
				for _, viewer := range sockets {
					var got protocol.GameUpdate
					viewer.receive(t, protocol.TypeGameUpdated, &got)
					if got.Seq != 2 || got.Game.Version != version || (update.Seq != 0 && !reflect.DeepEqual(update, got)) {
						t.Fatalf("inconsistent update: %+v", got)
					}
					update = got
				}
				return update
			}
			reject(sockets[2], "resign", 3, "not_player")
			reject(sockets[0], "claim_draw", 3, "game_command_invalid")
			var update protocol.GameUpdate
			if reason == "agreement" {
				if offered := broadcast(sockets[0], "offer_draw", 3); offered.Game.DrawOffer != protocol.SeatPlayer1 {
					t.Fatal("missing offer")
				}
				reject(sockets[0], "accept_draw", 4, "game_command_invalid")
				reject(sockets[1], "accept_draw", 3, "revision_mismatch")
				if declined := broadcast(sockets[1], "decline_draw", 4); declined.Game.DrawOffer != "" {
					t.Fatal("declined offer remained active")
				}
				broadcast(sockets[1], "offer_draw", 5) // Offer is valid out of turn.
				update = broadcast(sockets[0], "accept_draw", 6)
			} else {
				update = broadcast(sockets[1], "resign", 3) // Resign out of turn.
			}
			result := update.Game.Result
			if result == nil || result.Reason != reason || result.CompletedAt == "" ||
				(reason == "resignation" && result.Winner != protocol.SeatPlayer1) ||
				(reason == "agreement" && result.Winner != "") {
				t.Fatalf("unexpected result: %+v", result)
			}
			sockets[0].send(t, protocol.TypeMakeMove, protocol.ClientMove{Seq: 3, Orig: "e4", Dest: "e5"})
			var rejected protocol.MoveRejected
			sockets[0].receive(t, protocol.TypeMoveRejected, &rejected)
			if rejected.Code != "game_inactive" {
				t.Fatal(rejected)
			}
			reject(sockets[1], "resign", update.Game.Version+1, "game_inactive")
			restored := connectSnapshotSocket(t, server.URL, room.Code, tokens[1])
			defer restored.Close()
			var state protocol.RoomState
			restored.receive(t, protocol.TypeRoomState, &state)
			if state.Seq != 2 || len(state.Moves) != 2 || state.You.Seat != protocol.SeatPlayer2 ||
				len(state.Position.LegalActions) != 0 || !reflect.DeepEqual(state.Position.Game, &update.Game) {
				t.Fatalf("reconnect lost result or changed history: %+v", state)
			}
		})
	}
}
