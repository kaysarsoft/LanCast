package op

// 密码哈希与默认后台账号（PBKDF2-HMAC-SHA256，10 万次迭代 + 16 字节随机盐）。

import (
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"strings"

	"screenshare/internal/conf"
)

// derivePassword 用 PBKDF2-HMAC-SHA256 派生密码哈希（加盐，抗彩虹表）。
func derivePassword(password string, salt []byte) []byte {
	key, err := pbkdf2.Key(sha256.New, password, salt, conf.AdminPBKDF2Iter, conf.AdminKeyLen)
	if err != nil {
		return nil // 参数固定合法，不会走到这里
	}
	return key
}

// EnsureAdminDefaults 确保配置里有后台账号；返回 true 表示做了补全。
// 仅在首次建库（读旧 config.json 或默认配置）时使用；已建库后账号来自数据库 admins 表。
func EnsureAdminDefaults(c *conf.Config) (changed bool) {
	if strings.TrimSpace(c.AdminUser) == "" {
		c.AdminUser = conf.DefaultAdminUser
		changed = true
	}
	if c.AdminPassSalt == "" || c.AdminPassHash == "" {
		salt := make([]byte, 16)
		_, _ = rand.Read(salt)
		c.AdminPassSalt = hex.EncodeToString(salt)
		c.AdminPassHash = hex.EncodeToString(derivePassword(conf.DefaultAdminPassword, salt))
		changed = true
	}
	return changed
}

// VerifyPassword 校验后台密码（恒定时间比较，避免时序侧信道）。
func VerifyPassword(cfg conf.Config, password string) bool {
	salt, err := hex.DecodeString(cfg.AdminPassSalt)
	if err != nil || len(salt) == 0 {
		return false
	}
	want, err := hex.DecodeString(cfg.AdminPassHash)
	if err != nil || len(want) == 0 {
		return false
	}
	got := derivePassword(password, salt)
	return subtle.ConstantTimeCompare(got, want) == 1
}

// HashPassword 为新密码生成随机盐和对应哈希（十六进制字符串）。
func HashPassword(password string) (saltHex, hashHex string) {
	salt := make([]byte, 16)
	_, _ = rand.Read(salt)
	return hex.EncodeToString(salt), hex.EncodeToString(derivePassword(password, salt))
}
