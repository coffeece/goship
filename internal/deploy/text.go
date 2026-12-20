package deploy

import (
	"regexp"
	"strings"
)

// EscapeSequence is a terminal escape: CSI, OSC or a two-character one.
var EscapeSequence = regexp.MustCompile(`\x1b(\[[0-?]*[ -/]*[@-~]|\][^\x07\x1b]*(\x07|\x1b\\)|.)`)

// BidiControl says r reorders the text around it on screen, which could make
// a line read as something it is not.
func BidiControl(r rune) bool {
	return r >= 0x202a && r <= 0x202e || r >= 0x2066 && r <= 0x2069 || r == 0x200e || r == 0x200f || r == 0x061c
}

// OneLine is a field from the API or a customer made fit to sit inside a
// sentence: no escapes, every line break and control character a space, runs
// of spaces one.
func OneLine(s string) string {
	s = EscapeSequence.ReplaceAllString(s, "")
	s = strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f || r >= 0x80 && r < 0xa0 || BidiControl(r) {
			return ' '
		}
		return r
	}, s)
	return strings.Join(strings.Fields(s), " ")
}
