package rules

import "testing"

func castleSetup() Position {
	p := setup(map[string]Piece{"e1": piece(White, Rook), "l1": piece(White, Rook)})
	p.UnmovedKings[0] = true
	p.UnmovedRooks[sq("e1")] = true
	p.UnmovedRooks[sq("l1")] = true
	return p
}
func TestCastling(t *testing.T) {
	p := castleSetup()
	for _, to := range []string{"f1", "g1", "h1", "j1", "k1"} {
		rook := "e1"
		rookTo := Square(int(sq(to)) + 1)
		if sq(to) > sq("i1") {
			rook = "l1"
			rookTo = Square(int(sq(to)) - 1)
		}
		next := mustApply(t, p, Castling(sq("i1"), sq(to), sq(rook)))
		if next.Board[sq(to)] != piece(White, King) || next.Board[rookTo] != piece(White, Rook) || next.UnmovedKings[0] || next.UnmovedRooks[sq(rook)] {
			t.Fatal("castle result", to)
		}
	}
	for _, to := range []string{"e1", "l1", "i1", "i2", "m1"} {
		reject(t, p, Castling(sq("i1"), sq(to), sq("l1")))
	}
	p.Board[sq("j1")] = piece(Ash, Pawn)
	reject(t, p, Castling(sq("i1"), sq("k1"), sq("l1")))
	p = castleSetup()
	p.Board[sq("i3")] = piece(Black, Rook)
	reject(t, p, Castling(sq("i1"), sq("j1"), sq("l1")))
	p = castleSetup()
	p.Board[sq("j3")] = piece(Black, Rook)
	reject(t, p, Castling(sq("i1"), sq("k1"), sq("l1")))
	// Removing the origin king uncovers the attack along its transit rank.
	p = castleSetup()
	p.Board[sq("h1")] = piece(Black, Rook)
	reject(t, p, Castling(sq("i1"), sq("j1"), sq("l1")))
	p = castleSetup()
	p.UnmovedKings[0] = false
	reject(t, p, Castling(sq("i1"), sq("j1"), sq("l1")))
	p = castleSetup()
	p.UnmovedRooks[sq("l1")] = false
	reject(t, p, Castling(sq("i1"), sq("j1"), sq("l1")))
	// Remote rooks obey the eight-square cap for BOTH physical pieces.
	p = setup(map[string]Piece{"i1": {}, "a1": piece(White, King), "p1": piece(White, Rook)})
	p.UnmovedKings[0] = true
	p.UnmovedRooks[sq("p1")] = true
	reject(t, p, Castling(sq("a1"), sq("h1"), sq("p1")))    // rook travels nine
	mustApply(t, p, Castling(sq("a1"), sq("i1"), sq("p1"))) // both travel eight
}

func TestControlledRooksAndRights(t *testing.T) {
	p := castleSetup()
	p.Board[sq("l1")] = piece(Red, Rook)
	reject(t, p, Castling(sq("i1"), sq("j1"), sq("l1"))) // neutral
	p.Board[sq("l5")] = piece(White, Pawn)
	mustApply(t, p, Castling(sq("i1"), sq("j1"), sq("l1")))
	// Defection without movement preserves the king's castling eligibility.
	next := mustApply(t, p, Defecting(Red, nil))
	next.Turn = Player1
	mustApply(t, next, Castling(sq("i1"), sq("j1"), sq("l1")))
	// A moved rook never regains rights upon returning or changing control.
	p = castleSetup()
	next = mustApply(t, p, move("l1", "l2", Empty))
	next.Turn = Player1
	next = mustApply(t, next, move("l2", "l1", Empty))
	next.Turn = Player1
	reject(t, next, Castling(sq("i1"), sq("j1"), sq("l1")))
	// Moving one rook must not discard another unmoved rook's eligibility.
	if !next.UnmovedRooks[sq("e1")] {
		t.Fatal("unrelated rook right discarded")
	}
	// Captured-rook rights are removed immediately, even when a rook replaces it.
	p = castleSetup()
	p.Board[sq("l3")] = piece(Black, Rook)
	p.Turn = Player2
	next = mustApply(t, p, move("l3", "l1", Empty))
	if next.UnmovedRooks[sq("l1")] {
		t.Fatal("captured rook retains rights")
	}
	// Removing the old king on promotion revokes that king's eligibility.
	p = castleSetup()
	p.Board[sq("h6")] = piece(White, Pawn)
	next = mustApply(t, p, move("h6", "h7", King))
	if next.UnmovedKings[0] {
		t.Fatal("promoted king retains rights")
	}
	// A king move followed by a return cannot restore eligibility.
	p = castleSetup()
	next = mustApply(t, p, move("i1", "i2", Empty))
	next.Turn = Player1
	next = mustApply(t, next, move("i2", "i1", Empty))
	next.Turn = Player1
	reject(t, next, Castling(sq("i1"), sq("j1"), sq("l1")))
}

func TestCastlingControlSquareRestrictions(t *testing.T) {
	// Custom setup: castling is horizontal, not limited to the original back rank.
	p := setup(map[string]Piece{"i1": {}, "d5": piece(White, King), "h5": piece(Navy, Rook), "l12": piece(White, Pawn)})
	p.UnmovedKings[0] = true
	p.UnmovedRooks[sq("h5")] = true
	// The rook would land on e5 (Navy), forbidden even though the king's
	// destination is otherwise safe. l12 also already occupies that color.
	reject(t, p, Castling(sq("d5"), sq("f5"), sq("h5")))
	// Distinguish own-color landing from duplicate control-square occupancy.
	p.Board[sq("h5")] = piece(White, Rook) // landing color allowed, duplicate isn't
	reject(t, p, Castling(sq("d5"), sq("f5"), sq("h5")))
	p.Board[sq("l12")] = Piece{}
	p.Owned[0] = Navy
	p.Board[sq("d5")] = piece(Navy, King)
	p.Board[sq("h5")] = piece(Navy, Rook)
	reject(t, p, Castling(sq("d5"), sq("f5"), sq("h5"))) // own-color rook landing only
	p = setup(map[string]Piece{"i1": {}, "g8": piece(White, King), "l8": piece(White, Rook)})
	p.UnmovedKings[0] = true
	p.UnmovedRooks[sq("l8")] = true
	reject(t, p, Castling(sq("g8"), sq("i8"), sq("l8"))) // king's own color
	// An eligible rook must be on the king's rank, not an arbitrary ray.
	p = setup(map[string]Piece{"i5": piece(White, Rook)})
	p.UnmovedKings[0] = true
	p.UnmovedRooks[sq("i5")] = true
	reject(t, p, Castling(sq("i1"), sq("i3"), sq("i5")))
}
