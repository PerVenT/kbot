package auth

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"kbot/internal/oidc"
	"kbot/internal/session"
)

type fakeProvider struct {
	mu        sync.Mutex
	device    *oidc.DeviceAuth
	polls     []error // sequence of PollOnce errors; nil element -> success
	pollCalls int
	refreshFn func(rt string) (*oidc.Result, error)
	refreshes atomic.Int32
	revoked   []string
}

func (f *fakeProvider) StartDevice(context.Context) (*oidc.DeviceAuth, error) {
	return f.device, nil
}
func (f *fakeProvider) PollOnce(context.Context, string) (*oidc.Result, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	i := f.pollCalls
	f.pollCalls++
	if i < len(f.polls) && f.polls[i] != nil {
		return nil, f.polls[i]
	}
	return result("id-1", "r-1", time.Now().Add(time.Hour)), nil
}
func (f *fakeProvider) Refresh(_ context.Context, rt string) (*oidc.Result, error) {
	f.refreshes.Add(1)
	time.Sleep(20 * time.Millisecond) // widen the race window
	return f.refreshFn(rt)
}
func (f *fakeProvider) Revoke(_ context.Context, rt string) error {
	f.mu.Lock()
	f.revoked = append(f.revoked, rt)
	f.mu.Unlock()
	return nil
}

func result(id, rt string, exp time.Time) *oidc.Result {
	return &oidc.Result{IDToken: id, RefreshToken: rt, Identity: oidc.Identity{Sub: "sub", Username: "admin", Groups: []string{"g"}, Expiry: exp}}
}

type memSessions struct {
	mu sync.Mutex
	m  map[int64]*session.Session
}

func newMem() *memSessions { return &memSessions{m: map[int64]*session.Session{}} }
func (s *memSessions) Get(_ context.Context, tg int64) (*session.Session, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if v, ok := s.m[tg]; ok {
		c := *v
		return &c, nil
	}
	return nil, session.ErrNoSession
}
func (s *memSessions) Put(_ context.Context, v *session.Session, _ time.Duration) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	c := *v
	s.m[v.TelegramID] = &c
	return nil
}
func (s *memSessions) Delete(_ context.Context, tg int64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.m, tg)
	return nil
}

func newSvc(p Provider, s Sessions) (*Service, *[]time.Duration) {
	svc := NewService(p, s, map[int64]bool{1: true, 2: true}, 8*time.Hour)
	var slept []time.Duration
	var mu sync.Mutex
	svc.sleep = func(ctx context.Context, d time.Duration) error {
		mu.Lock()
		slept = append(slept, d)
		mu.Unlock()
		return ctx.Err()
	}
	return svc, &slept
}

func TestAllowedClosedByDefault(t *testing.T) {
	svc := NewService(&fakeProvider{}, newMem(), nil, time.Hour)
	if svc.Allowed(1) {
		t.Fatal("empty allowlist must deny everyone")
	}
	svc, _ = newSvc(&fakeProvider{}, newMem())
	if !svc.Allowed(1) || svc.Allowed(99) {
		t.Fatal("allowlist mismatch")
	}
}

func TestStartLoginPollsUntilSuccessAndHonoursSlowDown(t *testing.T) {
	p := &fakeProvider{device: &oidc.DeviceAuth{DeviceCode: "dc", UserCode: "UC", ExpiresIn: 600, Interval: 5},
		polls: []error{oidc.ErrPending, oidc.ErrSlowDown, nil}}
	mem := newMem()
	svc, slept := newSvc(p, mem)
	da, ch, err := svc.StartLogin(context.Background(), 1)
	if err != nil || da.UserCode != "UC" {
		t.Fatalf("%v %+v", err, da)
	}
	res := <-ch
	if res.Err != nil || res.Session.Username != "admin" || res.Session.RefreshToken != "r-1" {
		t.Fatalf("%+v", res)
	}
	if _, err := mem.Get(context.Background(), 1); err != nil {
		t.Fatalf("session not stored: %v", err)
	}
	want := []time.Duration{5 * time.Second, 5 * time.Second, 10 * time.Second}
	if len(*slept) != 3 || (*slept)[0] != want[0] || (*slept)[1] != want[1] || (*slept)[2] != want[2] {
		t.Fatalf("intervals %v, want %v (slow_down adds 5s)", *slept, want)
	}
}

func TestStartLoginTerminalErrors(t *testing.T) {
	for _, terr := range []error{oidc.ErrDenied, oidc.ErrExpired} {
		p := &fakeProvider{device: &oidc.DeviceAuth{DeviceCode: "dc", ExpiresIn: 600, Interval: 1}, polls: []error{terr}}
		svc, _ := newSvc(p, newMem())
		_, ch, _ := svc.StartLogin(context.Background(), 1)
		if res := <-ch; !errors.Is(res.Err, terr) {
			t.Fatalf("got %v, want %v", res.Err, terr)
		}
	}
}

