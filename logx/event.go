package logx

import (
	"context"
	"time"

	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
)

// Event 是一条正在链式构建中的日志。
//
// 由 Logger 的级别方法在不传参数时返回：
//
//	l.Info().Int("age", 20).String("name", "alice").Any("id", id).End()
//	l.Error().Err(err).End()
//	l.Info().Msg("下单成功").Int("order", id).End()
//
// 约定：
//   - 所有链式方法都返回 *Event 自身，可任意顺序串联；
//   - End() 结束构建并写出日志，**未调用 End() 不会产生任何日志记录**；
//   - End() 重复调用只写一次；
//   - 级别未开启（或 stat 被禁用）时级别方法返回 nil，
//     此时所有链式方法与 End() 都是安全的空操作，不产生任何开销。
type Event struct {
	l        *Logger
	lvl      zapcore.Level
	category string
	msg      string
	fields   []LogField
	ctx      context.Context
	stack    bool
	done     bool
}

// begin 开启一次链式构建；级别未开启时返回 nil（链式方法均 nil-safe）。
func (l *Logger) begin(lvl zapcore.Level, category string) *Event {
	if category == CategoryStat && !l.stat {
		return nil
	}
	// panic / fatal 必须保留：即使级别被过滤，zap 仍要触发 panic / 退出进程。
	if lvl < zapcore.PanicLevel && !l.level.Enabled(lvl) {
		return nil
	}

	return &Event{l: l, lvl: lvl, category: category}
}

// emit 兼容两种调用方式：
//
//	l.Info("消息")            // 带参数：立即写出，返回 nil
//	l.Info().Int("k", 1).End() // 不带参数：返回链式 Event，由 End() 写出
func (l *Logger) emit(lvl zapcore.Level, category string, v []any) *Event {
	if len(v) > 0 {
		l.log(lvl, category, format(v...), nil)

		return nil
	}

	return l.begin(lvl, category)
}

// add 追加字段，nil / 已结束的事件为空操作。
func (e *Event) add(fields ...LogField) *Event {
	if e == nil || e.done || len(fields) == 0 {
		return e
	}

	e.fields = append(e.fields, fields...)

	return e
}

// ---------------------------------------------------------------- 字段方法

// Field 追加一个字段。
func (e *Event) Field(f LogField) *Event { return e.add(f) }

// Fields 追加多个字段。
func (e *Event) Fields(fields ...LogField) *Event { return e.add(fields...) }

// Any 追加任意类型字段。
func (e *Event) Any(key string, value any) *Event { return e.add(Field(key, value)) }

// String 追加字符串字段。
func (e *Event) String(key, value string) *Event { return e.add(Field(key, value)) }

// Int 追加 int 字段。
func (e *Event) Int(key string, value int) *Event { return e.add(Field(key, value)) }

// Int8 追加 int8 字段。
func (e *Event) Int8(key string, value int8) *Event { return e.add(Field(key, value)) }

// Int16 追加 int16 字段。
func (e *Event) Int16(key string, value int16) *Event { return e.add(Field(key, value)) }

// Int32 追加 int32 字段。
func (e *Event) Int32(key string, value int32) *Event { return e.add(Field(key, value)) }

// Int64 追加 int64 字段。
func (e *Event) Int64(key string, value int64) *Event { return e.add(Field(key, value)) }

// Uint 追加 uint 字段。
func (e *Event) Uint(key string, value uint) *Event { return e.add(Field(key, value)) }

// Uint8 追加 uint8 字段。
func (e *Event) Uint8(key string, value uint8) *Event { return e.add(Field(key, value)) }

// Uint16 追加 uint16 字段。
func (e *Event) Uint16(key string, value uint16) *Event { return e.add(Field(key, value)) }

// Uint32 追加 uint32 字段。
func (e *Event) Uint32(key string, value uint32) *Event { return e.add(Field(key, value)) }

// Uint64 追加 uint64 字段。
func (e *Event) Uint64(key string, value uint64) *Event { return e.add(Field(key, value)) }

// Float32 追加 float32 字段。
func (e *Event) Float32(key string, value float32) *Event { return e.add(Field(key, value)) }

// Float64 追加 float64 字段。
func (e *Event) Float64(key string, value float64) *Event { return e.add(Field(key, value)) }

// Bool 追加布尔字段。
func (e *Event) Bool(key string, value bool) *Event { return e.add(Field(key, value)) }

// Bytes 追加字节切片字段。
//
// 沿用 zap 语义：按 base64 输出；需要可读文本请用 String(key, string(b))。
func (e *Event) Bytes(key string, value []byte) *Event { return e.add(Field(key, value)) }

// Dur 追加耗时字段。
func (e *Event) Dur(key string, value time.Duration) *Event { return e.add(Field(key, value)) }

// Time 追加时间字段。
func (e *Event) Time(key string, value time.Time) *Event { return e.add(Field(key, value)) }

// Err 追加错误字段，键名固定为 error；err 为 nil 时不追加。
func (e *Event) Err(err error) *Event {
	if err == nil {
		return e
	}

	return e.add(Err(err))
}

// ---------------------------------------------------------------- 消息与修饰

// Msg 设置日志内容（content 字段）。
func (e *Event) Msg(msg string) *Event {
	if e == nil || e.done {
		return e
	}

	e.msg = msg

	return e
}

// Msgf 按格式设置日志内容。
func (e *Event) Msgf(f string, v ...any) *Event {
	if e == nil || e.done {
		return e
	}

	e.msg = formatf(f, v...)

	return e
}

// Ctx 绑定 context，日志自动携带 trace / span 与 ctx 字段。
func (e *Event) Ctx(ctx context.Context) *Event {
	if e == nil || e.done || ctx == nil {
		return e
	}

	e.ctx = ctx

	return e
}

// Stack 强制附带堆栈（无论配置的 stacktrace 级别如何）。
func (e *Event) Stack() *Event {
	if e == nil || e.done {
		return e
	}

	e.stack = true

	return e
}

// End 结束链式构建并写出日志。
//
// 未调用 End() 的事件不会产生任何日志记录；重复调用只写一次。
func (e *Event) End() {
	if e == nil || e.done {
		return
	}
	e.done = true

	l := e.l

	if e.ctx != nil {
		cp := l.clone()
		cp.ctx = e.ctx
		l = cp
	}

	if e.stack {
		cp := l.clone()
		cp.zl = cp.zl.WithOptions(zap.AddStacktrace(e.lvl))
		l = cp
	}

	l.log(e.lvl, e.category, e.msg, e.fields)
}
