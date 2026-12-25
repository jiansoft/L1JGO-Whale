package handler_test

// 帶完整資料登入：背包、裝備、技能、書籤、buff、名單與周圍物件都要還原。

import (
	"slices"
	"testing"
	"time"

	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/data/datatest"
	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/net/packet"
	"github.com/l1jgo/server/internal/persist"
	"github.com/l1jgo/server/internal/scripting"
	"github.com/l1jgo/server/internal/system"
	"github.com/l1jgo/server/internal/world"
	"go.uber.org/zap"
)

func TestEnterWorldRestoresEverything(t *testing.T) {
	deps := newServerDeps(t)
	engine := scripting.NewEngine(zap.NewNop())
	deps.Scripting = engine
	db := newFlowDB(t)
	deps.QuestRepo = persist.NewQuestRepo(db)
	deps.BuddyRepo = persist.NewBuddyRepo(db)
	deps.ExcludeRepo = persist.NewExcludeRepo(db)
	deps.CharRepo, deps.ItemRepo, deps.BuffRepo = persist.NewCharacterRepo(db), persist.NewItemRepo(db), persist.NewBuffRepo(db)
	deps.AccountRepo, deps.ClanRepo = persist.NewAccountRepo(db), persist.NewClanRepo(db)
	deps.ItemCreate = system.NewItemCreateSystem(deps)
	deps.Skill = system.NewSkillSystem(deps)
	deps.Skills = must[*data.SkillTable](t)(datatest.Skills())
	deps.Polys = must[*data.PolymorphTable](t)(datatest.Polymorphs())
	deps.Polymorph = system.NewPolymorphSystem(deps)
	deps.ArmorSets = must[*data.ArmorSetTable](t)(data.LoadArmorSetTable("../../data/yaml/armor_set_list.yaml"))
	deps.MapData = must[*data.MapDataTable](t)(data.LoadMapData("../../data/yaml/map_list.yaml", "../../map"))
	deps.Equip = system.NewEquipSystem(deps)
	deps.BuffIcons = must[*data.BuffIconTable](t)(data.LoadBuffIconTable("../../data/yaml/buff_icon_map.yaml"))
	ctx := t.Context()

	if _, err := deps.AccountRepo.Create(ctx, "acc", "pw-123456", "", ""); err != nil {
		t.Fatal(err)
	}
	newRow := func(name string, edit func(*persist.CharacterRow)) *persist.CharacterRow {
		row := &persist.CharacterRow{AccountName: "acc", Name: name, ClassType: 1, Level: 80,
			HP: 900, MaxHP: 1000, MP: 100, MaxMP: 200, X: 33442, Y: 32797, MapID: 4,
			Str: 18, Dex: 18, Con: 18, Wis: 18, Intel: 18, Cha: 18, Food: 100, HighLevel: 80}
		edit(row)
		if err := deps.CharRepo.Create(ctx, row); err != nil {
			t.Fatal(err)
		}
		return row
	}
	row := newRow("勇者", func(r *persist.CharacterRow) { r.Food = 225 })

	// 背包與裝備
	bag := world.NewInventory()
	var equip world.Equipment
	put := func(itemID, count int32) *world.InvItem {
		info := deps.Items.Get(itemID)
		return bag.AddItem(itemID, count, info.Name, info.InvGfx, info.Weight, info.Stackable || itemID == world.AdenaItemID, 1)
	}
	adena := put(world.AdenaItemID, 12345)
	sword := put(35, 1)
	sword.EnchantLvl, sword.Identified, sword.Durability, sword.Equipped = 7, true, 2, true
	sword.AttrEnchantKind, sword.AttrEnchantLevel, sword.RemainTime = 1, 3, 1234
	equip.Set(world.SlotWeapon, sword)
	armor := put(20016, 1)
	armor.Bless, armor.EnchantLvl = 0, 4
	// 火龍窟專用的武器：伺服器在副本進行中關閉時會被存下來
	const dungeonSword = 850
	put(dungeonSword, 1)
	deps.QuestWorld = system.NewQuestWorldSystem(deps.World, must[*data.DungeonTable](t)(data.LoadDungeonTable("../../data/yaml/quest_dungeons.yaml")), deps)
	if err := deps.ItemRepo.SaveInventory(ctx, row.ID, bag, &equip); err != nil {
		t.Fatal(err)
	}

	spells := []int32{1, 4, 5, 43, 87}
	marks := []persist.BookmarkRow{{ID: 1, Name: "家", X: 33000, Y: 33000, MapID: 4}}
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	check(deps.CharRepo.SaveKnownSpells(ctx, row.Name, spells))
	check(deps.CharRepo.SaveBookmarks(ctx, row.Name, marks))
	check(deps.CharRepo.SaveMapTimes(ctx, row.Name, map[int]int{53: 100}))
	check(deps.CharRepo.SaveCharConfig(ctx, row.ID, []byte{1, 2, 3, 4}))
	friend := newRow("朋友", func(*persist.CharacterRow) {})
	check(deps.BuddyRepo.Add(ctx, row.ID, friend.ID, friend.Name))
	check(deps.ExcludeRepo.Add(ctx, row.ID, "壞人"))
	check(deps.QuestRepo.SetCompleted(ctx, row.ID, 79))
	check(deps.QuestRepo.SetCompleted(ctx, row.ID, 80))
	check(deps.BuffRepo.SaveBuffs(ctx, row.ID, []persist.BuffRow{
		{CharID: row.ID, SkillID: 42, RemainingTime: 300, DeltaStr: 5},
		{CharID: row.ID, SkillID: 26, RemainingTime: 300, DeltaDex: 5, DeltaMaxHP: 50, DeltaAC: -3},
		{CharID: row.ID, SkillID: 43, RemainingTime: 300, SetMoveSpeed: 1},
		{CharID: row.ID, SkillID: 52, RemainingTime: 300, SetBraveSpeed: 4},
		{CharID: row.ID, SkillID: 1000, RemainingTime: 300, SetBraveSpeed: 1},
		{CharID: row.ID, SkillID: 67, RemainingTime: 300, PolyID: 240},
		{CharID: row.ID, SkillID: 2, RemainingTime: 300},
		{CharID: row.ID, SkillID: 99, RemainingTime: 0},
	}))

	// 周圍已經存在的物件
	ws := deps.World
	neighbor, _ := newPlayer(t, deps, 5000, "鄰居")
	ws.UpdatePosition(neighbor.SessionID, 33443, 32797, 4, 0)
	npc := addNpc(t, deps, 70030, 33441, 32797)
	sum := &world.SummonInfo{ID: world.NextNpcID(), OwnerCharID: neighbor.CharID, NpcID: 45005, X: 33443, Y: 32798, MapID: 4}
	pet := &world.PetInfo{ID: world.NextNpcID(), OwnerCharID: neighbor.CharID, NpcID: 45005, X: 33444, Y: 32798, MapID: 4}
	doll := &world.DollInfo{ID: world.NextNpcID(), OwnerCharID: neighbor.CharID, X: 33443, Y: 32799, MapID: 4}
	hier := &world.HierarchInfo{ID: world.NextNpcID(), OwnerCharID: neighbor.CharID, X: 33442, Y: 32799, MapID: 4}
	follower := &world.FollowerInfo{ID: world.NextNpcID(), OwnerCharID: neighbor.CharID, X: 33441, Y: 32799, MapID: 4}
	ws.AddSummon(sum)
	ws.AddPet(pet)
	ws.AddDoll(doll)
	ws.AddHierarch(hier)
	ws.AddFollower(follower)
	ground := &world.GroundItem{ID: world.NextGroundItemID(), ItemID: 40308, Count: 5, X: 33442, Y: 32798, MapID: 4}
	ws.AddGroundItem(ground)

	sess := newSession(t, 1)
	sess.AccountName = "acc"
	handler.HandleEnterWorld(sess, request(row.Name), deps)
	loginPackets := drain(sess)
	p := ws.GetBySession(sess.ID)
	if p == nil {
		t.Fatal("應進入世界")
	}
	var online bool
	if err := db.Pool.QueryRow(ctx, "SELECT online_status FROM characters WHERE id = $1", p.CharID).Scan(&online); err != nil || !online {
		t.Errorf("進入世界後角色要記成在線 online=%v err=%v", online, err)
	}

	// 防禦、抗性、魔防要排在其他所有封包（裝備欄位、buff 圖示…）之後，只有遊戲時間可以在它們後面，
	// 否則客戶端會顯示未計入裝備的值
	lastOther, lastStatus, lastAbility, lastSPMR := -1, -1, -1, -1
	for i, pk := range loginPackets {
		switch pk[0] {
		case packet.S_OPCODE_STATUS:
			lastStatus = i
		case packet.S_OPCODE_ABILITY_SCORES:
			lastAbility = i
		case packet.S_OPCODE_MAGIC_STATUS:
			lastSPMR = i
		case packet.S_OPCODE_TIME:
		default:
			lastOther = i
		}
	}
	// 裝備欄位封包要排在第一個狀態封包之前（Java：setEquipments 在 S_OwnCharStatus 之前）
	firstStatus, lastSlot := -1, -1
	for i, pk := range loginPackets {
		if pk[0] == packet.S_OPCODE_STATUS && firstStatus < 0 {
			firstStatus = i
		}
		if pk[0] == packet.S_OPCODE_CHARSYNACK && len(pk) > 1 && pk[1] == 0x42 {
			lastSlot = i
		}
	}
	if lastSlot < 0 || firstStatus < lastSlot {
		t.Errorf("最後一個裝備欄位封包在 %d，第一個狀態封包在 %d，裝備欄位要在狀態之前", lastSlot, firstStatus)
	}
	if lastStatus < lastOther || lastAbility < lastOther || lastSPMR < lastOther {
		t.Errorf("最後一個其他封包在 %d，最後的狀態 %d、抗性 %d、魔防 %d 都要排在它之後", lastOther, lastStatus, lastAbility, lastSPMR)
	}

	got := p.Inv.FindByObjectID(sword.ObjectID)
	if got == nil || got.EnchantLvl != 7 || !got.Identified || got.Durability != 2 || !got.Equipped ||
		got.AttrEnchantKind != 1 || got.AttrEnchantLevel != 3 || got.RemainTime != 1234 || p.Equip.Weapon() != got || p.CurrentWeapon == 0 {
		t.Errorf("武器未完整還原：%+v", got)
	}
	if a := p.Inv.FindByObjectID(armor.ObjectID); a == nil || a.Bless != 0 || a.EnchantLvl != 4 || a.Equipped {
		t.Errorf("防具未完整還原：%+v", a)
	}
	if n := total(p, dungeonSword); n != 0 {
		t.Errorf("副本專用武器登入後應消失，還有 %d 把", n)
	}
	if total(p, world.AdenaItemID) != 12345 || p.Inv.FindByObjectID(adena.ObjectID) == nil {
		t.Errorf("金幣=%d", total(p, world.AdenaItemID))
	}
	slices.Sort(p.KnownSpells)
	if !slices.Equal(p.KnownSpells, spells) || len(p.Bookmarks) != 1 || p.Bookmarks[0].Name != "家" {
		t.Errorf("技能=%v 書籤=%v", p.KnownSpells, p.Bookmarks)
	}
	if len(p.Buddies) != 1 || len(p.ExcludeList) != 1 || !p.IsQuestDone(79) || !p.IsQuestDone(80) || p.MapTimeUsed[53] != 100 {
		t.Errorf("好友=%v 黑名單=%v 任務79=%v 限時地圖=%v", p.Buddies, p.ExcludeList, p.IsQuestDone(79), p.MapTimeUsed)
	}
	if !p.HasBuff(42) || !p.HasBuff(26) || p.HasBuff(99) || p.Str < 23 || p.Dex < 23 ||
		p.MoveSpeed != 1 || p.BraveSpeed == 0 || p.PolyID != 240 {
		t.Errorf("buff 未還原：Str=%d Dex=%d 速度=%d 勇敢=%d 變身=%d", p.Str, p.Dex, p.MoveSpeed, p.BraveSpeed, p.PolyID)
	}
	k := p.Known
	for name, ok := range map[string]bool{
		"玩家": contains32(k.Players, neighbor.CharID), "NPC": contains32(k.Npcs, npc.ID),
		"召喚獸": contains32(k.Summons, sum.ID), "寵物": contains32(k.Pets, pet.ID),
		"娃娃": contains32(k.Dolls, doll.ID), "祭司": contains32(k.Hierarchs, hier.ID),
		"跟隨者": contains32(k.Followers, follower.ID), "地上物品": contains32(k.GroundItems, ground.ID),
	} {
		if !ok {
			t.Errorf("登入後應看得到%s", name)
		}
	}

	// 死亡狀態登出的角色回到村莊復活
	dead := newRow("亡者", func(r *persist.CharacterRow) { r.HP = 0 })
	s2 := newSession(t, 2)
	s2.AccountName = "acc"
	handler.HandleEnterWorld(s2, request(dead.Name), deps)
	if d := ws.GetBySession(s2.ID); d == nil || d.HP <= 0 || d.Dead {
		t.Errorf("死亡角色登入後 %+v", d)
	}

	// 在船上登出：下次登入在說話之島；等級 0 死亡且地圖沒有復活點：回王城、HP 至少 1
	deps.LoginRelocations = must[*data.LoginRelocationTable](t)(data.LoadLoginRelocationTable("../../data/yaml/getback_restart.yaml"))
	boat := newRow("船客", func(r *persist.CharacterRow) { r.MapID, r.X, r.Y = 5, 32700, 32800 })
	ghost := newRow("幽魂", func(r *persist.CharacterRow) { r.HP, r.Level, r.HighLevel, r.MapID = 0, 0, 0, 30000 })
	// 有城的血盟：盟主與一般成員；身邊有門與地面魔法
	lord := newRow("城主", func(r *persist.CharacterRow) {
		r.ClassType, r.ClanID, r.ClanName, r.ClanRank, r.X, r.Y = 0, 777, "城主盟", 10, 33500, 32800
	})
	knight := newRow("盟友", func(r *persist.CharacterRow) {
		r.ClassType, r.ClanID, r.ClanName, r.X, r.Y = 1, 777, "城主盟", 33503, 32800
	})
	ws.Clans.AddClan(&world.ClanInfo{ClanID: 777, ClanName: "城主盟", LeaderID: lord.ID, HasCastle: 4, Members: map[int32]*world.ClanMember{}})
	ws.AddDoor(&world.DoorInfo{ID: 9_200_001, X: 33501, Y: 32800, MapID: 4, OpenStatus: world.DoorActionClose})
	ws.AddGroundEffect(&world.GroundEffect{ID: 9_200_002, X: 33502, Y: 32800, MapID: 4})
	seen := map[string][][]byte{}
	for i, c := range []*persist.CharacterRow{boat, ghost, lord, knight} {
		s := newSession(t, uint64(20+i))
		s.AccountName = "acc"
		handler.HandleEnterWorld(s, request(c.Name), deps)
		seen[c.Name] = drain(s)
	}
	crown := func(p *persist.CharacterRow) []byte { return append([]byte{4}, le32(p.ID)...) }
	for _, who := range []*persist.CharacterRow{lord, knight} { // 城主自己與旁邊的盟友都看得到皇冠
		if !contains(seen[who.Name], packet.S_OPCODE_CASTLEMASTER, crown(lord)) {
			t.Errorf("%s 登入後看不到城主的皇冠", who.Name)
		}
	}
	if contains(seen[knight.Name], packet.S_OPCODE_CASTLEMASTER, crown(knight)) {
		t.Error("一般盟友頭上不該有皇冠")
	}
	b := ws.GetByCharID(boat.ID)
	if b == nil || b.MapID != 0 {
		t.Fatalf("船上登出的角色應回到說話之島：%+v", b)
	}
	// 生存吶喊：吃飽的角色從登入起算，還沒吃飽的不計時
	if p.FoodFullTime <= 0 || time.Now().Unix()-p.FoodFullTime > 60 || b.FoodFullTime > 0 {
		t.Errorf("吃飽時間：吃飽的 %d，沒吃飽的 %d", p.FoodFullTime, b.FoodFullTime)
	}
	if g := ws.GetByCharID(ghost.ID); g == nil || g.HP != 1 || g.MapID != 4 || g.X != 33084 {
		t.Errorf("等級 0 的死亡角色：%+v", g)
	}
	if l := ws.GetByCharID(lord.ID); l == nil || l.ClanID != 777 || len(l.Known.Doors) == 0 || len(l.Known.GroundEffects) == 0 {
		t.Errorf("城主盟成員登入：%+v", l)
	}

	// 不存在、別人的帳號、降級過多都拒絕
	deps.Config.Gameplay.LevelDownRange = 10
	low := newRow("掉級", func(r *persist.CharacterRow) { r.Level, r.HighLevel = 10, 80 })
	for i, c := range []struct{ account, name string }{{"acc", "沒有這人"}, {"other", friend.Name}, {"acc", low.Name}} {
		s := newSession(t, uint64(10+i))
		s.AccountName = c.account
		handler.HandleEnterWorld(s, request(c.name), deps)
		if ws.GetBySession(s.ID) != nil {
			t.Errorf("%s/%s 不應進入世界", c.account, c.name)
		}
	}
}

func contains32[V any](m map[int32]V, id int32) bool {
	_, ok := m[id]
	return ok
}
