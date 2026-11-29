package ui

import (
	"context"
	"crypto/rand"
	"encoding/base32"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"kbot/internal/session"
)

var (
	ErrStale         = errors.New("ui: screen is stale")
	ErrUnknownScreen = errors.New("ui: unknown screen")
)

type NavStore interface {
	PutNav(ctx context.Context, tg int64, viewKey string, blob []byte) error
	GetNav(ctx context.Context, tg int64, viewKey string) ([]byte, error)
}

type Key struct {
	Label string
	Data  string // callback_data: v:<viewKey>:<idx>
	URL   string
}

type Rendered struct {
	Text     string
	Keyboard [][]Key
	Document *File
}

type Router struct {
	screens map[string]Screen
	nav     NavStore
	newKey  func() string
}

func NewRouter(nav NavStore) *Router {
	return &Router{screens: map[string]Screen{}, nav: nav, newKey: randomKey}
}

var keyEnc = base32.StdEncoding.WithPadding(base32.NoPadding)

func randomKey() string {
	b := make([]byte, 6)
	if _, err := rand.Read(b); err != nil {
		panic(err) // no entropy: nothing sane to do
	}
	return strings.ToLower(keyEnc.EncodeToString(b))
}

func (r *Router) Register(s Screen) { r.screens[s.ID()] = s }

// Render runs a screen without touching the nav store (used by tests and by
// screens that compose other screens).
func (r *Router) Render(ctx context.Context, env *Env, t Target) (View, error) {
	s, ok := r.screens[t.Screen]
	if !ok {
		return View{}, fmt.Errorf("%w: %q", ErrUnknownScreen, t.Screen)
	}
	return s.Render(ctx, env, t.Params)
}

// Present renders a screen and stores its button targets under a fresh key.
// callback_data only ever holds v:<key>:<idx>, so Telegram's 64-byte limit
// cannot be hit by long names.
func (r *Router) Present(ctx context.Context, env *Env, t Target) (Rendered, error) {
	v, err := r.Render(ctx, env, t)
	if err != nil {
		return Rendered{}, err
	}
	key := r.newKey()
	var targets []Target
	out := Rendered{Text: v.Text, Document: v.Document}
	for _, row := range v.Rows {
		var krow []Key
		for _, b := range row {
			switch {
			case b.Target != nil:
				krow = append(krow, Key{Label: b.Label, Data: fmt.Sprintf("v:%s:%d", key, len(targets))})
				targets = append(targets, *b.Target)
			case b.URL != "":
				krow = append(krow, Key{Label: b.Label, URL: b.URL})
			default:
				return Rendered{}, fmt.Errorf("ui: button %q has neither target nor url", b.Label)
			}
		}
		if len(krow) > 0 {
			out.Keyboard = append(out.Keyboard, krow)
		}
	}
	if len(targets) > 0 {
		blob, err := json.Marshal(targets)
		if err != nil {
			return Rendered{}, err
		}
		if err := r.nav.PutNav(ctx, env.TG, key, blob); err != nil {
			return Rendered{}, err
		}
	}
	return out, nil
}

// Resolve maps callback_data back to a Target. The key is looked up under the
// pressing user's id, so a foreign or old key is simply ErrStale.
func (r *Router) Resolve(ctx context.Context, tg int64, data string) (Target, error) {
	parts := strings.Split(data, ":")
	if len(parts) != 3 || parts[0] != "v" || parts[1] == "" {
		return Target{}, ErrStale
	}
	idx, err := strconv.Atoi(parts[2])
	if err != nil || idx < 0 {
		return Target{}, ErrStale
	}
	blob, err := r.nav.GetNav(ctx, tg, parts[1])
	if errors.Is(err, session.ErrNavExpired) {
		return Target{}, ErrStale
	}
	if err != nil {
		return Target{}, err
	}
	var targets []Target
	if err := json.Unmarshal(blob, &targets); err != nil || idx >= len(targets) {
		return Target{}, ErrStale
	}
	return targets[idx], nil
}
