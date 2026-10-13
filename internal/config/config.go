package config

import (
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"errors"
	"fmt"
	"net"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/redis/go-redis/v9"
)

// Env abstracts the process environment so Load is testable.
type Env struct {
	Getenv   func(string) string
	ReadFile func(string) ([]byte, error)
	Warn     func(string)
}

// OSEnv reads the real environment and files.
func OSEnv(warn func(string)) Env {
	return Env{Getenv: os.Getenv, ReadFile: os.ReadFile, Warn: warn}
}

// Secret returns NAME or, when NAME_FILE is set, the file content (which wins,
// with a warning if both are set). A configured but unreadable file is an
// error: silently running without a secret would fail open.
func (e Env) Secret(name string) (string, error) {
	val := e.Getenv(name)
	path := e.Getenv(name + "_FILE")
	if path == "" {
		return val, nil
	}
	b, err := e.ReadFile(path)
	if err != nil {
		return "", fmt.Errorf("%s_FILE: %w", name, err)
	}
	if val != "" && e.Warn != nil {
		e.Warn(name + " is set twice, using the value from " + name + "_FILE")
	}
	return strings.TrimRight(string(b), "\r\n"), nil
}

type Config struct {
	TeleToken string

	OIDCIssuer        string
	OIDCDeviceAuthURL string
	OIDCCAFile        string
	OIDCClientID      string
	OIDCClientSecret  string
	OIDCScopes        string
	UsernameClaim     string
	GroupsClaim       string

	RedisAddr      string
	RedisPassword  string
	RedisCAFile    string
	RedisKeyPrefix string

	SessionKey    []byte
	SessionMaxAge time.Duration

	AllowedIDs map[int64]bool
	Namespaces []string

	K8sAPIURL string
	K8sCAFile string

	LogTailDefault  int64
	LogFileMaxBytes int64
	LiveMaxDuration time.Duration
	LiveInterval    time.Duration
	LiveMaxStreams  int
}

type loader struct {
	e   Env
	err error
}

func (l *loader) str(name, def string) string {
	if v := l.e.Getenv(name); v != "" {
		return v
	}
	return def
}

func (l *loader) secret(name string) string {
	v, err := l.e.Secret(name)
	if err != nil && l.err == nil {
		l.err = err
	}
	return v
}

func (l *loader) num(name string, def int64) int64 {
	v := l.e.Getenv(name)
	if v == "" {
		return def
	}
	n, err := strconv.ParseInt(v, 10, 64)
	if err != nil || n < 0 {
		if l.err == nil {
			l.err = fmt.Errorf("%s: %q is not a non-negative integer", name, v)
		}
		return def
	}
	return n
}

// pos is num for settings where 0 makes no sense (a zero ticker interval
// panics, a zero byte limit is rejected by the apiserver).
func (l *loader) pos(name string, def int64) int64 {
	n := l.num(name, def)
	if n == 0 && l.e.Getenv(name) != "" && l.err == nil {
		l.err = fmt.Errorf("%s must be greater than zero", name)
	}
	return n
}

func (l *loader) fail(format string, a ...any) {
	if l.err == nil {
		l.err = fmt.Errorf(format, a...)
	}
}

