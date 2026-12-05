package text

import (
	"strings"
	"unicode"

	api "github.com/HuskerMinion/techo5/echod/pkg/addonapi"
)

// Clean is words from Mealie made fit for a block the device takes (addonapi words): tabs and other
// spacing controls become spaces, a carriage return a line break, and a line break a space where lines
// may not break (breaks false: a label, a heading, a unit, an entity's state, a timer's name); what is
// not seen but changes what is (a soft hyphen, a zero-width space, a byte-order mark, a direction mark,
// any other control or format character) is left out (addonapi.StripHidden), and a character keeps at
// most addonapi.MaxMarks combining marks. Text copied from the web into a recipe often has them, and one
// of them in a name would have the device refuse the whole page.
func Clean(s string, breaks bool) string {
	if s == "" {
		return s
	}
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.Map(func(r rune) rune {
		switch r {
		case '\n', '\r', 0x2028, 0x2029, 0x0b, 0x0c, 0x85:
			if breaks {
				return '\n'
			}
			return ' '
		case '\t':
			return ' '
		}
		return r
	}, s)
	lines := strings.Split(s, "\n")
	for i, l := range lines {
		lines[i] = marks(api.StripHidden(l))
	}
	return strings.Join(lines, "\n")
}

// marks is s with no character carrying more than addonapi.MaxMarks combining marks.
func marks(s string) string {
	if !strings.ContainsFunc(s, func(r rune) bool { return unicode.Is(unicode.M, r) }) {
		return s
	}
	var b strings.Builder
	n := 0
	for _, r := range s {
		if !unicode.Is(unicode.M, r) {
			n = 0
		} else if n++; n > api.MaxMarks {
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}
