package jwt

import (
	"context"
	"net/http"
	"strings"

	"github.com/gobehemoth/go-pkg/response"

	"github.com/zeromicro/go-zero/rest"
)

// contextKey 是 Claims 注入 context 的键，未导出防止外部误用。
type contextKey struct{}

// FromContext 从 context 取出中间件注入的 Claims；未经过鉴权时返回 nil。
func FromContext(ctx context.Context) *Claims {
	if v, ok := ctx.Value(contextKey{}).(*Claims); ok {
		return v
	}
	return nil
}

// Handler 返回 go-zero rest 的鉴权中间件。
//
// 用法：
//
//	issuer, _ := jwt.New(c.Jwt)
//	server.Use(jwt.Handler(issuer))            // 全站鉴权
//
// 或配合 api 的 @server(middleware: ...) 注解做按路由鉴权（由 goctl 注入到 handler）。
//
// 校验失败时直接写统一响应（HTTP 200 + code=40100），不再放行到业务。
func Handler(is Issuer) rest.Middleware {
	return func(next http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			token := extractToken(r)
			claims, err := is.Parse(token)
			if err != nil {
				writeUnauthorized(w, r, err)
				return
			}

			ctx := context.WithValue(r.Context(), contextKey{}, claims)
			next(w, r.WithContext(ctx))
		}
	}
}

// extractToken 从请求头取 token，去掉 scheme 前缀。
//
// 默认从 Authorization: Bearer <token> 读取；HeaderKey / Scheme 由 Config 控制，
// 但中间件只依赖 Issuer 接口，因此这里按通用约定处理 Authorization + Bearer。
func extractToken(r *http.Request) string {
	auth := r.Header.Get(DefaultHeaderKey)
	if auth == "" {
		return ""
	}

	// 兼容 "Bearer xxx" 与纯 "xxx" 两种写法
	parts := strings.SplitN(auth, " ", 2)
	if len(parts) == 2 && strings.EqualFold(parts[0], DefaultScheme) {
		return strings.TrimSpace(parts[1])
	}

	return strings.TrimSpace(auth)
}

// writeUnauthorized 写统一未授权响应。
//
// 统一走 response.UnauthorizedHandler：固定 HTTP 200 + code=40100 + 统一文案，
// 与组件库既有约定完全一致；具体失败原因（过期 / 无效 / 签名不符）只写日志不泄露。
func writeUnauthorized(w http.ResponseWriter, r *http.Request, err error) {
	response.UnauthorizedHandler(w, r, err)
}
