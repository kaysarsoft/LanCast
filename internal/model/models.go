package model

// GORM 数据模型。
//
// 表结构（与旧版 SQLite 库兼容）：
//
//	settings(key, value)                                       设置键值对
//	admins(id=1, username, pass_salt, pass_hash, updated_at)   后台账号（仅密码哈希）
//	sessions(id, username, created_at, expires_at)             后台登录会话（重启不掉登录）
//	logs(id, ts, action, detail)                               后台操作日志（保留最近 300 条）

// Setting 是 settings 表的键值对。
type Setting struct {
	Key   string `gorm:"primaryKey;column:key"`
	Value string `gorm:"column:value"`
}

func (Setting) TableName() string { return "settings" }

// Admin 是后台账号（单行，id=1）。
type Admin struct {
	ID        uint   `gorm:"primaryKey;column:id"`
	Username  string `gorm:"column:username"`
	PassSalt  string `gorm:"column:pass_salt"`
	PassHash  string `gorm:"column:pass_hash"`
	UpdatedAt string `gorm:"column:updated_at"`
}

func (Admin) TableName() string { return "admins" }

// Session 是后台登录会话。
type Session struct {
	ID        string `gorm:"primaryKey;column:id"`
	Username  string `gorm:"column:username"`
	CreatedAt int64  `gorm:"column:created_at;autoCreateTime:false"`
	ExpiresAt int64  `gorm:"column:expires_at"`
}

func (Session) TableName() string { return "sessions" }

// Log 是一条后台操作日志。
type Log struct {
	ID     uint   `gorm:"primaryKey;autoIncrement;column:id"`
	Ts     string `gorm:"column:ts"`
	Action string `gorm:"column:action"`
	Detail string `gorm:"column:detail"`
}

func (Log) TableName() string { return "logs" }

// LogEntry 是后台「最近操作」接口返回的 JSON 结构。
type LogEntry struct {
	ID     uint   `json:"id"`
	Time   string `json:"time"`
	Action string `json:"action"`
	Detail string `json:"detail"`
}
