package request

import (
	"context"
	"net/http"

	"github.com/go-resty/resty/v2"
)

// Request 是链式请求构建器接口：先定义接口，再按接口写具体方法。
//
// 所有配置方法都返回 Request 本身，可无限链式调用；最终由 Send 发送。
type Request interface {
	// ---------------- 请求侧绑定（任意请求结构体） ----------------

	// Query 绑定查询参数，支持：
	//   - map[string]string / map[string]any / map[string][]string / url.Values
	//   - 原始查询串 string
	//   - 结构体或结构体指针（按 `url` 标签取值，支持 omitempty 与 "-"）
	Query(v any) Request

	// QueryParam 设置单个查询参数。
	QueryParam(key, value string) Request

	// PathParam 设置单个路径参数，对应 URL 中的 {key} 占位符。
	PathParam(key, value string) Request

	// PathParams 批量设置路径参数。
	PathParams(params map[string]string) Request

	// Body 绑定请求体，结构体 / map 会被序列化为 JSON。
	Body(v any) Request

	// FormData 绑定表单请求体。
	FormData(data map[string]string) Request

	// Header 设置单次请求头。
	Header(key, value string) Request

	// Headers 批量设置单次请求头。
	Headers(headers map[string]string) Request

	// AuthToken 为本次请求设置 Authorization: Bearer <token>。
	AuthToken(token string) Request

	// BasicAuth 为本次请求设置 Basic 认证。
	BasicAuth(username, password string) Request

	// ---------------- 响应侧绑定（任意返回结构体） ----------------

	// Bind 绑定返回结构体：请求成功后把 data 解包到 v（对象 / 列表 / 空对象）。
	Bind(v any) Request

	// BindValue 绑定标量返回结构体：请求成功后把 data.value 解包到 v。
	BindValue(v any) Request

	// BindBody 绑定整个响应体：请求成功后把 {code, message, data} 解包到 v。
	BindBody(v any) Request

	// ---------------- 执行 ----------------

	// Send 发送请求并按统一结构解析响应。
	//
	// 返回值说明：
	//   - 传输层失败：resp 为 nil，err 为 resty 原始错误
	//   - HTTP 非 200：resp 非 nil，err 为 *HTTPError
	//   - 响应体不是统一 JSON：resp 非 nil，err 为 *BodyParseError
	//   - body.code != 0：resp 非 nil，err 为 errorx.Error
	//   - 绑定解包失败：resp 非 nil，err 为解包错误
	Send(ctx context.Context) (*Response, error)
}

// req 是 Request 接口的默认实现。
type req struct {
	cli    *client
	r      *resty.Request
	method string
	path   string

	// err 记录链式配置阶段产生的错误（如 query 编码失败），由 Send 统一返回。
	err error

	bindBody  any
	bindData  any
	bindValue any
}

// 编译期断言：*req 实现 Request 接口。
var _ Request = (*req)(nil)

// Query 绑定查询参数。
func (r *req) Query(v any) Request {
	if s, ok := v.(string); ok {
		r.r.SetQueryString(s)
		return r
	}

	values, err := encodeQuery(v)
	if err != nil {
		// 编码失败不静默吞掉：记录下来，由 Send 统一返回
		r.err = err
		return r
	}
	r.r.SetQueryParamsFromValues(values)

	return r
}

// QueryParam 设置单个查询参数。
func (r *req) QueryParam(key, value string) Request {
	r.r.SetQueryParam(key, value)

	return r
}

// PathParam 设置单个路径参数。
func (r *req) PathParam(key, value string) Request {
	r.r.SetPathParam(key, value)

	return r
}

// PathParams 批量设置路径参数。
func (r *req) PathParams(params map[string]string) Request {
	r.r.SetPathParams(params)

	return r
}

// Body 绑定请求体。
func (r *req) Body(v any) Request {
	r.r.SetBody(v)

	return r
}

// FormData 绑定表单请求体。
func (r *req) FormData(data map[string]string) Request {
	r.r.SetFormData(data)

	return r
}

// Header 设置单次请求头。
func (r *req) Header(key, value string) Request {
	r.r.SetHeader(key, value)

	return r
}

// Headers 批量设置单次请求头。
func (r *req) Headers(headers map[string]string) Request {
	r.r.SetHeaders(headers)

	return r
}

// AuthToken 为本次请求设置 Bearer Token。
func (r *req) AuthToken(token string) Request {
	r.r.SetAuthToken(token)

	return r
}

// BasicAuth 为本次请求设置 Basic 认证。
func (r *req) BasicAuth(username, password string) Request {
	r.r.SetBasicAuth(username, password)

	return r
}

// Bind 绑定返回结构体（解 data）。
func (r *req) Bind(v any) Request {
	r.bindData = v

	return r
}

// BindValue 绑定标量返回结构体（解 data.value）。
func (r *req) BindValue(v any) Request {
	r.bindValue = v

	return r
}

// BindBody 绑定整个响应体。
func (r *req) BindBody(v any) Request {
	r.bindBody = v

	return r
}

// Send 发送请求并解析统一响应结构。
func (r *req) Send(ctx context.Context) (*Response, error) {
	if r.err != nil {
		return nil, r.err
	}

	if ctx == nil {
		ctx = context.Background()
	}
	r.r.SetContext(ctx)

	resp, err := r.r.Execute(r.method, r.path)
	if err != nil {
		return nil, err
	}

	out := newResponse(resp)

	if !r.cli.allowAnyStatus && out.StatusCode != http.StatusOK {
		return out, &HTTPError{
			StatusCode: out.StatusCode,
			Status:     out.Status,
			Body:       out.Raw,
		}
	}

	if err := out.parseBody(); err != nil {
		return out, err
	}

	if r.cli.failOnCode && out.Body.Code != 0 {
		return out, out.Err()
	}

	if err := out.bind(r.bindBody, r.bindData, r.bindValue); err != nil {
		return out, err
	}

	return out, nil
}

// Call 发送请求并把 data 解包到 T（等价于 Bind + Send）。
//
//	user, resp, err := request.Call[*User](ctx, c.Get("/users/{id}").PathParam("id", "1"))
func Call[T any](ctx context.Context, r Request) (T, *Response, error) {
	var v T

	resp, err := r.Bind(&v).Send(ctx)
	if err != nil {
		var zero T
		return zero, resp, err
	}

	return v, resp, nil
}

// CallValue 发送请求并把 data.value 解包到 T（等价于 BindValue + Send），用于标量接口。
//
//	total, resp, err := request.CallValue[int64](ctx, c.Get("/users/count"))
func CallValue[T any](ctx context.Context, r Request) (T, *Response, error) {
	var v T

	resp, err := r.BindValue(&v).Send(ctx)
	if err != nil {
		var zero T
		return zero, resp, err
	}

	return v, resp, nil
}
