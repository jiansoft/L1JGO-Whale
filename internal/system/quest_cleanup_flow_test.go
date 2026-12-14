package system

import (
	"testing"

	"github.com/l1jgo/server/internal/data"
)

// TestDungeonExitRemovesEquippedCleanupItem 離場刪除的副本武器若正裝備中，
// 必須先脫下，否則角色會帶著它的能力離開副本。
func TestDungeonExitRemovesEquippedCleanupItem(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")
	p.Level = 90
	dungeons, err := data.LoadDungeonTable(yamlDir + "quest_dungeons.yaml")
	if err != nil {
		t.Fatal(err)
	}
	def := dungeons.Get(148)
	if def == nil {
		t.Fatal("找不到副本 148")
	}
	w.deps.Equip.RecalcEquipStats(p.Session, p)
	bare := [3]int16{p.HitMod, p.DmgMod, p.SP}

	sword := equip(t, w, p, 850)
	give(t, w.deps, p, 850, 1) // 另一把放在背包
	(&QuestWorldSystem{deps: w.deps}).cleanupExitItems(p, def)
	w.drain()

	if total(p, 850) != 0 {
		t.Fatalf("副本道具未清除，剩 %d", total(p, 850))
	}
	if weapon := p.Equip.Weapon(); weapon != nil || sword.Equipped {
		t.Fatalf("裝備欄仍持有已刪除的武器")
	}
	if got := [3]int16{p.HitMod, p.DmgMod, p.SP}; got != bare || p.CurrentWeapon != 0 {
		t.Fatalf("能力值未還原 %v → %v 外觀=%d", bare, got, p.CurrentWeapon)
	}
}
