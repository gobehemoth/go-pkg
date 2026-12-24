package logx

import (
	"strings"
	"testing"
)

// withCallerSkipPackages 临时替换 caller 解析的跳过列表，测试结束后恢复。
//
// logx 自身的测试代码位于 github.com/gobehemoth/go-pkg/logx 包内，属于「始终跳过」范围；
// 需要验证「caller 指向业务调用点」时，用它把 logx / go-pkg 从跳过列表里摘掉。
func withCallerSkipPackages(t *testing.T, always, defaults []string) {
	t.Helper()

	oldAlways, oldDefaults := alwaysSkipCallerPackages, defaultCallerSkipPackages
	alwaysSkipCallerPackages, defaultCallerSkipPackages = always, defaults
	t.Cleanup(func() {
		alwaysSkipCallerPackages, defaultCallerSkipPackages = oldAlways, oldDefaults
	})
}

func TestShouldSkipCallerFrame(t *testing.T) {
	cases := []struct {
		fn   string
		want bool
	}{
		// logx 自身：始终跳过
		{"github.com/gobehemoth/go-pkg/logx.(*Logger).log", true},
		{"github.com/gobehemoth/go-pkg/logx.(*goZeroWriter).Error", true},
		// zap / runtime：始终跳过
		{"go.uber.org/zap.(*Logger).check", true},
		{"go.uber.org/zap/zapcore.(*ioCore).Write", true},
		{"runtime.Callers", true},
		// go-pkg 其它组件：默认跳过
		{"github.com/gobehemoth/go-pkg/response.ParamError", true},
		{"github.com/gobehemoth/go-pkg/gormx.(*gormLogger).Trace", true},
		// go-zero 日志层：默认跳过
		{"github.com/zeromicro/go-zero/core/logx.(*richLogger).err", true},
		{"github.com/zeromicro/go-zero/core/logc.Errorf", true},
		// gorm / 驱动：默认跳过
		{"gorm.io/gorm.(*DB).Find", true},
		{"github.com/glebarez/sqlite.(*Dialector).Initialize", true},
		{"database/sql.(*DB).QueryContext", true},
		// 框架非日志层、业务代码：不应跳过
		{"github.com/zeromicro/go-zero/rest/handler.LogHandler", false},
		{"github.com/zeromicro/go-zero/core/stat.Report", false},
		{"verify/internal/handler.verifyHandler.func1", false},
		{"main.main", false},
	}

	for _, c := range cases {
		if got := shouldSkipCallerFrame(c.fn, nil); got != c.want {
			t.Errorf("shouldSkipCallerFrame(%q) = %v, want %v", c.fn, got, c.want)
		}
	}
}

// TestShouldSkipCallerFrameNotOverreach 验证前缀匹配不会误伤同模块的其它包。
func TestShouldSkipCallerFrameNotOverreach(t *testing.T) {
	// logx_test / logxhelper 不应被 logx. 前缀误伤（go-pkg/ 前缀仍会命中，这里单独验证细粒度）
	if !shouldSkipCallerFrame("github.com/gobehemoth/go-pkg/logx_test.TestX", nil) {
		t.Log("logx_test 被 go-pkg/ 前缀覆盖（符合预期）")
	}
	// go-zero 非日志层不应被 core/logx. 前缀误伤
	if shouldSkipCallerFrame("github.com/zeromicro/go-zero/core/logxhelper.Foo", nil) {
		t.Error("core/logx. 前缀不应误伤 core/logxhelper")
	}
}

func TestShouldSkipCallerFrameWithExtraPackages(t *testing.T) {
	extra := []string{"github.com/foo/myapp/pkg/logger"}

	if !shouldSkipCallerFrame("github.com/foo/myapp/pkg/logger.Info", extra) {
		t.Error("业务封装层应被跳过")
	}
	if shouldSkipCallerFrame("github.com/foo/myapp/service.Order", extra) {
		t.Error("业务其它包不应被跳过")
	}
	if shouldSkipCallerFrame("main.main", []string{""}) {
		t.Error("空前缀不应跳过任何栈帧")
	}
}

func TestPrettyCaller(t *testing.T) {
	cases := []struct {
		file string
		line int
		want string
	}{
		{"E:/go-zero/verify/internal/handler/verifyhandler.go", 20, "handler/verifyhandler.go:20"},
		{"/app/response/response.go", 192, "response/response.go:192"},
		{"main.go", 10, "main.go:10"},
		{"a/b.go", 3, "a/b.go:3"},
	}

	for _, c := range cases {
		if got := prettyCaller(c.file, c.line); got != c.want {
			t.Errorf("prettyCaller(%q, %d) = %q, want %q", c.file, c.line, got, c.want)
		}
	}
}

// TestResolveCallerPointsToBusinessFrame 验证解析结果落在调用方而非日志库内部。
func TestResolveCallerPointsToBusinessFrame(t *testing.T) {
	// 只保留 zap 与 runtime：本测试文件视为「业务」，应命中 caller_test.go。
	withCallerSkipPackages(t, []string{"go.uber.org/zap.", "go.uber.org/zap/", "runtime."}, nil)

	got := resolveCaller(0, nil)
	if !strings.Contains(got, "caller_test.go:") {
		t.Errorf("caller = %q, 应指向 caller_test.go", got)
	}
}

