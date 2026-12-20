package op

// 数据初始化：首次建库时从旧版 config.json 导入设置和后台账号。

import (
	"fmt"
	"os"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"lancast/internal/conf"
	"lancast/internal/db"
	"lancast/internal/model"
)

// InitStore 检查数据库是否已初始化；首次建库时导入旧版 config.json 的设置与账号，
// 并把旧文件改名为 config.json.bak（之后数据库是唯一数据源）。
func InitStore(legacyConfigPath string) error {
	var settingCount, adminCount int64
	if err := db.DB.Model(&model.Setting{}).Count(&settingCount).Error; err != nil {
		return err
	}
	if err := db.DB.Model(&model.Admin{}).Count(&adminCount).Error; err != nil {
		return err
	}

	if settingCount == 0 || adminCount == 0 {
		legacy, err := conf.ParseLegacyConfig(legacyConfigPath)
		if err != nil {
			return err
		}
		EnsureAdminDefaults(&legacy)

		if settingCount == 0 {
			if err := SaveSettings(legacy); err != nil {
				return fmt.Errorf("写入初始设置失败: %w", err)
			}
		}
		if adminCount == 0 {
			admin := model.Admin{
				ID:        1,
				Username:  legacy.AdminUser,
				PassSalt:  legacy.AdminPassSalt,
				PassHash:  legacy.AdminPassHash,
				UpdatedAt: time.Now().Format("2006-01-02 15:04:05"),
			}
			if err := db.DB.Clauses(clause.OnConflict{
				Columns:   []clause.Column{{Name: "id"}},
				DoUpdates: clause.AssignmentColumns([]string{"username", "pass_salt", "pass_hash", "updated_at"}),
			}).Create(&admin).Error; err != nil {
				return fmt.Errorf("写入后台账号失败: %w", err)
			}
		}
		if legacyConfigPath != "" {
			if _, statErr := os.Stat(legacyConfigPath); statErr == nil {
				// 已导入完成：旧文件改名留档，避免以后误以为改它还生效
				_ = os.Rename(legacyConfigPath, legacyConfigPath+".bak")
			}
		}
	}
	if err := upgradeDefaults(); err != nil {
		return err
	}
	SessionCleanup()
	return nil
}

// upgradeDefaults 一次性升级旧版默认值（通过标记项只执行一次，之后用户仍可手动改回）：
//   - 输出宽度 1440 -> 1920（1080P）
//   - JPEG 画质 75/90 -> 95（旧默认值在 1080p 下画面发糊）
//   - 帧率上限 12 -> 20（抓屏与编码并行后提高默认帧率，降低交互延迟）
func upgradeDefaults() error {
	var rows []model.Setting
	keys := []string{"width", "width_default_1080p", "quality", "quality_default_95", "fps", "fps_default_20"}
	if err := db.DB.Where("key IN ?", keys).Find(&rows).Error; err != nil {
		return err
	}
	values := make(map[string]string, len(rows))
	for _, r := range rows {
		values[r.Key] = r.Value
	}
	return db.DB.Transaction(func(tx *gorm.DB) error {
		if _, done := values["width_default_1080p"]; !done {
			if v, ok := values["width"]; ok && v == "1440" {
				if err := tx.Model(&model.Setting{}).Where("key = ?", "width").Update("value", "1920").Error; err != nil {
					return err
				}
			}
			if err := tx.Create(&model.Setting{Key: "width_default_1080p", Value: "1"}).Error; err != nil {
				return err
			}
		}
		if _, done := values["quality_default_95"]; !done {
			if v, ok := values["quality"]; ok && (v == "75" || v == "90") {
				if err := tx.Model(&model.Setting{}).Where("key = ?", "quality").Update("value", "95").Error; err != nil {
					return err
				}
			}
			if err := tx.Create(&model.Setting{Key: "quality_default_95", Value: "1"}).Error; err != nil {
				return err
			}
		}
		if _, done := values["fps_default_20"]; !done {
			if v, ok := values["fps"]; ok && v == "12" {
				if err := tx.Model(&model.Setting{}).Where("key = ?", "fps").Update("value", "20").Error; err != nil {
					return err
				}
			}
			if err := tx.Create(&model.Setting{Key: "fps_default_20", Value: "1"}).Error; err != nil {
				return err
			}
		}
		return nil
	})
}
