package httpapi

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/opensovereignchess/osc-ui/apps/server/internal/gameops"
	"github.com/opensovereignchess/osc-ui/apps/server/internal/protocol"
	"github.com/opensovereignchess/osc-ui/apps/server/internal/rooms"
	"github.com/opensovereignchess/osc-ui/apps/server/internal/rules"
	"github.com/opensovereignchess/osc-ui/apps/server/internal/testutil"
)

func postComputer(t *testing.T, h http.Handler, payload computerRequest, code int) computerSnapshot {
	t.Helper()
	body, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest(http.MethodPost, "/api/computer", bytes.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	r.AddCookie(&http.Cookie{Name: sessionCookieName, Value: "existing-user"})
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != code || w.Header().Get("Set-Cookie") != "" || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("expected stateless %d, got %d %v %.300s", code, w.Code, w.Header(), w.Body)
	}
	var snapshot computerSnapshot
	if code == http.StatusOK {
		if err := json.Unmarshal(w.Body.Bytes(), &snapshot); err != nil {
			t.Fatal(err)
		}
	}
	return snapshot
}

func TestComputerRoundTrip(t *testing.T) {
	db := testutil.OpenSQLite(t)
	testutil.CreateUser(t, db, tokenHash("existing-user"))
	h := NewHandler(rooms.NewStore(db), db)
	start := postComputer(t, h, computerRequest{Operation: "start"}, 200)
	if start.Position.Revision != 0 || start.Position.Turn != protocol.SeatPlayer1 || len(start.Position.LegalActions) == 0 {
		t.Fatal("missing initial position or legal actions")
	}
	postComputer(t, h, computerRequest{Operation: "computer", State: &start.State}, 422)
	illegal := protocol.ClientMove{Seq: 1, Kind: "move", Orig: "e2", Dest: "e9"}
	postComputer(t, h, computerRequest{Operation: "human", State: &start.State, Action: &illegal}, 422)
	move := protocol.ClientMove{Seq: 1, Kind: "move", Orig: "e2", Dest: "e4"}
	human := postComputer(t, h, computerRequest{Operation: "human", State: &start.State, Action: &move}, 200)
	if human.Position.Revision != 1 || human.Position.Turn != protocol.SeatPlayer2 || human.Position.Notation == "" ||
		len(human.Position.LegalActions) != 0 {
		t.Fatal("expected one committed human action and no interactive options during the computer turn")
	}
	corrupt := human.State
	corrupt.Draws.QuietPlies++
	postComputer(t, h, computerRequest{Operation: "computer", State: &corrupt}, 422)
	// A separate handler can reply from the wire state without database access.
	reply := postComputer(t, NewHandler(nil, nil), computerRequest{Operation: "computer", State: &human.State}, 200)
	if reply.Position.Revision != 2 || reply.Position.Turn != protocol.SeatPlayer1 || reply.Position.Notation == "" ||
		len(reply.Position.LegalActions) == 0 {
		t.Fatal("expected one committed computer action and new human options")
	}
	before, err := rules.Decode(human.State.Position)
	if err != nil {
		t.Fatal(err)
	}
	next, _, _, err := gameops.Apply(before, *reply.Position.LastAction)
	if err != nil {
		t.Fatalf("computer reply is illegal: %v", err)
	}
	committed, err := rules.Decode(reply.State.Position)
	if err != nil || next != committed || !reply.State.Draws.ValidFor(committed) {
		t.Fatalf("inconsistent reply: %v", err)
	}

	r := httptest.NewRequest(http.MethodGet, "/api/me/games", nil)
	r.AddCookie(&http.Cookie{Name: sessionCookieName, Value: "existing-user"})
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	var games protocol.MyGamesResponse
	if err := json.Unmarshal(w.Body.Bytes(), &games); err != nil || w.Code != 200 || len(games.Games)+len(games.CompletedGames) != 0 {
		t.Fatalf("computer game leaked into My Games: %d %s", w.Code, w.Body)
	}
}

func TestComputerDrawsSurviveRoundTrip(t *testing.T) {
	p := rules.Position{Owned: [2]rules.Color{rules.White, rules.Black}}
	for name, piece := range map[string]rules.Piece{
		"a1":  {Color: rules.White, Role: rules.King},
		"a16": {Color: rules.Black, Role: rules.King},
		"b1":  {Color: rules.White, Role: rules.Knight},
		"b16": {Color: rules.Black, Role: rules.Knight},
	} {
		s, err := rules.ParseSquare(name)
		if err != nil {
			t.Fatal(err)
		}
		p.Board[s] = piece
	}
	t.Run("repetition", func(t *testing.T) {
		current := p
		// The third visit to the position after b1-c3 is a human move.
		forward := protocol.ClientMove{Kind: "move", Orig: "b1", Dest: "c3"}
		sequence := []protocol.ClientMove{
			forward,
			{Kind: "move", Orig: "b16", Dest: "c14"},
			{Kind: "move", Orig: "c3", Dest: "b1"},
			{Kind: "move", Orig: "c14", Dest: "b16"},
		}
		// Start tracking after the first half-move so the position with
		// White to move before b1-c3 is not already a threefold repetition.
		current, _, _, err := gameops.Apply(current, forward)
		if err != nil {
			t.Fatal(err)
		}
		draws := rules.NewDrawHistory(current)
		for i := 1; i < 8; i++ {
			next, action, _, err := gameops.Apply(current, sequence[i%len(sequence)])
			if err != nil {
				t.Fatal(err)
			}
			draws.Record(current, action, next)
			current = next
		}
		assertComputerDraw(t, current, draws, forward, "repetition")
	})
	t.Run("move count", func(t *testing.T) {
		current := p
		current.Ply = 100
		draws := rules.NewDrawHistory(current)
		draws.QuietPlies = 99
		// Use 99 other distinct history keys so the next quiet move
		// reaches the move limit without also triggering repetition.
		for i := range draws.QuietPlies {
			draws.Counts[fmt.Sprintf("%064x", i)] = 1
		}
		assertComputerDraw(t, current, draws, protocol.ClientMove{Kind: "move", Orig: "b1", Dest: "c3"}, "move_count")
	})
}

func assertComputerDraw(t *testing.T, p rules.Position, draws rules.DrawHistory, action protocol.ClientMove, reason string) {
	t.Helper()
	state, err := p.Encode()
	if err != nil {
		t.Fatal(err)
	}
	action.Seq = int(p.Ply) + 1
	h := NewHandler(nil, nil)
	end := postComputer(t, h, computerRequest{
		Operation: "human", State: &computerState{Position: state, Draws: draws}, Action: &action,
	}, 200)
	if end.Position.Game.Result == nil || end.Position.Game.Result.Reason != reason || end.Position.Revision != p.Ply+1 ||
		end.Position.Notation == "" || len(end.Position.LegalActions) != 0 {
		t.Fatalf("expected terminal %s with final move recorded, got %+v", reason, end.Position)
	}
	postComputer(t, h, computerRequest{Operation: "computer", State: &end.State}, 422)
}

func TestComputerRejectsMalformedRequests(t *testing.T) {
	h := NewHandler(nil, nil)
	for _, body := range []string{`null`, `{"operation":"start"}{}`, `{"operation":"start","unknown":true}`, `{"operation":"computer"}`} {
		r := httptest.NewRequest(http.MethodPost, "/api/computer", strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != 400 {
			t.Errorf("request %s: expected 400, got %d", body, w.Code)
		}
	}
}
