package gameops

import (
	"encoding/json"
	"reflect"
	"testing"

	"github.com/opensovereignchess/osc-ui/apps/server/internal/protocol"
	"github.com/opensovereignchess/osc-ui/apps/server/internal/rules"
)

func snapshotPositions(t testing.TB) map[string]rules.Position {
	t.Helper()
	mid, err := rules.ParseFEN("aqabvrvnbrbnbb1bk1bnbrynyrsbsq/aranvpvpbpbpbpbp1bpbp1ypyp1sr/nbnp10sn1opob/nqnp6bp5opoq/crcp9bp2rprr/cncp8bq3rprn/1gp12pppb/gq2gp3gbwb5pppq/yqyp12vpvq/ybyp4bb7vpvb/onop6wq5npnn/orop12npnr/rqrp4wpwpwp5cpcq/rbrp10an1cpcb/srsnppppwpwp3wp1wp1gp1ar/sqsbprpnwrwn1aq1wkwn1gr1ab1 1 w b celn 32")
	if err != nil {
		t.Fatal(err)
	}
	return map[string]rules.Position{"initial": rules.Initial(), "midgame": mid}
}

func TestSnapshotOptionsRoundTripAndPreview(t *testing.T) {
	for name, p := range snapshotPositions(t) {
		t.Run(name, func(t *testing.T) {
			view := View(p)
			if view.Revision != p.Ply || view.Turn != Seat(p) || view.Status != string(p.Status()) || len(view.LegalActions) != len(p.LegalActions()) {
				t.Fatal("inconsistent snapshot")
			}
			for i, option := range view.LegalActions {
				if option.Action.Seq != int(p.Ply)+1 {
					t.Fatal("incorrect expected revision")
				}
				action, err := Action(p, option.Action)
				if err != nil || !reflect.DeepEqual(action, p.LegalActions()[i]) {
					t.Fatalf("option did not round trip: %+v %v", option, err)
				}
				next, err := p.Apply(action)
				if err != nil {
					t.Fatal(err)
				}
				presented := map[string]protocol.RenderPiece{}
				for square, piece := range view.Pieces {
					presented[square] = piece
				}
				for square, piece := range option.Preview {
					if piece == nil {
						delete(presented, square)
					} else {
						presented[square] = *piece
					}
				}
				if !reflect.DeepEqual(presented, historyView(next).Pieces) {
					t.Fatalf("incorrect pending preview: %+v", option.Action)
				}
			}
			owners := p.Controllers()
			for color := rules.White; color <= rules.Violet; color++ {
				for _, side := range []protocol.Seat{protocol.SeatPlayer1, protocol.SeatPlayer2} {
					controlled := false
					for _, name := range view.Controlled[side] {
						if name == color.String() {
							controlled = true
						}
					}
					owner := 0
					if side == protocol.SeatPlayer2 {
						owner = 1
					}
					if controlled != (owners[color] == owner) {
						t.Fatal("wrong control telemetry")
					}
				}
			}
		})
	}
}

func TestExplicitActionFieldsRejectInvalidCombinations(t *testing.T) {
	for _, move := range []protocol.ClientMove{
		{Kind: "move", Orig: "e2", Dest: "e4", Rook: "l1"},
		{Kind: "move", Orig: "e2", Dest: "e4", KingTo: "e5"},
		{Kind: "castle", Orig: "i1", Dest: "j1", Rook: "invalid"},
		{Kind: "defect", Color: "navy", KingTo: "invalid"},
		{Kind: "defect", Color: "navy", Rook: "l1"},
	} {
		if _, err := Action(rules.Initial(), move); err == nil {
			t.Fatalf("malformed action accepted: %+v", move)
		}
	}
}

func BenchmarkSnapshot(b *testing.B) {
	for name, p := range snapshotPositions(b) {
		b.Run(name, func(b *testing.B) {
			payload, err := json.Marshal(View(p))
			if err != nil {
				b.Fatal(err)
			}
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				View(p)
			}
			b.ReportMetric(float64(len(payload)), "payload-B")
		})
	}
}
