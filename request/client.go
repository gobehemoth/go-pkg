// Package request 是基于 resty v2 的 HTTP 客户端封装，与本仓库的 response 包配对使用：
//
//	服务端 response.Ok / response.Fail  ->  {"code":0,"message":"success","data":...}
//	客户端 request.Client               ->  自动解包 data，code != 0 时转成 errorx.Error
//
// 设计原则：**接口先行**。本包先定义 Client / Request 两个接口，再按接口写具体实现，
// 业务侧面向接口编程，便于替换实现与编写测试。
//
// 链式调用：
//
//	c := request.New("http://127.0.0.1:8888", request.WithTimeout(3*time.Second))
//
//	var user User
//	resp, err := c.Get("/users/{id}").
//	    PathParam("id", "1").
//	    Header("X-Trace-Id", traceID).
//	    Bind(&user).          // 绑定任意返回结构体（解 data）
//	    Send(ctx)
//
// 绑定任意请求结构体与返回结构体：
//
//	// 请求结构体：Query / Body 接受 any（结构体按 url / json 标签编码）
//	resp, err := c.Post("/users").Body(CreateUserReq{Name: "alice"}).Send(ctx)
//
//	// 返回结构体：Bind 解 data，BindValue 解 data.value（标量），BindBody 解整个响应体
//	var list []User
//	resp, err := c.Get("/users").Query(ListReq{Keyword: "go", Page: 1}).Bind(&list).Send(ctx)
//
// 泛型写法（等价于 Bind + Send）：
//
//	user, resp, err := request.Call[*User](ctx, c.Get("/users/{id}").PathParam("id", "1"))
//	total, resp, err := request.CallValue[int64](ctx, c.Get("/users/count"))
//
// 错误约定：
//
//	传输层失败            -> resp 为 nil，返回 resty 原始错误
//	HTTP 状态码非 200     -> *HTTPError（WithAllowAnyStatus 可关闭）
//	响应体不是统一 JSON   -> *BodyParseError
//	body.code != 0        -> errorx.Error（WithFailOnCode 可关闭）
package request

import (
	"crypto/tls"
	"net/http"
	"strings"
	"time"

	"github.com/go-resty/resty/v2"
)

// Client 是 HTTP 客户端接口：先定义接口，再按接口写具体方法。
//
// 每个方法返回一个链式请求构建器（Request），由它绑定请求 / 返回结构体并最终发送。
type Client interface {
	// Request 返回指定方法的链式请求构建器。
	Request(method, path string) Request

	// Get 返回 GET 请求构建器。
	Get(path string) Request

	// Post 返回 POST 请求构建器。
	Post(path string) Request

	// Put 返回 PUT 请求构建器。
	Put(path string) Request

	// Patch 返回 PATCH 请求构建器。
	Patch(path string) Request

	// Delete 返回 DELETE 请求构建器。
	Delete(path string) Request

	// Head 返回 HEAD 请求构建器。
	Head(path string) Request

	// BaseURL 返回客户端基础地址。
	BaseURL() string

	// Resty 返回底层 resty.Client，用于本包未覆盖的高级能力。
	Resty() *resty.Client
}

// client 是 Client 接口的默认实现。
type client struct {
	c *resty.Client

	baseURL        string
	failOnCode     bool
	allowAnyStatus bool
}

// 编译期断言：*client 实现 Client 接口。
var _ Client = (*client)(nil)

// Option 配置 Client。
type Option func(*client)

// New 创建客户端。baseURL 形如 http://127.0.0.1:8888，末尾斜杠会被忽略。
//
// 默认行为：
//   - Accept: application/json
//   - HTTP 状态码非 200 视为错误（WithAllowAnyStatus 可关闭）
//   - body.code != 0 视为业务错误并返回 errorx.Error（WithFailOnCode 可关闭）
func New(baseURL string, opts ...Option) Client {
	cl := &client{
		c:          resty.New(),
		baseURL:    strings.TrimRight(baseURL, "/"),
		failOnCode: true,
	}
	cl.c.SetBaseURL(cl.baseURL)
	cl.c.SetHeader("Accept", "application/json")

	for _, opt := range opts {
		if opt != nil {
			opt(cl)
		}
	}

	return cl
}

// Request 返回指定方法的链式请求构建器。
func (c *client) Request(method, path string) Request {
	return &req{
		cli:    c,
		r:      c.c.R(),
		method: method,
		path:   path,
	}
}

