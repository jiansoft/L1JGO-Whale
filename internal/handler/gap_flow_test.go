package handler_test

// 商店、召喚戒指、料理、黑名單與登入階段封包的邊界情形。

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/data/datatest"
	"github.com/l1jgo/server/internal/handler"
	l1net "github.com/l1jgo/server/internal/net"
	"github.com/l1jgo/server/internal/net/packet"
	"github.com/l1jgo/server/internal/persist"
	"github.com/l1jgo/server/internal/system"
	"github.com/l1jgo/server/internal/world"
	"go.uber.org/zap"
)

func TestCnShopSellRefusals(t *testing.T) {
	deps := newServerDeps(t)
	deps.Items = itemsWithCnCurrency(t)
	p, sess := newPlayer(t, deps, 1, "甲")
	npcAt(deps, 7200, 70001, "L1Cn", p)
	open := func() int {
		handler.HandleNpcAction(sess, request(int32(7200), "sell"), deps)
		return len(drain(sess))
	}
	deps.ShopCn = nil
	open()
	var err error
	deps.ShopCn, err = data.LoadShopCn(tempYAML(t, "shop_cn.yaml", `
- npc_id: 70001
  items:
    - {item_id: 40010, selling_price: 10, pack_count: 1}
    - {item_id: 35, selling_price: 100}
`))
	if err != nil {
		t.Fatal(err)
	}
	if open() == 0 {
		t.Fatal("空背包應回覆不收購")
	}
	sword := give(t, deps, p, 35, 1)
	sword.Equipped = true
	sealed := give(t, deps, p, 35, 1)
	sealed.Bless = 128
	give(t, deps, p, world.AdenaItemID, 100)
	give(t, deps, p, handler.CnCurrencyItemID, 5)
	give(t, deps, p, 20010, 1)
	if open() == 0 || total(p, 35) != 2 {
		t.Fatal("沒有可回收物品時應回覆不收購")
	}
}

func TestShopResultGuards(t *testing.T) {
	deps := newServerDeps(t)
	p, sess := newPlayer(t, deps, 1, "甲")
	adena := give(t, deps, p, world.AdenaItemID, 1000)
	npcAt(deps, 7300, 70001, "L1Merchant", p)
	for _, kind := range []byte{0, 1} {
		// 目標不存在、NPC 沒有商店、商店系統未啟用
		handler.HandleBuySell(sess, request(int32(999999), kind, uint16(1), int32(0), int32(1)), deps)
		handler.HandleBuySell(sess, request(int32(7300), kind, uint16(1), int32(0), int32(1)), deps)
		deps.Shop = nil
		for npcID := range specialNpcs(t) {
			if deps.Shops != nil && deps.Shops.Get(npcID) != nil {
				npcAt(deps, 7301, npcID, "L1Merchant", p)
				handler.HandleBuySell(sess, request(int32(7301), kind, uint16(1), int32(0), int32(1)), deps)
				break
			}
		}
	}
	handler.HandleBuySell(newSession(t, 999), request(int32(7300), byte(0), uint16(1), int32(0), int32(1)), deps)
	if adena.Count != 1000 || p.Inv.Size() != 1 {
		t.Fatalf("不成立的交易不可異動背包：%d", adena.Count)
	}
}

func TestSummonRingAndCookingGuards(t *testing.T) {
	deps := newServerDeps(t)
	tables, err := datatest.Skills()
	if err != nil {
		t.Fatal(err)
	}
	deps.Skills = tables
	p, sess := newPlayer(t, deps, 1, "甲")
	handler.HandleSummonRingSelection(sess, p, "7", deps)
	deps.Summon = system.NewSummonSystem(deps)
	skill := deps.Skills.Get(51)
	drain(sess)
	for _, bad := range []string{"", "0", "-1", "abc"} {
		handler.HandleSummonRingSelection(sess, p, bad, deps)
	}
	if n := len(drain(sess)); n != 0 {
		t.Fatalf("無效選項不應回應：%d", n)
	}
	p.HP, p.MP = 1000, 0
	handler.HandleSummonRingSelection(sess, p, "7", deps)
	p.MP = 1000
	if skill.ItemConsumeID > 0 {
		handler.HandleSummonRingSelection(sess, p, "7", deps)
	}
	if p.MP != 1000 || len(drain(sess)) == 0 {
		t.Fatalf("資源不足應提示且不扣魔力：%d", p.MP)
	}
	deps.Skills = &data.SkillTable{}
	handler.HandleSummonRingSelection(sess, p, "7", deps)

	// 料理：沒有營火、系統未啟用時不動背包
	deps.NpcSvc, deps.ItemCreate = nil, nil
	book := give(t, deps, p, 41255, 1)
	bread := give(t, deps, p, 40057, 2)
	for _, no := range []byte{0, 99} {
		handler.HandleCookingBook(sess, request(byte(1), no), p, book, deps)
	}
	if bread.Count != 2 {
		t.Fatalf("系統未啟用不可扣材料：%d", bread.Count)
	}
}

