package computer

import (
	"context"
	"math/rand/v2"
	"testing"

	"github.com/opensovereignchess/osc-ui/apps/server/internal/rules"
)

func square(t testing.TB, name string) rules.Square {
	t.Helper()
	s, err := rules.ParseSquare(name)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func testPosition(t testing.TB, pieces map[string]rules.Piece) rules.Position {
	t.Helper()
	p := rules.Position{Owned: [2]rules.Color{rules.White, rules.Black}}
	for name, piece := range pieces {
		p.Board[square(t, name)] = piece
	}
	if err := p.Validate(); err != nil {
		t.Fatal(err)
	}
	return p
}

func optionFor(t *testing.T, options []candidate, from, to string) candidate {
	t.Helper()
	for _, option := range options {
		if m := option.action.Move; m != nil && m.From == square(t, from) && m.To == square(t, to) {
			return option
		}
	}
	t.Fatalf("missing legal action %s-%s", from, to)
	return candidate{}
}

func TestImmediateSignals(t *testing.T) {
	p := testPosition(t, map[string]rules.Piece{
		"i1":  {Color: rules.White, Role: rules.King},
		"m8":  {Color: rules.Black, Role: rules.King},
		"e3":  {Color: rules.White, Role: rules.Rook},
		"c3":  {Color: rules.Black, Role: rules.Pawn},
		"b10": {Color: rules.Navy, Role: rules.Rook},
	})
	options := scoreActions(t.Context(), p, 0)
	for _, tc := range []struct {
		to    string
		score int
	}{
		{"e4", 0},  // Quiet move.
		{"c3", 1},  // Capture a pawn.
		{"e8", 1},  // Give check.
		{"e5", 10}, // Take control of a rook without capturing.
	} {
		if got := optionFor(t, options, "e3", tc.to).score(); got != tc.score {
			t.Errorf("e3-%s score = %d, want %d", tc.to, got, tc.score)
		}
	}
	holding := optionFor(t, options, "e3", "e5").after
	holding.Turn = rules.Player1
	if got := optionFor(t, scoreActions(t.Context(), holding, 0), "e5", "e4").score(); got != -10 {
		t.Fatalf("releasing an army without a capture scored %d, want -10", got)
	}
}

func TestReplyRiskAndFallback(t *testing.T) {
	p := testPosition(t, map[string]rules.Piece{
		"i1":  {Color: rules.White, Role: rules.King},
		"a16": {Color: rules.Black, Role: rules.King},
		"e3":  {Color: rules.White, Role: rules.Rook},
		"e7":  {Color: rules.Black, Role: rules.Rook},
		"b10": {Color: rules.Navy, Role: rules.Rook},
	})
	options := scoreActions(t.Context(), p, 100_000)
	if got := optionFor(t, options, "e3", "e5").replyLoss; got != 15 {
		t.Fatalf("reply taking the anchor and control of a rook scored a loss of %d, want 15", got)
	}
	if got := optionFor(t, options, "e3", "f3").replyLoss; got != 0 {
		t.Fatalf("quiet move with no available capture scored a loss of %d", got)
	}
	// Let the budget cover the risky action but run out partway through the
	// board; no action should retain its reply penalty.
	budget := 0
	for _, option := range options {
		budget += len(option.after.LegalActions())
		if m := option.action.Move; m != nil && m.From == square(t, "e3") && m.To == square(t, "e5") {
			break
		}
	}
	for _, option := range scoreActions(t.Context(), p, budget) {
		if option.replyLoss != 0 {
			t.Fatal("fallback retained a partial reply score")
		}
	}
}

func TestChooseActionFindsOnlyCompoundDefection(t *testing.T) {
	p := testPosition(t, map[string]rules.Piece{
		"e5":  {Color: rules.White, Role: rules.King},
		"i16": {Color: rules.Black, Role: rules.King},
		"d6":  {Color: rules.White, Role: rules.Pawn},
		"d4":  {Color: rules.Ash, Role: rules.Pawn},
		"d5":  {Color: rules.Ash, Role: rules.Pawn},
		"e6":  {Color: rules.Ash, Role: rules.Pawn},
		"f5":  {Color: rules.Ash, Role: rules.Pawn},
		"f6":  {Color: rules.Ash, Role: rules.Pawn},
		"e4":  {Color: rules.Black, Role: rules.Rook},
		"e3":  {Color: rules.Black, Role: rules.Rook},
		"h9":  {Color: rules.Black, Role: rules.Knight},
	})
	rng := rand.New(rand.NewPCG(1, 0))
	action, ok := ChooseAction(t.Context(), p, rng)
	if !ok || action.Defection == nil || action.Defection.KingTo == nil || *action.Defection.KingTo != square(t, "d6") {
		t.Fatalf("expected compound defection to d6, got %+v", action)
	}
	if _, err := p.Apply(action); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, ok := ChooseAction(ctx, p, rng); ok {
		t.Fatal("returned an action for a cancelled request")
	}
}

func BenchmarkChooseAction(b *testing.B) {
	opening := rules.Initial()
	midgame := opening
	rng := rand.New(rand.NewPCG(7, 16))
	for range 32 {
		actions := midgame.LegalActions()
		if len(actions) == 0 {
			b.Fatal("benchmark trajectory ended early")
		}
		midgame = applyLegal(midgame, actions[rng.IntN(len(actions))])
	}
	for _, tc := range []struct {
		name string
		p    rules.Position
	}{
		{"opening", opening},
		{"midgame", midgame},
	} {
		b.Run(tc.name, func(b *testing.B) {
			replies := 0
			for _, action := range tc.p.LegalActions() {
				replies += len(applyLegal(tc.p, action).LegalActions())
			}
			for b.Loop() {
				ChooseAction(b.Context(), tc.p, rng)
			}
			b.ReportMetric(float64(replies), "legal-replies")
		})
	}
}
