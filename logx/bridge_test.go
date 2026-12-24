package logx

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	zlogx "github.com/zeromicro/go-zero/core/logx"
)

// TestGoZeroNoiseDroppedByDefault 验证默认丢弃 go-zero 的 stat 与 [HTTP] 访问日志。
func TestGoZeroNoiseDroppedByDefault(t *testing.T) {
	l, buf := newTestLogger(t, Config{Level: "debug"})
	w := newGoZeroWriter(l, Config{})

	w.Stat("CPU: 0m, MEMORY: Alloc=0.6Mi")
	w.Info("[HTTP] 200 - POST /verify - 127.0.0.1:58144 - curl/8.8.0")
	w.Error("[HTTP] 500 - POST /verify - 127.0.0.1:58144 - curl/8.8.0")
	w.Slow("[HTTP] 200 - POST /verify - slowcall(1s)")
	w.Info("业务日志")

	got := entries(t, buf)
	if len(got) != 1 {
		t.Fatalf("日志条数 = %d, want 1（stat 与访问日志应被丢弃）: %v", len(got), got)
	}
	if got[0][MessageKey] != "业务日志" {
		t.Errorf("剩余日志应为业务日志: %v", got[0])
	}
}

// TestGoZeroNoiseKeptWhenEnabled 验证开关打开后 stat 与访问日志照常输出。
func TestGoZeroNoiseKeptWhenEnabled(t *testing.T) {
	l, buf := newTestLogger(t, Config{Level: "debug"})
	w := newGoZeroWriter(l, Config{GoZeroStat: true, GoZeroAccessLog: true})

	w.Stat("CPU: 0m")
	w.Info("[HTTP] 200 - GET /ping")
	w.Info("业务日志")

	got := entries(t, buf)
	if len(got) != 3 {
		t.Fatalf("日志条数 = %d, want 3: %v", len(got), got)
	}
	if got[0][CategoryKey] != CategoryStat {
		t.Errorf("stat 未带分类: %v", got[0])
	}
	if got[1][MessageKey] != "[HTTP] 200 - GET /ping" {
		t.Errorf("访问日志内容不正确: %v", got[1])
	}
}

// TestIsGoZeroAccessLog 验证访问日志前缀识别。
func TestIsGoZeroAccessLog(t *testing.T) {
	cases := map[string]bool{
		"[HTTP] 200 - POST /verify":      true,
		"[HTTP] 500 - GET /x - slowcall": true,
		"普通日志 [HTTP]":                    false,
		"":                               false,
	}

	for msg, want := range cases {
		if got := isGoZeroAccessLog(msg); got != want {
			t.Errorf("isGoZeroAccessLog(%q) = %v, want %v", msg, got, want)
		}
	}
}

// TestReplaceGoZeroSurvivesGoZeroSetUp 验证 go-zero 之后再调 logx.SetUp 不会覆盖接管。
func TestReplaceGoZeroSurvivesGoZeroSetUp(t *testing.T) {
	l, buf := newTestLogger(t, Config{Level: "debug"})
	replaceGoZero(l, Config{GoZeroStat: true, GoZeroAccessLog: true})

	// 模拟 rest.MustNewServer 内部的 logx.SetUp
	if err := zlogx.SetUp(zlogx.LogConf{Mode: "console", Encoding: "json"}); err != nil {
		t.Fatalf("go-zero SetUp 失败: %v", err)
	}

	zlogx.Info("after go-zero setup")

	got := entries(t, buf)
	if len(got) != 1 || got[0][MessageKey] != "after go-zero setup" {
		t.Fatalf("接管被 go-zero SetUp 覆盖: %v", got)
	}
}

// TestBridgedLogHasSingleCaller 验证桥接日志只有一个 caller 键，且不再指向封装库内部
// （go-zero 按固定栈深度算出的 caller 会被本包按包路径解析的结果覆盖）。
func TestBridgedLogHasSingleCaller(t *testing.T) {
	l, buf := newTestLogger(t, Config{Level: "debug"})
	w := newGoZeroWriter(l, Config{GoZeroStat: true, GoZeroAccessLog: true})

	w.Info("framework", zlogx.Field(CallerKey, "response/response.go:192"))

	raw := buf.String()
	if n := strings.Count(raw, `"caller":`); n != 1 {
		t.Errorf("caller 键出现 %d 次, want 1: %s", n, raw)
	}
	if strings.Contains(raw, "response/response.go:192") {
		t.Errorf("go-zero 传入的 caller 指向封装库内部，应被覆盖: %s", raw)
	}
	// 本测试文件在 go-pkg 内会被跳过，caller 应落到更外层（testing），而非 logx 内部。
	for _, bad := range []string{"logx/setup.go", "logx/logger.go", "core/logx/"} {
		if strings.Contains(raw, bad) {
			t.Errorf("caller 不应指向日志库内部 %q: %s", bad, raw)
		}
	}
}

// TestSetUpDropsGoZeroNoise 验证包级 SetUp + 默认配置下噪声日志不落盘。
func TestSetUpDropsGoZeroNoise(t *testing.T) {
	path := filepath.Join(t.TempDir(), "app.log")

	if err := SetUp(Config{Level: "debug", Output: path, ReplaceGoZero: true}); err != nil {
		t.Fatalf("SetUp 失败: %v", err)
	}

	zlogx.Statf("CPU: 0m")
	zlogx.Info("[HTTP] 200 - POST /verify")
	zlogx.Info("keep me")

	if err := Close(); err != nil {
		t.Fatalf("Close 失败: %v", err)
	}

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("读取日志失败: %v", err)
	}

	text := string(data)
	if strings.Contains(text, "CPU: 0m") || strings.Contains(text, "[HTTP]") {
		t.Errorf("go-zero 噪声日志未丢弃: %s", text)
	}
	if !strings.Contains(text, "keep me") {
		t.Errorf("业务日志丢失: %s", text)
	}
}