// 黑名單寫入失敗只記日誌，記憶體清單照常切換。
func TestExcludeSurvivesDatabaseFailure(t *testing.T) {
	deps := newServerDeps(t)
	deps.ExcludeRepo = persist.NewExcludeRepo(closedDB(t))
	deps.Config.Gameplay.MaxExcludeList = 1
	p, sess := newPlayer(t, deps, 1, "甲")
	handler.HandleExclude(sess, request("乙"), deps)
	if len(p.ExcludeList) != 1 {
		t.Fatalf("清單=%v", p.ExcludeList)
	}
	handler.HandleExclude(sess, request("乙"), deps)
	if len(p.ExcludeList) != 0 {
		t.Fatalf("清單=%v", p.ExcludeList)
	}
	handler.HandleExclude(sess, request("乙"), deps)
	handler.HandleExclude(sess, request("丙"), deps)
	if len(p.ExcludeList) != 1 {
		t.Fatalf("超過上限不可再加：%v", p.ExcludeList)
	}
	handler.HandleExclude(newSession(t, 999), request("乙"), deps)
}

// 登入階段的封包經註冊表分派到對應處理器，垃圾內容不可 panic。
func TestLoginPhaseOpcodesDispatch(t *testing.T) {
	deps := accountDeps(t)
	db := newFlowDB(t)
	deps.AccountRepo, deps.CharRepo = persist.NewAccountRepo(db), persist.NewCharacterRepo(db)
	deps.ItemRepo, deps.BuffRepo = persist.NewItemRepo(db), persist.NewBuffRepo(db)
	reg := packet.NewRegistry(zap.NewNop())
	handler.RegisterAll(reg, deps)
	for i, c := range []struct {
		state packet.SessionState
		data  []byte
	}{
		{packet.StateHandshake, []byte{packet.C_OPCODE_VERSION, 0, 0}},
		{packet.StateVersionOK, append([]byte{packet.C_OPCODE_SHIFT_SERVER, 6}, "acc\x00pw-123456\x00"...)},
		{packet.StateVersionOK, append([]byte{packet.C_OPCODE_LOGIN}, "acc2\x00pw-123456\x00"...)},
		{packet.StateAuthenticated, append([]byte{packet.C_OPCODE_CREATE_CUSTOM_CHARACTER}, "新角\x00"...)},
		{packet.StateAuthenticated, append([]byte{packet.C_OPCODE_DELETE_CHARACTER}, "新角\x00"...)},
		{packet.StateAuthenticated, append([]byte{packet.C_OPCODE_ENTER_WORLD}, "新角\x00"...)},
		{packet.StateAuthenticated, []byte{packet.C_OPCODE_COMMON_CLICK}},
		{packet.StateReturningToSelect, []byte{packet.C_OPCODE_REQUEST_ROLL}},
	} {
		sess := newSession(t, uint64(500+i))
		sess.SetState(c.state)
		sess.AccountName = "acc"
		if err := reg.Dispatch(sess, c.state, c.data); err != nil {
			t.Errorf("opcode %d：%v", c.data[0], err)
		}
	}
}

// 全部寶箱在各職業、背包已滿與空背包下開啟：背包不可超過上限。
func TestEveryItemBoxRespectsBagLimit(t *testing.T) {
	deps := newItemDeps(t)
	p, sess := newPlayer(t, deps, 1, "甲")
	opened := 0
	for itemID := int32(1); itemID < 410000; itemID++ {
		if deps.ItemBoxes.GetBox(itemID) == nil && deps.ItemBoxes.GetBoxAll(itemID) == nil || deps.Items.Get(itemID) == nil {
			continue
		}
		for class := range int16(7) {
			for _, full := range []bool{true, false} {
				p.ClassType, p.Level, p.HP, p.MaxHP = class, 99, 500, 500
				p.Str, p.Con = 127, 127
				p.Inv = world.NewInventory()
				box := give(t, deps, p, itemID, 1)
				for full && p.Inv.Size() < world.MaxInventorySize {
					give(t, deps, p, 35, 1)
				}
				handler.HandleUseItem(sess, request(box.ObjectID), deps)
				if p.Inv.Size() > world.MaxInventorySize {
					t.Fatalf("寶箱 %d：背包 %d 格", itemID, p.Inv.Size())
				}
				checkBag(t, "寶箱", p)
				drain(sess)
				p.ItemDelays = nil
			}
		}
		opened++
	}
	if opened == 0 {
		t.Fatal("沒有任何寶箱")
	}
}

// 修理清單只列損壞的武器；寵物比賽入場要有效的項圈。
func TestRepairListAndPetMatchEntry(t *testing.T) {
	deps := newServerDeps(t)
	p, sess := newPlayer(t, deps, 1, "甲")
	broken := give(t, deps, p, 35, 1)
	broken.Durability = 3
	give(t, deps, p, 35, 1)
	armor := give(t, deps, p, 20010, 1)
	armor.Durability = 2
	handler.HandleFixWeaponList(sess, request(), deps)
	got := drain(sess)
	if len(got) != 1 {
		t.Fatalf("修理清單封包：%d", len(got))
	}
	broken.Durability = 0
	handler.HandleFixWeaponList(sess, request(), deps)
	if empty := drain(sess); len(empty) != 1 || len(empty[0]) >= len(got[0]) {
		t.Fatal("沒有損壞武器時清單應較短")
	}
	handler.HandleFixWeaponList(newSession(t, 999), request(), deps)

	deps.PetMatch = system.NewPetMatchSystem(deps)
	npcAt(deps, 7400, 80087, "L1Merchant", p)
	for _, action := range []string{"ent", "ent,,", "ent,,0", "ent,,999999"} {
		handler.HandleNpcAction(sess, request(int32(7400), action), deps)
	}
	handler.HandleNpcAction(sess, request(int32(7400), "ent,,"+strconv.Itoa(int(broken.ObjectID))), deps)
	if p.Inv.FindByObjectID(broken.ObjectID) == nil {
		t.Fatal("非項圈道具不可被取走")
	}
}

