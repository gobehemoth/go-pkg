package jwt

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/gobehemoth/go-pkg/redisx"
	"github.com/redis/go-redis/v9"
)

type sessionStore interface {
	save(ctx context.Context, id, digest string, expiresAt time.Time) error
	get(ctx context.Context, id string) (string, error)
	remove(ctx context.Context, id string) error
}

var (
	errSessionExists  = errors.New("jwt: session ID already registered")
	errSessionExpired = errors.New("jwt: session expired before registration")
)

type memorySession struct {
	digest    string
	expiresAt time.Time
	timer     *time.Timer
}

type memorySessionStore struct {
	mu      sync.Mutex
	entries map[string]*memorySession
}

func (m *memorySessionStore) save(_ context.Context, id, digest string, expiresAt time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	ttl := time.Until(expiresAt)
	if ttl <= 0 {
		return errSessionExpired
	}
	if _, exists := m.entries[id]; exists {
		return errSessionExists
	}
	entry := &memorySession{digest: digest, expiresAt: expiresAt}
	m.entries[id] = entry
	entry.timer = time.AfterFunc(ttl, func() {
		m.mu.Lock()
		defer m.mu.Unlock()
		if m.entries[id] == entry {
			delete(m.entries, id)
		}
	})
	return nil
}

func (m *memorySessionStore) get(_ context.Context, id string) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	entry := m.entries[id]
	if entry == nil || !time.Now().Before(entry.expiresAt) {
		return "", nil
	}
	return entry.digest, nil
}

func (m *memorySessionStore) remove(_ context.Context, id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	if entry := m.entries[id]; entry != nil {
		entry.timer.Stop()
		delete(m.entries, id)
	}
	return nil
}

type redisSessionStore struct {
	client *redisx.Client
	prefix string
}

func (r *redisSessionStore) save(ctx context.Context, id, digest string, expiresAt time.Time) error {
	// The JWT expiration is aligned to a whole second. Round the TTL up so
	// Redis does not expire the key early. Parse also checks the JWT deadline.
	seconds := expiresAt.Unix() - time.Now().Unix()
	if seconds <= 0 {
		return errSessionExpired
	}
	created, err := r.client.SetNX(ctx, r.prefix+id, digest, time.Duration(seconds)*time.Second).Result()
	if err != nil {
		return err
	}
	if !created {
		return errSessionExists
	}
	return nil
}

func (r *redisSessionStore) get(ctx context.Context, id string) (string, error) {
	digest, err := r.client.Get(ctx, r.prefix+id).Result()
	if errors.Is(err, redis.Nil) {
		return "", nil
	}
	return digest, err
}

func (r *redisSessionStore) remove(ctx context.Context, id string) error {
	return r.client.Del(ctx, r.prefix+id).Err()
}
