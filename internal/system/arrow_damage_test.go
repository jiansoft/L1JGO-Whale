package system

import (
	"testing"

	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/world"
)

// 遠程傷害骰只看箭矢（Java L1Attack.calLongRageDamage 的 add_dmg），弓本身不算。
func TestArrowDamageLikeJava(t *testing.T) {
	items, err := data.LoadItemTable(
		"../../data/yaml/weapon_list.yaml",
		"../../data/yaml/armor_list.yaml",
		"../../data/yaml/etcitem_list.yaml",
	)
	if err != nil {
		t.Fatalf("載入物品表失敗: %v", err)
	}
	deps := &handler.Deps{Items: items}

	// 找一支小型與大型傷害不同的箭
	var arrowItem *data.ItemInfo
	for id := int32(40000); id < 41000 && arrowItem == nil; id++ {
		if info := items.Get(id); info != nil && info.ItemType == "arrow" && info.DmgSmall > 1 && info.DmgLarge != info.DmgSmall {
			arrowItem = info
		}
	}
	if arrowItem == nil {
		t.Skip("資料裡沒有大小傷害不同的箭")
	}
	arrow := &world.InvItem{ItemID: arrowItem.ItemID, Count: 10}

	small := &world.NpcInfo{Size: "small"}
	empty := &world.NpcInfo{}
	large := &world.NpcInfo{Size: "large"}
	hard := &world.NpcInfo{Size: "small", Hard: true}
	hardLarge := &world.NpcInfo{Size: "large", Hard: true}

	cases := []struct {
		name string
		npc  *world.NpcInfo
		want int
	}{
		{"玩家對玩家只用小型傷害", nil, arrowItem.DmgSmall},
		{"小型怪", small, arrowItem.DmgSmall},
		{"沒有填體型視為小型", empty, arrowItem.DmgSmall},
		{"大型怪用大型傷害", large, arrowItem.DmgLarge},
		{"堅硬怪減半", hard, arrowItem.DmgSmall / 2},
		{"大型堅硬怪先取大型再減半", hardLarge, arrowItem.DmgLarge / 2},
	}
	for _, c := range cases {
		if got := arrowDamageLikeJava(deps, arrow, 0, c.npc); got != c.want {
			t.Errorf("%s：got %d want %d", c.name, got, c.want)
		}
	}

	// 沒有箭：沙哈之弓固定 15，其他情況預設 1
	if got := arrowDamageLikeJava(deps, nil, 190, small); got != 15 {
		t.Errorf("沙哈之弓無箭應為 15，got %d", got)
	}
	if got := arrowDamageLikeJava(deps, nil, 20, small); got != 1 {
		t.Errorf("一般弓無箭預設 1，got %d", got)
	}
	// 有箭時不看弓的種類，沙哈之弓裝箭也用箭的傷害
	if got := arrowDamageLikeJava(deps, arrow, 190, small); got != arrowItem.DmgSmall {
		t.Errorf("有箭時用箭傷害，got %d", got)
	}
	// 箭的資料不存在
	if got := arrowDamageLikeJava(deps, &world.InvItem{ItemID: 999999999}, 0, small); got != 0 {
		t.Errorf("找不到箭資料應為 0，got %d", got)
	}
}
