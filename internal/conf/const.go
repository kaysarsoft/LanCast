package conf

// 后台账号与密码哈希相关常量（默认账号/密码只在首次建库或恢复默认时使用）。

const (
	// Version 是程序版本号。
	Version = "2.0-go"

	DefaultAdminUser     = "admin"
	DefaultAdminPassword = "kaysar123"
	AdminPBKDF2Iter      = 100000
	AdminKeyLen          = 32
	AdminCookieName      = "ss_admin"
	AdminSessionTTL      = 12 * 60 * 60 // 秒：后台登录会话有效期 12 小时
)
