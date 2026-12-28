package luaparity

import (
	"testing"
)

// halted 是假的測試，記下有沒有喊停。
type halted struct {
	testing.TB
	stopped bool
}

func (*halted) Helper()                 {}
func (*halted) Cleanup(func())          {}
func (h *halted) Fatalf(string, ...any) { h.stopped = true }

func TestLoadStopsOnMissingScript(t *testing.T) {
	h := &halted{TB: t}
	Load(h, t.TempDir(), "沒有.lua").Close()
	if !h.stopped {
		t.Error("少了腳本要讓測試失敗")
	}
}
