package system

// 寵物：馴服、項圈收放、給予道具與裝備、進化、死亡、解散的流程測試。

import (
	"context"
	"testing"

	"github.com/l1jgo/server/internal/persist"
	"github.com/l1jgo/server/internal/world"
)

const (
	tooth    int32 = 40749 // 寵物武器
	petArmor int32 = 40759 // 寵物防具
	highWolf int32 = 45686 // 可裝備的高等寵物
	wildDog  int32 = 45034 // 牧羊犬（不可裝備）
)

type petFlow struct {
	*fullWorld
	pets  *PetSystem
	owner *world.PlayerInfo
}

func newPetFlow(t *testing.T) *petFlow {
	t.Helper()
	db := newFlowDB(t)
	w := newFullWorld(t)
	w.deps.PetRepo = persist.NewPetRepo(db)
	f := &petFlow{fullWorld: w, pets: w.deps.PetLife.(*PetSystem), owner: w.player(t, 1, "飼主")}
	f.owner.Cha = 60
	return f
}

// adopt 建立一隻指定種類的寵物與對應項圈。
func (f *petFlow) adopt(t *testing.T, npcID int32) (*world.PetInfo, *world.InvItem) {
	t.Helper()
	collar := give(t, f.deps, f.owner, petCollarNormal, 1)
	if err := f.deps.PetRepo.Save(context.Background(), &persist.PetRow{
		ItemObjID: collar.ObjectID, NpcID: npcID, Name: "寵物", Level: 30, HP: 200, MaxHP: 200, MP: 50, MaxMP: 50, Food: world.PetFoodNew,
	}); err != nil {
		t.Fatal(err)
	}
	f.useCollar(t, collar)
	f.drain()
	pet := f.deps.World.GetPetByItemObjID(collar.ObjectID)
	if pet == nil {
		t.Fatal("項圈應召喚出寵物")
	}
	return pet, collar
}

// useCollar 帶著召喚笛點項圈。
func (f *petFlow) useCollar(t *testing.T, collar *world.InvItem) {
	t.Helper()
	give(t, f.deps, f.owner, petFlute, 1)
	f.pets.UsePetCollar(f.owner.Session, f.owner, collar)
}

func (f *petFlow) give(t *testing.T, pet *world.PetInfo, itemID int32) *world.InvItem {
	t.Helper()
	it := give(t, f.deps, f.owner, itemID, 1)
	f.pets.GiveToPet(f.owner.Session, f.owner, pet, it, 1)
	f.drain()
	return it
}

// TestPetEquipmentSurvivesCollarAndDismiss 交給寵物的裝備在收回、解散後必須回到主人背包。
func TestPetEquipmentSurvivesCollarAndDismiss(t *testing.T) {
	f := newPetFlow(t)
	ways := []struct {
		name string
		do   func(pet *world.PetInfo, collar *world.InvItem)
	}{
		{"收回項圈", func(_ *world.PetInfo, collar *world.InvItem) {
			f.pets.UsePetCollar(f.owner.Session, f.owner, collar)
		}},
		{"解散", func(pet *world.PetInfo, _ *world.InvItem) {
			f.pets.HandlePetAction(f.owner.Session, f.owner, pet, "dismiss")
		}},
		{"取回物品指令", func(pet *world.PetInfo, _ *world.InvItem) {
			f.pets.HandlePetAction(f.owner.Session, f.owner, pet, "getitem")
			f.pets.HandlePetAction(f.owner.Session, f.owner, pet, "dismiss")
		}},
		{"斷線", func(*world.PetInfo, *world.InvItem) {
			(&InputSystem{worldState: f.deps.World}).cleanupCompanions(f.owner)
		}},
	}
	for _, way := range ways {
		resetPlayer(f.owner, 1)
		f.owner.Cha = 60
		pet, collar := f.adopt(t, highWolf)
		weapon := f.give(t, pet, tooth)
		armor := f.give(t, pet, petArmor)
		if total(f.owner, tooth) != 0 || len(pet.Items) != 2 {
			t.Fatalf("%s：裝備應轉到寵物身上", way.name)
		}
		f.pets.UsePetItem(f.owner.Session, pet, 0)
		f.pets.UsePetItem(f.owner.Session, pet, 1)
		if pet.WeaponObjID != weapon.ObjectID || pet.ArmorObjID != armor.ObjectID {
			t.Fatalf("%s：應裝備上 %d %d", way.name, pet.WeaponObjID, pet.ArmorObjID)
		}

		// 存檔內容必須包含寵物身上的裝備，重啟後才不會遺失
		saved := f.deps.World.InventoryForSave(f.owner)
		if saved.FindByObjectID(weapon.ObjectID) == nil || saved.FindByObjectID(armor.ObjectID) == nil {
			t.Fatalf("%s：存檔內容缺少寵物裝備", way.name)
		}

		way.do(pet, collar)
		f.drain()
		for _, id := range []int32{weapon.ObjectID, armor.ObjectID} {
			got := f.owner.Inv.FindByObjectID(id)
			if got == nil || got.Equipped {
				t.Fatalf("%s：裝備 %d 未回到背包", way.name, id)
			}
		}
		if n := len(f.deps.World.InventoryForSave(f.owner).Items); n != len(f.owner.Inv.Items) {
			t.Fatalf("%s：存檔內容重複 %d != %d", way.name, n, len(f.owner.Inv.Items))
		}
		for _, p := range f.deps.World.GetPetsByOwner(f.owner.CharID) {
			f.deps.World.RemovePet(p.ID)
		}
	}
}

