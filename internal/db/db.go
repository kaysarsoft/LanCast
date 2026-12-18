package db

// SQLite 数据库初始化（GORM + mattn/go-sqlite3）。

import (
	"fmt"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"screenshare/internal/model"
)

// DB 是全局 GORM 句柄。
var DB *gorm.DB

// Init 打开（不存在则创建）SQLite 数据库，设置 WAL 并自动建表/迁移。
func Init(path string) error {
	dsn := "file:" + path + "?_busy_timeout=5000&_journal_mode=WAL&_foreign_keys=on"
	gdb, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{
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
