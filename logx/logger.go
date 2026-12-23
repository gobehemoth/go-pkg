package logx

import (
	"context"
	"fmt"
	"os"
	"time"

	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
)

// Logger 是链式日志器，方法与 go-zero 原生 logx.Logger 对齐。
//
// 链式调用示例：
//
//	logx.WithContext(ctx).WithFields(logx.Field("uid", 1)).Infow("下单", logx.Field("amount", 99))
type Logger struct {
	zl     *zap.Logger
	level  zap.AtomicLevel
	ws     zapcore.WriteSyncer
	ctx    context.Context
	fields []LogField
	stat   bool
}

// baseCallerSkip 是 Logger 方法到 zap 调用点之间固定多出的栈帧数。
const baseCallerSkip = 2

// newLogger 按配置构造 Logger。
func newLogger(cfg Config, ws zapcore.WriteSyncer) *Logger {
	level := zap.NewAtomicLevel()
	if lvl, err := ParseLevel(cfg.Level); err == nil {
		level.SetLevel(lvl)
	}

	core := zapcore.NewCore(cfg.buildEncoder(), ws, level)

	opts := []zap.Option{
		zap.AddCallerSkip(baseCallerSkip),
		zap.ErrorOutput(zapcore.AddSync(os.Stderr)),
	}
	if !cfg.DisableCaller {
		opts = append(opts, zap.AddCaller())
	}
	if st := cfg.stacktraceLevel(); st != nil {
		opts = append(opts, zap.AddStacktrace(*st))
	}

	zl := zap.New(core, opts...)
	if cfg.ServiceName != "" {
		zl = zl.Named(cfg.ServiceName)
	}

	l := &Logger{
		zl:    zl,
		level: level,
		ws:    ws,
		stat:  !cfg.DisableStat,
	}

	if len(cfg.Fields) > 0 {
		fields := make([]LogField, 0, len(cfg.Fields))
		for k, v := range cfg.Fields {
			fields = append(fields, Field(k, v))
		}
		l.fields = fields
	}

	return l
}

// Zap 返回底层 zap.Logger，便于需要 zap 原生能力的场景。
func (l *Logger) Zap() *zap.Logger { return l.zl }

// Level 返回当前日志级别。
func (l *Logger) Level() zapcore.Level { return l.level.Level() }

// SetLevel 动态调整日志级别。
func (l *Logger) SetLevel(level string) error {
	lvl, err := ParseLevel(level)
	if err != nil {
		return err
	}

	l.level.SetLevel(lvl)

	return nil
}

// Sync 刷新缓冲区。
func (l *Logger) Sync() error { return l.zl.Sync() }

// Close 刷新缓冲并关闭底层输出（文件句柄等）。
func (l *Logger) Close() error {
	if l.ws != nil {
		if err := l.ws.Sync(); err != nil {
			// 标准输出在部分平台 Sync 会返回 EINVAL，忽略即可
			_ = err
		}
		if c, ok := l.ws.(interface{ Close() error }); ok {
			return c.Close()
		}
	}

	return nil
}

// clone 复制一份 Logger，避免链式调用互相污染。
func (l *Logger) clone() *Logger {
	cp := *l
	if len(l.fields) > 0 {
		cp.fields = make([]LogField, len(l.fields))
		copy(cp.fields, l.fields)
	}

	return &cp
}

// WithFields 返回追加字段的新 Logger（链式）。
func (l *Logger) WithFields(fields ...LogField) *Logger {
	if len(fields) == 0 {
		return l
	}

	cp := l.clone()
	cp.fields = append(cp.fields, fields...)

	return cp
}

// WithContext 返回绑定 context 的新 Logger（链式），日志自动携带 trace / span 与 ctx 字段。
func (l *Logger) WithContext(ctx context.Context) *Logger {
	if ctx == nil {
		return l
	}

	cp := l.clone()
	cp.ctx = ctx

	return cp
}

// WithDuration 返回附带耗时字段的新 Logger（链式），与 go-zero 原生一致。
func (l *Logger) WithDuration(d time.Duration) *Logger {
	return l.WithFields(durationField(d))
}

// WithCallerSkip 返回调整调用栈跳过层数的新 Logger（链式）。
func (l *Logger) WithCallerSkip(skip int) *Logger {
	cp := l.clone()
	cp.zl = cp.zl.WithOptions(zap.AddCallerSkip(skip))

	return cp
}

// Named 返回带名字的新 Logger（链式）。
func (l *Logger) Named(name string) *Logger {
	cp := l.clone()
	cp.zl = cp.zl.Named(name)

	return cp
}