// TestTameNpc 馴服：成功取得項圈與寵物，原生怪排入重生；條件不符則什麼都不做。
func TestTameNpc(t *testing.T) {
	f := newPetFlow(t)
	ws := f.deps.World
	wild := func() *world.NpcInfo {
		npc := f.npc(t, wildDog, f.owner.X+1, f.owner.Y)
		npc.HP, npc.RespawnDelay = npc.MaxHP/4, 1
		return npc
	}

	healthy := wild()
	healthy.HP = healthy.MaxHP
	f.pets.TameNpc(f.owner.Session, f.owner, healthy)
	f.owner.Cha = 0
	f.owner.ClassType = 1
	f.pets.TameNpc(f.owner.Session, f.owner, wild())
	if total(f.owner, petCollarNormal) != 0 || len(ws.GetPetsByOwner(f.owner.CharID)) != 0 {
		t.Fatal("血量過高或魅力不足不應馴服")
	}

	f.owner.Cha = 60
	for class := range int16(7) {
		f.owner.ClassType = class
		npc := wild()
		before := ws.NpcCount()
		f.pets.TameNpc(f.owner.Session, f.owner, npc)
		f.drain()
		pets := ws.GetPetsByOwner(f.owner.CharID)
		if len(pets) != 1 || f.owner.Inv.FindByObjectID(pets[0].ItemObjID) == nil {
			t.Fatalf("職業 %d 應馴服成功", class)
		}
		if !npc.Dead || npc.RespawnTimer == 0 || ws.NpcCount() != before {
			t.Fatal("野生怪應離場並等待重生")
		}
		w := NewNpcRespawnSystem(ws, f.deps.MapData, f.deps)
		for range npc.RespawnDelay*5 + 30 {
			w.Update(0)
		}
		if npc.Dead {
			t.Fatal("野生怪應重生")
		}
		ws.RemovePet(pets[0].ID)
		ws.RemoveNpc(npc.ID)
	}
}