// TestResolveCallerSkipsWrapperFrames 验证默认配置下 logx / go-pkg 栈帧被跳过。
func TestResolveCallerSkipsWrapperFrames(t *testing.T) {
	got := resolveCaller(0, nil)
	if strings.Contains(got, "caller_test.go:") || strings.Contains(got, "logx/") {
		t.Errorf("默认配置下 logx / go-pkg 栈帧应被跳过, got %q", got)
	}
	if got == "" {
		t.Error("应至少解析到外层栈帧（如 testing）")
	}
}

func TestResolveCallerWithExtraSkip(t *testing.T) {
	withCallerSkipPackages(t, []string{"go.uber.org/zap.", "go.uber.org/zap/", "runtime."}, nil)

	direct := resolveCaller(0, nil)
	skipped := resolveCaller(1, nil)

	if direct == skipped {
		t.Errorf("extraSkip 应改变解析结果: %q vs %q", direct, skipped)
	}
	if strings.Contains(skipped, "caller_test.go:") {
		t.Errorf("多跳一帧后不应仍指向本文件: %q", skipped)
	}
}

// TestResolveCallerExtraPackages 验证业务自定义封装层可被跳过。
func TestResolveCallerExtraPackages(t *testing.T) {
	withCallerSkipPackages(t, []string{"go.uber.org/zap.", "go.uber.org/zap/", "runtime."}, nil)

	got := resolveCaller(0, []string{"github.com/gobehemoth/go-pkg/"})
	if strings.Contains(got, "caller_test.go:") {
		t.Errorf("自定义封装层应被跳过, got %q", got)
	}
}

// TestLoggerCallerNotPointingToWrapper 验证经 Logger 打出的日志 caller 不指向封装库内部。
func TestLoggerCallerNotPointingToWrapper(t *testing.T) {
	l, buf := newTestLogger(t, Config{Level: "debug"})

	l.Info("from test")

	got := entries(t, buf)
	caller, _ := got[0][CallerKey].(string)
	if caller == "" {
		t.Fatal("缺少 caller 字段")
	}
	for _, bad := range []string{"logx/logger.go", "logx/setup.go", "logx/field.go", "response/response.go"} {
		if strings.Contains(caller, bad) {
			t.Errorf("caller = %q, 不应指向封装库内部 %q", caller, bad)
		}
	}
}

// TestLoggerCallerOverridesExternalField 验证外部传入的 caller 被解析结果覆盖，且只有一个 caller 键。
func TestLoggerCallerOverridesExternalField(t *testing.T) {
	l, buf := newTestLogger(t, Config{Level: "debug"})

	l.Infow("bridged", Field(CallerKey, "response/response.go:192"))

	raw := buf.String()
	if strings.Contains(raw, "response/response.go:192") {
		t.Errorf("外部 caller 指向封装库内部，应被覆盖: %s", raw)
	}
	if n := strings.Count(raw, `"caller":`); n != 1 {
		t.Errorf("caller 键出现 %d 次, want 1: %s", n, raw)
	}
}

// TestLoggerCallerKeptWhenUnresolvable 验证解析不出业务栈帧时保留外部 caller 兜底。
func TestLoggerCallerKeptWhenUnresolvable(t *testing.T) {
	// 跳过所有可能出现的包，使业务栈帧解析不出来。
	withCallerSkipPackages(t, []string{
		"go.uber.org/zap.", "go.uber.org/zap/", "runtime.", "testing.",
		"github.com/gobehemoth/go-pkg/",
	}, nil)

	l, buf := newTestLogger(t, Config{Level: "debug"})

	l.Infow("fallback", Field(CallerKey, "external/place.go:7"))

	got := entries(t, buf)
	if got[0][CallerKey] != "external/place.go:7" {
		t.Errorf("解析失败时应保留外部 caller, got %v", got[0][CallerKey])
	}
}

// TestLoggerDisableCaller 验证 DisableCaller 时不输出 caller（含外部传入的）。
func TestLoggerDisableCaller(t *testing.T) {
	l, buf := newTestLogger(t, Config{Level: "debug", DisableCaller: true})

	l.Infow("no caller", Field(CallerKey, "external/place.go:7"))

	got := entries(t, buf)
	if _, ok := got[0][CallerKey]; ok {
		t.Errorf("DisableCaller=true 时不应有 caller 字段: %v", got[0])
	}
}

// TestDropField 验证 dropField 保留原顺序并去掉指定键。
func TestDropField(t *testing.T) {
	in := []LogField{
		Field("a", 1),
		Field(CallerKey, "x.go:1"),
		Field("b", 2),
		Field(CallerKey, "y.go:2"),
	}

	out := dropField(in, CallerKey)
	if len(out) != 2 {
		t.Fatalf("字段数 = %d, want 2: %v", len(out), out)
	}
	if out[0].Key != "a" || out[1].Key != "b" {
		t.Errorf("顺序应保持不变: %v", out)
	}
	if len(in) != 4 {
		t.Errorf("不应修改入参: %v", in)
	}
}
