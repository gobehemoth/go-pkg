// Package gormx 基于 gorm 的数据库组件，用于替换 go-zero 原生 sqlx。
//
// 设计目标：用法与 go-zero sqlx 相似（连接配置、事务、连接池、慢日志、链路追踪），
// 底层换成 gorm，并支持多种数据库提供者。
//
// 1. 初始化（配置项驱动）：
//
//	db, err := gormx.New(gormx.Config{
//	    Provider: gormx.ProviderMySQL,   // mysql / pgsql / sqlite
//	    Name:     "hajd",
//	    Host:     "127.0.0.1",
//	    Port:     3306,
//	    Username: "root",
//	    Password: "123456",
//	})
//
// 2. 使用（与 gorm 原生一致）：
//
//	var user User
//	err := db.WithContext(ctx).First(&user, 1).Error
//
// 3. 事务（与 go-zero sqlx.TransactCtx 语义一致）：
//
//		err := db.Transact(ctx, func(tx *gorm.DB) error {
//		    return tx.Create(&user).Error
//		})
//
//	 4. 链路追踪：每条 SQL 自动创建 OpenTelemetry span，并写入日志的 trace / span 字段，
//	    与 go-zero trace agent 天然兼容。
//
// 5. 慢日志：超过 SlowThreshold 的 SQL 以 slow 分类输出。
package gormx

import (
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/gobehemoth/go-pkg/logx"
)

// 数据库提供者。
const (
	ProviderMySQL    = "mysql"
	ProviderPgsql    = "pgsql"
	ProviderPostgres = "postgres" // pgsql 的别名
	ProviderSQLite   = "sqlite"
)

// Config 是数据库初始化配置。
//
// json tag 兼容 go-zero 的 conf 加载（支持 optional / default）；
// yaml tag 便于直接用 yaml.v2 / yaml.v3 反序列化。
type Config struct {
	// Provider 数据库提供者：mysql / pgsql（postgres）/ sqlite。
	Provider string `json:"provider,default=mysql" yaml:"provider"`

	// Name 数据库名；sqlite 时为文件路径。
	Name string `json:"name" yaml:"name"`

	// Host 数据库地址。
	Host string `json:"host,default=127.0.0.1" yaml:"host"`

	// Port 数据库端口；0 时按提供者取默认端口（mysql 3306 / pgsql 5432）。
	Port int `json:"port,optional" yaml:"port"`

	// Username 用户名。
	Username string `json:"username,optional" yaml:"username"`

	// Password 密码。
	Password string `json:"password,optional" yaml:"password"`

	// DSN 直接指定完整 DSN；非空时忽略上面各项（除 Provider 外）。
	DSN string `json:"dsn,optional" yaml:"dsn"`

	// Params 追加到 DSN 的额外连接参数。
	Params map[string]string `json:"params,optional" yaml:"params"`

	// Charset 字符集（mysql 有效）。
	Charset string `json:"charset,default=utf8mb4" yaml:"charset"`

	// SSLMode SSL 模式（pgsql 有效）。
	SSLMode string `json:"ssl_mode,default=disable" yaml:"ssl_mode"`

	// TimeZone 时区。
	TimeZone string `json:"time_zone,optional" yaml:"time_zone"`

	// MaxOpenConns 最大打开连接数，0 表示不限制。
	MaxOpenConns int `json:"max_open_conns,default=64" yaml:"max_open_conns"`

	// MaxIdleConns 最大空闲连接数。
	MaxIdleConns int `json:"max_idle_conns,default=16" yaml:"max_idle_conns"`

	// ConnMaxLifetime 连接最大存活时间。
	ConnMaxLifetime time.Duration `json:"conn_max_lifetime,default=1h" yaml:"conn_max_lifetime"`

	// ConnMaxIdleTime 连接最大空闲时间。
	ConnMaxIdleTime time.Duration `json:"conn_max_idle_time,default=10m" yaml:"conn_max_idle_time"`

	// LogLevel SQL 日志级别：silent / error / warn / info。
	LogLevel string `json:"log_level,default=warn" yaml:"log_level"`

	// SlowThreshold 慢 SQL 阈值，超过则以 slow 分类输出。
	SlowThreshold time.Duration `json:"slow_threshold,default=200ms" yaml:"slow_threshold"`

	// IgnoreRecordNotFound 为 true 时不把 gorm.ErrRecordNotFound 当错误输出。
	IgnoreRecordNotFound bool `json:"ignore_record_not_found,default=true" yaml:"ignore_record_not_found"`

	// ParameterizedQueries 为 true 时日志中 SQL 不带参数值（生产环境建议开启）。
	ParameterizedQueries bool `json:"parameterized_queries,optional" yaml:"parameterized_queries"`

	// SkipDefaultTransaction 为 true 时单条写操作不再包一层事务。
	SkipDefaultTransaction bool `json:"skip_default_transaction,optional" yaml:"skip_default_transaction"`

	// PrepareStmt 为 true 时启用预编译语句缓存。
	PrepareStmt bool `json:"prepare_stmt,optional" yaml:"prepare_stmt"`

	// DisableForeignKeyConstraintWhenMigrating 迁移时不创建外键约束。
	DisableForeignKeyConstraintWhenMigrating bool `json:"disable_foreign_key_constraint_when_migrating,optional" yaml:"disable_foreign_key_constraint_when_migrating"`

	// DryRun 为 true 时只生成 SQL 不执行（调试用）。
	DryRun bool `json:"dry_run,optional" yaml:"dry_run"`

	// Trace 为 true 时为每条 SQL 创建 OpenTelemetry span（默认开启）。
	Trace bool `json:"trace,default=true" yaml:"trace"`

	// Logger 自定义日志器；为空时使用 logx 默认 logger。
	Logger *logx.Logger `json:"-" yaml:"-"`
}

