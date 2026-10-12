package session

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/redis/go-redis/v9"
)

var (
	ErrNoSession  = errors.New("session: not found")
	ErrNavExpired = errors.New("session: nav key expired")
)

const navTTL = 24 * time.Hour

type Session struct {
	TelegramID    int64     `json:"tg"`
	Sub           string    `json:"sub"`
	Username      string    `json:"username"`
	Groups        []string  `json:"groups"`
	IDToken       string    `json:"id_token"`
	RefreshToken  string    `json:"refresh_token"`
	IDTokenExpiry time.Time `json:"id_token_exp"`
	CreatedAt     time.Time `json:"created"`
}

type Store struct {
	rdb    redis.Cmdable
	prefix string
	key    []byte
}

func New(rdb redis.Cmdable, prefix string, key []byte) *Store {
	return &Store{rdb: rdb, prefix: prefix, key: key}
}

func (s *Store) sessionKey(tg int64) string { return fmt.Sprintf("%ssession:%d", s.prefix, tg) }
func (s *Store) langKey(tg int64) string    { return fmt.Sprintf("%slang:%d", s.prefix, tg) }
func (s *Store) navKey(tg int64, v string) string {
	return fmt.Sprintf("%snav:%d:%s", s.prefix, tg, v)
}

// TTL is how long Redis keeps the session: up to maxAge when a refresh token
// exists, otherwise until the ID token expires (never less than 1s).
func TTL(sess *Session, maxAge time.Duration, now time.Time) time.Duration {
	ttl := maxAge
	if sess.RefreshToken == "" {
		ttl = sess.IDTokenExpiry.Sub(now)
	}
	if ttl < time.Second {
		return time.Second
	}
	return ttl
}

func (s *Store) Put(ctx context.Context, sess *Session, ttl time.Duration) error {
	plain, err := json.Marshal(sess)
	if err != nil {
		return err
	}
	blob, err := seal(s.key, sess.TelegramID, plain)
	if err != nil {
		return err
	}
	if err := s.rdb.Set(ctx, s.sessionKey(sess.TelegramID), blob, ttl).Err(); err != nil {
		return fmt.Errorf("session put: %w", err)
	}
	return nil
}

func (s *Store) Get(ctx context.Context, tg int64) (*Session, error) {
	blob, err := s.rdb.Get(ctx, s.sessionKey(tg)).Bytes()
	if errors.Is(err, redis.Nil) {
		return nil, ErrNoSession
	}
	if err != nil {
		return nil, fmt.Errorf("session get: %w", err)
	}
	// A blob we cannot open (rotated key, corruption, foreign owner) is useless:
	// drop it so the user can log in again instead of being locked out until
	// the TTL ends. Still fail closed: the answer is "no session".
	plain, err := open(s.key, tg, blob)
	if err != nil {
		_ = s.rdb.Del(ctx, s.sessionKey(tg)).Err()
		return nil, ErrNoSession
	}
	var sess Session
	if err := json.Unmarshal(plain, &sess); err != nil {
		_ = s.rdb.Del(ctx, s.sessionKey(tg)).Err()
		return nil, ErrNoSession
	}
	return &sess, nil
}

func (s *Store) Delete(ctx context.Context, tg int64) error {
	if err := s.rdb.Del(ctx, s.sessionKey(tg)).Err(); err != nil {
		return fmt.Errorf("session delete: %w", err)
	}
	return nil
}

func (s *Store) SetLang(ctx context.Context, tg int64, lang string) error {
	return s.rdb.Set(ctx, s.langKey(tg), lang, 0).Err()
}

func (s *Store) Lang(ctx context.Context, tg int64) (string, error) {
	v, err := s.rdb.Get(ctx, s.langKey(tg)).Result()
	if errors.Is(err, redis.Nil) {
		return "", nil
	}
	return v, err
}

func (s *Store) PutNav(ctx context.Context, tg int64, viewKey string, blob []byte) error {
	if err := s.rdb.Set(ctx, s.navKey(tg, viewKey), blob, navTTL).Err(); err != nil {
		return fmt.Errorf("nav put: %w", err)
	}
	return nil
}

func (s *Store) GetNav(ctx context.Context, tg int64, viewKey string) ([]byte, error) {
	b, err := s.rdb.Get(ctx, s.navKey(tg, viewKey)).Bytes()
	if errors.Is(err, redis.Nil) {
		return nil, ErrNavExpired
	}
	if err != nil {
		return nil, fmt.Errorf("nav get: %w", err)
	}
	return b, nil
}
