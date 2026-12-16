package request

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"testing"
)

// listReq 演示「任意请求结构体」绑定到 query。
type listReq struct {
	Keyword string   `url:"keyword"`
	Page    int      `url:"page"`
	Size    int      `url:"size,omitempty"`
	Tags    []string `url:"tag"`
	Skip    string   `url:"-"`
}

// createUserReq 演示「任意请求结构体」绑定到 body。
type createUserReq struct {
	Name string `json:"name"`
	Age  int    `json:"age"`
}

// TestChainQuery 校验 query 的多种绑定形态。
func TestChainQuery(t *testing.T) {
	srv := newTestServer()
	defer srv.Close()

	c := New(srv.URL)

	t.Run("结构体", func(t *testing.T) {
		var echo struct {
			Query url.Values `json:"query"`
		}

		_, err := c.Get("/echo").
			Query(listReq{Keyword: "go", Page: 2, Tags: []string{"a", "b"}, Skip: "x"}).
			Bind(&echo).
			Send(nil)
		if err != nil {
			t.Fatalf("请求失败: %v", err)
		}

		if echo.Query.Get("keyword") != "go" || echo.Query.Get("page") != "2" {
			t.Errorf("query 不符: %v", echo.Query)
		}
		if _, ok := echo.Query["size"]; ok {
			t.Errorf("omitempty 未生效: %v", echo.Query)
		}
		if len(echo.Query["tag"]) != 2 {
			t.Errorf("切片参数不符: %v", echo.Query)
		}
		if _, ok := echo.Query["Skip"]; ok {
			t.Errorf(`url:"-" 字段不应出现: %v`, echo.Query)
		}
	})

	t.Run("map 与单参数", func(t *testing.T) {
		var echo struct {
			Query url.Values `json:"query"`
		}

		_, err := c.Get("/echo").
			Query(map[string]any{"a": 1, "b": "x"}).
			QueryParam("c", "3").
			Bind(&echo).
			Send(nil)
		if err != nil {
			t.Fatalf("请求失败: %v", err)
		}

		if echo.Query.Get("a") != "1" || echo.Query.Get("b") != "x" || echo.Query.Get("c") != "3" {
			t.Errorf("query 不符: %v", echo.Query)
		}
	})

	t.Run("原始查询串", func(t *testing.T) {
		var echo struct {
			Query url.Values `json:"query"`
		}

		if _, err := c.Get("/echo").Query("k=v&n=1").Bind(&echo).Send(nil); err != nil {
			t.Fatalf("请求失败: %v", err)
		}
		if echo.Query.Get("k") != "v" || echo.Query.Get("n") != "1" {
			t.Errorf("query 不符: %v", echo.Query)
		}
	})

	t.Run("编码失败", func(t *testing.T) {
		resp, err := c.Get("/echo").Query(123).Send(nil)
		if err == nil {
			t.Fatal("不支持的 query 类型应返回 error")
		}
		if resp != nil {
			t.Error("编码失败时不应发出请求")
		}
	})
}

// TestChainPathParams 校验路径参数绑定。
func TestChainPathParams(t *testing.T) {
	srv := newTestServer()
	defer srv.Close()

	c := New(srv.URL)

	var echo struct {
		Path string `json:"path"`
	}

	if _, err := c.Get("/echo/{a}/{b}").PathParam("a", "1").PathParams(map[string]string{"b": "2"}).Bind(&echo).Send(nil); err != nil {
		t.Fatalf("请求失败: %v", err)
	}
	if echo.Path != "/echo/1/2" {
		t.Errorf("path = %q，期望 /echo/1/2", echo.Path)
	}
}

