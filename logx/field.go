package logx

import (
	"context"
	"sync"

	"go.opentelemetry.io/otel/trace"
	"go.uber.org/zap"
)

// LogField 是一条日志的键值对，结构与 go-zero 原生 logx.LogField 一致。
type LogField struct {
	Key   string
	Value any
}

// Field 构造一个日志字段，等价于 go-zero 原生的 logx.Field。
func Field(key string, value any) LogField {
	return LogField{Key: key, Value: value}
}

// Any 是 Field 的别名，语义更贴近 zap。
func Any(key string, value any) LogField {
	return Field(key, value)
}

// String 构造字符串字段。
func String(key, value string) LogField { return Field(key, value) }

// Int 构造整数字段。
func Int(key string, value int) LogField { return Field(key, value) }

// Int64 构造 int64 字段。
func Int64(key string, value int64) LogField { return Field(key, value) }

// Bool 构造布尔字段。
func Bool(key string, value bool) LogField { return Field(key, value) }

// Err 构造错误字段，键名固定为 error。
func Err(err error) LogField { return Field("error", err) }

// toZap 把 LogField 转成 zap 字段。
func (f LogField) toZap() zap.Field {
	return zap.Any(f.Key, f.Value)
}

func toZapFields(fields []LogField) []zap.Field {
	if len(fields) == 0 {
		return nil
	}

	fs := make([]zap.Field, 0, len(fields))
	for _, f := range fields {
		fs = append(fs, f.toZap())
	}

	return fs
}

// fieldsKey 是 context 中存放日志字段的键。
type fieldsKey struct{}

var (
	globalFieldsMu sync.RWMutex
	globalFields   []LogField
)

// AddGlobalFields 追加全局字段，之后所有日志都会带上这些字段。
func AddGlobalFields(fields ...LogField) {
	if len(fields) == 0 {
		return
	}

	globalFieldsMu.Lock()
	defer globalFieldsMu.Unlock()

	cp := make([]LogField, 0, len(globalFields)+len(fields))
	cp = append(cp, globalFields...)
	cp = append(cp, fields...)
	globalFields = cp
}

// ResetGlobalFields 清空全局字段。
func ResetGlobalFields() {
	globalFieldsMu.Lock()
	defer globalFieldsMu.Unlock()

	globalFields = nil
}

func snapshotGlobalFields() []LogField {
	globalFieldsMu.RLock()
	defer globalFieldsMu.RUnlock()

	if len(globalFields) == 0 {
		return nil
	}

	cp := make([]LogField, len(globalFields))
	copy(cp, globalFields)

	return cp
}

// ContextWithFields 返回携带日志字段的新 context，日志输出时自动带上这些字段。
//
// 与 go-zero 原生 logx.ContextWithFields 用法一致。
func ContextWithFields(ctx context.Context, fields ...LogField) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	if len(fields) == 0 {
		return ctx
	}

	if val := ctx.Value(fieldsKey{}); val != nil {
		if arr, ok := val.([]LogField); ok {
			all := make([]LogField, 0, len(arr)+len(fields))
			all = append(all, arr...)
			all = append(all, fields...)

			return context.WithValue(ctx, fieldsKey{}, all)
		}
	}

	cp := make([]LogField, len(fields))
	copy(cp, fields)

	return context.WithValue(ctx, fieldsKey{}, cp)
}

// WithFields 是 ContextWithFields 的别名，兼容 go-zero 旧写法。
func WithFields(ctx context.Context, fields ...LogField) context.Context {
	return ContextWithFields(ctx, fields...)
}

// fieldsFromContext 取出 context 中携带的日志字段。
func fieldsFromContext(ctx context.Context) []LogField {
	if ctx == nil {
		return nil
	}

	val := ctx.Value(fieldsKey{})
	if val == nil {
		return nil
	}

	arr, ok := val.([]LogField)
	if !ok {
		return nil
	}

	return arr
}

// traceFields 从 context 中提取 OpenTelemetry 的 trace / span id。
//
// go-zero 的 trace agent 同样基于 OpenTelemetry，因此两者天然兼容：
// 只要 ctx 里有 span，这里就能拿到与 go-zero 原生一致的 trace / span 字段。
func traceFields(ctx context.Context) []LogField {
	if ctx == nil {
		return nil
	}

	spanCtx := trace.SpanContextFromContext(ctx)
	if !spanCtx.IsValid() {
		return nil
	}

	var fields []LogField
	if spanCtx.HasTraceID() {
		fields = append(fields, Field(TraceKey, spanCtx.TraceID().String()))
	}
	if spanCtx.HasSpanID() {
		fields = append(fields, Field(SpanKey, spanCtx.SpanID().String()))
	}

	return fields
}
