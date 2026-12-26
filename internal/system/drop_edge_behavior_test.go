package system

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/world"
)

func dropTableFrom(t *testing.T, yaml string) *data.DropTable {
	t.Helper()
	path := filepath.Join(t.TempDir(), "drop_list.yaml")
	if err := os.WriteFile(path, []byte(yaml), 0o600); err != nil {
		t.Fatal(err)
	}
	table, err := data.LoadDropTable(path)
	if err != nil {
		t.Fatal(err)
	}
	return table
}

// 掉落設定的邊界：沒有掉落表、數量為 0、道具表沒有的道具、裝備掉落預設未鑑定、疊加進既有堆疊。
func TestGiveDropsEdgeCases(t *testing.T) {
	w := newFullWorld(t)
	killer := w.player(t, 1, "甲")
	mob := w.npc(t, 45005, killer.X, killer.Y+2)
	mob.MapID = killer.MapID
	w.deps.Config.Rates.DropRate, w.deps.Config.Rates.GoldRate = 1, 1

	saved := w.deps.Drops
	w.deps.Drops = nil
	w.deps.ItemUse.GiveDrops(killer, mob) // 沒有掉落表：不可 panic
	if len(killer.Inv.Items) != 0 {
		t.Fatal("沒有掉落表不應掉落")
	}

	w.deps.Drops = dropTableFrom(t, `drops:
  - mob_id: 45005
    items:
      - {item_id: 40010, min: 0, max: 0, chance: 1000000}
      - {item_id: 987654321, min: 1, max: 1, chance: 1000000}
      - {item_id: 1, min: 1, max: 1, chance: 1000000}
      - {item_id: 40308, min: 0, max: 0, chance: 1000000}
`)
	w.deps.ItemUse.GiveDrops(killer, mob)
	potion := killer.Inv.FindByItemID(40010)
	if potion == nil || potion.Count != 1 {
		t.Fatalf("數量 0 的掉落至少給 1 個：%+v", potion)
	}
	if adena := killer.Inv.FindByItemID(world.AdenaItemID); adena != nil && adena.Count < 1 {
		t.Fatal("金幣至少給 1")
	}
	if killer.Inv.FindByItemID(987654321) != nil {
		t.Fatal("道具表沒有的道具不可進背包")
	}
	dagger := killer.Inv.FindByItemID(1)
	if dagger == nil || dagger.Identified {
		t.Fatalf("怪物掉落的裝備預設未鑑定：%+v", dagger)
	}
	w.deps.ItemUse.GiveDrops(killer, mob)
	if potion = killer.Inv.FindByItemID(40010); potion.Count != 2 {
		t.Fatalf("第二次掉落要疊加進既有堆疊：%d", potion.Count)
	}
	w.deps.Drops = saved
}

// 掉落物依仇恨的比例抽，沒有人就抽不到。
func TestDrawByHate(t *testing.T) {
	a, b := &world.PlayerInfo{CharID: 1}, &world.PlayerInfo{CharID: 2}
	seen := map[*world.PlayerInfo]int{}
	for range 2000 {
		seen[drawByHate([]dropTaker{{a, 1}, {b, 9}})]++
	}
	if seen[a]+seen[b] != 2000 || seen[a] < 100 || seen[a] > 320 {
		t.Errorf("仇恨 1 比 9 抽到 %d 比 %d 次", seen[a], seen[b])
	}
	if drawByHate(nil) != nil {
		t.Error("沒有人不應抽到人")
	}
}
