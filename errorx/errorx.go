// Package errorx 定义带业务错误码的错误接口，并预置 40000 ~ 50000 区间的常见错误码。
//
// 设计原则：**接口先行**。本包只定义 Error 接口与通用实现，具体项目通过实现该接口
// （或内嵌 *CodeError）定义自己的业务错误，无需改动组件库即可被统一响应与客户端识别。
//
// 1. 直接使用预置错误码：
//
//	return nil, errorx.New(1001, "用户不存在")
//	return nil, errorx.ErrNotFound
//	return nil, errorx.FromCode(errorx.CodeTooManyRequests)
//
// 2. 内嵌 *CodeError 扩展自己的业务错误：
//
//	type OrderError struct {
//	    *errorx.CodeError
//	    OrderID int64
//	}
//
//	func NewOrderNotFound(orderID int64) *OrderError {
//	    return &OrderError{
//	        CodeError: errorx.New(20001, "订单不存在"),
//	        OrderID:   orderID,
//	    }
//	}
//
// 3. 完全自行实现 Error 接口：
//
//	type PayError struct{ code int32; msg string; cause error }
//
//	func (e *PayError) Error() string   { return e.msg }
//	func (e *PayError) Code() int32     { return e.code }
//	func (e *PayError) Message() string { return e.msg }
//
// 统一响应（go-pkg/response）与客户端（go-pkg/request）都通过 errors.As 识别 Error 接口，
// 因此上面三种写法都能被正确透出 code / message。
package errorx

import (
	"errors"
	"fmt"
)

// Error 是带业务错误码的错误接口。
//
// 实现者必须提供：
//   - Error() string：面向日志的完整描述
//   - Code() int32：业务错误码
//   - Message() string：面向调用方的文案（不应泄露内部细节）
//
// 可选实现 Unwrap() error 以保留错误链。
type Error interface {
	error

	// Code 返回业务错误码。
	Code() int32

	// Message 返回面向调用方的文案。
	Message() string
}

// 常见错误码。业务自定义错误码建议从 10000 起（或使用 20000+ 段），避免与下列保留码冲突。
const (
	// CodeSuccess 表示成功，不用于错误。
	CodeSuccess int32 = 0

	// 40000 段：客户端 / 请求侧问题
	CodeUnknown          int32 = 40000 // 未知错误（不泄露内部信息）
	CodeInvalidParam     int32 = 40001 // 参数解析 / 校验失败
	CodeUnauthorized     int32 = 40100 // 未授权或登录已失效
	CodeForbidden        int32 = 40300 // 无权限访问
	CodeNotFound         int32 = 40400 // 路由或资源不存在
	CodeMethodNotAllowed int32 = 40500 // 请求方法不允许
	CodeConflict         int32 = 40900 // 资源状态冲突（如唯一键冲突）
	CodeRequestTooLarge  int32 = 41300 // 请求体过大
	CodeTooManyRequests  int32 = 42900 // 请求过于频繁

	// 50000 段：服务端问题
	CodeInternal int32 = 50000 // 服务器内部错误（含 panic 兜底）
)

// 常见错误码的默认文案。
const (
	MessageSuccess          = "success"
	MessageUnknown          = "系统繁忙，请稍后重试"
	MessageInvalidParam     = "请求参数不合法"
	MessageUnauthorized     = "未授权或登录已失效"
	MessageForbidden        = "无权限访问该资源"
	MessageNotFound         = "请求的接口不存在"
	MessageMethodNotAllowed = "请求方法不允许"
	MessageConflict         = "资源状态冲突"
	MessageRequestTooLarge  = "请求体过大"
	MessageTooManyRequests  = "请求过于频繁，请稍后重试"
	MessageInternal         = "服务器内部错误"
)

// defaultMessages 是错误码到默认文案的映射。
var defaultMessages = map[int32]string{
	CodeSuccess:          MessageSuccess,
	CodeUnknown:          MessageUnknown,
	CodeInvalidParam:     MessageInvalidParam,
	CodeUnauthorized:     MessageUnauthorized,
	CodeForbidden:        MessageForbidden,
	CodeNotFound:         MessageNotFound,
	CodeMethodNotAllowed: MessageMethodNotAllowed,
	CodeConflict:         MessageConflict,
	CodeRequestTooLarge:  MessageRequestTooLarge,
	CodeTooManyRequests:  MessageTooManyRequests,
	CodeInternal:         MessageInternal,
}

