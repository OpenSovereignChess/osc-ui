package rules

import "testing"

func cornerPosition() Position {
	return setup(map[string]Piece{"i1": {}, "a1": piece(White, King), "b1": piece(Ash, Pawn), "b2": piece(Ash, Pawn)})
}
func TestStatusIncludesRegimeChanges(t *testing.T) {
	p := cornerPosition()
	p.Board[sq("a2")] = piece(Ash, Pawn)
	if p.Status() != Stalemate || len(p.LegalActions()) != 0 {
		t.Fatal("expected stalemate")
	}
	// The pawn is blocked. Its only value is permitting a stationary defection.
	p.Board[sq("l5")] = piece(White, Pawn)
	p.Board[sq("k5")] = piece(Ash, Pawn)
	p.Board[sq("l6")] = piece(Ash, Pawn)
	actions := p.LegalActions()
	if len(actions) != 1 || actions[0].Kind != DefectAction || p.Status() != Ongoing {
		t.Fatalf("defection omitted from status: %+v", actions)
	}
	mustApply(t, p, actions[0])
	p = cornerPosition()
	p.Board[sq("a3")] = piece(Black, Rook)
	if p.Status() != Checkmate || !p.InCheck(Player1) {
		t.Fatal("expected checkmate")
	}
	p = setup(map[string]Piece{"i3": piece(Black, Rook)})
	if p.Status() != Check {
		t.Fatal("expected check with escapes")
	}
	if Initial().Status() != Ongoing {
		t.Fatal("initial status")
	}
	// Promotion to a king counts even when every move of the old king is illegal.
	p = cornerPosition()
	p.Board[sq("a3")] = piece(Black, Rook)
	p.Board[sq("h6")] = piece(White, Pawn)
	if p.Status() != Check {
		t.Fatal("regime change escape omitted")
	}
	found := false
	for _, a := range p.LegalActions() {
		if a.Kind == MoveAction && a.Move.Promotion == King {
			found = true
		}
	}
	if !found {
		t.Fatal("missing king promotion escape")
	}
}

func TestCompoundDefectionIsTheOnlyEscapeFromCheck(t *testing.T) {
	p := setup(map[string]Piece{
		"i1": {}, "e5": piece(White, King), "d6": piece(White, Pawn),
		"d4": piece(Ash, Pawn), "d5": piece(Ash, Pawn), "e6": piece(Ash, Pawn),
		"f5": piece(Ash, Pawn), "f6": piece(Ash, Pawn),
		"e4": piece(Black, Rook), "e3": piece(Black, Rook), "h9": piece(Black, Knight),
	})
	status, actions := p.StatusAndLegalActions()
	if status != Check || len(actions) != 1 {
		t.Fatalf("expected check with exactly one escape, got %s: %+v", status, actions)
	}
	action := actions[0]
	if action.Defection == nil || action.Defection.KingTo == nil || *action.Defection.KingTo != sq("d6") {
		t.Fatalf("expected compound defection to d6, got %+v", action)
	}
	next := mustApply(t, p, action)
	if next.Owned[Player1] != Navy || next.InCheck(Player1) {
		t.Fatal("compound defection did not escape check")
	}
}

func TestNotation(t *testing.T) {
	p := setup(map[string]Piece{"l4": piece(White, Pawn)})
	for _, tt := range []struct {
		p    Position
		a    Action
		want string
	}{
		{p, move("l4", "l5", Empty), "wPl4-l5"},
		{setup(map[string]Piece{"h6": piece(White, Pawn)}), move("h6", "h7", Queen), "wPh6-h7=Q"},
		{castleSetup(), Castling(sq("i1"), sq("j1"), sq("l1")), "O-O@j1"},
		{castleSetup(), Castling(sq("i1"), sq("g1"), sq("e1")), "O-O-O@g1"},
		{castleSetup(), move("i1", "j1", Empty), "wKi1-j1"}, // explicitly NOT a castle
		{setup(map[string]Piece{"e5": piece(White, Pawn)}), Defecting(Navy, nil), "wK=navy"},
		{setup(map[string]Piece{"i1": {}, "e5": piece(White, King)}), Defecting(Navy, func() *Square { s := sq("e6"); return &s }()), "wK=navy@e6"},
		{setup(map[string]Piece{"a4": piece(White, Rook), "c4": piece(Black, Pawn)}), move("a4", "c4", Empty), "wRa4xc4"},
	} {
		text, err := tt.p.Notation(tt.a)
		if err != nil || text != tt.want {
			t.Fatalf("notation %q (%v), want %q", text, err, tt.want)
		}
	}
	p = cornerPosition()
	p.Board[sq("b3")] = piece(Black, Rook)
	p.Turn = Player2
	text, err := p.Notation(move("b3", "a3", Empty))
	if err != nil || text != "bRb3-a3#" {
		t.Fatalf("mate notation %q (%v)", text, err)
	}
	p = setup(map[string]Piece{"a14": piece(White, Rook)})
	text, err = p.Notation(move("a14", "i14", Empty))
	if err != nil || text != "wRa14-i14+" {
		t.Fatalf("check notation %q (%v)", text, err)
	}
	if _, err = p.Notation(Action{}); err == nil {
		t.Fatal("notation accepted malformed action")
	}
}
