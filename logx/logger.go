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

	// caller 为 true 时输出 caller 字段（指向业务调用点）。
	caller bool
	// callerSkip 额外跳过的栈帧数，一般无需设置（包路径过滤已覆盖常规封装）。
	callerSkip int
	// callerPkgs 额外跳过的包路径前缀，用于业务自己的日志封装层。
	callerPkgs []string
}

// newLogger 按配置构造 Logger。
func newLogger(cfg Config, ws zapcore.WriteSyncer) *Logger {
	level := zap.NewAtomicLevel()
	if lvl, err := ParseLevel(cfg.Level); err == nil {
		level.SetLevel(lvl)
	}

	core := zapcore.NewCore(cfg.buildEncoder(), ws, level)

	// 注意：这里**不**使用 zap.AddCaller / AddCallerSkip。
	// zap 与 go-zero 的 caller 都按固定栈深度计算，封装库多包一层就会错位；
	// caller 改由 caller.go 的 resolveCaller 按包路径过滤栈帧得出。
	opts := []zap.Option{
		zap.ErrorOutput(zapcore.AddSync(os.Stderr)),
	}
	if st := cfg.stacktraceLevel(); st != nil {
		opts = append(opts, zap.AddStacktrace(*st))
	}

	zl := zap.New(core, opts...)
	if cfg.ServiceName != "" {
		zl = zl.Named(cfg.ServiceName)
	}

	l := &Logger{
		zl:         zl,
		level:      level,
		ws:         ws,
		stat:       !cfg.DisableStat,
		caller:     !cfg.DisableCaller,
		callerSkip: cfg.CallerSkip,
		callerPkgs: cfg.CallerSkipPackages,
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
//
// 一般无需使用：caller 已按包路径过滤，自动跳过 logx / go-pkg / go-zero 日志层 / gorm。
// 仅当业务自行封装日志且不想改包前缀时，才需要额外跳帧。
func (l *Logger) WithCallerSkip(skip int) *Logger {
	cp := l.clone()
	cp.callerSkip += skip

	return cp
}

// Named 返回带名字的新 Logger（链式）。
func (l *Logger) Named(name string) *Logger {
	cp := l.clone()
	cp.zl = cp.zl.Named(name)

	return cp
}

// buildFields 汇总字段：caller + 链式字段 + 全局字段 + ctx 字段 + trace/span + 本次字段。
//
// caller 由 resolveCaller 按包路径过滤栈帧得出，指向业务调用点；
// 外部传入的 caller 字段（如 go-zero 桥接日志自带的）会被本包解析结果覆盖，
// 解析不出业务栈帧时才保留原值兜底。
func (l *Logger) buildFields(extra []LogField, category string) []zap.Field {
	total := len(l.fields) + len(extra) + 5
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

	if !l.caller {
		// 显式关闭 caller 时，外部传入的 caller（如 go-zero 桥接日志自带的）也一并丢弃。
		return toZapFields(dropField(fields, CallerKey))
	}

	// 解析出业务调用点时覆盖外部传入的 caller，避免重复键；
	// 解析不出（整条栈都在封装层内）则保留外部 caller 兜底。
	if caller := resolveCaller(l.callerSkip, l.callerPkgs); caller != "" {
		fields = dropField(fields, CallerKey)
		fields = append([]LogField{Field(CallerKey, caller)}, fields...)
	}

	return toZapFields(fields)
}

// dropField 返回去掉指定键的字段副本（保留原顺序）。
func dropField(fields []LogField, key string) []LogField {
	out := make([]LogField, 0, len(fields))
	for _, f := range fields {
		if f.Key != key {
			out = append(out, f)
		}
	}

	return out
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
//
// 每个级别方法都有两种用法：
//
//	l.Info("消息")                      // 带参数：立即写出（与旧写法完全兼容）
//	l.Info().Int("age", 20).End()      // 不带参数：返回链式 Event，由 End() 写出
//
// 级别未开启时不带参数的调用返回 nil，链式方法与 End() 均为安全的空操作。

// Debug 输出 debug 级别日志；不传参数时返回链式 Event。
func (l *Logger) Debug(v ...any) *Event { return l.emit(zapcore.DebugLevel, "", v) }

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

// Info 输出 info 级别日志；不传参数时返回链式 Event。
func (l *Logger) Info(v ...any) *Event { return l.emit(zapcore.InfoLevel, "", v) }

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

// Warn 输出 warn 级别日志；不传参数时返回链式 Event。
func (l *Logger) Warn(v ...any) *Event { return l.emit(zapcore.WarnLevel, "", v) }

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

// Error 输出 error 级别日志；不传参数时返回链式 Event。
func (l *Logger) Error(v ...any) *Event { return l.emit(zapcore.ErrorLevel, "", v) }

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

// Fatal 输出 fatal 级别日志后退出进程；不传参数时返回链式 Event。
func (l *Logger) Fatal(v ...any) *Event { return l.emit(zapcore.FatalLevel, "", v) }

// Fatalf 按格式输出 fatal 级别日志后退出进程。
func (l *Logger) Fatalf(f string, v ...any) {
	l.log(zapcore.FatalLevel, "", fmt.Sprintf(f, v...), nil)
}

// Panic 输出 panic 级别日志后 panic；不传参数时返回链式 Event。
func (l *Logger) Panic(v ...any) *Event { return l.emit(zapcore.PanicLevel, "", v) }

// Panicf 按格式输出 panic 级别日志后 panic。
func (l *Logger) Panicf(f string, v ...any) {
	l.log(zapcore.PanicLevel, "", fmt.Sprintf(f, v...), nil)
}

// ---------------------------------------------------------------- go-zero 兼容分类

// Slow 输出 slow 分类日志（warn 级别），与 go-zero 原生一致；不传参数时返回链式 Event。
func (l *Logger) Slow(v ...any) *Event { return l.emit(zapcore.WarnLevel, CategorySlow, v) }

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

// Stat 输出 stat 分类日志（info 级别），DisableStat 时不输出；不传参数时返回链式 Event。
func (l *Logger) Stat(v ...any) *Event { return l.emit(zapcore.InfoLevel, CategoryStat, v) }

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

// Severe 输出 severe 分类日志（error 级别），与 go-zero 原生一致；不传参数时返回链式 Event。
func (l *Logger) Severe(v ...any) *Event { return l.emit(zapcore.ErrorLevel, CategorySevere, v) }

// Severef 按格式输出 severe 分类日志。
func (l *Logger) Severef(f string, v ...any) {
	l.log(zapcore.ErrorLevel, CategorySevere, fmt.Sprintf(f, v...), nil)
}

// Alert 输出告警日志（error 级别 + alert 分类）。
func (l *Logger) Alert(v string) {
	l.log(zapcore.ErrorLevel, "alert", v, nil)
}
