package screens

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"

	"kbot/internal/i18n"
	"kbot/internal/k8s"
	"kbot/internal/oidc"
	"kbot/internal/session"
	"kbot/internal/ui"
)

// ---- shared fakes (reused by every screens test file) ----

type fakeAuthz struct {
	deny      map[string]bool // action.String() -> denied for Can and Check
	checkDeny map[string]bool // denied by the fresh Check only (permission revoked after display)
	checks    []k8s.Action
}

func (f *fakeAuthz) Can(_ context.Context, a k8s.Action) bool { return !f.deny[a.String()] }
func (f *fakeAuthz) Check(_ context.Context, a k8s.Action) (bool, string, error) {
	f.checks = append(f.checks, a)
	if f.deny[a.String()] || f.checkDeny[a.String()] {
		return false, "no rbac", nil
	}
	return true, "", nil
}

type fakeLogin struct {
	da        *oidc.DeviceAuth
	err       error
	cancelled bool
}

func (f *fakeLogin) Begin(context.Context) (*oidc.DeviceAuth, error) { return f.da, f.err }
func (f *fakeLogin) Cancel()                                         { f.cancelled = true }

type fakeAccount struct {
	lang      i18n.Lang
	loggedOut bool
	logoutErr error
}

func (f *fakeAccount) Logout(context.Context) error { f.loggedOut = true; return f.logoutErr }
func (f *fakeAccount) SetLang(_ context.Context, l i18n.Lang) error {
	f.lang = l
	return nil
}

type audit struct{ rows []string }

func (a *audit) fn(action, resource string, err error) {
	res := "ok"
	if err != nil {
		res = "error"
	}
	a.rows = append(a.rows, action+"|"+resource+"|"+res)
}

type memNav struct {
	mu sync.Mutex
	m  map[string][]byte
}

func (n *memNav) PutNav(_ context.Context, tg int64, k string, b []byte) error {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.m == nil {
		n.m = map[string][]byte{}
	}
	n.m[k] = b
	return nil
}
func (n *memNav) GetNav(_ context.Context, tg int64, k string) ([]byte, error) {
	if b, ok := n.m[k]; ok {
		return b, nil
	}
	return nil, session.ErrNavExpired
}

func newRouter() *ui.Router {
	r := ui.NewRouter(&memNav{})
	Register(r)
	return r
}

func newEnv() (*ui.Env, *fakeAuthz, *fakeLogin, *fakeAccount) {
	az, lg, ac := &fakeAuthz{deny: map[string]bool{}, checkDeny: map[string]bool{}}, &fakeLogin{}, &fakeAccount{}
	return &ui.Env{TG: 1, Lang: i18n.EN, Username: "admin", Groups: []string{"kbot-admins"}, Token: "tok",
		Authz: az, Login: lg, Account: ac, Cluster: &fakeCluster{}, Audit: (&audit{}).fn,
		LogTailDefault: 100, LogFileMax: 1 << 20}, az, lg, ac
}

func render(t *testing.T, env *ui.Env, screen string, p ui.Params) ui.View {
	t.Helper()
	v, err := newRouter().Render(context.Background(), env, ui.Target{Screen: screen, Params: p})
	if err != nil {
		t.Fatalf("%s: %v", screen, err)
	}
	return v
}

// buttons returns label -> target screen for every callback button.
func buttons(v ui.View) map[string]string {
	out := map[string]string{}
	for _, row := range v.Rows {
		for _, b := range row {
			if b.Target != nil {
				out[b.Label] = b.Target.Screen
			}
		}
	}
	return out
}

func hasScreen(v ui.View, screen string) bool {
	for _, s := range buttons(v) {
		if s == screen {
			return true
		}
	}
	return false
}

var errBoom = errors.New("boom")

// ---- tests ----

func TestLoginScreenOffersSignIn(t *testing.T) {
	env, _, _, _ := newEnv()
	v := render(t, env, "login", nil)
	if !strings.Contains(v.Text, "Sign in") || !hasScreen(v, "login.begin") {
		t.Fatalf("%+v", v)
	}
}

