// Package jwt 提供基于 HMAC（HS256）的 token 签发 / 校验能力，
// 以及可直接挂到 go-zero rest 路由上的鉴权中间件。
//
// 设计原则与组件库其他包一致：
//
//   - 接口先行：签发 / 校验只依赖 Claims 结构，错误统一走 errorx.Error，
//     便于被 response / request 识别并透出 code / message。
//   - 配置驱动：Config 同时带 json + yaml tag，可直接作为业务工程 config.Config
//     的一个字段，由 go-zero conf 从 etc/*.yaml 加载。
//   - 校验失败（token 缺失 / 无效 / 过期 / 签名不符）一律对应 errorx.CodeUnauthorized
//     （40100），由中间件写统一响应，HTTP 状态码恒为 200。
package jwt

import (
	"strings"

	"github.com/gobehemoth/go-pkg/errorx"
)

// 默认值。
const (
	// DefaultHeaderKey 是默认的 token 请求头名。
	DefaultHeaderKey = "Authorization"

	// DefaultScheme 是 Authorization 头的默认 scheme 前缀，如 "Bearer <token>"。
	DefaultScheme = "Bearer"

	// DefaultExpire 是默认过期时长（秒），2 小时。
	DefaultExpire int64 = 7200
)

// Config 是 token 签发与校验的配置。
//
// json tag 兼容 go-zero conf 加载（支持 optional / default）；
// yaml tag 便于 yaml 反序列化。
type Config struct {
	// Secret 是 HMAC 签名密钥（HS256）。为空时无法签发 / 校验。
	Secret string `json:"secret" yaml:"secret"`

	// Expire 是 token 过期时长（秒），默认 DefaultExpire（2 小时）。
	Expire int64 `json:"expire,default=7200" yaml:"expire"`

	// Issuer 是 token 签发方标识，写入 iss claim，校验时若配置则一并比对。
	Issuer string `json:"issuer,optional" yaml:"issuer"`

	// HeaderKey 是携带 token 的请求头名，默认 DefaultHeaderKey（Authorization）。
	HeaderKey string `json:"header_key,optional" yaml:"header_key"`

	// Scheme 是请求头值的 scheme 前缀，默认 DefaultScheme（Bearer）。
	// 设为空串表示请求头值就是纯 token，不带前缀。
	Scheme string `json:"scheme,optional" yaml:"scheme"`
}

// withDefaults 补齐零值字段，使手工构造 Config 时也能拿到合理默认值。
func (c Config) withDefaults() Config {
	if strings.TrimSpace(c.HeaderKey) == "" {
		c.HeaderKey = DefaultHeaderKey
	}
	if c.Scheme == "" {
		c.Scheme = DefaultScheme
	}
	if c.Expire <= 0 {
		c.Expire = DefaultExpire
	}

	return c
}

// Validate 校验配置合法性。
func (c Config) Validate() error {
	cfg := c.withDefaults()

	if strings.TrimSpace(cfg.Secret) == "" {
		return errorx.New(errorx.CodeInvalidParam, "jwt: secret 不能为空")
	}

	return nil
}