func TestNewLoginCancelsPrevious(t *testing.T) {
	block := make(chan struct{})
	p := &fakeProvider{device: &oidc.DeviceAuth{DeviceCode: "dc", ExpiresIn: 600, Interval: 1}, polls: []error{oidc.ErrPending, oidc.ErrPending, oidc.ErrPending}}
	svc, _ := newSvc(p, newMem())
	svc.sleep = func(ctx context.Context, d time.Duration) error {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-block:
			return nil
		}
	}
	_, first, _ := svc.StartLogin(context.Background(), 1)
	_, _, _ = svc.StartLogin(context.Background(), 1)
	if res := <-first; !errors.Is(res.Err, ErrCancelled) {
		t.Fatalf("first login must end with ErrCancelled, got %v", res.Err)
	}
	svc.CancelLogin(1)
	close(block)
}

func TestStartLoginRejectsNotAllowed(t *testing.T) {
	svc, _ := newSvc(&fakeProvider{}, newMem())
	if _, _, err := svc.StartLogin(context.Background(), 99); !errors.Is(err, ErrNotAllowed) {
		t.Fatalf("got %v", err)
	}
}

func seed(mem *memSessions, tg int64, exp time.Time) {
	_ = mem.Put(context.Background(), &session.Session{TelegramID: tg, IDToken: "old", RefreshToken: "r-old", IDTokenExpiry: exp}, time.Hour)
}

func TestTokenFreshReturnsStoredWithoutRefresh(t *testing.T) {
	p := &fakeProvider{}
	mem := newMem()
	svc, _ := newSvc(p, mem)
	seed(mem, 1, time.Now().Add(10*time.Minute))
	tok, err := svc.Token(context.Background(), 1)
	if err != nil || tok != "old" || p.refreshes.Load() != 0 {
		t.Fatalf("%q %v refreshes=%d", tok, err, p.refreshes.Load())
	}
}

func TestParallelTokenCallsRefreshExactlyOnce(t *testing.T) {
	p := &fakeProvider{refreshFn: func(rt string) (*oidc.Result, error) {
		if rt != "r-old" {
			return nil, oidc.ErrInvalidGrant // refresh tokens are single use
		}
		return result("new", "r-new", time.Now().Add(time.Hour)), nil
	}}
	mem := newMem()
	svc, _ := newSvc(p, mem)
	seed(mem, 1, time.Now().Add(10*time.Second)) // < 60s left
	var wg sync.WaitGroup
	toks := make([]string, 10)
	errs := make([]error, 10)
	for i := range toks {
		wg.Add(1)
		go func() {
			defer wg.Done()
			toks[i], errs[i] = svc.Token(context.Background(), 1)
		}()
	}
	wg.Wait()
	for i := range toks {
		if errs[i] != nil || toks[i] != "new" {
			t.Fatalf("call %d: %q %v", i, toks[i], errs[i])
		}
	}
	if n := p.refreshes.Load(); n != 1 {
		t.Fatalf("refresh called %d times, want exactly 1", n)
	}
}

func TestRefreshRejectedLogsOut(t *testing.T) {
	p := &fakeProvider{refreshFn: func(string) (*oidc.Result, error) { return nil, oidc.ErrInvalidGrant }}
	mem := newMem()
	svc, _ := newSvc(p, mem)
	seed(mem, 1, time.Now().Add(-time.Minute))
	if _, err := svc.Token(context.Background(), 1); !errors.Is(err, session.ErrNoSession) {
		t.Fatalf("got %v", err)
	}
	if _, err := mem.Get(context.Background(), 1); !errors.Is(err, session.ErrNoSession) {
		t.Fatal("rejected refresh must drop the session")
	}
}

func TestRefreshNetworkErrorKeepsSession(t *testing.T) {
	boom := errors.New("network down")
	p := &fakeProvider{refreshFn: func(string) (*oidc.Result, error) { return nil, boom }}
	mem := newMem()
	svc, _ := newSvc(p, mem)
	seed(mem, 1, time.Now().Add(-time.Minute))
	if _, err := svc.Token(context.Background(), 1); !errors.Is(err, boom) {
		t.Fatalf("got %v", err)
	}
	if _, err := mem.Get(context.Background(), 1); err != nil {
		t.Fatal("a transient provider error must not log the user out")
	}
}

func TestNoRefreshTokenExpiredSessionEnds(t *testing.T) {
	mem := newMem()
	svc, _ := newSvc(&fakeProvider{}, mem)
	_ = mem.Put(context.Background(), &session.Session{TelegramID: 1, IDToken: "x", IDTokenExpiry: time.Now().Add(-time.Minute)}, time.Hour)
	if _, err := svc.Token(context.Background(), 1); !errors.Is(err, session.ErrNoSession) {
		t.Fatalf("got %v", err)
	}
}

func TestForceRefreshAndLogout(t *testing.T) {
	p := &fakeProvider{refreshFn: func(string) (*oidc.Result, error) {
		return result("forced", "r-2", time.Now().Add(time.Hour)), nil
	}}
	mem := newMem()
	svc, _ := newSvc(p, mem)
	seed(mem, 1, time.Now().Add(time.Hour)) // still valid, yet forced
	tok, err := svc.ForceRefresh(context.Background(), 1)
	if err != nil || tok != "forced" {
		t.Fatalf("%q %v", tok, err)
	}
	if err := svc.Logout(context.Background(), 1); err != nil {
		t.Fatal(err)
	}
	if len(p.revoked) != 1 || p.revoked[0] != "r-2" {
		t.Fatalf("revoked %v", p.revoked)
	}
	if _, err := mem.Get(context.Background(), 1); !errors.Is(err, session.ErrNoSession) {
		t.Fatal("session survived logout")
	}
}