// Get 返回 GET 请求构建器。
func (c *client) Get(path string) Request { return c.Request(http.MethodGet, path) }

// Post 返回 POST 请求构建器。
func (c *client) Post(path string) Request { return c.Request(http.MethodPost, path) }

// Put 返回 PUT 请求构建器。
func (c *client) Put(path string) Request { return c.Request(http.MethodPut, path) }

// Patch 返回 PATCH 请求构建器。
func (c *client) Patch(path string) Request { return c.Request(http.MethodPatch, path) }

// Delete 返回 DELETE 请求构建器。
func (c *client) Delete(path string) Request { return c.Request(http.MethodDelete, path) }

// Head 返回 HEAD 请求构建器。
func (c *client) Head(path string) Request { return c.Request(http.MethodHead, path) }

// BaseURL 返回客户端基础地址。
func (c *client) BaseURL() string { return c.baseURL }

// Resty 返回底层 resty.Client。
func (c *client) Resty() *resty.Client { return c.c }

// WithTimeout 设置单次请求超时。
func WithTimeout(d time.Duration) Option {
	return func(c *client) { c.c.SetTimeout(d) }
}

// WithRetry 设置重试次数与首次等待时间；wait <= 0 时沿用 resty 默认值。
func WithRetry(count int, wait time.Duration) Option {
	return func(c *client) {
		c.c.SetRetryCount(count)
		if wait > 0 {
			c.c.SetRetryWaitTime(wait)
		}
	}
}

// WithRetryCondition 追加重试条件，例如只对 502/503 重试。
func WithRetryCondition(cond func(resp *resty.Response, err error) bool) Option {
	return func(c *client) { c.c.AddRetryCondition(cond) }
}

// WithHeader 设置客户端级别的公共请求头。
func WithHeader(key, value string) Option {
	return func(c *client) { c.c.SetHeader(key, value) }
}

// WithHeaders 批量设置客户端级别的公共请求头。
func WithHeaders(headers map[string]string) Option {
	return func(c *client) { c.c.SetHeaders(headers) }
}

// WithBearerToken 设置 Authorization: Bearer <token>。
func WithBearerToken(token string) Option {
	return func(c *client) { c.c.SetAuthToken(token) }
}

// WithBasicAuth 设置 Basic 认证。
func WithBasicAuth(username, password string) Option {
	return func(c *client) { c.c.SetBasicAuth(username, password) }
}

// WithUserAgent 设置 User-Agent。
func WithUserAgent(ua string) Option {
	return func(c *client) { c.c.SetHeader("User-Agent", ua) }
}

// WithDebug 打开 resty 调试日志（打印请求与响应）。
func WithDebug(debug bool) Option {
	return func(c *client) { c.c.SetDebug(debug) }
}

// WithProxy 设置代理地址。
func WithProxy(proxyURL string) Option {
	return func(c *client) { c.c.SetProxy(proxyURL) }
}

// WithTLSClientConfig 设置 TLS 配置。
func WithTLSClientConfig(cfg *tls.Config) Option {
	return func(c *client) { c.c.SetTLSClientConfig(cfg) }
}

// WithTransport 设置自定义 RoundTripper，便于接入链路追踪、mock 等。
func WithTransport(rt http.RoundTripper) Option {
	return func(c *client) { c.c.SetTransport(rt) }
}

// WithCookieJar 设置 Cookie 容器。
func WithCookieJar(jar http.CookieJar) Option {
	return func(c *client) { c.c.SetCookieJar(jar) }
}

// WithFailOnCode 控制 body.code != 0 时是否返回 errorx.Error，默认 true。
// 关闭后可通过 resp.Body.Code / resp.Err() 自行判断。
func WithFailOnCode(fail bool) Option {
	return func(c *client) { c.failOnCode = fail }
}

// WithAllowAnyStatus 控制是否接受非 200 的 HTTP 状态码，默认 false。
// 开启后，即使状态码非 200 也会尝试按统一结构解析响应体。
func WithAllowAnyStatus(allow bool) Option {
	return func(c *client) { c.allowAnyStatus = allow }
}

// WithRestyClient 直接替换底层 resty.Client（高级定制用）。
func WithRestyClient(rc *resty.Client) Option {
	return func(c *client) {
		if rc != nil {
			c.c = rc
		}
	}
}
