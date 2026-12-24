package logx

import (
	"context"
	"testing"

	zlogx "github.com/zeromicro/go-zero/core/logx"
	"go.opentelemetry.io/otel/trace"
)

// newSpanContext 构造一个有效的 OpenTelemetry SpanContext，用于验证 trace 字段提取。
func newSpanContext(t *testing.T) trace.SpanContext {
	t.Helper()

	traceID, err := trace.TraceIDFromHex("4bf92f3577b34da6a3ce929d0e0e4736")
	if err != nil {
		t.Fatalf("构造 TraceID 失败: %v", err)
	}

	spanID, err := trace.SpanIDFromHex("00f067aa0ba902b7")
	if err != nil {
		t.Fatalf("构造 SpanID 失败: %v", err)
	}

	return trace.NewSpanContext(trace.SpanContextConfig{
		TraceID:    traceID,
		SpanID:     spanID,
		TraceFlags: trace.FlagsSampled,
	})
}

func TestTraceFieldsFromContext(t *testing.T) {
	sc := newSpanContext(t)
	ctx := trace.ContextWithSpanContext(context.Background(), sc)

	fields := traceFields(ctx)
	if len(fields) != 2 {
		t.Fatalf("trace 字段数 = %d, want 2", len(fields))
	}

	got := map[string]any{}
	for _, f := range fields {
		got[f.Key] = f.Value
	}

	if got[TraceKey] != "4bf92f3577b34da6a3ce929d0e0e4736" {
		t.Errorf("trace = %v", got[TraceKey])
	}
	if got[SpanKey] != "00f067aa0ba902b7" {
		t.Errorf("span = %v", got[SpanKey])
	}
}

func TestTraceFieldsEmptyContext(t *testing.T) {
	if got := traceFields(context.Background()); got != nil {
		t.Errorf("无 span 的 context 应返回 nil，实际 %v", got)
	}

	//nolint:staticcheck // 故意传入 nil context 验证健壮性
	if got := traceFields(nil); got != nil {
		t.Errorf("nil context 应返回 nil，实际 %v", got)
	}
}

func TestLoggerCarriesTrace(t *testing.T) {
	l, buf := newTestLogger(t, Config{Level: "debug"})

	ctx := trace.ContextWithSpanContext(context.Background(), newSpanContext(t))
	l.WithContext(ctx).Info("traced")

	got := entries(t, buf)
	if len(got) != 1 {
		t.Fatalf("日志条数 = %d, want 1", len(got))
	}

	if got[0][TraceKey] != "4bf92f3577b34da6a3ce929d0e0e4736" {
		t.Errorf("日志未携带 trace: %v", got[0])
	}
	if got[0][SpanKey] != "00f067aa0ba902b7" {
		t.Errorf("日志未携带 span: %v", got[0])
	}
}

func TestGoZeroWriterBridge(t *testing.T) {
	l, buf := newTestLogger(t, Config{Level: "debug"})

	w := &goZeroWriter{l: l}

	w.Info("framework info", zlogx.Field("k", "v"))
	w.Debug("framework debug")
	w.Error("framework error")
	w.Slow("framework slow")
	w.Stat("framework stat")
	w.Severe("framework severe")
	w.Stack("framework stack")
	w.Alert("framework alert")

	if err := w.Close(); err != nil {
		t.Errorf("Close 应返回 nil，实际 %v", err)
	}

	got := entries(t, buf)
	if len(got) != 8 {
		t.Fatalf("日志条数 = %d, want 8", len(got))
	}

	if got[0][MessageKey] != "framework info" || got[0]["k"] != "v" {
		t.Errorf("Info 桥接不正确: %v", got[0])
	}
	if got[3][CategoryKey] != CategorySlow {
		t.Errorf("Slow 未带分类: %v", got[3])
	}
	if got[4][CategoryKey] != CategoryStat {
		t.Errorf("Stat 未带分类: %v", got[4])
	}
	if got[5][CategoryKey] != CategorySevere {
		t.Errorf("Severe 未带分类: %v", got[5])
	}
	if _, ok := got[6][StackKey]; !ok {
		t.Error("Stack 未附带堆栈")
	}
	if got[7][CategoryKey] != "alert" {
		t.Errorf("Alert 未带分类: %v", got[7])
	}
}

func TestConvertFields(t *testing.T) {
	if got := convertFields(nil); got != nil {
		t.Error("空字段应返回 nil")
	}

	fs := convertFields([]zlogx.LogField{{Key: "a", Value: 1}})
	if len(fs) != 1 || fs[0].Key != "a" || fs[0].Value != 1 {
		t.Errorf("字段转换不正确: %v", fs)
	}
}

func TestReplaceGoZeroWritesThroughLogger(t *testing.T) {
	l, buf := newTestLogger(t, Config{Level: "debug"})

	// 直接验证桥接写入器可被 go-zero 原生 logx 使用
	replaceGoZero(l, Config{GoZeroStat: true, GoZeroAccessLog: true})
	zlogx.Info("native logx message")

	got := entries(t, buf)
	if len(got) != 1 {
		t.Fatalf("日志条数 = %d, want 1", len(got))
	}
	if got[0][MessageKey] != "native logx message" {
		t.Errorf("go-zero 原生日志未走本 logger: %v", got[0])
	}
}
