package logstream

import (
	"context"
	"errors"
	"io"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"
)

type fakeClock struct {
	tick   chan time.Time
	mu     sync.Mutex
	afters map[time.Duration]chan time.Time
}

func newClock() *fakeClock {
	return &fakeClock{tick: make(chan time.Time, 1), afters: map[time.Duration]chan time.Time{}}
}
func (c *fakeClock) NewTicker(time.Duration) (<-chan time.Time, func()) { return c.tick, func() {} }
func (c *fakeClock) After(d time.Duration) <-chan time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	ch := make(chan time.Time, 1)
	c.afters[d] = ch
	return ch
}

// fire releases a pending After(d), waiting briefly until the stream asked for it.
func (c *fakeClock) fire(t *testing.T, d time.Duration) {
	t.Helper()
	for i := 0; i < 200; i++ {
		c.mu.Lock()
		ch := c.afters[d]
		c.mu.Unlock()
		if ch != nil {
			ch <- time.Now()
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("After(%v) was never requested", d)
}

type fakeEditor struct {
	edits chan string
	dones chan Reason
	mu    sync.Mutex
	errs  []error // returned by successive Edit calls
}

func newEditor() *fakeEditor {
	return &fakeEditor{edits: make(chan string, 64), dones: make(chan Reason, 4)}
}
func (e *fakeEditor) Edit(_ context.Context, text string) error {
	e.edits <- text
	e.mu.Lock()
	defer e.mu.Unlock()
	if len(e.errs) > 0 {
		err := e.errs[0]
		e.errs = e.errs[1:]
		return err
	}
	return nil
}
func (e *fakeEditor) Done(_ context.Context, r Reason) { e.dones <- r }

// tickUntilEdit ticks until the stream has consumed the pending lines and edited.
func tickUntilEdit(t *testing.T, clk *fakeClock, ed *fakeEditor) string {
	t.Helper()
	for i := 0; i < 100; i++ {
		select {
		case clk.tick <- time.Now():
		default:
		}
		select {
		case s := <-ed.edits:
			return s
		case <-time.After(20 * time.Millisecond):
		}
	}
	t.Fatal("no edit happened")
	return ""
}

func expectNoEdit(t *testing.T, clk *fakeClock, ed *fakeEditor) {
	t.Helper()
	for i := 0; i < 3; i++ {
		select {
		case clk.tick <- time.Now():
		default:
		}
		select {
		case s := <-ed.edits:
			t.Fatalf("unexpected edit: %q", s)
		case <-time.After(30 * time.Millisecond):
		}
	}
}

func expectDone(t *testing.T, ed *fakeEditor, want Reason) {
	t.Helper()
	select {
	case got := <-ed.dones:
		if got != want {
			t.Fatalf("done reason %v, want %v", got, want)
		}
	case <-time.After(2 * time.Second):
		t.Fatalf("Done(%v) never called", want)
	}
}

func TestEditsOnlyWhenTextChanged(t *testing.T) {
	clk, ed := newClock(), newEditor()
	m := NewManager(5, 3*time.Second, 5*time.Minute, clk)
	pr, pw := io.Pipe()
	if err := m.Start(1, pr, ed); err != nil {
		t.Fatal(err)
	}
	_, _ = pw.Write([]byte("a\nb\n"))
	if got := tickUntilEdit(t, clk, ed); got != "<pre>a\nb</pre>" {
		t.Fatalf("%q", got)
	}
	expectNoEdit(t, clk, ed) // nothing new -> no Telegram call
	_, _ = pw.Write([]byte("c\n"))
	if got := tickUntilEdit(t, clk, ed); got != "<pre>a\nb\nc</pre>" {
		t.Fatalf("%q", got)
	}
	m.Stop(1)
	expectDone(t, ed, ReasonStopped)
}

// Review Focus 2: log text is untrusted and Telegram's message limit is hard.
func TestRenderEscapesAndTruncatesAfterEscaping(t *testing.T) {
	out := Render([]string{"<script>alert(1)</script> & </pre>"})
	if strings.Contains(out, "<script>") || !strings.Contains(out, "&lt;script&gt;") || !strings.HasPrefix(out, "<pre>") || !strings.HasSuffix(out, "</pre>") {
		t.Fatalf("%q", out)
	}
	var lines []string
	for i := 0; i < 40; i++ {
		lines = append(lines, strings.Repeat("&<>", 100)) // 300 chars -> 1200+ escaped each
	}
	out = Render(lines)
	if n := utf8.RuneCountInString(out); n > 4096 {
		t.Fatalf("rendered %d runes, over the 4096 limit", n)
	}
	if strings.Contains(strings.ReplaceAll(strings.ReplaceAll(strings.ReplaceAll(out, "&amp;", ""), "&lt;", ""), "&gt;", ""), "&") {
		t.Fatal("an entity was cut in half")
	}
	if got := Render([]string{""}); got == "<pre></pre>" {
		t.Fatal("a message with empty text is rejected by Telegram")
	}
}

func TestRingBufferKeepsLast40Lines(t *testing.T) {
	clk, ed := newClock(), newEditor()
	m := NewManager(5, time.Second, time.Minute, clk)
	pr, pw := io.Pipe()
	_ = m.Start(1, pr, ed)
	for i := 0; i < 100; i++ {
		_, _ = pw.Write([]byte("line-" + string(rune('A'+i%26)) + "\n"))
	}
	var got string
	for i := 0; i < 20; i++ { // wait until the final line is in
		got = tickUntilEdit(t, clk, ed)
		if strings.HasSuffix(got, "line-"+string(rune('A'+99%26))+"</pre>") {
			break
		}
	}
	if n := strings.Count(got, "\n") + 1; n != 40 {
		t.Fatalf("buffer holds %d lines, want 40", n)
	}
	m.Stop(1)
}

func TestAutostopAfterMaxDuration(t *testing.T) {
	clk, ed := newClock(), newEditor()
	m := NewManager(5, 3*time.Second, 5*time.Minute, clk)
	pr, pw := io.Pipe()
	_ = m.Start(1, pr, ed)
	clk.fire(t, 5*time.Minute)
	expectDone(t, ed, ReasonTimeout)
	if _, err := pw.Write([]byte("x\n")); err == nil {
		t.Fatal("source must be closed after autostop")
	}
	if m.Active() != 0 {
		t.Fatalf("active=%d", m.Active())
	}
}

func TestNewStreamReplacesUsersOldOne(t *testing.T) {
	clk := newClock()
	m := NewManager(5, time.Second, time.Minute, clk)
	ed1, ed2 := newEditor(), newEditor()
	pr1, _ := io.Pipe()
	pr2, _ := io.Pipe()
	_ = m.Start(1, pr1, ed1)
	_ = m.Start(1, pr2, ed2)
	expectDone(t, ed1, ReasonStopped)
	if m.Active() != 1 {
		t.Fatalf("active=%d, want 1 (one stream per user)", m.Active())
	}
	m.Stop(1)
	expectDone(t, ed2, ReasonStopped)
}

func TestBotWideLimit(t *testing.T) {
	m := NewManager(1, time.Second, time.Minute, newClock())
	pr1, _ := io.Pipe()
	if err := m.Start(1, pr1, newEditor()); err != nil {
		t.Fatal(err)
	}
	pr2, pw2 := io.Pipe()
	if err := m.Start(2, pr2, newEditor()); !errors.Is(err, ErrTooMany) {
		t.Fatalf("got %v", err)
	}
	if _, err := pw2.Write([]byte("x")); err == nil {
		t.Fatal("rejected source must be closed")
	}
	pr3, _ := io.Pipe()
	if err := m.Start(1, pr3, newEditor()); err != nil {
		t.Fatalf("a user replacing their own stream is not a new stream: %v", err)
	}
	m.Stop(1)
}

func TestRetryAfterPausesEditing(t *testing.T) {
	clk, ed := newClock(), newEditor()
	ed.errs = []error{RetryAfter{D: 7 * time.Second}}
	m := NewManager(5, time.Second, time.Minute, clk)
	pr, pw := io.Pipe()
	_ = m.Start(1, pr, ed)
	_, _ = pw.Write([]byte("a\n"))
	first := tickUntilEdit(t, clk, ed) // attempt that gets a 429
	expectNoEdit(t, clk, ed)           // paused: the stream waits for After(7s)
	clk.fire(t, 7*time.Second)
	if again := tickUntilEdit(t, clk, ed); again != first {
		t.Fatalf("after the pause the same text must be retried: %q vs %q", again, first)
	}
	m.Stop(1)
}

func TestEOFFlushesAndFinishes(t *testing.T) {
	clk, ed := newClock(), newEditor()
	m := NewManager(5, time.Hour, time.Hour, clk)
	pr, pw := io.Pipe()
	_ = m.Start(1, pr, ed)
	_, _ = pw.Write([]byte("last words\n"))
	_ = pw.Close()
	select {
	case got := <-ed.edits:
		if got != "<pre>last words</pre>" {
			t.Fatalf("%q", got)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("final flush missing")
	}
	expectDone(t, ed, ReasonEOF)
}

func TestFatalEditErrorStopsTheStream(t *testing.T) {
	clk, ed := newClock(), newEditor()
	ed.errs = []error{errors.New("message to edit not found")}
	m := NewManager(5, time.Second, time.Minute, clk)
	pr, pw := io.Pipe()
	_ = m.Start(1, pr, ed)
	_, _ = pw.Write([]byte("a\n"))
	_ = tickUntilEdit(t, clk, ed)
	expectDone(t, ed, ReasonError)
}
