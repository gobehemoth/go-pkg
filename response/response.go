// Package response 提供 go-zero API 工程的统一响应结构。
//
// 所有接口出口一律返回 HTTP 200，响应体固定为：
//
//	{"code": 0, "message": "success", "data": ...}
//
// 只要服务能正常返回响应，就按正常响应处理：HTTP 状态码恒为 200，
// 成功与失败只由 body 的 code / message 表达，客户端应读取 body.code 判断结果。
//
// data 的形态约定：
//
//	nil / nil 指针 / nil map   ->  {}             空对象
//	结构体 / 结构体指针 / map  ->  原样对象
//	切片（含 nil 切片）        ->  数组，nil 输出 []
//	标量（string/bool/数值等） ->  {"value": x}   包装成对象，避免 data 直接被赋标量
//
// 错误透出规则：
//
//	实现了 errorx.Error 接口的错误 -> 透出其 Code() / Message()
//	其他 error                    -> code=40000 + 通用文案（内部信息只写日志）
//
// 注意：框架内置中间件（熔断 / 限流 / 请求体过大 / 超时）直接写原生状态码且 body 为空，
// 不经过本包，仍保持 go-zero 原生行为。
package response

import (
	"context"
	"net/http"
	"reflect"

	"github.com/gobehemoth/go-pkg/errorx"

	"github.com/zeromicro/go-zero/core/logc"
	"github.com/zeromicro/go-zero/rest/httpx"
)

// 统一错误码，直接引用 errorx 的预置码，保证服务端与客户端口径一致。
const (
	CodeSuccess      = errorx.CodeSuccess      // 0
	CodeUnknownError = errorx.CodeUnknown      // 40000 未知错误（不泄露内部信息）
	CodeParamError   = errorx.CodeInvalidParam // 40001 参数解析 / 校验失败
	CodeUnauthorized = errorx.CodeUnauthorized // 40100 鉴权失败
	CodeNotFound     = errorx.CodeNotFound     // 40400 路由不存在
	CodePanic        = errorx.CodeInternal     // 50000 panic
)

// 统一文案，直接引用 errorx 的默认文案。
const (
	MessageSuccess      = errorx.MessageSuccess
	MessageUnknownError = errorx.MessageUnknown
	MessageUnauthorized = errorx.MessageUnauthorized
	MessageNotFound     = errorx.MessageNotFound
	MessagePanic        = errorx.MessageInternal
)

// ValueKey 是标量包装对象的固定键名：data 为标量时输出 {"value": x}。
const ValueKey = "value"

// Body 是统一响应体。Data 不加 omitempty，保证字段恒定存在。
type Body struct {
	Code    int32  `json:"code"`
	Message string `json:"message"`
	Data    any    `json:"data"`
}

// emptyObject 用于把「空数据」序列化为 {}。
var emptyObject = struct{}{}

// emptyArray 用于把 nil 切片序列化为 []。
var emptyArray = []any{}

// Value 把标量包装成对象，供需要显式包装的场景使用。
// 一般无需调用：Ok 已按 data 形态自动归一化。
func Value(v any) map[string]any {
	return map[string]any{ValueKey: v}
}

// normalize 归一化 data，保证字段恒定存在且形态符合约定：
//
//	nil / nil 指针 / nil map   ->  {}
//	结构体 / 结构体指针 / map  ->  原样对象
//	切片（含 nil 切片）        ->  数组，nil 输出 []
//	标量                       ->  {"value": x}
func normalize(data any) any {
	if data == nil {
		return emptyObject
	}

	// 逐层解引用；指针 / 接口为 nil 时按空对象处理
	v := reflect.ValueOf(data)
	for v.Kind() == reflect.Pointer || v.Kind() == reflect.Interface {
		if v.IsNil() {
			return emptyObject
		}
		v = v.Elem()
	}

	switch v.Kind() {
	case reflect.Struct:
		// 结构体本身即对象，原样输出（保留自定义 MarshalJSON）
		return data

	case reflect.Map:
		if v.IsNil() {
			return emptyObject
		}
		return data

	case reflect.Slice, reflect.Array:
		if v.Kind() == reflect.Slice && v.IsNil() {
			return emptyArray
		}
		// []byte 会被序列化为字符串，按标量包装
		if v.Type().Elem().Kind() == reflect.Uint8 {
			return map[string]any{ValueKey: data}
		}
		return data

	default:
		// string / bool / 数值等标量：包装成对象，避免 data 直接被赋标量
		return map[string]any{ValueKey: data}
	}
}