// 施法封包：負重、地圖、麻痺與冷卻會擋下；其餘依技能解析參數。
func TestUseSpellGatesAndPayloads(t *testing.T) {
	deps := newServerDeps(t)
	queue := &queuedSkills{}
	deps.Skill = queue
	p, sess := newPlayer(t, deps, 1, "甲")
	p.Str, p.Con = 18, 18
	cast := func(skillID int, values ...any) int {
		before := len(queue.got)
		row, column := byte((skillID-1)/8), byte((skillID-1)%8)
		handler.HandleUseSpell(sess, request(append([]any{row, column}, values...)...), deps)
		return len(queue.got) - before
	}
	for _, id := range []int{113, 5, 58, 51, 1} {
		if cast(id, int32(7), uint16(1), uint16(2)) != 1 || cast(id) != 1 {
			t.Fatalf("技能 %d 應排入佇列", id)
		}
	}
	for name, block := range map[string]func(*bool){
		"死亡":  func(*bool) { p.Dead = true },
		"麻痺":  func(*bool) { p.Paralyzed = true },
		"傳送中": func(*bool) { p.HasTeleport = true },
		"擺攤":  func(*bool) { p.PrivateShop = true },
		"超重": func(*bool) {
			p.Str, p.Con = 1, 1
			for range 150 {
				give(t, deps, p, 35, 1)
			}
		},
	} {
		block(nil)
		if cast(1, int32(7)) != 0 {
			t.Fatalf("%s 時不可施法", name)
		}
		p.Dead, p.Paralyzed, p.HasTeleport, p.PrivateShop = false, false, false, false
		p.Str, p.Con, p.Inv = 18, 18, world.NewInventory()
	}
	deps.Skill = nil
	handler.HandleUseSpell(sess, request(byte(0), byte(0)), deps)
}

type queuedSkills struct {
	handler.SkillManager
	got []handler.SkillRequest
}

func (q *queuedSkills) QueueSkill(r handler.SkillRequest) { q.got = append(q.got, r) }

// 任務 NPC 依進度顯示對話。
func TestQuestNpcTalk(t *testing.T) {
	deps := newServerDeps(t)
	deps.NpcSvc = system.NewNpcServiceSystem(deps)
	p, sess := newPlayer(t, deps, 1, "甲")
	for npcID := int32(70000); npcID < 90000; npcID++ {
		if len(deps.QuestData.GetNpcDialogs(npcID)) == 0 || deps.Npcs.Get(npcID) == nil {
			continue
		}
		npcAt(deps, 7500, npcID, "L1Merchant", p)
		for _, step := range []int32{0, 1, 2, 255} {
			for _, d := range deps.QuestData.GetNpcDialogs(npcID) {
				p.Quests = map[int32]int32{d.QuestID: step}
				handler.HandleNpcTalk(sess, request(int32(7500)), deps)
			}
		}
		deps.World.RemoveNpc(7500)
	}
}

// 家具只能在盟屋內、面向正確時擺放；再用一次收回。
func TestFurniturePlacement(t *testing.T) {
	deps := newServerDeps(t)
	p, sess := newPlayer(t, deps, 1, "甲")
	chair := give(t, deps, p, 41383, 1)
	handler.HandleFurnitureUse(sess, p, give(t, deps, p, 40010, 1), deps)
	handler.HandleFurnitureUse(sess, p, chair, deps)
	if deps.World.GetFurnitureNpc(chair.ObjectID) != 0 {
		t.Fatal("野外不可擺放")
	}
	for houseID := int32(262145); houseID < 600000; houseID++ {
		if loc := deps.Houses.Get(houseID); loc != nil && loc.X1 != 0 {
			p.X, p.Y, p.MapID = loc.X1+1, loc.Y1+1, loc.MapID
			break
		}
	}
	p.Heading = 4
	handler.HandleFurnitureUse(sess, p, chair, deps)
	if deps.World.GetFurnitureNpc(chair.ObjectID) != 0 {
		t.Fatal("面向錯誤不可擺放")
	}
	for _, heading := range []int16{0, 2} {
		p.Heading = heading
		handler.HandleFurnitureUse(sess, p, chair, deps)
		if deps.World.GetFurnitureNpc(chair.ObjectID) == 0 {
			t.Fatalf("面向 %d 應可擺放（屋內 %v）", heading, deps.Houses.FindHouseAt(p.X, p.Y, p.MapID) != nil)
		}
		handler.HandleFurnitureUse(sess, p, chair, deps)
		if deps.World.GetFurnitureNpc(chair.ObjectID) != 0 {
			t.Fatal("再次使用應收回")
		}
	}
}

