package rules

import (
	"fmt"
	"strings"
)

// Notation uses the site's explicit color/role/from/to notation. Invalid actions
// return an error rather than producing plausible notation for an illegal move.
func (p Position) Notation(a Action) (string, error) {
	next, err := p.Apply(a)
	if err != nil {
		return "", err
	}
	var text string
	switch a.Kind {
	case MoveAction:
		m := a.Move
		pc := p.Board[m.From]
		sep := "-"
		if p.Board[m.To].Role != Empty {
			sep = "x"
		}
		text = fmt.Sprintf("%c%s%s%s%s", colorLetters[pc.Color], strings.ToUpper(string(roleLetters[pc.Role])), m.From, sep, m.To)
		if m.Promotion != Empty {
			text += "=" + strings.ToUpper(string(roleLetters[m.Promotion]))
		}
	case CastleAction:
		text = "O-O"
		if a.Castle.To < a.Castle.From {
			text = "O-O-O"
		}
		text += "@" + a.Castle.To.String()
	case DefectAction:
		text = fmt.Sprintf("%cK=%s", colorLetters[p.Owned[p.Turn]], a.Defection.Color)
		if a.Defection.KingTo != nil {
			text += "@" + a.Defection.KingTo.String()
		}
	}
	switch next.Status() {
	case Check:
		text += "+"
	case Checkmate:
		text += "#"
	}
	return text, nil
}
