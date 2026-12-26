package system

import (
	"testing"
	"time"

	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/world"
)

const (
	mapFishing int16 = 5300 // 不能帶寵物、不能用創造怪物魔杖
	mapArena   int16 = 88   // 不能復活
)

// 寵物與召喚獸進不去的地圖，牠們留在原地休息，主人回來才跟上（Java: Teleportation、noTarget）。
func TestCompanionsStayBehind(t *testing.T) {
	f := newCompanionField(t)
	sum := f.addSummon(true)
	pet, owner := f.pet, f.owner
	pet.Status, sum.Status = world.PetStatusAggressive, world.SummonAggressive
	pet.AggroTarget, sum.AggroTarget = f.mob.ID, f.mob.ID
	home, x, y := owner.MapID, owner.X, owner.Y

	handler.TeleportPlayer(owner.Session, owner, 32700, 32800, mapFishing, 0, f.deps)
	f.companionTick(5)
	if pet.MapID != home || sum.MapID != home {
		t.Fatalf("寵物在 %d、召喚獸在 %d，應留在 %d", pet.MapID, sum.MapID, home)
	}
	if pet.Status != world.PetStatusRest || sum.Status != world.SummonRest || pet.AggroTarget != 0 || sum.AggroTarget != 0 {
		t.Errorf("留在原地應休息：%v %v", pet.Status, sum.Status)
	}

	handler.TeleportPlayer(owner.Session, owner, x+30, y, home, 0, f.deps)
	if chebyshev(pet.X, pet.Y, owner.X, owner.Y) > 2 || chebyshev(sum.X, sum.Y, owner.X, owner.Y) > 2 {
		t.Error("主人回到允許的地圖，寵物與召喚獸應跟上")
	}

	f.deps.MapData = nil
	if !handler.MapTakesPets(mapFishing, f.deps) {
		t.Error("沒有地圖資料時不限制")
	}
}

// 不能帶寵物的地圖也不能領出寵物。
func TestPetCollarBlockedByMap(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")
	w.deps.World.UpdatePosition(p.SessionID, p.X, p.Y, mapFishing, 0)
	collar := give(t, w.deps, p, 40314, 1)
	give(t, w.deps, p, petFlute, 1)
	NewPetSystem(w.deps).UsePetCollar(p.Session, p, collar)
	if !hasServerMessage(drainSkillTestPackets(p.Session), 563) || len(w.deps.World.GetPetsByOwner(p.CharID)) != 0 || total(p, petFlute) != 1 {
		t.Error("應提示無法在這裡使用，且不扣笛子")
	}
}

func TestMonsterWandBlockedByMap(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")
	wand := give(t, w.deps, p, 40006, 1)
	use := func(mapID int16) int {
		w.deps.World.UpdatePosition(p.SessionID, p.X, p.Y, mapID, 0)
		wand.ChargeCount = 5
		before := len(w.deps.World.NpcList())
		w.deps.ItemUse.(*ItemUseSystem).useCreateMonsterWand(p.Session, p, wand)
		w.drain()
		return len(w.deps.World.NpcList()) - before
	}
	if n := use(mapFishing); n != 0 || wand.ChargeCount != 5 {
		t.Errorf("禁止的地圖叫出 %d 隻，剩 %d 次", n, wand.ChargeCount)
	}
	if n := use(sweepMap); n != 1 || wand.ChargeCount != 4 {
		t.Errorf("一般地圖叫出 %d 隻，剩 %d 次", n, wand.ChargeCount)
	}
}

// 不能復活的地圖，返生術不會跳出同意視窗。
func TestResurrectionSkillBlockedByMap(t *testing.T) {
	w := newFullWorld(t)
	caster, dead := w.player(t, 1, "法師"), w.player(t, 2, "死者")
	for _, tt := range []struct {
		mapID int16
		want  int32
	}{{mapArena, 0}, {sweepMap, 61}} {
		for _, p := range []*world.PlayerInfo{caster, dead} {
			w.deps.World.UpdatePosition(p.SessionID, p.X, p.Y, tt.mapID, 0)
		}
		dead.Dead, dead.HP, dead.PendingResSkill = true, 0, 0
		w.deps.Skill.(*SkillSystem).executeResurrection(caster.Session, caster, w.deps.Skills.Get(61), dead.CharID)
		w.drain()
		if dead.PendingResSkill != tt.want {
			t.Errorf("地圖 %d：等待復活的技能 %d，應為 %d", tt.mapID, dead.PendingResSkill, tt.want)
		}
	}
}

// 死亡抵掉一次 PK 並解除通緝；沒有死亡懲罰的地圖不會。
func TestDeathForgivesPK(t *testing.T) {
	f := newDeathField(t)
	for _, tt := range []struct {
		mapID      int16
		pk, wantPK int32
		wanted     bool
	}{
		{sweepMap, 5, 4, false},
		{sweepMap, 0, 0, false},
		{5153, 5, 5, true},
	} {
		f.deps.World.UpdatePosition(f.victim.SessionID, f.victim.X, f.victim.Y, tt.mapID, 0)
		f.victim.Dead, f.victim.PKCount, f.victim.LastPK = false, tt.pk, new(time.Now())
		f.deps.Death.KillPlayer(f.victim, "測試")
		f.drain()
		if f.victim.PKCount != tt.wantPK || f.victim.Wanted() != tt.wanted {
			t.Errorf("地圖 %d：PK %d → %d 通緝 %v", tt.mapID, tt.pk, f.victim.PKCount, f.victim.Wanted())
		}
	}
}
