package errorx

import (
	"errors"
	"fmt"
	"testing"
)

// orderError 演示「内嵌 *CodeError」扩展业务错误。
type orderError struct {
	*CodeError
	OrderID int64
}

// payError 演示「完全自行实现 Error 接口」的业务错误。
type payError struct {
	code    int32
	message string
	cause   error
}

func (e *payError) Error() string   { return fmt.Sprintf("pay: %s", e.message) }
func (e *payError) Code() int32     { return e.code }
func (e *payError) Message() string { return e.message }
func (e *payError) Unwrap() error   { return e.cause }

func TestNewAndNewf(t *testing.T) {
	e := New(1001, "用户不存在")
	if e.Code() != 1001 || e.Message() != "用户不存在" {
		t.Errorf("New 结果不符: code=%d message=%q", e.Code(), e.Message())
	}
	if got := e.Error(); got != "code=1001, message=用户不存在" {
		t.Errorf("Error() = %q", got)
	}

	f := Newf(1002, "余额不足，当前余额 %d", 3)
	if f.Message() != "余额不足，当前余额 3" {
		t.Errorf("Newf 文案 = %q", f.Message())
	}
}

func TestFromCodeAndDefaultMessage(t *testing.T) {
	e := FromCode(CodeNotFound)
	if e.Code() != CodeNotFound || e.Message() != MessageNotFound {
		t.Errorf("FromCode 结果不符: code=%d message=%q", e.Code(), e.Message())
	}

	if DefaultMessage(CodeUnknown) != MessageUnknown {
		t.Errorf("默认文案不符: %q", DefaultMessage(CodeUnknown))
	}
	if DefaultMessage(12345) != "" {
		t.Errorf("未预置错误码应返回空串，实际 %q", DefaultMessage(12345))
	}

	// 预置错误码都落在 40000 ~ 50000 区间（成功码除外）
	for _, code := range []int32{
		CodeUnknown, CodeInvalidParam, CodeUnauthorized, CodeForbidden, CodeNotFound,
		CodeMethodNotAllowed, CodeConflict, CodeRequestTooLarge, CodeTooManyRequests,
		CodeInternal,
	} {
		if code < 40000 || code > 50000 {
			t.Errorf("错误码 %d 不在 40000~50000 区间", code)
		}
		if DefaultMessage(code) == "" {
			t.Errorf("错误码 %d 缺少默认文案", code)
		}
	}
}

func TestSentinelErrors(t *testing.T) {
	if ErrNotFound.Code() != CodeNotFound || ErrNotFound.Message() != MessageNotFound {
		t.Errorf("哨兵错误不符: %+v", ErrNotFound)
	}

	// errors.Is 按错误码匹配
	if !errors.Is(New(CodeNotFound, "自定义文案"), ErrNotFound) {
		t.Error("同错误码应 errors.Is 命中哨兵错误")
	}
	if errors.Is(New(CodeForbidden, "x"), ErrNotFound) {
		t.Error("不同错误码不应命中")
	}
}

func TestWithMethodsDoNotMutate(t *testing.T) {
	base := New(1001, "原始文案")

	withCause := base.WithCause(errors.New("db down"))
	withMessage := base.WithMessage("新文案")
	withCode := base.WithCode(1002)

	if base.Message() != "原始文案" || base.Code() != 1001 || base.Unwrap() != nil {
		t.Errorf("原值被修改: code=%d message=%q cause=%v", base.Code(), base.Message(), base.Unwrap())
	}
	if withCause.Unwrap() == nil {
		t.Error("WithCause 未设置底层错误")
	}
	if withMessage.Message() != "新文案" {
		t.Errorf("WithMessage = %q", withMessage.Message())
	}
	if withCode.Code() != 1002 {
		t.Errorf("WithCode = %d", withCode.Code())
	}

	// 哨兵错误同样不能被污染
	_ = ErrNotFound.WithMessage("临时文案")
	if ErrNotFound.Message() != MessageNotFound {
		t.Errorf("哨兵错误被污染: %q", ErrNotFound.Message())
	}
}

func TestWrapKeepsCause(t *testing.T) {
	cause := errors.New("connection refused")
	e := Wrap(CodeInternal, "查询失败", cause)

	if !errors.Is(e, cause) {
		t.Error("Wrap 应保留错误链")
	}
	if e.Code() != CodeInternal || e.Message() != "查询失败" {
		t.Errorf("Wrap 结果不符: code=%d message=%q", e.Code(), e.Message())
	}
}

func TestAsWithCustomImplementations(t *testing.T) {
	t.Run("内嵌 CodeError", func(t *testing.T) {
		var err error = &orderError{CodeError: New(20001, "订单不存在"), OrderID: 9}

		e, ok := As(err)
		if !ok {
			t.Fatal("内嵌实现应被识别为 Error 接口")
		}
		if e.Code() != 20001 || e.Message() != "订单不存在" {
			t.Errorf("提取结果不符: code=%d message=%q", e.Code(), e.Message())
		}
	})

	t.Run("自行实现接口", func(t *testing.T) {
		var err error = &payError{code: 30001, message: "支付渠道异常"}

		code, ok := CodeOf(err)
		if !ok || code != 30001 {
			t.Errorf("CodeOf = %d, ok=%v", code, ok)
		}
		if MessageOf(err) != "支付渠道异常" {
			t.Errorf("MessageOf = %q", MessageOf(err))
		}
		if !IsCode(err, 30001) {
			t.Error("IsCode 未命中")
		}
	})

	t.Run("被 fmt.Errorf 包装", func(t *testing.T) {
		err := fmt.Errorf("调用下游失败: %w", New(1001, "用户不存在"))

		code, ok := CodeOf(err)
		if !ok || code != 1001 {
			t.Errorf("包装后应仍能提取业务码: code=%d ok=%v", code, ok)
		}
	})

	t.Run("普通 error", func(t *testing.T) {
		err := errors.New("boom")

		if _, ok := As(err); ok {
			t.Error("普通 error 不应被识别为业务错误")
		}
		if _, ok := CodeOf(err); ok {
			t.Error("普通 error 不应提取出业务码")
		}
		if MessageOf(err) != "" {
			t.Error("普通 error 的文案应为空串")
		}
		if IsCode(err, CodeUnknown) {
			t.Error("普通 error 不应命中任何业务码")
		}
	})

	t.Run("nil", func(t *testing.T) {
		if _, ok := As(nil); ok {
			t.Error("nil 不应被识别为业务错误")
		}
	})
}
