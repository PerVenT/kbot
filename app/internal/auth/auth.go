package auth

import (
	"context"
	"errors"
	"sync"
	"time"

	"kbot/internal/oidc"
	"kbot/internal/session"
)

var (
	ErrNotAllowed = errors.New("auth: telegram id is not allowed")
	ErrCancelled  = errors.New("auth: login cancelled")
)

// refreshWindow: refresh when the ID token has less than this left.
const refreshWindow = 60 * time.Second

type Provider interface {
	StartDevice(ctx context.Context) (*oidc.DeviceAuth, error)
	PollOnce(ctx context.Context, deviceCode string) (*oidc.Result, error)
	Refresh(ctx context.Context, refreshToken string) (*oidc.Result, error)
	Revoke(ctx context.Context, refreshToken string) error
}

type Sessions interface {
	Get(ctx context.Context, tg int64) (*session.Session, error)
	Put(ctx context.Context, s *session.Session, ttl time.Duration) error
	Delete(ctx context.Context, tg int64) error
}

type LoginResult struct {
	Session *session.Session
	Err     error
}

type pending struct {
	cancel context.CancelCauseFunc
}

type Service struct {
	p       Provider
	sess    Sessions
	allowed map[int64]bool
	maxAge  time.Duration

	sleep func(ctx context.Context, d time.Duration) error
	now   func() time.Time

	mu      sync.Mutex
	logins  map[int64]*pending // unfinished logins live in memory only
	userMus sync.Map           // int64 -> *sync.Mutex (refresh serialisation)
}

func NewService(p Provider, s Sessions, allowed map[int64]bool, maxAge time.Duration) *Service {
	return &Service{
		p: p, sess: s, allowed: allowed, maxAge: maxAge,
		sleep: func(ctx context.Context, d time.Duration) error {
			t := time.NewTimer(d)
			defer t.Stop()
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-t.C:
				return nil
			}
		},
		now:    time.Now,
		logins: map[int64]*pending{},
	}
}

func (s *Service) Allowed(tg int64) bool { return s.allowed[tg] }

func (s *Service) userMu(tg int64) *sync.Mutex {
	m, _ := s.userMus.LoadOrStore(tg, &sync.Mutex{})
	return m.(*sync.Mutex)
}

// StartLogin begins a device-flow login. The poll loop outlives the caller's
// context on purpose (the user needs minutes to confirm); a new login or
// CancelLogin stops it.
func (s *Service) StartLogin(ctx context.Context, tg int64) (*oidc.DeviceAuth, <-chan LoginResult, error) {
	if !s.Allowed(tg) {
		return nil, nil, ErrNotAllowed
	}
	da, err := s.p.StartDevice(ctx)
	if err != nil {
		return nil, nil, err
	}
	pctx, cancel := context.WithCancelCause(context.Background())
	pctx, stop := context.WithTimeout(pctx, time.Duration(da.ExpiresIn)*time.Second)

	s.mu.Lock()
	if old := s.logins[tg]; old != nil {
		old.cancel(ErrCancelled)
	}
	cur := &pending{cancel: cancel}
	s.logins[tg] = cur
	s.mu.Unlock()

	out := make(chan LoginResult, 1)
	go func() {
		defer stop()
		defer func() {
			s.mu.Lock()
			if s.logins[tg] == cur {
				delete(s.logins, tg)
			}
			s.mu.Unlock()
		}()
		out <- s.poll(pctx, tg, da)
	}()
	return da, out, nil
}

func (s *Service) CancelLogin(tg int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if p := s.logins[tg]; p != nil {
		p.cancel(ErrCancelled)
		delete(s.logins, tg)
	}
}

func (s *Service) poll(ctx context.Context, tg int64, da *oidc.DeviceAuth) LoginResult {
	interval := time.Duration(da.Interval) * time.Second
	for {
		if err := s.sleep(ctx, interval); err != nil {
			return LoginResult{Err: cancelCause(ctx, err)}
		}
		res, err := s.p.PollOnce(ctx, da.DeviceCode)
		switch {
		case err == nil:
			sess := s.newSession(tg, res)
			if err := s.sess.Put(ctx, sess, session.TTL(sess, s.maxAge, s.now())); err != nil {
				return LoginResult{Err: err}
			}
			return LoginResult{Session: sess}
		case errors.Is(err, oidc.ErrPending):
		case errors.Is(err, oidc.ErrSlowDown):
			interval += 5 * time.Second
		case ctx.Err() != nil:
			return LoginResult{Err: cancelCause(ctx, err)}
		default:
			return LoginResult{Err: err}
		}
	}
}

func cancelCause(ctx context.Context, err error) error {
	if c := context.Cause(ctx); c != nil && errors.Is(c, ErrCancelled) {
		return ErrCancelled
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return oidc.ErrExpired
	}
	return err
}

func (s *Service) newSession(tg int64, r *oidc.Result) *session.Session {
	return &session.Session{
		TelegramID: tg, Sub: r.Sub, Username: r.Username, Groups: r.Groups,
		IDToken: r.IDToken, RefreshToken: r.RefreshToken,
		IDTokenExpiry: r.Expiry, CreatedAt: s.now(),
	}
}

func (s *Service) Session(ctx context.Context, tg int64) (*session.Session, error) {
	return s.sess.Get(ctx, tg)
}

// Token returns an ID token that is valid for at least refreshWindow.
func (s *Service) Token(ctx context.Context, tg int64) (string, error) {
	cur, err := s.sess.Get(ctx, tg)
	if err != nil {
		return "", err
	}
	if cur.IDTokenExpiry.Sub(s.now()) > refreshWindow {
		return cur.IDToken, nil
	}
	return s.refresh(ctx, tg, false)
}

// ForceRefresh refreshes regardless of expiry (apiserver answered 401).
func (s *Service) ForceRefresh(ctx context.Context, tg int64) (string, error) {
	return s.refresh(ctx, tg, true)
}

func (s *Service) refresh(ctx context.Context, tg int64, force bool) (string, error) {
	mu := s.userMu(tg)
	mu.Lock()
	defer mu.Unlock()

	// Another caller may have refreshed while we waited for the lock.
	cur, err := s.sess.Get(ctx, tg)
	if err != nil {
		return "", err
	}
	if !force && cur.IDTokenExpiry.Sub(s.now()) > refreshWindow {
		return cur.IDToken, nil
	}
	if cur.RefreshToken == "" {
		_ = s.sess.Delete(ctx, tg)
		return "", session.ErrNoSession
	}
	res, err := s.p.Refresh(ctx, cur.RefreshToken)
	if err != nil {
		if errors.Is(err, oidc.ErrInvalidGrant) {
			_ = s.sess.Delete(ctx, tg)
			return "", session.ErrNoSession
		}
		return "", err // transient: keep the session
	}
	next := s.newSession(tg, res)
	next.CreatedAt = cur.CreatedAt
	if next.RefreshToken == "" {
		next.RefreshToken = cur.RefreshToken
	}
	if err := s.sess.Put(ctx, next, session.TTL(next, s.maxAge, s.now())); err != nil {
		return "", err
	}
	return next.IDToken, nil
}

// Logout drops the session and revokes the refresh token when possible.
func (s *Service) Logout(ctx context.Context, tg int64) error {
	s.CancelLogin(tg)
	cur, err := s.sess.Get(ctx, tg)
	if err != nil && !errors.Is(err, session.ErrNoSession) {
		return err
	}
	if cur != nil && cur.RefreshToken != "" {
		_ = s.p.Revoke(ctx, cur.RefreshToken) // best effort
	}
	return s.sess.Delete(ctx, tg)
}
