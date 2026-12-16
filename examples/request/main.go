// Command request 演示 go-pkg/request 的用法：接口先行、链式调用、
// 绑定任意请求结构体与任意返回结构体。
//
// 运行：go run ./examples/request
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"time"

	"github.com/gobehemoth/go-pkg/request"
)

// ---------------- 数据结构 ----------------

// User 是返回结构体。
type User struct {
	Id   int64  `json:"id"`
	Name string `json:"name"`
}

// ListUsersReq 是查询参数请求结构体（按 url 标签编码）。
type ListUsersReq struct {
	Keyword string `url:"keyword"`
	Page    int    `url:"page"`
	Size    int    `url:"size,omitempty"`
}

// LoginReq 是 JSON 请求体结构体。
type LoginReq struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

// ---------------- 先封装接口，再写方法 ----------------

// UserAPI 先定义业务接口，具体方法基于 request.Client 实现。
type UserAPI interface {
	GetUser(ctx context.Context, id int64) (*User, error)
	ListUsers(ctx context.Context, req ListUsersReq) ([]User, error)
	CountUsers(ctx context.Context) (int64, error)
	Login(ctx context.Context, req LoginReq) (string, error)
	DeleteUser(ctx context.Context, id int64) error
}

// userAPI 是 UserAPI 的实现。
type userAPI struct {
	c request.Client
}

// NewUserAPI 基于 request.Client 创建实现。
func NewUserAPI(c request.Client) UserAPI {
	return &userAPI{c: c}
}

// GetUser：路径参数 + 绑定返回结构体。
func (a *userAPI) GetUser(ctx context.Context, id int64) (*User, error) {
	var out User

	_, err := a.c.Get("/users/{id}").
		PathParam("id", strconv.FormatInt(id, 10)).
		Bind(&out). // 绑定任意返回结构体（解 data）
		Send(ctx)
	if err != nil {
		return nil, err
	}

	return &out, nil
}

// ListUsers：绑定任意请求结构体到 query，返回列表。
func (a *userAPI) ListUsers(ctx context.Context, req ListUsersReq) ([]User, error) {
	var out []User

	_, err := a.c.Get("/users").
		Query(req). // 绑定任意请求结构体（按 url 标签）
		Bind(&out).
		Send(ctx)
	if err != nil {
		return nil, err
	}

	return out, nil
}

// CountUsers：标量接口，用泛型 CallValue 解 data.value。
func (a *userAPI) CountUsers(ctx context.Context) (int64, error) {
	total, _, err := request.CallValue[int64](ctx, a.c.Get("/users/count"))

	return total, err
}

// Login：绑定 JSON 请求体，返回标量 token。
func (a *userAPI) Login(ctx context.Context, req LoginReq) (string, error) {
	token, _, err := request.CallValue[string](ctx, a.c.Post("/users/login").Body(req))

	return token, err
}

// DeleteUser：无返回值接口。
func (a *userAPI) DeleteUser(ctx context.Context, id int64) error {
	_, err := a.c.Delete("/users/{id}").
		PathParam("id", strconv.FormatInt(id, 10)).
		Send(ctx)

	return err
}

// ---------------- 模拟服务端 ----------------

func newServer() *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")

		write := func(code int32, message string, data any) {
			_ = json.NewEncoder(w).Encode(map[string]any{"code": code, "message": message, "data": data})
		}
		ok := func(data any) { write(0, "success", data) }

		switch {
		case r.URL.Path == "/users/count":
			ok(map[string]any{"value": 2})

		case r.URL.Path == "/users/login":
			ok(map[string]any{"value": "token_1_alice"})

		case r.URL.Path == "/users":
			if r.URL.Query().Get("keyword") == "none" {
				ok([]User{})
				return
			}
			ok([]User{{Id: 1, Name: "alice"}, {Id: 2, Name: "bob"}})

		case r.URL.Path == "/users/404":
			write(1001, "用户不存在", map[string]any{})

		case r.URL.Path == "/users/1":
			if r.Method == http.MethodDelete {
				ok(map[string]any{})
				return
			}
			ok(User{Id: 1, Name: "alice"})

		default:
			write(40400, "请求的接口不存在", map[string]any{})
		}
	}))
}

func main() {
	srv := newServer()
	defer srv.Close()

	c := request.New(srv.URL, request.WithTimeout(3*time.Second))
	api := NewUserAPI(c)
	ctx := context.Background()

	fmt.Println("== 1. 面向接口调用 ==")

	user, err := api.GetUser(ctx, 1)
	fmt.Printf("  GetUser    : %+v err=%v\n", user, err)

	users, err := api.ListUsers(ctx, ListUsersReq{Keyword: "a", Page: 1})
	fmt.Printf("  ListUsers  : %+v err=%v\n", users, err)

	total, err := api.CountUsers(ctx)
	fmt.Printf("  CountUsers : %d err=%v\n", total, err)

	token, err := api.Login(ctx, LoginReq{Username: "alice", Password: "123"})
	fmt.Printf("  Login      : %q err=%v\n", token, err)

	err = api.DeleteUser(ctx, 1)
	fmt.Printf("  DeleteUser : err=%v\n", err)

	fmt.Println("\n== 2. 直接链式调用（绑定任意结构体）==")

	var list []User
	resp, err := c.Get("/users").
		Query(ListUsersReq{Keyword: "none"}).
		Header("X-Trace-Id", "trace-1").
		Bind(&list).
		Send(ctx)
	fmt.Printf("  空列表     : len=%d nil=%v http=%d err=%v\n", len(list), list == nil, resp.StatusCode, err)

	var body struct {
		Code    int32  `json:"code"`
		Message string `json:"message"`
		Data    User   `json:"data"`
	}
	_, err = c.Get("/users/1").BindBody(&body).Send(ctx)
	fmt.Printf("  整个响应体 : code=%d message=%s data=%+v err=%v\n", body.Code, body.Message, body.Data, err)

	fmt.Println("\n== 3. 错误处理（HTTP 恒 200，读取实际 code）==")

	_, err = api.GetUser(ctx, 404)
	fmt.Printf("  业务错误   : code=%d msg=%q isCode=%v\n",
		mustCode(err), request.MessageOf(err), request.IsCode(err, 1001))

	resp, err = c.Get("/nope").Send(ctx)
	fmt.Printf("  路由不存在 : http=%d code=%d msg=%q\n", resp.StatusCode, mustCode(err), request.MessageOf(err))
}

// mustCode 提取业务码，失败时返回 -1。
func mustCode(err error) int32 {
	code, ok := request.CodeOf(err)
	if !ok {
		return -1
	}

	return code
}
