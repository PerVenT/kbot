package textfit

import (
	"html"
	"unicode/utf8"
)

func esc(r rune) string { return html.EscapeString(string(r)) }

// Head HTML-escapes raw and keeps its beginning so that the *escaped* text is
// at most max runes. It cuts only between source runes, so an entity such as
// &amp; is never split.
func Head(raw string, max int) (string, bool) {
	var out []byte
	used := 0
	for _, r := range raw {
		piece := esc(r)
		n := utf8.RuneCountInString(piece)
		if used+n > max {
			return string(out), true
		}
		out = append(out, piece...)
		used += n
	}
	return string(out), false
}

// Tail is Head for the end of the text (log tails).
func Tail(raw string, max int) (string, bool) {
	runes := []rune(raw)
	used := 0
	start := len(runes)
	for i := len(runes) - 1; i >= 0; i-- {
		n := utf8.RuneCountInString(esc(runes[i]))
		if used+n > max {
			break
		}
		used += n
		start = i
	}
	return html.EscapeString(string(runes[start:])), start > 0
}
