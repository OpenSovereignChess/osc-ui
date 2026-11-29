package rules

import (
	"encoding/json"
	"errors"
	"math"
	"reflect"
	"strings"
	"testing"
)

func sq(s string) Square {
	v, err := ParseSquare(s)
	if err != nil {
		panic(err)
	}
	return v
}
func piece(color Color, role Role) Piece { return Piece{color, role} }
func setup(extra map[string]Piece) Position {
	p := Position{Owned: [2]Color{White, Black}}
	p.Board[sq("i1")] = piece(White, King)
	p.Board[sq("i16")] = piece(Black, King)
	for s, pc := range extra {
		p.Board[sq(s)] = pc
	}
	return p
}
func move(from, to string, role Role) Action { return Moving(sq(from), sq(to), role) }
func mustApply(t *testing.T, p Position, a Action) Position {
	t.Helper()
	if !p.IsLegal(a) {
		t.Fatalf("IsLegal rejected action %+v", a)
	}
	next, err := p.Apply(a)
	if err != nil {
		t.Fatalf("Apply(%+v): %v", a, err)
	}
	if err = next.Validate(); err != nil {
		t.Fatalf("invalid result: %v", err)
	}
	if next.Turn != p.Turn.Other() || next.Ply != p.Ply+1 || next.InCheck(p.Turn) {
		t.Fatal("invalid resulting turn/ply/safety")
	}
	return next
}
func reject(t *testing.T, p Position, a Action) {
	t.Helper()
	before := p
	if p.IsLegal(a) {
		t.Fatalf("IsLegal accepted illegal action %+v", a)
	}
	next, err := p.Apply(a)
	if err == nil {
		t.Fatalf("accepted illegal action %+v", a)
	}
	if p != before || next != p {
		t.Fatal("rejection changed position")
	}
}
func fen(t *testing.T, s string) Position {
	t.Helper()
	p, err := ParseFEN(s)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestInitialAndSerialization(t *testing.T) {
	p := Initial()
	if p.Validate() != nil || p.Turn != Player1 || p.Ply != 0 {
		t.Fatal("initial state")
	}
	count := 0
	for _, pc := range p.Board {
		if pc.Role != Empty {
			count++
		}
	}
	if count != 112 {
		t.Fatalf("initial pieces: %d", count)
	}
	if p.BoardFEN() != strings.Fields(InitialFEN)[0] {
		t.Fatal("board FEN mismatch")
	}
	for _, s := range []string{"c1", "e1", "l1", "n1", "c16", "e16", "l16", "n16"} {
		if !p.UnmovedRooks[sq(s)] {
			t.Fatal("missing rook right", s)
		}
	}
	for ply := 0; ply < 24; ply++ {
		data, err := p.Encode()
		if err != nil {
			t.Fatal(err)
		}
		restored, err := Decode(data)
		if err != nil || restored != p {
			t.Fatal("state roundtrip", err)
		}
		a, b := p.LegalActions(), restored.LegalActions()
		if !reflect.DeepEqual(a, b) || len(a) == 0 {
			t.Fatal("non-deterministic legal actions")
		}
		p = mustApply(t, p, a[(ply*19+7)%len(a)])
	}
	// Rights remain complete even with no currently controlled eligible rook.
	p = setup(map[string]Piece{"c1": piece(Pink, Rook)})
	p.UnmovedKings[0] = true
	p.UnmovedRooks[sq("c1")] = true
	data, _ := p.Encode()
	restored, err := Decode(data)
	if err != nil || restored != p {
		t.Fatal("neutral rights lost", err)
	}
}

func TestMovementAndLanding(t *testing.T) {
	tests := []struct {
		name     string
		extras   map[string]Piece
		from, to string
		legal    bool
	}{
		{"eight squares", map[string]Piece{"a4": piece(White, Rook)}, "a4", "i4", true},
		{"nine squares", map[string]Piece{"a4": piece(White, Rook)}, "a4", "j4", false},
		{"blocked ray", map[string]Piece{"a4": piece(White, Rook), "c4": piece(Ash, Pawn)}, "a4", "d4", false},
		{"neutral cannot be captured", map[string]Piece{"a4": piece(White, Rook), "c4": piece(Ash, Pawn)}, "a4", "c4", false},
		{"enemy capture", map[string]Piece{"a4": piece(White, Rook), "c4": piece(Black, Pawn)}, "a4", "c4", true},
		{"friendly cannot be captured", map[string]Piece{"a4": piece(White, Rook), "c4": piece(White, Pawn)}, "a4", "c4", false},
		{"own color forbidden", map[string]Piece{"i5": piece(White, Rook)}, "i5", "i8", false},
		{"can pass own color", map[string]Piece{"i5": piece(White, Rook)}, "i5", "i10", true},
		{"alternate occupied color", map[string]Piece{"e12": piece(Black, Pawn), "l4": piece(White, Pawn)}, "l4", "l5", false},
		{"can transfer same control square", map[string]Piece{"e5": piece(White, Queen)}, "e5", "l12", true},
		{"knight jumps", map[string]Piece{"d4": piece(White, Knight), "d5": piece(Ash, Pawn)}, "d4", "e6", true},
		{"bishop diagonal", map[string]Piece{"a4": piece(White, Bishop)}, "a4", "i12", true},
		{"bishop no orthogonal", map[string]Piece{"a4": piece(White, Bishop)}, "a4", "a5", false},
		{"cannot capture king", map[string]Piece{"i12": piece(White, Rook)}, "i12", "i16", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p := setup(tt.extras)
			a := move(tt.from, tt.to, Empty)
			if tt.legal {
				mustApply(t, p, a)
			} else {
				reject(t, p, a)
			}
		})
	}
}

