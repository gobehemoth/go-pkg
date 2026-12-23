package logx

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// newTestLogger 构造一个写入内存缓冲的 logger，便于断言输出内容。
func newTestLogger(t *testing.T, cfg Config) (*Logger, *syncBuffer) {
	t.Helper()

	buf := &syncBuffer{}
	c := cfg.withDefaults()
	l := newLogger(c, zapcoreAddSync(buf))

	return l, buf
}

// entries 把缓冲区内容按行解析成 JSON 对象。
func entries(t *testing.T, buf *syncBuffer) []map[string]any {
	t.Helper()

	var out []map[string]any
	for _, line := range strings.Split(strings.TrimSpace(buf.String()), "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}

		var m map[string]any
		if err := json.Unmarshal([]byte(line), &m); err != nil {
			t.Fatalf("日志不是合法 JSON: %q, err=%v", line, err)
		}

		out = append(out, m)
	}

	return out
}

func TestConfigDefaults(t *testing.T) {
	c := Config{}.withDefaults()

	if c.Level != "info" {
		t.Errorf("Level 默认值 = %q, want info", c.Level)
	}
	if c.Format != FormatJSON {
		t.Errorf("Format 默认值 = %q, want json", c.Format)
	}
	if c.Output != OutputStdout {
		t.Errorf("Output 默认值 = %q, want stdout", c.Output)
	}
	if c.Rotation != RotationSize {
		t.Errorf("Rotation 默认值 = %q, want size", c.Rotation)
	}
	if c.MaxSize != 100 {
		t.Errorf("MaxSize 默认值 = %d, want 100", c.MaxSize)
	}
	if c.TimeFormat != DefaultTimeFormat {
		t.Errorf("TimeFormat 默认值 = %q", c.TimeFormat)
	}
	if c.Stacktrace != "error" {
		t.Errorf("Stacktrace 默认值 = %q, want error", c.Stacktrace)
	}
}

func TestConfigValidate(t *testing.T) {
	tests := []struct {
		name    string
		cfg     Config
		wantErr bool
	}{
		{"空配置合法", Config{}, false},
		{"完整配置合法", Config{Level: "debug", Format: "console", Rotation: "daily", KeepDays: 7}, false},
		{"非法级别", Config{Level: "verbose"}, true},
		{"非法格式", Config{Format: "xml"}, true},
		{"非法切割", Config{Rotation: "hourly"}, true},
		{"非法堆栈级别", Config{Stacktrace: "nope"}, true},
		{"负保留天数", Config{KeepDays: -1}, true},
		{"go-zero 级别名兼容", Config{Level: "severe"}, false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := tt.cfg.Validate()
			if (err != nil) != tt.wantErr {
				t.Errorf("Validate() err = %v, wantErr = %v", err, tt.wantErr)
			}
		})
	}
}

func TestParseLevel(t *testing.T) {
	tests := map[string]string{
		"debug":     "debug",
		"INFO":      "info",
		"warn":      "warn",
		"slow":      "warn",
		"stat":      "info",
		"error":     "error",
		"severe":    "error",
		"fatal":     "fatal",
		"panic":     "panic",
		" warning ": "warn",
	}

	for in, want := range tests {
		lvl, err := ParseLevel(in)
		if err != nil {
			t.Fatalf("ParseLevel(%q) 报错: %v", in, err)
		}
		if lvl.String() != want {
			t.Errorf("ParseLevel(%q) = %s, want %s", in, lvl, want)
		}
	}

	if _, err := ParseLevel("nope"); err == nil {
		t.Error("ParseLevel(非法值) 应当报错")
	}
}