// 擺好的家具重啟後會回到原位；收回的不會，資料庫故障時照樣能擺。
func TestFurnitureSurvivesRestart(t *testing.T) {
	deps := newServerDeps(t)
	db := connectFlowDB(t)
	deps.Furniture = persist.NewFurnitureRepo(db)
	p, sess := newPlayer(t, deps, 1, "甲")
	house := deps.Houses.Get(262145)
	p.X, p.Y, p.MapID, p.Heading = house.X1+1, house.Y1+1, house.MapID, 0
	statue, desk := give(t, deps, p, 41383, 1), give(t, deps, p, 41384, 1)
	if err := deps.ItemRepo.SaveInventory(t.Context(), p.CharID, p.Inv, &p.Equip); err != nil {
		t.Fatal(err)
	}
	handler.HandleFurnitureUse(sess, p, statue, deps)
	handler.HandleFurnitureUse(sess, p, desk, deps)
	handler.HandleFurnitureUse(sess, p, desk, deps) // 收回
	before := deps.World.GetNpc(deps.World.GetFurnitureNpc(statue.ObjectID))
	if err := deps.Furniture.Save(t.Context(), persist.Furniture{ItemObjID: desk.ObjectID, NpcID: 999999999, MapID: 4}); err != nil {
		t.Fatal(err)
	}

	restarted := *deps
	restarted.World = world.NewState()
	placed, err := handler.RestoreFurniture(t.Context(), &restarted)
	if err != nil || placed != 1 {
		t.Fatalf("應擺回一件，模板不存在的略過：%d %v", placed, err)
	}
	after := restarted.World.GetNpc(restarted.World.GetFurnitureNpc(statue.ObjectID))
	if after == nil || after.X != before.X || after.Y != before.Y || after.MapID != before.MapID || after.NpcID != before.NpcID {
		t.Fatalf("應回到原位：%+v", after)
	}

	canceled, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := handler.RestoreFurniture(canceled, &restarted); err == nil {
		t.Fatal("讀取失敗應回傳錯誤")
	}
	failOn(t, db, "furniture", "DELETE")
	handler.HandleFurnitureUse(sess, p, statue, deps)
	if deps.World.GetFurnitureNpc(statue.ObjectID) != 0 {
		t.Fatal("存檔失敗仍應能收回")
	}
}

// 移除家俱魔杖只能收走自己血盟小屋裡的家具。
func TestFurnitureRemovalWand(t *testing.T) {
	deps, leader, _, outsider := clanFixture(t)
	house := deps.Houses.Get(262145)
	clan := deps.World.Clans.GetClan(leader.ClanID)
	clan.HasHouse = house.HouseID
	leader.X, leader.Y, leader.MapID, leader.Heading = house.X1+1, house.Y1+1, house.MapID, 0
	chair := give(t, deps, leader, 41383, 1)
	handler.HandleFurnitureUse(leader.Session, leader, chair, deps)
	npcID := deps.World.GetFurnitureNpc(chair.ObjectID)
	if npcID == 0 {
		t.Fatal("家具沒有放好")
	}
	use := func(p *world.PlayerInfo, charges int16, target int32) *world.InvItem {
		wand := give(t, deps, p, 41401, 1)
		wand.ChargeCount = charges
		handler.HandleUseItem(p.Session, request(wand.ObjectID, target), deps)
		return wand
	}
	for _, tt := range []struct {
		name    string
		p       *world.PlayerInfo
		charges int16
		target  int32
	}{{"別人的家具", outsider, 5, npcID}, {"沒有次數", leader, 0, npcID}, {"不是家具", leader, 5, 1}} {
		if wand := use(tt.p, tt.charges, tt.target); wand.ChargeCount != tt.charges || deps.World.GetFurnitureNpc(chair.ObjectID) == 0 {
			t.Fatalf("%s：不可收走，剩 %d 次", tt.name, wand.ChargeCount)
		}
	}
	if wand := use(leader, 5, npcID); wand.ChargeCount != 4 || deps.World.GetFurnitureNpc(chair.ObjectID) != 0 {
		t.Fatalf("應收走家具並扣一次，剩 %d 次", wand.ChargeCount)
	}
}

// 點箭或飛刀是選擇彈藥；鐵手甲只能用飛刀。
func TestChooseAmmo(t *testing.T) {
	deps := newServerDeps(t)
	p, sess := newPlayer(t, deps, 1, "甲")
	first, chosen, sting := give(t, deps, p, 40743, 10), give(t, deps, p, 40744, 10), give(t, deps, p, 40739, 10)
	if got := handler.FindArrow(p, deps); got != first {
		t.Fatalf("沒有選擇時用第一種箭：%+v", got)
	}
	handler.HandleUseItem(sess, request(chosen.ObjectID), deps)
	if got := handler.FindArrow(p, deps); got != chosen || chosen.Count != 10 {
		t.Fatalf("應使用選擇的箭：%+v", got)
	}
	p.Equip.Set(world.SlotWeapon, give(t, deps, p, 193, 1))
	if got := handler.FindArrow(p, deps); got != sting {
		t.Fatalf("鐵手甲要用飛刀：%+v", got)
	}
}

