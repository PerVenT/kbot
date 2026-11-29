package i18n

import (
	"sort"
	"testing"
)

func TestPick(t *testing.T) {
	for in, want := range map[string]Lang{"uk": UK, "UK": UK, "uk-UA": UK, "en": EN, "de": EN, "": EN} {
		if got := Pick(in); got != want {
			t.Errorf("Pick(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestParse(t *testing.T) {
	if l, ok := Parse("uk"); !ok || l != UK {
		t.Fatal("uk")
	}
	if _, ok := Parse("fr"); ok {
		t.Fatal("fr must not parse")
	}
}

func TestTFormatsAndFallsBackToKey(t *testing.T) {
	if got := T(EN, "app.name"); got != "kbot" {
		t.Fatalf("got %q", got)
	}
	if got := T(EN, "no.such.key"); got != "no.such.key" {
		t.Fatalf("missing key must echo the key, got %q", got)
	}
	if got := T(UK, "lang.name"); got != "Українська" {
		t.Fatalf("got %q", got)
	}
}

func TestCatalogsHaveSameKeys(t *testing.T) {
	a, b := Keys(UK), Keys(EN)
	sort.Strings(a)
	sort.Strings(b)
	if len(a) != len(b) {
		t.Fatalf("uk has %d keys, en has %d", len(a), len(b))
	}
	for i := range a {
		if a[i] != b[i] {
			t.Fatalf("key mismatch: uk %q vs en %q", a[i], b[i])
		}
	}
}
