package oidc

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/go-jose/go-jose/v4"
	"github.com/go-jose/go-jose/v4/jwt"
)

type fakeIdP struct {
	srv       *httptest.Server
	key       *rsa.PrivateKey
	aud       string
	tokenFn   func(r *http.Request, form url.Values) (int, map[string]any)
	lastAuth  string
	lastForm  url.Values
	revokeHit bool
}

func newIdP(t *testing.T) *fakeIdP {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	f := &fakeIdP{key: key, aud: "kbot"}
	mux := http.NewServeMux()
	mux.HandleFunc("/.well-known/openid-configuration", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"issuer":                                f.srv.URL,
			"authorization_endpoint":                f.srv.URL + "/authorize",
			"token_endpoint":                        f.srv.URL + "/token",
			"jwks_uri":                              f.srv.URL + "/jwks",
			"device_authorization_endpoint":         f.srv.URL + "/device",
			"revocation_endpoint":                   f.srv.URL + "/revoke",
			"id_token_signing_alg_values_supported": []string{"RS256"},
		})
	})
	mux.HandleFunc("/jwks", func(w http.ResponseWriter, r *http.Request) {
		set := jose.JSONWebKeySet{Keys: []jose.JSONWebKey{{Key: &f.key.PublicKey, KeyID: "k1", Algorithm: "RS256", Use: "sig"}}}
		_ = json.NewEncoder(w).Encode(set)
	})
	mux.HandleFunc("/device", func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		f.lastAuth, f.lastForm = r.Header.Get("Authorization"), r.PostForm
		_ = json.NewEncoder(w).Encode(map[string]any{
			"device_code": "dc-1", "user_code": "ABCD-EFGH",
			"verification_uri": "https://idp/verify", "verification_uri_complete": "https://idp/verify?code=ABCD-EFGH",
			"expires_in": 600, "interval": 5,
		})
	})
	mux.HandleFunc("/token", func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		f.lastAuth, f.lastForm = r.Header.Get("Authorization"), r.PostForm
		code, body := f.tokenFn(r, r.PostForm)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(code)
		_ = json.NewEncoder(w).Encode(body)
	})
	mux.HandleFunc("/revoke", func(w http.ResponseWriter, r *http.Request) { f.revokeHit = true })
	f.srv = httptest.NewServer(mux)
	t.Cleanup(f.srv.Close)
	return f
}