// buildFields 汇总字段：链式字段 + 全局字段 + ctx 字段 + trace/span + 本次字段。
func (l *Logger) buildFields(extra []LogField, category string) []zap.Field {
	total := len(l.fields) + len(extra) + 4
	fields := make([]LogField, 0, total)
	fields = append(fields, l.fields...)
	fields = append(fields, snapshotGlobalFields()...)

	if l.ctx != nil {
		fields = append(fields, traceFields(l.ctx)...)
		fields = append(fields, fieldsFromContext(l.ctx)...)
	}

	if category != "" {
		fields = append(fields, Field(CategoryKey, category))
	}

	fields = append(fields, extra...)

	return toZapFields(fields)
}

// log 是所有级别方法的统一出口。
func (l *Logger) log(lvl zapcore.Level, category, msg string, extra []LogField) {
	if category == CategoryStat && !l.stat {
		return
	}

	if ce := l.zl.Check(lvl, msg); ce != nil {
		ce.Write(l.buildFields(extra, category)...)
	}
}

// format 把变参拼成消息，与 go-zero 原生 fmt.Sprint 行为一致。
func format(v ...any) string {
	if len(v) == 1 {
		if s, ok := v[0].(string); ok {
			return s
		}
	}

	return fmt.Sprint(v...)
}

// ---------------------------------------------------------------- 级别方法

// Debug 输出 debug 级别日志。
func (l *Logger) Debug(v ...any) { l.log(zapcore.DebugLevel, "", format(v...), nil) }

// Debugf 按格式输出 debug 级别日志。
func (l *Logger) Debugf(f string, v ...any) {
	l.log(zapcore.DebugLevel, "", fmt.Sprintf(f, v...), nil)
}

// Debugv 输出 debug 级别日志，值为任意类型。
func (l *Logger) Debugv(v any) { l.log(zapcore.DebugLevel, "", fmt.Sprint(v), nil) }

// Debugw 输出带字段的 debug 级别日志。
func (l *Logger) Debugw(msg string, fields ...LogField) {
	l.log(zapcore.DebugLevel, "", msg, fields)
}

// Debugfn 延迟求值输出 debug 级别日志，级别不满足时不执行 fn。
func (l *Logger) Debugfn(fn func() any) {
	if !l.level.Enabled(zapcore.DebugLevel) {
		return
	}

	l.log(zapcore.DebugLevel, "", fmt.Sprint(fn()), nil)
}

// Info 输出 info 级别日志。
func (l *Logger) Info(v ...any) { l.log(zapcore.InfoLevel, "", format(v...), nil) }

// Infof 按格式输出 info 级别日志。
func (l *Logger) Infof(f string, v ...any) {
	l.log(zapcore.InfoLevel, "", fmt.Sprintf(f, v...), nil)
}

// Infov 输出 info 级别日志，值为任意类型。
func (l *Logger) Infov(v any) { l.log(zapcore.InfoLevel, "", fmt.Sprint(v), nil) }

// Infow 输出带字段的 info 级别日志。
func (l *Logger) Infow(msg string, fields ...LogField) {
	l.log(zapcore.InfoLevel, "", msg, fields)
}

// Infofn 延迟求值输出 info 级别日志，级别不满足时不执行 fn。
func (l *Logger) Infofn(fn func() any) {
	if !l.level.Enabled(zapcore.InfoLevel) {
		return
	}

	l.log(zapcore.InfoLevel, "", fmt.Sprint(fn()), nil)
}

// Warn 输出 warn 级别日志。
func (l *Logger) Warn(v ...any) { l.log(zapcore.WarnLevel, "", format(v...), nil) }

// Warnf 按格式输出 warn 级别日志。
func (l *Logger) Warnf(f string, v ...any) {
	l.log(zapcore.WarnLevel, "", fmt.Sprintf(f, v...), nil)
}

// Warnv 输出 warn 级别日志，值为任意类型。
func (l *Logger) Warnv(v any) { l.log(zapcore.WarnLevel, "", fmt.Sprint(v), nil) }

// Warnw 输出带字段的 warn 级别日志。
func (l *Logger) Warnw(msg string, fields ...LogField) {
	l.log(zapcore.WarnLevel, "", msg, fields)
}

// Error 输出 error 级别日志。
func (l *Logger) Error(v ...any) { l.log(zapcore.ErrorLevel, "", format(v...), nil) }

// Errorf 按格式输出 error 级别日志。
func (l *Logger) Errorf(f string, v ...any) {
	l.log(zapcore.ErrorLevel, "", fmt.Sprintf(f, v...), nil)
}

