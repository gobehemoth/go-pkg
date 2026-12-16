package response

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gobehemoth/go-pkg/errorx"
)

// TestRecoverMiddlewarePanic 校验 panic 被兜底成统一结构（HTTP 200，code=50000）。
func TestRecoverMiddlewarePanic(t *testing.T) {
	rec := httptest.NewRecorder()
	handler := RecoverMiddleware(func(w http.ResponseWriter, r *http.Request) {
		panic("boom!")
	})
	handler(rec, httptest.NewRequest(http.MethodGet, "/boom", nil))

	assertStatusOK(t, rec)
	body := decode(t, rec)
	if body["code"] != float64(CodePanic) || body["message"] != MessagePanic {
		t.Errorf("panic 响应不符: %v", body)
	}
	if strings.Contains(rec.Body.String(), "boom!") {
		t.Errorf("panic 响应泄露了内部信息: %s", rec.Body.String())
	}
}

// TestRecoverMiddlewarePassThrough 校验未 panic 时中间件不影响下游响应。
func TestRecoverMiddlewarePassThrough(t *testing.T) {
	rec := httptest.NewRecorder()
	handler := RecoverMiddleware(func(w http.ResponseWriter, r *http.Request) {
		Ok(r.Context(), w, "tok")
	})
	handler(rec, httptest.NewRequest(http.MethodGet, "/ok", nil))

	assertStatusOK(t, rec)
	body := decode(t, rec)
	if body["code"] != float64(CodeSuccess) {
		t.Errorf("code = %v，期望 0", body["code"])
	}
	if body["message"] != MessageSuccess {
		t.Errorf("message = %v", body["message"])
	}
}

// TestRecoverMiddlewareBusinessError 校验下游返回业务错误时不被吞掉。
func TestRecoverMiddlewareBusinessError(t *testing.T) {
	rec := httptest.NewRecorder()
	handler := RecoverMiddleware(func(w http.ResponseWriter, r *http.Request) {
		Fail(context.Background(), w, errorx.New(1001, "用户不存在"))
	})
	handler(rec, httptest.NewRequest(http.MethodGet, "/biz", nil))

	assertStatusOK(t, rec)
	body := decode(t, rec)
	if body["code"] != float64(1001) {
		t.Errorf("code = %v，期望 1001", body["code"])
	}
}
