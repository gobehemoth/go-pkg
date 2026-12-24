package jwt

import (
	"strings"
	"time"

	"github.com/gobehemoth/go-pkg/errorx"
	"github.com/golang-jwt/jwt/v4"
)

// Claims 是业务侧可见的 token 载荷。
//
// 除标准 claim（iat / exp / iss）外，业务自定义字段统一收敛到 Map，
// 签发时写入、校验时原样取出，避免为每个业务扩展自定义 claim 结构。
type Claims struct {
	// Subject 是 token 主体，通常为用户 / 会话唯一标识。
	Subject string `json:"sub"`

	// Issuer 是签发方标识（iss），签发时来自 Config.Issuer。
	Issuer string `json:"iss"`

	// IssuedAt 是签发时间（iat）。
	IssuedAt time.Time `json:"iat"`

	// ExpiresAt 是过期时间（exp）。
	ExpiresAt time.Time `json:"exp"`

	// Map 是业务自定义字段，签发时写入、校验时原样取出。
	Map map[string]any `json:"-"`
}

// Issuer 是 token 的签发器，由 Config 构造。
//
// 设计原则：接口先行。Issuer 只暴露两个方法，调用方不感知底层实现，
// 便于替换签名算法或存储实现。
type Issuer interface {
	// Issue 签发 token。claims 中的 Subject / Map 会被写入 token，
	// IssuedAt / ExpiresAt / Issuer 由签发器按配置填充。
	Issue(claims Claims) (string, error)

	// Parse 校验并解析 token，返回载荷。token 无效 / 过期 / 签名不符
	// 统一返回 errorx.CodeUnauthorized（40100）。
	Parse(token string) (*Claims, error)
}

// issuer 是 Issuer 的默认实现，基于 HMAC HS256。
type issuer struct {
	cfg    Config
	key    []byte
	method jwt.SigningMethod
}

// 编译期断言：*issuer 实现 Issuer 接口。
var _ Issuer = (*issuer)(nil)

// New 按配置构造签发器。
func New(cfg Config) (Issuer, error) {
	if err := cfg.Validate(); err != nil {
		return nil, err
	}

	c := cfg.withDefaults()
	return &issuer{
		cfg:    c,
		key:    []byte(c.Secret),
		method: jwt.SigningMethodHS256,
	}, nil
}

// MustNew 按配置构造签发器，配置非法时 panic。
func MustNew(cfg Config) Issuer {
	is, err := New(cfg)
	if err != nil {
		panic(err)
	}

	return is
}

// Issue 签发 token。
func (i *issuer) Issue(claims Claims) (string, error) {
	now := time.Now()

	exp := claims.ExpiresAt
	if exp.IsZero() {
		exp = now.Add(time.Duration(i.cfg.Expire) * time.Second)
	}

	iat := claims.IssuedAt
	if iat.IsZero() {
		iat = now
	}

	token := jwt.NewWithClaims(i.method, jwt.MapClaims{
		"sub": claims.Subject,
		"iss": i.cfg.Issuer,
		"iat": iat.Unix(),
		"exp": exp.Unix(),
	})

	if len(claims.Map) > 0 {
		for k, v := range claims.Map {
			token.Claims.(jwt.MapClaims)[k] = v
		}
	}

	signed, err := token.SignedString(i.key)
	if err != nil {
		return "", errorx.Wrap(errorx.CodeInternal, "jwt: 签发失败", err)
	}

	return signed, nil
}

// Parse 校验并解析 token。
func (i *issuer) Parse(raw string) (*Claims, error) {
	if strings.TrimSpace(raw) == "" {
		return nil, errorx.ErrUnauthorized.WithMessage("jwt: token 不能为空")
	}

	token, err := jwt.Parse(raw, func(t *jwt.Token) (any, error) {
		if t.Method != i.method {
			return nil, errorx.New(errorx.CodeUnauthorized, "jwt: 不支持的签名算法")
		}
		return i.key, nil
	}, jwt.WithValidMethods([]string{i.method.Alg()}))

	if err != nil {
		// 过期 / 无效 / 签名不符等，统一收敛为 40100，避免泄露细节
		return nil, errorx.ErrUnauthorized.WithCause(err)
	}

	claims, ok := token.Claims.(jwt.MapClaims)
	if !ok || !token.Valid {
		return nil, errorx.ErrUnauthorized
	}

	out := &Claims{Map: map[string]any{}}

	if v, ok := claims["sub"].(string); ok {
		out.Subject = v
	}
	if v, ok := claims["iss"].(string); ok {
		out.Issuer = v
	}
	if v, ok := claims["iat"].(float64); ok {
		out.IssuedAt = time.Unix(int64(v), 0)
	}
	if v, ok := claims["exp"].(float64); ok {
		out.ExpiresAt = time.Unix(int64(v), 0)
	}

	for k, v := range claims {
		switch k {
		case "sub", "iss", "iat", "exp":
			continue
		default:
			out.Map[k] = v
		}
	}

	// 若配置了 Issuer，则校验 iss 一致性
	if i.cfg.Issuer != "" && out.Issuer != i.cfg.Issuer {
		return nil, errorx.ErrUnauthorized.WithMessage("jwt: 签发方不符")
	}

	return out, nil
}
