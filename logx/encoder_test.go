package logx

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

// firstKey 返回 JSON 行的第一个键名。
func firstKey(t *testing.T, line string) string {
	t.Helper()

	dec := json.NewDecoder(strings.NewReader(line))
	tok, err := dec.Token()
	if err != nil {
		t.Fatalf("解析 JSON 失败: %v, line=%q", err, line)
	}

	delim, ok := tok.(json.Delim)
	if !ok || delim != '{' {
		t.Fatalf("首个 token 应为 '{': %v", tok)
	}

	key, err := dec.Token()
	if err != nil {
		t.Fatalf("读取首个键失败: %v", err)
	}

	s, ok := key.(string)
	if !ok {
		t.Fatalf("首个键应为字符串: %v", key)
	}

	return s
}

// TestJSONTimeIsFirstField 验证 JSON 日志的第一个字段是 time。
func TestJSONTimeIsFirstField(t *testing.T) {
	l, buf := newTestLogger(t, Config{Level: "debug", ServiceName: "svc"})

	l.WithFields(Field("uid", 1)).Info("hello")

	line := strings.TrimSpace(buf.String())
	if got := firstKey(t, line); got != TimeKey {
		t.Errorf("首个字段 = %q, want %q: %s", got, TimeKey, line)
	}
	if strings.Contains(line, "@timestamp") {
		t.Errorf("不应再出现 @timestamp: %s", line)
	}
	if !strings.HasPrefix(line, `{"time":`) {
		t.Errorf("应以 {\"time\": 开头: %s", line)
	}
}

// TestJSONFieldOrder 验证字段顺序为 time -> level -> content -> 其余。
func TestJSONFieldOrder(t *testing.T) {
	l, buf := newTestLogger(t, Config{Level: "debug", ServiceName: "svc"})

	l.WithFields(Field("uid", 1)).Error("boom")

	line := strings.TrimSpace(buf.String())

	idx := func(key string) int { return strings.Index(line, `"`+key+`":`) }
	order := []string{TimeKey, LevelKey, MessageKey, LoggerKey, CallerKey, "uid"}
	last := -1
	for _, key := range order {
		i := idx(key)
		if i < 0 {
			t.Fatalf("缺少字段 %q: %s", key, line)
		}
		if i < last {
			t.Errorf("字段 %q 顺序不对: %s", key, line)
		}
		last = i
	}
}

// TestJSONTimeIsServerLocalTime 验证 time 为服务器本地时间且格式正确。
func TestJSONTimeIsServerLocalTime(t *testing.T) {
	l, buf := newTestLogger(t, Config{Level: "debug"})

	before := time.Now()
	l.Info("now")
	after := time.Now()

	got := entries(t, buf)
	raw, ok := got[0][TimeKey].(string)
	if !ok {
		t.Fatalf("time 字段应为字符串: %v", got[0])
	}

	parsed, err := time.ParseInLocation(DefaultTimeFormat, raw, time.Local)
	if err != nil {
		t.Fatalf("time 格式应为 %q: %v (%q)", DefaultTimeFormat, err, raw)
	}

	if parsed.Before(before.Add(-time.Second)) || parsed.After(after.Add(time.Second)) {
		t.Errorf("time = %v, 应落在 [%v, %v] 之间", parsed, before, after)
	}
}

// TestJSONCustomTimeFormat 验证 time_format 可自定义。
func TestJSONCustomTimeFormat(t *testing.T) {
	l, buf := newTestLogger(t, Config{Level: "debug", TimeFormat: "2006-01-02"})

	l.Info("custom")

	got := entries(t, buf)
	raw, _ := got[0][TimeKey].(string)
	if len(raw) != len("2006-01-02") {
		t.Errorf("time = %q, 应为自定义格式 2006-01-02", raw)
	}
}

// TestJSONContentEscaped 验证 content 含特殊字符时仍是合法 JSON。
func TestJSONContentEscaped(t *testing.T) {
	l, buf := newTestLogger(t, Config{Level: "debug"})

	msg := `he said "hi"` + "\n\tand \\ left {"
	l.Info(msg)

	got := entries(t, buf)
	if got[0][MessageKey] != msg {
		t.Errorf("content = %q, want %q", got[0][MessageKey], msg)
	}
}

// TestJSONNoExtraFields 验证没有任何附加字段时输出仍是合法 JSON。
func TestJSONNoExtraFields(t *testing.T) {
	l, buf := newTestLogger(t, Config{Level: "debug", DisableCaller: true})

	l.Info("bare")

	line := strings.TrimSpace(buf.String())
	if !strings.HasSuffix(line, "}") || strings.Contains(line, ",}") {
		t.Errorf("空字段时不应出现多余逗号: %s", line)
	}

	got := entries(t, buf)
	if len(got) != 1 || got[0][MessageKey] != "bare" {
		t.Errorf("解析结果不正确: %v", got)
	}
}

// TestJSONWithStack 验证带堆栈时字段依然合法。
func TestJSONWithStack(t *testing.T) {
	l, buf := newTestLogger(t, Config{Level: "debug"})

	l.ErrorStack("with stack")

	got := entries(t, buf)
	if _, ok := got[0][StackKey]; !ok {
		t.Errorf("缺少堆栈字段: %v", got[0])
	}
	if firstKey(t, strings.TrimSpace(buf.String())) != TimeKey {
		t.Errorf("首个字段仍应为 time")
	}
}

// TestConsoleEncoderKeepsZapOrder 验证 console 格式不受影响（zap 原生 time 已在前）。
func TestConsoleEncoderKeepsZapOrder(t *testing.T) {
	l, buf := newTestLogger(t, Config{Level: "debug", Format: FormatConsole, DisableCaller: true})

	l.Info("console line")

	line := strings.TrimSpace(buf.String())
	if !strings.HasPrefix(line, time.Now().Format("2006-01-02")) {
		t.Errorf("console 输出应以时间开头: %s", line)
	}
	if !strings.Contains(line, "console line") {
		t.Errorf("console 输出缺少内容: %s", line)
	}
}
