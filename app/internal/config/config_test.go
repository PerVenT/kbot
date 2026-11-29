package config

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/pem"
	"errors"
	"math/big"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func testEnv(vars, files map[string]string, warns *[]string) Env {
	return Env{
		Getenv: func(k string) string { return vars[k] },
		ReadFile: func(p string) ([]byte, error) {
			if v, ok := files[p]; ok {
				return []byte(v), nil
			}
			return nil, errors.New("no such file")
		},
		Warn: func(m string) { *warns = append(*warns, m) },
	}
}

func goodVars() map[string]string {
	return map[string]string{
		"TELE_TOKEN":        "tok",
		"OIDC_ISSUER_URL":   "https://auth.example",
		"SESSION_ENC_KEY":   base64.StdEncoding.EncodeToString(make([]byte, 32)),
		"REDIS_ADDR":        "rediss://redis:6379",
		"REDIS_TLS_CA_FILE": "/ca.pem",
		"K8S_API_URL":       "https://k8s.example:6443",
	}
}

func TestSecretFileWinsAndWarns(t *testing.T) {
	var warns []string
	e := testEnv(map[string]string{"X": "from-env", "X_FILE": "/x"}, map[string]string{"/x": "from-file\n"}, &warns)
	got, err := e.Secret("X")
	if err != nil || got != "from-file" {
		t.Fatalf("got %q, %v", got, err)
	}
	if len(warns) != 1 || !strings.Contains(warns[0], "X") {
		t.Fatalf("warns = %v", warns)
	}
}

func TestSecretEnvOnlyAndMissingFile(t *testing.T) {
	var warns []string
	e := testEnv(map[string]string{"X": "v"}, nil, &warns)
	if got, _ := e.Secret("X"); got != "v" || len(warns) != 0 {
		t.Fatalf("got %q warns %v", got, warns)
	}
	e = testEnv(map[string]string{"X_FILE": "/nope"}, nil, &warns)
	if _, err := e.Secret("X"); err == nil {
		t.Fatal("unreadable _FILE must be an error, not an empty secret")
	}
}

func TestLoadDefaults(t *testing.T) {
	var warns []string
	c, err := Load(testEnv(goodVars(), nil, &warns))
	if err != nil {
		t.Fatal(err)
	}
	if c.OIDCClientID != "kbot" || c.OIDCScopes != "openid profile groups offline_access" {
		t.Fatalf("oidc defaults: %+v", c)
	}
	if c.UsernameClaim != "preferred_username" || c.GroupsClaim != "groups" {
		t.Fatal("claim defaults")
	}
	if c.RedisKeyPrefix != "kbot:" || c.LogTailDefault != 100 || c.LogFileMaxBytes != 10485760 {
		t.Fatalf("log/redis defaults: %+v", c)
	}
	if c.LiveMaxDuration != 300*time.Second || c.LiveInterval != 3*time.Second || c.LiveMaxStreams != 10 {
		t.Fatalf("live defaults: %+v", c)
	}
	if c.SessionMaxAge != 8*time.Hour || len(c.SessionKey) != 32 {
		t.Fatalf("session: %+v", c)
	}
	if len(c.AllowedIDs) != 0 {
		t.Fatal("empty allowlist must stay empty (access closed)")
	}
	if c.K8sCAFile != "/etc/kbot/kube-ca/ca.crt" {
		t.Fatalf("k8s ca default: %q", c.K8sCAFile)
	}
}

func TestLoadAllowlistAndNamespaces(t *testing.T) {
	v := goodVars()
	v["ALLOWED_TELEGRAM_IDS"] = "10, 20,30"
	v["NAMESPACES"] = "default, dev"
	var warns []string
	c, err := Load(testEnv(v, nil, &warns))
	if err != nil {
		t.Fatal(err)
	}
	if !c.AllowedIDs[10] || !c.AllowedIDs[20] || !c.AllowedIDs[30] || c.AllowedIDs[40] {
		t.Fatalf("allowlist: %v", c.AllowedIDs)
	}
	if len(c.Namespaces) != 2 || c.Namespaces[1] != "dev" {
		t.Fatalf("namespaces: %v", c.Namespaces)
	}
}

func TestLoadAllowlistFromFile(t *testing.T) {
	v := goodVars()
	v["ALLOWED_TELEGRAM_IDS_FILE"] = "/ids"
	var warns []string
	c, err := Load(testEnv(v, map[string]string{"/ids": "7,8\n"}, &warns))
	if err != nil || !c.AllowedIDs[7] || !c.AllowedIDs[8] {
		t.Fatalf("%v %v", err, c)
	}
}

