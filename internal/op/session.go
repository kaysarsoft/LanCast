package op

// 后台登录会话（sessions 表）：持久化在 SQLite，服务重启后仍有效。

import (
	"crypto/rand"
	"encoding/hex"
	"log"
	"time"

	"screenshare/internal/conf"
	"screenshare/internal/db"
	"screenshare/internal/model"
)

// CreateSession 生成 32 字节随机会话 ID 并写入数据库，返回会话 ID。
func CreateSession(username string) string {
	raw := make([]byte, 32)
	_, _ = rand.Read(raw)
	sid := hex.EncodeToString(raw)
	SessionCleanup() // 顺手清掉过期会话
	now := time.Now()
	s := model.Session{
		ID:        sid,
		Username:  username,
		CreatedAt: now.Unix(),
		ExpiresAt: now.Add(time.Duration(conf.AdminSessionTTL) * time.Second).Unix(),
	}
	if err := db.DB.Create(&s).Error; err != nil {
		log.Printf("写入登录会话失败: %v", err)
	}
	return sid
}

// ValidateSession 查询会话是否有效（顺带删除已过期的这条）。
func ValidateSession(sid string) bool {
	if sid == "" {
		return false
	}
	var s model.Session
	if err := db.DB.Where("id = ?", sid).First(&s).Error; err != nil {
		return false
	}
	if time.Now().Unix() > s.ExpiresAt {
		db.DB.Where("id = ?", sid).Delete(&model.Session{})
		return false
	}
	return true
}

// DestroySession 删除单个会话（退出登录）。
func DestroySession(sid string) {
	if sid == "" {
		return
	}
	db.DB.Where("id = ?", sid).Delete(&model.Session{})
}

// DestroyOtherSessions 删除除 keep 以外的全部会话（修改密码后踢其它设备下线）。
func DestroyOtherSessions(keep string) {
	db.DB.Where("id <> ?", keep).Delete(&model.Session{})
}

// SessionCleanup 清理所有过期会话。
func SessionCleanup() {
	db.DB.Where("expires_at < ?", time.Now().Unix()).Delete(&model.Session{})
}
