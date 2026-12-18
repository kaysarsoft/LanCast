package capture

import (
	"testing"
	"time"
)

// TestHubPublishDedupAndReset 验证去重发布、暂停清帧后同内容重新发布、停止丢弃与统计字段。
func TestHubPublishDedupAndReset(t *testing.T) {
	h := NewHub()
	if n := h.ClientJoined(); n != 1 {
		t.Fatalf("ClientJoined = %d，期望 1", n)
	}
	defer h.ClientLeft()

	const (
		sw, sh = 100, 50
		ow, oh = 80, 40
	)
	h.Publish([]byte("frame-a"), 10*time.Millisecond, sw, sh, ow, oh)
	if seq, jpg, _ := h.Frame(); seq != 1 || string(jpg) != "frame-a" {
		t.Fatalf("首次发布后 seq=%d jpg=%q", seq, jpg)
	}
	// 与当前帧完全相同：不重复发布
	h.Publish([]byte("frame-a"), 10*time.Millisecond, sw, sh, ow, oh)
	if seq, _, _ := h.Frame(); seq != 1 {
		t.Fatalf("重复帧不应递增 seq，实际 %d", seq)
	}
	// 新内容：发布并推进序号
	h.Publish([]byte("frame-b"), 10*time.Millisecond, sw, sh, ow, oh)
	if seq, jpg, _ := h.Frame(); seq != 2 || string(jpg) != "frame-b" {
		t.Fatalf("新帧发布后 seq=%d jpg=%q", seq, jpg)
	}
	// 暂停会清空当前帧；恢复后同样内容应作为新帧重新发布
	if !h.SetState(StatePaused) {
		t.Fatal("切换到 paused 应返回 true")
	}
	if _, jpg, _ := h.Frame(); jpg != nil {
		t.Fatalf("暂停后当前帧应清空，实际 %q", jpg)
	}
	if h.SetState(StatePaused) {
		t.Fatal("重复设置同一状态应返回 false")
	}
	h.SetState(StateRunning)
	h.Publish([]byte("frame-b"), 10*time.Millisecond, sw, sh, ow, oh)
	if seq, jpg, _ := h.Frame(); seq != 3 || string(jpg) != "frame-b" {
		t.Fatalf("恢复后发布 seq=%d jpg=%q", seq, jpg)
	}
	// 停止状态下的发布被丢弃
	h.SetState(StateStopped)
	h.Publish([]byte("frame-c"), 10*time.Millisecond, sw, sh, ow, oh)
	if seq, _, _ := h.Frame(); seq != 3 {
		t.Fatalf("停止状态下不应发布新帧，seq=%d", seq)
	}
	if hw, hh, how, hoh := h.Dims(); hw != sw || hh != sh || how != ow || hoh != oh {
		t.Fatalf("Dims = %d,%d,%d,%d", hw, hh, how, hoh)
	}
	st := h.Snapshot()
	if st.Seq != 3 || st.Clients != 1 || st.SharingState != StateStopped {
		t.Fatalf("Snapshot 字段异常: %+v", st)
	}
	// 未暂停/停止之前发布过帧，停止不会清空 ts，Age 应为有效值
	if st.Age < 0 || st.Age >= 999 {
		t.Fatalf("Age 异常: %v", st.Age)
	}
}
