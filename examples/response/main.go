// Command response 演示 go-pkg/response 的统一响应出口与各类错误兜底。
//
// 运行：go run ./examples/response
package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"

	"github.com/gobehemoth/go-pkg/errorx"
	"github.com/gobehemoth/go-pkg/response"
)

type User struct {
	Id   int64  `json:"id"`
	Name string `json:"name"`
}

// show 打印一次响应的 HTTP 状态码与响应体。
func show(title string, rec *httptest.ResponseRecorder) {
	fmt.Printf("  %-14s HTTP %d  %s", title, rec.Code, rec.Body.String())
	if rec.Body.Len() > 0 && rec.Body.String()[len(rec.Body.String())-1] != '\n' {
		fmt.Println()
	}
}

func main() {
	ctx := context.Background()

	fmt.Println("== 1. data 形态归一化（HTTP 恒为 200）==")
	cases := []struct {
		title string
		data  any
	}{
		{"空", nil},
		{"nil 指针", (*User)(nil)},
		{"结构体", User{Id: 1, Name: "alice"}},
		{"对象列表", []User{{Id: 1, Name: "alice"}, {Id: 2, Name: "bob"}}},
		{"nil 切片", []User(nil)},
		{"字符串", "token_1"},
		{"布尔", true},
		{"数值", int64(5)},
	}

	for _, c := range cases {
		rec := httptest.NewRecorder()
		response.Ok(ctx, rec, c.data)
		show(c.title, rec)
	}

	fmt.Println("\n== 2. 错误出口（HTTP 仍为 200，读取 code / message）==")

	rec := httptest.NewRecorder()
	response.Fail(ctx, rec, errorx.New(1001, "用户不存在"))
	show("业务错误", rec)

	rec = httptest.NewRecorder()
	response.Fail(ctx, rec, errors.New("db connection refused: 10.0.0.1:3306"))
	show("未知错误", rec)

	rec = httptest.NewRecorder()
	response.ParamError(ctx, rec, errors.New(`field "username" is not set`))
	show("参数错误", rec)

	rec = httptest.NewRecorder()
	response.NotFoundHandler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/nope", nil))
	show("路由不存在", rec)

	rec = httptest.NewRecorder()
	response.UnauthorizedHandler(rec, httptest.NewRequest(http.MethodGet, "/profile", nil), errors.New("token expired"))
	show("鉴权失败", rec)

	rec = httptest.NewRecorder()
	response.RecoverMiddleware(func(w http.ResponseWriter, r *http.Request) {
		panic("boom!")
	})(rec, httptest.NewRequest(http.MethodGet, "/boom", nil))
	show("panic", rec)

	fmt.Println("\n== 3. 自定义业务错误（实现 errorx.Error 接口即可）==")
	rec = httptest.NewRecorder()
	response.Fail(ctx, rec, &OrderError{CodeError: errorx.New(20001, "订单不存在"), OrderID: 9527})
	show("订单错误", rec)

	fmt.Println("\n== 4. 接入 go-zero（main.go 片段）==")
	fmt.Println(`  httpx.SetErrorHandlerCtx(response.ErrorHandler)
  server := rest.MustNewServer(c.RestConf,
      rest.WithNotFoundHandler(response.NotFoundHandler()),
      rest.WithUnauthorizedCallback(response.UnauthorizedHandler),
  )
  server.Use(response.RecoverMiddleware) // 配合 etc 中 Middlewares.Recover: false`)
}

// OrderError 演示用户自定义业务错误：内嵌 *errorx.CodeError 即可被统一响应识别。
type OrderError struct {
	*errorx.CodeError
	OrderID int64
}
