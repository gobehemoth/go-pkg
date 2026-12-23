package gormx

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gobehemoth/go-pkg/logx"

	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// User 是测试用模型。
type User struct {
	ID   uint `gorm:"primaryKey"`
	Name string
	Age  int
}

// newTestDB 构造一个基于 sqlite 内存库的 DB。
func newTestDB(t *testing.T, cfg Config) *DB {
	t.Helper()

	if cfg.Provider == "" {
		cfg.Provider = ProviderSQLite
	}
	if cfg.Name == "" {
		cfg.Name = "file::memory:?cache=shared"
	}
	cfg.Trace = false // 测试默认关闭 trace，单独用例再开启

	db, err := New(cfg)
	if err != nil {
		t.Fatalf("New 失败: %v", err)
	}

	t.Cleanup(func() { _ = db.Close() })

	return db
}

func TestConfigDefaults(t *testing.T) {
	c := Config{}.withDefaults()

	if c.Provider != ProviderMySQL {
		t.Errorf("Provider 默认值 = %q, want mysql", c.Provider)
	}
	if c.Host != "127.0.0.1" {
		t.Errorf("Host 默认值 = %q", c.Host)
	}
	if c.Port != 3306 {
		t.Errorf("mysql 默认端口 = %d, want 3306", c.Port)
	}
	if c.Charset != "utf8mb4" {
		t.Errorf("Charset 默认值 = %q", c.Charset)
	}
	if c.MaxOpenConns != 64 || c.MaxIdleConns != 16 {
		t.Errorf("连接池默认值 = %d/%d, want 64/16", c.MaxOpenConns, c.MaxIdleConns)
	}
	if c.ConnMaxLifetime != time.Hour || c.ConnMaxIdleTime != 10*time.Minute {
		t.Errorf("连接生命周期默认值不对: %v / %v", c.ConnMaxLifetime, c.ConnMaxIdleTime)
	}
	if c.SlowThreshold != 200*time.Millisecond {
		t.Errorf("慢日志阈值默认值 = %v", c.SlowThreshold)
	}
	if c.LogLevel != "warn" {
		t.Errorf("LogLevel 默认值 = %q", c.LogLevel)
	}
}

