// Package logx 基于 zap 的日志组件，用于替换 go-zero 原生 logx / logc。
//
// 设计目标：与 go-zero 原生日志「用法相似、能力对齐」，但底层换成 zap，
// 便于接入 ELK / Loki 等结构化日志体系。
//
// 1. 初始化（配置项驱动）：
//
//	logx.MustSetup(logx.Config{
//	    ServiceName: "user",
//	    Level:       "info",
//	    Format:      "json",
//	    Output:      "./logs/app.log",
//	    KeepDays:    7,
//	})
//
// 2. 链式调用：
//
//	logx.WithContext(ctx).WithFields(logx.Field("uid", 1)).Infow("下单成功", logx.Field("order", id))
//
// 3. 替换 go-zero 原生日志（框架内部日志也走 zap）：
//
//		logx.MustSetup(cfg)   // Config.ReplaceGoZero 为 true（默认）时自动接管
//
//	 4. 链路追踪：日志自动携带 ctx 中的 trace / span（取自 OpenTelemetry SpanContext），
//	    与 go-zero 的 trace agent 天然兼容。
//
// 5. 落盘：output 为文件路径时按 rotation（size / daily）切割，keep_days 控制保留天数。
package logx

import (
	"fmt"
	"strings"
	"time"

	"go.uber.org/zap/zapcore"
)

// 日志格式。
const (
	FormatJSON    = "json"    // 结构化 JSON（默认，适合生产）
	FormatConsole = "console" // 控制台彩色文本（适合本地开发）
	FormatPlain   = "plain"   // console 的别名
)

// 输出目标。
const (
	OutputStdout = "stdout"
	OutputStderr = "stderr"
)

// 切割方式。
const (
	RotationSize  = "size"  // 按大小切割（默认）
	RotationDaily = "daily" // 按天切割
)

// DefaultTimeFormat 是默认时间格式：服务器本地时间，精确到毫秒。
const DefaultTimeFormat = "2006-01-02 15:04:05.000"

// 日志字段键名。
const (
	// TimeKey 时间字段键名，值为服务器本地时间。
	TimeKey     = "time"
	LevelKey    = "level"
	MessageKey  = "content"
	CallerKey   = "caller"
	LoggerKey   = "logger"
	StackKey    = "stack"
	TraceKey    = "trace"
	SpanKey     = "span"
	DurationKey = "duration"
	CategoryKey = "category"
)

// 日志分类：go-zero 原生把 slow / stat / severe 单独归类，这里保留同样的语义。
const (
	CategorySlow   = "slow"
	CategoryStat   = "stat"
	CategorySevere = "severe"
)

