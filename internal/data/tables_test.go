package data

// 用 repo 內的正式資料載入每一張表，確認索引查得回自己。
// 資料檔壞掉或欄位改名時，這裡會先失敗。

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

const yamlDir = "../../data/yaml"

func load[T any](t *testing.T, fn func(string) (T, error), file string) T {
	t.Helper()
	v, err := fn(filepath.Join(yamlDir, file))
	if err != nil {
		t.Fatalf("%s: %v", file, err)
	}
	return v
}

// eachKey 要求表非空，且每個索引鍵都查得到東西。
func eachKey[K comparable, V any](t *testing.T, name string, index map[K]V, count int, found func(K) bool) {
	t.Helper()
	if len(index) == 0 || count == 0 {
		t.Fatalf("%s 是空的", name)
	}
	for k := range index {
		if !found(k) {
			t.Fatalf("%s 查不到鍵 %v", name, k)
		}
	}
}

// 每個 Load 函式遇到不存在或格式錯誤的檔案都要回報錯誤。
func TestLoadersRejectBadFiles(t *testing.T) {
	bad := filepath.Join(t.TempDir(), "bad.yaml")
	if err := os.WriteFile(bad, []byte("\tnot: [yaml"), 0o600); err != nil {
		t.Fatal(err)
	}
	loaders := map[string]func(string) error{
		"armorset":    func(p string) error { _, err := LoadArmorSetTable(p); return err },
		"boss":        func(p string) error { _, err := LoadBossSpawnTable(p, time.Now()); return err },
		"bufficon":    func(p string) error { _, err := LoadBuffIconTable(p); return err },
		"castle":      func(p string) error { _, err := LoadCastleTable(p); return err },
		"doll":        func(p string) error { _, err := LoadDollTable(p); return err },
		"doorgfx":     func(p string) error { _, err := LoadDoorTable(p, p); return err },
		"doorspawn":   func(p string) error { _, err := LoadDoorTable(filepath.Join(yamlDir, "door_gfx.yaml"), p); return err },
		"drop":        func(p string) error { _, err := LoadDropTable(p); return err },
		"firecrystal": func(p string) error { _, err := LoadFireCrystalTable(p); return err },
		"firesmith":   func(p string) error { _, err := LoadFireSmithRecipeTable(p); return err },
		"relocation":  func(p string) error { _, err := LoadLoginRelocationTable(p); return err },
		"hierarch":    func(p string) error { _, err := LoadHierarchTable(p); return err },
		"house":       func(p string) error { _, err := LoadHouseTable(p); return err },
		"town":        func(p string) error { _, err := LoadTownTable(p); return err },
		"item":        func(p string) error { _, err := LoadItemTable(p, p, p); return err },
		"itemarmor": func(p string) error {
			_, err := LoadItemTable(filepath.Join(yamlDir, "weapon_list.yaml"), p, p)
			return err
		},
		"itemetc": func(p string) error {
			_, err := LoadItemTable(filepath.Join(yamlDir, "weapon_list.yaml"), filepath.Join(yamlDir, "armor_list.yaml"), p)
			return err
		},
		"itempower":    func(p string) error { _, err := LoadItemPowerTable(p); return err },
		"itembox":      func(p string) error { _, err := LoadItemBoxTable(p); return err },
		"itemmaking":   func(p string) error { _, err := LoadItemMakingTable(p); return err },
		"itemupgrade":  func(p string) error { _, err := LoadItemUpgradeTable(p); return err },
		"itemvip":      func(p string) error { _, err := LoadItemVIPTable(p); return err },
		"map":          func(p string) error { _, err := LoadMapData(p, "../../map"); return err },
		"mobgroup":     func(p string) error { _, err := LoadMobGroupTable(p); return err },
		"mobskill":     func(p string) error { _, err := LoadMobSkillTable(p); return err },
		"npc":          func(p string) error { _, err := LoadNpcTable(p); return err },
		"spawn":        func(p string) error { _, err := LoadSpawnList(p); return err },
		"lightspawn":   func(p string) error { _, err := LoadLightSpawnList(p); return err },
		"npcaction":    func(p string) error { _, err := LoadNpcActionTable(p); return err },
		"teleport":     func(p string) error { _, err := LoadTeleportTable(p); return err },
		"teleporthtml": func(p string) error { _, err := LoadTeleportHtmlTable(p); return err },
		"npcchat":      func(p string) error { _, err := LoadNpcChatTable(p); return err },
		"npcservice":   func(p string) error { _, err := LoadNpcServiceTable(p); return err },
		"petitem":      func(p string) error { _, err := LoadPetItemTable(p); return err },
		"pettype":      func(p string) error { _, err := LoadPetTypeTable(p); return err },
		"polymorph":    func(p string) error { _, err := LoadPolymorphTable(p); return err },
		"portal":       func(p string) error { _, err := LoadPortalTable(p); return err },
		"randomportal": func(p string) error { _, err := LoadRandomPortalTable(p); return err },
		"quest":        func(p string) error { _, err := LoadQuestTable(p); return err },
		"dungeon":      func(p string) error { _, err := LoadDungeonTable(p); return err },
		"resolvent":    func(p string) error { _, err := LoadResolventTable(p); return err },
		"shop":         func(p string) error { _, err := LoadShopTable(p); return err },
		"skill":        func(p string) error { _, err := LoadSkillTable(p); return err },
		"spellbook":    func(p string) error { _, err := LoadSpellbookReqTable(p); return err },
		"spr":          func(p string) error { _, err := LoadSprTable(p); return err },
		"teleportpage": func(p string) error { _, err := LoadTeleportPageTable(p); return err },
		"timespawn":    func(p string) error { _, err := LoadTimeSpawns(p); return err },
		"wargift":      func(p string) error { _, err := LoadWarGiftTable(p); return err },
		"weaponskill":  func(p string) error { _, err := LoadWeaponSkillTable(p); return err },
	}
	for name, fn := range loaders {
		t.Run(name, func(t *testing.T) {
			if err := fn(bad); err == nil {
				t.Error("格式錯誤的檔案應回報錯誤")
			}
			// 不存在的檔案：回報錯誤；少數可省略的表則回傳空表
			missing := filepath.Join(t.TempDir(), "missing.yaml")
			optional := name == "itemupgrade" || name == "mobgroup" || name == "npcchat" || name == "itembox" || name == "itemvip"
			if err := fn(missing); (err == nil) != optional {
				t.Errorf("不存在的檔案：err=%v", err)
			}
		})
	}
}

