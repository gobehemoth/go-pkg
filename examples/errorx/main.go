// Command errorx 演示 go-pkg/errorx 的用法：预置错误码、通用实现与自定义业务错误。
//
// 运行：go run ./examples/errorx
package main

import (
	"errors"
	"fmt"

	"github.com/gobehemoth/go-pkg/errorx"
)

// OrderError 演示「内嵌 *errorx.CodeError」扩展自己的业务错误。
type OrderError struct {
	*errorx.CodeError
	OrderID int64
}

// NewOrderNotFound 创建一个带业务上下文的订单错误。
func NewOrderNotFound(orderID int64) *OrderError {
	return &OrderError{
		CodeError: errorx.New(20001, "订单不存在"),
		OrderID:   orderID,
	}
}

// PayError 演示「完全自行实现 errorx.Error 接口」的业务错误。
type PayError struct {
	code    int32
	message string
	cause   error
}

func (e *PayError) Error() string   { return fmt.Sprintf("pay: %s", e.message) }
func (e *PayError) Code() int32     { return e.code }
func (e *PayError) Message() string { return e.message }
func (e *PayError) Unwrap() error   { return e.cause }

func main() {
	fmt.Println("== 1. 预置错误码（40000 ~ 50000）==")
	for _, code := range []int32{
		errorx.CodeUnknown, errorx.CodeInvalidParam, errorx.CodeUnauthorized,
		errorx.CodeForbidden, errorx.CodeNotFound, errorx.CodeMethodNotAllowed,
		errorx.CodeConflict, errorx.CodeRequestTooLarge, errorx.CodeTooManyRequests,
		errorx.CodeInternal,
	} {
		fmt.Printf("  %d  %s\n", code, errorx.DefaultMessage(code))
	}

	fmt.Println("\n== 2. 通用实现 ==")
	fmt.Println("  New      :", errorx.New(1001, "用户不存在"))
	fmt.Println("  Newf     :", errorx.Newf(1002, "余额不足，当前余额 %d", 3))
	fmt.Println("  FromCode :", errorx.FromCode(errorx.CodeTooManyRequests))
	fmt.Println("  哨兵     :", errorx.ErrNotFound)
	fmt.Println("  Wrap     :", errorx.Wrap(errorx.CodeInternal, "查询失败", errors.New("connection refused")))

	fmt.Println("\n== 3. 内嵌扩展业务错误 ==")
	var err error = NewOrderNotFound(9527)
	code, ok := errorx.CodeOf(err)
	fmt.Println("  error    :", err)
	fmt.Printf("  code     : %d (ok=%v)\n", code, ok)
	fmt.Println("  message  :", errorx.MessageOf(err))

	fmt.Println("\n== 4. 自行实现接口 ==")
	var payErr error = &PayError{code: 30001, message: "支付渠道异常"}
	code, ok = errorx.CodeOf(payErr)
	fmt.Printf("  code     : %d (ok=%v)\n", code, ok)
	fmt.Println("  message  :", errorx.MessageOf(payErr))
	fmt.Println("  IsCode   :", errorx.IsCode(payErr, 30001))

	fmt.Println("\n== 5. 错误链与判断 ==")
	wrapped := fmt.Errorf("调用下游失败: %w", errorx.New(1001, "用户不存在"))
	code, ok = errorx.CodeOf(wrapped)
	fmt.Printf("  包装后提取: %d (ok=%v)\n", code, ok)
	fmt.Println("  errors.Is  :", errors.Is(errorx.New(errorx.CodeNotFound, "自定义文案"), errorx.ErrNotFound))

	fmt.Println("\n== 6. With* 不污染哨兵 ==")
	cp := errorx.ErrNotFound.WithMessage("临时文案").WithCause(errors.New("tmp"))
	fmt.Println("  副本     :", cp)
	fmt.Println("  原哨兵   :", errorx.ErrNotFound)
}
