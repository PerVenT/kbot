package textfit

import (
	"html"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestHeadAndTailKeepShortTextIntact(t *testing.T) {
	for _, f := range []func(string, int) (string, bool){Head, Tail} {
		got, cut := f("a<b>&", 100)
		if got != "a&lt;b&gt;&amp;" || cut {
			t.Fatalf("%q %v", got, cut)
		}
	}
}

func TestEscapedLengthNeverExceedsMax(t *testing.T) {
	raw := strings.Repeat("&<>\"é", 50) // every rune expands when escaped
	for _, max := range []int{1, 4, 5, 6, 7, 10, 33, 100} {
		for name, f := range map[string]func(string, int) (string, bool){"head": Head, "tail": Tail} {
			got, cut := f(raw, max)
			if n := utf8.RuneCountInString(got); n > max {
				t.Fatalf("%s max=%d: escaped length %d", name, max, n)
			}
			if !cut {
				t.Fatalf("%s max=%d: must report truncation", name, max)
			}
		}
	}
}

func TestNeverCutsAnEntityInHalf(t *testing.T) {
	raw := strings.Repeat("a&b<c", 40)
	for max := 1; max < 80; max++ {
		h, _ := Head(raw, max)
		tl, _ := Tail(raw, max)
		if !strings.HasPrefix(raw, html.UnescapeString(h)) {
			t.Fatalf("head max=%d is not a clean prefix: %q", max, h)
		}
		if !strings.HasSuffix(raw, html.UnescapeString(tl)) {
			t.Fatalf("tail max=%d is not a clean suffix: %q", max, tl)
		}
		for _, part := range []string{h, tl} {
			// every '&' must start one of the entities we emit
			for i := 0; i < len(part); i++ {
				if part[i] == '&' && !(strings.HasPrefix(part[i:], "&amp;") || strings.HasPrefix(part[i:], "&lt;") ||
					strings.HasPrefix(part[i:], "&gt;") || strings.HasPrefix(part[i:], "&#34;") || strings.HasPrefix(part[i:], "&#39;")) {
					t.Fatalf("broken entity in %q", part)
				}
			}
		}
	}
}

func TestTailKeepsTheEnd(t *testing.T) {
	got, cut := Tail("first\nsecond\nthird", 6)
	if !cut || got != "\nthird" {
		t.Fatalf("%q %v", got, cut)
	}
	got, cut = Head("first\nsecond\nthird", 6)
	if !cut || got != "first\n" {
		t.Fatalf("%q %v", got, cut)
	}
}
