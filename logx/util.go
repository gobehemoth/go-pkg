package logx

import "fmt"

// sprint 把任意值转成日志消息文本。
func sprint(v any) string {
	if v == nil {
		return "<nil>"
	}

	if s, ok := v.(string); ok {
		return s
	}

	return fmt.Sprint(v)
}

// formatf 按格式拼日志消息。
func formatf(f string, v ...any) string {
	if len(v) == 0 {
		return f
	}

	return fmt.Sprintf(f, v...)
}
