package logx

import (
	"context"
	"strings"
	"sync"
	"time"

	zlogx "github.com/zeromicro/go-zero/core/logx"
)

// 全局默认 Logger，供包级函数使用。
var (
	defaultMu     sync.RWMutex
	defaultLogger *Logger
	defaultCloser func() error
	defaultCfg    Config
)

func init() {
	// 未初始化时提供一个可用的默认 logger（json + stdout），避免 nil panic。
	l, closer, err := build(Config{ReplaceGoZero: false})
	if err != nil {
		panic(err)
	}

	defaultLogger = l
	defaultCloser = closer
}

// build 按配置构造 Logger 与关闭函数。
func build(cfg Config) (*Logger, func() error, error) {
	c := cfg.withDefaults()
	if err := c.Validate(); err != nil {
		return nil, nil, err
	}

	ws, closer, err := buildWriteSyncer(c)
	if err != nil {
		return nil, nil, err
	}

	l := newLogger(c, ws)

	if c.ReplaceGoZero {
		replaceGoZero(l, c)
	}

	return l, func() error {
		_ = l.Sync()

		return closer()
	}, nil
}

// New 按配置构造一个独立的 Logger（不影响全局默认 logger）。
func New(cfg Config) (*Logger, error) {
	l, _, err := build(cfg)

	return l, err
}

// SetUp 用配置初始化全局默认 logger。
//
// ReplaceGoZero 为 true（默认）时，同时接管 go-zero 框架内部日志。
func SetUp(cfg Config) error {
	l, closer, err := build(cfg)
	if err != nil {
		return err
	}

	defaultMu.Lock()
	old := defaultCloser
	defaultLogger = l
	defaultCloser = closer
	defaultCfg = cfg.withDefaults()
	defaultMu.Unlock()

	if old != nil {
		_ = old()
	}

	return nil
}

// MustSetup 用配置初始化全局默认 logger，失败时 panic。
func MustSetup(cfg Config) {
	if err := SetUp(cfg); err != nil {
		panic(err)
	}
}

// Default 返回全局默认 logger。
func Default() *Logger {
	defaultMu.RLock()
	defer defaultMu.RUnlock()

	return defaultLogger
}

// Close 关闭全局默认 logger 并刷新缓冲。
func Close() error {
	defaultMu.Lock()
	closer := defaultCloser
	defaultCloser = nil
	defaultMu.Unlock()

	if closer == nil {
		return nil
	}

	return closer()
}

// Sync 刷新全局默认 logger 缓冲。
func Sync() error { return Default().Sync() }

// SetLevel 动态调整全局默认 logger 的级别。
func SetLevel(level string) error { return Default().SetLevel(level) }

// ---------------------------------------------------------------- 包级链式入口

// WithContext 返回绑定 context 的全局 logger（链式）。
func WithContext(ctx context.Context) *Logger { return Default().WithContext(ctx) }

// With 返回追加字段的全局 logger（链式）。
//
// 注意：包级 WithFields 沿用 go-zero 原生语义（往 context 里塞字段），
// 链式追加字段请用 With 或 Default().WithFields(...)。
func With(fields ...LogField) *Logger { return Default().WithFields(fields...) }

// WithDuration 返回附带耗时字段的全局 logger（链式）。
func WithDuration(d time.Duration) *Logger { return Default().WithDuration(d) }

// WithCallerSkip 返回调整调用栈跳过层数的全局 logger（链式）。
func WithCallerSkip(skip int) *Logger { return Default().WithCallerSkip(skip) }

// Named 返回带名字的全局 logger（链式）。
func Named(name string) *Logger { return Default().Named(name) }

// ---------------------------------------------------------------- 包级级别方法
//
// 与实例方法一致：不传参数时返回链式 Event，由 End() 写出。

// Debug 输出 debug 级别日志；不传参数时返回链式 Event。
func Debug(v ...any) *Event { return Default().Debug(v...) }

// Debugf 按格式输出 debug 级别日志。
func Debugf(f string, v ...any) { Default().Debugf(f, v...) }

// Debugv 输出 debug 级别日志，值为任意类型。
func Debugv(v any) { Default().Debugv(v) }

// Debugw 输出带字段的 debug 级别日志。
func Debugw(msg string, fields ...LogField) { Default().Debugw(msg, fields...) }

// Info 输出 info 级别日志；不传参数时返回链式 Event。
func Info(v ...any) *Event { return Default().Info(v...) }

// Infof 按格式输出 info 级别日志。
func Infof(f string, v ...any) { Default().Infof(f, v...) }

// Infov 输出 info 级别日志，值为任意类型。
func Infov(v any) { Default().Infov(v) }

// Infow 输出带字段的 info 级别日志。
func Infow(msg string, fields ...LogField) { Default().Infow(msg, fields...) }

// Warn 输出 warn 级别日志；不传参数时返回链式 Event。
func Warn(v ...any) *Event { return Default().Warn(v...) }

// Warnf 按格式输出 warn 级别日志。
func Warnf(f string, v ...any) { Default().Warnf(f, v...) }

// Warnw 输出带字段的 warn 级别日志。
func Warnw(msg string, fields ...LogField) { Default().Warnw(msg, fields...) }

// Error 输出 error 级别日志；不传参数时返回链式 Event。
func Error(v ...any) *Event { return Default().Error(v...) }

// Errorf 按格式输出 error 级别日志。
func Errorf(f string, v ...any) { Default().Errorf(f, v...) }

// Errorv 输出 error 级别日志，值为任意类型。
func Errorv(v any) { Default().Errorv(v) }

// Errorw 输出带字段的 error 级别日志。
func Errorw(msg string, fields ...LogField) { Default().Errorw(msg, fields...) }

