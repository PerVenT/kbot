package logstream

import (
	"bufio"
	"context"
	"errors"
	"io"
	"strings"
	"sync"
	"time"

	"kbot/internal/textfit"
)

type Reason int

const (
	ReasonStopped Reason = iota
	ReasonTimeout
	ReasonEOF
	ReasonError
)

var ErrTooMany = errors.New("logstream: too many live streams")

// RetryAfter is returned by an Editor when Telegram answers 429.
type RetryAfter struct{ D time.Duration }

func (e RetryAfter) Error() string { return "rate limited, retry after " + e.D.String() }

// Editor updates the Telegram message that shows the stream.
type Editor interface {
	Edit(ctx context.Context, html string) error
	Done(ctx context.Context, r Reason)
}

type Clock interface {
	NewTicker(d time.Duration) (<-chan time.Time, func())
	After(d time.Duration) <-chan time.Time
}

type RealClock struct{}

func (RealClock) NewTicker(d time.Duration) (<-chan time.Time, func()) {
	t := time.NewTicker(d)
	return t.C, t.Stop
}
func (RealClock) After(d time.Duration) <-chan time.Time { return time.After(d) }

const (
	maxLines  = 40
	maxRunes  = 4096
	wrapRunes = len("<pre></pre>")
)

// Render is the message body for the buffered lines: escaped, wrapped in
// <pre>, and cut from the front so the escaped text fits Telegram's limit.
func Render(lines []string) string {
	body, _ := textfit.Tail(strings.Join(lines, "\n"), maxRunes-wrapRunes)
	if strings.TrimSpace(body) == "" {
		body = "…" // Telegram rejects a message whose text is empty
	}
	return "<pre>" + body + "</pre>"
}

var errStopped = errors.New("stopped")

type stream struct {
	cancel context.CancelCauseFunc
	done   chan struct{}
}

type Manager struct {
	max      int
	interval time.Duration
	maxDur   time.Duration
	clock    Clock

	mu      sync.Mutex
	streams map[int64]*stream
}

func NewManager(maxStreams int, interval, maxDuration time.Duration, clk Clock) *Manager {
	return &Manager{max: maxStreams, interval: interval, maxDur: maxDuration, clock: clk, streams: map[int64]*stream{}}
}

func (m *Manager) Active() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.streams)
}

// Start begins streaming src into ed. One stream per user: an existing one
// is stopped first (and does not count against the bot-wide limit).
func (m *Manager) Start(tg int64, src io.ReadCloser, ed Editor) error {
	m.mu.Lock()
	old := m.streams[tg]
	if old == nil && len(m.streams) >= m.max {
		m.mu.Unlock()
		_ = src.Close()
		return ErrTooMany
	}
	ctx, cancel := context.WithCancelCause(context.Background())
	s := &stream{cancel: cancel, done: make(chan struct{})}
	m.streams[tg] = s
	m.mu.Unlock()

	if old != nil {
		old.cancel(errStopped)
		<-old.done
	}
	go m.run(ctx, tg, s, src, ed)
	return nil
}

func (m *Manager) Stop(tg int64) {
	m.mu.Lock()
	s := m.streams[tg]
	m.mu.Unlock()
	if s != nil {
		s.cancel(errStopped)
	}
}

func (m *Manager) run(ctx context.Context, tg int64, s *stream, src io.ReadCloser, ed Editor) {
	defer close(s.done)
	defer func() {
		m.mu.Lock()
		if m.streams[tg] == s {
			delete(m.streams, tg)
		}
		m.mu.Unlock()
	}()

	var (
		mu    sync.Mutex
		lines []string
		dirty bool
	)
	eof := make(chan error, 1)
	go func() {
		sc := bufio.NewScanner(src)
		sc.Buffer(make([]byte, 64*1024), 1<<20)
		for sc.Scan() {
			mu.Lock()
			lines = append(lines, sc.Text())
			if len(lines) > maxLines {
				lines = lines[len(lines)-maxLines:]
			}
			dirty = true
			mu.Unlock()
		}
		eof <- sc.Err()
	}()

	ticks, stopTicks := m.clock.NewTicker(m.interval)
	defer stopTicks()
	deadline := m.clock.After(m.maxDur)

	last := ""
	// flush edits the message when there is something new. It returns how long
	// to pause (Telegram 429) or fatal=true when the message cannot be edited.
	flush := func() (wait time.Duration, fatal bool) {
		mu.Lock()
		if !dirty {
			mu.Unlock()
			return 0, false
		}
		text := Render(lines)
		dirty = false
		mu.Unlock()
		if text == last {
			return 0, false
		}
		err := ed.Edit(ctx, text)
		var ra RetryAfter
		switch {
		case err == nil:
			last = text
			return 0, false
		case errors.As(err, &ra):
			mu.Lock()
			dirty = true // the same text is retried after the pause
			mu.Unlock()
			return ra.D, false
		default:
			return 0, true
		}
	}

	reason := ReasonStopped
loop:
	for {
		select {
		case <-ctx.Done():
			break loop
		case <-deadline:
			reason = ReasonTimeout
			break loop
		case err := <-eof:
			if _, fatal := flush(); fatal || (err != nil && ctx.Err() == nil) {
				reason = ReasonError
			} else {
				reason = ReasonEOF
			}
			break loop
		case <-ticks:
			wait, fatal := flush()
			if fatal {
				reason = ReasonError
				break loop
			}
			if wait > 0 {
				select {
				case <-m.clock.After(wait):
				case <-ctx.Done():
					break loop
				case <-deadline:
					reason = ReasonTimeout
					break loop
				}
			}
		}
	}
	_ = src.Close() // also ends the underlying HTTP stream
	ed.Done(context.Background(), reason)
}
