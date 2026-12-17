package httpapi

import (
	"encoding/json"
	"net/http"
	"time"

	"github.com/opensovereignchess/osc-ui/apps/server/internal/computer"
	"github.com/opensovereignchess/osc-ui/apps/server/internal/gameops"
	"github.com/opensovereignchess/osc-ui/apps/server/internal/protocol"
	"github.com/opensovereignchess/osc-ui/apps/server/internal/rules"
)

const computerConcurrency = 2

type computerState struct {
	Position json.RawMessage   `json:"position"`
	Draws    rules.DrawHistory `json:"draws"`
}

type computerRequest struct {
	Operation string               `json:"operation"`
	State     *computerState       `json:"state,omitempty"`
	Action    *protocol.ClientMove `json:"action,omitempty"`
}

type computerSnapshot struct {
	State    computerState          `json:"state"`
	Position *protocol.PositionView `json:"position"`
}

func newComputerHandler() http.Handler {
	active := make(chan struct{}, computerConcurrency)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		select {
		case active <- struct{}{}:
			defer func() { <-active }()
		default:
			w.Header().Set("Retry-After", "1")
			actionAPIError(w, http.StatusTooManyRequests, "computer_busy", "Computer play is busy. Try again in a moment.")
			return
		}
		if request := readActionJSON[computerRequest](w, r, 16*1024, "Computer play"); request != nil {
			evaluateComputer(w, r, *request)
		}
	})
}

func evaluateComputer(w http.ResponseWriter, r *http.Request, request computerRequest) {
	switch {
	case request.Operation == "start" && request.State == nil && request.Action == nil:
		p := rules.Initial()
		writeComputerSnapshot(w, p, rules.NewDrawHistory(p), nil, "")
		return
	case request.Operation == "human" && request.State != nil && request.Action != nil:
	case request.Operation == "computer" && request.State != nil && request.Action == nil:
	default:
		actionAPIError(w, http.StatusBadRequest, "invalid_request", "Send a start request, a state with a human action, or a state for the computer to play.")
		return
	}

	p, err := rules.Decode(request.State.Position)
	draws := request.State.Draws
	if err != nil || p.Ply > 1<<31-2 || uint64(p.Turn) != p.Ply%2 || !draws.ValidFor(p) {
		actionAPIError(w, http.StatusUnprocessableEntity, "invalid_state", "This computer game could not be restored. Start a new game.")
		return
	}
	if (request.Operation == "human") != (p.Turn == rules.Player1) {
		actionAPIError(w, http.StatusUnprocessableEntity, "wrong_turn", "That side is not to move.")
		return
	}
	if gameops.BoardResult(p, p.Status(), draws, "") != nil {
		actionAPIError(w, http.StatusUnprocessableEntity, "game_over", "This game has already ended.")
		return
	}

	var action rules.Action
	if request.Action != nil {
		if request.Action.Seq != int(p.Ply)+1 {
			actionAPIError(w, http.StatusUnprocessableEntity, "wrong_revision", "This action does not match the current position.")
			return
		}
		action, err = gameops.Action(p, *request.Action)
	} else {
		var ok bool
		action, ok = computer.ChooseAction(r.Context(), p, nil)
		if !ok {
			if r.Context().Err() == nil {
				actionAPIError(w, http.StatusInternalServerError, "computer_failed", "The computer could not make a move. Try again.")
			}
			return
		}
	}
	if err != nil {
		rejectRules(w, "illegal_action", "That action is not legal in this position.", err)
		return
	}
	next, err := p.Apply(action)
	if err != nil {
		rejectRules(w, "illegal_action", "That action is not legal in this position.", err)
		return
	}
	notation, err := p.Notation(action)
	if err != nil {
		actionAPIError(w, http.StatusInternalServerError, "computer_failed", "Could not render the move. Try again.")
		return
	}
	draws.Record(p, action, next)
	wire := gameops.ClientAction(p, action)
	writeComputerSnapshot(w, next, draws, &wire, notation)
}

func writeComputerSnapshot(w http.ResponseWriter, p rules.Position, draws rules.DrawHistory, action *protocol.ClientMove, notation string) {
	state, err := p.Encode()
	if err != nil {
		actionAPIError(w, http.StatusInternalServerError, "computer_failed", "Could not evaluate the position. Try again.")
		return
	}
	status, actions := p.StatusAndLegalActions()
	result := gameops.BoardResult(p, status, draws, time.Now().UTC().Format(time.RFC3339Nano))
	if p.Turn != rules.Player1 || result != nil {
		actions = nil
	}
	view := gameops.ViewWithActions(p, status, actions)
	view.Game = &protocol.GameState{Version: int(p.Ply), Result: result}
	view.LastAction, view.Notation = action, notation
	writeJSON(w, http.StatusOK, computerSnapshot{State: computerState{Position: state, Draws: draws}, Position: view})
}