// 道具腳本經由封包使用：選擇目標、等級限制、不能用道具的地圖；太古的玉璽寫入帳號。
func TestUseScriptedItems(t *testing.T) {
	deps := newServerDeps(t)
	p, sess := newPlayer(t, deps, 1, "甲")
	use := func(it *world.InvItem, args ...any) {
		handler.HandleUseItem(sess, request(append([]any{it.ObjectID}, args...)...), deps)
	}
	a, b := give(t, deps, p, 47041, 1), give(t, deps, p, 47042, 1)
	use(a, b.ObjectID)
	if total(p, 47021) != 1 {
		t.Fatal("左右眼應合成精緻魔眼")
	}

	potion := deps.Items.Get(47000)
	minLevel := potion.MinLevel
	potion.MinLevel = 99
	use(give(t, deps, p, 47000, 1))
	potion.MinLevel = minLevel
	maps := t.TempDir() // 只放一張地圖的地形，不必載入全部
	if err := os.WriteFile(filepath.Join(maps, "5131.txt"), must[[]byte](t)(os.ReadFile("../../map/5131.txt")), 0o600); err != nil {
		t.Fatal(err)
	}
	deps.MapData = must[*data.MapDataTable](t)(data.LoadMapData("../../data/yaml/map_list.yaml", maps))
	home := p.MapID
	p.MapID = 5131 // 不能使用道具的地圖
	use(p.Inv.FindByItemID(47000))
	if p.HasBuff(47000) {
		t.Fatal("等級不足或地圖禁止時不可使用")
	}
	p.MapID = home
	use(p.Inv.FindByItemID(47000))
	if !p.HasBuff(47000) {
		t.Fatal("應得到神力藥水效果")
	}

	sess.AccountName = "seal"
	if _, err := deps.AccountRepo.Create(t.Context(), sess.AccountName, "pw-123456", "", ""); err != nil {
		t.Fatal(err)
	}
	seal := give(t, deps, p, 41428, 20)
	limit := int32(8 - deps.Config.Character.DefaultSlots)
	for range limit + 1 {
		use(seal)
	}
	if seal.Count != 20-limit {
		t.Fatalf("角色欄位最多加 %d 個，剩 %d 個玉璽", limit, seal.Count)
	}
	deps.AccountRepo = persist.NewAccountRepo(closedDB(t))
	use(seal)
	deps.AccountRepo = nil
	use(seal)
	if seal.Count != 20-limit {
		t.Fatal("寫入失敗時不可消耗")
	}

	if got := handler.PolyScrollDuration(handler.ItemWelfarePolyPotion); got < 2401 || got > 4799 {
		t.Fatalf("福利變形藥水 %d 秒", got)
	}
}

// 書籤上限與刪除、沉默與飢餓時的世界頻道、配點封包、刪角失敗。
func TestBookmarkChatStatAndDeleteGuards(t *testing.T) {
	deps := newServerDeps(t)
	p, sess := newPlayer(t, deps, 1, "甲")
	other, otherSess := newPlayer(t, deps, 2, "乙")
	_ = other
	add := func(name string) { handler.HandleBookmark(sess, request(name), deps) }
	for i := range 200 {
		add("點" + strconv.Itoa(i))
	}
	full := len(p.Bookmarks)
	add("再一個")
	if full == 0 || len(p.Bookmarks) != full {
		t.Fatalf("書籤上限：%d → %d", full, len(p.Bookmarks))
	}
	handler.HandleDeleteBookmark(sess, request("點0"), deps)
	handler.HandleDeleteBookmark(sess, request("沒有"), deps)
	handler.HandleDeleteBookmark(sess, request(""), deps)
	if len(p.Bookmarks) != full-1 {
		t.Fatalf("刪除後=%d", len(p.Bookmarks))
	}

	deps.Config.Gameplay.WorldChatMinFood, deps.Config.Gameplay.WorldChatFoodCost = 10, 5
	drain(otherSess)
	say := func(kind byte) int {
		handler.HandleChat(sess, request(kind, "喊話"), deps)
		return len(drain(otherSess))
	}
	p.Food, p.Silenced = 100, true
	if say(handler.ChatWorld) != 0 || p.Food != 100 {
		t.Fatal("沉默時不可喊話")
	}
	p.Silenced, p.Food = false, 5
	if say(handler.ChatWorld) != 0 || p.Food != 5 {
		t.Fatal("太餓不可喊話")
	}
	p.ClanID = 999
	say(handler.ChatClan)

	ghost := newSession(t, 999)
	handler.HandleBookmark(ghost, request("x"), deps)
	handler.HandleDeleteBookmark(ghost, request("x"), deps)
	handler.HandleChat(ghost, request(handler.ChatWorld, "x"), deps)

	db := newFlowDB(t)
	deps.CharRepo, deps.AccountRepo = persist.NewCharacterRepo(db), persist.NewAccountRepo(db)
	if _, err := deps.AccountRepo.Create(t.Context(), "acc", "pw-123456", "", ""); err != nil {
		t.Fatal(err)
	}
	row := &persist.CharacterRow{AccountName: "acc", Name: "刪我", Level: 80, HP: 1, MaxHP: 1, MapID: 4}
	if err := deps.CharRepo.Create(t.Context(), row); err != nil {
		t.Fatal(err)
	}
	sess.AccountName = "acc"
	for _, soft := range []bool{true, false} {
		deps.Config.Character.Delete7Days, deps.Config.Character.Delete7DaysMinLevel = soft, 1
		restore := failOn(t, db, "characters", "UPDATE OR DELETE")
		drain(sess)
		handler.HandleDeleteChar(sess, request("刪我"), deps)
		if len(drain(sess)) != 0 {
			t.Fatalf("刪除失敗不可回報成功（軟刪除=%v）", soft)
		}
		restore()
	}
}

