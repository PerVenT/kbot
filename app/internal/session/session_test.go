package session

import (
	"bytes"
	"context"
	"errors"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
)

func newStore(t *testing.T) (*Store, *miniredis.Miniredis) {
	t.Helper()
	mr := miniredis.RunT(t)
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = rdb.Close() })
	return New(rdb, "kbot:", bytes.Repeat([]byte{7}, 32)), mr
}

func sample(tg int64) *Session {
	return &Session{
		TelegramID: tg, Sub: "sub-1", Username: "admin", Groups: []string{"kbot-admins"},
		IDToken: "id.jwt.token", RefreshToken: "refresh-1",
		IDTokenExpiry: time.Unix(2_000_000_000, 0).UTC(), CreatedAt: time.Unix(1_900_000_000, 0).UTC(),
	}
}

func TestSealOpenRoundtripAndFreshNonce(t *testing.T) {
	key := bytes.Repeat([]byte{1}, 32)
	a, err := seal(key, 42, []byte("secret"))
	if err != nil {
		t.Fatal(err)
	}
	b, _ := seal(key, 42, []byte("secret"))
	if bytes.Equal(a, b) {
		t.Fatal("nonce must be random per record")
	}
	if a[0] != keyVersion {
		t.Fatalf("first byte must be the key version, got %d", a[0])
	}
	got, err := open(key, 42, a)
	if err != nil || string(got) != "secret" {
		t.Fatalf("%q %v", got, err)
	}
}

func TestOpenRejectsForeignAADAndTamper(t *testing.T) {
	key := bytes.Repeat([]byte{1}, 32)
	blob, _ := seal(key, 42, []byte("secret"))
	if _, err := open(key, 43, blob); err == nil {
		t.Fatal("blob of user 42 must not open as user 43")
	}
	blob[len(blob)-1] ^= 0xff
	if _, err := open(key, 42, blob); err == nil {
		t.Fatal("tampered blob must fail")
	}
	if _, err := open(key, 42, []byte{9, 1, 2}); err == nil {
		t.Fatal("unknown version / short blob must fail")
	}
}

func TestStoreRoundtripAndEncryptedAtRest(t *testing.T) {
	s, mr := newStore(t)
	ctx := context.Background()
	if err := s.Put(ctx, sample(42), time.Hour); err != nil {
		t.Fatal(err)
	}
	raw, _ := mr.Get("kbot:session:42")
	if bytes.Contains([]byte(raw), []byte("refresh-1")) || bytes.Contains([]byte(raw), []byte("id.jwt.token")) {
		t.Fatal("tokens stored in plaintext")
	}
	got, err := s.Get(ctx, 42)
	if err != nil || got.Username != "admin" || got.RefreshToken != "refresh-1" || got.Groups[0] != "kbot-admins" {
		t.Fatalf("%+v %v", got, err)
	}
	if ttl := mr.TTL("kbot:session:42"); ttl <= 0 || ttl > time.Hour {
		t.Fatalf("ttl %v", ttl)
	}
}

func TestStoreNoSessionDeleteAndCrossUser(t *testing.T) {
	s, mr := newStore(t)
	ctx := context.Background()
	if _, err := s.Get(ctx, 1); !errors.Is(err, ErrNoSession) {
		t.Fatalf("want ErrNoSession, got %v", err)
	}
	_ = s.Put(ctx, sample(1), time.Hour)
	// copy user 1's blob under user 2's key: AAD must reject it
	raw, _ := mr.Get("kbot:session:1")
	_ = mr.Set("kbot:session:2", raw)
	if _, err := s.Get(ctx, 2); !errors.Is(err, ErrNoSession) {
		t.Fatalf("a blob that does not belong to the user is no session (login again), got %v", err)
	}
	if mr.Exists("kbot:session:2") {
		t.Fatal("the unusable blob must be deleted so the user can log in again")
	}
	if err := s.Delete(ctx, 1); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Get(ctx, 1); !errors.Is(err, ErrNoSession) {
		t.Fatal("deleted session still readable")
	}
}

// A rotated key (or a corrupted blob) must not lock the user out until the TTL
// runs out: the session is dropped and the user logs in again.
func TestUndecryptableSessionIsDroppedNotAHardError(t *testing.T) {
	a, mr := newStore(t)
	ctx := context.Background()
	_ = a.Put(ctx, sample(7), time.Hour)

	rotated := New(redis.NewClient(&redis.Options{Addr: mr.Addr()}), "kbot:", bytes.Repeat([]byte{9}, 32))
	if _, err := rotated.Get(ctx, 7); !errors.Is(err, ErrNoSession) {
		t.Fatalf("wrong key: want ErrNoSession, got %v", err)
	}
	if mr.Exists("kbot:session:7") {
		t.Fatal("blob encrypted with an old key must be deleted")
	}

	_ = mr.Set("kbot:session:8", "garbage")
	if _, err := a.Get(ctx, 8); !errors.Is(err, ErrNoSession) {
		t.Fatalf("garbage blob: want ErrNoSession, got %v", err)
	}
}

func TestRedisDownIsNotNoSession(t *testing.T) {
	s, mr := newStore(t)
	mr.Close()
	_, err := s.Get(context.Background(), 1)
	if err == nil || errors.Is(err, ErrNoSession) {
		t.Fatalf("redis outage must surface as an error (fail closed), got %v", err)
	}
}

func TestLangSurvivesLogout(t *testing.T) {
	s, _ := newStore(t)
	ctx := context.Background()
	if l, _ := s.Lang(ctx, 5); l != "" {
		t.Fatalf("default lang must be empty, got %q", l)
	}
	_ = s.SetLang(ctx, 5, "uk")
	_ = s.Put(ctx, sample(5), time.Hour)
	_ = s.Delete(ctx, 5)
	if l, _ := s.Lang(ctx, 5); l != "uk" {
		t.Fatalf("lang lost on logout: %q", l)
	}
}

func TestNavIsPerUserAndExpires(t *testing.T) {
	s, mr := newStore(t)
	ctx := context.Background()
	if err := s.PutNav(ctx, 1, "abc", []byte("targets")); err != nil {
		t.Fatal(err)
	}
	if b, err := s.GetNav(ctx, 1, "abc"); err != nil || string(b) != "targets" {
		t.Fatalf("%q %v", b, err)
	}
	if _, err := s.GetNav(ctx, 2, "abc"); !errors.Is(err, ErrNavExpired) {
		t.Fatalf("another user must not read the key, got %v", err)
	}
	mr.FastForward(25 * time.Hour)
	if _, err := s.GetNav(ctx, 1, "abc"); !errors.Is(err, ErrNavExpired) {
		t.Fatalf("expired key: %v", err)
	}
}

func TestTTL(t *testing.T) {
	now := time.Unix(1000, 0)
	withRefresh := &Session{RefreshToken: "r", IDTokenExpiry: now.Add(time.Hour)}
	if got := TTL(withRefresh, 8*time.Hour, now); got != 8*time.Hour {
		t.Fatalf("with refresh: %v", got)
	}
	noRefresh := &Session{IDTokenExpiry: now.Add(10 * time.Minute)}
	if got := TTL(noRefresh, 8*time.Hour, now); got != 10*time.Minute {
		t.Fatalf("without refresh: %v", got)
	}
	expired := &Session{IDTokenExpiry: now.Add(-time.Minute)}
	if got := TTL(expired, 8*time.Hour, now); got != time.Second {
		t.Fatalf("expired must clamp to 1s, got %v", got)
	}
}
