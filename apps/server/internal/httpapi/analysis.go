package httpapi

import (
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"strings"
	"time"

	"github.com/opensovereignchess/osc-ui/apps/server/internal/gameops"
	"github.com/opensovereignchess/osc-ui/apps/server/internal/protocol"
	"github.com/opensovereignchess/osc-ui/apps/server/internal/rules"
)

const (
	analysisBodyLimit   = 16 * 1024
	analysisConcurrency = 4
)

// Bound in-flight analysis work independently of rooms.
func newAnalysisHandler() http.Handler {
	active := make(chan struct{}, analysisConcurrency)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case active <- struct{}{}:
			defer func() { <-active }()
		default:
			analysisBusy(w)
			return
		}
		handleAnalysis(w, r)
	})
}

type analysisRequest struct {
	FEN    *string              `json:"fen,omitempty"`
	Editor bool                 `json:"editor,omitempty"`
	State  json.RawMessage      `json:"state,omitempty"`
	Action *protocol.ClientMove `json:"action,omitempty"`
}

func actionAPIError(w http.ResponseWriter, status int, code, message string) {
	writeJSON(w, status, map[string]string{"code": code, "message": message})
}

func analysisBusy(w http.ResponseWriter) {
	w.Header().Set("Retry-After", "1")
	actionAPIError(w, http.StatusTooManyRequests, "analysis_busy", "Analysis is busy. Try again in a moment.")
}

func handleAnalysis(w http.ResponseWriter, r *http.Request) {
	if request := readActionJSON[analysisRequest](w, r, analysisBodyLimit, "Analysis"); request != nil {
		evaluateAnalysis(w, *request)
	}
}

func readActionJSON[T any](w http.ResponseWriter, r *http.Request, limit int64, label string) *T {
	mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || mediaType != "application/json" {
		actionAPIError(w, http.StatusUnsupportedMediaType, "invalid_content_type", "Send an application/json request.")
		return nil
	}
	controller := http.NewResponseController(w)
	if controller.SetReadDeadline(time.Now().Add(3*time.Second)) == nil {
		defer controller.SetReadDeadline(time.Time{})
	}
	r.Body = http.MaxBytesReader(w, r.Body, limit)
	var request *T
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	err = decoder.Decode(&request)
	if err == nil {
		err = decoder.Decode(new(any))
		if err == io.EOF && request != nil {
			return request
		}
	}
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) {
		actionAPIError(w, http.StatusRequestEntityTooLarge, "input_too_large", label+" request is too large.")
		return nil
	}
	actionAPIError(w, http.StatusBadRequest, "invalid_request", "Invalid "+strings.ToLower(label)+" request.")
	return nil
}

func evaluateAnalysis(w http.ResponseWriter, request analysisRequest) {
	hasState := len(request.State) > 0
	if hasState != (request.Action != nil) || (hasState && (request.FEN != nil || request.Editor)) {
		actionAPIError(w, http.StatusBadRequest, "invalid_request", "Send a setup or a position state with one action.")
		return
	}

	var p rules.Position
	var err error
	switch {
	case hasState:
		p, err = rules.Decode(request.State)
	case request.FEN != nil:
		p, err = rules.ParseSetup(*request.FEN)
	default:
		p = rules.Initial()
	}
	if err == nil && request.Editor {
		writeJSON(w, http.StatusOK, struct {
			FEN    string                          `json:"fen"`
			Pieces map[string]protocol.RenderPiece `json:"pieces"`
		}{p.FEN(), gameops.Pieces(p)})
		return
	}
	// Snapshot revisions and action sequences are JSON numbers. Editor
	// imports only return ply inside the FEN string.
	const maxPly = 1<<31 - 2
	if err == nil && p.Ply > maxPly {
		err = &rules.RuleError{Code: "invalid_fen_ply"}
	}
	if err == nil && !hasState {
		err = p.Validate()
	}
	if err != nil {
		rejectRules(w, "invalid_position", "Invalid Sovereign Chess position.", err)
		return
	}

	var lastAction *protocol.ClientMove
	var notation string
	if hasState {
		next, action, san, err := gameops.Apply(p, *request.Action)
		if err != nil {
			rejectRules(w, "illegal_action", "That action is not legal in this position.", err)
			return
		}
		wire := gameops.ClientAction(p, action)
		lastAction, notation, p = &wire, san, next
	}
	state, err := p.Encode()
	if err != nil {
		actionAPIError(w, http.StatusInternalServerError, "analysis_failed", "Could not evaluate the position.")
		return
	}
	position := gameops.View(p)
	position.LastAction, position.Notation = lastAction, notation
	writeJSON(w, http.StatusOK, struct {
		State    json.RawMessage        `json:"state"`
		Position *protocol.PositionView `json:"position"`
	}{state, position})
}

func rejectRules(w http.ResponseWriter, code, message string, err error) {
	var ruleErr *rules.RuleError
	if errors.As(err, &ruleErr) {
		code = ruleErr.Code
	}
	actionAPIError(w, http.StatusUnprocessableEntity, code, message)
}