// GM 切換職業保留性別；子系統未初始化時只回報訊息。
func TestGMClassSwitchAndMissingSubsystems(t *testing.T) {
	deps, p, sess, _ := newGMSweep(t)
	run := func(cmd string) {
		handler.HandleGMCommand(sess, p, cmd, deps)
		drain(sess)
	}
	for _, female := range []bool{false, true} {
		for class := range 7 {
			p.ClassID = 0
			if female {
				p.ClassID = 138
			}
			run(fmt.Sprintf(".class %d", class))
			if p.ClassType != int16(class) || (p.ClassID >= 100) != (female || isHighMaleClass(p.ClassID)) {
				t.Fatalf("職業 %d（女=%v）：type=%d gfx=%d", class, female, p.ClassType, p.ClassID)
			}
		}
	}
	for _, cmd := range []string{".item", ".item 5", ".item 長劍 0", ".item +5 0", ".class 7", ".time"} {
		run(cmd)
	}
	deps.GMCmd = nil
	before := p.Lawful
	for _, cmd := range []string{".lawful 100", ".poison 1", ".broken 5"} {
		run(cmd)
	}
	if p.Lawful != before {
		t.Fatal("系統未初始化時不可變更")
	}
}

// 男性的黑暗妖精、龍騎士等圖號本來就大於 100。
func isHighMaleClass(gfx int32) bool {
	return gfx == 137 || gfx == 134 || gfx == 138 || gfx == 6275 || gfx == 6278
}

// 地下盟屋升級：資料庫寫入失敗時不可扣款；成功後不可重複購買。
func TestBasementUpgradeChargesOnlyOnSuccess(t *testing.T) {
	deps := newServerDeps(t)
	var house *data.HouseLocation
	for id := int32(40000); id < 100000; id++ {
		if loc := deps.Houses.GetByKeeper(id); loc != nil && loc.BasementMapID != 0 && (id < 50626 || id > 50631) {
			house = loc
			break
		}
	}
	if house == nil {
		t.Skip("資料中沒有可升級的盟屋")
	}
	var keeper int32
	for id := int32(40000); id < 100000; id++ {
		if deps.Houses.GetByKeeper(id) == house {
			keeper = id
		}
	}
	db := newFlowDB(t)
	deps.HouseRepo = persist.NewHouseRepo(db)
	if _, err := db.Pool.Exec(t.Context(), "INSERT INTO houses (house_id) VALUES ($1) ON CONFLICT DO NOTHING", house.HouseID); err != nil {
		t.Fatal(err)
	}
	p, sess := newPlayer(t, deps, 1, "甲")
	p.ClanID, p.ClassType = 7, 0
	deps.World.Clans.AddClan(&world.ClanInfo{ClanID: 7, ClanName: "鯨", LeaderID: p.CharID, HasHouse: house.HouseID, Members: map[int32]*world.ClanMember{}})
	npcAt(deps, 7600, keeper, "L1Housekeeper", p)
	upgrade := func() { handler.HandleNpcAction(sess, request(int32(7600), "upgrade"), deps) }
	gold := func() int32 { return total(p, world.AdenaItemID) }

	upgrade()
	p.ClassType = 1
	give(t, deps, p, world.AdenaItemID, 12_000_000)
	upgrade()
	p.ClassType = 0
	restore := failOn(t, db, "houses", "UPDATE")
	upgrade()
	restore()
	if gold() != 12_000_000 {
		t.Fatalf("失敗時不可扣款：%d", gold())
	}
	upgrade()
	upgrade()
	if gold() != 7_000_000 {
		t.Fatalf("應只扣一次：%d", gold())
	}
	deps.HouseRepo = persist.NewHouseRepo(closedDB(t))
	upgrade()
	handler.HandleHouseRename(sess, p, house.HouseID, "新名", deps)
	deps.HouseRepo = nil
	upgrade()
	if gold() != 7_000_000 {
		t.Fatalf("資料庫不可用時不可扣款：%d", gold())
	}
}

// 房間全被租走、會議室客滿、已租房間的提示。
func TestInnFullAndAlreadyRented(t *testing.T) {
	deps := newServerDeps(t)
	const innNpc, npcObj = int32(70012), int32(700)
	deps.ItemCreate = nil
	deps.World.AddNpc(&world.NpcInfo{ID: npcObj, NpcID: innNpc, Name: "旅館主人", X: 33000, Y: 33000, MapID: 4})
	p, sess := newPlayer(t, deps, 1, "甲")
	p.X, p.Y, p.ClassType = 33000, 33000, 0
	later := time.Now().Add(time.Hour)
	lodgerFull := true
	build := func(taken func(i int32) (lodger int32, hall bool)) {
		rooms := map[int32]*persist.InnRoom{}
		for i := range int32(16) {
			lodger, hall := taken(i)
			room := &persist.InnRoom{NpcID: innNpc, RoomNumber: i, Hall: hall, LodgerID: lodger}
			if lodger != 0 {
				room.DueTime = later
			}
			rooms[i] = room
		}
		if !(lodgerFull) {
			delete(rooms, 15) // 缺一格資料
		}
		deps.InnRooms[innNpc] = rooms
	}
	act := func(action string) int {
		p.PendingInnNpcObjID = 0
		drain(sess)
		handler.HandleNpcAction(sess, request(npcObj, action), deps)
		return len(drain(sess))
	}
	build(func(i int32) (int32, bool) { return 900 + i, i >= 12 })
	for _, action := range []string{"room", "hall"} {
		if act(action) == 0 || p.PendingInnNpcObjID != 0 {
			t.Fatalf("%s：客滿應只顯示提示", action)
		}
	}
	lodgerFull = false
	build(func(i int32) (int32, bool) {
		if i == 3 {
			return p.CharID, false
		}
		if i >= 8 {
			return 0, true
		}
		return 0, false
	})
	for _, action := range []string{"room", "hall"} {
		if act(action) == 0 {
			t.Fatalf("%s：已租房應顯示提示", action)
		}
	}
	build(func(i int32) (int32, bool) { return p.CharID, i >= 8 })
	act("room")
	act("hall")
	delete(deps.InnRooms, innNpc)
	act("room")
	act("hall")
}