// TestPetCommandsItemsAndEvolution 寵物指令、藥水與食物、進化、經驗與死亡。
func TestPetCommandsItemsAndEvolution(t *testing.T) {
	f := newPetFlow(t)
	ws := f.deps.World
	pet, collar := f.adopt(t, wildDog)
	sess := f.owner.Session

	for action, status := range map[string]world.PetStatus{
		"aggressive": world.PetStatusAggressive, "defensive": world.PetStatusDefensive,
		"stay": world.PetStatusRest, "extend": world.PetStatusExtend, "alert": world.PetStatusAlert,
	} {
		f.pets.HandlePetAction(sess, f.owner, pet, action)
		if pet.Status != status {
			t.Errorf("指令 %s 後狀態 %d", action, pet.Status)
		}
	}
	f.owner.Level = 1
	// map 走訪順序不固定，先回到非主動狀態才驗得出是否服從
	pet.Status = world.PetStatusRest
	f.pets.HandlePetAction(sess, f.owner, pet, "aggressive")
	if pet.Status == world.PetStatusAggressive {
		t.Error("主人等級不足時寵物不服從")
	}
	f.owner.Level = 60
	f.pets.HandlePetAction(sess, f.owner, pet, "attackchr")
	f.pets.HandlePetAction(sess, f.owner, pet, "changename")
	if f.owner.TempID != pet.ID {
		t.Error("改名應記住寵物")
	}
	other, _ := f.adopt(t, wildDog)
	other.Name = "大白"
	pet.Name = f.deps.Npcs.Get(wildDog).Name
	for _, c := range []struct{ to, want string }{
		{"   ", pet.Name},
		{"一二三四五六七八九十一二三四五六七", pet.Name},
		{"大白", pet.Name}, // 還沒存檔的寵物也算
		{"寵物", pet.Name}, // 資料庫裡已經有
		{"  小黑  ", "小黑"},
		{"小花", "小黑"}, // 只能改一次
	} {
		if f.pets.HandlePetNameChange(sess, f.owner, pet.ID, c.to); pet.Name != c.want {
			t.Errorf("改名成 %q 後是 %q，應該是 %q", c.to, pet.Name, c.want)
		}
	}
	f.pets.HandlePetNameChange(sess, f.owner, pet.ID+100, "無")
	f.pets.CollectPet(other, f.owner)
	f.drain()

	// 藥水：滿血或已加速時不消耗
	red := give(t, f.deps, f.owner, 40010, 3)
	f.pets.GiveToPet(sess, f.owner, pet, red, 1)
	pet.HP = 10
	f.pets.GiveToPet(sess, f.owner, pet, red, 1)
	if pet.HP != 30 || total(f.owner, 40010) != 2 {
		t.Errorf("紅水 HP=%d 剩 %d", pet.HP, total(f.owner, 40010))
	}
	pet.HP = pet.MaxHP - 1
	f.pets.GiveToPet(sess, f.owner, pet, red, 1)
	if pet.HP != pet.MaxHP {
		t.Error("回復不可超過上限")
	}
	pet.Statuses = nil
	green := give(t, f.deps, f.owner, 40013, 2)
	f.pets.GiveToPet(sess, f.owner, pet, green, 1)
	f.pets.GiveToPet(sess, f.owner, pet, green, 1)
	if pet.SpeedState() != world.NpcSpeedHaste || total(f.owner, 40013) != 1 {
		t.Errorf("綠水 速度=%d 剩 %d", pet.SpeedState(), total(f.owner, 40013))
	}
	f.give(t, pet, 40064) // 一般食物：吃掉
	f.give(t, pet, tooth) // 牧羊犬不可裝備
	if total(f.owner, 40064) != 0 || total(f.owner, tooth) != 1 || len(pet.Items) != 0 {
		t.Error("食物應被吃掉、裝備應退回")
	}

	f.pets.AddPetExp(pet, -1)
	level, maxHP := pet.Level, pet.MaxHP
	f.pets.AddPetExp(pet, 50_000_000)
	if pet.Level <= level || pet.MaxHP <= maxHP || pet.Level > 50 {
		t.Errorf("經驗升級 %d→%d", level, pet.Level)
	}
	if p := f.pets.PetExpPercent(pet); p < 0 || p > 100 {
		t.Errorf("經驗百分比 %d", p)
	}
	exp := pet.Exp
	f.pets.PetDie(pet)
	if !pet.Dead || pet.HP != 0 || pet.Exp != exp {
		t.Error("死亡不扣經驗")
	}

	// 重新召喚後進化
	f.useCollar(t, collar)
	f.useCollar(t, collar)
	f.drain()
	pet = ws.GetPetByItemObjID(collar.ObjectID)
	if pet == nil || pet.Dead || pet.HP != pet.MaxHP {
		t.Fatal("重新召喚應滿血")
	}
	pet.Level = 30
	evolved := f.deps.PetTypes.Get(wildDog)
	stone := f.give(t, pet, evolved.EvolvItemID)
	pets := ws.GetPetsByOwner(f.owner.CharID)
	if len(pets) != 1 || pets[0].NpcID != evolved.EvolvNpcID || f.owner.Inv.FindByObjectID(stone.ObjectID) != nil {
		t.Fatalf("應進化為 %d：%+v", evolved.EvolvNpcID, pets)
	}
	if f.owner.Inv.FindByObjectID(collar.ObjectID) != nil || f.owner.Inv.FindByObjectID(pets[0].ItemObjID) == nil {
		t.Fatal("進化應換發新項圈")
	}
}

