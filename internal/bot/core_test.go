package bot

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"strings"
	"sync"
	"testing"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/runtime/schema"

	"kbot/internal/auth"
	"kbot/internal/k8s"
	"kbot/internal/oidc"
	"kbot/internal/session"
	"kbot/internal/ui"
	"kbot/internal/ui/screens"
)

// ---- fakes ----

type fakeAuth struct {
	mu          sync.Mutex
	allowed     map[int64]bool
	tokenErr    error // returned by Token when set
	hasSession  bool
	forceErr    error
	forceCalls  int
	logoutCalls int
	tokenCalls  int
}

func (f *fakeAuth) Allowed(tg int64) bool { return f.allowed[tg] }
func (f *fakeAuth) Token(context.Context, int64) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.tokenCalls++
	if f.tokenErr != nil {
		return "", f.tokenErr
	}
	if !f.hasSession {
		return "", session.ErrNoSession
	}
	return "tok", nil
}
func (f *fakeAuth) ForceRefresh(context.Context, int64) (string, error) {
	f.forceCalls++
	if f.forceErr != nil {
		return "", f.forceErr
	}
	return "tok2", nil
}
func (f *fakeAuth) Session(context.Context, int64) (*session.Session, error) {
	return &session.Session{Username: "admin", Groups: []string{"kbot-admins"}}, nil
}
func (f *fakeAuth) StartLogin(context.Context, int64) (*oidc.DeviceAuth, <-chan auth.LoginResult, error) {
	return &oidc.DeviceAuth{UserCode: "UC", VerificationURI: "https://idp"}, make(chan auth.LoginResult), nil
}
func (f *fakeAuth) CancelLogin(int64) {}
func (f *fakeAuth) Logout(context.Context, int64) error {
	f.logoutCalls++
	f.hasSession = false
	return nil
}

type fakePrefs struct{ lang string }

func (f *fakePrefs) Lang(context.Context, int64) (string, error)        { return f.lang, nil }
func (f *fakePrefs) SetLang(_ context.Context, _ int64, l string) error { f.lang = l; return nil }

type allowAll struct{}

func (allowAll) Can(context.Context, int64, string, k8s.Action) (bool, string, error) {
	return true, "", nil
}
func (allowAll) Check(context.Context, string, k8s.Action) (bool, string, error) {
	return true, "", nil
}

type memNav struct {
	mu  sync.Mutex
	m   map[string][]byte
	err error // when set, every call fails (Redis outage)
}

func (n *memNav) PutNav(_ context.Context, tg int64, k string, b []byte) error {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.err != nil {
		return n.err
	}
	if n.m == nil {
		n.m = map[string][]byte{}
	}
	n.m[string(rune(tg))+k] = b
	return nil
}
func (n *memNav) GetNav(_ context.Context, tg int64, k string) ([]byte, error) {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.err != nil {
		return nil, n.err
	}
	if b, ok := n.m[string(rune(tg))+k]; ok {
		return b, nil
	}
	return nil, session.ErrNavExpired
}

type stubScreen struct {
	id string
	fn func(calls int) (ui.View, error)
	n  *int
}

func (s stubScreen) ID() string { return s.id }
func (s stubScreen) Render(context.Context, *ui.Env, ui.Params) (ui.View, error) {
	*s.n++
	return s.fn(*s.n)
}

type harness struct {
	core *Core
	auth *fakeAuth
	nav  *memNav
	logs *bytes.Buffer
}

func newHarness(t *testing.T) *harness {
	t.Helper()
	a := &fakeAuth{allowed: map[int64]bool{1: true, 2: true}, hasSession: true}
	nav := &memNav{}
	r := ui.NewRouter(nav)
	screens.Register(r)
	buf := &bytes.Buffer{}
	return &harness{
		auth: a, nav: nav, logs: buf,
		core: &Core{
			Auth: a, Prefs: &fakePrefs{}, Router: r, Authz: allowAll{},
			LogTail: 100, LogFileMax: 1 << 20,
			Log: slog.New(slog.NewJSONHandler(buf, nil)),
		},
	}
}

