package httpapi

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"

	"github.com/opensovereignchess/osc-ui/apps/server/internal/protocol"
	"github.com/opensovereignchess/osc-ui/apps/server/internal/rules"
)

type analysisResult struct {
	State    json.RawMessage       `json:"state"`
	Position protocol.PositionView `json:"position"`
}

func postAnalysis(h http.Handler, body []byte) *httptest.ResponseRecorder {
	r := httptest.NewRequest(http.MethodPost, "/api/analysis", bytes.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func analysisOK(t *testing.T, h http.Handler, payload any, result any) {
	t.Helper()
	body, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	w := postAnalysis(h, body)
	if w.Code != http.StatusOK || w.Header().Get("Set-Cookie") != "" {
		t.Fatalf("expected stateless 200; got %d %v %s", w.Code, w.Header(), w.Body)
	}
	if err := json.Unmarshal(w.Body.Bytes(), result); err != nil {
		t.Fatal(err)
	}
}

func TestAnalysisUsesOnlineActionsAndSnapshots(t *testing.T) {
	// No room or session dependencies are needed by the registered endpoint.
	h := NewHandler(nil, nil)
	var initial analysisResult
	analysisOK(t, h, map[string]any{}, &initial)
	if initial.Position.FEN != rules.InitialFEN || len(initial.Position.LegalActions) == 0 {
		t.Fatal("missing initial snapshot or legal options")
	}

	data, err := os.ReadFile("../gameops/testdata/client-bridge.json")
	if err != nil {
		t.Fatal(err)
	}
	var fixtures []struct {
		Name   string                `json:"name"`
		Before protocol.PositionView `json:"before"`
		Move   struct {
			protocol.ClientMove
			Position protocol.PositionView `json:"position"`
			Notation string                `json:"notation"`
		} `json:"move"`
	}
	if err := json.Unmarshal(data, &fixtures); err != nil {
		t.Fatal(err)
	}
	for _, fixture := range fixtures {
		t.Run(fixture.Name, func(t *testing.T) {
			var before, after analysisResult
			analysisOK(t, h, map[string]string{"fen": fixture.Before.FEN}, &before)
			analysisOK(t, h, analysisRequest{State: before.State, Action: &fixture.Move.ClientMove}, &after)
			if after.Position.FEN != fixture.Move.Position.FEN || after.Position.Notation != fixture.Move.Notation ||
				after.Position.Status != fixture.Move.Position.Status || after.Position.LastAction == nil {
				t.Fatalf("analysis did not match online move: FEN %q, notation %q, status %q",
					after.Position.FEN, after.Position.Notation, after.Position.Status)
			}
		})
	}
}

func TestAnalysisContinuesCompleteStateInsteadOfReparsingFEN(t *testing.T) {
	p := rules.Initial()
	p.UnmovedKings[0] = false
	state, err := p.Encode()
	if err != nil {
		t.Fatal(err)
	}
	move := protocol.ClientMove{Kind: "move", Orig: "e2", Dest: "e4"}
	var result analysisResult
	analysisOK(t, NewHandler(nil, nil), analysisRequest{State: state, Action: &move}, &result)
	next, err := rules.Decode(result.State)
	if err != nil || next.UnmovedRooks != p.UnmovedRooks || next.UnmovedKings != p.UnmovedKings {
		t.Fatal("analysis lost exact rights", err)
	}
}

func TestAnalysisValidatesSetupStateAndRequests(t *testing.T) {
	h := NewHandler(nil, nil)
	empty := strings.TrimSuffix(strings.Repeat("16/", 16), "/")
	var draft map[string]json.RawMessage
	analysisOK(t, h, analysisRequest{Editor: true, FEN: &empty}, &draft)
	if string(draft["pieces"]) != "{}" || draft["state"] != nil || draft["fen"] == nil {
		t.Fatalf("expected an editable empty board, got %v", draft)
	}
	var short analysisResult
	boardOnly := strings.Fields(rules.InitialFEN)[0]
	analysisOK(t, h, analysisRequest{FEN: &boardOnly}, &short)
	if !strings.HasSuffix(short.Position.FEN, " 1 w b - 0") {
		t.Fatal("missing default fields for a legacy link")
	}

	for _, tc := range []struct {
		body string
		code int
	}{
		{`null`, 400},
		{`{} {}`, 400},
		{`{"unknown":true}`, 400},
		{`{"action":{"orig":"e2","dest":"e4"}}`, 400},
		{`{"state":{},"action":{}}`, 422},
		{`{"editor":true,"fen":"malformed"}`, 422},
		{`{"fen":"` + empty + `"}`, 422},
		{`{"fen":"` + strings.Repeat("x", analysisBodyLimit) + `"}`, 413},
	} {
		if w := postAnalysis(h, []byte(tc.body)); w.Code != tc.code {
			t.Errorf("expected %d, got %d: %.200s", tc.code, w.Code, w.Body)
		}
	}
	state, err := rules.Initial().Encode()
	if err != nil {
		t.Fatal(err)
	}
	body, err := json.Marshal(analysisRequest{
		State: state, Action: &protocol.ClientMove{Kind: "move", Orig: "e2", Dest: "e9"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if w := postAnalysis(h, body); w.Code != 422 {
		t.Fatalf("expected an illegal move rejection, got %d", w.Code)
	}
}

func TestAnalysisSequentialRequestsAreDeterministic(t *testing.T) {
	h := NewHandler(nil, nil)
	body := []byte(`{}`)
	first := postAnalysis(h, body)
	if first.Code != http.StatusOK {
		t.Fatal("unexpected status", first.Code)
	}
	for range 25 {
		w := postAnalysis(h, body)
		if w.Code != http.StatusOK || !bytes.Equal(w.Body.Bytes(), first.Body.Bytes()) {
			t.Fatal("expected the same successful result, got status", w.Code)
		}
	}
}

type blockingAnalysisBody struct {
	io.Reader
	started chan struct{}
	release chan struct{}
}

func (body *blockingAnalysisBody) Read(p []byte) (int, error) {
	if body.started != nil {
		close(body.started)
		body.started = nil
		<-body.release
	}
	return body.Reader.Read(p)
}

func TestAnalysisConcurrencyLimit(t *testing.T) {
	h := NewHandler(nil, nil)
	release := make(chan struct{})
	var requests sync.WaitGroup
	defer func() {
		close(release)
		requests.Wait()
	}()
	for range analysisConcurrency {
		started := make(chan struct{})
		done := make(chan struct{})
		body := &blockingAnalysisBody{strings.NewReader(`{}`), started, release}
		r := httptest.NewRequest(http.MethodPost, "/api/analysis", body)
		r.Header.Set("Content-Type", "application/json")
		requests.Add(1)
		go func() {
			defer requests.Done()
			defer close(done)
			w := httptest.NewRecorder()
			h.ServeHTTP(w, r)
			if w.Code != http.StatusOK {
				t.Errorf("expected admitted request to complete, got %d", w.Code)
			}
		}()
		select {
		case <-started:
		case <-done:
			t.Fatal("request returned before reading its body")
		}
	}
	w := postAnalysis(h, []byte(`{}`))
	if w.Code != http.StatusTooManyRequests || w.Header().Get("Retry-After") != "1" {
		t.Fatalf("expected a retry response at capacity, got %d %v", w.Code, w.Header())
	}
}
