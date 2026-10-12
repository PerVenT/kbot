package ui

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"

	"kbot/internal/i18n"
	"kbot/internal/session"
)

type memNav struct {
	mu sync.Mutex
	m  map[string][]byte
}

func newNav() *memNav { return &memNav{m: map[string][]byte{}} }
func (n *memNav) key(tg int64, k string) string {
	return strings.Join([]string{string(rune(tg)), k}, "|")
}
func (n *memNav) PutNav(_ context.Context, tg int64, k string, b []byte) error {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.m[n.key(tg, k)] = b
	return nil
}
func (n *memNav) GetNav(_ context.Context, tg int64, k string) ([]byte, error) {
	n.mu.Lock()
	defer n.mu.Unlock()
	if b, ok := n.m[n.key(tg, k)]; ok {
		return b, nil
	}
	return nil, session.ErrNavExpired
}

type stubScreen struct {
	id   string
	view View
}

func (s stubScreen) ID() string { return s.id }
func (s stubScreen) Render(context.Context, *Env, Params) (View, error) {
	return s.view, nil
}

func env(tg int64) *Env { return &Env{TG: tg, Lang: i18n.EN} }

func TestPresentStoresTargetsAndKeepsCallbackDataShort(t *testing.T) {
	nav := newNav()
	r := NewRouter(nav)
	long := strings.Repeat("x", 300) // a namespace/pod name must never reach callback_data
	r.Register(stubScreen{"home", View{Text: "hi", Rows: [][]Button{
		{{Label: "A", Target: &Target{Screen: "pod", Params: Params{"name": long}}}, {Label: "B", Target: &Target{Screen: "nodes"}}},
		{{Label: "Docs", URL: "https://example.com"}},
	}}})
	out, err := r.Present(context.Background(), env(42), Target{Screen: "home"})
	if err != nil {
		t.Fatal(err)
	}
	if out.Text != "hi" || len(out.Keyboard) != 2 || len(out.Keyboard[0]) != 2 {
		t.Fatalf("%+v", out)
	}
	for _, row := range out.Keyboard {
		for _, k := range row {
			if len(k.Data) > 64 {
				t.Fatalf("callback_data %d bytes: %q", len(k.Data), k.Data)
			}
		}
	}
	if out.Keyboard[1][0].URL != "https://example.com" || out.Keyboard[1][0].Data != "" {
		t.Fatalf("URL button must carry no callback: %+v", out.Keyboard[1][0])
	}
	tgt, err := r.Resolve(context.Background(), 42, out.Keyboard[0][0].Data)
	if err != nil || tgt.Screen != "pod" || tgt.Params["name"] != long {
		t.Fatalf("%+v %v", tgt, err)
	}
	tgt, _ = r.Resolve(context.Background(), 42, out.Keyboard[0][1].Data)
	if tgt.Screen != "nodes" {
		t.Fatalf("second button: %+v", tgt)
	}
}

// Review Focus 1: another user pressing a button from someone else's keyboard.
func TestResolveRefusesAnotherUsersKey(t *testing.T) {
	r := NewRouter(newNav())
	r.Register(stubScreen{"home", View{Rows: [][]Button{{{Label: "A", Target: &Target{Screen: "nodes"}}}}}})
	out, _ := r.Present(context.Background(), env(1), Target{Screen: "home"})
	if _, err := r.Resolve(context.Background(), 2, out.Keyboard[0][0].Data); !errors.Is(err, ErrStale) {
		t.Fatalf("user 2 must not resolve user 1's key, got %v", err)
	}
}

func TestResolveStaleAndMalformed(t *testing.T) {
	r := NewRouter(newNav())
	r.Register(stubScreen{"home", View{Rows: [][]Button{{{Label: "A", Target: &Target{Screen: "nodes"}}}}}})
	out, _ := r.Present(context.Background(), env(1), Target{Screen: "home"})
	key := strings.Split(out.Keyboard[0][0].Data, ":")[1]
	for _, bad := range []string{"", "x", "v:", "v:" + key, "v:" + key + ":9", "v:" + key + ":-1", "v:" + key + ":a", "v:nokey:0", "w:" + key + ":0"} {
		if _, err := r.Resolve(context.Background(), 1, bad); !errors.Is(err, ErrStale) {
			t.Errorf("%q: want ErrStale, got %v", bad, err)
		}
	}
}

func TestEachPresentUsesANewKey(t *testing.T) {
	r := NewRouter(newNav())
	r.Register(stubScreen{"home", View{Rows: [][]Button{{{Label: "A", Target: &Target{Screen: "nodes"}}}}}})
	a, _ := r.Present(context.Background(), env(1), Target{Screen: "home"})
	b, _ := r.Present(context.Background(), env(1), Target{Screen: "home"})
	if a.Keyboard[0][0].Data == b.Keyboard[0][0].Data {
		t.Fatal("view keys must be unique per presentation")
	}
}

func TestUnknownScreenAndInvalidButton(t *testing.T) {
	r := NewRouter(newNav())
	if _, err := r.Render(context.Background(), env(1), Target{Screen: "nope"}); !errors.Is(err, ErrUnknownScreen) {
		t.Fatalf("got %v", err)
	}
	r.Register(stubScreen{"bad", View{Rows: [][]Button{{{Label: "dead"}}}}})
	if _, err := r.Present(context.Background(), env(1), Target{Screen: "bad"}); err == nil {
		t.Fatal("a button with neither target nor URL must be rejected")
	}
}

func TestPresentCarriesDocument(t *testing.T) {
	r := NewRouter(newNav())
	r.Register(stubScreen{"doc", View{Text: "t", Document: &File{Name: "a.txt", Data: []byte("x")}}})
	out, err := r.Present(context.Background(), env(1), Target{Screen: "doc"})
	if err != nil || out.Document == nil || out.Document.Name != "a.txt" {
		t.Fatalf("%+v %v", out, err)
	}
}
