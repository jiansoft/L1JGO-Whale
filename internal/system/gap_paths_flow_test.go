package system

// 道具發放的後備路徑、斷線存檔失敗、材料不足與怪物特殊行動。

import (
	"testing"
	"time"

	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/persist"
	"github.com/l1jgo/server/internal/world"
	"go.uber.org/zap"
)

// 沒有 ItemCreate 時，各系統仍自行發放道具：可堆疊併疊、不可堆疊各自一格。
func TestItemGrantWithoutItemCreate(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")
	w.deps.ItemCreate = nil
	inn, svc, pets := NewInnSystem(w.deps), NewNpcServiceSystem(w.deps), w.deps.PetLife.(*PetSystem)
	grants := map[string]func(itemID, count int32) bool{
		"旅館": func(id, n int32) bool { _, ok := inn.giveInnItem(p.Session, p, id, n); return ok },
		"服務": func(id, n int32) bool { _, ok := svc.giveNpcServiceItem(p.Session, p, id, n); return ok },
	}
	for name, grant := range grants {
		p.Inv = world.NewInventory()
		if grant(999999, 1) {
			t.Fatalf("%s：不存在的道具不可發放", name)
		}
		if !grant(40010, 3) || !grant(40010, 2) || total(p, 40010) != 5 || p.Inv.Size() != 1 {
			t.Fatalf("%s：藥水應併成一疊 %d/%d", name, total(p, 40010), p.Inv.Size())
		}
		if !grant(35, 1) || !grant(35, 1) || p.Inv.Size() != 3 {
			t.Fatalf("%s：武器應各佔一格 %d", name, p.Inv.Size())
		}
		w.drain()
	}
	p.Inv = world.NewInventory()
	if it := pets.givePetCollarItem(p.Session, p, petCollarHigher); it == nil || total(p, petCollarHigher) != 1 {
		t.Fatal("項圈應發放")
	}
	if pets.givePetCollarItem(p.Session, p, 999999) != nil {
		t.Fatal("不存在的項圈不可發放")
	}
}

// 斷線時資料庫故障：每一段存檔失敗都不可中斷離開流程。
func TestLeaveWorldSurvivesDatabaseFailure(t *testing.T) {
	w := newFullWorld(t)
	db := closedDB(t)
	input := NewInputSystem(nil, nil, nil, 0, persist.NewAccountRepo(db), persist.NewCharacterRepo(db),
		persist.NewItemRepo(db), persist.NewBuffRepo(db), w.deps.World, w.deps.MapData, persist.NewPetRepo(db), zap.NewNop())
	haunted := NewHauntedHouseSystem(w.deps.World, w.deps)
	input.SetHauntedHouse(haunted)
	input.SetQuestWorld(NewQuestWorldSystem(w.deps.World, nil, w.deps))
	p, mate := w.player(t, 1, "甲"), w.player(t, 2, "乙")
	party := w.deps.World.Parties.CreateParty(p.CharID, mate.CharID, world.PartyTypeNormal)
	p.PartyID, mate.PartyID = party.LeaderID, party.LeaderID
	p.MapTimeUsed = map[int]int{53: 10}
	p.ActiveBuffs = map[int32]*world.ActiveBuff{4: activeBuff(4, 500)}

	if left := input.LeaveWorld(p.Session); left == nil || left.CharID != 1 {
		t.Fatal("應回傳離開的角色")
	}
	if w.deps.World.GetBySession(p.SessionID) != nil {
		t.Fatal("角色仍在世界中")
	}
	if mate.PartyID != 0 {
		t.Fatalf("兩人隊伍應解散：%d", mate.PartyID)
	}
	if input.LeaveWorld(p.Session) != nil {
		t.Fatal("重複離開應回 nil")
	}
}

// 施法材料不足時不施放，也不扣材料與魔力。
func TestSkillBlockedByMissingMaterials(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")
	w.inField(t, p)
	var tested int
	for id := int32(1); id < 250; id++ {
		sk := w.deps.Skills.Get(id)
		if sk == nil || sk.ItemConsumeID <= 0 || sk.ItemConsumeCount <= 0 {
			continue
		}
		resetPlayer(p, 2)
		p.Level, p.Str, p.Intel, p.Wis = 99, 35, 35, 35
		p.HP, p.MaxHP, p.MP, p.MaxMP = 5000, 5000, 5000, 5000
		p.Food, p.Lawful, p.ElfAttr = 225, 32767, 2
		p.KnownSpells = []int32{id}
		p.Inv = world.NewInventory()
		for i := range int32(12) {
			give(t, w.deps, p, 35+i%2, 1)
		}
		if sk.ItemConsumeCount > 1 {
			give(t, w.deps, p, int32(sk.ItemConsumeID), int32(sk.ItemConsumeCount)-1)
		}
		before := p.Inv.Size()
		w.skill.processSkill(handler.SkillRequest{SessionID: p.SessionID, SkillID: id, TargetID: p.CharID})
		if p.Inv.Size() != before || total(p, int32(sk.ItemConsumeID)) != max(int32(sk.ItemConsumeCount)-1, 0) {
			t.Fatalf("技能 %d 材料不足卻有異動", id)
		}
		tested++
		w.drain()
	}
	if tested == 0 {
		t.Fatal("沒有需要材料的技能")
	}
}

