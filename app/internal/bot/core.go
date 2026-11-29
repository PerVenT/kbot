package bot

import (
	"context"
	"errors"
	"log/slog"

	"kbot/internal/auth"
	"kbot/internal/i18n"
	"kbot/internal/k8s"
	"kbot/internal/oidc"
	"kbot/internal/session"
	"kbot/internal/ui"
)

// compile-time proof that the real Kubernetes service fits the UI.
var _ ui.Cluster = (*k8s.Service)(nil)

type Auth interface {
	Allowed(tg int64) bool
	Token(ctx context.Context, tg int64) (string, error)
	ForceRefresh(ctx context.Context, tg int64) (string, error)
	Session(ctx context.Context, tg int64) (*session.Session, error)
	StartLogin(ctx context.Context, tg int64) (*oidc.DeviceAuth, <-chan auth.LoginResult, error)
	CancelLogin(tg int64)
	Logout(ctx context.Context, tg int64) error
}

type Prefs interface {
	Lang(ctx context.Context, tg int64) (string, error)
	SetLang(ctx context.Context, tg int64, lang string) error
}

type Authorizer interface {
	Can(ctx context.Context, tg int64, token string, act k8s.Action) (bool, string, error)
	Check(ctx context.Context, token string, act k8s.Action) (bool, string, error)
}

type LiveStarter func(ctx context.Context, tg int64, token, ns, pod, container string) error

type User struct {
	ID       int64
	LangCode string
}

// Reply is what the Telegram adapter must show. An empty Rendered.Text means
// "only answer the callback with Notice".
type Reply struct {
	Rendered ui.Rendered
	Notice   string
	Edit     bool
}

type Core struct {
	Auth      Auth
	Prefs     Prefs
	Router    *ui.Router
	Cluster   ui.Cluster
	Authz     Authorizer
	StartLive LiveStarter
	StopLive  func(tg int64)
	OnLogin   func(u User, res auth.LoginResult)

	LogTail    int64
	LogFileMax int64
	Log        *slog.Logger
}

// screens usable before there is a session.
var noSessionScreens = map[string]bool{"login": true, "login.begin": true, "login.cancel": true, "notice": true}

var home = ui.Target{Screen: "home"}

func (c *Core) lang(ctx context.Context, u User) i18n.Lang {
	if v, err := c.Prefs.Lang(ctx, u.ID); err == nil && v != "" {
		if l, ok := i18n.Parse(v); ok {
			return l
		}
	}
	return i18n.Pick(u.LangCode)
}

func (c *Core) Start(ctx context.Context, u User) (Reply, error) {
	return c.present(ctx, u, home, false, "")
}

func (c *Core) Callback(ctx context.Context, u User, data string) (Reply, error) {
	if !c.Auth.Allowed(u.ID) {
		return c.denied(u), nil
	}
	t, err := c.Router.Resolve(ctx, u.ID, data)
	switch {
	case errors.Is(err, ui.ErrStale):
		lang := c.lang(ctx, u)
		return c.present(ctx, u, home, true, i18n.T(lang, "err.stale"))
	case err != nil:
		c.Log.Error("nav lookup failed", "tg_id", u.ID, "error", err.Error())
		return Reply{Notice: i18n.T(c.lang(ctx, u), "err.temp")}, nil
	}
	return c.present(ctx, u, t, true, "")
}

func (c *Core) denied(u User) Reply {
	c.Log.Warn("access denied", "tg_id", u.ID)
	return Reply{Rendered: ui.Rendered{Text: i18n.T(i18n.Pick(u.LangCode), "access.denied", u.ID)}}
}

func (c *Core) present(ctx context.Context, u User, t ui.Target, edit bool, notice string) (Reply, error) {
	if !c.Auth.Allowed(u.ID) {
		return c.denied(u), nil
	}
	env := &ui.Env{TG: u.ID, Lang: c.lang(ctx, u), LogTailDefault: c.LogTail, LogFileMax: c.LogFileMax}

	token, err := c.Auth.Token(ctx, u.ID)
	switch {
	case err == nil:
		sess, serr := c.Auth.Session(ctx, u.ID)
		if serr != nil {
			return c.fail(ctx, u, env, serr, edit), nil
		}
		env.Username, env.Groups = sess.Username, sess.Groups
	case errors.Is(err, session.ErrNoSession):
		token = ""
		if !noSessionScreens[t.Screen] {
			t = ui.Target{Screen: "login"}
		}
	default:
		return c.fail(ctx, u, env, err, edit), nil // fail closed
	}

	c.bind(env, u, token)
	r, err := c.Router.Present(ctx, env, t)
	if err != nil && token != "" && k8s.IsUnauthorized(err) {
		r, err = c.afterUnauthorized(ctx, u, env, t)
	}
	if err != nil {
		return c.fail(ctx, u, env, err, edit), nil
	}
	return Reply{Rendered: r, Notice: notice, Edit: edit}, nil
}