func (f *fakeIdP) idToken(t *testing.T, aud string, exp time.Time) string {
	t.Helper()
	sig, err := jose.NewSigner(jose.SigningKey{Algorithm: jose.RS256, Key: f.key},
		(&jose.SignerOptions{}).WithType("JWT").WithHeader("kid", "k1"))
	if err != nil {
		t.Fatal(err)
	}
	raw, err := jwt.Signed(sig).Claims(map[string]any{
		"iss": f.srv.URL, "aud": []string{aud}, "sub": "sub-1",
		"iat": time.Now().Unix(), "exp": exp.Unix(),
		"preferred_username": "admin", "groups": []string{"kbot-admins", "kbot-devs"},
	}).Serialize()
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func (f *fakeIdP) client(t *testing.T, secret string) *Client {
	t.Helper()
	c, err := New(context.Background(), Config{
		Issuer: f.srv.URL, ClientID: "kbot", ClientSecret: secret,
		Scopes: "openid profile groups offline_access", UsernameClaim: "preferred_username", GroupsClaim: "groups",
	})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestStartDeviceConfidentialUsesBasicAuth(t *testing.T) {
	f := newIdP(t)
	c := f.client(t, "s3cret")
	da, err := c.StartDevice(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if da.UserCode != "ABCD-EFGH" || da.Interval != 5 || da.VerificationURIComplete == "" {
		t.Fatalf("%+v", da)
	}
	if !strings.HasPrefix(f.lastAuth, "Basic ") {
		t.Fatalf("confidential client must use Basic auth, got %q", f.lastAuth)
	}
	if f.lastForm.Get("scope") != "openid profile groups offline_access" {
		t.Fatalf("scope: %q", f.lastForm.Get("scope"))
	}
}

func TestStartDevicePublicClientSendsClientID(t *testing.T) {
	f := newIdP(t)
	c := f.client(t, "")
	if _, err := c.StartDevice(context.Background()); err != nil {
		t.Fatal(err)
	}
	if f.lastAuth != "" || f.lastForm.Get("client_id") != "kbot" {
		t.Fatalf("auth=%q form=%v", f.lastAuth, f.lastForm)
	}
}

func TestPollOnceErrors(t *testing.T) {
	f := newIdP(t)
	c := f.client(t, "s")
	for code, want := range map[string]error{
		"authorization_pending": ErrPending,
		"slow_down":             ErrSlowDown,
		"access_denied":         ErrDenied,
		"expired_token":         ErrExpired,
	} {
		f.tokenFn = func(*http.Request, url.Values) (int, map[string]any) {
			return 400, map[string]any{"error": code}
		}
		if _, err := c.PollOnce(context.Background(), "dc-1"); !errors.Is(err, want) {
			t.Errorf("%s: got %v, want %v", code, err, want)
		}
	}
}

func TestPollOnceSuccessVerifiesIdentity(t *testing.T) {
	f := newIdP(t)
	c := f.client(t, "s")
	exp := time.Now().Add(time.Hour)
	f.tokenFn = func(_ *http.Request, form url.Values) (int, map[string]any) {
		if form.Get("grant_type") != "urn:ietf:params:oauth:grant-type:device_code" || form.Get("device_code") != "dc-1" {
			return 400, map[string]any{"error": "invalid_request"}
		}
		return 200, map[string]any{"id_token": f.idToken(t, "kbot", exp), "refresh_token": "r-1", "access_token": "opaque", "expires_in": 3599}
	}
	r, err := c.PollOnce(context.Background(), "dc-1")
	if err != nil {
		t.Fatal(err)
	}
	if r.RefreshToken != "r-1" || r.Username != "admin" || r.Sub != "sub-1" || len(r.Groups) != 2 {
		t.Fatalf("%+v", r)
	}
	if d := r.Expiry.Sub(exp); d < -time.Second || d > time.Second {
		t.Fatalf("expiry %v vs %v", r.Expiry, exp)
	}
}

func TestIDTokenWithWrongAudienceIsRejected(t *testing.T) {
	f := newIdP(t)
	c := f.client(t, "s")
	f.tokenFn = func(*http.Request, url.Values) (int, map[string]any) {
		return 200, map[string]any{"id_token": f.idToken(t, "someone-else", time.Now().Add(time.Hour)), "refresh_token": "r"}
	}
	if _, err := c.PollOnce(context.Background(), "dc-1"); err == nil {
		t.Fatal("token for another audience must be rejected")
	}
}

func TestRefreshSuccessAndInvalidGrant(t *testing.T) {
	f := newIdP(t)
	c := f.client(t, "s")
	f.tokenFn = func(_ *http.Request, form url.Values) (int, map[string]any) {
		if form.Get("grant_type") != "refresh_token" || form.Get("refresh_token") != "r-1" {
			return 400, map[string]any{"error": "invalid_grant"}
		}
		return 200, map[string]any{"id_token": f.idToken(t, "kbot", time.Now().Add(time.Hour)), "refresh_token": "r-2"}
	}
	r, err := c.Refresh(context.Background(), "r-1")
	if err != nil || r.RefreshToken != "r-2" {
		t.Fatalf("%+v %v", r, err)
	}
	if _, err := c.Refresh(context.Background(), "used-twice"); !errors.Is(err, ErrInvalidGrant) {
		t.Fatalf("got %v", err)
	}
}

func TestRevoke(t *testing.T) {
	f := newIdP(t)
	c := f.client(t, "s")
	if err := c.Revoke(context.Background(), "r-1"); err != nil || !f.revokeHit {
		t.Fatalf("revoke: %v hit=%v", err, f.revokeHit)
	}
}

func TestErrorsNeverContainSecrets(t *testing.T) {
	f := newIdP(t)
	c := f.client(t, "topsecret")
	f.tokenFn = func(*http.Request, url.Values) (int, map[string]any) {
		return 500, map[string]any{"error": "server_error", "error_description": "boom"}
	}
	_, err := c.PollOnce(context.Background(), "device-code-xyz")
	if err == nil || strings.Contains(err.Error(), "device-code-xyz") || strings.Contains(err.Error(), "topsecret") {
		t.Fatalf("error leaks a secret: %v", err)
	}
}
