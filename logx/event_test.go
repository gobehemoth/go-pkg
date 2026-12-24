package logx

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"go.opentelemetry.io/otel/trace"
)

// TestEventChainBasic 验证链式构建：字段按顺序落盘，End() 才写出。
func TestEventChainBasic(t *testing.T) {
	l, buf := newTestLogger(t, Config{Level: "debug"})

	l.Info().Int("age", 20).String("name", "alice").Any("id", 1).End()

	m := entries(t, buf)
	if len(m) != 1 {
		t.Fatalf("应写出 1 条日志, got %d", len(m))
	}
	if m[0]["level"] != "info" {
		t.Errorf("level = %v, want info", m[0]["level"])
	}
	if m[0]["age"] != float64(20) {
		t.Errorf("age = %v, want 20", m[0]["age"])
	}
	if m[0]["name"] != "alice" {
		t.Errorf("name = %v, want alice", m[0]["name"])
	}
	if m[0]["id"] != float64(1) {
		t.Errorf("id = %v, want 1", m[0]["id"])
	}
}

// TestEventNotWrittenWithoutEnd 验证未调用 End() 不产生任何日志。
func TestEventNotWrittenWithoutEnd(t *testing.T) {
	l, buf := newTestLogger(t, Config{Level: "debug"})

	l.Info().Int("age", 20)

	if got := strings.TrimSpace(buf.String()); got != "" {
		t.Errorf("未调用 End() 不应写出日志, got %q", got)
	}
}

// TestEventEndTwiceWritesOnce 验证重复 End() 只写一次。
func TestEventEndTwiceWritesOnce(t *testing.T) {
	l, buf := newTestLogger(t, Config{Level: "debug"})

	e := l.Info().Int("age", 20)
	e.End()
	e.End()

	if n := len(entries(t, buf)); n != 1 {
		t.Errorf("重复 End() 应只写 1 条, got %d", n)
	}
}

// TestEventLevels 验证各等级都能链式构建。
func TestEventLevels(t *testing.T) {
	cases := []struct {
		name  string
		build func(l *Logger) *Event
		want  string
	}{
		{"debug", func(l *Logger) *Event { return l.Debug() }, "debug"},
		{"info", func(l *Logger) *Event { return l.Info() }, "info"},
		{"warn", func(l *Logger) *Event { return l.Warn() }, "warn"},
		{"error", func(l *Logger) *Event { return l.Error() }, "error"},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			l, buf := newTestLogger(t, Config{Level: "debug", Stacktrace: "none"})
			c.build(l).Int("age", 20).End()

			m := entries(t, buf)
			if len(m) != 1 {
				t.Fatalf("应写出 1 条, got %d", len(m))
			}
			if m[0]["level"] != c.want {
				t.Errorf("level = %v, want %v", m[0]["level"], c.want)
			}
			if m[0]["age"] != float64(20) {
				t.Errorf("age = %v, want 20", m[0]["age"])
			}
		})
	}
}

// TestEventErrField 验证 Err(err) 写入 error 字段，nil 不写。
func TestEventErrField(t *testing.T) {
	l, buf := newTestLogger(t, Config{Level: "debug", Stacktrace: "none"})

	l.Error().Err(errors.New("boom")).End()
	l.Error().Err(nil).Int("k", 1).End()

	m := entries(t, buf)
	if len(m) != 2 {
		t.Fatalf("应写出 2 条, got %d", len(m))
	}
	if m[0]["error"] != "boom" {
		t.Errorf("error = %v, want boom", m[0]["error"])
	}
	if _, ok := m[1]["error"]; ok {
		t.Errorf("Err(nil) 不应写入 error 字段: %v", m[1])
	}
}

// TestEventMsg 验证 Msg / Msgf 设置 content。
func TestEventMsg(t *testing.T) {
	l, buf := newTestLogger(t, Config{Level: "debug"})

	l.Info().Msg("下单成功").Int("order", 7).End()
	l.Info().Msgf("用户 %s 下单", "alice").End()

	m := entries(t, buf)
	if len(m) != 2 {
		t.Fatalf("应写出 2 条, got %d", len(m))
	}
	if m[0]["content"] != "下单成功" {
		t.Errorf("content = %v, want 下单成功", m[0]["content"])
	}
	if m[0]["order"] != float64(7) {
		t.Errorf("order = %v, want 7", m[0]["order"])
	}
	if m[1]["content"] != "用户 alice 下单" {
		t.Errorf("content = %v, want 用户 alice 下单", m[1]["content"])
	}
}

