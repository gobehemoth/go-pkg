# JWT 会话

业务工程可以用同一套 JWT 接口在进程内存和 Redis 之间切换。配置中的 `secret` 直接作为签名密钥读取。

会话保存签发给客户端的完整 JWT。Redis 的键为 `key_prefix + jti`，值可直接用作 Bearer Token。升级后旧版摘要会话需要重新登录。

```yaml
Jwt:
  secret: "请替换成项目的随机签名密钥"
  expire: 7200
  issuer: verify
  use_redis: true
  key_prefix: "verify:prod:jwt:"

Redis:
  Host: "10.0.0.5"
  Port: 6379
  Db: 0
  UserName: default
  PassWord: ''
  UseSsl: false
```

在业务配置结构中加入以下字段。关闭或省略 `use_redis` 时可以省略 `Redis` 整段。

```go
Jwt   jwt.SessionConfig
Redis *redisx.Config `json:",optional"`
```

在 `ServiceContext` 中持有一个会话管理器，供登录、鉴权和退出复用。同一个 Redis 客户端也可以注入其他业务组件。

```go
var client *redisx.Client
if c.Jwt.UseRedis && c.Redis != nil {
    client = redisx.MustNew(*c.Redis)
}
sessions := jwt.MustNewSession(c.Jwt, client)
```

- 登录时调用 `sessions.Issue(ctx, jwt.Claims{Subject: userID})`。
- 在受保护路由挂载 `jwt.SessionHandler(sessions)`。业务通过 `jwt.FromContext(ctx)` 读取已校验的 Claims。
- 退出时调用 `sessions.Revoke(r.Context(), sessions.TokenFromRequest(r))`，撤销当前设备的 Token。

Redis 模式要求客户端和 `key_prefix`。`Host` 和 `Port` 分开配置，`Db` 选择 Redis 数据库，`UseSsl` 开启 TLS 并验证服务器证书。Redis 故障时返回服务端错误。多个服务实例共享会话时，使用相同的密钥、签发方、键前缀和 Redis 数据库。内存模式中的会话随进程结束而失效。切换存储或从原有无状态 JWT 接口迁移时，用户需要重新登录。
