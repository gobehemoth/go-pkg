package request

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"testing"

	"github.com/gobehemoth/go-pkg/errorx"
)

// customError 演示自行实现 errorx.Error 接口的业务错误。
type customError struct {
	code    int32
	message string
}

func (e *customError) Error() string   { return e.message }
func (e *customError) Code() int32     { return e.code }
func (e *customError) Message() string { return e.message }

func newTestResponse(t *testing.T, raw string) *Response {
	t.Helper()

	r := &Response{
		StatusCode: http.StatusOK,
		Status:     "200 OK",
		Header:     http.Header{},
		Raw:        []byte(raw),
	}
	if err := r.parseBody(); err != nil {
		t.Fatalf("parseBody 失败: %v", err)
	}

	return r
}

func TestResponseOKAndErr(t *testing.T) {
	ok := newTestResponse(t, `{"code":0,"message":"success","data":{}}`)
	if !ok.OK() {
		t.Error("code=0 且 HTTP 200 时 OK() 应为 true")
	}
	if ok.Err() != nil {
		t.Errorf("code=0 时 Err() 应为 nil，实际 %v", ok.Err())
	}

	fail := newTestResponse(t, `{"code":1001,"message":"用户不存在","data":{}}`)
	if fail.OK() {
		t.Error("code != 0 时 OK() 应为 false")
	}

	err := fail.Err()
	if err == nil {
		t.Fatal("code != 0 时 Err() 不应为 nil")
	}
	if !IsCode(err, 1001) || MessageOf(err) != "用户不存在" {
		t.Errorf("Err() 结果不符: %v", err)
	}
	if fail.String() != `{"code":1001,"message":"用户不存在","data":{}}` {
		t.Errorf("String() = %q", fail.String())
	}
}

func TestResponseUnmarshalAndValue(t *testing.T) {
	r := newTestResponse(t, `{"code":0,"message":"success","data":{"id":1,"name":"alice"}}`)

	var u testUser
	if err := r.Unmarshal(&u); err != nil {
		t.Fatalf("Unmarshal 失败: %v", err)
	}
	if u.Id != 1 || u.Name != "alice" {
		t.Errorf("解包结果不符: %+v", u)
	}

	scalar := newTestResponse(t, `{"code":0,"message":"success","data":{"value":5}}`)
	var n int64
	if err := scalar.Value(&n); err != nil {
		t.Fatalf("Value 失败: %v", err)
	}
	if n != 5 {
		t.Errorf("value = %d，期望 5", n)
	}

	empty := newTestResponse(t, `{"code":0,"message":"success","data":{}}`)
	var s string
	if err := empty.Value(&s); !errors.Is(err, ErrNoData) {
		t.Errorf("空对象取 value 应返回 ErrNoData，实际 %v", err)
	}
}

func TestResponseBind(t *testing.T) {
	r := newTestResponse(t, `{"code":0,"message":"success","data":{"value":"tok"}}`)

	var (
		body struct {
			Code    int32  `json:"code"`
			Message string `json:"message"`
		}
		data  map[string]any
		value string
	)

	if err := r.bind(&body, &data, &value); err != nil {
		t.Fatalf("bind 失败: %v", err)
	}
	if body.Code != 0 || body.Message != "success" {
		t.Errorf("body 解包不符: %+v", body)
	}
	if data["value"] != "tok" {
		t.Errorf("data 解包不符: %v", data)
	}
	if value != "tok" {
		t.Errorf("value 解包不符: %q", value)
	}
}

func TestParseBodyErrors(t *testing.T) {
	empty := &Response{StatusCode: http.StatusOK}
	var parseErr *BodyParseError
	if err := empty.parseBody(); !errors.As(err, &parseErr) {
		t.Fatalf("空响应体应返回 *BodyParseError，实际 %T", err)
	}

	notJSON := &Response{StatusCode: http.StatusOK, Raw: []byte("hello")}
	if err := notJSON.parseBody(); !errors.As(err, &parseErr) {
		t.Fatalf("非 JSON 应返回 *BodyParseError，实际 %T", err)
	}
	if parseErr.Unwrap() == nil {
		t.Error("BodyParseError 应保留底层错误")
	}
	if parseErr.Error() == "" {
		t.Error("BodyParseError.Error() 不应为空")
	}
}

func TestHTTPError(t *testing.T) {
	err := &HTTPError{
		StatusCode: http.StatusServiceUnavailable,
		Status:     "503 Service Unavailable",
		Body:       []byte("upstream down"),
	}

	if !IsHTTPStatus(err, http.StatusServiceUnavailable) {
		t.Error("IsHTTPStatus 未命中 503")
	}
	if IsHTTPStatus(err, http.StatusNotFound) {
		t.Error("IsHTTPStatus 不应命中 404")
	}
	if IsHTTPStatus(errors.New("x"), http.StatusServiceUnavailable) {
		t.Error("非 HTTPError 不应命中")
	}

	var he *HTTPError
	if !errors.As(fmt.Errorf("调用失败: %w", err), &he) {
		t.Error("被包装的 HTTPError 应可被 errors.As 提取")
	}
	if he.StatusCode != http.StatusServiceUnavailable {
		t.Errorf("StatusCode = %d", he.StatusCode)
	}
}

func TestErrorHelpersDelegateToErrorx(t *testing.T) {
	var err error = &customError{code: 30001, message: "支付渠道异常"}

	code, ok := CodeOf(err)
	if !ok || code != 30001 {
		t.Errorf("CodeOf = %d ok=%v", code, ok)
	}
	if !IsCode(err, 30001) {
		t.Error("IsCode 未命中自定义错误码")
	}
	if MessageOf(err) != "支付渠道异常" {
		t.Errorf("MessageOf = %q", MessageOf(err))
	}

	// 与 errorx 保持一致
	if code, ok := errorx.CodeOf(err); !ok || code != 30001 {
		t.Errorf("errorx.CodeOf 结果不一致: %d %v", code, ok)
	}

	plain := errors.New("boom")
	if _, ok := CodeOf(plain); ok {
		t.Error("普通 error 不应提取出业务码")
	}
	if MessageOf(plain) != "" {
		t.Error("普通 error 文案应为空串")
	}
}

func TestTruncate(t *testing.T) {
	if got := truncate([]byte("abc"), 10); got != "abc" {
		t.Errorf("未超限不应截断: %q", got)
	}

	got := truncate([]byte("abcdefghij"), 3)
	if got != "abc...(truncated)" {
		t.Errorf("截断结果不符: %q", got)
	}
}

func TestBodyRawKeepsData(t *testing.T) {
	raw := `{"code":0,"message":"success","data":[{"id":1}]}`
	r := newTestResponse(t, raw)

	// Data 保持原始 JSON，可多次解包
	var list []testUser
	if err := json.Unmarshal(r.Body.Data, &list); err != nil {
		t.Fatalf("data 二次解包失败: %v", err)
	}
	if len(list) != 1 {
		t.Errorf("列表长度 = %d", len(list))
	}
	if string(r.Raw) != raw {
		t.Errorf("Raw 被修改: %s", r.Raw)
	}
}