// TestEventTypedFields 验证各类型字段方法。
func TestEventTypedFields(t *testing.T) {
	l, buf := newTestLogger(t, Config{Level: "debug"})

	l.Info().
		Int8("i8", 1).
		Int16("i16", 2).
		Int32("i32", 3).
		Int64("i64", 4).
		Uint("u", 5).
		Uint8("u8", 6).
		Uint16("u16", 7).
		Uint32("u32", 8).
		Uint64("u64", 9).
		Float32("f32", 1.5).
		Float64("f64", 2.5).
		Bool("ok", true).
		Bytes("raw", []byte("hi")).
		Dur("cost", 1500*time.Millisecond).
		End()

	m := entries(t, buf)
	if len(m) != 1 {
		t.Fatalf("应写出 1 条, got %d", len(m))
	}

	for k, want := range map[string]float64{
		"i8": 1, "i16": 2, "i32": 3, "i64": 4,
		"u": 5, "u8": 6, "u16": 7, "u32": 8, "u64": 9,
		"f32": 1.5, "f64": 2.5,
	} {
		if m[0][k] != want {
			t.Errorf("%s = %v, want %v", k, m[0][k], want)
		}
	}
	if m[0]["ok"] != true {
		t.Errorf("ok = %v, want true", m[0]["ok"])
	}
	if m[0]["raw"] != "aGk=" { // []byte 按 zap 语义输出 base64
		t.Errorf("raw = %v, want aGk=", m[0]["raw"])
	}
	if m[0]["cost"] != float64(1500) {
		t.Errorf("cost = %v, want 1500", m[0]["cost"])
	}
}

// TestEventFieldAndFields 验证 Field / Fields 与 LogField 混用。
func TestEventFieldAndFields(t *testing.T) {
	l, buf := newTestLogger(t, Config{Level: "debug"})

	l.Info().
		Field(Field("a", 1)).
		Fields(Field("b", 2), String("c", "x")).
		End()

	m := entries(t, buf)
	if m[0]["a"] != float64(1) || m[0]["b"] != float64(2) || m[0]["c"] != "x" {
		t.Errorf("字段不符: %v", m[0])
	}
}

// TestEventNilSafeWhenLevelDisabled 验证级别未开启时返回 nil，链式与 End() 均安全。
func TestEventNilSafeWhenLevelDisabled(t *testing.T) {
	l, buf := newTestLogger(t, Config{Level: "warn"})

	e := l.Debug().Int("age", 20).String("name", "alice")
	if e != nil {
		t.Errorf("级别未开启应返回 nil Event, got %v", e)
	}
	e.End() // 不应 panic

	l.Info().Int("age", 1).End() // info 也被过滤

	if got := strings.TrimSpace(buf.String()); got != "" {
		t.Errorf("不应写出任何日志, got %q", got)
	}
}

// TestEventStatDisabled 验证 DisableStat 时 Stat() 返回 nil。
func TestEventStatDisabled(t *testing.T) {
	l, buf := newTestLogger(t, Config{Level: "debug", DisableStat: true})

	if e := l.Stat().Int("k", 1); e != nil {
		t.Errorf("DisableStat 时 Stat() 应返回 nil")
	}
	l.Stat().Int("k", 1).End()

	if got := strings.TrimSpace(buf.String()); got != "" {
		t.Errorf("不应写出 stat 日志, got %q", got)
	}
}

// TestEventStatCategory 验证 Stat() 链式保留 category。
func TestEventStatCategory(t *testing.T) {
	l, buf := newTestLogger(t, Config{Level: "debug"})

	l.Stat().Int("qps", 10).End()

	m := entries(t, buf)
	if m[0]["category"] != CategoryStat {
		t.Errorf("category = %v, want %v", m[0]["category"], CategoryStat)
	}
}

// TestEventSlowSevereCategory 验证 Slow / Severe 链式保留 category。
func TestEventSlowSevereCategory(t *testing.T) {
	l, buf := newTestLogger(t, Config{Level: "debug", Stacktrace: "none"})

	l.Slow().Int("k", 1).End()
	l.Severe().Int("k", 2).End()

	m := entries(t, buf)
	if len(m) != 2 {
		t.Fatalf("应写出 2 条, got %d", len(m))
	}
	if m[0]["category"] != CategorySlow || m[0]["level"] != "warn" {
		t.Errorf("slow 日志不符: %v", m[0])
	}
	if m[1]["category"] != CategorySevere || m[1]["level"] != "error" {
		t.Errorf("severe 日志不符: %v", m[1])
	}
}