func TestPawns(t *testing.T) {
	for _, tt := range []struct {
		from, to, block string
		legal           bool
	}{
		{"c2", "c4", "", true}, {"c2", "e2", "", false}, {"b2", "d2", "", true}, {"b2", "b4", "", true},
		{"a2", "c2", "", true}, {"a2", "a4", "", false}, {"c2", "c4", "c3", false},
		{"c3", "c5", "", false}, {"h5", "i5", "", false}, {"i5", "h5", "", false}, {"h5", "h6", "", true},
		{"h5", "g5", "", false}, {"c2", "c3", "c3", false},
	} {
		t.Run(tt.from+tt.to+tt.block, func(t *testing.T) {
			extra := map[string]Piece{tt.from: piece(White, Pawn)}
			if tt.block != "" {
				extra[tt.block] = piece(Black, Pawn)
			}
			p := setup(extra)
			if tt.legal {
				mustApply(t, p, move(tt.from, tt.to, Empty))
			} else {
				reject(t, p, move(tt.from, tt.to, Empty))
			}
		})
	}
	p := setup(map[string]Piece{"h5": piece(White, Pawn), "i6": piece(Black, Pawn), "g4": piece(Black, Pawn)})
	mustApply(t, p, move("h5", "i6", Empty))
	reject(t, p, move("h5", "g4", Empty))
	reject(t, p, move("h5", "g6", Empty)) // no en passant
	// Every diagonal capture must improve distance to at least one brown line.
	for from := Square(0); from < 256; from++ {
		for _, dx := range []int{-1, 1} {
			for _, dy := range []int{-1, 1} {
				if !onBoard(from.File()+dx, from.Rank()+dy) {
					continue
				}
				to := square(from.File()+dx, from.Rank()+dy)
				want := toward(from.File(), to.File()) || toward(from.Rank(), to.Rank())
				if p.geometry(from, to, Pawn, true) != want {
					t.Fatal("pawn attack geometry", from, to)
				}
			}
		}
	}
}

