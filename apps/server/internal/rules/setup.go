package rules

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"strconv"
	"strings"
)

const InitialFEN = "aqabvrvnbrbnbbbqbkbbbnbrynyrsbsq/aranvpvpbpbpbpbpbpbpbpbpypypsnsr/nbnp12opob/nqnp12opoq/crcp12rprr/cncp12rprn/gbgp12pppb/gqgp12pppq/yqyp12vpvq/ybyp12vpvb/onop12npnn/orop12npnr/rqrp12cpcq/rbrp12cpcb/srsnppppwpwpwpwpwpwpwpwpgpgpanar/sqsbprpnwrwnwbwqwkwbwnwrgngrabaq 1 w b CELNceln 0"

func Initial() Position {
	p, err := ParseFEN(InitialFEN)
	if err != nil {
		panic(err)
	}
	return p
}

// ParseFEN imports the repository's six-field setup notation. FEN is an
// interchange/setup format, NOT the durable state format: use Encode/Decode
// to preserve all physical king/rook rights, including neutral rooks.
func ParseFEN(fen string) (Position, error) {
	p, err := parseSetup(strings.Fields(fen))
	if err != nil {
		return Position{}, err
	}
	if err := p.Validate(); err != nil {
		return Position{}, err
	}
	return p, nil
}

// ParseSetup accepts the optional trailing fields of older shared FEN links.
// The editor can import structurally sound drafts (including an empty board).
// Call Validate before using an imported setup for any rule evaluation.
func ParseSetup(fen string) (Position, error) {
	fields := strings.Fields(fen)
	defaults := []string{"", "1", "w", "b", "-", "0"}
	if len(fields) > 0 && len(fields) < len(defaults) {
		fields = append(fields, defaults[len(fields):]...)
	}
	return parseSetup(fields)
}

func parseSetup(parts []string) (Position, error) {
	var p Position
	if len(parts) != 6 {
		return p, illegal("invalid_fen_fields")
	}
	rows := strings.Split(parts[0], "/")
	if len(rows) != 16 {
		return p, illegal("invalid_fen_board")
	}
	for row, text := range rows {
		f := 0
		for i := 0; i < len(text); {
			if text[i] >= '0' && text[i] <= '9' {
				start := i
				for i < len(text) && text[i] >= '0' && text[i] <= '9' {
					i++
				}
				n, err := strconv.Atoi(text[start:i])
				if err != nil || n < 1 || n > 16 || text[start] == '0' {
					return p, illegal("invalid_fen_board")
				}
				f += n
			} else {
				if i+1 >= len(text) || f >= 16 {
					return p, illegal("invalid_fen_board")
				}
				c := strings.IndexByte(colorLetters, text[i])
				r := strings.IndexByte(roleLetters, text[i+1])
				if c <= 0 || r <= 0 {
					return p, illegal("invalid_fen_piece")
				}
				p.Board[(15-row)*16+f] = Piece{Color(c), Role(r)}
				f++
				i += 2
			}
			if f > 16 {
				return p, illegal("invalid_fen_board")
			}
		}
		if f != 16 {
			return p, illegal("invalid_fen_board")
		}
	}
	if parts[1] == "1" {
		p.Turn = Player1
	} else if parts[1] == "2" {
		p.Turn = Player2
	} else {
		return p, illegal("invalid_fen_turn")
	}
	for i := 0; i < 2; i++ {
		if len(parts[2+i]) != 1 {
			return p, illegal("invalid_fen_owned")
		}
		c := strings.IndexByte(colorLetters, parts[2+i][0])
		if c <= 0 {
			return p, illegal("invalid_fen_owned")
		}
		p.Owned[i] = Color(c)
	}
	if parts[4] != "-" {
		for _, ch := range parts[4] {
			var s Square
			if ch >= 'A' && ch <= 'P' {
				s = Square(ch - 'A')
				p.UnmovedKings[0] = true
			} else if ch >= 'a' && ch <= 'p' {
				s = Square(240 + ch - 'a')
				p.UnmovedKings[1] = true
			} else {
				return p, illegal("invalid_fen_castling")
			}
			if p.UnmovedRooks[s] {
				return p, illegal("invalid_fen_castling")
			}
			p.UnmovedRooks[s] = true
		}
	}
	n, err := strconv.ParseUint(parts[5], 10, 64)
	if err != nil || strconv.FormatUint(n, 10) != parts[5] {
		return p, illegal("invalid_fen_ply")
	}
	p.Ply = n
	return p, nil
}

