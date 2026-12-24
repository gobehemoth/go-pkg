package logx

import (
	"fmt"
	"runtime"
	"strings"
)

// alwaysSkipCallerPackages 是解析 caller 时**始终**跳过的包路径前缀。
//
// logx 自身的栈帧（buildFields / log / 各级别方法 / go-zero 桥接写入器）与 zap、runtime
// 永远不该出现在 caller 里，因此不随配置变化。
//
// 注意前缀末尾带 `.` 或 `/`，只匹配 logx 包本身，不会误伤同模块的 logx_test 等。
var alwaysSkipCallerPackages = []string{
	"github.com/gobehemoth/go-pkg/logx.",
	"go.uber.org/zap.",
	"go.uber.org/zap/",
	"runtime.",
}

// defaultCallerSkipPackages 是解析 caller 时默认跳过的**封装层**包路径前缀。
//
// 目标是让 caller 指向「真正的业务调用点」，而不是组件库 / 框架日志层内部：
//   - go-pkg 下的其它组件（response、gormx 等）
//   - go-zero 的日志层 core/logx、core/logc
//     （注意只跳过日志层：框架自身产生的日志，如 stat/usage.go、
//     rest/handler/loghandler.go，仍会正确显示框架文件位置）
//   - gorm 及其回调链、数据库驱动
//
// 业务自己的封装层（如自研的 logger 助手）可通过 Config.CallerSkipPackages 追加。
var defaultCallerSkipPackages = []string{
	"github.com/gobehemoth/go-pkg/",
	"github.com/zeromicro/go-zero/core/logx.",
	"github.com/zeromicro/go-zero/core/logc.",
	"gorm.io/",
	"github.com/glebarez/",
	"database/sql.",
}

// maxCallerDepth 是向上查找业务调用点的最大栈深度。
const maxCallerDepth = 64

// resolveCaller 返回第一个不属于「日志 / 封装层」的调用位置，格式为 pkg/file.go:line。
//
// 相比固定 skip 层数（go-zero 原生的 callerDepth=4、zap 的 AddCallerSkip），
// 按包路径过滤能适应任意封装深度：go-pkg/response 打的日志、gorm 回调链里的
// SQL 日志、业务自己再包一层的日志助手，caller 都会落在业务代码上。
//
// 找不到业务栈帧时返回空字符串，调用方应保留已有的 caller 字段作为兜底。
func resolveCaller(extraSkip int, extraPkgs []string) string {
	pcs := make([]uintptr, maxCallerDepth)
	// skip=0 是 runtime.Callers 自身，1 是 resolveCaller，2 是调用 resolveCaller 的函数。
	n := runtime.Callers(2+extraSkip, pcs)
	if n == 0 {
		return ""
	}

	frames := runtime.CallersFrames(pcs[:n])
	for {
		fr, more := frames.Next()
		if fr.Function != "" && !shouldSkipCallerFrame(fr.Function, extraPkgs) {
			return prettyCaller(fr.File, fr.Line)
		}
		if !more {
			break
		}
	}

	return ""
}

// shouldSkipCallerFrame 判断栈帧是否属于日志 / 封装层。
func shouldSkipCallerFrame(fn string, extraPkgs []string) bool {
	for _, p := range alwaysSkipCallerPackages {
		if strings.HasPrefix(fn, p) {
			return true
		}
	}

	for _, p := range defaultCallerSkipPackages {
		if strings.HasPrefix(fn, p) {
			return true
		}
	}

	for _, p := range extraPkgs {
		if p != "" && strings.HasPrefix(fn, p) {
			return true
		}
	}

	return false
}

// prettyCaller 取路径最后两级，与 go-zero 原生 caller 格式保持一致。
func prettyCaller(file string, line int) string {
	idx := strings.LastIndexByte(file, '/')
	if idx < 0 {
		return fmt.Sprintf("%s:%d", file, line)
	}

	idx = strings.LastIndexByte(file[:idx], '/')
	if idx < 0 {
		return fmt.Sprintf("%s:%d", file, line)
	}

	return fmt.Sprintf("%s:%d", file[idx+1:], line)
}
