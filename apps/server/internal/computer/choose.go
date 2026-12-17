// Package computer chooses Sovereign Chess actions for a casual opponent.
package computer

import (
	"context"
	"math/rand/v2"

	"github.com/opensovereignchess/osc-ui/apps/server/internal/rules"
)

// If the reply scan cannot finish, use the immediate scores for every action.
const replyBudget = 8192

var pieceValue = [...]int{rules.Pawn: 1, rules.Knight: 3, rules.Bishop: 3, rules.Rook: 5, rules.Queen: 9, rules.King: 0}

type candidate struct {
	action    rules.Action
	after     rules.Position
	immediate int
	replyLoss int
}

// ChooseAction samples a legal action for the side to move. It returns no
// action if there are no legal moves or the context is cancelled. The caller
// handles results that depend on game history. A nil rng uses the default RNG.
func ChooseAction(ctx context.Context, p rules.Position, rng *rand.Rand) (rules.Action, bool) {
	options := scoreActions(ctx, p, replyBudget)
	if len(options) == 0 || ctx.Err() != nil {
		return rules.Action{}, false
	}
	minScore := options[0].score()
	for _, option := range options[1:] {
		minScore = min(minScore, option.score())
	}
	total := 0
	for _, option := range options {
		total += 1 + option.score() - minScore
	}
	var pick int
	if rng == nil {
		pick = rand.IntN(total)
	} else {
		pick = rng.IntN(total)
	}
	for _, option := range options {
		pick -= 1 + option.score() - minScore
		if pick < 0 {
			return option.action, true
		}
	}
	panic("computer: invalid total action weight")
}

func (c candidate) score() int { return c.immediate - c.replyLoss }

func scoreActions(ctx context.Context, p rules.Position, budget int) []candidate {
	actions := p.LegalActions()
	options := make([]candidate, 0, len(actions))
	for _, action := range actions {
		if ctx.Err() != nil {
			return nil
		}
		next := applyLegal(p, action)
		gain, loss := controlChange(p, next, p.Turn)
		score := 2 * (gain - loss)
		if pc := capturedPiece(p, action); pc.Role != rules.Empty && p.Controls(next.Turn, pc.Color) {
			score += pieceValue[pc.Role]
		}
		if next.InCheck(next.Turn) {
			score++
		}
		options = append(options, candidate{action: action, after: next, immediate: score})
	}
	for i := range options {
		if ctx.Err() != nil {
			return nil
		}
		next := options[i].after
		replies := next.LegalActions()
		if len(replies) > budget {
			for j := range options {
				options[j].replyLoss = 0
			}
			break
		}
		budget -= len(replies)
		for _, reply := range replies {
			if ctx.Err() != nil {
				return nil
			}
			afterReply := applyLegal(next, reply)
			_, loss := controlChange(next, afterReply, p.Turn)
			capture := 0
			if pc := capturedPiece(next, reply); pc.Role != rules.Empty && next.Controls(p.Turn, pc.Color) {
				capture = pieceValue[pc.Role]
			}
			options[i].replyLoss = max(options[i].replyLoss, capture+2*loss)
		}
	}
	return options
}

func applyLegal(p rules.Position, action rules.Action) rules.Position {
	next, err := p.Apply(action)
	if err != nil {
		panic(err) // LegalActions and Apply must agree.
	}
	return next
}

func capturedPiece(p rules.Position, action rules.Action) rules.Piece {
	switch action.Kind {
	case rules.MoveAction:
		return p.Board[action.Move.To]
	case rules.DefectAction:
		if to := action.Defection.KingTo; to != nil {
			return p.Board[*to]
		}
	}
	return rules.Piece{}
}

func controlChange(before, after rules.Position, side rules.Side) (gain, loss int) {
	previous, current := before.Controllers(), after.Controllers()
	// Scan only the surviving pieces. Captures are scored separately.
	for _, piece := range after.Board {
		value := pieceValue[piece.Role]
		if value == 0 {
			continue
		}
		had := previous[piece.Color] == int(side)
		has := current[piece.Color] == int(side)
		switch {
		case !had && has:
			gain += value
		case had && !has:
			loss += value
		}
	}
	return gain, loss
}