func TestLoggerBasicLevels(t *testing.T) {
	l, buf := newTestLogger(t, Config{Level: "debug", ServiceName: "svc"})

	l.Debug("d")
	l.Info("i")
	l.Warn("w")
	l.Error("e")
	l.Infof("fmt %d", 42)
	l.Infov(123)
	l.Infow("with", Field("k", "v"))

	got := entries(t, buf)
	if len(got) != 7 {
		t.Fatalf("日志条数 = %d, want 7", len(got))
	}

	if got[0][LevelKey] != "debug" || got[1][LevelKey] != "info" ||
		got[2][LevelKey] != "warn" || got[3][LevelKey] != "error" {
		t.Errorf("级别不正确: %v %v %v %v",
			got[0][LevelKey], got[1][LevelKey], got[2][LevelKey], got[3][LevelKey])
	}

	if got[1][MessageKey] != "i" {
		t.Errorf("消息 = %v, want i", got[1][MessageKey])
	}
	if got[1][LoggerKey] != "svc" {
		t.Errorf("logger = %v, want svc", got[1][LoggerKey])
	}
	if got[4][MessageKey] != "fmt 42" {
		t.Errorf("Infof 消息 = %v, want 'fmt 42'", got[4][MessageKey])
	}
	if got[5][MessageKey] != "123" {
		t.Errorf("Infov 消息 = %v, want 123", got[5][MessageKey])
	}
	if got[6]["k"] != "v" {
		t.Errorf("Infow 字段 k = %v, want v", got[6]["k"])
	}
	if _, ok := got[0][TimeKey]; !ok {
		t.Error("缺少时间字段")
	}
	if _, ok := got[0][CallerKey]; !ok {
		t.Error("缺少 caller 字段")
	}
}

func TestLoggerLevelFilter(t *testing.T) {
	l, buf := newTestLogger(t, Config{Level: "warn"})

	l.Debug("d")
	l.Info("i")
	l.Warn("w")
	l.Error("e")

	got := entries(t, buf)
	if len(got) != 2 {
		t.Fatalf("日志条数 = %d, want 2（仅 warn/error）", len(got))
	}
	if got[0][LevelKey] != "warn" || got[1][LevelKey] != "error" {
		t.Errorf("级别 = %v %v, want warn error", got[0][LevelKey], got[1][LevelKey])
	}
}

func TestLoggerSetLevel(t *testing.T) {
	l, buf := newTestLogger(t, Config{Level: "error"})

	l.Info("before")
	if err := l.SetLevel("debug"); err != nil {
		t.Fatalf("SetLevel 失败: %v", err)
	}
	l.Debug("after")

	got := entries(t, buf)
	if len(got) != 1 || got[0][MessageKey] != "after" {
		t.Fatalf("动态调整级别后应只有 after，实际 %v", got)
	}

	if err := l.SetLevel("nope"); err == nil {
		t.Error("SetLevel(非法值) 应当报错")
	}
}

func TestLoggerLazyFn(t *testing.T) {
	l, buf := newTestLogger(t, Config{Level: "info"})

	called := false
	l.Debugfn(func() any {
		called = true
		return "x"
	})
	if called {
		t.Error("级别不满足时不应执行 fn")
	}

	l.Infofn(func() any { return "lazy" })
	got := entries(t, buf)
	if len(got) != 1 || got[0][MessageKey] != "lazy" {
		t.Errorf("Infofn 输出 = %v", got)
	}
}

func TestLoggerChain(t *testing.T) {
	l, buf := newTestLogger(t, Config{Level: "debug"})

	// 链式调用不应污染原 logger
	chained := l.WithFields(Field("a", 1)).WithFields(Field("b", 2)).Named("sub")
	chained.Infow("chained")
	l.Infow("origin")

	got := entries(t, buf)
	if len(got) != 2 {
		t.Fatalf("日志条数 = %d, want 2", len(got))
	}

	if got[0]["a"] != float64(1) || got[0]["b"] != float64(2) {
		t.Errorf("链式字段缺失: %v", got[0])
	}
	if got[0][LoggerKey] != "sub" {
		t.Errorf("Named 未生效: %v", got[0][LoggerKey])
	}

	if _, ok := got[1]["a"]; ok {
		t.Error("链式调用污染了原 logger")
	}
}

