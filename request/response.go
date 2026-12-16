package request

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/go-resty/resty/v2"

	"github.com/gobehemoth/go-pkg/errorx"
)

// Body 是统一响应体，与服务端 response.Body 一一对应。
//
// Data 保持原始 JSON，由 Unmarshal / Value 按需解码，便于同一份响应多次解包。
type Body struct {
	Code    int32           `json:"code"`
	Message string          `json:"message"`
	Data    json.RawMessage `json:"data"`
}

// ErrNoData 表示响应体里没有 data（缺失或为 null）。
var ErrNoData = errors.New("request: 响应 data 为空")

// Response 是一次请求的结果：Raw 保留原始响应体，Body 是解析后的统一结构。
type Response struct {
	StatusCode int
	Status     string
	Header     http.Header
	Raw        []byte
	Body       Body
	Duration   time.Duration
	ReceivedAt time.Time
}

// newResponse 从 resty.Response 构造，Body 由 parseBody 单独解析。
func newResponse(r *resty.Response) *Response {
	return &Response{
		StatusCode: r.StatusCode(),
		Status:     r.Status(),
		Header:     r.Header(),
		Raw:        r.Body(),
		Duration:   r.Time(),
		ReceivedAt: r.ReceivedAt(),
	}
}

// parseBody 按统一结构解析响应体。
func (r *Response) parseBody() error {
	if len(bytes.TrimSpace(r.Raw)) == 0 {
		return &BodyParseError{
			StatusCode: r.StatusCode,
			Raw:        r.Raw,
			Err:        errors.New("响应体为空"),
		}
	}

	if err := json.Unmarshal(r.Raw, &r.Body); err != nil {
		return &BodyParseError{StatusCode: r.StatusCode, Raw: r.Raw, Err: err}
	}

	return nil
}

// bind 按链式绑定关系依次解包：整个响应体 -> data -> data.value。
func (r *Response) bind(body, data, value any) error {
	if body != nil {
		if err := json.Unmarshal(r.Raw, body); err != nil {
			return err
		}
	}

	if data != nil {
		if err := r.Unmarshal(data); err != nil {
			return err
		}
	}

	if value != nil {
		if err := r.Value(value); err != nil {
			return err
		}
	}

	return nil
}

// OK 判断是否「HTTP 200 且 code == 0」。
func (r *Response) OK() bool {
	return r.StatusCode == http.StatusOK && r.Body.Code == 0
}

// Err 把 body.code != 0 转成 errorx.Error；code == 0 时返回 nil。
func (r *Response) Err() error {
	if r.Body.Code == 0 {
		return nil
	}

	return errorx.New(r.Body.Code, r.Body.Message)
}

// String 返回原始响应体文本。
func (r *Response) String() string {
	return string(r.Raw)
}

// Unmarshal 把 data 解包到 v（对象 / 列表 / 空对象）。
// data 缺失或为 null 时返回 ErrNoData。
func (r *Response) Unmarshal(v any) error {
	data := bytes.TrimSpace(r.Body.Data)
	if len(data) == 0 || string(data) == "null" {
		return ErrNoData
	}

	return json.Unmarshal(data, v)
}

// Value 解包标量：data 形如 {"value": x} 时，把 x 解到 v。
func (r *Response) Value(v any) error {
	var wrapper struct {
		Value json.RawMessage `json:"value"`
	}

	if err := r.Unmarshal(&wrapper); err != nil {
		return err
	}

	value := bytes.TrimSpace(wrapper.Value)
	if len(value) == 0 || string(value) == "null" {
		return ErrNoData
	}

	return json.Unmarshal(value, v)
}

// HTTPError 表示 HTTP 状态码非 200（网关、框架中间件、未接入统一响应的服务等）。
type HTTPError struct {
	StatusCode int
	Status     string
	Body       []byte
}

// Error 实现 error 接口。
func (e *HTTPError) Error() string {
	return fmt.Sprintf("request: HTTP %d %s: %s", e.StatusCode, e.Status, truncate(e.Body, 512))
}

// BodyParseError 表示响应体不是合法的统一结构 JSON。
type BodyParseError struct {
	StatusCode int
	Raw        []byte
	Err        error
}

// Error 实现 error 接口。
func (e *BodyParseError) Error() string {
	return fmt.Sprintf("request: 响应体解析失败(HTTP %d): %v, body=%s", e.StatusCode, e.Err, truncate(e.Raw, 512))
}

// Unwrap 返回底层错误，支持 errors.Is / errors.As。
func (e *BodyParseError) Unwrap() error {
	return e.Err
}

// CodeOf 从错误中提取业务错误码（errorx.Error），与 errorx.CodeOf 等价。
func CodeOf(err error) (int32, bool) {
	return errorx.CodeOf(err)
}

// IsCode 判断错误是否为指定业务错误码，与 errorx.IsCode 等价。
func IsCode(err error, code int32) bool {
	return errorx.IsCode(err, code)
}

// MessageOf 返回业务错误文案；非业务错误返回空串，与 errorx.MessageOf 等价。
func MessageOf(err error) string {
	return errorx.MessageOf(err)
}

// IsHTTPStatus 判断错误是否为指定 HTTP 状态码的 *HTTPError。
func IsHTTPStatus(err error, status int) bool {
	var he *HTTPError
	if errors.As(err, &he) {
		return he.StatusCode == status
	}

	return false
}

// truncate 截断过长的响应体，避免错误信息爆日志。
func truncate(b []byte, limit int) string {
	if len(b) <= limit {
		return string(b)
	}

	return string(b[:limit]) + "...(truncated)"
}
