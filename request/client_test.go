package request

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// testUser 是测试用的返回结构体。
type testUser struct {
	Id   int64  `json:"id"`
	Name string `json:"name"`
}

// echoData 把请求信息原样回传，便于校验链式配置是否生效。
func echoData(r *http.Request) map[string]any {
	var body any

	// 表单请求交给 ParseForm 处理，不能提前读掉 body
	isForm := strings.HasPrefix(r.Header.Get("Content-Type"), "application/x-www-form-urlencoded")
	if r.Body != nil && !isForm {
		raw, _ := io.ReadAll(r.Body)
		if len(raw) > 0 {
			_ = json.Unmarshal(raw, &body)
		}
	}

	_ = r.ParseForm()

	return map[string]any{
		"method": r.Method,
		"path":   r.URL.Path,
		"query":  r.URL.Query(),
		"header": map[string]string{
			"X-Trace-Id":    r.Header.Get("X-Trace-Id"),
			"Authorization": r.Header.Get("Authorization"),
			"User-Agent":    r.Header.Get("User-Agent"),
			"Content-Type":  r.Header.Get("Content-Type"),
		},
		"body": body,
		"form": r.PostForm,
	}
}

// newTestServer 模拟一个遵循统一响应结构的服务端。
func newTestServer() *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")

		write := func(payload any) { _ = json.NewEncoder(w).Encode(payload) }
		ok := func(data any) {
			write(map[string]any{"code": 0, "message": "success", "data": data})
		}

		switch {
		case strings.HasPrefix(r.URL.Path, "/echo"):
			ok(echoData(r))

		case r.URL.Path == "/users/count":
			ok(map[string]any{"value": 5})

		case r.URL.Path == "/users/exists":
			ok(map[string]any{"value": true})

		case r.URL.Path == "/users/login":
			ok(map[string]any{"value": "token_1"})

		case r.URL.Path == "/users":
			if r.URL.Query().Get("keyword") == "none" {
				ok([]testUser{})
				return
			}
			ok([]testUser{{Id: 1, Name: "alice"}, {Id: 2, Name: "bob"}})

		case strings.HasPrefix(r.URL.Path, "/users/"):
			if strings.HasSuffix(r.URL.Path, "/404") {
				write(map[string]any{"code": 1001, "message": "用户不存在", "data": map[string]any{}})
				return
			}
			ok(testUser{Id: 1, Name: "alice"})

		case r.URL.Path == "/empty":
			ok(map[string]any{})

		case r.URL.Path == "/null-data":
			write(map[string]any{"code": 0, "message": "success", "data": nil})

		case r.URL.Path == "/bad-status":
			w.WriteHeader(http.StatusServiceUnavailable)

		case r.URL.Path == "/not-json":
			_, _ = w.Write([]byte("hello"))

		case r.URL.Path == "/slow":
			time.Sleep(300 * time.Millisecond)
			ok(map[string]any{})

		default:
			write(map[string]any{"code": 40400, "message": "请求的接口不存在", "data": map[string]any{}})
		}
	}))
}

// TestNewDefaults 校验构造函数与默认值。
func TestNewDefaults(t *testing.T) {
	c := New("http://127.0.0.1:8888/")

	if c.BaseURL() != "http://127.0.0.1:8888" {
		t.Errorf("BaseURL = %q，末尾斜杠应被忽略", c.BaseURL())
	}
	if c.Resty() == nil {
		t.Error("Resty() 不应为 nil")
	}

	builders := map[string]Request{
		http.MethodGet:     c.Get("/x"),
		http.MethodPost:    c.Post("/x"),
		http.MethodPut:     c.Put("/x"),
		http.MethodPatch:   c.Patch("/x"),
		http.MethodDelete:  c.Delete("/x"),
		http.MethodHead:    c.Head("/x"),
		http.MethodOptions: c.Request(http.MethodOptions, "/x"),
	}
	for method, r := range builders {
		if r == nil {
			t.Errorf("%s 构建器为 nil", method)
		}
	}
}

