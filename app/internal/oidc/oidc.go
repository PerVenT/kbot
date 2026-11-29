package oidc

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	gooidc "github.com/coreos/go-oidc/v3/oidc"
)

var (
	ErrPending      = errors.New("oidc: authorization pending")
	ErrSlowDown     = errors.New("oidc: slow down")
	ErrDenied       = errors.New("oidc: access denied")
	ErrExpired      = errors.New("oidc: device code expired")
	ErrInvalidGrant = errors.New("oidc: invalid grant")
)

type Config struct {
	Issuer        string
	DeviceAuthURL string // overrides discovery when set
	ClientID      string
	ClientSecret  string // empty -> public client
	Scopes        string
	UsernameClaim string
	GroupsClaim   string
	HTTP          *http.Client // custom CA lives here
}

type DeviceAuth struct {
	DeviceCode              string `json:"device_code"`
	UserCode                string `json:"user_code"`
	VerificationURI         string `json:"verification_uri"`
	VerificationURIComplete string `json:"verification_uri_complete"`
	ExpiresIn               int    `json:"expires_in"`
	Interval                int    `json:"interval"`
}

type Identity struct {
	Sub      string
	Username string
	Groups   []string
	Expiry   time.Time
}

type Result struct {
	IDToken      string
	RefreshToken string
	Identity
}

type Client struct {
	cfg       Config
	http      *http.Client
	verifier  *gooidc.IDTokenVerifier
	deviceURL string
	tokenURL  string
	revokeURL string
}

func New(ctx context.Context, cfg Config) (*Client, error) {
	if cfg.HTTP == nil {
		cfg.HTTP = http.DefaultClient
	}
	prov, err := gooidc.NewProvider(gooidc.ClientContext(ctx, cfg.HTTP), cfg.Issuer)
	if err != nil {
		return nil, fmt.Errorf("oidc discovery: %w", err)
	}
	var meta struct {
		Device string `json:"device_authorization_endpoint"`
		Revoke string `json:"revocation_endpoint"`
	}
	if err := prov.Claims(&meta); err != nil {
		return nil, fmt.Errorf("oidc discovery claims: %w", err)
	}
	c := &Client{
		cfg:       cfg,
		http:      cfg.HTTP,
		verifier:  prov.Verifier(&gooidc.Config{ClientID: cfg.ClientID}),
		deviceURL: meta.Device,
		tokenURL:  prov.Endpoint().TokenURL,
		revokeURL: meta.Revoke,
	}
	if cfg.DeviceAuthURL != "" {
		c.deviceURL = cfg.DeviceAuthURL
	}
	if c.deviceURL == "" {
		return nil, errors.New("oidc: provider has no device_authorization_endpoint (set OIDC_DEVICE_AUTH_URL)")
	}
	return c, nil
}

// post sends a form with client authentication and returns status and body.
func (c *Client) post(ctx context.Context, endpoint string, form url.Values) (int, []byte, error) {
	if c.cfg.ClientSecret == "" {
		form.Set("client_id", c.cfg.ClientID)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return 0, nil, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	if c.cfg.ClientSecret != "" {
		req.SetBasicAuth(url.QueryEscape(c.cfg.ClientID), url.QueryEscape(c.cfg.ClientSecret))
	}
	resp, err := c.http.Do(req)
	if err != nil {
		// the url.Error text carries the endpoint only, never the form
		return 0, nil, fmt.Errorf("oidc request failed: %w", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	return resp.StatusCode, body, err
}

func (c *Client) StartDevice(ctx context.Context) (*DeviceAuth, error) {
	status, body, err := c.post(ctx, c.deviceURL, url.Values{"scope": {c.cfg.Scopes}})
	if err != nil {
		return nil, err
	}
	if status != http.StatusOK {
		return nil, fmt.Errorf("oidc device authorization: status %d", status)
	}
	var da DeviceAuth
	if err := json.Unmarshal(body, &da); err != nil || da.DeviceCode == "" || da.UserCode == "" {
		return nil, errors.New("oidc device authorization: malformed response")
	}
	if da.Interval <= 0 {
		da.Interval = 5
	}
	return &da, nil
}

type tokenResponse struct {
	IDToken      string `json:"id_token"`
	RefreshToken string `json:"refresh_token"`
	Error        string `json:"error"`
}

func (c *Client) token(ctx context.Context, form url.Values) (*Result, error) {
	status, body, err := c.post(ctx, c.tokenURL, form)
	if err != nil {
		return nil, err
	}
	var tr tokenResponse
	_ = json.Unmarshal(body, &tr)
	if status != http.StatusOK || tr.Error != "" {
		switch tr.Error {
		case "authorization_pending":
			return nil, ErrPending
		case "slow_down":
			return nil, ErrSlowDown
		case "access_denied":
			return nil, ErrDenied
		case "expired_token":
			return nil, ErrExpired
		case "invalid_grant":
			return nil, ErrInvalidGrant
		}
		return nil, fmt.Errorf("oidc token endpoint: status %d error %q", status, tr.Error)
	}
	if tr.IDToken == "" {
		return nil, errors.New("oidc token endpoint: no id_token in response")
	}
	ident, err := c.identity(ctx, tr.IDToken)
	if err != nil {
		return nil, err
	}
	return &Result{IDToken: tr.IDToken, RefreshToken: tr.RefreshToken, Identity: *ident}, nil
}

func (c *Client) identity(ctx context.Context, raw string) (*Identity, error) {
	idt, err := c.verifier.Verify(gooidc.ClientContext(ctx, c.http), raw)
	if err != nil {
		return nil, fmt.Errorf("oidc id_token verification: %w", err)
	}
	var claims map[string]any
	if err := idt.Claims(&claims); err != nil {
		return nil, fmt.Errorf("oidc id_token claims: %w", err)
	}
	id := &Identity{Sub: idt.Subject, Expiry: idt.Expiry}
	id.Username, _ = claims[c.cfg.UsernameClaim].(string)
	if gs, ok := claims[c.cfg.GroupsClaim].([]any); ok {
		for _, g := range gs {
			if s, ok := g.(string); ok {
				id.Groups = append(id.Groups, s)
			}
		}
	}
	return id, nil
}

func (c *Client) PollOnce(ctx context.Context, deviceCode string) (*Result, error) {
	return c.token(ctx, url.Values{
		"grant_type":  {"urn:ietf:params:oauth:grant-type:device_code"},
		"device_code": {deviceCode},
	})
}

func (c *Client) Refresh(ctx context.Context, refreshToken string) (*Result, error) {
	return c.token(ctx, url.Values{
		"grant_type":    {"refresh_token"},
		"refresh_token": {refreshToken},
	})
}

// Revoke is best effort: providers without a revocation endpoint are fine.
func (c *Client) Revoke(ctx context.Context, refreshToken string) error {
	if c.revokeURL == "" || refreshToken == "" {
		return nil
	}
	status, _, err := c.post(ctx, c.revokeURL, url.Values{"token": {refreshToken}, "token_type_hint": {"refresh_token"}})
	if err != nil {
		return err
	}
	if status >= 400 {
		return fmt.Errorf("oidc revoke: status %d", status)
	}
	return nil
}