func splitList(s string) []string {
	var out []string
	for _, p := range strings.Split(s, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

// Load reads and validates the configuration (design §6).
func Load(e Env) (*Config, error) {
	l := &loader{e: e}
	c := &Config{
		TeleToken:         l.secret("TELE_TOKEN"),
		OIDCIssuer:        l.str("OIDC_ISSUER_URL", ""),
		OIDCDeviceAuthURL: l.str("OIDC_DEVICE_AUTH_URL", ""),
		OIDCCAFile:        l.str("OIDC_CA_FILE", ""),
		OIDCClientID:      l.str("OIDC_CLIENT_ID", "kbot"),
		OIDCClientSecret:  l.secret("OIDC_CLIENT_SECRET"),
		OIDCScopes:        l.str("OIDC_SCOPES", "openid profile groups offline_access"),
		UsernameClaim:     l.str("OIDC_USERNAME_CLAIM", "preferred_username"),
		GroupsClaim:       l.str("OIDC_GROUPS_CLAIM", "groups"),
		RedisAddr:         l.str("REDIS_ADDR", "rediss://redis:6379"),
		RedisPassword:     l.secret("REDIS_PASSWORD"),
		RedisCAFile:       l.str("REDIS_TLS_CA_FILE", ""),
		RedisKeyPrefix:    l.str("REDIS_KEY_PREFIX", "kbot:"),
		SessionMaxAge:     time.Duration(l.num("SESSION_MAX_AGE_SECONDS", 28800)) * time.Second,
		Namespaces:        splitList(e.Getenv("NAMESPACES")),
		K8sCAFile:         l.str("K8S_CA_FILE", "/etc/kbot/kube-ca/ca.crt"),
		LogTailDefault:    l.pos("LOG_TAIL_DEFAULT", 100),
		LogFileMaxBytes:   l.pos("LOG_FILE_MAX_BYTES", 10485760),
		LiveMaxDuration:   time.Duration(l.pos("LOG_LIVE_MAX_SECONDS", 300)) * time.Second,
		LiveInterval:      time.Duration(l.pos("LOG_LIVE_INTERVAL_SECONDS", 3)) * time.Second,
		LiveMaxStreams:    int(l.pos("LOG_LIVE_MAX_STREAMS", 10)),
	}

	if c.TeleToken == "" {
		l.fail("TELE_TOKEN (or TELE_TOKEN_FILE) is required")
	}
	if c.OIDCIssuer == "" {
		l.fail("OIDC_ISSUER_URL is required")
	}

	key := l.secret("SESSION_ENC_KEY")
	raw, err := base64.StdEncoding.DecodeString(key)
	switch {
	case key == "":
		l.fail("SESSION_ENC_KEY (or SESSION_ENC_KEY_FILE) is required")
	case err != nil || len(raw) != 32:
		l.fail("SESSION_ENC_KEY must be base64 of exactly 32 bytes")
	default:
		c.SessionKey = raw
	}

	if !strings.HasPrefix(c.RedisAddr, "rediss://") {
		l.fail("REDIS_ADDR must use rediss:// (TLS is mandatory)")
	}
	if c.RedisCAFile == "" {
		l.fail("REDIS_TLS_CA_FILE is required (TLS is mandatory)")
	}

	c.AllowedIDs = map[int64]bool{}
	for _, s := range splitList(l.secret("ALLOWED_TELEGRAM_IDS")) {
		id, err := strconv.ParseInt(s, 10, 64)
		if err != nil {
			l.fail("ALLOWED_TELEGRAM_IDS: %q is not a Telegram id", s)
			continue
		}
		c.AllowedIDs[id] = true
	}

	c.K8sAPIURL = e.Getenv("K8S_API_URL")
	if c.K8sAPIURL == "" {
		host, port := e.Getenv("KUBERNETES_SERVICE_HOST"), e.Getenv("KUBERNETES_SERVICE_PORT")
		if host == "" || port == "" {
			l.fail("K8S_API_URL is required outside a cluster")
		} else {
			c.K8sAPIURL = "https://" + net.JoinHostPort(host, port)
		}
	}

	if l.err != nil {
		return nil, l.err
	}
	return c, nil
}

// RedisOptions builds go-redis options with TLS verified against RedisCAFile.
func (c *Config) RedisOptions() (*redis.Options, error) {
	o, err := redis.ParseURL(c.RedisAddr)
	if err != nil {
		return nil, fmt.Errorf("REDIS_ADDR: %w", err)
	}
	pemBytes, err := os.ReadFile(c.RedisCAFile)
	if err != nil {
		return nil, fmt.Errorf("REDIS_TLS_CA_FILE: %w", err)
	}
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(pemBytes) {
		return nil, errors.New("REDIS_TLS_CA_FILE: no certificates found")
	}
	host, _, err := net.SplitHostPort(o.Addr)
	if err != nil {
		return nil, fmt.Errorf("REDIS_ADDR: %w", err)
	}
	o.TLSConfig = &tls.Config{RootCAs: pool, ServerName: host, MinVersion: tls.VersionTLS12}
	o.Password = c.RedisPassword
	// Fail fast when Redis is down: every request touches it, and go-redis
	// defaults (5s dial, 3 retries) would hang the chat for tens of seconds.
	o.DialTimeout = 2 * time.Second
	o.ReadTimeout = 2 * time.Second
	o.WriteTimeout = 2 * time.Second
	o.MaxRetries = 1
	return o, nil
}
