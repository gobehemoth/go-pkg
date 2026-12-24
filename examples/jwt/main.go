// jwt 包示例：签发 token、校验 token、挂载鉴权中间件。
package main

import (
	"context"
	"fmt"
	"net/http"

	"github.com/gobehemoth/go-pkg/jwt"
	"github.com/gobehemoth/go-pkg/response"

	"github.com/zeromicro/go-zero/rest"
)

func main() {
	// 1. 从配置构造签发器
	issuer, err := jwt.New(jwt.Config{
		Secret: "demo-secret",
		Expire: 3600,
		Issuer: "demo",
	})
	if err != nil {
		panic(err)
	}

	// 2. 签发一个 token
	token, err := issuer.Issue(jwt.Claims{
		Subject: "user-1",
		Map:     map[string]any{"role": "admin"},
	})
	if err != nil {
		panic(err)
	}
	fmt.Println("token:", token)

	// 3. 校验
	claims, err := issuer.Parse(token)
	if err != nil {
		panic(err)
	}
	fmt.Printf("claims: sub=%s role=%v\n", claims.Subject, claims.Map["role"])

	// 4. 挂载到 go-zero rest 路由
	server := rest.MustNewServer(rest.RestConf{
		Host: "127.0.0.1",
		Port: 9999,
	}, rest.WithUnauthorizedCallback(response.UnauthorizedHandler))
	defer server.Stop()

	server.Use(jwt.Handler(issuer))

	server.AddRoutes([]rest.Route{
		{
			Method: http.MethodGet,
			Path:   "/me",
			Handler: func(w http.ResponseWriter, r *http.Request) {
				c := jwt.FromContext(r.Context())
				response.Ok(context.Background(), w, map[string]any{
					"sub": c.Subject,
				})
			},
		},
	})

	fmt.Println("server at http://127.0.0.1:9999/me (需带 Authorization: Bearer <token>)")
	server.Start()
}
