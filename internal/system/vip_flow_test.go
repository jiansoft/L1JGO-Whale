package system

// VIP 道具的能力值加成。正式資料目前沒有 VIP 道具，這裡用測試專用的表。

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/handler"
)

const vipFlowYAML = `
items:
  - {item_id: 40010, type: 1, add_str: 3, add_dex: 1, add_con: 1, add_int: 1, add_wis: 1, add_cha: 1, add_ac: 2,
     add_hp: 100, add_mp: 50, add_hpr: 1, add_mpr: 1, add_dmg: 2, add_hit: 2, add_bow_dmg: 1, add_bow_hit: 1,
     add_mr: 5, add_sp: 1, add_fire: 1, add_water: 1, add_wind: 1, add_earth: 1, add_stun: 1, add_stone: 1,
     add_sleep: 1, add_freeze: 1, add_sustain: 1, add_blind: 1, gfx_id: 1}
  - {item_id: 40011, type: 1, add_str: 5, add_hp: 10}
`

func TestVIPBonusIsNotSavedAndDoesNotStack(t *testing.T) {
	w := newFullWorld(t)
	path := filepath.Join(t.TempDir(), "vip.yaml")
	if err := os.WriteFile(path, []byte(vipFlowYAML), 0o600); err != nil {
		t.Fatal(err)
	}
	table, err := data.LoadItemVIPTable(path)
	if err != nil {
		t.Fatal(err)
	}
	w.deps.ItemVIPs = table
	p := w.player(t, 1, "甲")
	p.Str, p.MaxHP = 18, 500
	use := func(itemID int32) {
		item := p.Inv.FindByItemID(itemID)
		if item == nil {
			item = give(t, w.deps, p, itemID, 1)
		}
		w.deps.ItemUse.ActivateVIP(p.Session, p, item, table.Get(itemID))
		w.drain()
	}

	use(40010)
	use(40010) // 重複使用不疊加
	if p.Str != 21 || p.MaxHP != 600 {
		t.Fatalf("力量 %d HP %d", p.Str, p.MaxHP)
	}
	if row := handler.CharacterSaveRow(p); row.Str != 18 || row.MaxHP != 500 {
		t.Fatalf("加成不可寫成基礎值 %d %d", row.Str, row.MaxHP)
	}

	// 舊道具離開背包後換另一種，舊加成仍要收回
	p.Inv.RemoveItem(p.Inv.FindByItemID(40010).ObjectID, 1)
	use(40011)
	if p.Str != 23 || p.MaxHP != 510 {
		t.Fatalf("換用後力量 %d HP %d", p.Str, p.MaxHP)
	}
	if row := handler.CharacterSaveRow(p); row.Str != 18 || row.MaxHP != 500 {
		t.Fatalf("加成不可寫成基礎值 %d %d", row.Str, row.MaxHP)
	}
}