func (h *harness) register(id string, fn func(int) (ui.View, error)) *int {
	n := new(int)
	h.core.Router.Register(stubScreen{id: id, fn: fn, n: n})
	return n
}

func findKey(r ui.Rendered, label string) string {
	for _, row := range r.Keyboard {
		for _, k := range row {
			if strings.Contains(k.Label, label) {
				return k.Data
			}
		}
	}
	return ""
}

var u1 = User{ID: 1, LangCode: "en"}

// ---- tests ----

func TestNotAllowedGetsIDAndNothingElseRuns(t *testing.T) {
	h := newHarness(t)
	rep, err := h.core.Start(context.Background(), User{ID: 99, LangCode: "en"})
	if err != nil || !strings.Contains(rep.Rendered.Text, "<code>99</code>") {
		t.Fatalf("%+v %v", rep, err)
	}
	if h.auth.tokenCalls != 0 {
		t.Fatal("a stranger must not reach the auth/session layer")
	}
	rep, _ = h.core.Callback(context.Background(), User{ID: 99}, "v:abc:0")
	if !strings.Contains(rep.Rendered.Text, "99") || h.auth.tokenCalls != 0 {
		t.Fatalf("callbacks are closed to strangers too: %+v", rep)
	}
}

func TestStartWithoutSessionShowsLogin(t *testing.T) {
	h := newHarness(t)
	h.auth.hasSession = false
	rep, _ := h.core.Start(context.Background(), u1)
	if !strings.Contains(rep.Rendered.Text, "Sign in") || findKey(rep.Rendered, "Sign in") == "" {
		t.Fatalf("%+v", rep)
	}
}

func TestStartWithSessionShowsHomeAndNavigates(t *testing.T) {
	h := newHarness(t)
	rep, _ := h.core.Start(context.Background(), u1)
	if !strings.Contains(rep.Rendered.Text, "admin") || rep.Edit {
		t.Fatalf("%+v", rep)
	}
	key := findKey(rep.Rendered, "Settings")
	if !strings.HasPrefix(key, "v:") {
		t.Fatalf("callback data %q", key)
	}
	next, err := h.core.Callback(context.Background(), u1, key)
	if err != nil || !strings.Contains(next.Rendered.Text, "Settings") || !next.Edit {
		t.Fatalf("%+v %v", next, err)
	}
}

func TestLoginScreensWorkWithoutSession(t *testing.T) {
	h := newHarness(t)
	h.auth.hasSession = false
	rep, _ := h.core.Start(context.Background(), u1)
	next, _ := h.core.Callback(context.Background(), u1, findKey(rep.Rendered, "Sign in"))
	if !strings.Contains(next.Rendered.Text, "<code>UC</code>") {
		t.Fatalf("login.begin must run before a session exists: %+v", next)
	}
}

func TestSessionlessUserCannotReachOtherScreens(t *testing.T) {
	h := newHarness(t)
	rep, _ := h.core.Start(context.Background(), u1) // with session: stores nav keys
	key := findKey(rep.Rendered, "Settings")
	h.auth.hasSession = false // session expired meanwhile
	next, _ := h.core.Callback(context.Background(), u1, key)
	if !strings.Contains(next.Rendered.Text, "Sign in") {
		t.Fatalf("expired session must lead to login, got %+v", next)
	}
}

func TestStaleCallbackGoesHomeWithNotice(t *testing.T) {
	h := newHarness(t)
	rep, _ := h.core.Callback(context.Background(), u1, "v:nokey:0")
	if !strings.Contains(rep.Notice, "out of date") || !strings.Contains(rep.Rendered.Text, "admin") {
		t.Fatalf("%+v", rep)
	}
}

// Review Focus 1.
func TestAnotherUsersKeyboardIsStale(t *testing.T) {
	h := newHarness(t)
	rep, _ := h.core.Start(context.Background(), u1)
	key := findKey(rep.Rendered, "Settings")
	other, _ := h.core.Callback(context.Background(), User{ID: 2, LangCode: "en"}, key)
	if !strings.Contains(other.Notice, "out of date") || !strings.Contains(other.Rendered.Text, "admin") {
		t.Fatalf("user 2 must not execute user 1's button: %+v", other)
	}
}

