package jwt

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"maps"
	"strings"
	"time"

	"github.com/gobehemoth/go-pkg/errorx"
	"github.com/gobehemoth/go-pkg/redisx"
)

// SessionConfig adds session storage settings to the JWT configuration.
type SessionConfig struct {
	Config
	UseRedis  bool   `json:"use_redis,optional" yaml:"use_redis"`
	KeyPrefix string `json:"key_prefix,optional" yaml:"key_prefix"`
}

// Session signs JWTs and validates their active sessions.
type Session struct {
	issuer Issuer
	cfg    Config
	store  sessionStore
}

// NewSession uses process-local storage unless UseRedis is enabled.
func NewSession(cfg SessionConfig, client *redisx.Client) (*Session, error) {
	is, err := New(cfg.Config)
	if err != nil {
		return nil, err
	}

	s := &Session{issuer: is, cfg: cfg.Config.withDefaults()}
	if cfg.UseRedis {
		prefix := strings.TrimSpace(cfg.KeyPrefix)
		if client == nil || prefix == "" {
			return nil, errorx.New(errorx.CodeInvalidParam, "jwt: Redis 模式需要 Redis 客户端和 key_prefix")
		}
		s.store = &redisSessionStore{client: client, prefix: prefix}
	} else {
		s.store = &memorySessionStore{entries: make(map[string]*memorySession)}
	}
	return s, nil
}

func MustNewSession(cfg SessionConfig, client *redisx.Client) *Session {
	s, err := NewSession(cfg, client)
	if err != nil {
		panic(err)
	}
	return s
}

// Issue registers the signed token before returning it to the caller.
func (s *Session) Issue(ctx context.Context, claims Claims) (string, error) {
	now := time.Now()
	if claims.ExpiresAt.IsZero() {
		claims.ExpiresAt = now.Add(time.Duration(s.cfg.Expire) * time.Second)
	}
	claims.ExpiresAt = claims.ExpiresAt.Truncate(time.Second)
	if !claims.ExpiresAt.After(now) {
		return "", errorx.New(errorx.CodeInvalidParam, "jwt: token 过期时间必须晚于当前时间")
	}
	if claims.IssuedAt.IsZero() {
		claims.IssuedAt = now
	}

	id := rand.Text()
	metadata := make(map[string]any, len(claims.Map)+1)
	maps.Copy(metadata, claims.Map)
	for _, key := range []string{"sub", "iss", "iat", "exp"} {
		delete(metadata, key)
	}
	metadata["jti"] = id
	claims.Map = metadata

	token, err := s.issuer.Issue(claims)
	if err != nil {
		return "", err
	}
	if err := s.store.save(ctx, id, tokenDigest(token), claims.ExpiresAt); err != nil {
		return "", errorx.Wrap(errorx.CodeInternal, errorx.MessageInternal, err)
	}
	return token, nil
}

// Parse validates the JWT and checks that its session is active.
func (s *Session) Parse(ctx context.Context, token string) (*Claims, error) {
	claims, id, err := s.parseClaims(token)
	if err != nil {
		return nil, err
	}
	digest, err := s.store.get(ctx, id)
	if err != nil {
		return nil, errorx.Wrap(errorx.CodeInternal, errorx.MessageInternal, err)
	}
	if digest != tokenDigest(token) || !time.Now().Before(claims.ExpiresAt) {
		return nil, errorx.ErrUnauthorized
	}
	return claims, nil
}

// Revoke removes the current token's session. A missing session is already revoked.
func (s *Session) Revoke(ctx context.Context, token string) error {
	_, id, err := s.parseClaims(token)
	if err != nil {
		return err
	}
	digest, err := s.store.get(ctx, id)
	if err == nil && digest == tokenDigest(token) {
		err = s.store.remove(ctx, id)
	}
	if err != nil {
		return errorx.Wrap(errorx.CodeInternal, errorx.MessageInternal, err)
	}
	return nil
}

func (s *Session) parseClaims(token string) (*Claims, string, error) {
	claims, err := s.issuer.Parse(token)
	if err != nil {
		return nil, "", err
	}
	id, _ := claims.Map["jti"].(string)
	if id == "" || !time.Now().Before(claims.ExpiresAt) {
		return nil, "", errorx.ErrUnauthorized
	}
	return claims, id, nil
}

func tokenDigest(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}