// 怪物遠程攻擊喚醒目標；守衛擊殺通緝犯會消去兩次 PK 紀錄（守衛與死亡各一次）。
func TestNpcRangedAttackWakesAndGuardKill(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")
	w.inField(t, p)
	guard := w.npc(t, 45005, p.X+3, p.Y)
	guard.Impl, guard.Ranged, guard.AtkDmg, guard.DEX = "L1Guard", 10, 5000, 127
	for range 40 {
		if p.Dead {
			break
		}
		p.HP, p.Sleeped, p.PKCount, p.WantedTicks, p.AC = 1, true, 3, 100, 10
		w.npcAI.npcRangedAttack(guard, p)
		if p.Sleeped {
			t.Fatal("被攻擊應解除睡眠")
		}
		w.drain()
	}
	if !p.Dead || p.HP != 0 || p.PKCount != 1 || p.WantedTicks != 0 {
		t.Fatalf("死亡=%v HP=%d PK=%d", p.Dead, p.HP, p.PKCount)
	}
}

// 怪物把周圍玩家變形：有控制戒指的人自己選，GM 隱身與屍體略過。
func TestNpcPolymorphSkill(t *testing.T) {
	w := newFullWorld(t)
	p, ringed, dead := w.player(t, 1, "甲"), w.player(t, 2, "乙"), w.player(t, 3, "丙")
	w.inField(t, p)
	for i, other := range []*world.PlayerInfo{ringed, dead} {
		w.deps.World.UpdatePosition(other.SessionID, p.X+int32(i)+1, p.Y, p.MapID, 0)
	}
	dead.Dead = true
	ring := give(t, w.deps, ringed, 20281, 1)
	ringed.Equip.Set(world.SlotRing1, ring)
	npc := w.npc(t, 45005, p.X, p.Y+1)

	if w.npcAI.executeNpcPolyLikeJava(npc, 0, 1) || w.npcAI.executeNpcPolyLikeJava(nil, 1, 1) {
		t.Fatal("無效參數不應成功")
	}
	var polyID int32
	for _, id := range []int32{29, 945, 947, 979, 1037, 1039, 3784, 6137} {
		if poly := w.deps.Polys.GetByID(id); poly != nil && poly.IsMatchCause(4) {
			polyID = id
			break
		}
	}
	w.npcAI.executeNpcPolyLikeJava(npc, polyID, 1)
	w.npcAI.executeNpcPolyLikeJava(npc, 999999, 1)
	if hasPolymorphControlRing(ringed) && !ringed.PendingPolySkill {
		t.Fatal("配戴控制戒指應開啟選單")
	}
	if dead.PolyID != 0 {
		t.Fatal("死亡玩家不應變形")
	}
}

// 走路型門衛：抵達目的地才停下，死亡直接結束。
func TestDragonDoorKeeperWalks(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")
	w.inField(t, p)
	s := NewDragonDoorSystem(w.deps.World, w.deps)
	npc := w.npc(t, 45005, p.X+1, p.Y+1)
	k := &keeperEntry{npcObjID: npc.ID, npcID: 70932, lifetime: 1000}
	for _, c := range []struct {
		speed  int16
		dx, dy int32
	}{{0, 6, 2}, {200, -6, -2}, {1000, 1, -8}} {
		npc.MoveSpeed = c.speed
		k.arrived, k.moveTimer = false, 0
		k.profile.targetX, k.profile.targetY = npc.X+c.dx, npc.Y+c.dy
		for range 400 {
			if k.arrived {
				break
			}
			s.tickWalkingKeeper(k, npc)
			s.Update(200 * time.Millisecond)
		}
		if k.moveTimer < 0 {
			t.Fatalf("移動冷卻異常：%d", k.moveTimer)
		}
		w.drain()
	}
	npc.Dead, k.arrived = true, false
	s.tickWalkingKeeper(k, npc)
	if !k.arrived {
		t.Fatal("死亡門衛應結束移動")
	}
}