// FEN is the printable setup; Encode is needed to continue an exact position.
func (p Position) FEN() string {
	var rights strings.Builder
	for side := Player1; side <= Player2; side++ {
		if !p.UnmovedKings[side] {
			continue
		}
		rank, base := 0, 'A'
		if side == Player2 {
			rank, base = 15, 'a'
		}
		for file := 0; file < 16; file++ {
			if p.UnmovedRooks[rank*16+file] {
				rights.WriteRune(base + rune(file))
			}
		}
	}
	castling := rights.String()
	if castling == "" {
		castling = "-"
	}
	return fmt.Sprintf("%s %d %c %c %s %d", p.BoardFEN(), p.Turn+1, colorLetters[p.Owned[0]], colorLetters[p.Owned[1]], castling, p.Ply)
}

func (p Position) BoardFEN() string {
	var b strings.Builder
	for r := 15; r >= 0; r-- {
		if r < 15 {
			b.WriteByte('/')
		}
		empty := 0
		for f := 0; f < 16; f++ {
			pc := p.Board[r*16+f]
			if pc.Role == Empty {
				empty++
				continue
			}
			if empty > 0 {
				b.WriteString(strconv.Itoa(empty))
				empty = 0
			}
			if pc.Color.valid() && pc.Role.valid() {
				b.WriteByte(colorLetters[pc.Color])
				b.WriteByte(roleLetters[pc.Role])
			}
		}
		if empty > 0 {
			b.WriteString(strconv.Itoa(empty))
		}
	}
	return b.String()
}

const StateVersion = 1

// Slices and pointers ensure decoding cannot silently zero-fill truncated arrays
// or missing mandatory fields. Derived control is deliberately not serialized.
type state struct {
	Version      int     `json:"version"`
	Board        []Piece `json:"board"`
	Turn         *Side   `json:"turn"`
	Owned        []Color `json:"owned"`
	UnmovedKings []bool  `json:"unmovedKings"`
	UnmovedRooks []bool  `json:"unmovedRooks"`
	Ply          *uint64 `json:"ply"`
}

func (p Position) Encode() ([]byte, error) {
	if err := p.Validate(); err != nil {
		return nil, err
	}
	return json.Marshal(state{StateVersion, p.Board[:], &p.Turn, p.Owned[:], p.UnmovedKings[:], p.UnmovedRooks[:], &p.Ply})
}
func Decode(data []byte) (Position, error) {
	var p Position
	var s state
	if err := decodeStrict(data, &s); err != nil {
		return p, err
	}
	if s.Version != StateVersion || len(s.Board) != 256 || s.Turn == nil || len(s.Owned) != 2 || len(s.UnmovedKings) != 2 || len(s.UnmovedRooks) != 256 || s.Ply == nil {
		return p, illegal("invalid_state")
	}
	copy(p.Board[:], s.Board)
	copy(p.Owned[:], s.Owned)
	copy(p.UnmovedKings[:], s.UnmovedKings)
	copy(p.UnmovedRooks[:], s.UnmovedRooks)
	p.Turn = *s.Turn
	p.Ply = *s.Ply
	if err := p.Validate(); err != nil {
		return Position{}, err
	}
	return p, nil
}
func decodeStrict(data []byte, dst any) error {
	if len(data) > 64*1024 {
		return illegal("input_too_large")
	}
	d := json.NewDecoder(bytes.NewReader(data))
	d.DisallowUnknownFields()
	if err := d.Decode(dst); err != nil {
		return fmt.Errorf("rules: invalid JSON: %w", err)
	}
	if err := d.Decode(new(any)); err != io.EOF {
		return illegal("trailing_json")
	}
	return nil
}
func DecodeAction(data []byte) (Action, error) {
	var a Action
	if err := decodeStrict(data, &a); err != nil {
		return a, err
	}
	if err := a.validateShape(); err != nil {
		return Action{}, err
	}
	// Zero is a valid square, so distinguish an explicit a1 from a missing field.
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		return Action{}, err
	}
	payload := string(a.Kind)
	if a.Kind == DefectAction {
		payload = "defection"
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw[payload], &fields); err != nil {
		return Action{}, err
	}
	required := []string{"from", "to"}
	if a.Kind == CastleAction {
		required = append(required, "rook")
	}
	if a.Kind == DefectAction {
		required = []string{"color"}
	}
	for _, key := range required {
		if v, ok := fields[key]; !ok || bytes.Equal(bytes.TrimSpace(v), []byte("null")) {
			return Action{}, illegal("missing_action_field")
		}
	}
	return a, nil
}