// Config 是日志初始化配置。
//
// json tag 兼容 go-zero 的 conf 加载（支持 optional / default）；
// yaml tag 便于直接用 yaml.v2 / yaml.v3 反序列化。
type Config struct {
	// ServiceName 服务名，写入每条日志的 logger 字段。
	ServiceName string `json:"service_name,optional" yaml:"service_name"`

	// Level 日志级别：debug / info / warn / error / fatal / panic。
	// 兼容 go-zero 的 severe（等同 error）、slow（等同 warn）、stat（等同 info）。
	Level string `json:"level,default=info" yaml:"level"`

	// Format 输出格式：json / console（plain 为 console 别名）。
	Format string `json:"format,default=json" yaml:"format"`

	// Output 输出目标：stdout / stderr / 文件路径（如 ./logs/app.log）。
	Output string `json:"output,default=stdout" yaml:"output"`

	// Console 为 true 时，落盘的同时也输出到标准输出。
	Console bool `json:"console,optional" yaml:"console"`

	// DisableCaller 为 true 时不记录调用位置（caller 字段）。
	// 默认记录，与 go-zero 原生行为一致。
	DisableCaller bool `json:"disable_caller,optional" yaml:"disable_caller"`

	// CallerSkip 额外的调用栈跳过层数，包装日志库时使用。
	//
	// 一般无需设置：caller 默认按包路径过滤栈帧（见 caller.go），
	// 自动跳过 logx / go-pkg / go-zero 日志层 / gorm，落到业务调用点。
	CallerSkip int `json:"caller_skip,optional" yaml:"caller_skip"`

	// CallerSkipPackages 额外跳过的包路径前缀，用于业务自己的日志封装层。
	//
	// 例如业务写了 myapp/pkg/logger 包装本包，希望 caller 指向更外层调用点时，
	// 填 ["github.com/foo/myapp/pkg/logger"]。
	CallerSkipPackages []string `json:"caller_skip_packages,optional" yaml:"caller_skip_packages"`

	// Stacktrace 达到该级别及以上时附带堆栈；none 表示不附带。
	Stacktrace string `json:"stacktrace,default=error" yaml:"stacktrace"`

	// TimeFormat 时间格式，Go 时间布局，默认 DefaultTimeFormat（服务器本地时间）。
	TimeFormat string `json:"time_format,optional" yaml:"time_format"`

	// Rotation 文件切割方式：size / daily。
	Rotation string `json:"rotation,default=size" yaml:"rotation"`

	// KeepDays 日志文件保留天数，0 表示不按天数清理。
	KeepDays int `json:"keep_days,optional" yaml:"keep_days"`

	// MaxSize 单个日志文件大小上限（MB），仅 size 切割有效。
	MaxSize int `json:"max_size,default=100" yaml:"max_size"`

	// MaxBackups 保留的旧文件个数，0 表示不限制个数。
	MaxBackups int `json:"max_backups,optional" yaml:"max_backups"`

	// Compress 是否压缩切割后的旧文件。
	Compress bool `json:"compress,optional" yaml:"compress"`

	// LocalTime 切割文件名是否使用本地时间（否则 UTC）。
	LocalTime bool `json:"local_time,default=true" yaml:"local_time"`

	// DisableStat 为 true 时不输出 stat 分类日志（go-zero 的统计日志）。
	// 默认输出，与 go-zero 原生行为一致。
	DisableStat bool `json:"disable_stat,optional" yaml:"disable_stat"`

	// Fields 附加到每条日志上的全局字段。
	Fields map[string]string `json:"fields,optional" yaml:"fields"`

	// ReplaceGoZero 为 true 时把 go-zero 框架内部日志也接到本 logger。
	ReplaceGoZero bool `json:"replace_go_zero,default=true" yaml:"replace_go_zero"`

	// GoZeroStat 是否输出 go-zero 框架的 stat 统计日志
	// （CPU/内存占用、shedding_stat、qps 等，由 stat / load 包每分钟输出）。
	// 默认 false：接管后直接丢弃，不产生任何日志记录。
	GoZeroStat bool `json:"go_zero_stat,optional" yaml:"go_zero_stat"`

	// GoZeroAccessLog 是否输出 go-zero rest LogHandler 的 [HTTP] 访问日志。
	// 默认 false：接管后直接丢弃，不产生任何日志记录。
	GoZeroAccessLog bool `json:"go_zero_access_log,optional" yaml:"go_zero_access_log"`
}

// withDefaults 补齐零值字段，使手工构造 Config 时也能拿到合理默认值。
func (c Config) withDefaults() Config {
	if strings.TrimSpace(c.Level) == "" {
		c.Level = "info"
	}
	if strings.TrimSpace(c.Format) == "" {
		c.Format = FormatJSON
	}
	if strings.TrimSpace(c.Output) == "" {
		c.Output = OutputStdout
	}
	if strings.TrimSpace(c.Stacktrace) == "" {
		c.Stacktrace = "error"
	}
	if strings.TrimSpace(c.TimeFormat) == "" {
		c.TimeFormat = DefaultTimeFormat
	}
	if strings.TrimSpace(c.Rotation) == "" {
		c.Rotation = RotationSize
	}
	if c.MaxSize <= 0 {
		c.MaxSize = 100
	}

	return c
}