func TestItemRelatedTables(t *testing.T) {
	items, err := LoadItemTable(filepath.Join(yamlDir, "weapon_list.yaml"),
		filepath.Join(yamlDir, "armor_list.yaml"), filepath.Join(yamlDir, "etcitem_list.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	eachKey(t, "item", items.items, items.Count(), func(k int32) bool { return items.Get(k) != nil })
	sword := items.Get(1)
	if len(items.FindByName(sword.Name)) == 0 || len(items.FindByName("絕對不存在的道具名稱")) != 0 {
		t.Fatal("FindByName 結果不對")
	}
	if MaterialToID("不存在的材質") != MaterialToID("") {
		t.Fatal("未知材質應一律對到同一個預設值")
	}

	sets := load(t, LoadArmorSetTable, "armor_set_list.yaml")
	eachKey(t, "armorset", sets.byID, sets.Count(), func(k int) bool { return sets.GetByID(k) != nil })
	eachKey(t, "armorset byItem", sets.byItem, 1, func(k int32) bool { return len(sets.GetSetsForItem(k)) > 0 })
	if (&ArmorSet{}).HasStatBonus() || !(&ArmorSet{DefEarth: 1}).HasStatBonus() {
		t.Fatal("HasStatBonus 判斷錯誤")
	}

	drops := load(t, LoadDropTable, "drop_list.yaml")
	eachKey(t, "drop", drops.drops, drops.Count(), func(k int32) bool { return len(drops.Get(k)) > 0 })

	boxes := load(t, LoadItemBoxTable, "item_box.yaml")
	if boxes.Count() != len(boxes.boxMap)+len(boxes.allMap)+len(boxes.keyMap) || boxes.Count() == 0 {
		t.Fatal("寶箱數量不對")
	}
	for id, list := range boxes.boxMap {
		got := boxes.RollBox(id)
		if got == nil || len(boxes.GetBox(id)) != len(list) {
			t.Fatalf("隨機寶箱 %d 抽不出東西", id)
		}
	}
	for id := range boxes.allMap {
		if len(boxes.GetBoxAll(id)) == 0 {
			t.Fatalf("全給寶箱 %d 是空的", id)
		}
	}
	for id := range boxes.keyMap {
		if len(boxes.GetBoxKey(id)) == 0 {
			t.Fatalf("鑰匙寶箱 %d 是空的", id)
		}
	}
	if boxes.RollBox(-1) != nil {
		t.Fatal("不存在的寶箱應回傳 nil")
	}
	// 機率極低時最後仍要給一個
	rare := &ItemBoxTable{boxMap: map[int32][]BoxItem{1: {{Random: 0, RandomInt: 1000}}, 2: {{Random: 20000, RandomInt: 1 << 30}}}}
	if rare.RollBox(1) == nil || rare.RollBox(2) == nil {
		t.Fatal("抽不中時應隨機給一個")
	}

	making := load(t, LoadItemMakingTable, "item_making_list.yaml")
	eachKey(t, "making", making.byAction, making.Count(), func(k string) bool { return making.Get(k) != nil })
	for npcID, recipes := range making.byNpcID {
		if len(making.GetByNpcID(npcID)) != len(recipes) || making.GetByNpcIndex(npcID, 0) == nil {
			t.Fatalf("NPC %d 配方查詢錯誤", npcID)
		}
		if making.GetByNpcIndex(npcID, -1) != nil || making.GetByNpcIndex(npcID, len(recipes)) != nil {
			t.Fatalf("NPC %d 超出範圍應回傳 nil", npcID)
		}
		making.GetByNpcAction(npcID, "A")
		making.GetByNpcAction(npcID, "不存在")
	}

	upgrade := load(t, LoadItemUpgradeTable, "item_upgrade.yaml")
	eachKey(t, "upgrade", upgrade.byAction, upgrade.Count(), func(k upgradeKey) bool { return upgrade.Get(k.NpcID, k.ActionID) != nil })

	vip := load(t, LoadItemVIPTable, "item_vip.yaml")
	for id := range vip.byItemID {
		if vip.Get(id) == nil {
			t.Fatalf("VIP %d 查不到", id)
		}
	}
	_ = vip.Count()

	power := load(t, LoadItemPowerTable, "item_power.yaml")
	total2 := 0
	for id, rules := range power.byItem {
		total2 += len(rules)
		for _, r := range rules {
			if r.ItemID != id || !strings.HasPrefix(r.String(), "ItemPower{") {
				t.Fatalf("強化加成規則錯誤 %v", r)
			}
		}
		if items.Get(id) == nil {
			t.Logf("item_power 指向不存在的道具 %d", id)
		}
		if len(power.Get(id)) != len(rules) {
			t.Fatalf("道具 %d 規則查詢錯誤", id)
		}
	}
	if power.Count() != total2 || power.ItemCount() != len(power.byItem) {
		t.Fatal("強化加成數量不對")
	}
	full := (&ItemPowerRule{ItemID: 1, Stat: ItemPowerStatHP, PerEnchant: 2, MinEnchant: 3, EnchantOffset: 4, Note: "n"}).String()
	if full != `ItemPower{id=1 stat=HP per=2 minE=3 offset=4 note="n"}` {
		t.Fatalf("String=%s", full)
	}
	for _, bad := range []ItemPowerRule{{}, {ItemID: 1, Stat: "X"}, {ItemID: 1, Stat: ItemPowerStatHP},
		{ItemID: 1, Stat: ItemPowerStatHP, PerEnchant: 1, MinEnchant: -1}} {
		if validateItemPowerRule(&bad) == nil {
			t.Fatalf("應驗證失敗 %+v", bad)
		}
	}
	var nilPower *ItemPowerTable
	if nilPower.Get(1) != nil || nilPower.Count() != 0 || nilPower.ItemCount() != 0 {
		t.Fatal("nil 表應安全回傳零值")
	}

	crystal := load(t, LoadFireCrystalTable, "fire_crystal_list.yaml")
	eachKey(t, "firecrystal", crystal.byItemID, crystal.Count(), func(k int32) bool { return crystal.Get(k) != nil })
	if !crystal.IsFireSmithNpc(crystal.fireSmithID) || crystal.IsFireSmithNpc(crystal.fireSmithID+1) {
		t.Fatal("IsFireSmithNpc 判斷錯誤")
	}
	var nilCrystal *FireCrystalTable
	if nilCrystal.Get(1) != nil || nilCrystal.IsFireSmithNpc(1) || nilCrystal.Count() != 0 {
		t.Fatal("nil 表應安全回傳零值")
	}

	recipes := load(t, LoadFireSmithRecipeTable, "firesmith_recipe_list.yaml")
	eachKey(t, "firesmith", recipes.byActionID, recipes.Count(), func(k int32) bool { return recipes.Get(k) != nil })

	resolvent := load(t, LoadResolventTable, "resolvent_list.yaml")
	eachKey(t, "resolvent", resolvent.byItemID, resolvent.Count(), func(k int32) bool { return resolvent.CrystalCount(k) != 0 })

	hierarch := load(t, LoadHierarchTable, "hierarchs.yaml")
	eachKey(t, "hierarch", hierarch.defs, hierarch.Count(), func(k int32) bool { return hierarch.Get(k) != nil })

	dolls := load(t, LoadDollTable, "dolls.yaml")
	eachKey(t, "doll", dolls.dolls, dolls.Count(), func(k int32) bool { return dolls.Get(k) != nil })

	beginner, err := LoadBeginnerItemTable(filepath.Join(yamlDir, "beginner_items.yaml"), items)
	if err != nil {
		t.Fatal(err)
	}
	total := 0
	for class := range int16(7) {
		total += len(beginner.ForClass(class))
	}
	if total == 0 {
		t.Fatal("初始道具是空的")
	}
	ticket := RaceTicketID(3, 2)
	if round, runner, ok := RaceTicketOf(ticket); !ok || round != 3 || runner != 2 {
		t.Fatalf("票券編號解碼錯誤 round=%d runner=%d ok=%v", round, runner, ok)
	}
	if _, _, ok := RaceTicketOf(1); ok || items.Get(ticket) == nil {
		t.Fatal("一般道具不是票券；票券應可由道具表查到")
	}
}

func TestFireCrystalCount(t *testing.T) {
	e := &FireCrystalEntry{}
	for i := range e.EnchantLevels {
		e.EnchantLevels[i] = int32(i * 10)
	}
	for _, tt := range []struct{ enchant, category, safe, want int }{
		{-1, 1, 6, 0}, {99, 1, 6, 140}, {14, 2, 4, 120}, {9, 2, 0, 30}, {9, 2, -1, 0}, {9, 2, 2, 90},
	} {
		if got := e.GetCrystalCount(tt.enchant, tt.category, tt.safe); got != int32(tt.want) {
			t.Errorf("enchant=%d category=%d safe=%d → %d want %d", tt.enchant, tt.category, tt.safe, got, tt.want)
		}
	}
}

func TestNpcRelatedTables(t *testing.T) {
	npcs := load(t, LoadNpcTable, "npc_list.yaml")
	eachKey(t, "npc", npcs.templates, npcs.Count(), func(k int32) bool {
		npcs.Get(k).EffectiveTurnUndeadable()
		return npcs.Get(k) != nil
	})
	if len(load(t, LoadSpawnList, "spawn_list.yaml")) == 0 || len(load(t, LoadLightSpawnList, "light_spawn_list.yaml")) == 0 {
		t.Fatal("重生清單是空的")
	}
	if len(load(t, LoadTimeSpawns, "time_spawn.yaml")) == 0 {
		t.Fatal("時段重生是空的")
	}
	if _, err := LoadBossSpawnTable(filepath.Join(yamlDir, "boss_spawn.yaml"), time.Now()); err != nil {
		t.Fatal(err)
	}

	actions := load(t, LoadNpcActionTable, "npc_action_list.yaml")
	eachKey(t, "action", actions.actions, actions.Count(), func(k int32) bool { return actions.Get(k) != nil })

	teleport := load(t, LoadTeleportTable, "teleport_list.yaml")
	eachKey(t, "teleport", teleport.dests, teleport.Count(), func(k teleportKey) bool { return teleport.Get(k.npcID, k.action) != nil })

	html := load(t, LoadTeleportHtmlTable, "teleport_html.yaml")
	eachKey(t, "teleportHtml", html.entries, html.Count(), func(k teleportKey) bool { return html.Get(k.npcID, k.action) != nil })

	chat := load(t, LoadNpcChatTable, "npc_chat.yaml")
	eachKey(t, "chat", chat.byKey, chat.Count(), func(k npcChatKey) bool {
		c := chat.Get(k.NpcID, k.ChatTiming)
		c.ChatIDs()
		return c != nil
	})

	service := load(t, LoadNpcServiceTable, "npc_services.yaml")
	eachKey(t, "healer", service.healers, service.Count(), func(k int32) bool { return service.GetHealer(k) != nil })
	for action := range service.polyForms {
		if service.GetPolyForm(action) == 0 {
			t.Fatalf("變身服務 %s 查不到", action)
		}
	}
	_, _, _, _, _ = service.Cancel(), service.Haste(), service.WeaponEnchant(), service.ArmorEnchant(), service.Polymorph()

	shop := load(t, LoadShopTable, "shop_list.yaml")
	eachKey(t, "shop", shop.shops, shop.Count(), func(k int32) bool { return shop.Get(k) != nil })

	quests := load(t, LoadQuestTable, "quests.yaml")
	eachKey(t, "quest", quests.templates, quests.Count(), func(k int32) bool { return quests.GetQuest(k) != nil })
	dungeons := load(t, LoadDungeonTable, "quest_dungeons.yaml")
	if dungeons.Count() != len(dungeons.All()) {
		t.Fatal("副本數量不一致")
	}
	for _, d := range dungeons.All() {
		if dungeons.Get(d.ID) != d || !dungeons.IsDungeonMap(d.MapID) {
			t.Fatalf("副本 %d 查詢錯誤", d.ID)
		}
	}
	if dungeons.IsDungeonMap(-1) {
		t.Fatal("-1 不是副本地圖")
	}

	groups := load(t, LoadMobGroupTable, "mobgroup_list.yaml")
	eachKey(t, "mobgroup", groups.byID, groups.Count(), func(k int32) bool { return groups.Get(k) != nil })

	mobSkills := load(t, LoadMobSkillTable, "mob_skill_list.yaml")
	if mobSkills.Count() == 0 {
		t.Fatal("怪物技能是空的")
	}

	pets := load(t, LoadPetTypeTable, "pet_types.yaml")
	eachKey(t, "pet", pets.types, pets.Count(), func(k int32) bool {
		p := pets.Get(k)
		p.CanTame()
		p.CanEvolve()
		for level := range 60 {
			p.LevelUpMsgID(level)
		}
		return p != nil
	})
	petItems := load(t, LoadPetItemTable, "pet_items.yaml")
	eachKey(t, "petitem", petItems.items, petItems.Count(), func(k int32) bool {
		p := petItems.Get(k)
		return p.IsWeapon() != p.IsArmor()
	})

	cn, err := LoadShopCn("../../data")
	if err != nil {
		t.Fatal(err)
	}
	for npcID := range cn.byNpcID {
		for _, it := range cn.Get(npcID) {
			if !cn.IsCnItem(it.ItemID) {
				t.Fatalf("商城道具 %d 未標記", it.ItemID)
			}
			cn.GetRecyclePrice(it.ItemID)
		}
	}
	var nilCn *ShopCnTable
	if nilCn.Get(1) != nil || nilCn.IsCnItem(1) || nilCn.GetRecyclePrice(1) != 0 {
		t.Fatal("nil 表應安全回傳零值")
	}

	powerShop, err := LoadPowerItems("../../data")
	if err != nil {
		t.Fatal(err)
	}
	for npcID := range powerShop.byNpcID {
		if len(powerShop.Get(npcID)) == 0 {
			t.Fatalf("強化商店 %d 是空的", npcID)
		}
	}
}

func TestCnRecyclePrice(t *testing.T) {
	for _, tt := range []struct {
		buy, sell, pack, want int32
	}{
		{buy: 50, sell: 100, pack: 0, want: 50},
		{buy: 50, sell: 100, pack: 10, want: 5},
		{buy: 50, sell: 1, pack: 10, want: 0},
		{sell: 100, pack: 0, want: 50},
		{sell: 100, pack: 10, want: 5},
		{sell: 1, pack: 10, want: 0},
		{want: 0},
	} {
		item := &ShopCnItem{PurchasingPrice: tt.buy, SellingPrice: tt.sell, PackCount: tt.pack}
		if got := calcCnRecyclePrice(item); got != tt.want {
			t.Errorf("%+v → %d want %d", tt, got, tt.want)
		}
	}
}

func TestWorldTables(t *testing.T) {
	castles := load(t, LoadCastleTable, "castles.yaml")
	eachKey(t, "castle", castles.byID, castles.Count(), func(k int32) bool { return castles.Get(k) != nil })
	if len(castles.All()) != castles.Count() {
		t.Fatal("All 數量不對")
	}
	for _, c := range castles.byID {
		a := c.WarArea
		x, y := (a.X1+a.X2)/2, (a.Y1+a.Y2)/2
		if !castles.CheckInWarArea(c.ID, x, y, a.Map) || !castles.CheckInWarAreaOrInner(c.ID, x, y, a.Map) {
			t.Fatalf("城堡 %d 中心點應在戰區", c.ID)
		}
		if c.InnerMap != 0 && !castles.CheckInWarAreaOrInner(c.ID, 0, 0, c.InnerMap) {
			t.Fatalf("城堡 %d 內城地圖應算戰區", c.ID)
		}
		if castles.GetCastleIDByArea(x, y, a.Map) == 0 {
			t.Fatalf("城堡 %d 依座標查不到", c.ID)
		}
		if c.InnerMap != 0 && castles.GetCastleIDByArea(0, 0, c.InnerMap) == 0 {
			t.Fatalf("城堡 %d 依內城查不到", c.ID)
		}
	}
	// 重放的塔要和開機時放的塔在同一格
	placed := map[CastlePoint]bool{}
	for _, sp := range load(t, LoadSpawnList, "spawn_list.yaml") {
		if sp.NpcID == 81111 || sp.NpcID >= 81190 && sp.NpcID <= 81193 {
			placed[CastlePoint{X: sp.X, Y: sp.Y, Map: sp.MapID}] = true
		}
	}
	for _, c := range castles.byID {
		towers := []CastlePoint{c.Tower}
		for _, sub := range c.SubTowers {
			towers = append(towers, CastlePoint{X: sub.X, Y: sub.Y, Map: sub.Map})
		}
		for _, pt := range towers {
			if !placed[pt] || castles.GetCastleIDByArea(pt.X, pt.Y, pt.Map) != c.ID {
				t.Fatalf("%s的守護塔位置 %+v 不對", c.Name, pt)
			}
		}
	}
	towns := load(t, LoadTownTable, "town_list.yaml")
	for _, town := range towns.towns { // 每個村莊的商店都要有城堡收稅
		if castles.Get(castles.GetCastleIDByTown(town.ID)) == nil {
			t.Fatalf("%s沒有城堡", town.Name)
		}
	}
	if len(castles.townCastleMap) != towns.Count() {
		t.Fatalf("城堡對應到不存在的村莊：%v", castles.townCastleMap)
	}
	shops := load(t, LoadNpcTable, "npc_list.yaml")
	for npcID, castleID := range castles.shopCastleMap {
		if castles.Get(castleID) == nil || towns.ByShop(npcID) != nil || shops.Get(npcID) == nil {
			t.Fatalf("商人 %d 的城堡 %d 不對", npcID, castleID)
		}
	}
	if castles.CheckInWarArea(-1, 0, 0, 0) || castles.CheckInWarAreaOrInner(-1, 0, 0, 0) || castles.GetCastleIDByArea(0, 0, -1) != 0 {
		t.Fatal("不存在的城堡應回傳否")
	}

	gifts := load(t, LoadWarGiftTable, "castle_war_gifts.yaml")
	eachKey(t, "wargift", gifts.byCastle, gifts.Count(), func(k int32) bool { return gifts.GetByCastle(k) != nil })

	doors, err := LoadDoorTable(filepath.Join(yamlDir, "door_gfx.yaml"), filepath.Join(yamlDir, "door_spawn.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	eachKey(t, "door", doors.gfxByID, doors.Count(), func(k int32) bool { return doors.GetGfx(k) != nil })
	if len(doors.Spawns()) != doors.Count() {
		t.Fatal("門的重生數量不一致")
	}

	houses := load(t, LoadHouseTable, "house_list.yaml")
	eachKey(t, "house", houses.byID, houses.Count(), func(k int32) bool {
		h := houses.Get(k)
		return h != nil && (h.KeeperID == 0 || houses.GetByKeeper(h.KeeperID) != nil)
	})
	for _, h := range houses.byID {
		if h.X1 != 0 && (houses.FindHouseAt(h.X1, h.Y1, h.MapID) == nil || !h.IsInBounds(h.X2, h.Y2, h.MapID) || h.IsInBounds(h.X1, h.Y1, -1)) {
			t.Fatalf("小屋 %d 範圍判斷錯誤", h.HouseID)
		}
		if h.BasementMapID != 0 && !h.IsInBounds(0, 0, h.BasementMapID) {
			t.Fatalf("小屋 %d 地下盟屋判斷錯誤", h.HouseID)
		}
		houses.IsHouseMap(h.BasementMapID)
	}
	if houses.FindHouseAt(0, 0, -1) != nil {
		t.Fatal("地圖外不應有小屋")
	}

	portals := load(t, LoadPortalTable, "portal_list.yaml")
	eachKey(t, "portal", portals.portals, portals.Count(), func(k portalKey) bool { return portals.Get(k.x, k.y, k.mapID) != nil })
	random := load(t, LoadRandomPortalTable, "portal_random_list.yaml")
	eachKey(t, "randomportal", random.portals, random.Count(), func(k portalKey) bool { return random.Get(k.x, k.y, k.mapID) != nil })

	reloc := load(t, LoadLoginRelocationTable, "getback_restart.yaml")
	eachKey(t, "relocation", reloc.byArea, 1, func(k int16) bool { _, ok := reloc.Get(k); return ok })
	var nilReloc *LoginRelocationTable
	if _, ok := nilReloc.Get(1); ok {
		t.Fatal("nil 表不應查到東西")
	}

	trap, err := LoadTrapData(yamlDir)
	if err != nil || len(trap.Templates) == 0 || len(trap.Spawns) == 0 {
		t.Fatalf("陷阱資料載入失敗 err=%v", err)
	}
	if _, err := LoadTrapData(t.TempDir()); err == nil {
		t.Log("缺少陷阱檔案時視為沒有陷阱")
	}

	// 正式資料沒有分頁傳送 NPC，用小檔案驗證
	pagePath := filepath.Join(t.TempDir(), "pages.yaml")
	if err := os.WriteFile(pagePath, []byte("npc_ids: [5]\ncategories:\n  b: [{name: 乙}]\n  a: [{name: 甲}, {name: 丙}]\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	pages, err := LoadTeleportPageTable(pagePath)
	if err != nil {
		t.Fatal(err)
	}
	if pages.Count() != 3 || !slices.Equal(pages.Categories(), []string{"a", "b"}) || len(pages.GetCategory("a")) != 2 {
		t.Fatalf("分頁傳送索引錯誤 %v", pages.Categories())
	}
	if !pages.IsPageTeleportNpc(5) || pages.IsPageTeleportNpc(6) {
		t.Fatal("分頁傳送 NPC 判斷錯誤")
	}
}

func TestSkillAndSpriteTables(t *testing.T) {
	skills := load(t, LoadSkillTable, "skill_list.yaml")
	eachKey(t, "skill", skills.skills, skills.Count(), func(k int32) bool { return skills.Get(k) != nil })
	if len(skills.All()) != skills.Count() || skills.GetByName(skills.Get(1).Name) == nil {
		t.Fatal("技能查詢錯誤")
	}

	icons := load(t, LoadBuffIconTable, "buff_icon_map.yaml")
	eachKey(t, "bufficon", icons.icons, icons.Count(), func(k int32) bool { return icons.Get(k) != nil })

	books := load(t, LoadSpellbookReqTable, "spellbook_level_req.yaml")
	if books.Count() == 0 {
		t.Fatal("法書等級表是空的")
	}
	// 王族 L1 魔法書需 10 級；法師 4 級；不在任何區間回 0
	if books.GetLevelReq(0, 45000) != 10 || books.GetLevelReq(3, 45007) != 4 || books.GetLevelReq(1, 45008) != 0 || books.GetLevelReq(0, -1) != 0 {
		t.Fatal("法書需求等級錯誤")
	}

	weapons := load(t, LoadWeaponSkillTable, "weapon_skill.yaml")
	eachKey(t, "weaponskill", weapons.skills, weapons.Count(), func(k int32) bool { return weapons.Get(k) != nil })

	polys := load(t, LoadPolymorphTable, "polymorph_list.yaml")
	eachKey(t, "polymorph", polys.byID, polys.Count(), func(k int32) bool {
		p := polys.GetByID(k)
		return p != nil && polys.GetByName(p.Name) != nil
	})

	spr := load(t, LoadSprTable, "spr_action.yaml")
	if spr.Count() == 0 {
		t.Fatal("動作表是空的")
	}
	for id := range spr.data {
		for act := range 100 {
			spr.GetSprSpeed(id, act)
		}
		spr.GetDirSpellSpeed(id)
		spr.GetNodirSpellSpeed(id)
		spr.GetSpecialSpeed(id, ActThink)
		break
	}
	if spr.GetAttackSpeed(-1, 1)+spr.GetMoveSpeed(-1, 0)+spr.GetDirSpellSpeed(-1)+spr.GetNodirSpellSpeed(-1)+spr.GetSpecialSpeed(-1, ActThink) != 0 {
		t.Fatal("不存在的圖形應回傳 0")
	}
}

func TestPolymorphRules(t *testing.T) {
	p := &PolymorphInfo{Cause: 1}
	if p.IsWeaponEquipable("不存在") || p.IsWeaponEquipable("sword") {
		t.Fatal("沒有任何武器旗標時不可裝備")
	}
	for weapon, flag := range weaponTypeToFlag {
		if !(&PolymorphInfo{WeaponEquip: flag}).IsWeaponEquipable(weapon) {
			t.Errorf("%s 應可裝備", weapon)
		}
	}
	for armor, flag := range armorTypeToFlag {
		if !(&PolymorphInfo{ArmorEquip: flag}).IsArmorEquipable(armor) || p.IsArmorEquipable(armor) {
			t.Errorf("%s 旗標判斷錯誤", armor)
		}
	}
	if !p.IsArmorEquipable("rune2") {
		t.Error("未列入的部位預設可裝備")
	}
	if !p.IsMatchCause(0) || !p.IsMatchCause(1) || p.IsMatchCause(2) {
		t.Error("變身原因判斷錯誤")
	}
}

func TestMapData(t *testing.T) {
	maps, err := LoadMapData(filepath.Join(yamlDir, "map_list.yaml"), "../../map")
	if err != nil {
		t.Fatal(err)
	}
	if maps.Count() == 0 {
		t.Skip("沒有地圖圖塊檔")
	}
	info := maps.GetInfo(4)
	if info == nil || maps.GetInfo(-1) != nil {
		t.Fatal("地圖資訊查詢錯誤")
	}
	// 掃過王城附近一塊區域，各方向與區域判斷互相一致
	passable := 0
	for x := int32(33060); x < 33110; x++ {
		for y := int32(33370); y < 33420; y++ {
			zones := 0
			for _, in := range []bool{maps.IsSafetyZone(4, x, y), maps.IsCombatZone(4, x, y), maps.IsNormalZone(4, x, y)} {
				if in {
					zones++
				}
			}
			if zones > 1 {
				t.Fatalf("(%d,%d) 同時屬於多種區域", x, y)
			}
			maps.IsPassablePoint(4, x, y)
			for h := range 8 {
				if maps.IsPassable(4, x, y, h) {
					passable++
					if !maps.IsPassableIgnoreOccupant(4, x, y, h) {
						t.Fatalf("(%d,%d) 方向 %d：忽略佔位時反而不可通行", x, y, h)
					}
				}
				maps.IsArrowPassable(4, x, y, h)
			}
			maps.HasLineOfSight(4, x, y, x+5, y-3)
			maps.HasLineOfSight(4, x, y, x-4, y+6)
		}
	}
	if passable == 0 {
		t.Fatal("王城附近應該走得動")
	}

	// 佔位後不可走入，解除後恢復
	var x, y int32 = -1, -1
	for tx := int32(33060); tx < 33110 && x < 0; tx++ {
		for ty := int32(33370); ty < 33420; ty++ {
			if maps.IsPassable(4, tx, ty, 2) {
				x, y = tx, ty
				break
			}
		}
	}
	maps.SetImpassable(4, x+1, y, true)
	if maps.IsPassable(4, x, y, 2) || !maps.IsPassableIgnoreOccupant(4, x, y, 2) {
		t.Fatal("佔位判斷錯誤")
	}
	maps.SetImpassable(4, x+1, y, false)
	if !maps.IsPassable(4, x, y, 2) {
		t.Fatal("解除佔位後應可通行")
	}

	if maps.IsPassable(4, x, y, -1) || maps.IsPassable(4, x, y, 8) || maps.IsPassableIgnoreOccupant(4, x, y, 9) ||
		maps.IsArrowPassable(4, x, y, -1) || maps.IsInMap(-1, 0, 0) || maps.IsInMap(4, 100, 100) || !maps.IsInMap(4, x, y) {
		t.Fatal("邊界判斷錯誤")
	}
	maps.SetImpassable(-1, 0, 0, true)
	maps.SetImpassable(4, 0, 0, true)
	if !maps.HasLineOfSight(4, x, y, x, y) || maps.HasLineOfSight(-1, 0, 0, 10, 10) {
		t.Fatal("視線判斷錯誤")
	}
}

// 正式資料目前沒有任何任務對話，用小檔案驗證索引。
func TestQuestDialogIndex(t *testing.T) {
	path := filepath.Join(t.TempDir(), "quests.yaml")
	if err := os.WriteFile(path, []byte(`
quests:
  - quest_id: 1
    enabled: true
    min_level: 15
    class_mask: 2
dialogs:
  - npc_id: 100
    quest_id: 1
    dialogs:
      - {step: 0, html_id: start}
      - {step: -1, html_id: other}
    actions:
      - {cmd: accept}
`), 0o600); err != nil {
		t.Fatal(err)
	}
	quests, err := LoadQuestTable(path)
	if err != nil {
		t.Fatal(err)
	}
	if quests.Count() != 1 || quests.DialogCount() != 1 || len(quests.GetNpcDialogs(100)) != 1 {
		t.Fatalf("索引數量錯誤 quests=%d dialogs=%d", quests.Count(), quests.DialogCount())
	}
	d, action := quests.GetNpcAction(100, "accept")
	if action == nil || d.GetDialogHtmlID(0) != "start" || d.GetDialogHtmlID(7) != "other" {
		t.Fatal("對話或動作查詢錯誤")
	}
	if _, missing := quests.GetNpcAction(100, "nope"); missing != nil {
		t.Fatal("不存在的指令應回傳 nil")
	}
	q := quests.GetQuest(1)
	if !q.CanAccept(1, 15) || q.CanAccept(1, 14) || q.CanAccept(2, 15) || (&QuestTemplate{}).CanAccept(0, 99) {
		t.Fatal("接任務條件判斷錯誤")
	}
}

// 正式資料沒有放這幾個選配檔案（或內容是空的），用 fixture 驗證。
func TestOptionalTables(t *testing.T) {
	dir := t.TempDir()
	write := func(name, body string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}

	// 檔案不存在視為空表
	empty := t.TempDir()
	cn, err := LoadShopCn(empty)
	if err != nil || cn.IsCnItem(1) {
		t.Fatalf("缺檔應為空表 err=%v", err)
	}
	shop, err := LoadPowerItems(empty)
	if err != nil || len(shop.Get(1)) != 0 {
		t.Fatalf("缺檔應為空表 err=%v", err)
	}
	missing := filepath.Join(empty, "none.yaml")
	if vip, err := LoadItemVIPTable(missing); err != nil || vip.Count() != 0 {
		t.Fatalf("VIP 缺檔應為空表 err=%v", err)
	}
	if box, err := LoadItemBoxTable(missing); err != nil || box.Count() != 0 {
		t.Fatalf("寶箱缺檔應為空表 err=%v", err)
	}

	// 有內容
	write("shop_cn.yaml", "- npc_id: 7\n  items:\n    - {item_id: 40010, selling_price: 100}\n    - {item_id: 40011}\n")
	cn, err = LoadShopCn(dir)
	if err != nil || len(cn.Get(7)) != 2 || !cn.IsCnItem(40011) || cn.GetRecyclePrice(40010) != 50 || cn.GetRecyclePrice(40011) != 0 {
		t.Fatalf("商城資料錯誤 err=%v", err)
	}
	write("power_items.yaml", "- npc_id: 8\n  items: [{item_id: 1, price: 10, enchant_level: 7}]\n")
	shop, err = LoadPowerItems(dir)
	if err != nil || len(shop.Get(8)) != 1 || shop.Get(8)[0].EnchantLvl != 7 {
		t.Fatalf("強化商店錯誤 err=%v", err)
	}
	var nilShop *PowerItemTable
	if nilShop.Get(8) != nil {
		t.Fatal("nil 表應回傳 nil")
	}
	vip, err := LoadItemVIPTable(write("vip.yaml", "items:\n  - {item_id: 5, add_hp: 100}\n"))
	if err != nil || vip.Count() != 1 || vip.Get(5).AddHP != 100 || vip.Get(6) != nil {
		t.Fatalf("VIP 資料錯誤 err=%v", err)
	}
	box, err := LoadItemBoxTable(write("box.yaml", "items: [{box_item_id: 1}]\nall_items: [{box_item_id: 2}]\nkey_items: [{key_item_id: 3}]\n"))
	if err != nil || box.Count() != 3 || len(box.GetBoxKey(3)) != 1 || len(box.GetBoxAll(2)) != 1 {
		t.Fatalf("寶箱資料錯誤 err=%v", err)
	}
	making, err := LoadItemMakingTable(write("make.yaml", "recipes:\n  - {npc_id: 9, action: a2}\n  - {npc_id: 9, action: B}\n  - {npc_id: 9, action: '?'}\n  - {npc_id: 9, action: A}\n  - {npc_id: 9, action: a1}\n"))
	if err != nil {
		t.Fatal(err)
	}
	var order []string
	for _, r := range making.GetByNpcID(9) {
		order = append(order, r.Action)
	}
	if !slices.Equal(order, []string{"A", "B", "a1", "a2", "?"}) {
		t.Fatalf("配方排序=%v", order)
	}
	if making.GetByNpcAction(9, "B") == nil || making.GetByNpcAction(8, "B") != nil {
		t.Fatal("NPC 配方查詢錯誤")
	}
	var nilMaking *ItemMakingTable
	if nilMaking.Get("A") != nil || nilMaking.GetByNpcAction(9, "A") != nil || nilMaking.GetByNpcID(9) != nil ||
		nilMaking.GetByNpcIndex(9, 0) != nil || nilMaking.Count() != 0 {
		t.Fatal("nil 表應安全回傳零值")
	}
}

func TestDungeonValidation(t *testing.T) {
	area := []int32{1, 1, 2, 2}
	spawn := func(f func(*DungeonSpawn)) []DungeonRound {
		s := DungeonSpawn{NpcID: 1, Count: 1, Area: area}
		f(&s)
		return []DungeonRound{{ID: -1, Spawns: []DungeonSpawn{s}}}
	}
	scene := func(f func(*DungeonScene)) []DungeonScene {
		sc := DungeonScene{Trigger: SceneTriggerOnEnter, Lines: []DungeonSceneLine{{Speaker: SceneSpeakerNpc, Text: "a"}}}
		f(&sc)
		return []DungeonScene{sc}
	}
	bad := map[string]DungeonDef{
		"id":         {MapID: 1},
		"map":        {ID: 1},
		"time":       {ID: 1, MapID: 1, TimeLimit: -2},
		"class":      {ID: 1, MapID: 1, Entry: &DungeonEntrySpec{ClassMask: 128}},
		"dupRound":   {ID: 1, MapID: 1, Rounds: []DungeonRound{{ID: -1}, {ID: -1}}},
		"noTrigger":  {ID: 1, MapID: 1, Rounds: []DungeonRound{{ID: 2}}},
		"badTrigger": {ID: 1, MapID: 1, Rounds: []DungeonRound{{ID: 2, Trigger: "x"}}},
		"noTimer":    {ID: 1, MapID: 1, Rounds: []DungeonRound{{ID: 2, Trigger: RoundTriggerOnTimer}}},
		"npc":        {ID: 1, MapID: 1, Rounds: spawn(func(s *DungeonSpawn) { s.NpcID = 0 })},
		"count":      {ID: 1, MapID: 1, Rounds: spawn(func(s *DungeonSpawn) { s.Count = 0 })},
		"noPosition": {ID: 1, MapID: 1, Rounds: spawn(func(s *DungeonSpawn) { s.Area = nil })},
		"badArea":    {ID: 1, MapID: 1, Rounds: spawn(func(s *DungeonSpawn) { s.Area = []int32{5, 5, 1, 1} })},
		"sceneRound": {ID: 1, MapID: 1, Scenes: scene(func(s *DungeonScene) { s.Trigger, s.Round = SceneTriggerOnRoundClear, 9 })},
		"sceneTimer": {ID: 1, MapID: 1, Scenes: scene(func(s *DungeonScene) { s.Trigger = SceneTriggerOnTimer })},
		"sceneTrig":  {ID: 1, MapID: 1, Scenes: scene(func(s *DungeonScene) { s.Trigger = "x" })},
		"noLines":    {ID: 1, MapID: 1, Scenes: scene(func(s *DungeonScene) { s.Lines = nil })},
		"delay":      {ID: 1, MapID: 1, Scenes: scene(func(s *DungeonScene) { s.Lines[0].Delay = -1 })},
		"speaker":    {ID: 1, MapID: 1, Scenes: scene(func(s *DungeonScene) { s.Lines[0].Speaker = "x" })},
		"text":       {ID: 1, MapID: 1, Scenes: scene(func(s *DungeonScene) { s.Lines[0].Text = "" })},
		"anchor":     {ID: 1, MapID: 1, Scenes: scene(func(s *DungeonScene) { s.AnchorNpc = -1 })},
		"hook":       {ID: 1, MapID: 1, Hooks: &DungeonHookSpec{OnExit: "nofunc"}},
	}
	for name, d := range bad {
		if err := validateDungeon(&d); err == nil {
			t.Errorf("%s 應驗證失敗", name)
		}
	}
	ok := DungeonDef{ID: 1, MapID: 1, Rounds: spawn(func(s *DungeonSpawn) { s.Area, s.Fixed = nil, []int32{3, 3} }),
		Scenes: scene(func(*DungeonScene) {}), Hooks: &DungeonHookSpec{OnEnter: "a.lua#f"}}
	if err := validateDungeon(&ok); err != nil {
		t.Fatal(err)
	}

	// 驗證失敗與重複 id 都要讓載入失敗
	for _, body := range []string{"dungeons: [{id: 0}]", "dungeons: [{id: 1, map_id: 1}, {id: 1, map_id: 2}]"} {
		p := filepath.Join(t.TempDir(), "d.yaml")
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := LoadDungeonTable(p); err == nil {
			t.Errorf("%s 應載入失敗", body)
		}
	}
}

func TestBeginnerItemsValidation(t *testing.T) {
	items := &ItemTable{items: map[int32]*ItemInfo{1: {}}}
	for _, body := range []string{"items: [{item_id: 2, count: 1}]", "items: [{item_id: 1, count: 0}]"} {
		p := filepath.Join(t.TempDir(), "b.yaml")
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := LoadBeginnerItemTable(p, items); err == nil {
			t.Errorf("%s 應載入失敗", body)
		}
	}
	if _, err := LoadBeginnerItemTable("不存在", items); err == nil {
		t.Error("缺檔應回報錯誤")
	}
}
