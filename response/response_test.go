package response

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gobehemoth/go-pkg/errorx"
)

type testUser struct {
	Id   int64  `json:"id"`
	Name string `json:"name"`
}

// orderError 演示「内嵌 *errorx.CodeError」的自定义业务错误。
type orderError struct {
	*errorx.CodeError
	OrderID int64
}

// payError 演示「自行实现 errorx.Error 接口」的自定义业务错误。
type payError struct {
	code    int32
	message string
}

func (e *payError) Error() string   { return fmt.Sprintf("pay: %s", e.message) }
func (e *payError) Code() int32     { return e.code }
func (e *payError) Message() string { return e.message }

func decode(t *testing.T, rec *httptest.ResponseRecorder) map[string]any {
	t.Helper()
	var body map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("响应不是合法 JSON: %v, body=%s", err, rec.Body.String())
	}
	for _, k := range []string{"code", "message", "data"} {
		if _, ok := body[k]; !ok {
			t.Fatalf("响应缺少字段 %s: %s", k, rec.Body.String())
		}
	}
	return body
}

func assertStatusOK(t *testing.T, rec *httptest.ResponseRecorder) {
	t.Helper()
	if rec.Code != http.StatusOK {
		t.Fatalf("HTTP 状态码 = %d，期望恒为 200", rec.Code)
	}
}

// TestOkDataShapes 校验 data 的形态归一化：标量包成 {"value": x}，列表保持数组。
func TestOkDataShapes(t *testing.T) {
	cases := []struct {
		name string
		data any
		want string
	}{
		{"nil", nil, `{}`},
		{"nil 指针", (*testUser)(nil), `{}`},
		{"nil map", map[string]any(nil), `{}`},
		{"结构体", testUser{Id: 1, Name: "a"}, `{"id":1,"name":"a"}`},
		{"结构体指针", &testUser{Id: 1, Name: "a"}, `{"id":1,"name":"a"}`},
		{"map", map[string]any{"k": "v"}, `{"k":"v"}`},
		{"对象列表", []testUser{{Id: 1, Name: "a"}}, `[{"id":1,"name":"a"}]`},
		{"nil 切片", []testUser(nil), `[]`},
		{"字符串", "tok", `{"value":"tok"}`},
		{"空字符串", "", `{"value":""}`},
		{"布尔", true, `{"value":true}`},
		{"数值", int64(3), `{"value":3}`},
		{"浮点数", 1.5, `{"value":1.5}`},
		{"字节切片", []byte("hi"), `{"value":"aGk="}`},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			Ok(context.Background(), rec, c.data)

			assertStatusOK(t, rec)
			body := decode(t, rec)
			if body["code"] != float64(CodeSuccess) {
				t.Errorf("code = %v，期望 %d", body["code"], CodeSuccess)
			}
			if body["message"] != MessageSuccess {
				t.Errorf("message = %v，期望 %s", body["message"], MessageSuccess)
			}

			got, err := json.Marshal(body["data"])
			if err != nil {
				t.Fatalf("data 无法序列化: %v", err)
			}
			if string(got) != c.want {
				t.Errorf("data = %s，期望 %s", got, c.want)
			}
		})
	}
}

// TestValue 校验显式包装标量的辅助函数。
func TestValue(t *testing.T) {
	if got := Value(1); got[ValueKey] != 1 {
		t.Errorf("Value(1) = %v", got)
	}
}