func TestArmyControl(t *testing.T) {
	p := setup(map[string]Piece{"e5": piece(White, Pawn), "h6": piece(Navy, Bishop), "k8": piece(Violet, Queen), "h9": piece(Black, Pawn)})
	for _, c := range []Color{White, Navy, Violet, Orange} {
		if !p.Controls(Player1, c) {
			t.Fatal("missing chain", c)
		}
	}
	if p.Controls(Player2, White) {
		t.Fatal("opponent-owned color overridden")
	}
	p.Board[sq("e5")] = Piece{}
	if p.Controls(Player1, Navy) || p.Controls(Player1, Violet) {
		t.Fatal("stale control")
	}
	p.Board[sq("e5")] = piece(Violet, Pawn) // rootless Navy/Violet cycle
	if p.Controls(Player1, Navy) || p.Controls(Player2, Violet) {
		t.Fatal("cycle acquired a root")
	}
	// Ported TS scenario: escape check by capturing the controlling piece.
	p = fen(t, "8bk7/16/6rq9/16/16/16/16/16/16/12bn3/16/11wp4/16/16/16/8wk7 2 w b - 0")
	if !p.InCheck(Player2) {
		t.Fatal("expected check")
	}
	p = mustApply(t, p, move("m7", "l5", Empty))
	if !p.Controls(Player2, Red) || p.Controls(Player1, Red) {
		t.Fatal("control did not transfer")
	}
}

func TestKingSafetyAndControlChanges(t *testing.T) {
	p := setup(map[string]Piece{"a1": piece(Black, Rook), "e1": piece(White, Queen)})
	reject(t, p, move("e1", "e2", Empty))
	mustApply(t, p, move("e1", "f1", Empty))
	p = setup(map[string]Piece{"a2": piece(Black, Rook)})
	reject(t, p, move("i1", "i2", Empty))
	// Black cannot capture a king on a black control square.
	p = setup(map[string]Piece{"i1": {}, "h7": piece(White, King), "h10": piece(Black, Queen)})
	if !p.InCheck(Player1) {
		t.Fatal("expected check")
	}
	mustApply(t, p, move("h7", "h8", Empty))
	// Promoting a controlled pawn cedes White. The black pawn on h9 now
	// controls White, so the formerly friendly rook attacks the new king.
	p = setup(map[string]Piece{"l5": piece(White, Pawn), "f7": piece(Red, Pawn), "g1": piece(White, Rook), "h9": piece(Black, Pawn)})
	reject(t, p, move("f7", "g7", King))
	// Removal of the old king must not shield the newly promoted one.
	p = setup(map[string]Piece{"i1": {}, "g5": piece(White, King), "f7": piece(White, Pawn), "g1": piece(Black, Rook)})
	reject(t, p, move("f7", "g7", King))
}

func TestPromotion(t *testing.T) {
	p := setup(map[string]Piece{"h6": piece(White, Pawn)})
	reject(t, p, move("h6", "h7", Empty))
	reject(t, p, move("h6", "h7", Pawn))
	reject(t, p, move("h6", "g6", Queen))
	count := 0
	for _, a := range p.LegalActions() {
		if a.Kind == MoveAction && a.Move.From == sq("h6") && a.Move.To == sq("h7") {
			count++
			if !a.Move.Promotion.promotion() {
				t.Fatal("incomplete promotion generated")
			}
		}
	}
	if count != 5 {
		t.Fatal("promotion choices", count)
	}
	for role := Knight; role <= King; role++ {
		next := mustApply(t, p, move("h6", "h7", role))
		if next.Board[sq("h7")].Role != role {
			t.Fatal("promotion role")
		}
		if role == King && next.Board[sq("i1")].Role != Empty {
			t.Fatal("old king remains")
		}
	}
	// A normal promotion may answer check by blocking it; TS rejects this.
	p = setup(map[string]Piece{"i1": {}, "a7": piece(White, King), "o7": piece(Black, Rook), "h6": piece(White, Pawn)})
	// Rook is initially beyond eight; move it to i7 to give check.
	p.Board[sq("o7")] = Piece{}
	p.Board[sq("i7")] = piece(Black, Rook)
	if !p.InCheck(Player1) {
		t.Fatal("expected check")
	}
	mustApply(t, p, move("h6", "h7", Queen))
	// A king promotion may escape an unrelated check.
	p = setup(map[string]Piece{"a1": piece(Black, Rook), "h6": piece(White, Pawn)})
	mustApply(t, p, move("h6", "h7", King))
	reject(t, p, move("h6", "h7", Queen))
	p = setup(map[string]Piece{"f7": piece(Red, Pawn), "l5": piece(White, Pawn)})
	next := mustApply(t, p, move("f7", "g7", King))
	if next.Owned[0] != Red || next.Controls(Player1, White) {
		t.Fatal("overthrow ownership")
	}
}