// Errorv 输出 error 级别日志，值为任意类型。
func (l *Logger) Errorv(v any) { l.log(zapcore.ErrorLevel, "", fmt.Sprint(v), nil) }

// Errorw 输出带字段的 error 级别日志。
func (l *Logger) Errorw(msg string, fields ...LogField) {
	l.log(zapcore.ErrorLevel, "", msg, fields)
}

// ErrorStack 输出 error 级别日志并附带堆栈（无论配置的 stacktrace 级别如何）。
func (l *Logger) ErrorStack(v ...any) {
	cp := l.clone()
	cp.zl = cp.zl.WithOptions(zap.AddStacktrace(zapcore.ErrorLevel))
	cp.log(zapcore.ErrorLevel, "", format(v...), nil)
}

// Errorfn 延迟求值输出 error 级别日志，级别不满足时不执行 fn。
func (l *Logger) Errorfn(fn func() any) {
	if !l.level.Enabled(zapcore.ErrorLevel) {
		return
	}

	l.log(zapcore.ErrorLevel, "", fmt.Sprint(fn()), nil)
}

// Fatal 输出 fatal 级别日志后退出进程。
func (l *Logger) Fatal(v ...any) { l.log(zapcore.FatalLevel, "", format(v...), nil) }

// Fatalf 按格式输出 fatal 级别日志后退出进程。
func (l *Logger) Fatalf(f string, v ...any) {
	l.log(zapcore.FatalLevel, "", fmt.Sprintf(f, v...), nil)
}

// Panic 输出 panic 级别日志后 panic。
func (l *Logger) Panic(v ...any) { l.log(zapcore.PanicLevel, "", format(v...), nil) }

// Panicf 按格式输出 panic 级别日志后 panic。
func (l *Logger) Panicf(f string, v ...any) {
	l.log(zapcore.PanicLevel, "", fmt.Sprintf(f, v...), nil)
}

// ---------------------------------------------------------------- go-zero 兼容分类

// Slow 输出 slow 分类日志（warn 级别），与 go-zero 原生一致。
func (l *Logger) Slow(v ...any) {
	l.log(zapcore.WarnLevel, CategorySlow, format(v...), nil)
}

// Slowf 按格式输出 slow 分类日志。
func (l *Logger) Slowf(f string, v ...any) {
	l.log(zapcore.WarnLevel, CategorySlow, fmt.Sprintf(f, v...), nil)
}

// Slowv 输出 slow 分类日志，值为任意类型。
func (l *Logger) Slowv(v any) { l.log(zapcore.WarnLevel, CategorySlow, fmt.Sprint(v), nil) }

// Sloww 输出带字段的 slow 分类日志。
func (l *Logger) Sloww(msg string, fields ...LogField) {
	l.log(zapcore.WarnLevel, CategorySlow, msg, fields)
}

// Slowfn 延迟求值输出 slow 分类日志。
func (l *Logger) Slowfn(fn func() any) {
	if !l.level.Enabled(zapcore.WarnLevel) {
		return
	}

	l.log(zapcore.WarnLevel, CategorySlow, fmt.Sprint(fn()), nil)
}

// Stat 输出 stat 分类日志（info 级别），Config.Stat 为 false 时不输出。
func (l *Logger) Stat(v ...any) {
	l.log(zapcore.InfoLevel, CategoryStat, format(v...), nil)
}

// Statf 按格式输出 stat 分类日志。
func (l *Logger) Statf(f string, v ...any) {
	l.log(zapcore.InfoLevel, CategoryStat, fmt.Sprintf(f, v...), nil)
}

// Statv 输出 stat 分类日志，值为任意类型。
func (l *Logger) Statv(v any) { l.log(zapcore.InfoLevel, CategoryStat, fmt.Sprint(v), nil) }

// Statw 输出带字段的 stat 分类日志。
func (l *Logger) Statw(msg string, fields ...LogField) {
	l.log(zapcore.InfoLevel, CategoryStat, msg, fields)
}

// Severe 输出 severe 分类日志（error 级别），与 go-zero 原生一致。
func (l *Logger) Severe(v ...any) {
	l.log(zapcore.ErrorLevel, CategorySevere, format(v...), nil)
}

// Severef 按格式输出 severe 分类日志。
func (l *Logger) Severef(f string, v ...any) {
	l.log(zapcore.ErrorLevel, CategorySevere, fmt.Sprintf(f, v...), nil)
}

// Alert 输出告警日志（error 级别 + alert 分类）。
func (l *Logger) Alert(v string) {
	l.log(zapcore.ErrorLevel, "alert", v, nil)
}