func TestLoadInClusterAPIURL(t *testing.T) {
	v := goodVars()
	delete(v, "K8S_API_URL")
	v["KUBERNETES_SERVICE_HOST"] = "10.96.0.1"
	v["KUBERNETES_SERVICE_PORT"] = "443"
	var warns []string
	c, err := Load(testEnv(v, nil, &warns))
	if err != nil || c.K8sAPIURL != "https://10.96.0.1:443" {
		t.Fatalf("%v %q", err, c.K8sAPIURL)
	}
}

func TestLoadRejects(t *testing.T) {
	cases := map[string]func(map[string]string){
		"no token":           func(v map[string]string) { delete(v, "TELE_TOKEN") },
		"no issuer":          func(v map[string]string) { delete(v, "OIDC_ISSUER_URL") },
		"no key":             func(v map[string]string) { delete(v, "SESSION_ENC_KEY") },
		"short key":          func(v map[string]string) { v["SESSION_ENC_KEY"] = base64.StdEncoding.EncodeToString(make([]byte, 16)) },
		"key not base64":     func(v map[string]string) { v["SESSION_ENC_KEY"] = "***" },
		"plaintext redis":    func(v map[string]string) { v["REDIS_ADDR"] = "redis://redis:6379" },
		"no redis ca":        func(v map[string]string) { delete(v, "REDIS_TLS_CA_FILE") },
		"bad allowlist":      func(v map[string]string) { v["ALLOWED_TELEGRAM_IDS"] = "1,abc" },
		"bad number":         func(v map[string]string) { v["LOG_TAIL_DEFAULT"] = "x" },
		"zero live interval": func(v map[string]string) { v["LOG_LIVE_INTERVAL_SECONDS"] = "0" }, // time.NewTicker(0) panics
		"zero live max":      func(v map[string]string) { v["LOG_LIVE_MAX_SECONDS"] = "0" },
		"zero live streams":  func(v map[string]string) { v["LOG_LIVE_MAX_STREAMS"] = "0" },
		"zero file max":      func(v map[string]string) { v["LOG_FILE_MAX_BYTES"] = "0" },
		"zero tail":          func(v map[string]string) { v["LOG_TAIL_DEFAULT"] = "0" },
		"no api url at all":  func(v map[string]string) { delete(v, "K8S_API_URL") },
	}
	for name, mut := range cases {
		t.Run(name, func(t *testing.T) {
			v := goodVars()
			mut(v)
			var warns []string
			if _, err := Load(testEnv(v, nil, &warns)); err == nil {
				t.Fatal("expected error")
			}
		})
	}
}

func selfSignedPEM(t *testing.T) []byte {
	t.Helper()
	k, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tpl := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: "test-ca"},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(time.Hour),
		IsCA:                  true,
		BasicConstraintsValid: true,
		KeyUsage:              x509.KeyUsageCertSign,
	}
	der, err := x509.CreateCertificate(rand.Reader, tpl, tpl, &k.PublicKey, k)
	if err != nil {
		t.Fatal(err)
	}
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
}

func TestRedisOptionsUsesCAAndPassword(t *testing.T) {
	p := filepath.Join(t.TempDir(), "ca.pem")
	if err := os.WriteFile(p, selfSignedPEM(t), 0o600); err != nil {
		t.Fatal(err)
	}
	c := &Config{RedisAddr: "rediss://redis.default.svc:6379", RedisCAFile: p, RedisPassword: "pw"}
	o, err := c.RedisOptions()
	if err != nil {
		t.Fatal(err)
	}
	if o.TLSConfig == nil || o.TLSConfig.RootCAs == nil || o.TLSConfig.ServerName != "redis.default.svc" {
		t.Fatalf("tls: %+v", o.TLSConfig)
	}
	if o.Password != "pw" {
		t.Fatal("password not applied")
	}
	// An unreachable Redis must fail a request fast ("temporary error"), not
	// hang the chat for tens of seconds on go-redis defaults (5s dial, 3 retries).
	inRange := func(d time.Duration) bool { return d > 0 && d <= 2*time.Second } // zero would mean the slow go-redis default
	if !inRange(o.DialTimeout) || !inRange(o.ReadTimeout) || !inRange(o.WriteTimeout) || o.MaxRetries != 1 {
		t.Fatalf("timeouts too generous: dial=%v read=%v write=%v retries=%d", o.DialTimeout, o.ReadTimeout, o.WriteTimeout, o.MaxRetries)
	}
	c.RedisCAFile = filepath.Join(t.TempDir(), "missing.pem")
	if _, err := c.RedisOptions(); err == nil {
		t.Fatal("missing CA must fail")
	}
}