func TestKingPromotionReleasesOldControlSquare(t *testing.T) {
	// Removing the old king is part of the same action: its Slate square is
	// vacated when the new king lands on the other Slate square.
	p := setup(map[string]Piece{"i1": {}, "j7": piece(White, King), "f10": piece(White, Pawn)})
	reject(t, p, move("f10", "g10", Queen))
	next := mustApply(t, p, move("f10", "g10", King))
	if next.Board[sq("j7")].Role != Empty || next.Board[sq("g10")] != piece(White, King) {
		t.Fatal("atomic king replacement")
	}
}

func TestDefection(t *testing.T) {
	p := setup(map[string]Piece{"e5": piece(White, Pawn)})
	p.UnmovedKings[0] = true
	next := mustApply(t, p, Defecting(Navy, nil))
	if next.Owned[0] != Navy || next.Board[sq("i1")] != piece(Navy, King) || !next.UnmovedKings[0] || next.Controls(Player1, White) {
		t.Fatal("defection state")
	}
	reject(t, p, Defecting(Black, nil))
	reject(t, p, Defecting(White, nil))
	reject(t, p, Defecting(Red, nil))
	to := sq("i2")
	reject(t, p, Defecting(Navy, &to))
	// New ownership exposes the king to its former army.
	p.Board[sq("h9")] = piece(Black, Pawn)
	p.Board[sq("a1")] = piece(White, Rook)
	reject(t, p, Defecting(Navy, nil))
	// Atomic special case: king itself controls Navy on e5.
	p = setup(map[string]Piece{"i1": {}, "e5": piece(White, King)})
	reject(t, p, Defecting(Navy, nil))
	to = sq("e6")
	next = mustApply(t, p, Defecting(Navy, &to))
	if next.Board[sq("e5")].Role != Empty || next.Board[to] != piece(Navy, King) || next.UnmovedKings[0] {
		t.Fatal("compound defection")
	}
	// It must have a legal escape, not merely a chosen adjacent square.
	p = setup(map[string]Piece{"i1": {}, "e5": piece(White, King), "e6": piece(Ash, Pawn)})
	reject(t, p, Defecting(Navy, &to))
	for dy := -1; dy <= 1; dy++ {
		for dx := -1; dx <= 1; dx++ {
			if dx != 0 || dy != 0 {
				p.Board[square(4+dx, 4+dy)] = piece(Ash, Pawn)
			}
		}
	}
	for _, a := range p.LegalActions() {
		if a.Kind == DefectAction {
			t.Fatal("defection without legal escape")
		}
	}
}

func TestRuleErrorCode(t *testing.T) {
	p := setup(map[string]Piece{"h6": piece(White, Pawn)})
	_, err := p.Apply(move("h6", "h7", Empty))
	var ruleError *RuleError
	if !errors.As(err, &ruleError) || ruleError.Code != "promotion_required" || ruleError.Error() != "rules: promotion_required" {
		t.Fatal("unstable rejection reason", err)
	}
}

