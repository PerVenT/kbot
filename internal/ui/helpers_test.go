package ui

import (
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

func TestPaginate(t *testing.T) {
	items := make([]int, 25)
	for i := range items {
		items[i] = i
	}
	page, cur, pages := Paginate(items, 0, 10)
	if len(page) != 10 || cur != 0 || pages != 3 {
		t.Fatalf("%d %d %d", len(page), cur, pages)
	}
	page, cur, _ = Paginate(items, 2, 10)
	if len(page) != 5 || cur != 2 || page[0] != 20 {
		t.Fatalf("last page: %v", page)
	}
	_, cur, _ = Paginate(items, 99, 10) // out of range clamps to the last page
	if cur != 2 {
		t.Fatalf("clamp high: %d", cur)
	}
	_, cur, _ = Paginate(items, -5, 10)
	if cur != 0 {
		t.Fatalf("clamp low: %d", cur)
	}
	page, cur, pages = Paginate([]int{}, 0, 10)
	if len(page) != 0 || cur != 0 || pages != 1 {
		t.Fatalf("empty: %v %d %d", page, cur, pages)
	}
}

func TestPagerRow(t *testing.T) {
	e := env(1)
	if row := PagerRow(e, "nodes", nil, 0, 1); row != nil {
		t.Fatal("single page needs no pager")
	}
	row := PagerRow(e, "nodes", Params{"ns": "dev"}, 1, 3)
	if len(row) != 3 || row[0].Label != "◀︎" || row[1].Label != "2/3" || row[2].Label != "▶︎" {
		t.Fatalf("%+v", row)
	}
	if row[0].Target.Params["page"] != "0" || row[2].Target.Params["page"] != "2" || row[0].Target.Params["ns"] != "dev" {
		t.Fatalf("targets: %+v %+v", row[0].Target, row[2].Target)
	}
	first := PagerRow(e, "nodes", nil, 0, 3)
	if len(first) != 2 || first[0].Label != "1/3" {
		t.Fatalf("first page has no back arrow: %+v", first)
	}
}

func TestConfirmView(t *testing.T) {
	v := ConfirmView(env(1), "Restart <web>?", Target{Screen: "restart.do"}, Target{Screen: "workload"})
	if v.Text != "Restart <web>?" || len(v.Rows) != 1 || len(v.Rows[0]) != 2 {
		t.Fatalf("%+v", v)
	}
	if v.Rows[0][0].Target.Screen != "restart.do" || v.Rows[0][1].Target.Screen != "workload" {
		t.Fatalf("%+v", v.Rows[0])
	}
}

func TestEscAndAge(t *testing.T) {
	if got := Esc(`<b>&"x"</b>`); got != "&lt;b&gt;&amp;&#34;x&#34;&lt;/b&gt;" {
		t.Fatalf("%q", got)
	}
	now := time.Unix(100000, 0)
	for d, want := range map[time.Duration]string{
		30 * time.Second: "30s", 5 * time.Minute: "5m", 3 * time.Hour: "3h", 50 * time.Hour: "2d",
	} {
		if got := Age(now.Add(-d), now); got != want {
			t.Errorf("Age(-%v) = %q, want %q", d, got, want)
		}
	}
	if got := Age(time.Time{}, now); got != "-" {
		t.Fatalf("zero time: %q", got)
	}
}

func TestParams(t *testing.T) {
	p := Params{"page": "3", "bad": "x"}
	if p.Get("page") != "3" || p.Get("none") != "" {
		t.Fatal("Get")
	}
	if p.Int("page", 0) != 3 || p.Int("bad", 7) != 7 || p.Int("none", 9) != 9 {
		t.Fatal("Int")
	}
	var nilP Params
	if nilP.Get("x") != "" || nilP.Int("x", 1) != 1 {
		t.Fatal("nil Params must be safe")
	}
}

func TestPairChunksTwoPerRow(t *testing.T) {
	mk := func(n int) []Button {
		var out []Button
		for i := 0; i < n; i++ {
			out = append(out, Button{Label: string(rune('a' + i)), Target: &Target{Screen: "x"}})
		}
		return out
	}
	for n, want := range map[int][]int{0: nil, 1: {1}, 2: {2}, 3: {2, 1}, 5: {2, 2, 1}} {
		rows := Pair(mk(n)...)
		if len(rows) != len(want) {
			t.Fatalf("n=%d: %d rows, want %d", n, len(rows), len(want))
		}
		for i, r := range rows {
			if len(r) != want[i] {
				t.Fatalf("n=%d row %d has %d buttons, want %d", n, i, len(r), want[i])
			}
		}
	}
}

func TestBackRowIsBackAndHomeSideBySide(t *testing.T) {
	row := BackRow(env(1), Target{Screen: "pods"})
	if len(row) != 2 || row[0].Target.Screen != "pods" || row[1].Target.Screen != "home" {
		t.Fatalf("%+v", row)
	}
}

func TestPadWidthWidensShortTextOnly(t *testing.T) {
	short := PadWidth("Home")
	if !strings.HasPrefix(short, "Home\n") || utf8.RuneCountInString(short) < MinBubbleRunes {
		t.Fatalf("short text must get an invisible spacer line, got %q", short)
	}
	if strings.TrimSpace(strings.ReplaceAll(short, "\u2800", "")) != "Home" {
		t.Fatalf("the spacer must be invisible, got %q", short)
	}
	wide := strings.Repeat("x", MinBubbleRunes)
	if PadWidth(wide) != wide {
		t.Fatal("text that is already wide must stay untouched")
	}
	multi := "a\n" + wide
	if PadWidth(multi) != multi {
		t.Fatal("any wide line is enough")
	}
}
