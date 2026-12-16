package response

import (
	"net/http"
	"runtime/debug"

	"github.com/zeromicro/go-zero/core/logc"
)

// RecoverMiddleware 捕获 panic 并返回统一响应结构（HTTP 200，code=50000）。
//
// 使用前需在 etc/xxx.yaml 中关闭 go-zero 原生 RecoverHandler：
//
//	Middlewares:
//	  Recover: false
//
// 原因：原生 RecoverHandler 直接 WriteHeader(500) 且 body 为空，不经过
// httpx 的 errorHandler，无法统一成 JSON 结构。
func RecoverMiddleware(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if result := recover(); result != nil {
				logc.Errorf(r.Context(), "[response] panic: %v\n%s", result, debug.Stack())
				write(r.Context(), w, Body{
					Code:    CodePanic,
					Message: MessagePanic,
					Data:    emptyObject,
				})
			}
		}()

		next(w, r)
	}
}