func TestConfigProviderNormalize(t *testing.T) {
	tests := map[string]string{
		"mysql":      ProviderMySQL,
		"MySQL":      ProviderMySQL,
		"pgsql":      ProviderPgsql,
		"postgres":   ProviderPgsql,
		"postgresql": ProviderPgsql,
		"pg":         ProviderPgsql,
		"sqlite":     ProviderSQLite,
		"sqlite3":    ProviderSQLite,
	}

	for in, want := range tests {
		if got := normalizeProvider(in); got != want {
			t.Errorf("normalizeProvider(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestDefaultPort(t *testing.T) {
	if got := defaultPort(ProviderMySQL); got != 3306 {
		t.Errorf("mysql 端口 = %d, want 3306", got)
	}
	if got := defaultPort(ProviderPgsql); got != 5432 {
		t.Errorf("pgsql 端口 = %d, want 5432", got)
	}
	if got := defaultPort(ProviderSQLite); got != 0 {
		t.Errorf("sqlite 端口 = %d, want 0", got)
	}
}

func TestConfigValidate(t *testing.T) {
	tests := []struct {
		name    string
		cfg     Config
		wantErr bool
	}{
		{"mysql 缺库名", Config{Provider: ProviderMySQL}, true},
		{"mysql 完整", Config{Provider: ProviderMySQL, Name: "hajd"}, false},
		{"有 DSN 可不填库名", Config{Provider: ProviderMySQL, DSN: "user:pass@tcp(h:3306)/db"}, false},
		{"不支持的提供者", Config{Provider: "oracle", Name: "x"}, true},
		{"非法日志级别", Config{Provider: ProviderMySQL, Name: "x", LogLevel: "verbose"}, true},
		{"负连接数", Config{Provider: ProviderMySQL, Name: "x", MaxOpenConns: -1}, true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := tt.cfg.Validate()
			if (err != nil) != tt.wantErr {
				t.Errorf("Validate() err = %v, wantErr = %v", err, tt.wantErr)
			}
		})
	}
}

func TestBuildDSNMySQL(t *testing.T) {
	cfg := Config{
		Provider: ProviderMySQL,
		Name:     "hajd",
		Host:     "127.0.0.1",
		Port:     3306,
		Username: "root",
		Password: "123456",
	}

	dsn := cfg.BuildDSN()

	for _, want := range []string{"root:123456@tcp(127.0.0.1:3306)/hajd", "charset=utf8mb4", "parseTime=true", "loc=Local"} {
		if !strings.Contains(dsn, want) {
			t.Errorf("mysql DSN 缺少 %q: %s", want, dsn)
		}
	}
}

func TestBuildDSNMySQLWithParams(t *testing.T) {
	cfg := Config{
		Provider: ProviderMySQL,
		Name:     "hajd",
		Username: "root",
		Params:   map[string]string{"timeout": "10s"},
		TimeZone: "Asia/Shanghai",
	}

	dsn := cfg.BuildDSN()
	if !strings.Contains(dsn, "timeout=10s") {
		t.Errorf("自定义参数未生效: %s", dsn)
	}
	if !strings.Contains(dsn, "time_zone=%27Asia%2FShanghai%27") {
		t.Errorf("时区参数未生效: %s", dsn)
	}
}

func TestBuildDSNPgsql(t *testing.T) {
	cfg := Config{
		Provider: ProviderPgsql,
		Name:     "hajd",
		Host:     "127.0.0.1",
		Port:     5432,
		Username: "root",
		Password: "123456",
	}

	dsn := cfg.BuildDSN()

	for _, want := range []string{"host=127.0.0.1", "port=5432", "dbname=hajd", "user=root", "password=123456", "sslmode=disable"} {
		if !strings.Contains(dsn, want) {
			t.Errorf("pgsql DSN 缺少 %q: %s", want, dsn)
		}
	}
}

func TestBuildDSNDirect(t *testing.T) {
	cfg := Config{Provider: ProviderMySQL, DSN: "custom-dsn"}

	if got := cfg.BuildDSN(); got != "custom-dsn" {
		t.Errorf("直接指定 DSN 时应原样返回，实际 %q", got)
	}
}

func TestBuildDSNSQLite(t *testing.T) {
	cfg := Config{Provider: ProviderSQLite, Name: "./data/app.db"}

	if got := cfg.BuildDSN(); got != "./data/app.db" {
		t.Errorf("sqlite DSN = %q, want ./data/app.db", got)
	}
}

func TestParseLogLevel(t *testing.T) {
	tests := map[string]logger.LogLevel{
		"silent": logger.Silent,
		"error":  logger.Error,
		"warn":   logger.Warn,
		"info":   logger.Info,
	}

	for in, want := range tests {
		got, err := parseLogLevel(in)
		if err != nil {
			t.Fatalf("parseLogLevel(%q) 报错: %v", in, err)
		}
		if got != want {
			t.Errorf("parseLogLevel(%q) = %v, want %v", in, got, want)
		}
	}

	if _, err := parseLogLevel("nope"); err == nil {
		t.Error("非法日志级别应当报错")
	}
}

func TestNewAndPing(t *testing.T) {
	db := newTestDB(t, Config{})

	if err := db.Ping(context.Background()); err != nil {
		t.Fatalf("Ping 失败: %v", err)
	}

	if db.SQLDB() == nil {
		t.Error("SQLDB 不应为 nil")
	}

	raw, err := db.RawDB()
	if err != nil || raw == nil {
		t.Errorf("RawDB 异常: %v", err)
	}

	if stats := db.Stats(); stats.MaxOpenConnections != 64 {
		t.Errorf("连接池未生效: MaxOpenConnections = %d", stats.MaxOpenConnections)
	}
}

func TestNewUnsupportedProvider(t *testing.T) {
	if _, err := New(Config{Provider: "oracle", Name: "x"}); err == nil {
		t.Error("不支持的提供者应当报错")
	}
}

func TestMustNewPanics(t *testing.T) {
	defer func() {
		if r := recover(); r == nil {
			t.Error("MustNew 非法配置应当 panic")
		}
	}()

	MustNew(Config{Provider: "oracle", Name: "x"})
}

func TestCRUD(t *testing.T) {
	db := newTestDB(t, Config{})

	if err := db.AutoMigrate(&User{}); err != nil {
		t.Fatalf("AutoMigrate 失败: %v", err)
	}

	user := User{Name: "alice", Age: 20}
	if err := db.Create(&user).Error; err != nil {
		t.Fatalf("Create 失败: %v", err)
	}
	if user.ID == 0 {
		t.Error("创建后应回填主键")
	}

	var got User
	if err := db.First(&got, user.ID).Error; err != nil {
		t.Fatalf("First 失败: %v", err)
	}
	if got.Name != "alice" || got.Age != 20 {
		t.Errorf("查询结果不对: %+v", got)
	}

	if err := db.Model(&got).Update("age", 30).Error; err != nil {
		t.Fatalf("Update 失败: %v", err)
	}

	var updated User
	if err := db.First(&updated, user.ID).Error; err != nil {
		t.Fatalf("再次查询失败: %v", err)
	}
	if updated.Age != 30 {
		t.Errorf("更新未生效: %+v", updated)
	}

	if err := db.Delete(&updated).Error; err != nil {
		t.Fatalf("Delete 失败: %v", err)
	}

	var count int64
	if err := db.Model(&User{}).Count(&count).Error; err != nil {
		t.Fatalf("Count 失败: %v", err)
	}
	if count != 0 {
		t.Errorf("删除后剩余 %d 条", count)
	}
}

func TestRecordNotFound(t *testing.T) {
	db := newTestDB(t, Config{})

	if err := db.AutoMigrate(&User{}); err != nil {
		t.Fatalf("AutoMigrate 失败: %v", err)
	}

	var u User
	err := db.First(&u, 999).Error
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Errorf("应当返回 ErrRecordNotFound，实际 %v", err)
	}
}

func TestTransactCommit(t *testing.T) {
	db := newTestDB(t, Config{})
	if err := db.AutoMigrate(&User{}); err != nil {
		t.Fatalf("AutoMigrate 失败: %v", err)
	}

	err := db.Transact(context.Background(), func(tx *gorm.DB) error {
		return tx.Create(&User{Name: "bob", Age: 25}).Error
	})
	if err != nil {
		t.Fatalf("Transact 失败: %v", err)
	}

	var count int64
	if err := db.Model(&User{}).Count(&count).Error; err != nil {
		t.Fatalf("Count 失败: %v", err)
	}
	if count != 1 {
		t.Errorf("事务提交后应有 1 条，实际 %d", count)
	}
}

func TestTransactRollback(t *testing.T) {
	db := newTestDB(t, Config{})
	if err := db.AutoMigrate(&User{}); err != nil {
		t.Fatalf("AutoMigrate 失败: %v", err)
	}

	wantErr := errors.New("boom")
	err := db.Transact(context.Background(), func(tx *gorm.DB) error {
		if err := tx.Create(&User{Name: "carol"}).Error; err != nil {
			return err
		}

		return wantErr
	})
	if !errors.Is(err, wantErr) {
		t.Fatalf("Transact 应返回 fn 的错误，实际 %v", err)
	}

	var count int64
	if err := db.Model(&User{}).Count(&count).Error; err != nil {
		t.Fatalf("Count 失败: %v", err)
	}
	if count != 0 {
		t.Errorf("事务回滚后应无数据，实际 %d 条", count)
	}
}

func TestTransactCtx(t *testing.T) {
	db := newTestDB(t, Config{})
	if err := db.AutoMigrate(&User{}); err != nil {
		t.Fatalf("AutoMigrate 失败: %v", err)
	}

	ctx := context.Background()
	err := db.TransactCtx(ctx, func(c context.Context, tx *gorm.DB) error {
		if c != ctx {
			t.Error("TransactCtx 应透传 context")
		}

		return tx.Create(&User{Name: "dave"}).Error
	})
	if err != nil {
		t.Fatalf("TransactCtx 失败: %v", err)
	}
}

func TestWithContext(t *testing.T) {
	db := newTestDB(t, Config{})

	tx := db.WithContext(context.Background())
	if tx == nil {
		t.Fatal("WithContext 不应返回 nil")
	}
	if tx.Statement.Context == nil {
		t.Error("WithContext 后 Statement.Context 不应为 nil")
	}
}

func TestSessionAndConfig(t *testing.T) {
	db := newTestDB(t, Config{Provider: ProviderSQLite})

	if db.Session(&gorm.Session{DryRun: true}) == nil {
		t.Error("Session 不应返回 nil")
	}

	if db.Config().Provider != ProviderSQLite {
		t.Errorf("Config().Provider = %q", db.Config().Provider)
	}

	if db.Logger() == nil {
		t.Error("Logger 不应为 nil")
	}
}

func TestSQLiteFileDB(t *testing.T) {
	path := filepath.Join(t.TempDir(), "app.db")

	db, err := New(Config{Provider: ProviderSQLite, Name: path, Trace: false})
	if err != nil {
		t.Fatalf("New 失败: %v", err)
	}
	defer db.Close()

	if err := db.AutoMigrate(&User{}); err != nil {
		t.Fatalf("AutoMigrate 失败: %v", err)
	}
	if err := db.Create(&User{Name: "file"}).Error; err != nil {
		t.Fatalf("Create 失败: %v", err)
	}
}

func TestGormLoggerLogMode(t *testing.T) {
	lg := newGormLogger(logx.Default(), Config{}.withDefaults())

	if lg.LogMode(logger.Silent) == nil {
		t.Error("LogMode 不应返回 nil")
	}
}

func TestGormLoggerSilent(t *testing.T) {
	called := false
	gl := &gormLogger{l: logx.Default(), level: logger.Silent}

	// silent 级别应直接返回，连 fc 都不应被调用
	gl.Trace(context.Background(), time.Now(), func() (string, int64) {
		called = true

		return "SELECT 1", 1
	}, nil)

	if called {
		t.Error("silent 级别不应取 SQL")
	}
}

func TestParamsFilter(t *testing.T) {
	gl := &gormLogger{parameterizedQueries: true}

	sql, params := gl.ParamsFilter(context.Background(), "SELECT * FROM users WHERE id = ?", 1)
	if sql != "SELECT * FROM users WHERE id = ?" || params != nil {
		t.Errorf("参数化查询应去掉参数: %q %v", sql, params)
	}

	gl2 := &gormLogger{}
	sql, params = gl2.ParamsFilter(context.Background(), "SELECT ?", 1)
	if len(params) != 1 {
		t.Errorf("非参数化查询应保留参数: %v", params)
	}
}

func TestTraceEnabled(t *testing.T) {
	db, err := New(Config{
		Provider: ProviderSQLite,
		Name:     "file::memory:?cache=shared&trace=1",
		Trace:    true,
	})
	if err != nil {
		t.Fatalf("New 失败: %v", err)
	}
	defer db.Close()

	if err := db.AutoMigrate(&User{}); err != nil {
		t.Fatalf("AutoMigrate 失败: %v", err)
	}

	// 开启 trace 后 CRUD 应正常执行（回调不应破坏流程）
	if err := db.WithContext(context.Background()).Create(&User{Name: "traced"}).Error; err != nil {
		t.Fatalf("开启 trace 后 Create 失败: %v", err)
	}

	var count int64
	if err := db.Model(&User{}).Count(&count).Error; err != nil {
		t.Fatalf("Count 失败: %v", err)
	}
	if count != 1 {
		t.Errorf("应有 1 条数据，实际 %d", count)
	}
}