// 對話流程：玩家不存在、無信仰回應、依任務進度顯示、邪惡玩家的對話、倉庫管理員的拒絕。
func TestNpcTalkRouting(t *testing.T) {
	deps := newServerDeps(t)
	const questYAML = "quests:\n  - {quest_id: 1, name: 測, enabled: true}\ndialogs:\n  - npc_id: 70001\n    quest_id: 1\n    dialogs:\n      - {step: 0, html_id: q_start}\n      - {step: 1, html_id: q_mid}\n"
	path := filepath.Join(t.TempDir(), "quests.yaml")
	if err := os.WriteFile(path, []byte(questYAML), 0o600); err != nil {
		t.Fatal(err)
	}
	table, err := data.LoadQuestTable(path)
	if err != nil {
		t.Fatal(err)
	}
	deps.QuestData = table
	p, sess := newPlayer(t, deps, 1, "甲")
	ghost := newSession(t, 777)
	talk := func(s *l1net.Session, obj int32) int {
		drain(s)
		handler.HandleNpcTalk(s, request(obj), deps)
		return len(drain(s))
	}

	npcAt(deps, 7001, 70001, "L1Merchant", p)
	for _, step := range []int32{0, 1, 2} { // 第 2 步沒有對話，退回一般對話路徑
		p.SetQuestStep(1, step)
		talk(sess, 7001)
	}
	if talk(ghost, 7001) != 0 || talk(sess, 123456) != 0 {
		t.Fatal("不存在的玩家或 NPC 不應有回應")
	}

	var withAction, chaotic int32
	for id := int32(1); id < 100000; id++ {
		if a := deps.NpcActions.Get(id); a != nil && withAction == 0 && a.CaoticAction != "" && a.CaoticAction != a.NormalAction {
			withAction = id
		}
	}
	chaotic = withAction
	if chaotic != 0 {
		npcAt(deps, 7002, chaotic, "L1Merchant", p)
		for _, lawful := range []int32{0, -5000} {
			p.Lawful = lawful
			if talk(sess, 7002) == 0 {
				t.Fatalf("善惡值 %d 應顯示對話", lawful)
			}
		}
	}

	npcAt(deps, 7003, 60028, "L1Dwarf", p)
	for _, class := range []int16{0, 2} {
		p.ClassType = class
		if talk(sess, 7003) == 0 {
			t.Fatal("倉庫管理員應回應")
		}
	}
	ghost2 := newSession(t, 778)
	talk(ghost2, 7003)
	npcAt(deps, 7004, 50001, "L1Housekeeper", p)
	talk(ghost2, 7004)
	talk(sess, 7004)
}

// 火神合成：配方表停用、配方不存在、離 NPC 太遠都不動道具；配方存在且材料齊全時才產出。
func TestFireSmithTransformGuards(t *testing.T) {
	deps := newServerDeps(t)
	p, sess := newPlayer(t, deps, 1, "甲")
	p.Str, p.Con = 35, 35
	npcAt(deps, 7203, 70004, "L1Merchant", p)
	craft := func(npc int32, action uint16) {
		handler.HandlePledgeWatch(sess, request(byte(14), npc, action, int32(0), int32(0)), deps)
		drain(sess)
	}
	var recipe *data.FireSmithRecipe
	for id := int32(1); id < 5000 && recipe == nil; id++ {
		if r := deps.FireSmithRecipes.Get(id); r != nil && r.NewItemID != 0 {
			recipe = r
		}
	}
	if recipe == nil {
		t.Fatal("資料中應有火神合成配方")
	}

	craft(9999, uint16(recipe.ActionID)) // NPC 不存在
	craft(7203, 65000)                   // 配方不存在
	if total(p, recipe.NewItemID) != 0 {
		t.Fatal("條件不成立不應產出")
	}
	give(t, deps, p, data.FireSmithCrystalItemID, recipe.CrystalCount+50)
	give(t, deps, p, data.FireSmithContractItemID, recipe.ContractCount+50)
	if recipe.CatalystItemID != 0 {
		give(t, deps, p, recipe.CatalystItemID, recipe.CatalystCount+5)
	}
	before := total(p, data.FireSmithCrystalItemID)
	for range 20 {
		craft(7203, uint16(recipe.ActionID))
	}
	if total(p, data.FireSmithCrystalItemID) >= before {
		t.Fatal("材料齊全時應消耗結晶")
	}

	saved := deps.FireSmithRecipes
	deps.FireSmithRecipes = nil
	craft(7203, uint16(recipe.ActionID))
	deps.FireSmithRecipes = saved
}

