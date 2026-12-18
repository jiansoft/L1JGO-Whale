package system

import (
	"testing"
	"time"
)

// 等級或能力值改變後，下一個 tick 會重算基礎 AC 與抗魔。
func TestBuffTickSyncsBaseACMR(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")
	w.deps.Equip.InitEquipStats(p)
	ac := p.AC
	p.Level = 80
	NewBuffTickSystem(w.deps.World, w.deps).Update(time.Second)
	if p.AC != ac-5 || p.BaseMR != 0+10+40 {
		t.Fatalf("80 級 AC=%d→%d 基礎抗魔=%d", ac, p.AC, p.BaseMR)
	}
}
