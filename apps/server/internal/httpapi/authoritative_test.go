package httpapi

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/opensovereignchess/osc-ui/apps/server/internal/protocol"
	"github.com/opensovereignchess/osc-ui/apps/server/internal/rooms"
	"github.com/opensovereignchess/osc-ui/apps/server/internal/testutil"
)

func TestIncompatibleBrowserCannotConnect(t *testing.T) {
	db := testutil.OpenSQLite(t)
	store := rooms.NewStore(db)
	user := testutil.CreateUser(t, db, "owner")
	room, err := store.Create(user)
	if err != nil {
		t.Fatal(err)
	}
	h := NewHandler(store, db, snapshotFrontendOrigin)
	for _, suffix := range []string{"", "?rules=0", "?rules=3"} {
		request := httptest.NewRequest(http.MethodGet, "/api/rooms/"+room.Code+"/ws"+suffix, nil)
		request.Header.Set("Origin", snapshotFrontendOrigin)
		response := httptest.NewRecorder()
		h.ServeHTTP(response, request)
		if response.Code != http.StatusUpgradeRequired || !strings.Contains(response.Body.String(), "refresh") {
			t.Fatalf("incompatible client allowed: %d %s", response.Code, response.Body.String())
		}
	}
}

func TestUnknownActionFieldsAreStructuredRejections(t *testing.T) {
	db := testutil.OpenSQLite(t)
	store := rooms.NewStore(db)
	user := testutil.CreateUser(t, db, "owner")
	room, err := store.Create(user)
	if err != nil {
		t.Fatal(err)
	}
	_, client, err := store.Join(room.Code, user)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Leave(room.Code, client.ID)
	h := &Handler{rooms: store, sessions: db}
	h.handleClientMessage(room.Code, client.ID, user, []byte(`{"type":"make_move","payload":{"seq":1,"orig":"e2","dest":"e4","unknownField":"e5"}}`))
	envelope := receiveEnvelope(t, client, protocol.TypeMoveRejected)
	rejected, err := protocol.Decode[protocol.MoveRejected](envelope.Payload)
	if err != nil || rejected.Code != "malformed_action" {
		t.Fatalf("%+v %v", rejected, err)
	}
	state, err := store.Snapshot(room.Code, user)
	if err != nil || state.Seq != 0 || len(state.Moves) != 0 {
		t.Fatalf("malformed action changed game: %+v %v", state, err)
	}
}
