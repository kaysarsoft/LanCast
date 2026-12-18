package db

// SQLite 数据库初始化（GORM + 纯 Go 驱动 github.com/glebarez/sqlite，底层 modernc.org/sqlite）。
// 纯 Go 实现不依赖 cgo / C 编译器，便于在 Windows、Linux 等各端直接交叉编译与打包。

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"lancast/internal/model"
)

// DB 是全局 GORM 句柄。
var DB *gorm.DB

// sqliteDSN 生成 DSN：统一使用正斜杠路径（兼容 Windows 盘符路径），
// 并通过 _pragma 设置忙等超时、WAL 日志模式、外键约束与写入性能选项：
//   - journal_mode(WAL) 提升读写并发；
//   - synchronous(NORMAL) 在 WAL 下不降低安全性，同时减少每次写入的磁盘同步（日志/会话/设置更跟手）；
//   - temp_store(MEMORY) 临时排序/索引放内存。
func sqliteDSN(path string) string {
	p := filepath.ToSlash(path)
	sep := "?"
	if strings.Contains(p, "?") {
		sep = "&"
	}
	return p + sep + "_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)" +
		"&_pragma=foreign_keys(1)&_pragma=synchronous(NORMAL)&_pragma=temp_store(MEMORY)"
}

// Init 打开（不存在则创建）SQLite 数据库，设置 WAL 并自动建表/迁移。
func Init(path string) error {
	gdb, err := gorm.Open(sqlite.Open(sqliteDSN(path)), &gorm.Config{
		Logger:                                   logger.Default.LogMode(logger.Silent),
		DisableForeignKeyConstraintWhenMigrating: true,
	})
	if err != nil {
		return fmt.Errorf("打开数据库 %s 失败: %w", path, err)
	}
	sqlDB, err := gdb.DB()
	if err != nil {
		return fmt.Errorf("获取数据库连接失败: %w", err)
	}
	// SQLite 单写入者：限制 1 个连接，天然串行化写入，避免 SQLITE_BUSY
	sqlDB.SetMaxOpenConns(1)
	sqlDB.SetMaxIdleConns(1)
	if err := sqlDB.Ping(); err != nil {
		return fmt.Errorf("连接数据库 %s 失败: %w", path, err)
	}
	if err := gdb.AutoMigrate(
		&model.Setting{},
		&model.Admin{},
		&model.Session{},
		&model.Log{},
	); err != nil {
		return fmt.Errorf("初始化数据库表失败: %w", err)
	}
	DB = gdb
	return nil
}

// Close 关闭数据库连接。
func Close() error {
	if DB == nil {
		return nil
	}
	sqlDB, err := DB.DB()
	if err != nil {
		return err
	}
	return sqlDB.Close()
}
