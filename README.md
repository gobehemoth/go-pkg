# go-pkg

go-zero 基础组件库：统一响应、业务错误码、HTTP 客户端。

```
go-pkg/
├── response/   服务端统一响应出口（HTTP 恒 200，{code,message,data}）
├── errorx/     业务错误码：Error 接口 + 40000~50000 预置码 + CodeError 实现
├── request/    基于 resty v2 的 HTTP 客户端（接口先行 + 链式 + 绑定任意结构体）
├── examples/   各包调用示例（go run ./examples/<包名>）
└── doc/specs/  本地变更记录（已 gitignore）
```

## 统一响应契约

- 响应体固定 `{"code":int32,"message":string,"data":object|list}`，**HTTP 状态码恒为 200**，
  成功与失败只由 body 的 `code` / `message` 表达。
- data 归一化：nil / nil 指针 / nil map -> `{}`；结构体 / map -> 原样对象；
  切片 -> 数组（nil -> `[]`）；标量 -> `{"value": x}`。

## 服务端

```go
// handler
response.Ok(r.Context(), w, resp)
response.Fail(r.Context(), w, err)        // 实现了 errorx.Error 的错误透出业务码
response.ParamError(r.Context(), w, err)  // 参数错误 code=40001

// main.go
httpx.SetErrorHandlerCtx(response.ErrorHandler)
server := rest.MustNewServer(c.RestConf,
    rest.WithNotFoundHandler(response.NotFoundHandler()),
    rest.WithUnauthorizedCallback(response.UnauthorizedHandler),
)
server.Use(response.RecoverMiddleware) // 配合 etc 中 Middlewares.Recover: false
```

## 业务错误

```go
return nil, errorx.New(1001, "用户不存在")   // 通用实现
return nil, errorx.ErrNotFound              // 预置哨兵

// 自定义：内嵌 *errorx.CodeError，或自行实现 errorx.Error 接口
type OrderError struct {
    *errorx.CodeError
    OrderID int64
}
```

## 客户端

```go
c := request.New("http://127.0.0.1:8888", request.WithTimeout(3*time.Second))

var user User
resp, err := c.Get("/users/{id}").
    PathParam("id", "1").
    Header("X-Trace-Id", traceID).
    Bind(&user).   // 绑定任意返回结构体（解 data）
    Send(ctx)

// 泛型等价写法
user, resp, err := request.Call[*User](ctx, c.Get("/users/{id}").PathParam("id", "1"))
total, resp, err := request.CallValue[int64](ctx, c.Get("/users/count"))
```

错误约定：HTTP != 200 -> `*HTTPError`；非统一 JSON -> `*BodyParseError`；
`code != 0` -> `errorx.Error`（`request.CodeOf / IsCode / MessageOf` 提取）。

## 测试与示例

```bash
go test ./...
go run ./examples/errorx
go run ./examples/response
go run ./examples/request
```