// TestChainBodyAndForm 校验请求体与表单绑定。
func TestChainBodyAndForm(t *testing.T) {
	srv := newTestServer()
	defer srv.Close()

	c := New(srv.URL)

	t.Run("JSON 结构体", func(t *testing.T) {
		var echo struct {
			Body createUserReq `json:"body"`
		}

		if _, err := c.Post("/echo").Body(createUserReq{Name: "alice", Age: 18}).Bind(&echo).Send(nil); err != nil {
			t.Fatalf("请求失败: %v", err)
		}
		if echo.Body.Name != "alice" || echo.Body.Age != 18 {
			t.Errorf("服务端收到的 body 不符: %+v", echo.Body)
		}
	})

	t.Run("表单", func(t *testing.T) {
		var echo struct {
			Form url.Values `json:"form"`
		}

		if _, err := c.Post("/echo").FormData(map[string]string{"name": "bob"}).Bind(&echo).Send(nil); err != nil {
			t.Fatalf("请求失败: %v", err)
		}
		if echo.Form.Get("name") != "bob" {
			t.Errorf("表单不符: %v", echo.Form)
		}
	})
}

// TestChainHeadersAndAuth 校验单次请求头与认证。
func TestChainHeadersAndAuth(t *testing.T) {
	srv := newTestServer()
	defer srv.Close()

	c := New(srv.URL)

	var echo struct {
		Header map[string]string `json:"header"`
	}

	_, err := c.Get("/echo").
		Header("X-Trace-Id", "t-1").
		Headers(map[string]string{"X-Extra": "v"}).
		AuthToken("req-token").
		Bind(&echo).
		Send(nil)
	if err != nil {
		t.Fatalf("请求失败: %v", err)
	}

	if echo.Header["X-Trace-Id"] != "t-1" {
		t.Errorf("请求头未生效: %v", echo.Header)
	}
	if echo.Header["Authorization"] != "Bearer req-token" {
		t.Errorf("请求级 Token 未生效: %q", echo.Header["Authorization"])
	}
}

// TestBindVariants 校验三种返回结构体绑定方式。
func TestBindVariants(t *testing.T) {
	srv := newTestServer()
	defer srv.Close()

	c := New(srv.URL)

	t.Run("Bind 对象", func(t *testing.T) {
		var u testUser
		if _, err := c.Get("/users/1").Bind(&u).Send(nil); err != nil {
			t.Fatalf("请求失败: %v", err)
		}
		if u.Id != 1 || u.Name != "alice" {
			t.Errorf("解包结果不符: %+v", u)
		}
	})

	t.Run("Bind 列表", func(t *testing.T) {
		var list []testUser
		if _, err := c.Get("/users").Bind(&list).Send(nil); err != nil {
			t.Fatalf("请求失败: %v", err)
		}
		if len(list) != 2 {
			t.Errorf("列表长度 = %d，期望 2", len(list))
		}
	})

	t.Run("Bind 空列表", func(t *testing.T) {
		var list []testUser
		if _, err := c.Get("/users").QueryParam("keyword", "none").Bind(&list).Send(nil); err != nil {
			t.Fatalf("请求失败: %v", err)
		}
		if list == nil || len(list) != 0 {
			t.Errorf("期望空数组而非 nil: %#v", list)
		}
	})

	t.Run("BindValue 标量", func(t *testing.T) {
		var n int64
		if _, err := c.Get("/users/count").BindValue(&n).Send(nil); err != nil {
			t.Fatalf("请求失败: %v", err)
		}
		if n != 5 {
			t.Errorf("value = %d，期望 5", n)
		}
	})

	t.Run("BindBody 整个响应体", func(t *testing.T) {
		var body struct {
			Code    int32    `json:"code"`
			Message string   `json:"message"`
			Data    testUser `json:"data"`
		}
		if _, err := c.Get("/users/1").BindBody(&body).Send(nil); err != nil {
			t.Fatalf("请求失败: %v", err)
		}
		if body.Code != 0 || body.Message != "success" || body.Data.Name != "alice" {
			t.Errorf("响应体解包不符: %+v", body)
		}
	})

	t.Run("多重绑定", func(t *testing.T) {
		var (
			body struct {
				Code int32 `json:"code"`
			}
			data  testUser
			value string
		)

		// /users/login 的 data 是 {"value": ...}，data 与 value 同时绑定
		if _, err := c.Post("/users/login").BindBody(&body).Bind(&data).BindValue(&value).Send(nil); err != nil {
			t.Fatalf("请求失败: %v", err)
		}
		if body.Code != 0 || value != "token_1" {
			t.Errorf("多重绑定结果不符: body=%+v value=%q", body, value)
		}
	})
}