// withDefaults 补齐零值字段。
func (c Config) withDefaults() Config {
	if strings.TrimSpace(c.Provider) == "" {
		c.Provider = ProviderMySQL
	}
	c.Provider = normalizeProvider(c.Provider)

	if strings.TrimSpace(c.Host) == "" {
		c.Host = "127.0.0.1"
	}
	if c.Port == 0 {
		c.Port = defaultPort(c.Provider)
	}
	if strings.TrimSpace(c.Charset) == "" {
		c.Charset = "utf8mb4"
	}
	if strings.TrimSpace(c.SSLMode) == "" {
		c.SSLMode = "disable"
	}
	if strings.TrimSpace(c.LogLevel) == "" {
		c.LogLevel = "warn"
	}
	if c.MaxOpenConns == 0 {
		c.MaxOpenConns = 64
	}
	if c.MaxIdleConns == 0 {
		c.MaxIdleConns = 16
	}
	if c.ConnMaxLifetime == 0 {
		c.ConnMaxLifetime = time.Hour
	}
	if c.ConnMaxIdleTime == 0 {
		c.ConnMaxIdleTime = 10 * time.Minute
	}
	if c.SlowThreshold == 0 {
		c.SlowThreshold = 200 * time.Millisecond
	}

	return c
}

// normalizeProvider 归一化提供者名称。
func normalizeProvider(p string) string {
	switch strings.ToLower(strings.TrimSpace(p)) {
	case ProviderMySQL:
		return ProviderMySQL
	case ProviderPgsql, ProviderPostgres, "postgresql", "pg":
		return ProviderPgsql
	case ProviderSQLite, "sqlite3":
		return ProviderSQLite
	default:
		return strings.ToLower(strings.TrimSpace(p))
	}
}

// defaultPort 返回提供者默认端口。
func defaultPort(provider string) int {
	switch provider {
	case ProviderPgsql:
		return 5432
	case ProviderMySQL:
		return 3306
	default:
		return 0
	}
}

// Validate 校验配置合法性。
func (c Config) Validate() error {
	cfg := c.withDefaults()

	switch cfg.Provider {
	case ProviderMySQL, ProviderPgsql, ProviderSQLite:
	default:
		return fmt.Errorf("gormx: unsupported provider %q (want mysql / pgsql / sqlite)", c.Provider)
	}

	if cfg.DSN == "" && strings.TrimSpace(cfg.Name) == "" {
		return fmt.Errorf("gormx: name (database name) is required when dsn is empty")
	}

	if cfg.MaxIdleConns < 0 || cfg.MaxOpenConns < 0 {
		return fmt.Errorf("gormx: max_open_conns / max_idle_conns must be >= 0")
	}

	if _, err := parseLogLevel(cfg.LogLevel); err != nil {
		return err
	}

	return nil
}

// BuildDSN 按提供者生成连接串。DSN 字段非空时直接返回。
func (c Config) BuildDSN() string {
	cfg := c.withDefaults()
	if cfg.DSN != "" {
		return cfg.DSN
	}

	switch cfg.Provider {
	case ProviderMySQL:
		return cfg.mysqlDSN()
	case ProviderPgsql:
		return cfg.pgsqlDSN()
	case ProviderSQLite:
		return cfg.Name
	default:
		return cfg.DSN
	}
}

// mysqlDSN 生成 go-sql-driver/mysql 风格的 DSN。
//
//	user:pass@tcp(host:port)/dbname?charset=utf8mb4&parseTime=true&loc=Local
func (c Config) mysqlDSN() string {
	var b strings.Builder

	if c.Username != "" {
		b.WriteString(c.Username)
		if c.Password != "" {
			b.WriteString(":")
			b.WriteString(c.Password)
		}
		b.WriteString("@")
	}

	b.WriteString(fmt.Sprintf("tcp(%s:%d)/%s", c.Host, c.Port, c.Name))

	params := url.Values{}
	params.Set("charset", c.Charset)
	params.Set("parseTime", "true")
	params.Set("loc", "Local")

	if c.TimeZone != "" {
		params.Set("time_zone", quoteMySQLTimeZone(c.TimeZone))
	}

	for k, v := range c.Params {
		params.Set(k, v)
	}

	b.WriteString("?")
	b.WriteString(params.Encode())

	return b.String()
}

// quoteMySQLTimeZone 处理 mysql time_zone 参数需要引号的情况。
func quoteMySQLTimeZone(tz string) string {
	if strings.HasPrefix(tz, "'") {
		return tz
	}

	return "'" + tz + "'"
}

// pgsqlDSN 生成 pgx 风格的 DSN。
//
//	host=127.0.0.1 port=5432 user=root password=123 dbname=hajd sslmode=disable
func (c Config) pgsqlDSN() string {
	parts := []string{
		fmt.Sprintf("host=%s", c.Host),
		fmt.Sprintf("port=%d", c.Port),
		fmt.Sprintf("dbname=%s", c.Name),
		fmt.Sprintf("sslmode=%s", c.SSLMode),
	}

	if c.Username != "" {
		parts = append(parts, fmt.Sprintf("user=%s", c.Username))
	}
	if c.Password != "" {
		parts = append(parts, fmt.Sprintf("password=%s", c.Password))
	}
	if c.TimeZone != "" {
		parts = append(parts, fmt.Sprintf("TimeZone=%s", c.TimeZone))
	}

	for k, v := range c.Params {
		parts = append(parts, fmt.Sprintf("%s=%s", k, v))
	}

	return strings.Join(parts, " ")
}