// TestClientMethods 校验各方法构建器发出的是对应 HTTP 方法。
func TestClientMethods(t *testing.T) {
	srv := newTestServer()
	defer srv.Close()

	c := New(srv.URL)

	cases := map[string]func() Request{
		http.MethodGet:    func() Request { return c.Get("/echo") },
		http.MethodPost:   func() Request { return c.Post("/echo") },
		http.MethodPut:    func() Request { return c.Put("/echo") },
		http.MethodPatch:  func() Request { return c.Patch("/echo") },
		http.MethodDelete: func() Request { return c.Delete("/echo") },
	}

	for wantMethod, build := range cases {
		t.Run(wantMethod, func(t *testing.T) {
			var echo struct {
				Method string `json:"method"`
			}

			resp, err := build().Bind(&echo).Send(nil)
			if err != nil {
				t.Fatalf("请求失败: %v", err)
			}
			if resp.StatusCode != http.StatusOK {
				t.Fatalf("状态码 = %d", resp.StatusCode)
			}
			if echo.Method != wantMethod {
				t.Errorf("method = %q，期望 %q", echo.Method, wantMethod)
			}
		})
	}
}

// TestClientOptions 校验客户端级别选项。
func TestClientOptions(t *testing.T) {
	srv := newTestServer()
	defer srv.Close()

	c := New(srv.URL,
		WithHeader("X-Trace-Id", "trace-1"),
		WithHeaders(map[string]string{"X-Extra": "v"}),
		WithBearerToken("tok"),
		WithUserAgent("go-pkg-test"),
	)

	var echo struct {
		Header map[string]string `json:"header"`
	}
	if _, err := c.Get("/echo").Bind(&echo).Send(nil); err != nil {
		t.Fatalf("请求失败: %v", err)
	}

	if echo.Header["X-Trace-Id"] != "trace-1" {
		t.Errorf("公共请求头未生效: %v", echo.Header)
	}
	if echo.Header["Authorization"] != "Bearer tok" {
		t.Errorf("Bearer Token 未生效: %q", echo.Header["Authorization"])
	}
	if echo.Header["User-Agent"] != "go-pkg-test" {
		t.Errorf("User-Agent 未生效: %q", echo.Header["User-Agent"])
	}
}

// TestWithTimeout 校验超时生效。
func TestWithTimeout(t *testing.T) {
	srv := newTestServer()
	defer srv.Close()

	c := New(srv.URL, WithTimeout(50*time.Millisecond))

	if _, err := c.Get("/slow").Send(nil); err == nil {
		t.Error("超时请求应返回 error")
	}
}

// TestWithFailOnCode 校验关闭业务码自动报错后由调用方自行判断。
func TestWithFailOnCode(t *testing.T) {
	srv := newTestServer()
	defer srv.Close()

	c := New(srv.URL, WithFailOnCode(false))

	resp, err := c.Get("/users/404").Send(nil)
	if err != nil {
		t.Fatalf("关闭 failOnCode 后不应返回 error: %v", err)
	}
	if resp.Body.Code != 1001 {
		t.Errorf("code = %d，期望 1001", resp.Body.Code)
	}
	if resp.Err() == nil || !IsCode(resp.Err(), 1001) {
		t.Error("resp.Err() 应返回业务错误")
	}
}

// TestWithAllowAnyStatus 校验允许非 200 后仍会尝试解析响应体。
func TestWithAllowAnyStatus(t *testing.T) {
	srv := newTestServer()
	defer srv.Close()

	c := New(srv.URL, WithAllowAnyStatus(true))

	resp, err := c.Get("/bad-status").Send(nil)
	if err == nil {
		t.Fatal("空 body 仍应返回解析错误")
	}

	var parseErr *BodyParseError
	if !errors.As(err, &parseErr) {
		t.Fatalf("期望 *BodyParseError，实际 %T: %v", err, err)
	}
	if resp.StatusCode != http.StatusServiceUnavailable {
		t.Errorf("状态码 = %d", resp.StatusCode)
	}
}

// TestBaseURLJoin 校验相对路径与绝对地址的拼接。
func TestBaseURLJoin(t *testing.T) {
	srv := newTestServer()
	defer srv.Close()

	c := New(srv.URL)

	for _, path := range []string{"/echo", "echo"} {
		var echo struct {
			Path string `json:"path"`
		}
		if _, err := c.Get(path).Bind(&echo).Send(nil); err != nil {
			t.Fatalf("请求 %q 失败: %v", path, err)
		}
		if echo.Path != "/echo" {
			t.Errorf("path = %q，期望 /echo", echo.Path)
		}
	}

	// 绝对地址忽略 baseURL
	var echo struct {
		Path string `json:"path"`
	}
	if _, err := c.Get(srv.URL + "/echo").Bind(&echo).Send(nil); err != nil {
		t.Fatalf("绝对地址请求失败: %v", err)
	}
	if echo.Path != "/echo" {
		t.Errorf("path = %q", echo.Path)
	}
}
