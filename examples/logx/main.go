// Command logx 演示 go-pkg/logx 的用法：配置初始化、链式调用、链路追踪、
// 落盘与切割，以及接管 go-zero 原生日志。
//
// 运行：go run ./examples/logx
package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/gobehemoth/go-pkg/logx"

	zlogx "github.com/zeromicro/go-zero/core/logx"
	"go.opentelemetry.io/otel/trace"
)

func main() {
	dir, err := os.MkdirTemp("", "logx-demo")
	if err != nil {
		panic(err)
	}
	defer os.RemoveAll(dir)

	logFile := filepath.Join(dir, "app.log")

	// 1. 配置初始化（对应 yaml 中的 log: 段）
	//
	//	log:
	//	  level: info
	//	  format: json
	//	  output: ./logs/app.log
	//	  keep_days: 7
	cfg := logx.Config{
		ServiceName: "demo",
		Level:       "debug",
		Format:      "json",
		Output:      logFile,
		Rotation:    logx.RotationDaily,
		KeepDays:    7,
		// ReplaceGoZero 默认 true：go-zero 框架内部日志也会走这里
	}

	if err := logx.SetUp(cfg); err != nil {
		panic(err)
	}
	defer logx.Close()

	fmt.Println("== 1. 各级别日志 ==")
	logx.Debug("debug 消息")
	logx.Info("info 消息")
	logx.Warn("warn 消息")
	logx.Error("error 消息")
	logx.Infof("格式化: %s = %d", "count", 42)
	logx.Slow("slow 分类（慢调用）")
	logx.Stat("stat 分类（统计）")
	logx.Severe("severe 分类")

	fmt.Println("\n== 2. 链式调用 ==")
	logx.With(logx.Field("order_id", 1001)).
		WithFields(logx.Field("amount", 99.5)).
		Infow("下单成功", logx.Field("channel", "app"))

	logx.WithDuration(1500 * time.Millisecond).Info("带耗时的日志")

	fmt.Println("\n== 3. 链路追踪（ctx 中有 span 时自动带 trace / span）==")
	ctx := contextWithSpan()
	logx.WithContext(ctx).Infow("带 trace 的日志")

	fmt.Println("\n== 4. context 携带字段 ==")
	ctx = logx.ContextWithFields(ctx, logx.Field("uid", 7))
	logx.WithContext(ctx).Info("ctx 字段会自动带上")

	fmt.Println("\n== 5. 全局字段 ==")
	logx.AddGlobalFields(logx.Field("env", "demo"))
	logx.Info("带全局字段")
	logx.ResetGlobalFields()

	fmt.Println("\n== 6. go-zero 原生日志已被接管 ==")
	zlogx.Info("这行来自 go-zero 原生 logx，实际由 zap 输出")

	fmt.Println("\n== 7. 独立 logger（不影响全局）==")
	other, err := logx.New(logx.Config{
		Level:         "info",
		Format:        "console",
		Output:        logx.OutputStdout,
		ReplaceGoZero: false,
	})
	if err != nil {
		panic(err)
	}
	defer other.Close()

	other.Named("worker").Infow("独立 logger 的日志", logx.Field("job", "sync"))

	fmt.Printf("\n日志文件: %s\n", logFile)
}

// contextWithSpan 构造一个带有效 SpanContext 的 context，模拟真实链路。
func contextWithSpan() context.Context {
	traceID, _ := trace.TraceIDFromHex("4bf92f3577b34da6a3ce929d0e0e4736")
	spanID, _ := trace.SpanIDFromHex("00f067aa0ba902b7")

	sc := trace.NewSpanContext(trace.SpanContextConfig{
		TraceID:    traceID,
		SpanID:     spanID,
		TraceFlags: trace.FlagsSampled,
	})

	return trace.ContextWithSpanContext(context.Background(), sc)
}