// Validate 校验配置合法性。
func (c Config) Validate() error {
	cfg := c.withDefaults()

	if _, err := ParseLevel(cfg.Level); err != nil {
		return err
	}

	switch strings.ToLower(cfg.Format) {
	case FormatJSON, FormatConsole, FormatPlain:
	default:
		return fmt.Errorf("logx: unsupported format %q (want json / console / plain)", cfg.Format)
	}

	switch strings.ToLower(cfg.Rotation) {
	case RotationSize, RotationDaily:
	default:
		return fmt.Errorf("logx: unsupported rotation %q (want size / daily)", cfg.Rotation)
	}

	if cfg.Stacktrace != "" && !strings.EqualFold(cfg.Stacktrace, "none") {
		if _, err := ParseLevel(cfg.Stacktrace); err != nil {
			return fmt.Errorf("logx: invalid stacktrace level: %w", err)
		}
	}

	if cfg.KeepDays < 0 {
		return fmt.Errorf("logx: keep_days must be >= 0, got %d", cfg.KeepDays)
	}

	return nil
}

// levelAliases 兼容 go-zero 原生级别名。
var levelAliases = map[string]zapcore.Level{
	"debug":   zapcore.DebugLevel,
	"info":    zapcore.InfoLevel,
	"warn":    zapcore.WarnLevel,
	"warning": zapcore.WarnLevel,
	"slow":    zapcore.WarnLevel,
	"stat":    zapcore.InfoLevel,
	"error":   zapcore.ErrorLevel,
	"severe":  zapcore.ErrorLevel,
	"dpanic":  zapcore.DPanicLevel,
	"panic":   zapcore.PanicLevel,
	"fatal":   zapcore.FatalLevel,
}

// ParseLevel 解析日志级别，兼容 go-zero 原生级别名。
func ParseLevel(level string) (zapcore.Level, error) {
	lvl, ok := levelAliases[strings.ToLower(strings.TrimSpace(level))]
	if !ok {
		return zapcore.InfoLevel, fmt.Errorf("logx: unsupported level %q", level)
	}

	return lvl, nil
}

// encoderConfig 生成 zap 编码器配置。
func (c Config) encoderConfig() zapcore.EncoderConfig {
	return zapcore.EncoderConfig{
		TimeKey:        TimeKey,
		LevelKey:       LevelKey,
		NameKey:        LoggerKey,
		MessageKey:     MessageKey,
		CallerKey:      CallerKey,
		StacktraceKey:  StackKey,
		LineEnding:     zapcore.DefaultLineEnding,
		EncodeLevel:    zapcore.LowercaseLevelEncoder,
		EncodeTime:     localTimeEncoder(c.TimeFormat),
		EncodeDuration: zapcore.MillisDurationEncoder,
		EncodeCaller:   zapcore.ShortCallerEncoder,
		EncodeName:     zapcore.FullNameEncoder,
	}
}

// localTimeEncoder 按给定布局输出服务器本地时间。
func localTimeEncoder(layout string) zapcore.TimeEncoder {
	return func(t time.Time, enc zapcore.PrimitiveArrayEncoder) {
		enc.AppendString(t.Local().Format(layout))
	}
}

// buildEncoder 按 format 构造编码器。
func (c Config) buildEncoder() zapcore.Encoder {
	ec := c.encoderConfig()

	switch strings.ToLower(c.Format) {
	case FormatConsole, FormatPlain:
		return zapcore.NewConsoleEncoder(ec)
	default:
		// JSON 额外保证 time 是第一个字段（zap 原生固定 level 在前）。
		return newOrderedJSONEncoder(ec, c.TimeFormat)
	}
}

// stacktraceLevel 返回需要附带堆栈的级别；none 返回 nil。
func (c Config) stacktraceLevel() *zapcore.Level {
	if c.Stacktrace == "" || strings.EqualFold(c.Stacktrace, "none") {
		return nil
	}

	lvl, err := ParseLevel(c.Stacktrace)
	if err != nil {
		return nil
	}

	return &lvl
}

// durationField 把耗时写成毫秒数，与 go-zero 原生 duration 字段口径一致。
func durationField(d time.Duration) LogField {
	return LogField{Key: DurationKey, Value: float64(d) / float64(time.Millisecond)}
}
