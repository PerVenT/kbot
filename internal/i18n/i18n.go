package i18n

import (
	"fmt"
	"strings"
)

type Lang string

const (
	UK Lang = "uk"
	EN Lang = "en"
)

var catalogs = map[Lang]map[string]string{UK: uk, EN: en}

// Pick maps a Telegram language_code to a supported language.
func Pick(code string) Lang {
	if strings.HasPrefix(strings.ToLower(code), "uk") {
		return UK
	}
	return EN
}

func Parse(s string) (Lang, bool) {
	l := Lang(strings.ToLower(s))
	_, ok := catalogs[l]
	return l, ok
}

// T returns the translated, fmt-formatted string; an unknown key is returned
// as is so a missing translation is visible, not fatal.
func T(l Lang, key string, args ...any) string {
	s, ok := catalogs[l][key]
	if !ok {
		return key
	}
	if len(args) == 0 {
		return s
	}
	return fmt.Sprintf(s, args...)
}

func Keys(l Lang) []string {
	out := make([]string, 0, len(catalogs[l]))
	for k := range catalogs[l] {
		out = append(out, k)
	}
	return out
}
