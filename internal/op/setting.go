package op

// 设置表（settings）读写与运行时配置更新。

import (
	"errors"
	"strconv"
	"sync"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"screenshare/internal/conf"
	"screenshare/internal/db"
	"screenshare/internal/model"
)

// settingMu 串行化「读-改-写」设置，保证内存缓存与数据库一致。
var settingMu sync.Mutex

func settingsRows(cfg conf.Config) []model.Setting {
	return []model.Setting{
		{Key: "listen", Value: cfg.Listen},
		{Key: "display", Value: cfg.Display},
		{Key: "fps", Value: strconv.Itoa(cfg.FPS)},
		{Key: "width", Value: strconv.Itoa(cfg.Width)},
		{Key: "quality", Value: strconv.Itoa(cfg.Quality)},
		{Key: "cursor", Value: strconv.FormatBool(cfg.Cursor)},
		{Key: "audio", Value: strconv.FormatBool(cfg.Audio)},
		{Key: "token", Value: cfg.Token},
		{Key: "source_mode", Value: cfg.SourceMode},
		{Key: "window_id", Value: cfg.WindowID},
	}
}

func applySettings(rows []model.Setting, cfg *conf.Config) {
	m := make(map[string]string, len(rows))
	for _, r := range rows {
		m[r.Key] = r.Value
	}
	if v, ok := m["listen"]; ok {
		cfg.Listen = v
	}
	if v, ok := m["display"]; ok {
		cfg.Display = v
	}
	if v, ok := m["fps"]; ok {
		if n, err := strconv.Atoi(v); err == nil {
			cfg.FPS = n
		}
	}
	if v, ok := m["width"]; ok {
		if n, err := strconv.Atoi(v); err == nil {
			cfg.Width = n
		}
	}
	if v, ok := m["quality"]; ok {
		if n, err := strconv.Atoi(v); err == nil {
			cfg.Quality = n
		}
	}
	if v, ok := m["cursor"]; ok {
		if b, err := strconv.ParseBool(v); err == nil {
			cfg.Cursor = b
		}
	}
	if v, ok := m["audio"]; ok {
		if b, err := strconv.ParseBool(v); err == nil {
			cfg.Audio = b
		}
	}
	if v, ok := m["token"]; ok {
		cfg.Token = v
	}
	if v, ok := m["source_mode"]; ok {
		cfg.SourceMode = v
	}
	if v, ok := m["window_id"]; ok {
		cfg.WindowID = v
	}
}

// SaveSettings 把配置整体写回 settings 表（单事务批量 upsert）。
func SaveSettings(cfg conf.Config) error {
	rows := settingsRows(cfg)
	return db.DB.Transaction(func(tx *gorm.DB) error {
		return tx.Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "key"}},
			DoUpdates: clause.AssignmentColumns([]string{"value"}),
		}).Create(&rows).Error
	})
}

// RuntimeConfig 读出完整运行配置：settings 表 + admins 表里的账号字段。
func RuntimeConfig() (conf.Config, error) {
	cfg := conf.DefaultConfig()
	var rows []model.Setting
	if err := db.DB.Find(&rows).Error; err != nil {
		return cfg, err
	}
	applySettings(rows, &cfg)
	cfg.Normalize()

	var admin model.Admin
	err := db.DB.Where("id = ?", 1).First(&admin).Error
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return cfg, err
	}
	if err == nil {
		cfg.AdminUser = admin.Username
		cfg.AdminPassSalt = admin.PassSalt
		cfg.AdminPassHash = admin.PassHash
	}
	return cfg, nil
}

// UpdateSetting 校验并应用后台修改，落库后刷新全局运行时配置。
func UpdateSetting(patch conf.ConfigPatch) (conf.Config, error) {
	settingMu.Lock()
	defer settingMu.Unlock()
	old := conf.Get()
	next, err := conf.ApplyPatch(old, patch)
	if err != nil {
		return old, err
	}
	if err := SaveSettings(next); err != nil {
		return old, err
	}
	conf.Set(next)
	return next, nil
}

// SetPassword 保存后台账号的新密码哈希到 admins 表并同步内存配置。
func SetPassword(saltHex, hashHex string) error {
	settingMu.Lock()
	defer settingMu.Unlock()
	res := db.DB.Model(&model.Admin{}).Where("id = ?", 1).Updates(map[string]any{
		"pass_salt":  saltHex,
		"pass_hash":  hashHex,
		"updated_at": time.Now().Format("2006-01-02 15:04:05"),
	})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return errors.New("后台账号不存在")
	}
	cfg := conf.Get()
	cfg.AdminPassSalt, cfg.AdminPassHash = saltHex, hashHex
	conf.Set(cfg)
	return nil
}
