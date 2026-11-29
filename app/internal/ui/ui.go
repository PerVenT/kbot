package ui

import (
	"context"
	"errors"
	"strconv"

	"kbot/internal/i18n"
	"kbot/internal/k8s"
	"kbot/internal/oidc"
)

// ErrLiveBusy: the bot-wide cap of live log streams is reached.
var ErrLiveBusy = errors.New("ui: too many live log streams")

type Params map[string]string

func (p Params) Get(k string) string { return p[k] }

func (p Params) Int(k string, def int) int {
	n, err := strconv.Atoi(p[k])
	if err != nil {
		return def
	}
	return n
}

type Target struct {
	Screen string
	Params Params
}

type Button struct {
	Label  string
	Target *Target // callback button
	URL    string  // link button (no callback)
}

type File struct {
	Name string
	Data []byte
}

type View struct {
	Text     string // HTML (parse mode)
	Rows     [][]Button
	Document *File
}

type Screen interface {
	ID() string
	Render(ctx context.Context, env *Env, p Params) (View, error)
}

// Authz is bound to one user. Can is cached (display); Check is fresh and is
// what write actions must call right before executing.
type Authz interface {
	Can(ctx context.Context, act k8s.Action) bool
	Check(ctx context.Context, act k8s.Action) (bool, string, error)
}

type Login interface {
	Begin(ctx context.Context) (*oidc.DeviceAuth, error)
	Cancel()
}

type Account interface {
	Logout(ctx context.Context) error
	SetLang(ctx context.Context, lang i18n.Lang) error
}

type LogControl interface {
	StartLive(ctx context.Context, ns, pod, container string) error
	StopLive()
}

// Env is everything a screen may use, bound to the user of one interaction.
type Env struct {
	TG       int64
	Lang     i18n.Lang
	Username string
	Groups   []string
	Token    string // user's ID token, valid for this interaction

	Cluster Cluster
	Authz   Authz
	Login   Login
	Account Account
	Logs    LogControl
	Audit   func(action, resource string, err error)

	LogTailDefault int64 // default tail for the log screen (LOG_TAIL_DEFAULT)
	LogFileMax     int64 // size cap of the .txt log file (LOG_FILE_MAX_BYTES)
}

func (e *Env) T(key string, args ...any) string { return i18n.T(e.Lang, key, args...) }