// TestErrorResponses 校验所有错误出口都是 HTTP 200 + 统一结构。
func TestErrorResponses(t *testing.T) {
	t.Run("业务错误透出实际 code/message", func(t *testing.T) {
		rec := httptest.NewRecorder()
		Fail(context.Background(), rec, errorx.New(1001, "用户不存在"))

		assertStatusOK(t, rec)
		body := decode(t, rec)
		if body["code"] != float64(1001) || body["message"] != "用户不存在" {
			t.Errorf("业务错误未透出: %v", body)
		}
		if got, _ := json.Marshal(body["data"]); string(got) != `{}` {
			t.Errorf("错误时 data = %s，期望 {}", got)
		}
	})

	t.Run("未知错误不泄露内部信息", func(t *testing.T) {
		rec := httptest.NewRecorder()
		Fail(context.Background(), rec, errors.New("db connection refused: 10.0.0.1:3306"))

		assertStatusOK(t, rec)
		body := decode(t, rec)
		if body["code"] != float64(CodeUnknownError) || body["message"] != MessageUnknownError {
			t.Errorf("未知错误响应不符: %v", body)
		}
		if strings.Contains(rec.Body.String(), "10.0.0.1") {
			t.Errorf("响应泄露了内部错误信息: %s", rec.Body.String())
		}
	})

	t.Run("参数错误", func(t *testing.T) {
		rec := httptest.NewRecorder()
		ParamError(context.Background(), rec, errors.New(`field "username" is not set`))

		assertStatusOK(t, rec)
		body := decode(t, rec)
		if body["code"] != float64(CodeParamError) {
			t.Errorf("code = %v，期望 %d", body["code"], CodeParamError)
		}
	})

	t.Run("中间件错误", func(t *testing.T) {
		status, payload := ErrorHandler(context.Background(), errorx.New(1002, "余额不足"))
		if status != http.StatusOK {
			t.Fatalf("ErrorHandler 状态码 = %d，期望 200", status)
		}
		b, ok := payload.(Body)
		if !ok || b.Code != 1002 || b.Message != "余额不足" {
			t.Errorf("ErrorHandler 载荷不符: %+v", payload)
		}
	})

	t.Run("中间件未知错误", func(t *testing.T) {
		status, payload := ErrorHandler(context.Background(), errors.New("boom"))
		if status != http.StatusOK {
			t.Fatalf("ErrorHandler 状态码 = %d，期望 200", status)
		}
		b, ok := payload.(Body)
		if !ok || b.Code != CodeUnknownError || b.Message != MessageUnknownError {
			t.Errorf("ErrorHandler 载荷不符: %+v", payload)
		}
	})

	t.Run("路由不存在", func(t *testing.T) {
		rec := httptest.NewRecorder()
		NotFoundHandler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/nope", nil))

		assertStatusOK(t, rec)
		body := decode(t, rec)
		if body["code"] != float64(CodeNotFound) {
			t.Errorf("code = %v，期望 %d", body["code"], CodeNotFound)
		}
	})

	t.Run("鉴权失败", func(t *testing.T) {
		rec := httptest.NewRecorder()
		UnauthorizedHandler(rec, httptest.NewRequest(http.MethodGet, "/profile", nil), errors.New("token expired"))

		assertStatusOK(t, rec)
		body := decode(t, rec)
		if body["code"] != float64(CodeUnauthorized) {
			t.Errorf("code = %v，期望 %d", body["code"], CodeUnauthorized)
		}
	})

	t.Run("nil 错误按成功处理", func(t *testing.T) {
		rec := httptest.NewRecorder()
		Fail(context.Background(), rec, nil)

		assertStatusOK(t, rec)
		body := decode(t, rec)
		if body["code"] != float64(CodeSuccess) {
			t.Errorf("code = %v，期望 0", body["code"])
		}
	})
}

// TestCustomBusinessErrors 校验用户自定义业务错误（实现 errorx.Error 接口）能被透出。
func TestCustomBusinessErrors(t *testing.T) {
	cases := []struct {
		name    string
		err     error
		code    int32
		message string
	}{
		{"内嵌 CodeError", &orderError{CodeError: errorx.New(20001, "订单不存在"), OrderID: 9}, 20001, "订单不存在"},
		{"自行实现接口", &payError{code: 30001, message: "支付渠道异常"}, 30001, "支付渠道异常"},
		{"被 fmt.Errorf 包装", fmt.Errorf("下游调用失败: %w", errorx.New(1001, "用户不存在")), 1001, "用户不存在"},
		{"预置哨兵错误", errorx.ErrForbidden, errorx.CodeForbidden, errorx.MessageForbidden},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			Fail(context.Background(), rec, c.err)

			assertStatusOK(t, rec)
			body := decode(t, rec)
			if body["code"] != float64(c.code) || body["message"] != c.message {
				t.Errorf("code=%v message=%v，期望 %d / %s", body["code"], body["message"], c.code, c.message)
			}

			// ParamError 遇到业务错误同样透出业务码
			rec = httptest.NewRecorder()
			ParamError(context.Background(), rec, c.err)
			body = decode(t, rec)
			if body["code"] != float64(c.code) {
				t.Errorf("ParamError code = %v，期望 %d", body["code"], c.code)
			}

			// ErrorHandler 同理
			status, payload := ErrorHandler(context.Background(), c.err)
			b, ok := payload.(Body)
			if status != http.StatusOK || !ok || b.Code != c.code || b.Message != c.message {
				t.Errorf("ErrorHandler 载荷不符: status=%d payload=%+v", status, payload)
			}
		})
	}
}

// TestCodeAliases 校验本包常量与 errorx 预置码保持一致。
func TestCodeAliases(t *testing.T) {
	pairs := []struct {
		got  int32
		want int32
	}{
		{CodeSuccess, errorx.CodeSuccess},
		{CodeUnknownError, errorx.CodeUnknown},
		{CodeParamError, errorx.CodeInvalidParam},
		{CodeUnauthorized, errorx.CodeUnauthorized},
		{CodeNotFound, errorx.CodeNotFound},
		{CodePanic, errorx.CodeInternal},
	}

	for _, p := range pairs {
		if p.got != p.want {
			t.Errorf("常量不一致: %d != %d", p.got, p.want)
		}
	}

	if MessageSuccess != errorx.MessageSuccess ||
		MessageUnknownError != errorx.MessageUnknown ||
		MessageUnauthorized != errorx.MessageUnauthorized ||
		MessageNotFound != errorx.MessageNotFound ||
		MessagePanic != errorx.MessageInternal {
		t.Error("文案常量与 errorx 默认文案不一致")
	}
}
