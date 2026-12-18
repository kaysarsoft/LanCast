package op

// 共享运行状态持久化（settings 表的 sharing_state 键）：
// 后台点击「停止共享 / 暂停共享」后重启服务仍保持该状态，直到再次点击「开始共享」。

import (
	"errors"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"screenshare/internal/capture"
	"screenshare/internal/db"
	"screenshare/internal/model"
)

// SharingStateKey 是 settings 表中保存共享状态的键。
const SharingStateKey = "sharing_state"

// LoadSharingState 读取持久化的共享状态；未保存过或值非法时返回 running。
func LoadSharingState() (string, error) {
	var row model.Setting
	err := db.DB.Where(&model.Setting{Key: SharingStateKey}).First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return capture.StateRunning, nil
	}
	if err != nil {
		return capture.StateRunning, err
	}
	switch row.Value {
	case capture.StateRunning, capture.StatePaused, capture.StateStopped:
		return row.Value, nil
	default:
		return capture.StateRunning, nil
	}
}

// SaveSharingState 把共享状态写入 settings 表。
func SaveSharingState(state string) error {
	row := model.Setting{Key: SharingStateKey, Value: state}
	return db.DB.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "key"}},
		DoUpdates: clause.AssignmentColumns([]string{"value"}),
	}).Create(&row).Error
}
