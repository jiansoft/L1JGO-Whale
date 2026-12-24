package system

import (
	"testing"

	"github.com/l1jgo/server/internal/handler"
)

// 升級增加的血魔以職業上限為準，裝備加成不算在內。
func TestLevelUpStopsAtClassLimit(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")
	resetPlayer(p, classWizard)
	p.Level, p.MaxHP, p.MaxMP = 60, 999+300, 1199+200
	p.EquipBonuses.AddHP, p.EquipBonuses.AddMP = 300, 200
	p.Exp = int32(w.deps.Scripting.ExpForLevel(65))
	if gap := syncLevelWithExp(p, w.deps); gap != 5 {
		t.Fatalf("升了 %d 級", gap)
	}
	if base := handler.BaseStats(p); base.MaxHP != 1000 || base.MaxMP != 1200 {
		t.Errorf("基礎血魔 %d/%d，應停在 1000/1200", base.MaxHP, base.MaxMP)
	}
}
