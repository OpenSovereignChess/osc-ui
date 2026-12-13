package rules

import "testing"

func TestRepetitionUsesTurnRegimesAndPhysicalCastlingRights(t *testing.T) {
	p := Initial()
	key := p.repetitionKey()
	same := p
	same.Ply += 20
	if same.repetitionKey() != key {
		t.Fatal("ply is not part of position identity")
	}
	different := []Position{p, p, p, p}
	different[0].Turn = Player2
	different[1].Owned[0] = Navy
	different[2].UnmovedKings[0] = false
	// The opening pink rook is neutral, but may later be controlled.
	different[3].UnmovedRooks[sq("c1")] = false
	for i, other := range different {
		if other.repetitionKey() == key {
			t.Fatalf("position identity ignored change %d", i)
		}
	}
	p.UnmovedKings[0] = false
	same = p
	same.UnmovedRooks[sq("c1")] = false
	if same.repetitionKey() != p.repetitionKey() {
		t.Fatal("the neutral rook on rank one can't castle with the rank sixteen king")
	}
}

func TestCompoundDefectionCaptureResetsMoveCount(t *testing.T) {
	p := setup(map[string]Piece{"i1": {}, "e5": piece(White, King), "e6": piece(Black, Pawn)})
	to := sq("e6")
	action := Defecting(Navy, &to)
	next := mustApply(t, p, action)
	draws := NewDrawHistory(p)
	draws.QuietPlies = 99
	draws.Record(p, action, next)
	if count, quiet := draws.Current(next); count != 1 || quiet != 0 {
		t.Fatalf("committed capture: got %d repetitions and %d quiet plies", count, quiet)
	}
}

func TestBareKingChecksAlwaysHaveAnEscape(t *testing.T) {
	checked := 0
	for attacker := White; attacker < colorCount; attacker++ {
		for defender := White; defender < colorCount; defender++ {
			if attacker == defender {
				continue
			}
			// Any safe adjacent attacker must stand on the defender's
			// color square, where the defender is forbidden to attack it.
			for from := Square(0); from < 256; from++ {
				if SquareColor(from) != defender {
					continue
				}
				for to := Square(0); to < 256; to++ {
					p := Position{Turn: Player2, Owned: [2]Color{attacker, defender}}
					if !p.geometry(from, to, King, true) {
						continue
					}
					p.Board[from], p.Board[to] = piece(attacker, King), piece(defender, King)
					if p.Validate() != nil || !p.InCheck(Player2) {
						continue
					}
					checked++
					if !p.DeadPosition() || p.Status() != Check {
						t.Fatalf("%s %s checks %s %s with no escape", attacker, from, defender, to)
					}
				}
			}
		}
	}
	if checked == 0 {
		t.Fatal("no asymmetric checks tested")
	}
}

func TestDeadPositionIncludesLockedNeutralMaterial(t *testing.T) {
	p := setup(map[string]Piece{"e5": piece(Red, Rook), "e12": piece(Navy, Rook)})
	if p.Validate() != nil || !p.DeadPosition() {
		t.Fatal("permanently neutral rook cycle should be dead")
	}
	p.Board[sq("e12")] = Piece{}
	if p.DeadPosition() {
		t.Fatal("red rook can be activated from an open red square")
	}
}