func TestMalformedActions(t *testing.T) {
	p := Initial()
	for _, a := range []Action{{}, {Kind: "unknown"}, {Kind: MoveAction}, {Kind: MoveAction, Move: &Move{From: -1, To: 0}}, {Kind: MoveAction, Move: &Move{From: 0, To: 256}}, {Kind: MoveAction, Move: &Move{From: 0, To: 0}}, {Kind: MoveAction, Move: &Move{From: 20, To: 36, Promotion: 255}}, {Kind: MoveAction, Move: &Move{From: 20, To: 36}, Defection: &Defection{Color: Red}}, {Kind: CastleAction, Castle: &Castle{From: 0, To: 1, Rook: 999}}, {Kind: DefectAction, Defection: &Defection{Color: 255}}} {
		reject(t, p, a)
	}
	for _, data := range []string{`null`, `{}`, `{"kind":"move","move":{"to":48}}`, `{"kind":"move","move":{"from":20,"to":null}}`, `{"kind":"move","move":{"from":20,"to":36,"extra":true}}`, `{"kind":"defect","defection":{}}`, `{"kind":"move","move":{"from":-1,"to":3}}`, `{"kind":"move","move":{"from":20,"to":36}} {}`} {
		if _, err := DecodeAction([]byte(data)); err == nil {
			t.Fatal("decoded malformed action", data)
		}
	}
	a := move("e2", "e4", Empty)
	data, _ := json.Marshal(a)
	decoded, err := DecodeAction(data)
	if err != nil || !reflect.DeepEqual(a, decoded) {
		t.Fatal("action roundtrip", err)
	}
	p.Ply = math.MaxUint64
	reject(t, p, a)
	if len(p.LegalActions()) != 0 {
		t.Fatal("overflow actions")
	}
}

func TestRejectInvalidState(t *testing.T) {
	p := Initial()
	data, _ := p.Encode()
	for _, tt := range []struct{ old, new string }{{`"version":1`, `"version":2`}, {`"owned":[1,4]`, `"owned":[1]`}, {`"unmovedKings":[true,true]`, `"unmovedKings":[]`}, {`"turn":0`, `"turn":3`}, {`"ply":0`, `"ply":-1`}} {
		changed := strings.Replace(string(data), tt.old, tt.new, 1)
		if changed == string(data) {
			t.Fatal("test replacement not matched", tt.old)
		}
		if _, err := Decode([]byte(changed)); err == nil {
			t.Fatal("accepted invalid state", tt.new)
		}
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil {
		t.Fatal(err)
	}
	for key, replacement := range map[string]string{"board": "[]", "owned": "[]", "unmovedRooks": "[]", "turn": "null", "ply": "null"} {
		original := fields[key]
		fields[key] = json.RawMessage(replacement)
		bad, _ := json.Marshal(fields)
		if _, err := Decode(bad); err == nil {
			t.Fatal("accepted incomplete state", key)
		}
		fields[key] = original
	}
	for _, s := range []string{"", `{}`, `null`, string(data) + " {}", strings.Replace(string(data), `"version":1`, `"unknown":1`, 1)} {
		if _, err := Decode([]byte(s)); err == nil {
			t.Fatal("accepted state")
		}
	}
	for _, f := range []string{InitialFEN + " trailing", strings.Replace(InitialFEN, "CELNceln", "Z", 1), strings.Replace(InitialFEN, " 0", " -1", 1), strings.Replace(InitialFEN, " 1 w b", " 3 w b", 1), strings.Replace(InitialFEN, "aqab", "0aqab", 1)} {
		if _, err := ParseFEN(f); err == nil {
			t.Fatal("accepted FEN", f)
		}
	}
	for _, name := range []string{"a0", "a17", "q1", "a01", "a+1", "a1x", "A1"} {
		if _, err := ParseSquare(name); err == nil {
			t.Fatal("square accepted", name)
		}
	}
	for s := Square(0); s < 256; s++ {
		back, err := ParseSquare(s.String())
		if err != nil || back != s {
			t.Fatal("square roundtrip")
		}
	}
	p = setup(map[string]Piece{"h7": piece(White, Pawn)})
	if p.Validate() == nil {
		t.Fatal("unpromoted central pawn")
	}
	p = setup(map[string]Piece{"h9": piece(White, Pawn)})
	if p.Validate() == nil {
		t.Fatal("own color square")
	}
	p = setup(map[string]Piece{"e5": piece(White, Pawn), "l12": piece(Black, Pawn)})
	if p.Validate() == nil {
		t.Fatal("duplicate occupied control color")
	}
}