// TestCallGenerics 校验泛型 Call / CallValue。
func TestCallGenerics(t *testing.T) {
	srv := newTestServer()
	defer srv.Close()

	c := New(srv.URL)
	ctx := context.Background()

	u, resp, err := Call[*testUser](ctx, c.Get("/users/{id}").PathParam("id", "1"))
	if err != nil {
		t.Fatalf("请求失败: %v", err)
	}
	if u == nil || u.Name != "alice" {
		t.Errorf("解包结果不符: %+v", u)
	}
	if resp.StatusCode != http.StatusOK {
		t.Errorf("状态码 = %d", resp.StatusCode)
	}

	token, _, err := CallValue[string](ctx, c.Post("/users/login"))
	if err != nil {
		t.Fatalf("请求失败: %v", err)
	}
	if token != "token_1" {
		t.Errorf("token = %q", token)
	}

	list, _, err := Call[[]testUser](ctx, c.Get("/users"))
	if err != nil {
		t.Fatalf("请求失败: %v", err)
	}
	if len(list) != 2 {
		t.Errorf("列表长度 = %d", len(list))
	}
}

// TestBusinessError 校验业务错误返回 errorx.Error 且不执行绑定。
func TestBusinessError(t *testing.T) {
	srv := newTestServer()
	defer srv.Close()

	c := New(srv.URL)

	var u testUser
	resp, err := c.Get("/users/404").Bind(&u).Send(nil)
	if err == nil {
		t.Fatal("业务错误应返回 error")
	}
	if resp == nil {
		t.Fatal("业务错误时仍应返回 resp 供排查")
	}

	code, ok := CodeOf(err)
	if !ok || code != 1001 {
		t.Errorf("业务码 = %d ok=%v，期望 1001", code, ok)
	}
	if !IsCode(err, 1001) || MessageOf(err) != "用户不存在" {
		t.Errorf("错误辅助函数结果不符: %v", err)
	}
	if resp.OK() {
		t.Error("code != 0 时 OK() 应为 false")
	}
	if u.Id != 0 {
		t.Error("业务错误时不应执行绑定解包")
	}

	// 泛型写法同样返回错误与零值
	got, _, err := Call[*testUser](context.Background(), c.Get("/users/404"))
	if err == nil || got != nil {
		t.Errorf("泛型调用应返回错误与零值: got=%v err=%v", got, err)
	}
}

// TestNotFoundRoute 校验路由不存在时读取实际 code。
func TestNotFoundRoute(t *testing.T) {
	srv := newTestServer()
	defer srv.Close()

	c := New(srv.URL)

	resp, err := c.Get("/nope").Send(nil)
	if err == nil {
		t.Fatal("应返回业务错误")
	}
	if resp.StatusCode != http.StatusOK {
		t.Errorf("HTTP 状态码 = %d，期望 200", resp.StatusCode)
	}
	if code, _ := CodeOf(err); code != 40400 {
		t.Errorf("code = %d，期望 40400", code)
	}
}

// TestNullData 校验 data 为 null 时的绑定行为。
func TestNullData(t *testing.T) {
	srv := newTestServer()
	defer srv.Close()

	c := New(srv.URL)

	var u testUser
	if _, err := c.Get("/null-data").Bind(&u).Send(nil); !errors.Is(err, ErrNoData) {
		t.Errorf("data 为 null 时应返回 ErrNoData，实际 %v", err)
	}
}

// TestContextCancel 校验已取消的 context 不会发出成功请求。
func TestContextCancel(t *testing.T) {
	srv := newTestServer()
	defer srv.Close()

	c := New(srv.URL)

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	if _, err := c.Get("/echo").Send(ctx); err == nil {
		t.Error("已取消的 context 应返回 error")
	}
}

// TestNilContext 校验 ctx 为 nil 时按 Background 处理。
func TestNilContext(t *testing.T) {
	srv := newTestServer()
	defer srv.Close()

	c := New(srv.URL)

	if _, err := c.Get("/empty").Send(nil); err != nil {
		t.Errorf("ctx 为 nil 应按 Background 处理: %v", err)
	}
}
