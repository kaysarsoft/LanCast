package op

// 数据初始化：首次建库时从旧版 config.json 导入设置和后台账号。

import (
	"fmt"
	"os"
	"time"

	"gorm.io/gorm/clause"

	"screenshare/internal/conf"
	"screenshare/internal/db"
	"screenshare/internal/model"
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
	SessionCleanup()
	return nil
}