// TestPetMatch 寵物比賽：雙方進場、分出勝負、發獎牌後送回村莊。
func TestPetMatch(t *testing.T) {
	f := newPetFlow(t)
	ws := f.deps.World
	match := NewPetMatchSystem(f.deps)
	rival := f.player(t, 2, "對手")
	third := f.player(t, 3, "旁觀")

	enter := func(p *world.PlayerInfo) *world.InvItem {
		collar := give(t, f.deps, p, petCollarNormal, 1)
		if err := f.deps.PetRepo.Save(context.Background(), &persist.PetRow{
			ItemObjID: collar.ObjectID, NpcID: highWolf, Name: "寵物", Level: 30, HP: 300, MaxHP: 300,
		}); err != nil {
			t.Fatal(err)
		}
		if !match.EnterPetMatch(p.Session, p, collar.ObjectID) {
			t.Fatalf("%s 報名失敗", p.Name)
		}
		return collar
	}
	medals := func(p *world.PlayerInfo) int32 { return total(p, petMatchMedalID) }
	cleared := func(players ...*world.PlayerInfo) {
		t.Helper()
		for _, p := range players {
			if p.MapID != petMatchReturnMap || len(ws.GetPetsByOwner(p.CharID)) != 0 {
				t.Fatalf("%s 應被送回且寵物移除", p.Name)
			}
		}
	}

	// 等不到對手
	enter(f.owner)
	for range 301 {
		match.TickPetMatches()
	}
	cleared(f.owner)

	// 一方寵物死亡
	enter(f.owner)
	enter(rival)
	if match.EnterPetMatch(third.Session, third, 0) {
		t.Fatal("比賽中不可再報名")
	}
	ws.GetPetsByOwner(rival.CharID)[0].Dead = true
	match.TickPetMatches()
	cleared(f.owner, rival)
	if medals(f.owner) != 3 || medals(rival) != 1 {
		t.Fatalf("獎牌 %d/%d", medals(f.owner), medals(rival))
	}

	// 超時平手
	enter(rival)
	enter(f.owner)
	for range petMatchTimeout {
		match.TickPetMatches()
	}
	cleared(f.owner, rival)
	if medals(f.owner) != 4 || medals(rival) != 2 {
		t.Fatalf("平手獎牌 %d/%d", medals(f.owner), medals(rival))
	}

	// 已帶著寵物、或項圈沒有寵物資料時不可報名
	f.adopt(t, highWolf)
	if match.EnterPetMatch(f.owner.Session, f.owner, 0) || match.EnterPetMatch(rival.Session, rival, 1) {
		t.Fatal("不應可報名")
	}
}

// 等待中的玩家離場時讓出位置；雙方寵物同時死亡或超時算平手，各得一個獎牌。
func TestPetMatchLeaversAndDraws(t *testing.T) {
	f := newPetFlow(t)
	ws := f.deps.World
	match := NewPetMatchSystem(f.deps)
	rival := f.player(t, 2, "對手")
	collars := map[*world.PlayerInfo]*world.InvItem{}
	enter := func(p *world.PlayerInfo) {
		t.Helper()
		collar := collars[p]
		if collar == nil {
			collar = give(t, f.deps, p, petCollarNormal, 1)
			collars[p] = collar
			if err := f.deps.PetRepo.Save(context.Background(), &persist.PetRow{
				ItemObjID: collar.ObjectID, NpcID: highWolf, Name: p.Name, Level: 30, HP: 300, MaxHP: 300,
			}); err != nil {
				t.Fatal(err)
			}
		}
		if !match.EnterPetMatch(p.Session, p, collar.ObjectID) {
			t.Fatalf("%s 報名失敗", p.Name)
		}
	}
	leave := func(p *world.PlayerInfo) {
		for _, pet := range ws.GetPetsByOwner(p.CharID) {
			ws.RemovePet(pet.ID)
		}
		p.MapID = petMatchReturnMap
	}

	// 第一位離場後，下一位報名者成為新的等待者
	enter(f.owner)
	leave(f.owner)
	enter(rival)
	if slot := match.slots[0]; slot.Status != pmStatusReady1 || slot.Pc1CharID != rival.CharID {
		t.Fatalf("slot=%+v", slot)
	}
	// 對手加入後兩邊都在：開打。雙方寵物同時死亡算平手
	enter(f.owner)
	if match.slots[0].Status != pmStatusPlaying {
		t.Fatalf("應開始比賽：%+v", match.slots[0])
	}
	for _, p := range []*world.PlayerInfo{f.owner, rival} {
		ws.GetPetsByOwner(p.CharID)[0].Dead = true
	}
	match.TickPetMatches()
	if total(f.owner, petMatchMedalID) != 1 || total(rival, petMatchMedalID) != 1 {
		t.Fatalf("平手獎牌：%d / %d", total(f.owner, petMatchMedalID), total(rival, petMatchMedalID))
	}

	// 超時也是平手
	enter(f.owner)
	enter(rival)
	for range petMatchTimeout {
		match.TickPetMatches()
	}
	if match.slots[0].Status != pmStatusNone || total(rival, petMatchMedalID) != 2 {
		t.Fatalf("超時：status=%d 獎牌=%d", match.slots[0].Status, total(rival, petMatchMedalID))
	}

	// 雙方都離場：位置清空；開賽時寵物不在則直接結束
	enter(f.owner)
	enter(rival)
	leave(f.owner)
	leave(rival)
	if got := match.getSlotStatus(0); got != pmStatusNone {
		t.Fatalf("雙方離場後 status=%d", got)
	}
	match.slots[0] = PetMatchSlot{Status: pmStatusPlaying, Pc1CharID: f.owner.CharID, Pc2CharID: rival.CharID}
	match.startMatch(0)
	if match.slots[0].Status != pmStatusNone {
		t.Error("沒有寵物時應結束比賽")
	}
	if total(f.owner, petMatchMedalID) != 2 {
		t.Errorf("不在競技場不可領獎牌：%d", total(f.owner, petMatchMedalID))
	}
}