// write 写出统一响应体。HTTP 状态码恒为 200，结果只由 body.code 表达。
func write(ctx context.Context, w http.ResponseWriter, body Body) {
	httpx.WriteJsonCtx(ctx, w, http.StatusOK, body)
}

// errorBody 按 errorx.Error 接口生成错误响应体；非业务错误返回 nil。
func errorBody(err error) (Body, bool) {
	be, ok := errorx.As(err)
	if !ok {
		return Body{}, false
	}

	return Body{
		Code:    be.Code(),
		Message: be.Message(),
		Data:    emptyObject,
	}, true
}

// Ok 写出成功响应：HTTP 200，code=0，message="success"。
// data 支持 nil / 标量 / 切片 / 结构体 / 指针等任意类型，形态由 normalize 归一化。
func Ok(ctx context.Context, w http.ResponseWriter, data any) {
	write(ctx, w, Body{
		Code:    CodeSuccess,
		Message: MessageSuccess,
		Data:    normalize(data),
	})
}

// Fail 写出错误响应（HTTP 200）。
//   - 实现了 errorx.Error 接口的错误：透出其业务码与文案
//     （errorx.CodeError、内嵌它的自定义错误、自行实现接口的错误都支持）
//   - 其他 error：按未知错误处理，code=40000，文案不泄露内部信息，仅写日志
//   - err == nil：按成功处理
func Fail(ctx context.Context, w http.ResponseWriter, err error) {
	if err == nil {
		Ok(ctx, w, nil)
		return
	}

	if body, ok := errorBody(err); ok {
		write(ctx, w, body)
		return
	}

	logc.Errorf(ctx, "[response] unhandled error: %v", err)
	write(ctx, w, Body{
		Code:    CodeUnknownError,
		Message: MessageUnknownError,
		Data:    emptyObject,
	})
}

// ParamError 写出参数解析 / 校验失败响应：HTTP 200，code=40001。
// 校验错误信息对排查问题有帮助且不含敏感内容，按 go-zero 原生行为直接透出；
// 若传入的是 errorx.Error（如自定义校验错误），则透出其业务码与文案。
func ParamError(ctx context.Context, w http.ResponseWriter, err error) {
	if err == nil {
		Ok(ctx, w, nil)
		return
	}

	if body, ok := errorBody(err); ok {
		write(ctx, w, body)
		return
	}

	logc.Errorf(ctx, "[response] invalid request: %v", err)
	write(ctx, w, Body{
		Code:    CodeParamError,
		Message: err.Error(),
		Data:    emptyObject,
	})
}

// ErrorHandler 供 httpx.SetErrorHandlerCtx 使用，
// 统一框架中间件（超时等）经 httpx.ErrorCtx 输出的错误。
func ErrorHandler(ctx context.Context, err error) (int, any) {
	if body, ok := errorBody(err); ok {
		return http.StatusOK, body
	}

	logc.Errorf(ctx, "[response] middleware error: %v", err)
	return http.StatusOK, Body{
		Code:    CodeUnknownError,
		Message: MessageUnknownError,
		Data:    emptyObject,
	}
}

// NotFoundHandler 供 rest.WithNotFoundHandler 使用，让路由不存在也返回统一结构。
func NotFoundHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		write(r.Context(), w, Body{
			Code:    CodeNotFound,
			Message: MessageNotFound,
			Data:    emptyObject,
		})
	})
}

// UnauthorizedHandler 供 rest.WithUnauthorizedCallback 使用，让鉴权失败也返回统一结构。
func UnauthorizedHandler(w http.ResponseWriter, r *http.Request, err error) {
	if err != nil {
		logc.Errorf(r.Context(), "[response] unauthorized: %v", err)
	}
	write(r.Context(), w, Body{
		Code:    CodeUnauthorized,
		Message: MessageUnauthorized,
		Data:    emptyObject,
	})
}
