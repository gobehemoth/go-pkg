package jwt

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gobehemoth/go-pkg/errorx"
)

func mustIssuer(t *testing.T, cfg Config) Issuer {
	t.Helper()
	is, err := New(cfg)
	if err != nil {
		t.Fatalf("New 失败: %v", err)
	}
	return is
}

func TestIssueAndParse(t *testing.T) {
	is := mustIssuer(t, Config{Secret: "test-secret", Expire: 7200})

	token, err := is.Issue(Claims{Subject: "user-1", Map: map[string]any{"role": "admin"}})
	if err != nil {
		t.Fatalf("Issue 失败: %v", err)
	}
	if token == "" {
		t.Fatal("token 为空")
	}

	claims, err := is.Parse(token)
	if err != nil {
		t.Fatalf("Parse 失败: %v", err)
	}
	if claims.Subject != "user-1" {
		t.Errorf("Subject = %q, want user-1", claims.Subject)
	}
	if claims.Map["role"] != "admin" {
		t.Errorf("Map[role] = %v, want admin", claims.Map["role"])
	}
	if claims.IssuedAt.IsZero() || claims.ExpiresAt.IsZero() {
		t.Errorf("时间字段未填充: iat=%v exp=%v", claims.IssuedAt, claims.ExpiresAt)
	}
	if claims.ExpiresAt.Sub(claims.IssuedAt) < time.Duration(7200)*time.Second {
		t.Errorf("过期时间不足: %v", claims.ExpiresAt.Sub(claims.IssuedAt))
	}
}

func TestParseInvalidToken(t *testing.T) {
	is := mustIssuer(t, Config{Secret: "test-secret"})

	if _, err := is.Parse(""); err == nil {
		t.Fatal("空 token 应报错")
	} else if !errorx.IsCode(err, errorx.CodeUnauthorized) {
		c, _ := errorx.CodeOf(err)
		t.Errorf("空 token 错误码 = %v, want 40100", c)
	}

	if _, err := is.Parse("not-a-valid-token"); err == nil {
		t.Fatal("非法 token 应报错")
	} else if !errorx.IsCode(err, errorx.CodeUnauthorized) {
		t.Errorf("非法 token 错误码应为 40100")
	}
}

func TestParseExpiredToken(t *testing.T) {
	is := mustIssuer(t, Config{Secret: "test-secret"})

	token, err := is.Issue(Claims{Subject: "user-1", ExpiresAt: time.Now().Add(-time.Minute)})
	if err != nil {
		t.Fatalf("Issue 失败: %v", err)
	}

	if _, err := is.Parse(token); err == nil {
		t.Fatal("过期 token 应报错")
	} else if !errorx.IsCode(err, errorx.CodeUnauthorized) {
		t.Errorf("过期 token 错误码应为 40100")
	}
}

func TestParseWrongSecret(t *testing.T) {
	is := mustIssuer(t, Config{Secret: "secret-a"})
	other := mustIssuer(t, Config{Secret: "secret-b"})

	token, err := other.Issue(Claims{Subject: "user-1"})
	if err != nil {
		t.Fatalf("Issue 失败: %v", err)
	}

	if _, err := is.Parse(token); err == nil {
		t.Fatal("不同密钥应校验失败")
	}
}

func TestIssuerMismatch(t *testing.T) {
	is := mustIssuer(t, Config{Secret: "secret", Issuer: "issuer-a"})
	other := mustIssuer(t, Config{Secret: "secret", Issuer: "issuer-b"})

	token, err := other.Issue(Claims{Subject: "user-1"})
	if err != nil {
		t.Fatalf("Issue 失败: %v", err)
	}

	if _, err := is.Parse(token); err == nil {
		t.Fatal("签发方不符应校验失败")
	}
}

func TestValidate(t *testing.T) {
	if err := (Config{Secret: ""}).Validate(); err == nil {
		t.Fatal("空 secret 应校验失败")
	}
	if err := (Config{Secret: "s"}).Validate(); err != nil {
		t.Errorf("合法配置不应失败: %v", err)
	}
}

func TestExtractToken(t *testing.T) {
	t.Run("Bearer 前缀", func(t *testing.T) {
		r := httptest.NewRequest(http.MethodGet, "/", nil)
		r.Header.Set("Authorization", "Bearer abc.def.ghi")
		if got := extractToken(r); got != "abc.def.ghi" {
			t.Errorf("extractToken = %q", got)
		}
	})

	t.Run("无前缀", func(t *testing.T) {
		r := httptest.NewRequest(http.MethodGet, "/", nil)
		r.Header.Set("Authorization", "abc.def.ghi")
		if got := extractToken(r); got != "abc.def.ghi" {
			t.Errorf("extractToken = %q", got)
		}
	})

	t.Run("缺失", func(t *testing.T) {
		r := httptest.NewRequest(http.MethodGet, "/", nil)
		if got := extractToken(r); got != "" {
			t.Errorf("extractToken = %q, want 空串", got)
		}
	})
}

func TestHandler(t *testing.T) {
	is := mustIssuer(t, Config{Secret: "test-secret"})

	handler := Handler(is)(func(w http.ResponseWriter, r *http.Request) {
		c := FromContext(r.Context())
		if c == nil {
			t.Fatal("通过鉴权后 Claims 应注入 context")
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"sub": c.Subject})
	})

	t.Run("无 token", func(t *testing.T) {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		handler(rec, req)

		if rec.Code != http.StatusOK {
			t.Errorf("HTTP 状态码 = %d, want 200", rec.Code)
		}
		var body struct {
			Code int32 `json:"code"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatalf("解析响应失败: %v", err)
		}
		if body.Code != errorx.CodeUnauthorized {
			t.Errorf("code = %d, want %d", body.Code, errorx.CodeUnauthorized)
		}
	})

	t.Run("有效 token", func(t *testing.T) {
		token, _ := is.Issue(Claims{Subject: "user-1"})

		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		req.Header.Set("Authorization", "Bearer "+token)
		handler(rec, req)

		if rec.Code != http.StatusOK {
			t.Errorf("HTTP 状态码 = %d, want 200", rec.Code)
		}
	})
}