func TestLoggerWithDuration(t *testing.T) {
	l, buf := newTestLogger(t, Config{Level: "debug"})

	l.WithDuration(1500 * time.Millisecond).Info("slow op")

	got := entries(t, buf)
	if len(got) != 1 {
		t.Fatalf("日志条数 = %d, want 1", len(got))
	}
	if got[0][DurationKey] != float64(1500) {
		t.Errorf("duration = %v, want 1500 (ms)", got[0][DurationKey])
	}
}

func TestLoggerCategories(t *testing.T) {
	l, buf := newTestLogger(t, Config{Level: "debug"})

	l.Slow("s")
	l.Stat("st")
	l.Severe("sv")
	l.Alert("al")

	got := entries(t, buf)
	if len(got) != 4 {
		t.Fatalf("日志条数 = %d, want 4", len(got))
	}

	wantCat := []string{CategorySlow, CategoryStat, CategorySevere, "alert"}
	for i, want := range wantCat {
		if got[i][CategoryKey] != want {
			t.Errorf("第 %d 条 category = %v, want %s", i, got[i][CategoryKey], want)
		}
	}

	if got[0][LevelKey] != "warn" || got[1][LevelKey] != "info" || got[2][LevelKey] != "error" {
		t.Errorf("分类级别不对: %v %v %v", got[0][LevelKey], got[1][LevelKey], got[2][LevelKey])
	}
}

func TestLoggerStatDisabled(t *testing.T) {
	l, buf := newTestLogger(t, Config{Level: "debug", DisableStat: true})

	l.Stat("st")
	l.Statf("st %d", 1)
	l.Statw("st", Field("k", "v"))
	l.Info("normal")

	got := entries(t, buf)
	if len(got) != 1 || got[0][MessageKey] != "normal" {
		t.Errorf("DisableStat=true 后应只输出 normal，实际 %v", got)
	}
}

func TestLoggerErrorStack(t *testing.T) {
	l, buf := newTestLogger(t, Config{Level: "debug"})

	l.ErrorStack("boom")

	got := entries(t, buf)
	if len(got) != 1 {
		t.Fatalf("日志条数 = %d, want 1", len(got))
	}
	stack, ok := got[0][StackKey].(string)
	if !ok || !strings.Contains(stack, "TestLoggerErrorStack") {
		t.Errorf("缺少堆栈字段: %v", got[0][StackKey])
	}
}

func TestLoggerContextFields(t *testing.T) {
	l, buf := newTestLogger(t, Config{Level: "debug"})

	ctx := ContextWithFields(t.Context(), Field("uid", 7))
	l.WithContext(ctx).Infow("with ctx")

	got := entries(t, buf)
	if len(got) != 1 {
		t.Fatalf("日志条数 = %d, want 1", len(got))
	}
	if got[0]["uid"] != float64(7) {
		t.Errorf("ctx 字段 uid = %v, want 7", got[0]["uid"])
	}
}

func TestContextWithFieldsAppend(t *testing.T) {
	ctx := ContextWithFields(t.Context(), Field("a", 1))
	ctx = ContextWithFields(ctx, Field("b", 2))

	fields := fieldsFromContext(ctx)
	if len(fields) != 2 {
		t.Fatalf("字段数 = %d, want 2", len(fields))
	}
	if fields[0].Key != "a" || fields[1].Key != "b" {
		t.Errorf("字段顺序不对: %v", fields)
	}

	if got := fieldsFromContext(t.Context()); got != nil {
		t.Error("无字段 context 应返回 nil")
	}
}

func TestGlobalFields(t *testing.T) {
	t.Cleanup(ResetGlobalFields)

	l, buf := newTestLogger(t, Config{Level: "debug"})

	AddGlobalFields(Field("app", "go-pkg"))
	l.Info("with global")
	AddGlobalFields(Field("env", "test"))
	l.Info("with two")

	got := entries(t, buf)
	if len(got) != 2 {
		t.Fatalf("日志条数 = %d, want 2", len(got))
	}
	if got[0]["app"] != "go-pkg" || got[0]["env"] != nil {
		t.Errorf("第一条全局字段 = %v", got[0])
	}
	if got[1]["app"] != "go-pkg" || got[1]["env"] != "test" {
		t.Errorf("第二条全局字段 = %v", got[1])
	}
}

