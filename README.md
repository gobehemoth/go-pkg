# go-pkg

go-zero 基础组件库：统一响应、业务错误码、HTTP 客户端、日志、ORM。

```
go-pkg/
├── response/   服务端统一响应出口（HTTP 恒 200，{code,message,data}）
├── errorx/     业务错误码：Error 接口 + 40000~50000 预置码 + CodeError 实现
├── request/    基于 resty v2 的 HTTP 客户端（接口先行 + 链式 + 绑定任意结构体）
├── logx/       基于 zap 的日志系统，可整体替换 go-zero 原生 logx
├── gormx/      基于 gorm 的 ORM，可替换 go-zero 原生 sqlx
├── redisx/     共用 go-zero Redis 客户端和配置
├── jwt/        JWT 签发、鉴权与可撤销会话
├── examples/   各包调用示例（go run ./examples/<包名>）
└── doc/specs/  本地变更记录（已 gitignore）
```

[JWT 会话接入与 Redis 配置](doc/jwt-session.md)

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

## 日志（logx，基于 zap）

```yaml
Logx:                    # 字段名随意，如 log / Logx
  level: info
  format: json
  output: ./logs/app.log
  keep_days: 7
  rotation: size         # size | daily
  go_zero_stat: false        # 是否保留 go-zero 的 stat 统计日志（默认丢弃）
  go_zero_access_log: false  # 是否保留 go-zero rest 的 [HTTP] 访问日志（默认丢弃）
```

```go
logx.MustSetup(logx.Config{Level: "info", Format: "json", Output: "./logs/app.log", KeepDays: 7})
defer logx.Close()

// 1) 直接输出（与 go-zero 原生写法一致）
logx.Info("hello")
logx.Errorf("failed: %v", err)
logx.With(logx.String("uid", "1")).WithContext(ctx).Info("done")  // Logger 链，自动带 trace/span
logx.Stat("每分钟统计")   // go-zero 兼容分类：Slow / Stat / Severe / Alert

// 2) 链式构建：级别方法不传参 → 返回 Event，End() 结束并写出
logx.Info().Int("age", 20).String("name", "alice").Any("id", id).End()
logx.Error().Err(err).End()
logx.Warn().Msg("库存不足").String("sku", "A-001").End()
logx.Info().Msgf("用户 %s 下单", name).Ctx(ctx).End()
```

支持的等级：`debug` / `info` / `warn` / `error` / `fatal` / `panic`
（兼容 go-zero 别名 `slow`=warn、`stat`=info、`severe`=error）。

### 链式构建（Event）

每个级别方法（`Debug / Info / Warn / Error / Fatal / Panic / Slow / Stat / Severe`）
**不传参数**时返回 `*Event`，链式追加字段，`End()` 结束并写出：

```go
l.Info().Int("age", 20).String("name", "alice").Any("id", v).End()
l.Error().Err(err).End()
```

| 分类 | 方法 |
|---|---|
| 字段 | `Field` `Fields` `Any` `String` `Int` `Int8/16/32/64` `Uint` `Uint8/16/32/64` `Float32/64` `Bool` `Bytes` `Dur` `Time` `Err` |
| 消息 | `Msg(string)` `Msgf(format, ...)` |
| 修饰 | `Ctx(ctx)`（带 trace/span 与 ctx 字段） `Stack()`（强制堆栈） |
| 结束 | `End()` |

约定：

- **未调用 `End()` 不产生任何日志记录**；重复 `End()` 只写一次。
- 级别未开启（或 `disable_stat` 且为 stat）时返回 `nil`，所有链式方法与 `End()` 都是安全空操作。
- `Err(nil)` 不写入 `error` 字段。
- 带参数的旧写法 `l.Info("msg")` **完全兼容**，立即写出。
- `Event` 继承所在 `Logger` 的链式字段、全局字段与 `ctx`。

字段键：`time`（服务器本地时间，JSON 中固定为第一个字段）/ `level` / `content` / `caller` /
`logger` / `trace` / `span` / `duration` / `stack`。

```json
{"time":"2026-12-23 20:16:42.753","level":"error","content":"...","caller":"a.go:1","trace":"...","span":"..."}
```

时间格式可用 `time_format` 自定义（Go 时间布局），默认 `2006-01-02 15:04:05.000`。

### caller 指向业务调用点

`caller` 按**包路径过滤栈帧**得出（不是固定 skip 层数），自动跳过
`go-pkg` / `go-zero 日志层（core/logx、core/logc）` / `gorm` / `zap` / `runtime`，
因此无论封装多少层，caller 都落在业务代码上：

```json
{"caller":"handler/verifyhandler.go:20"}   // 调用 response.ParamError 的那一行
```

而不是封装库内部（`response/response.go:192`）。

业务自己写了日志封装层时，用 `caller_skip_packages` 追加要跳过的包路径前缀：

```yaml
Logx:
  caller_skip_packages:
    - github.com/foo/myapp/pkg/logger
```

框架自身产生的日志（`stat/usage.go`、`rest/handler/loghandler.go` 等）caller 仍显示框架文件位置。
不需要 caller 时设 `disable_caller: true`。

### 接管 go-zero 原生日志

`replace_go_zero`（默认 true）实现 go-zero `logx.Writer` 并 `SetWriter`，框架内部
（rest / rpc / sqlx / stat / load）的日志全部改由 zap 输出，原有 `logx.` / `logc.` 调用无需改动：

- 接管时会**先消费 go-zero 的 `logx.SetUp` 的 `setupOnce`**，`rest.MustNewServer` 之后再初始化日志也不会把 writer 换回去
- go-zero 的 **stat 统计日志**（CPU/内存、shedding_stat、qps）与 rest 的 **`[HTTP]` 访问日志**默认直接丢弃，
  不产生任何日志记录；需要时把 `go_zero_stat` / `go_zero_access_log` 打开
- 桥接日志的 `caller` 用 go-zero 传入的字段（指向真实调用点），不会与 zap 的 caller 重复

## ORM（gormx，基于 gorm）

```yaml
database:
  provider: mysql        # mysql / pgsql / sqlite
  name: hajd
  host: 127.0.0.1
  port: 3306
  username: root
  password: ***
  log_level: warn
  slow_threshold: 200ms
```

```go
db, err := gormx.New(gormx.Config{Provider: gormx.ProviderMySQL, Name: "hajd", Host: "127.0.0.1", Port: 3306})
defer db.Close()

db.AutoMigrate(&User{})
err := db.Transact(ctx, func(tx *gorm.DB) error { ... })

// SQL 日志自动走 logx（字段 sql / rows / elapsed_ms），开启 Trace 后生成 gorm.sql span
```

## 测试与示例

```bash
go test ./...
go run ./examples/errorx
go run ./examples/response
go run ./examples/request
go run ./examples/logx
go run ./examples/gormx
```
