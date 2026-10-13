package ui

import (
	"fmt"
	"html"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// Esc escapes text for Telegram's HTML parse mode.
func Esc(s string) string { return html.EscapeString(s) }

func Age(created, now time.Time) string {
	if created.IsZero() {
		return "-"
	}
	d := now.Sub(created)
	switch {
	case d < time.Minute:
		return strconv.Itoa(int(d.Seconds())) + "s"
	case d < time.Hour:
		return strconv.Itoa(int(d.Minutes())) + "m"
	case d < 48*time.Hour:
		return strconv.Itoa(int(d.Hours())) + "h"
	default:
		return strconv.Itoa(int(d.Hours()/24)) + "d"
	}
}

// Paginate returns one page (clamped to the valid range) and the page count (>= 1).
func Paginate[T any](items []T, page, size int) (out []T, cur, pages int) {
	pages = (len(items) + size - 1) / size
	if pages == 0 {
		pages = 1
	}
	cur = page
	if cur >= pages {
		cur = pages - 1
	}
	if cur < 0 {
		cur = 0
	}
	start, end := cur*size, (cur+1)*size
	if start > len(items) {
		start = len(items)
	}
	if end > len(items) {
		end = len(items)
	}
	return items[start:end], cur, pages
}

func withPage(p Params, page int) Params {
	out := Params{}
	for k, v := range p {
		out[k] = v
	}
	out["page"] = strconv.Itoa(page)
	return out
}

// PagerRow is `◀︎ n/m ▶︎`; nil when there is a single page.
func PagerRow(env *Env, screen string, p Params, cur, pages int) []Button {
	if pages <= 1 {
		return nil
	}
	var row []Button
	if cur > 0 {
		row = append(row, Button{Label: "◀︎", Target: &Target{Screen: screen, Params: withPage(p, cur-1)}})
	}
	row = append(row, Button{Label: fmt.Sprintf("%d/%d", cur+1, pages), Target: &Target{Screen: screen, Params: withPage(p, cur)}})
	if cur < pages-1 {
		row = append(row, Button{Label: "▶︎", Target: &Target{Screen: screen, Params: withPage(p, cur+1)}})
	}
	return row
}

func ConfirmView(env *Env, summary string, yes, no Target) View {
	return View{Text: summary, Rows: [][]Button{{
		{Label: env.T("confirm.yes"), Target: &yes},
		{Label: env.T("confirm.no"), Target: &no},
	}}}
}

// BackRow is the footer of a screen: "Back" and "Home" side by side.
func BackRow(env *Env, to Target) []Button {
	return []Button{
		{Label: env.T("btn.back"), Target: &to},
		{Label: env.T("btn.home"), Target: &Target{Screen: "home"}},
	}
}

// Pair lays buttons out two per row (an odd last one takes the full row), so
// menus look the same everywhere.
func Pair(buttons ...Button) [][]Button {
	var rows [][]Button
	for i := 0; i < len(buttons); i += 2 {
		end := i + 2
		if end > len(buttons) {
			end = len(buttons)
		}
		rows = append(rows, buttons[i:end])
	}
	return rows
}

func HomeRow(env *Env) []Button {
	return []Button{{Label: env.T("btn.home"), Target: &Target{Screen: "home"}}}
}

// MinBubbleRunes is how wide a message must be for its inline keyboard to use
// the full chat width: Telegram sizes the keyboard to the message bubble, so a
// short text would otherwise squeeze the buttons into a narrow column.
const MinBubbleRunes = 40

// PadWidth appends an invisible line (braille blanks) when no line of text is
// MinBubbleRunes wide, so the bubble, and with it the keyboard, stays wide.
func PadWidth(text string) string {
	for _, line := range strings.Split(text, "\n") {
		if utf8.RuneCountInString(line) >= MinBubbleRunes {
			return text
		}
	}
	return text + "\n" + strings.Repeat("\u2800", MinBubbleRunes)
}