func TestLoggerConsoleFormat(t *testing.T) {
	buf := &syncBuffer{}
	l := newLogger(Config{Level: "debug", Format: FormatConsole}.withDefaults(), zapcoreAddSync(buf))

	l.Info("console msg")

	out := buf.String()
	if !strings.Contains(out, "console msg") {
		t.Errorf("console 输出不含消息: %q", out)
	}
	if strings.HasPrefix(strings.TrimSpace(out), "{") {
		t.Errorf("console 格式不应是 JSON: %q", out)
	}
}

func TestLoggerAddCallerDisabled(t *testing.T) {
	l, buf := newTestLogger(t, Config{Level: "debug", DisableCaller: true})

	l.Info("no caller")

	got := entries(t, buf)
	if _, ok := got[0][CallerKey]; ok {
		t.Error("DisableCaller=true 时不应有 caller 字段")
	}
}

func TestLoggerNoStacktraceBelowLevel(t *testing.T) {
	l, buf := newTestLogger(t, Config{Level: "debug", Stacktrace: "error"})

	l.Info("info no stack")

	got := entries(t, buf)
	if _, ok := got[0][StackKey]; ok {
		t.Error("info 级别不应附带堆栈")
	}
}

func TestBuildFileWriterSize(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "app.log")

	l, err := New(Config{Level: "debug", Output: path, Rotation: RotationSize, MaxSize: 1})
	if err != nil {
		t.Fatalf("New 失败: %v", err)
	}

	l.Info("to file")
	if err := l.Close(); err != nil {
		t.Fatalf("Close 失败: %v", err)
	}

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("读取日志文件失败: %v", err)
	}
	if !strings.Contains(string(data), "to file") {
		t.Errorf("文件内容不含日志: %q", data)
	}
}

func TestBuildFileWriterCreatesDir(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "nested", "deep", "app.log")

	l, err := New(Config{Output: path})
	if err != nil {
		t.Fatalf("New 失败: %v", err)
	}
	defer l.Close()

	if _, err := os.Stat(filepath.Dir(path)); err != nil {
		t.Errorf("未自动创建日志目录: %v", err)
	}
}

func TestDailyRotationAndKeepDays(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "app.log")

	cfg := Config{Level: "debug", Output: path, Rotation: RotationDaily, KeepDays: 2}
	c := cfg.withDefaults()

	w, err := newFileWriter(c)
	if err != nil {
		t.Fatalf("newFileWriter 失败: %v", err)
	}
	defer w.Close()

	// 模拟 4 天，每天写一条
	base := time.Date(2026, 12, 10, 10, 0, 0, 0, time.Local)
	for i := 0; i < 4; i++ {
		day := base.AddDate(0, 0, i)
		w.now = func() time.Time { return day }

		if _, err := w.Write([]byte("day " + day.Format("2006-01-02") + "\n")); err != nil {
			t.Fatalf("写入失败: %v", err)
		}
	}

	names, err := w.listLogFiles()
	if err != nil {
		t.Fatalf("列目录失败: %v", err)
	}

	// 最后一天是 12-13，keep_days=2 -> 保留 12-12、12-13，12-10/12-11 应被清理
	if len(names) != 2 {
		t.Fatalf("保留文件数 = %d (%v), want 2", len(names), names)
	}

	for _, n := range names {
		if strings.Contains(n, "12-10") || strings.Contains(n, "12-11") {
			t.Errorf("过期文件未清理: %s", n)
		}
	}
}

func TestDailyName(t *testing.T) {
	w := &fileWriter{path: filepath.Join("logs", "app.log")}

	got := w.dailyName("2026-12-16")
	want := filepath.Join("logs", "app-2026-12-16.log")
	if got != want {
		t.Errorf("dailyName = %q, want %q", got, want)
	}
}