// ErrorStack 输出 error 级别日志并附带堆栈。
func ErrorStack(v ...any) { Default().ErrorStack(v...) }

// Fatal 输出 fatal 级别日志后退出进程；不传参数时返回链式 Event。
func Fatal(v ...any) *Event { return Default().Fatal(v...) }

// Fatalf 按格式输出 fatal 级别日志后退出进程。
func Fatalf(f string, v ...any) { Default().Fatalf(f, v...) }

// Slow 输出 slow 分类日志；不传参数时返回链式 Event。
func Slow(v ...any) *Event { return Default().Slow(v...) }

// Slowf 按格式输出 slow 分类日志。
func Slowf(f string, v ...any) { Default().Slowf(f, v...) }

// Sloww 输出带字段的 slow 分类日志。
func Sloww(msg string, fields ...LogField) { Default().Sloww(msg, fields...) }

// Stat 输出 stat 分类日志；不传参数时返回链式 Event。
func Stat(v ...any) *Event { return Default().Stat(v...) }

// Statf 按格式输出 stat 分类日志。
func Statf(f string, v ...any) { Default().Statf(f, v...) }

// Statw 输出带字段的 stat 分类日志。
func Statw(msg string, fields ...LogField) { Default().Statw(msg, fields...) }

// Severe 输出 severe 分类日志；不传参数时返回链式 Event。
func Severe(v ...any) *Event { return Default().Severe(v...) }

// Severef 按格式输出 severe 分类日志。
func Severef(f string, v ...any) { Default().Severef(f, v...) }

// Alert 输出告警日志。
func Alert(v string) { Default().Alert(v) }

// ---------------------------------------------------------------- go-zero 接管

// goZeroAccessLogPrefix 是 go-zero rest LogHandler 输出内容的前缀。
const goZeroAccessLogPrefix = "[HTTP]"

// goZeroWriter 把 go-zero 框架内部日志桥接到本包 logger。
//
// 实现 go-zero core/logx 的 Writer 接口，框架（rest / rpc / sqlx / stat / load 等）内部
// 通过 logx / logc 输出的日志都会走这里；是否输出由 dropStat / dropAccessLog 决定。
type goZeroWriter struct {
	l             *Logger
	dropStat      bool
	dropAccessLog bool
}

// newGoZeroWriter 按配置构造桥接写入器。
func newGoZeroWriter(l *Logger, c Config) *goZeroWriter {
	return &goZeroWriter{
		l:             l.clone(),
		dropStat:      !c.GoZeroStat,
		dropAccessLog: !c.GoZeroAccessLog,
	}
}

// replaceGoZero 接管 go-zero 原生日志输出。
//
// 先消费 go-zero logx 的 setupOnce：rest.MustNewServer 内部会调用 logx.SetUp，
// 若到那时才首次初始化，会把 writer 换回原生 console / file writer，覆盖这里的接管。
func replaceGoZero(l *Logger, c Config) {
	_ = zlogx.SetUp(zlogx.LogConf{
		ServiceName: c.ServiceName,
		Encoding:    "json",
		Level:       "debug", // 级别过滤交给 zap，go-zero 侧全部放行
		Stat:        true,    // stat 日志放行到本 writer，由 GoZeroStat 决定是否输出
	})

	zlogx.SetWriter(newGoZeroWriter(l, c))
}

// ReplaceGoZero 用全局默认 logger 的配置重新接管 go-zero 原生日志。
//
// SetUp 已自动处理；仅在 go-zero 之后又初始化过日志（如 rest.MustNewServer）时需要手动调用。
func ReplaceGoZero() {
	defaultMu.RLock()
	l, c := defaultLogger, defaultCfg
	defaultMu.RUnlock()

	zlogx.SetWriter(newGoZeroWriter(l, c))
}

func (w *goZeroWriter) Alert(v any) { w.l.Alert(sprint(v)) }

func (w *goZeroWriter) Close() error { return nil }

func (w *goZeroWriter) Debug(v any, fields ...zlogx.LogField) {
	w.l.Debugw(sprint(v), convertFields(fields)...)
}

func (w *goZeroWriter) Error(v any, fields ...zlogx.LogField) {
	msg := sprint(v)
	if w.dropAccessLog && isGoZeroAccessLog(msg) {
		return
	}

	w.l.Errorw(msg, convertFields(fields)...)
}

func (w *goZeroWriter) Info(v any, fields ...zlogx.LogField) {
	msg := sprint(v)
	if w.dropAccessLog && isGoZeroAccessLog(msg) {
		return
	}

	w.l.Infow(msg, convertFields(fields)...)
}

func (w *goZeroWriter) Severe(v any) { w.l.Severe(v) }

func (w *goZeroWriter) Slow(v any, fields ...zlogx.LogField) {
	msg := sprint(v)
	if w.dropAccessLog && isGoZeroAccessLog(msg) {
		return
	}

	w.l.Sloww(msg, convertFields(fields)...)
}

func (w *goZeroWriter) Stack(v any) { w.l.ErrorStack(v) }

func (w *goZeroWriter) Stat(v any, fields ...zlogx.LogField) {
	if w.dropStat {
		return
	}

	w.l.Statw(sprint(v), convertFields(fields)...)
}

// isGoZeroAccessLog 判断是否为 go-zero rest 的访问日志。
func isGoZeroAccessLog(msg string) bool {
	return strings.HasPrefix(msg, goZeroAccessLogPrefix)
}

// convertFields 把 go-zero 原生字段转成本包字段。
func convertFields(fields []zlogx.LogField) []LogField {
	if len(fields) == 0 {
		return nil
	}

	fs := make([]LogField, 0, len(fields))
	for _, f := range fields {
		fs = append(fs, Field(f.Key, f.Value))
	}

	return fs
}
