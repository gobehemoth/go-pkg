package jwt

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/gobehemoth/go-pkg/errorx"
	"github.com/gobehemoth/go-pkg/redisx"
	"github.com/zeromicro/go-zero/core/conf"
)

func TestSessionMemory(t *testing.T) {
	var cfg struct {
		Jwt   SessionConfig
		Redis *redisx.Config `json:",optional"`
	}
	if err := conf.LoadFromYamlBytes([]byte("Jwt:\n  secret: test-secret\n  issuer: verify\n"), &cfg); err != nil {
		t.Fatal(err)
	}
	s := MustNewSession(cfg.Jwt, nil)
	other := MustNewSession(cfg.Jwt, nil)
	ctx := context.Background()

	first, err := s.Issue(ctx, Claims{Subject: "user-1", Map: map[string]any{"role": "admin", "exp": 0, "jti": "override"}})
	if err != nil {
		t.Fatal(err)
	}
	second, err := s.Issue(ctx, Claims{Subject: "user-1"})
	if err != nil || first == second {
		t.Fatalf("second session must have a distinct token, err=%v", err)
	}
	claims, err := s.Parse(ctx, first)
	if err != nil || claims.Map["jti"] == "override" || claims.Map["role"] != "admin" {
		t.Fatalf("Parse returned claims=%+v err=%v", claims, err)
	}
	storedToken, err := s.store.get(ctx, claims.Map["jti"].(string))
	if err != nil || storedToken != first {
		t.Fatalf("memory must contain the original token, err=%v", err)
	}
	if _, err := other.Parse(ctx, first); !errorx.IsCode(err, errorx.CodeUnauthorized) {
		t.Fatalf("a different memory store must reject the token, got %v", err)
	}
	for range 2 {
		if err := s.Revoke(ctx, first); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.Parse(ctx, first); !errorx.IsCode(err, errorx.CodeUnauthorized) {
		t.Fatalf("revoked token must be rejected, got %v", err)
	}
	if _, err := s.Parse(ctx, second); err != nil {
		t.Fatalf("the other session must remain active: %v", err)
	}
}

func TestSessionHandlerUsesConfiguredHeader(t *testing.T) {
	s := MustNewSession(SessionConfig{Config: Config{
		Secret: "test-secret", HeaderKey: "X-Session", Scheme: "Token",
	}}, nil)
	token, err := s.Issue(context.Background(), Claims{Subject: "user-1"})
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("X-Session", "Token "+token)
	rec := httptest.NewRecorder()
	SessionHandler(s)(func(w http.ResponseWriter, r *http.Request) {
		claims := FromContext(r.Context())
		if claims == nil || claims.Subject != "user-1" {
			t.Fatalf("unexpected claims: %+v", claims)
		}
		w.WriteHeader(http.StatusNoContent)
	})(rec, req)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusNoContent)
	}
}

func TestSessionRejectsExpiredTokenAtIssue(t *testing.T) {
	s := MustNewSession(SessionConfig{Config: Config{Secret: "test-secret"}}, nil)
	ctx := context.Background()
	token, err := s.Issue(ctx, Claims{ExpiresAt: time.Now().Add(-time.Minute)})
	if token != "" || !errorx.IsCode(err, errorx.CodeInvalidParam) {
		t.Fatalf("issuing an expired token must fail with invalid parameter, got %v", err)
	}
}

func TestSessionRedis(t *testing.T) {
	server := miniredis.RunT(t)
	var cfg struct {
		Jwt   SessionConfig
		Redis *redisx.Config `json:",optional"`
	}
	yaml := fmt.Sprintf("Jwt:\n  secret: test-secret\n  use_redis: true\n  key_prefix: 'verify:test:jwt:'\nRedis:\n  Host: %q\n  Port: %s\n  Db: 2\n", server.Host(), server.Port())
	if err := conf.LoadFromYamlBytes([]byte(yaml), &cfg); err != nil {
		t.Fatal(err)
	}
	if _, err := NewSession(cfg.Jwt, nil); !errorx.IsCode(err, errorx.CodeInvalidParam) {
		t.Fatalf("Redis mode must require a client, got %v", err)
	}
	client := redisx.MustNew(*cfg.Redis)
	t.Cleanup(func() { _ = client.Close() })
	otherClient := redisx.MustNew(*cfg.Redis)
	t.Cleanup(func() { _ = otherClient.Close() })
	s := MustNewSession(cfg.Jwt, client)
	other := MustNewSession(cfg.Jwt, otherClient)
	ctx := context.Background()
	token, err := s.Issue(ctx, Claims{ExpiresAt: time.Now().Add(time.Minute)})
	if err != nil {
		t.Fatal(err)
	}
	claims, err := other.Parse(ctx, token)
	if err != nil {
		t.Fatal(err)
	}
	key := cfg.Jwt.KeyPrefix + claims.Map["jti"].(string)
	storedToken, err := server.DB(2).Get(key)
	if err != nil || storedToken != token || server.DB(2).TTL(key) <= 0 || server.DB(0).Exists(key) {
		t.Fatalf("Redis must contain the original token with a TTL, err=%v", err)
	}
	server.FastForward(time.Minute)
	if _, err := s.Parse(ctx, token); !errorx.IsCode(err, errorx.CodeUnauthorized) {
		t.Fatalf("an expired Redis record must be rejected, got %v", err)
	}

	token, err = s.Issue(ctx, Claims{})
	if err != nil {
		t.Fatal(err)
	}
	if err := other.Revoke(ctx, token); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Parse(ctx, token); !errorx.IsCode(err, errorx.CodeUnauthorized) {
		t.Fatalf("cross-instance logout must revoke the token, got %v", err)
	}

	token, err = s.Issue(ctx, Claims{})
	if err != nil {
		t.Fatal(err)
	}
	claims, err = s.Parse(ctx, token)
	if err != nil {
		t.Fatal(err)
	}
	key = cfg.Jwt.KeyPrefix + claims.Map["jti"].(string)
	if err := server.DB(2).Set(key, fmt.Sprintf("%x", sha256.Sum256([]byte(token)))); err != nil {
		t.Fatal(err)
	}
	if _, err := other.Parse(ctx, token); !errorx.IsCode(err, errorx.CodeUnauthorized) {
		t.Fatalf("a legacy digest must not authorize a session, got %v", err)
	}

	token, err = s.Issue(ctx, Claims{})
	if err != nil {
		t.Fatal(err)
	}
	server.SetError("ERR session storage unavailable")
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	writer := httptest.NewRecorder()
	SessionHandler(s)(func(http.ResponseWriter, *http.Request) {
		t.Fatal("auth middleware must not allow the request")
	})(writer, req)
	var body struct{ Code int32 }
	if err := json.Unmarshal(writer.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.Code != errorx.CodeInternal {
		t.Fatalf("storage failure code = %d, want %d", body.Code, errorx.CodeInternal)
	}
	if token, err := s.Issue(ctx, Claims{}); token != "" || !errorx.IsCode(err, errorx.CodeInternal) {
		t.Fatalf("failed registration must not return a token, err=%v", err)
	}
}