// Review Focus 5: fail closed.
func TestRedisOutageFailsClosed(t *testing.T) {
	h := newHarness(t)
	calls := h.register("probe", func(int) (ui.View, error) { return ui.View{Text: "cluster touched"}, nil })

	h.auth.tokenErr = errors.New("redis: connection refused")
	rep, _ := h.core.Start(context.Background(), u1)
	if !strings.Contains(rep.Rendered.Text, "Temporary error") || *calls != 0 {
		t.Fatalf("token failure must stop the request: %+v calls=%d", rep, *calls)
	}

	h.auth.tokenErr = nil
	h.nav.err = errors.New("redis: connection refused")
	rep, _ = h.core.Callback(context.Background(), u1, "v:abc:0")
	if !strings.Contains(rep.Notice, "Temporary error") || *calls != 0 {
		t.Fatalf("nav lookup failure must not fall through to an action: %+v calls=%d", rep, *calls)
	}
	if !strings.Contains(h.logs.String(), "request failed") {
		t.Fatal("the failure must be logged for operators")
	}
}

func TestUnauthorizedTriggersOneRefreshThenRetries(t *testing.T) {
	h := newHarness(t)
	n := h.register("probe", func(call int) (ui.View, error) {
		if call == 1 {
			return ui.View{}, apierrors.NewUnauthorized("token expired")
		}
		return ui.View{Text: "ok after refresh"}, nil
	})
	rep, _ := h.core.present(context.Background(), u1, ui.Target{Screen: "probe"}, false, "")
	if h.auth.forceCalls != 1 || *n != 2 || rep.Rendered.Text != "ok after refresh" {
		t.Fatalf("force=%d renders=%d %+v", h.auth.forceCalls, *n, rep)
	}
}

func TestPersistentUnauthorizedEndsTheSession(t *testing.T) {
	h := newHarness(t)
	h.register("probe", func(int) (ui.View, error) { return ui.View{}, apierrors.NewUnauthorized("nope") })
	rep, _ := h.core.present(context.Background(), u1, ui.Target{Screen: "probe"}, false, "")
	if h.auth.forceCalls != 1 || h.auth.logoutCalls != 1 || !strings.Contains(rep.Rendered.Text, "Sign in") {
		t.Fatalf("force=%d logout=%d %+v", h.auth.forceCalls, h.auth.logoutCalls, rep)
	}
}

// A Live stream must not outlive the session that started it.
func TestEndingASessionStopsLiveLogs(t *testing.T) {
	h := newHarness(t)
	var stopped []int64
	h.core.StopLive = func(tg int64) { stopped = append(stopped, tg) }

	h.register("probe", func(int) (ui.View, error) { return ui.View{}, apierrors.NewUnauthorized("nope") })
	_, _ = h.core.present(context.Background(), u1, ui.Target{Screen: "probe"}, false, "")
	if len(stopped) != 1 || stopped[0] != 1 {
		t.Fatalf("session ended by 401: live stream must stop, got %v", stopped)
	}

	stopped = nil
	h.auth.hasSession = true
	rep, _ := h.core.Start(context.Background(), u1)
	settings, _ := h.core.Callback(context.Background(), u1, findKey(rep.Rendered, "Settings"))
	confirm, _ := h.core.Callback(context.Background(), u1, findKey(settings.Rendered, "Sign out"))
	_, _ = h.core.Callback(context.Background(), u1, findKey(confirm.Rendered, "Yes"))
	if h.auth.logoutCalls == 0 || len(stopped) == 0 {
		t.Fatalf("explicit logout: live stream must stop (logouts=%d stopped=%v)", h.auth.logoutCalls, stopped)
	}
}

func TestTransientRefreshErrorDoesNotLogOut(t *testing.T) {
	h := newHarness(t)
	h.auth.forceErr = errors.New("idp unreachable")
	h.register("probe", func(int) (ui.View, error) { return ui.View{}, apierrors.NewUnauthorized("x") })
	rep, _ := h.core.present(context.Background(), u1, ui.Target{Screen: "probe"}, false, "")
	if h.auth.logoutCalls != 0 || !strings.Contains(rep.Rendered.Text, "Temporary error") {
		t.Fatalf("logout=%d %+v", h.auth.logoutCalls, rep)
	}
}

