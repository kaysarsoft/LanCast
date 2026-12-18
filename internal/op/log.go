package op

// 操作日志（logs 表）：记录后台登录、改设置、改密码、退出等，保留最近 300 条。

import (
	"time"

	"gorm.io/gorm"

	"lancast/internal/db"
	"lancast/internal/model"
)

const maxLogRows = 300

// AddLog 写一条操作日志，并在同一事务里只保留最近 maxLogRows 条（避免两步写入各自刷盘）。
func AddLog(action, detail string) error {
	return db.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(&model.Log{
			Ts:     time.Now().Format("2006-01-02 15:04:05"),
			Action: action,
			Detail: detail,
		}).Error; err != nil {
			return err
		}
		return tx.Exec("DELETE FROM logs WHERE id <= (SELECT COALESCE(MAX(id), 0) - ? FROM logs)", maxLogRows).Error
	})
}

// RecentLogs 按时间倒序返回最近 limit 条日志。
func RecentLogs(limit int) ([]model.LogEntry, error) {
	if limit <= 0 || limit > 100 {
		limit = 12
	}
	var rows []model.Log
	if err := db.DB.Order("id DESC").Limit(limit).Find(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]model.LogEntry, 0, len(rows))
	for _, r := range rows {
		out = append(out, model.LogEntry{ID: r.ID, Time: r.Ts, Action: r.Action, Detail: r.Detail})
	}
	return out, nil
}
