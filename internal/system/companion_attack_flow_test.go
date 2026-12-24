package system

// 召喚獸與寵物的攻擊結算：擊殺、主人離線、寵物對寵物。

import (
	"testing"

	"github.com/l1jgo/server/internal/world"
)

// strikeUntil 重複攻擊直到條件成立；攻擊有機率失手，所以不能只打一次。
func strikeUntil(t *testing.T, strike func(), done func() bool) {
	t.Helper()
	for range 200 {
		if done() {
			return
		}
		strike()
	}
	t.Fatal("打了 200 次仍沒有達成條件")
}

func TestSummonKillsTarget(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")
	w.inField(t, p)
	ws := w.deps.World

	for _, ownerID := range []int32{p.CharID, 999} { // 999 代表主人已離線
		sum := &world.SummonInfo{ID: world.NextNpcID(), OwnerCharID: ownerID, NpcID: 45005, Level: 30,
			HP: 500, MaxHP: 500, Ranged: 1, AtkSpeed: 200, X: p.X + 1, Y: p.Y, MapID: p.MapID}
		ws.AddSummon(sum)
		mob := w.npc(t, 45005, p.X+2, p.Y)
		mob.Impl, mob.HP, mob.RespawnDelay, mob.AC = "L1Monster", 1, 10, 30
		sum.AggroTarget = mob.ID

		strikeUntil(t, func() { w.compAI.summonAttackTarget(sum) }, func() bool { return mob.Dead })
		if !mob.Dead || sum.AggroTarget != 0 || sum.AttackTimer != 3 {
			t.Errorf("主人 %d：怪死亡=%v 目標=%d 冷卻=%d", ownerID, mob.Dead, sum.AggroTarget, sum.AttackTimer)
		}
		// 目標已死亡時清掉仇恨
		sum.AggroTarget = mob.ID
		w.compAI.summonAttackTarget(sum)
		if sum.AggroTarget != 0 {
			t.Error("死亡目標應清除")
		}
		ws.RemoveSummon(sum.ID)
		ws.RemoveNpc(mob.ID)
		w.drain()
	}

	// 距離不夠時只移動不傷害
	sum := &world.SummonInfo{ID: world.NextNpcID(), OwnerCharID: p.CharID, NpcID: 45005, Level: 30,
		HP: 500, MaxHP: 500, Ranged: 1, X: p.X, Y: p.Y, MapID: p.MapID}
	ws.AddSummon(sum)
	far := w.npc(t, 45005, p.X+5, p.Y)
	sum.AggroTarget = far.ID
	w.compAI.summonAttackTarget(sum)
	if far.HP != far.MaxHP || sum.X == p.X {
		t.Errorf("遠目標：HP=%d 召喚獸 X=%d", far.HP, sum.X)
	}
}

func TestPetAttacksMonsterAndPet(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")
	other := w.player(t, 2, "乙")
	w.inField(t, p)
	ws := w.deps.World
	ws.UpdatePosition(other.SessionID, p.X+3, p.Y, p.MapID, 0)

	pet := func(owner int32, x int32) *world.PetInfo {
		info := &world.PetInfo{ID: world.NextNpcID(), OwnerCharID: owner, NpcID: highWolf, Level: 30,
			HP: 500, MaxHP: 500, STR: 60, Ranged: 1, AtkSpeed: 200, Exp: 100000,
			X: x, Y: p.Y, MapID: p.MapID}
		ws.AddPet(info)
		return info
	}

	mine := pet(p.CharID, p.X+1)
	mob := w.npc(t, 45005, p.X+2, p.Y)
	mob.Impl, mob.HP, mob.Exp = "L1Monster", 1, 50
	mine.AggroTarget = mob.ID
	before := mine.Exp
	strikeUntil(t, func() { w.compAI.petAttackTarget(mine) }, func() bool { return mob.Dead })
	if !mob.Dead || mine.Exp <= before {
		t.Errorf("擊殺：怪死亡=%v 寵物經驗 %d → %d", mob.Dead, before, mine.Exp)
	}

	// 主人離線的寵物擊殺仍要結算怪物死亡
	stray := pet(999, p.X+1)
	mob2 := w.npc(t, 45005, p.X+2, p.Y)
	mob2.Impl, mob2.HP, mob2.RespawnDelay = "L1Monster", 1, 10
	stray.AggroTarget = mob2.ID
	strikeUntil(t, func() { w.compAI.petAttackTarget(stray) }, func() bool { return mob2.Dead })
	if !mob2.Dead {
		t.Error("無主寵物擊殺後怪物應死亡")
	}

	// 寵物比賽：寵物對寵物
	rival := pet(other.CharID, p.X+2)
	rival.HP, rival.AC = 200, -30
	mine.AggroPetID = rival.ID
	strikeUntil(t, func() { w.compAI.petAttackPetTarget(mine) }, func() bool { return rival.HP < 200 })
	if rival.Dead {
		t.Fatalf("對手寵物 HP=%d 死亡=%v", rival.HP, rival.Dead)
	}
	rival.HP = 1
	strikeUntil(t, func() { w.compAI.petAttackPetTarget(mine) }, func() bool { return rival.Dead })
	if !rival.Dead || rival.HP != 0 {
		t.Errorf("對手寵物應死亡：HP=%d", rival.HP)
	}
	w.compAI.petAttackPetTarget(mine)
	if mine.AggroPetID != 0 {
		t.Error("死亡目標應清除")
	}

	// 距離不夠時不造成傷害
	farPet := pet(other.CharID, p.X+9)
	mine.AggroPetID = farPet.ID
	w.compAI.petAttackPetTarget(mine)
	if farPet.HP != 500 {
		t.Errorf("遠目標 HP=%d", farPet.HP)
	}
	w.drain()
}
