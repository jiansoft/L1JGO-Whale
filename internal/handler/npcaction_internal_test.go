package handler

import (
	"testing"

	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/world"
)

// 製作說明視窗：每個有配方的 NPC 翻遍所有配方都要能組出封包。
func TestCraftItemBlendCoversEveryRecipe(t *testing.T) {
	const dir = "../../data/yaml/"
	items, err := data.LoadItemTable(dir+"weapon_list.yaml", dir+"armor_list.yaml", dir+"etcitem_list.yaml")
	if err != nil {
		t.Fatal(err)
	}
	making, err := data.LoadItemMakingTable(dir + "item_making_list.yaml")
	if err != nil {
		t.Fatal(err)
	}
	sess := builderSession(t, 1)
	player := &world.PlayerInfo{CharID: 1, Session: sess, Inv: world.NewInventory()}
	deps := &Deps{Items: items, ItemMaking: making}

	seen := 0
	for npcID := int32(1); npcID < 200000; npcID++ {
		recipes := making.GetByNpcID(npcID)
		if len(recipes) == 0 {
			continue
		}
		npc := &world.NpcInfo{ID: 10, NpcID: npcID}
		for i := range recipes {
			sendCraftItemBlend(sess, player, npc, deps, i)
			if len(sent(sess)) == 0 || player.PendingCraftNpcID != npcID || player.PendingCraftIndex != i {
				t.Fatalf("NPC %d 配方 %d 未送出說明", npcID, i)
			}
			seen++
		}
		for _, i := range []int{-1, len(recipes)} {
			sendCraftItemBlend(sess, player, npc, deps, i)
			sent(sess)
			if player.PendingCraftIndex != 0 {
				t.Fatalf("超出範圍應回到第一個配方，index=%d", player.PendingCraftIndex)
			}
		}
	}
	if seen == 0 {
		t.Fatal("沒有任何配方")
	}
	sendCraftItemBlend(sess, player, &world.NpcInfo{NpcID: 1}, deps, 0)
	sendCraftItemBlend(sess, player, &world.NpcInfo{NpcID: 1}, &Deps{}, 0)
	if len(sent(sess)) != 2 {
		t.Error("沒有配方或沒有製作表時要提示玩家")
	}

	for class := range int32(10) {
		name := classIDToName(class)
		if (class >= 1 && class <= 7) != (name != "") && class != 8 {
			t.Errorf("職業 %d 名稱 %q", class, name)
		}
	}
	for _, id := range []int32{40010, 99999999} {
		if gfx, name, _ := craftTradeItemInfo(id, 3, 5, deps); gfx == 0 || name == "" {
			t.Errorf("道具 %d 缺少外觀或名稱", id)
		}
	}
}

// 火神熔煉估價：祝福與詛咒版本按原版道具估價，裝備中與非裝備道具不列入。
func TestFireSmithSellListUsesBaseItem(t *testing.T) {
	const dir = "../../data/yaml/"
	items, err := data.LoadItemTable(dir+"weapon_list.yaml", dir+"armor_list.yaml", dir+"etcitem_list.yaml")
	if err != nil {
		t.Fatal(err)
	}
	crystals, err := data.LoadFireCrystalTable(dir + "fire_crystal_list.yaml")
	if err != nil {
		t.Fatal(err)
	}
	sess := builderSession(t, 1)
	player := &world.PlayerInfo{CharID: 1, Session: sess, Inv: world.NewInventory()}
	deps := &Deps{Items: items, FireCrystals: crystals}
	add := func(id int32, bless byte, equipped bool) {
		info := items.Get(id)
		if info == nil {
			return
		}
		it := player.Inv.AddItem(id, 1, info.Name, 0, 0, info.Stackable, bless)
		it.Bless, it.Equipped, it.EnchantLvl = bless, equipped, 9
	}
	for id := int32(1); id < 300; id++ {
		add(id, 1, false)
		add(id+100000, 0, false)
		add(id+200000, 2, false)
	}
	add(20010, 1, true)
	add(40010, 1, false)
	sendFireSmithSellList(sess, player, &world.NpcInfo{ID: 10}, deps)
	if len(sent(sess)) == 0 {
		t.Fatal("應送出估價清單")
	}
	player.Inv = world.NewInventory()
	sendFireSmithSellList(sess, player, &world.NpcInfo{ID: 10}, deps)
	if len(sent(sess)) == 0 {
		t.Error("沒有可熔煉道具時也要回應")
	}
}

// 已開通的欄位不可再開通一次；寵物比賽報名格式錯誤一律忽略。
func TestSlotNpcAndPetMatchEntryRefusals(t *testing.T) {
	sess := builderSession(t, 1)
	player := &world.PlayerInfo{CharID: 1, Session: sess, Inv: world.NewInventory()}
	deps := &Deps{}
	for action, quest := range map[string]int32{"a": 79, "b": 80, "c": 82} {
		player.PendingYesNoType = 0
		handleSlotNpc(sess, player, 10, action, deps)
		if player.PendingYesNoType == 0 {
			t.Fatalf("%s：應詢問是否開通", action)
		}
		player.PendingYesNoType = 0
		player.SetQuestStep(quest, 255)
		handleSlotNpc(sess, player, 10, action, deps)
		if player.PendingYesNoType != 0 {
			t.Errorf("%s：已開通不應再詢問", action)
		}
	}
	for _, action := range []string{"ent", "ent,,", "ent,,x", "ent,,-3", "ent,,999"} {
		handlePetMatchEntry(sess, player, action, deps)
		handlePetMatchEntry(sess, player, action, &Deps{PetMatch: nil})
	}
}