func TestDailyKeepDaysZeroKeepsAll(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "app.log")

	w, err := newFileWriter(Config{Output: path, Rotation: RotationDaily, KeepDays: 0}.withDefaults())
	if err != nil {
		t.Fatalf("newFileWriter 失败: %v", err)
	}
	defer w.Close()

	base := time.Date(2026, 12, 1, 10, 0, 0, 0, time.Local)
	for i := 0; i < 5; i++ {
		day := base.AddDate(0, 0, i)
		w.now = func() time.Time { return day }
		if _, err := w.Write([]byte("x\n")); err != nil {
			t.Fatalf("写入失败: %v", err)
		}
	}

	names, err := w.listLogFiles()
	if err != nil {
		t.Fatalf("列目录失败: %v", err)
	}
	if len(names) != 5 {
		t.Errorf("keep_days=0 应保留全部，实际 %d 个: %v", len(names), names)
	}
}

func TestNewInvalidConfig(t *testing.T) {
	if _, err := New(Config{Level: "nope"}); err == nil {
		t.Error("非法配置应当报错")
	}
}

func TestDefaultLoggerAvailable(t *testing.T) {
	if Default() == nil {
		t.Fatal("默认 logger 不应为 nil")
	}

	// 未初始化时也能正常调用，不应 panic
	Default().Info("default logger works")
}

func TestSetUpAndClose(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "setup.log")

	if err := SetUp(Config{Level: "debug", Output: path, ReplaceGoZero: false}); err != nil {
		t.Fatalf("SetUp 失败: %v", err)
	}

	Info("global info")
	Infof("global %s", "fmt")
	Infow("global w", Field("k", "v"))
	With(Field("chain", 1)).Info("chained")
	WithContext(t.Context()).Info("ctx")

	if err := Close(); err != nil {
		t.Fatalf("Close 失败: %v", err)
	}

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("读取日志失败: %v", err)
	}

	for _, want := range []string{"global info", "global fmt", "global w", "chained", "ctx"} {
		if !strings.Contains(string(data), want) {
			t.Errorf("日志缺少 %q: %s", want, data)
		}
	}
}

func TestMustSetupPanicsOnInvalid(t *testing.T) {
	defer func() {
		if r := recover(); r == nil {
			t.Error("MustSetup 非法配置应当 panic")
		}
	}()

	MustSetup(Config{Level: "nope"})
}

func TestSprint(t *testing.T) {
	tests := []struct {
		in   any
		want string
	}{
		{nil, "<nil>"},
		{"str", "str"},
		{123, "123"},
		{true, "true"},
	}

	for _, tt := range tests {
		if got := sprint(tt.in); got != tt.want {
			t.Errorf("sprint(%v) = %q, want %q", tt.in, got, tt.want)
		}
	}
}

func TestToZapFields(t *testing.T) {
	if got := toZapFields(nil); got != nil {
		t.Error("空字段应返回 nil")
	}

	fs := toZapFields([]LogField{Field("a", 1), Field("b", "x")})
	if len(fs) != 2 {
		t.Fatalf("字段数 = %d, want 2", len(fs))
	}
	if fs[0].Key != "a" || fs[1].Key != "b" {
		t.Errorf("字段键不对: %v", fs)
	}
}

func TestFieldHelpers(t *testing.T) {
	if Field("k", 1).Key != "k" {
		t.Error("Field 键不对")
	}
	if Any("k", 1).Value != 1 {
		t.Error("Any 值不对")
	}
	if String("k", "v").Value != "v" {
		t.Error("String 值不对")
	}
	if Int("k", 3).Value != 3 {
		t.Error("Int 值不对")
	}
	if Int64("k", int64(3)).Value != int64(3) {
		t.Error("Int64 值不对")
	}
	if Bool("k", true).Value != true {
		t.Error("Bool 值不对")
	}
	if Err(os.ErrNotExist).Key != "error" {
		t.Error("Err 键应为 error")
	}
}
