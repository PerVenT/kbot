package bot

import (
	"errors"
	"strings"
	"testing"
	"time"

	telebot "gopkg.in/telebot.v4"

	"kbot/internal/logstream"
	"kbot/internal/ui"
)

func TestMarkupConvertsKeysAndURLs(t *testing.T) {
	m := markup([][]ui.Key{
		{{Label: "A", Data: "v:k:0"}, {Label: "B", Data: "v:k:1"}},
		{{Label: "Open", URL: "https://example.com"}},
	})
	if len(m.InlineKeyboard) != 2 || len(m.InlineKeyboard[0]) != 2 {
		t.Fatalf("%+v", m)
	}
	if b := m.InlineKeyboard[0][0]; b.Text != "A" || b.Data != "v:k:0" || b.URL != "" {
		t.Fatalf("%+v", b)
	}
	if b := m.InlineKeyboard[1][0]; b.URL != "https://example.com" || b.Data != "" {
		t.Fatalf("%+v", b)
	}
}

func TestMapEditErr(t *testing.T) {
	if mapEditErr(nil) != nil || mapEditErr(telebot.ErrSameMessageContent) != nil {
		t.Fatal("no-op edits are not errors")
	}
	err := mapEditErr(telebot.FloodError{RetryAfter: 7})
	var ra logstream.RetryAfter
	if !errors.As(err, &ra) || ra.D != 7*time.Second {
		t.Fatalf("429 must become RetryAfter: %v", err)
	}
	boom := errors.New("boom")
	if mapEditErr(boom) != boom {
		t.Fatal("other errors pass through")
	}
}

func TestRedactHidesTheBotToken(t *testing.T) {
	tok := "123456:ABC-secret"
	got := redact(`Post "https://api.telegram.org/bot123456:ABC-secret/getMe": dial tcp: lookup failed`, tok)
	if got == "" || strings.Contains(got, tok) {
		t.Fatalf("token leaked: %q", got)
	}
	if redact("nothing here", "") != "nothing here" {
		t.Fatal("empty token must be a no-op")
	}
}
