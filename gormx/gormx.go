package gormx

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/gobehemoth/go-pkg/logx"

	"gorm.io/driver/mysql"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
	"gorm.io/gorm/schema"

	// sqlite 驱动（纯 Go 实现，无需 cgo），便于本地开发与测试
	"github.com/glebarez/sqlite"
)

// DB 封装 gorm.DB，并提供与 go-zero sqlx 语义一致的辅助方法。
type DB struct {
	*gorm.DB

	cfg    Config
	sqlDB  *sql.DB
	logger *logx.Logger
}

// New 按配置建立数据库连接。
func New(cfg Config) (*DB, error) {
	c := cfg.withDefaults()
	if err := c.Validate(); err != nil {
		return nil, err
	}

	dialector, err := dialectorFor(c)
	if err != nil {
		return nil, err
	}

	lg := c.Logger
	if lg == nil {
		lg = logx.Default()
	}

	gormCfg := &gorm.Config{
		Logger:                                   newGormLogger(lg, c),
		SkipDefaultTransaction:                   c.SkipDefaultTransaction,
		PrepareStmt:                              c.PrepareStmt,
		DryRun:                                   c.DryRun,
		DisableForeignKeyConstraintWhenMigrating: c.DisableForeignKeyConstraintWhenMigrating,
		NamingStrategy: schema.NamingStrategy{
			SingularTable: false,
		},
	}

	gdb, err := gorm.Open(dialector, gormCfg)
	if err != nil {
		return nil, fmt.Errorf("gormx: open %s: %w", c.Provider, err)
	}

	sqlDB, err := gdb.DB()
	if err != nil {
		return nil, fmt.Errorf("gormx: get sql.DB: %w", err)
	}

	sqlDB.SetMaxOpenConns(c.MaxOpenConns)
	sqlDB.SetMaxIdleConns(c.MaxIdleConns)
	sqlDB.SetConnMaxLifetime(c.ConnMaxLifetime)
	sqlDB.SetConnMaxIdleTime(c.ConnMaxIdleTime)

	db := &DB{
		DB:     gdb,
		cfg:    c,
		sqlDB:  sqlDB,
		logger: lg,
	}

	if c.Trace {
		if err := db.registerTrace(); err != nil {
			return nil, err
		}
	}

	return db, nil
}

// MustNew 按配置建立数据库连接，失败时 panic。
func MustNew(cfg Config) *DB {
	db, err := New(cfg)
	if err != nil {
		panic(err)
	}

	return db
}

// dialectorFor 按提供者构造 gorm Dialector。
func dialectorFor(c Config) (gorm.Dialector, error) {
	dsn := c.BuildDSN()

	switch c.Provider {
	case ProviderMySQL:
		return mysql.Open(dsn), nil
	case ProviderPgsql:
		return postgres.Open(dsn), nil
	case ProviderSQLite:
		return sqlite.Open(dsn), nil
	default:
		return nil, fmt.Errorf("gormx: unsupported provider %q", c.Provider)
	}
}

// Config 返回生效的配置（含默认值）。
func (d *DB) Config() Config { return d.cfg }

// Logger 返回使用的日志器。
func (d *DB) Logger() *logx.Logger { return d.logger }

// SQLDB 返回底层 *sql.DB，与 go-zero sqlx.RawDB 用途一致。
// 注意：不要自行 Close，由 DB.Close 统一管理。
func (d *DB) SQLDB() *sql.DB { return d.sqlDB }

// RawDB 是 SQLDB 的别名，兼容 go-zero sqlx 的命名。
func (d *DB) RawDB() (*sql.DB, error) { return d.sqlDB, nil }

// Ping 检查连接可用性。
func (d *DB) Ping(ctx context.Context) error {
	if d.sqlDB == nil {
		return errors.New("gormx: sql.DB is nil")
	}

	return d.sqlDB.PingContext(ctx)
}

// Stats 返回连接池统计。
func (d *DB) Stats() sql.DBStats {
	if d.sqlDB == nil {
		return sql.DBStats{}
	}

	return d.sqlDB.Stats()
}

// Close 关闭底层连接池。
func (d *DB) Close() error {
	if d.sqlDB == nil {
		return nil
	}

	return d.sqlDB.Close()
}

// WithContext 返回绑定 context 的 *gorm.DB（与 gorm 原生一致）。
func (d *DB) WithContext(ctx context.Context) *gorm.DB {
	return d.DB.WithContext(ctx)
}