func TestForbiddenShowsServerMessage(t *testing.T) {
	h := newHarness(t)
	h.register("probe", func(int) (ui.View, error) {
		return ui.View{}, apierrors.NewForbidden(schema.GroupResource{Resource: "pods"}, "web", errors.New("rbac says no"))
	})
	rep, _ := h.core.present(context.Background(), u1, ui.Target{Screen: "probe"}, false, "")
	if !strings.Contains(rep.Rendered.Text, "Not allowed") || !strings.Contains(rep.Rendered.Text, "forbidden") {
		t.Fatalf("%+v", rep)
	}
	if h.auth.logoutCalls != 0 {
		t.Fatal("403 keeps the session alive")
	}
}

func TestLanguageStoredThenTelegramCode(t *testing.T) {
	h := newHarness(t)
	rep, _ := h.core.Start(context.Background(), User{ID: 1, LangCode: "uk"})
	if !strings.Contains(rep.Rendered.Text, "Ви увійшли") {
		t.Fatalf("uk language_code: %s", rep.Rendered.Text)
	}
	h.core.Prefs.(*fakePrefs).lang = "en"
	rep, _ = h.core.Start(context.Background(), User{ID: 1, LangCode: "uk"})
	if !strings.Contains(rep.Rendered.Text, "Signed in") {
		t.Fatalf("stored language wins: %s", rep.Rendered.Text)
	}
	h.core.Prefs.(*fakePrefs).lang = ""
	rep, _ = h.core.Start(context.Background(), User{ID: 1, LangCode: "de"})
	if !strings.Contains(rep.Rendered.Text, "Signed in") {
		t.Fatalf("other languages fall back to English: %s", rep.Rendered.Text)
	}
}

func TestLoginOutcome(t *testing.T) {
	h := newHarness(t)
	if _, ok := h.core.LoginOutcome(context.Background(), u1, auth.LoginResult{Err: auth.ErrCancelled}); ok {
		t.Fatal("a cancelled login produces no message")
	}
	rep, ok := h.core.LoginOutcome(context.Background(), u1, auth.LoginResult{Session: &session.Session{}})
	if !ok || !strings.Contains(rep.Rendered.Text, "admin") {
		t.Fatalf("success shows home: %+v", rep)
	}
	h.auth.hasSession = false
	rep, ok = h.core.LoginOutcome(context.Background(), u1, auth.LoginResult{Err: oidc.ErrDenied})
	if !ok || !strings.Contains(rep.Rendered.Text, "denied") || !strings.Contains(rep.Rendered.Text, "Sign in") {
		t.Fatalf("%+v", rep)
	}
	rep, _ = h.core.LoginOutcome(context.Background(), u1, auth.LoginResult{Err: oidc.ErrExpired})
	if !strings.Contains(rep.Rendered.Text, "ran out") {
		t.Fatalf("%+v", rep)
	}
}

func TestAuditLineIsStructuredAndTokenFree(t *testing.T) {
	h := newHarness(t)
	h.core.auditFn(u1, "admin")("restart", "deployments/dev/web", nil)
	h.core.auditFn(u1, "admin")("scale:3", "deployments/dev/web", errors.New("forbidden"))
	lines := strings.Split(strings.TrimSpace(h.logs.String()), "\n")
	if len(lines) != 2 {
		t.Fatalf("%q", h.logs.String())
	}
	var row map[string]any
	if err := json.Unmarshal([]byte(lines[0]), &row); err != nil {
		t.Fatal(err)
	}
	if row["msg"] != "audit" || row["tg_id"].(float64) != 1 || row["username"] != "admin" ||
		row["action"] != "restart" || row["resource"] != "deployments/dev/web" || row["result"] != "ok" {
		t.Fatalf("%v", row)
	}
	_ = json.Unmarshal([]byte(lines[1]), &row)
	if row["result"] != "error" || row["error"] != "forbidden" {
		t.Fatalf("%v", row)
	}
	if strings.Contains(strings.ToLower(h.logs.String()), "token") {
		t.Fatal("audit lines must never mention tokens")
	}
}