// afterUnauthorized: the apiserver rejected the token. Refresh once and retry;
// if that still fails the session is over.
func (c *Core) afterUnauthorized(ctx context.Context, u User, env *ui.Env, t ui.Target) (ui.Rendered, error) {
	tok, err := c.Auth.ForceRefresh(ctx, u.ID)
	if err == nil {
		c.bind(env, u, tok)
		r, perr := c.Router.Present(ctx, env, t)
		if perr == nil || !k8s.IsUnauthorized(perr) {
			return r, perr
		}
	} else if !errors.Is(err, session.ErrNoSession) {
		return ui.Rendered{}, err // transient: keep the session
	}
	c.stopLive(u.ID)
	_ = c.Auth.Logout(ctx, u.ID)
	c.bind(env, u, "")
	return c.Router.Present(ctx, env, ui.Target{Screen: "login"})
}

// fail turns an error into a safe message. Unknown errors are logged and shown
// as a generic temporary error: no internal detail reaches the chat.
func (c *Core) fail(ctx context.Context, u User, env *ui.Env, err error, edit bool) Reply {
	var text string
	if k8s.IsForbidden(err) {
		text = env.T("err.denied", ui.Esc(k8s.StatusMessage(err)))
	} else {
		c.Log.Error("request failed", "tg_id", u.ID, "error", err.Error())
		text = env.T("err.temp")
	}
	if r, perr := c.Router.Present(ctx, env, ui.Target{Screen: "notice", Params: ui.Params{"text": text}}); perr == nil {
		return Reply{Rendered: r, Edit: edit}
	}
	// the nav store itself is down: no keyboard, plain text
	if edit {
		return Reply{Notice: env.T("err.temp")}
	}
	return Reply{Rendered: ui.Rendered{Text: text}}
}

// LoginOutcome builds the message for a finished (or failed) device login.
// ok=false means "say nothing" (the user cancelled).
func (c *Core) LoginOutcome(ctx context.Context, u User, res auth.LoginResult) (Reply, bool) {
	if errors.Is(res.Err, auth.ErrCancelled) {
		return Reply{}, false
	}
	rep, _ := c.present(ctx, u, home, false, "")
	if res.Err != nil {
		key := "login.error"
		switch {
		case errors.Is(res.Err, oidc.ErrDenied):
			key = "login.denied"
		case errors.Is(res.Err, oidc.ErrExpired):
			key = "login.expired"
		}
		rep.Rendered.Text = i18n.T(c.lang(ctx, u), key) + "\n\n" + rep.Rendered.Text
	}
	return rep, true
}

// stopLive ends the user's live log stream; it must not outlive the session.
func (c *Core) stopLive(tg int64) {
	if c.StopLive != nil {
		c.StopLive(tg)
	}
}

func (c *Core) auditFn(u User, username string) func(action, resource string, err error) {
	return func(action, resource string, err error) {
		attrs := []any{"tg_id", u.ID, "username", username, "action", action, "resource", resource, "result", "ok"}
		if err != nil {
			attrs[9] = "error"
			attrs = append(attrs, "error", err.Error())
		}
		c.Log.Info("audit", attrs...)
	}
}

// ---- per-interaction bindings ----

func (c *Core) bind(env *ui.Env, u User, token string) {
	env.Token = token
	env.Cluster = c.Cluster
	env.Authz = boundAuthz{c: c, tg: u.ID, token: token}
	env.Login = boundLogin{c: c, u: u}
	env.Account = boundAccount{c: c, tg: u.ID}
	env.Logs = boundLogs{c: c, tg: u.ID, token: token}
	env.Audit = c.auditFn(u, env.Username)
}

type boundAuthz struct {
	c     *Core
	tg    int64
	token string
}

func (b boundAuthz) Can(ctx context.Context, act k8s.Action) bool {
	ok, _, err := b.c.Authz.Can(ctx, b.tg, b.token, act)
	return err == nil && ok // an unanswerable question hides the button
}

func (b boundAuthz) Check(ctx context.Context, act k8s.Action) (bool, string, error) {
	return b.c.Authz.Check(ctx, b.token, act)
}

type boundLogin struct {
	c *Core
	u User
}

func (b boundLogin) Begin(ctx context.Context) (*oidc.DeviceAuth, error) {
	da, ch, err := b.c.Auth.StartLogin(ctx, b.u.ID)
	if err != nil {
		return nil, err
	}
	go func() {
		res := <-ch
		if b.c.OnLogin != nil {
			b.c.OnLogin(b.u, res)
		}
	}()
	return da, nil
}

func (b boundLogin) Cancel() { b.c.Auth.CancelLogin(b.u.ID) }

type boundAccount struct {
	c  *Core
	tg int64
}

func (b boundAccount) Logout(ctx context.Context) error {
	b.c.stopLive(b.tg)
	return b.c.Auth.Logout(ctx, b.tg)
}
func (b boundAccount) SetLang(ctx context.Context, l i18n.Lang) error {
	return b.c.Prefs.SetLang(ctx, b.tg, string(l))
}

type boundLogs struct {
	c     *Core
	tg    int64
	token string
}

func (b boundLogs) StartLive(ctx context.Context, ns, pod, container string) error {
	if b.c.StartLive == nil {
		return errors.New("live logs are not configured")
	}
	return b.c.StartLive(ctx, b.tg, b.token, ns, pod, container)
}

func (b boundLogs) StopLive() {
	if b.c.StopLive != nil {
		b.c.StopLive(b.tg)
	}
}