// Transact 在事务中执行 fn，出错回滚，成功提交。
//
// 与 go-zero sqlx.TransactCtx 语义一致；fn 返回 error 或发生 panic 都会回滚。
func (d *DB) Transact(ctx context.Context, fn func(tx *gorm.DB) error) (err error) {
	return d.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		return fn(tx)
	})
}

// TransactCtx 是 Transact 的别名，兼容 go-zero sqlx 的命名。
func (d *DB) TransactCtx(ctx context.Context, fn func(ctx context.Context, tx *gorm.DB) error) error {
	return d.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		return fn(ctx, tx.WithContext(ctx))
	})
}

// Session 返回 gorm Session，等价于 d.DB.Session。
func (d *DB) Session(cfg *gorm.Session) *gorm.DB { return d.DB.Session(cfg) }

// AutoMigrate 自动迁移表结构。
func (d *DB) AutoMigrate(dst ...any) error { return d.DB.AutoMigrate(dst...) }

// ---------------------------------------------------------------- 慢日志 / SQL 日志

// parseLogLevel 解析 SQL 日志级别。
func parseLogLevel(level string) (logger.LogLevel, error) {
	switch level {
	case "silent", "none", "off":
		return logger.Silent, nil
	case "error":
		return logger.Error, nil
	case "warn", "warning":
		return logger.Warn, nil
	case "info", "debug":
		return logger.Info, nil
	default:
		return logger.Warn, fmt.Errorf("gormx: unsupported log_level %q (want silent / error / warn / info)", level)
	}
}

// gormLogger 把 gorm 的日志接口桥接到 go-pkg/logx。
type gormLogger struct {
	l                    *logx.Logger
	level                logger.LogLevel
	slowThreshold        time.Duration
	ignoreRecordNotFound bool
	parameterizedQueries bool
}

// newGormLogger 构造 gorm 日志适配器。
func newGormLogger(l *logx.Logger, c Config) logger.Interface {
	lvl, err := parseLogLevel(c.LogLevel)
	if err != nil {
		lvl = logger.Warn
	}

	return &gormLogger{
		l:                    l,
		level:                lvl,
		slowThreshold:        c.SlowThreshold,
		ignoreRecordNotFound: c.IgnoreRecordNotFound,
		parameterizedQueries: c.ParameterizedQueries,
	}
}

// LogMode 返回指定级别的新日志器。
func (g *gormLogger) LogMode(level logger.LogLevel) logger.Interface {
	cp := *g
	cp.level = level

	return &cp
}

func (g *gormLogger) Info(ctx context.Context, msg string, data ...any) {
	if g.level < logger.Info {
		return
	}

	g.l.WithContext(ctx).Infow(fmt.Sprintf(msg, data...))
}

func (g *gormLogger) Warn(ctx context.Context, msg string, data ...any) {
	if g.level < logger.Warn {
		return
	}

	g.l.WithContext(ctx).Warnw(fmt.Sprintf(msg, data...))
}

func (g *gormLogger) Error(ctx context.Context, msg string, data ...any) {
	if g.level < logger.Error {
		return
	}

	g.l.WithContext(ctx).Errorw(fmt.Sprintf(msg, data...))
}

// ParamsFilter 实现 gorm 的参数过滤接口。
//
// ParameterizedQueries 为 true 时返回不带参数值的 SQL（保留占位符），
// 避免日志中出现手机号、密码等敏感参数。
func (g *gormLogger) ParamsFilter(_ context.Context, sql string, params ...any) (string, []any) {
	if g.parameterizedQueries {
		return sql, nil
	}

	return sql, params
}

// Trace 记录一条 SQL 执行情况：慢 SQL、错误 SQL、按级别的普通 SQL。
func (g *gormLogger) Trace(ctx context.Context, begin time.Time, fc func() (string, int64), err error) {
	if g.level <= logger.Silent {
		return
	}

	elapsed := time.Since(begin)
	sqlText, rows := fc()

	fields := []logx.LogField{
		logx.Field("sql", sqlText),
		logx.Field("rows", rows),
		logx.Field("elapsed_ms", float64(elapsed)/float64(time.Millisecond)),
	}

	switch {
	case err != nil && !(g.ignoreRecordNotFound && errors.Is(err, gorm.ErrRecordNotFound)):
		if g.level >= logger.Error {
			g.l.WithContext(ctx).Errorw("sql error", append(fields, logx.Err(err))...)
		}

	case g.slowThreshold > 0 && elapsed > g.slowThreshold:
		if g.level >= logger.Warn {
			g.l.WithContext(ctx).Sloww("slow sql", fields...)
		}

	default:
		if g.level >= logger.Info {
			g.l.WithContext(ctx).Infow("sql", fields...)
		}
	}
}