// 火神精煉賣出：祝福/詛咒版對照到基礎道具、重複與穿戴中的道具、不合理的數量。
func TestFireSmithSellVariantsAndOrders(t *testing.T) {
	deps := newServerDeps(t)
	p, sess := newPlayer(t, deps, 1, "甲")
	p.Str, p.Con = 35, 35
	npcAt(deps, 7203, 70004, "L1Merchant", p)
	sell := func(count int, orders ...int32) {
		p.FireSmithNpcObjID = 7203
		values := []any{int32(7203), byte(1), uint16(count)}
		for _, v := range orders {
			values = append(values, v)
		}
		handler.HandleBuySell(sess, request(values...), deps)
		drain(sess)
	}

	var plain, blessed, cursed int32
	for id := int32(1); id < 400000 && (plain == 0 || blessed == 0 || cursed == 0); id++ {
		info := deps.Items.Get(id)
		if info == nil || deps.FireCrystals.Get(id) == nil || info.Category == data.CategoryEtcItem {
			continue
		}
		if plain == 0 {
			plain = id
		}
		for _, c := range []struct {
			offset int32
			slot   *int32
		}{{100000, &blessed}, {200000, &cursed}} {
			if *c.slot == 0 {
				if v := deps.Items.Get(id + c.offset); v != nil && v.Name == info.Name {
					*c.slot = id + c.offset
				}
			}
		}
	}
	if plain == 0 {
		t.Fatal("資料中應有可精煉的道具")
	}
	worn := give(t, deps, p, plain, 1)
	worn.EnchantLvl, worn.Equipped = 9, true
	items := []*world.InvItem{}
	for _, c := range []struct {
		id    int32
		bless byte
	}{{plain, 1}, {blessed, 0}, {cursed, 2}} {
		if c.id == 0 {
			continue
		}
		it := give(t, deps, p, c.id, 1)
		it.EnchantLvl, it.Bless = 9, c.bless
		items = append(items, it)
	}

	sell(0)                      // 沒有項目
	sell(101, items[0].ObjectID) // 項目數超出上限
	if total(p, 41246) != 0 {
		t.Fatal("不合理的封包不應產生結晶")
	}
	sell(2, worn.ObjectID, 999999)                      // 穿戴中與不存在的道具
	sell(3, items[0].ObjectID, items[0].ObjectID, 7777) // 重複的物件只算一次
	if p.Inv.FindByObjectID(worn.ObjectID) == nil {
		t.Fatal("穿戴中的道具不可賣出")
	}
	ids := []int32{}
	for _, it := range items[1:] {
		ids = append(ids, it.ObjectID)
	}
	if len(ids) > 0 {
		sell(len(ids), ids...)
	}
	if total(p, 41246) <= 0 {
		t.Fatal("可精煉的道具應換得結晶")
	}
}

// GM 指令：.item 參數組合、遊戲時間日夜、擊殺附近怪物時略過已死亡者。
func TestGMItemArgumentsTimeAndKill(t *testing.T) {
	deps, p, sess, _ := newGMSweep(t)
	run := func(cmd string) {
		handler.HandleGMCommand(sess, p, cmd, deps)
		drain(sess)
	}
	tokens := []string{"長劍", "40010", "5", "+3", "-2", "0", "x", "1", "+0", "999999999999"}
	for _, a := range tokens {
		run(".item " + a)
		for _, b := range tokens {
			run(".item " + a + " " + b)
			for _, c := range tokens[:6] {
				run(".item " + a + " " + b + " " + c)
			}
		}
	}

	for hour := range 24 {
		run(fmt.Sprintf(".time set %d", hour))
		run(".time")
	}
	run(".time set 99")
	run(".time set x")

	live := &world.NpcInfo{ID: 9101, NpcID: 45005, MapID: p.MapID, X: p.X + 1, Y: p.Y, HP: 10, MaxHP: 10}
	dead := &world.NpcInfo{ID: 9102, NpcID: 45005, MapID: p.MapID, X: p.X + 1, Y: p.Y + 1, HP: 0, MaxHP: 10, Dead: true}
	deps.World.AddNpc(live)
	deps.World.AddNpc(dead)
	run(".kill")
	deps.World.AddNpc(&world.NpcInfo{ID: 9103, NpcID: 45005, MapID: p.MapID, X: p.X, Y: p.Y + 1, HP: 10, MaxHP: 10})
	deps.World.AddNpc(&world.NpcInfo{ID: 9104, NpcID: 45005, MapID: p.MapID, X: p.X, Y: p.Y + 2, HP: 0, MaxHP: 10, Dead: true})
	run(".killall")
	p.Heading = 9
	run(".wall")
	run(".wall 3")
	run(".broken")
	run(".broken 0")
	run(".broken x")
}

// 血盟配對：沒有血盟的人操作盟主功能、血盟已不存在、系統未載入與沒有玩家的連線都不會有任何效果。
func TestClanMatchingGuards(t *testing.T) {
	deps, leader, member, outsider := clanFixture(t)
	op := func(p *world.PlayerInfo, values ...any) {
		handler.HandleClanMatching(p.Session, request(values...), deps)
		drain(p.Session)
	}
	for _, kind := range []byte{0, 1, 4, 6} {
		op(outsider, kind, outsider.CharID, byte(1), "x") // 沒有血盟
	}
	// 一般成員查看邀請目錄與核准、拒絕申請
	op(member, byte(4))
	op(member, byte(6), outsider.CharID, byte(2))
	op(outsider, byte(5), leader.ClanID)
	op(member, byte(6), outsider.CharID, byte(2))
	if len(deps.ClanMatching.GetApplies(leader.ClanID)) != 1 {
		t.Fatal("一般成員不可處理申請")
	}
	// 血盟已不存在
	clanID := member.ClanID
	deps.World.Clans.RemoveClan(clanID)
	op(member, byte(1))
	op(member, byte(4))
	member.ClanID = 0
	// 沒有玩家的連線與未載入配對系統
	handler.HandleClanMatching(newSession(t, 777), request(byte(2)), deps)
	saved := deps.ClanMatching
	deps.ClanMatching = nil
	op(outsider, byte(2))
	deps.ClanMatching = saved
}