// DefaultMessage 返回错误码的默认文案；未预置的错误码返回空串。
func DefaultMessage(code int32) string {
	return defaultMessages[code]
}

// 预置的哨兵错误，可直接返回，也可用 errors.Is / IsCode 判断。
var (
	ErrUnknown          = FromCode(CodeUnknown)
	ErrInvalidParam     = FromCode(CodeInvalidParam)
	ErrUnauthorized     = FromCode(CodeUnauthorized)
	ErrForbidden        = FromCode(CodeForbidden)
	ErrNotFound         = FromCode(CodeNotFound)
	ErrMethodNotAllowed = FromCode(CodeMethodNotAllowed)
	ErrConflict         = FromCode(CodeConflict)
	ErrRequestTooLarge  = FromCode(CodeRequestTooLarge)
	ErrTooManyRequests  = FromCode(CodeTooManyRequests)
	ErrInternal         = FromCode(CodeInternal)
)

// CodeError 是 Error 接口的通用实现。
//
// 字段全部未导出，保证只能通过构造函数与 With* 方法生成，避免外部直接改写哨兵错误。
type CodeError struct {
	code    int32
	message string
	cause   error
}

// 编译期断言：*CodeError 实现 Error 接口。
var _ Error = (*CodeError)(nil)

// New 创建一个带业务错误码与文案的错误。
func New(code int32, message string) *CodeError {
	return &CodeError{code: code, message: message}
}

// Newf 按格式创建一个带业务错误码的错误。
func Newf(code int32, format string, args ...any) *CodeError {
	return &CodeError{code: code, message: fmt.Sprintf(format, args...)}
}

// FromCode 按预置错误码创建错误，文案取 DefaultMessage；未预置时文案为空串。
func FromCode(code int32) *CodeError {
	return &CodeError{code: code, message: DefaultMessage(code)}
}

// Wrap 创建错误并保留底层错误链（cause 只写日志，不透出给调用方）。
func Wrap(code int32, message string, cause error) *CodeError {
	return &CodeError{code: code, message: message, cause: cause}
}

// Code 返回业务错误码。
func (e *CodeError) Code() int32 {
	return e.code
}

// Message 返回面向调用方的文案。
func (e *CodeError) Message() string {
	return e.message
}

// Error 实现 error 接口，输出 code 与文案，便于日志排查。
func (e *CodeError) Error() string {
	if e.cause != nil {
		return fmt.Sprintf("code=%d, message=%s, cause=%v", e.code, e.message, e.cause)
	}

	return fmt.Sprintf("code=%d, message=%s", e.code, e.message)
}

// Unwrap 返回底层错误，支持 errors.Is / errors.As 继续向下匹配。
func (e *CodeError) Unwrap() error {
	return e.cause
}

// WithCause 返回带底层错误的新副本（不修改原值，避免污染哨兵错误）。
func (e *CodeError) WithCause(cause error) *CodeError {
	cp := *e
	cp.cause = cause

	return &cp
}

// WithMessage 返回替换文案的新副本（不修改原值）。
func (e *CodeError) WithMessage(message string) *CodeError {
	cp := *e
	cp.message = message

	return &cp
}

// WithCode 返回替换错误码的新副本（不修改原值）。
func (e *CodeError) WithCode(code int32) *CodeError {
	cp := *e
	cp.code = code

	return &cp
}

// Is 按错误码匹配：只要目标也是 *CodeError 且错误码相同即视为同一类错误。
//
// 因此 errors.Is(err, errorx.ErrNotFound) 对任何 code=40400 的错误都成立。
func (e *CodeError) Is(target error) bool {
	var t *CodeError
	if errors.As(target, &t) {
		return t.code == e.code
	}

	return false
}

// As 从错误链中提取第一个实现了 Error 接口的错误。
func As(err error) (Error, bool) {
	if err == nil {
		return nil, false
	}

	var e Error
	if errors.As(err, &e) {
		return e, true
	}

	return nil, false
}

// CodeOf 从错误链中提取业务错误码。
func CodeOf(err error) (int32, bool) {
	e, ok := As(err)
	if !ok {
		return 0, false
	}

	return e.Code(), true
}

// MessageOf 返回业务错误文案；非业务错误返回空串。
func MessageOf(err error) string {
	e, ok := As(err)
	if !ok {
		return ""
	}

	return e.Message()
}

// IsCode 判断错误链中是否存在指定业务错误码。
func IsCode(err error, code int32) bool {
	c, ok := CodeOf(err)

	return ok && c == code
}