func TestLoginBeginShowsCodeAndCheckHint(t *testing.T) {
	env, _, lg, _ := newEnv()
	lg.da = &oidc.DeviceAuth{UserCode: "ABCD-EFGH", VerificationURI: "https://idp/v", VerificationURIComplete: "https://idp/v?c=ABCD-EFGH"}
	v := render(t, env, "login.begin", nil)
	if !strings.Contains(v.Text, "<code>ABCD-EFGH</code>") || !strings.Contains(v.Text, "matches") {
		t.Fatalf("code and match-the-code warning required:\n%s", v.Text)
	}
	var url string
	for _, row := range v.Rows {
		for _, b := range row {
			if b.URL != "" {
				url = b.URL
			}
		}
	}
	if url != "https://idp/v?c=ABCD-EFGH" {
		t.Fatalf("open button must use verification_uri_complete, got %q", url)
	}
	if !hasScreen(v, "login.cancel") {
		t.Fatal("cancel button missing")
	}
}

func TestLoginBeginFallsBackToPlainURIAndReportsFailure(t *testing.T) {
	env, _, lg, _ := newEnv()
	lg.da = &oidc.DeviceAuth{UserCode: "X", VerificationURI: "https://idp/v"}
	v := render(t, env, "login.begin", nil)
	if v.Rows[0][0].URL != "https://idp/v" {
		t.Fatalf("%+v", v.Rows[0])
	}
	lg.err = errBoom
	v = render(t, env, "login.begin", nil)
	if !strings.Contains(v.Text, "Could not start") || !hasScreen(v, "login") {
		t.Fatalf("%+v", v)
	}
}

func TestLoginCancel(t *testing.T) {
	env, _, lg, _ := newEnv()
	v := render(t, env, "login.cancel", nil)
	if !lg.cancelled || !hasScreen(v, "login.begin") {
		t.Fatalf("cancelled=%v %+v", lg.cancelled, v)
	}
}

func TestHomeHidesNodesWithoutPermission(t *testing.T) {
	env, az, _, _ := newEnv()
	v := render(t, env, "home", nil)
	if !strings.Contains(v.Text, "admin") || !hasScreen(v, "nodes") || !hasScreen(v, "namespaces") || !hasScreen(v, "settings") {
		t.Fatalf("%+v %v", v.Text, buttons(v))
	}
	az.deny["list nodes"] = true
	v = render(t, env, "home", nil)
	if hasScreen(v, "nodes") {
		t.Fatal("nodes button must be hidden without `list nodes`")
	}
	if !hasScreen(v, "namespaces") {
		t.Fatal("namespaces stays: the screen itself handles the fallback")
	}
}

func TestHomeEscapesUsername(t *testing.T) {
	env, _, _, _ := newEnv()
	env.Username = "<b>x</b>"
	v := render(t, env, "home", nil)
	if strings.Contains(v.Text, "<b>x</b>") {
		t.Fatalf("username must be HTML-escaped: %s", v.Text)
	}
}

func TestSettingsLangAndLogout(t *testing.T) {
	env, _, _, ac := newEnv()
	if v := render(t, env, "settings", nil); !hasScreen(v, "lang") || !hasScreen(v, "logout.confirm") {
		t.Fatalf("%v", buttons(v))
	}
	v := render(t, env, "lang", nil)
	if !hasScreen(v, "lang.set") {
		t.Fatalf("%v", buttons(v))
	}
	v = render(t, env, "lang.set", ui.Params{"lang": "uk"})
	if ac.lang != i18n.UK || !strings.Contains(v.Text, "Налаштування") {
		t.Fatalf("lang=%q text=%q (settings must re-render in the new language)", ac.lang, v.Text)
	}
	render(t, env, "lang.set", ui.Params{"lang": "fr"})
	if ac.lang != i18n.UK {
		t.Fatal("unsupported language must be ignored")
	}
}

func TestLogoutConfirmThenDo(t *testing.T) {
	env, _, _, ac := newEnv()
	v := render(t, env, "logout.confirm", nil)
	if !hasScreen(v, "logout.do") || !hasScreen(v, "settings") {
		t.Fatalf("%v", buttons(v))
	}
	if ac.loggedOut {
		t.Fatal("confirm must not log out by itself")
	}
	v = render(t, env, "logout.do", nil)
	if !ac.loggedOut || !hasScreen(v, "login.begin") {
		t.Fatalf("loggedOut=%v %v", ac.loggedOut, buttons(v))
	}
}
