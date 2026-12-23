// Command gormx 演示 go-pkg/gormx 的用法：配置初始化、CRUD、事务、慢日志与链路追踪。
//
// 运行：go run ./examples/gormx
//
// 示例用 sqlite 内存库，便于直接跑通；生产环境把 Provider 换成 mysql / pgsql 即可。
package main

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/gobehemoth/go-pkg/gormx"
	"github.com/gobehemoth/go-pkg/logx"

	"gorm.io/gorm"
)

// User 是示例模型。
type User struct {
	ID   uint `gorm:"primaryKey"`
	Name string
	Age  int
}

func main() {
	// 1. 配置初始化（对应 yaml 中的 database: 段）
	//
	//	database:
	//	  provider: mysql        # 可选值：mysql / pgsql
	//	  name: hajd
	//	  host: 127.0.0.1
	//	  port: 3306
	//	  username: root
	//	  password: "123456"
	//
	// 这里用 sqlite 内存库演示，换成 mysql / pgsql 只需改 Provider 与连接信息。
	db, err := gormx.New(gormx.Config{
		Provider:      gormx.ProviderSQLite,
		Name:          "file::memory:?cache=shared",
		LogLevel:      "info",
		SlowThreshold: 200 * time.Millisecond,
	})
	if err != nil {
		panic(err)
	}
	defer db.Close()

	ctx := context.Background()

	if err := db.Ping(ctx); err != nil {
		panic(err)
	}
	fmt.Println("== 1. 连接成功 ==")
	fmt.Printf("  provider=%s 连接池上限=%d\n", db.Config().Provider, db.Stats().MaxOpenConnections)

	if err := db.AutoMigrate(&User{}); err != nil {
		panic(err)
	}

	fmt.Println("\n== 2. CRUD ==")
	user := User{Name: "alice", Age: 20}
	if err := db.WithContext(ctx).Create(&user).Error; err != nil {
		panic(err)
	}
	fmt.Printf("  创建: id=%d name=%s\n", user.ID, user.Name)

	var got User
	if err := db.WithContext(ctx).First(&got, user.ID).Error; err != nil {
		panic(err)
	}
	fmt.Printf("  查询: %+v\n", got)

	if err := db.Model(&got).Update("age", 30).Error; err != nil {
		panic(err)
	}
	fmt.Println("  更新: age -> 30")

	var count int64
	if err := db.Model(&User{}).Count(&count).Error; err != nil {
		panic(err)
	}
	fmt.Printf("  统计: %d 条\n", count)

	fmt.Println("\n== 3. 事务（成功提交）==")
	err = db.Transact(ctx, func(tx *gorm.DB) error {
		return tx.Create(&User{Name: "bob", Age: 25}).Error
	})
	fmt.Printf("  err=%v\n", err)

	fmt.Println("\n== 4. 事务（出错回滚）==")
	boom := errors.New("业务校验失败")
	err = db.Transact(ctx, func(tx *gorm.DB) error {
		if err := tx.Create(&User{Name: "carol"}).Error; err != nil {
			return err
		}

		return boom
	})
	fmt.Printf("  err=%v（应回滚）\n", err)

	_ = db.Model(&User{}).Count(&count).Error
	fmt.Printf("  回滚后总数: %d\n", count)

	fmt.Println("\n== 5. 错误处理 ==")
	var missing User
	err = db.First(&missing, 9999).Error
	fmt.Printf("  查不到记录: %v (ErrRecordNotFound=%v)\n", err, errors.Is(err, gorm.ErrRecordNotFound))

	fmt.Println("\n== 6. SQL 日志已接入 logx（含 trace / 慢日志）==")
	fmt.Println("  上面的 SQL 日志由 gormx 自动输出，格式与 logx 一致")

	fmt.Println("\n== 7. 底层 *sql.DB ==")
	sqlDB := db.SQLDB()
	fmt.Printf("  *sql.DB 可用: %v\n", sqlDB != nil)

	// 演示结束后把日志刷盘
	_ = logx.Sync()
}