// TestEventInheritsChainFields 验证 Event 继承 Logger 上的链式字段与全局字段。
func TestEventInheritsChainFields(t *testing.T) {
	l, buf := newTestLogger(t, Config{Level: "debug"})

	AddGlobalFields(String("app", "demo"))
	defer ResetGlobalFields()

	l.WithFields(Field("uid", 1)).WithDuration(2*time.Second).
		Info().Int("age", 20).End()

	m := entries(t, buf)
	if m[0]["uid"] != float64(1) {
		t.Errorf("应继承链式字段 uid: %v", m[0])
	}
	if m[0]["app"] != "demo" {
		t.Errorf("应带全局字段 app: %v", m[0])
	}
	if m[0][DurationKey] != float64(2000) {
		t.Errorf("应继承 duration 字段: %v", m[0])
	}
	if m[0]["age"] != float64(20) {
		t.Errorf("age = %v, want 20", m[0]["age"])
	}
}

// TestEventCtx 验证 Ctx 绑定 context 后自动携带 trace / ctx 字段。
func TestEventCtx(t *testing.T) {
	l, buf := newTestLogger(t, Config{Level: "debug"})

	ctx := ContextWithFields(
		trace.ContextWithSpanContext(context.Background(), newSpanContext(t)),
		String("tenant", "acme"),
	)
	l.Info().Ctx(ctx).Int("age", 20).End()

	m := entries(t, buf)
	if m[0]["tenant"] != "acme" {
		t.Errorf("应带 ctx 字段 tenant: %v", m[0])
	}
	if m[0][TraceKey] == nil || m[0][TraceKey] == "" {
		t.Errorf("应带 trace 字段: %v", m[0])
	}
}

// TestEventStack 验证 Stack() 强制附带堆栈。
func TestEventStack(t *testing.T) {
	l, buf := newTestLogger(t, Config{Level: "debug", Stacktrace: "none"})

	l.Error().Err(errors.New("boom")).Stack().End()

	m := entries(t, buf)
	if s, _ := m[0][StackKey].(string); !strings.Contains(s, "TestEventStack") {
		t.Errorf("应带堆栈且包含调用点: %v", m[0][StackKey])
	}
}

// TestEventCallerPointsToBusiness 验证链式日志的 caller 指向 End() 调用点，
// 而不是 Event / Logger 的内部栈帧。
func TestEventCallerPointsToBusiness(t *testing.T) {
	// 本测试文件与 logx 同包，默认会被「始终跳过」；
	// 这里把 logx 的方法帧（(*Event).* / (*Logger).*）显式列为封装层，
	// 使解析结果落到本测试函数（即业务调用点）。
	withCallerSkipPackages(t, []string{"go.uber.org/zap.", "go.uber.org/zap/", "runtime."}, nil)

	l, buf := newTestLogger(t, Config{
		Level:              "debug",
		CallerSkipPackages: []string{"github.com/gobehemoth/go-pkg/logx.(*"},
	})

	l.Info().Int("age", 20).End()

	m := entries(t, buf)
	caller, _ := m[0][CallerKey].(string)
	if !strings.Contains(caller, "event_test.go:") {
		t.Errorf("caller 应指向业务调用点（End 调用处）, got %q", caller)
	}
}

// TestImmediateCallStillWorks 验证带参数的旧写法立即写出（向后兼容）。
func TestImmediateCallStillWorks(t *testing.T) {
	l, buf := newTestLogger(t, Config{Level: "debug"})

	l.Info("立即写出")
	l.Error(errors.New("boom"))

	m := entries(t, buf)
	if len(m) != 2 {
		t.Fatalf("应写出 2 条, got %d", len(m))
	}
	if m[0]["content"] != "立即写出" {
		t.Errorf("content = %v", m[0]["content"])
	}
	if m[0]["level"] != "info" || m[1]["level"] != "error" {
		t.Errorf("级别不符: %v / %v", m[0]["level"], m[1]["level"])
	}
}

// TestEventPackageLevel 验证包级入口同样支持链式。
func TestEventPackageLevel(t *testing.T) {
	buf := &syncBuffer{}
	old := Default()
	t.Cleanup(func() {
		defaultMu.Lock()
		defaultLogger = old
		defaultMu.Unlock()
	})

	l := newLogger(Config{Level: "debug"}.withDefaults(), zapcoreAddSync(buf))
	defaultMu.Lock()
	defaultLogger = l
	defaultMu.Unlock()

	Info().Int("age", 20).String("name", "alice").End()

	m := entries(t, buf)
	if len(m) != 1 {
		t.Fatalf("应写出 1 条, got %d", len(m))
	}
	if m[0]["age"] != float64(20) || m[0]["name"] != "alice" {
		t.Errorf("字段不符: %v", m[0])
	}
}
