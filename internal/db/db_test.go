package db

import (
	"path/filepath"
	"testing"
)

// TestInitPragmas 验证 SQLite 连接参数（WAL、同步级别、外键、临时存储）均已生效。
func TestInitPragmas(t *testing.T) {
	path := filepath.Join(t.TempDir(), "pragma-test.db")
	if err := Init(path); err != nil {
		t.Fatalf("Init 失败: %v", err)
	}
	defer Close()

	checks := []struct{ pragma, want string }{
		{"journal_mode", "wal"},
		{"synchronous", "1"},  // NORMAL
		{"foreign_keys", "1"}, // ON
		{"temp_store", "2"},   // MEMORY
	}
	for _, c := range checks {
		var got string
		if err := DB.Raw("PRAGMA " + c.pragma).Scan(&got).Error; err != nil {
			t.Fatalf("查询 PRAGMA %s 失败: %v", c.pragma, err)
		}
		if got != c.want {
			t.Errorf("PRAGMA %s = %q，期望 %q", c.pragma, got, c.want)
		}
	}
}
