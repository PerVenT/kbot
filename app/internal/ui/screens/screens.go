package screens

import (
	"context"

	"kbot/internal/ui"
)

// renderFn is the shape of every screen body.
type renderFn func(ctx context.Context, env *ui.Env, p ui.Params) (ui.View, error)

type screen struct {
	id string
	fn renderFn
}

func (s screen) ID() string { return s.id }
func (s screen) Render(ctx context.Context, env *ui.Env, p ui.Params) (ui.View, error) {
	return s.fn(ctx, env, p)
}

var registry []ui.Screen

// add is called from init() in each screen file.
func add(id string, fn renderFn) { registry = append(registry, screen{id, fn}) }

// Register adds every screen of this package to the router.
func Register(r *ui.Router) {
	for _, s := range registry {
		r.Register(s)
	}
}

func target(screen string, kv ...string) *ui.Target {
	p := ui.Params{}
	for i := 0; i+1 < len(kv); i += 2 {
		p[kv[i]] = kv[i+1]
	}
	return &ui.Target{Screen: screen, Params: p}
}

func btn(label, screen string, kv ...string) ui.Button {
	return ui.Button{Label: label, Target: target(screen, kv...)}
}
