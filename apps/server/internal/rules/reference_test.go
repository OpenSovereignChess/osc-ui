package rules

import (
	"encoding/json"
	"os"
	"reflect"
	"sort"
	"testing"
)

type reference struct {
	Name              string `json:"name"`
	FEN               string `json:"fen"`
	Legal             []Move `json:"legal"`
	IntentionalGoOnly []Move `json:"intentionalGoOnly"`
	Sample            Move   `json:"sample"`
	Result            struct {
		Board    string   `json:"board"`
		Turn     Side     `json:"turn"`
		Owned    [2]Color `json:"owned"`
		Ply      uint64   `json:"ply"`
		Check    bool     `json:"check"`
		Notation string   `json:"notation"`
	} `json:"result"`
}

func sortMoves(moves []Move) {
	sort.Slice(moves, func(i, j int) bool {
		a, b := moves[i], moves[j]
		if a.From != b.From {
			return a.From < b.From
		}
		if a.To != b.To {
			return a.To < b.To
		}
		return a.Promotion < b.Promotion
	})
}

func TestTypeScriptDifferential(t *testing.T) {
	data, err := os.ReadFile("testdata/typescript-reference.json")
	if err != nil {
		t.Fatal(err)
	}
	var fixtures []reference
	if err = json.Unmarshal(data, &fixtures); err != nil {
		t.Fatal(err)
	}
	if len(fixtures) < 20 {
		t.Fatal("missing differential fixtures")
	}
	for _, tt := range fixtures {
		t.Run(tt.Name, func(t *testing.T) {
			p := fen(t, tt.FEN)
			tt.Legal = append(tt.Legal, tt.IntentionalGoOnly...)
			sortMoves(tt.Legal)
			got := []Move{}
			for _, a := range p.LegalActions() {
				if a.Kind == MoveAction {
					got = append(got, *a.Move)
				}
			}
			sortMoves(got)
			if !reflect.DeepEqual(got, tt.Legal) {
				missing, extra := []Move{}, []Move{}
				for _, a := range tt.Legal {
					found := false
					for _, b := range got {
						if a == b {
							found = true
						}
					}
					if !found {
						missing = append(missing, a)
					}
				}
				for _, a := range got {
					found := false
					for _, b := range tt.Legal {
						if a == b {
							found = true
						}
					}
					if !found {
						extra = append(extra, a)
					}
				}
				t.Fatalf("legal normal actions differ: missing %+v; extra %+v", missing, extra)
			}
			action := Moving(tt.Sample.From, tt.Sample.To, tt.Sample.Promotion)
			next := mustApply(t, p, action)
			want := tt.Result
			if next.BoardFEN() != want.Board || next.Turn != want.Turn || next.Owned != want.Owned || next.Ply != want.Ply || next.InCheck(next.Turn) != want.Check {
				t.Fatal("transition differs from TypeScript")
			}
			notation, err := p.Notation(action)
			if err != nil || notation != want.Notation {
				t.Fatalf("notation: got %q (%v), want %q", notation, err, want.Notation)
			}
		})
	}
}

// A small fixed tree guards against accidentally omitting or duplicating an
// action while retaining deterministic generation and full post-action safety.
func TestGeneratedActions(t *testing.T) {
	p := Initial()
	for game := 0; game < 8; game++ {
		p = Initial()
		for ply := 0; ply < 80; ply++ {
			before := p
			legal := p.LegalActions()
			if p != before {
				t.Fatal("generation mutated input")
			}
			if len(legal) == 0 {
				break
			}
			seen := make(map[string]bool, len(legal))
			for _, a := range legal {
				key, _ := json.Marshal(a)
				if seen[string(key)] {
					t.Fatal("duplicate action", string(key))
				}
				seen[string(key)] = true
				mustApply(t, p, a)
			}
			p = mustApply(t, p, legal[(game*31+ply*17+9)%len(legal)])
			if ply%10 == 0 {
				data, err := p.Encode()
				if err != nil {
					t.Fatal(err)
				}
				q, err := Decode(data)
				if err != nil || q != p {
					t.Fatal("midgame roundtrip", err)
				}
			}
		}
	}
}

func FuzzDecode(f *testing.F) {
	data, _ := Initial().Encode()
	f.Add(data)
	f.Add([]byte(`{}`))
	f.Add([]byte(`null`))
	f.Fuzz(func(t *testing.T, data []byte) {
		p, err := Decode(data)
		if err != nil {
			return
		}
		encoded, err := p.Encode()
		if err != nil {
			t.Fatal(err)
		}
		q, err := Decode(encoded)
		if err != nil || q != p {
			t.Fatal("roundtrip failure", err)
		}
	})
}
func FuzzAction(f *testing.F) {
	for _, a := range Initial().LegalActions() {
		data, _ := json.Marshal(a)
		f.Add(data)
	}
	f.Add([]byte(`{"kind":"castle","castle":{"from":8,"to":9,"rook":11}}`))
	f.Fuzz(func(t *testing.T, data []byte) {
		a, err := DecodeAction(data)
		if err != nil {
			return
		}
		p := Initial()
		next, err := p.Apply(a)
		if err != nil {
			if next != p {
				t.Fatal("rejection changed state")
			}
			return
		}
		if next.Validate() != nil || next.InCheck(p.Turn) {
			t.Fatal("accepted invalid result")
		}
	})
}

func BenchmarkLegalActions(b *testing.B) {
	positions := []struct {
		name string
		p    Position
	}{
		{"initial", Initial()},
		{"midgame", func() Position {
			p, err := ParseFEN("aqabvrvnbrbnbb1bk1bnbrynyrsbsq/aranvpvpbpbpbpbp1bpbp1ypyp1sr/nbnp10sn1opob/nqnp6bp5opoq/crcp9bp2rprr/cncp8bq3rprn/1gp12pppb/gq2gp3gbwb5pppq/yqyp12vpvq/ybyp4bb7vpvb/onop6wq5npnn/orop12npnr/rqrp4wpwpwp5cpcq/rbrp10an1cpcb/srsnppppwpwp3wp1wp1gp1ar/sqsbprpnwrwn1aq1wkwn1gr1ab1 1 w b celn 32")
			if err != nil {
				panic(err)
			}
			return p
		}()},
	}
	for _, tt := range positions {
		b.Run(tt.name, func(b *testing.B) {
			if len(tt.p.LegalActions()) == 0 {
				b.Fatal("benchmark position has no actions")
			}
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				tt.p.LegalActions()
			}
		})
	}
}
