package system

import (
	"testing"

	"github.com/l1jgo/server/internal/world"
)

func TestPetLevelUpAndEnchantFadeNotices(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")
	pet := &world.PetInfo{ID: world.NextNpcID(), OwnerCharID: p.CharID, NpcID: 45034, Name: "小黑", Level: 5, HP: 10, MaxHP: 10, X: p.X, Y: p.Y, MapID: p.MapID}
	w.deps.World.AddPet(pet)
	pets := w.deps.PetLife.(*PetSystem)
	w.drain()
	pets.AddPetExp(pet, 1)
	if hasServerMessage(drainSkillTestPackets(p.Session), msgPetLevelUp) {
		t.Error("還沒升級不該通知")
	}
	pets.AddPetExp(pet, int32(w.deps.Scripting.ExpForLevel(7)))
	if pet.Level < 7 || !hasServerMessage(drainSkillTestPackets(p.Session), msgPetLevelUp) {
		t.Errorf("升到 %d 級要通知主人", pet.Level)
	}

	sword := give(t, w.deps, p, 1, 1)
	sword.DmgByMagic, sword.DmgMagicExpiry = 5, 2
	w.drain()
	for i, want := range []bool{false, true, false} {
		tickItemMagicEnchants(p, 1, w.deps)
		if got := hasServerMessage(drainSkillTestPackets(p.Session), msgEnchantFaded); got != want {
			t.Errorf("第 %d 次：通知附魔結束=%v", i+1, got)
		}
	}
}

// 友好度任務變身後，傷不了同陣營的魔族；其他怪物照常。
func TestCampFormsCannotHurtTheirOwn(t *testing.T) {
	for _, c := range []struct {
		gfx, npcID int32
		immune     bool
	}{
		{gfxYaheeAlly, 46068, true}, {gfxYaheeAlly, 46091, true}, {gfxYaheeAlly, 46092, false}, {gfxYaheeAlly, 45005, false},
		{gfxBalrogAlly, 46092, true}, {gfxBalrogAlly, 46106, true}, {gfxBalrogAlly, 46107, false}, {gfxBalrogAlly, 46091, false},
		{0, 46068, false},
	} {
		p, npc := &world.PlayerInfo{TempCharGfx: c.gfx}, &world.NpcInfo{NpcID: c.npcID, Impl: "L1Monster"}
		if hurt := playerDamageToNpc(p, npc, 10); (hurt == 0) != c.immune {
			t.Errorf("外型 %d 打 %d 的傷害是 %d", c.gfx, c.npcID, hurt)
		}
	}
}

func TestCannotDropItemsInInn(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")
	sword := give(t, w.deps, p, 1, 1)
	for _, c := range []struct {
		mapID int16
		drops bool
	}{{mapFirstInn, false}, {mapLastInn, false}, {sweepMap, true}} {
		p.MapID = c.mapID
		w.drain()
		w.deps.ItemGround.DropItem(p.Session, p, sword.ObjectID, 1)
		refused := hasServerMessage(drainSkillTestPackets(p.Session), msgCannotPlaceHere)
		if dropped := total(p, 1) == 0; dropped != c.drops || refused == c.drops {
			t.Errorf("地圖 %d：丟得掉=%v 被拒絕=%v", c.mapID, dropped, refused)
		}
	}
}

// 第一個動手的人多得到最大血量十分之一的仇恨，只有一次，重生後重新計算。
func TestFirstAttackerGetsExtraHate(t *testing.T) {
	w := newFullWorld(t)
	npc := w.npc(t, 45005, sweepX, sweepY)
	npc.MaxHP = 500
	AddHate(npc, 1, 0)
	AddHate(npc, 1, 5)
	AddHate(npc, 2, 5)
	addCompanionHate(npc, 1, 900, 5)
	if npc.HateList[1] != 55 || npc.HateList[2] != 5 || npc.CompanionHate[900].Hate != 5 {
		t.Errorf("仇恨 %v %v", npc.HateList, npc.CompanionHate)
	}
	npc.Dead, npc.SpawnMapID, npc.RespawnDelay = true, sweepMap, 60
	NewNpcRespawnSystem(w.deps.World, nil, w.deps).respawnNpc(npc)
	if npc.Dead || npc.Provoked {
		t.Fatalf("重生後要重新計算：倒下=%v", npc.Dead)
	}
	addCompanionHate(npc, 1, 900, 5)
	if npc.CompanionHate[900].Hate != npc.MaxHP/10+5 {
		t.Errorf("寵物先動手也一樣：%v", npc.CompanionHate)
	}
}

func TestElfSpiritsHaveSkills(t *testing.T) {
	w := newFullWorld(t)
	for _, npcID := range []int32{70851, 70852} {
		skills := w.deps.MobSkills.Get(npcID)
		if len(skills) != 1 || skills[0].SkillID != 34 {
			t.Errorf("%d 應會極道落雷：%+v", npcID, skills)
		}
	}
}

// 附魔時間隔幾個 tick 才扣一次，但總共的時間不變。
func TestEnchantTimeRunsInTurns(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "附魔的人")
	sword := give(t, w.deps, p, 1, 1)
	sword.DmgByMagic, sword.DmgMagicExpiry = 5, 4*enchantTurns
	sys := NewBuffTickSystem(w.deps.World, w.deps)
	for range 2 * enchantTurns {
		sys.Update(0)
	}
	if sword.DmgMagicExpiry != 2*enchantTurns || sword.DmgByMagic != 5 {
		t.Errorf("過了一半，還剩 %d 個 tick、傷害 +%d", sword.DmgMagicExpiry, sword.DmgByMagic)
	}
	for range 2 * enchantTurns {
		sys.Update(0)
	}
	if sword.DmgMagicExpiry != 0 || sword.DmgByMagic != 0 {
		t.Errorf("時間到了，還剩 %d 個 tick、傷害 +%d", sword.DmgMagicExpiry, sword.DmgByMagic)
	}
}
