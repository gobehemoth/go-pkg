package gormx

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gobehemoth/go-pkg/logx"

	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// newFileLogger 构造一个写入临时文件的 logx logger，便于断言 SQL 日志内容。
func newFileLogger(t *testing.T, level string) (*logx.Logger, string) {
	t.Helper()

	path := filepath.Join(t.TempDir(), "sql.log")

	l, err := logx.New(logx.Config{
		Level:         level,
		Format:        "json",
		Output:        path,
		ReplaceGoZero: false,
	})
	if err != nil {
		t.Fatalf("构造 logger 失败: %v", err)
	}

	t.Cleanup(func() { _ = l.Close() })

	return l, path
}

// readLog 读取日志文件；文件不存在（没有任何日志输出）时返回空串。
func readLog(t *testing.T, path string) string {
	t.Helper()

	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return ""
		}

		t.Fatalf("读取日志失败: %v", err)
	}

	return string(data)
}

func TestSQLLogThroughLogx(t *testing.T) {
	lg, path := newFileLogger(t, "debug")

	db := newTestDB(t, Config{
		LogLevel:      "info",
		SlowThreshold: time.Second,
		Logger:        lg,
	})

	if err := db.AutoMigrate(&User{}); err != nil {
		t.Fatalf("AutoMigrate 失败: %v", err)
	}

	if err := db.Create(&User{Name: "logged", Age: 18}).Error; err != nil {
		t.Fatalf("Create 失败: %v", err)
	}

	if err := lg.Sync(); err != nil {
		t.Fatalf("Sync 失败: %v", err)
	}

	out := readLog(t, path)
	if !strings.Contains(out, "sql") {
		t.Errorf("SQL 日志未写入 logx: %s", out)
	}
	if !strings.Contains(out, "INSERT") && !strings.Contains(out, "insert") {
		t.Errorf("日志中缺少 INSERT 语句: %s", out)
	}
	if !strings.Contains(out, "elapsed_ms") {
		t.Errorf("日志缺少耗时字段: %s", out)
	}
}

func TestSlowSQLLogged(t *testing.T) {
	lg, path := newFileLogger(t, "debug")

	// 直接驱动日志适配器：begin 取过去时间，确保稳定命中慢 SQL 分支
	// （Windows 上 time.Since 粒度较粗，真实快查询的 elapsed 可能为 0）
	gl := &gormLogger{
		l:             lg,
		level:         logger.Warn,
		slowThreshold: 200 * time.Millisecond,
	}

	gl.Trace(context.Background(), time.Now().Add(-time.Second), func() (string, int64) {
		return "SELECT * FROM users", 3
	}, nil)

	if err := lg.Sync(); err != nil {
		t.Fatalf("Sync 失败: %v", err)
	}

	out := readLog(t, path)
	if !strings.Contains(out, "slow sql") {
		t.Errorf("慢 SQL 未输出: %s", out)
	}
	if !strings.Contains(out, "category") {
		t.Errorf("慢 SQL 未带分类: %s", out)
	}
}

func TestSlowSQLNotLoggedWhenFast(t *testing.T) {
	lg, path := newFileLogger(t, "debug")

	gl := &gormLogger{
		l:             lg,
		level:         logger.Warn,
		slowThreshold: time.Hour,
	}

	gl.Trace(context.Background(), time.Now(), func() (string, int64) {
		return "SELECT 1", 1
	}, nil)

	if err := lg.Sync(); err != nil {
		t.Fatalf("Sync 失败: %v", err)
	}

	if out := readLog(t, path); strings.Contains(out, "slow sql") {
		t.Errorf("未超阈值不应记为慢 SQL: %s", out)
	}
}

func TestSQLErrorLogged(t *testing.T) {
	lg, path := newFileLogger(t, "debug")

	gl := &gormLogger{l: lg, level: logger.Error}

	gl.Trace(context.Background(), time.Now(), func() (string, int64) {
		return "SELECT * FROM users", 0
	}, errors.New("boom"))

	if err := lg.Sync(); err != nil {
		t.Fatalf("Sync 失败: %v", err)
	}

	out := readLog(t, path)
	if !strings.Contains(out, "sql error") || !strings.Contains(out, "boom") {
		t.Errorf("SQL 错误未输出: %s", out)
	}
}

func TestSQLLogCarriesTrace(t *testing.T) {
	lg, path := newFileLogger(t, "debug")

	db := newTestDB(t, Config{
		LogLevel: "info",
		Logger:   lg,
		Trace:    true,
	})

	if err := db.AutoMigrate(&User{}); err != nil {
		t.Fatalf("AutoMigrate 失败: %v", err)
	}

	// 传入带 span 的 context，验证 SQL 日志携带 trace
	ctx := contextWithTestSpan(t)
	if err := db.WithContext(ctx).Create(&User{Name: "traced"}).Error; err != nil {
		t.Fatalf("Create 失败: %v", err)
	}

	if err := lg.Sync(); err != nil {
		t.Fatalf("Sync 失败: %v", err)
	}

	out := readLog(t, path)
	if !strings.Contains(out, "trace") {
		t.Errorf("SQL 日志未携带 trace 字段: %s", out)
	}
}

func TestRecordNotFoundNotLoggedAsError(t *testing.T) {
	lg, path := newFileLogger(t, "debug")

	gl := &gormLogger{
		l:                    lg,
		level:                logger.Error,
		ignoreRecordNotFound: true,
	}

	gl.Trace(context.Background(), time.Now(), func() (string, int64) {
		return "SELECT * FROM users WHERE id = 999", 0
	}, gorm.ErrRecordNotFound)

	if err := lg.Sync(); err != nil {
		t.Fatalf("Sync 失败: %v", err)
	}

	if out := readLog(t, path); strings.Contains(out, "sql error") {
		t.Errorf("IgnoreRecordNotFound=true 时不应记录错误: %s", out)
	}
}
