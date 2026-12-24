package system

import (
	"testing"

	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/net/packet"
	"github.com/l1jgo/server/internal/world"
)

// 三件隱身斗篷都一樣：穿上隱身且不能攻擊，點一下現身但斗篷還穿著，再點一下脫下，重穿再隱身。
func TestInvisCloakFlow(t *testing.T) {
	w := newFullWorld(t)
	for _, id := range invisCloaks {
		p := w.player(t, id, "斗篷")
		viewer := w.player(t, id+1, "路人")
		info := w.deps.Items.Get(id)
		cloak := p.Inv.AddItem(id, 1, info.Name, info.InvGfx, info.Weight, false, 1)
		mob := w.npc(t, 45005, p.X+1, p.Y)
		mob.HP, mob.MaxHP = 5000, 5000
		click := func() { w.deps.Equip.EquipArmor(p.Session, p, cloak, info); w.combat.Update(0) }
		state := func(when string, invisible, worn bool) {
			t.Helper()
			if p.Invisible != invisible || handler.IsSkillInvisible(p) != invisible || cloak.Equipped != worn || (p.Equip.Get(world.SlotCloak) == cloak) != worn {
				t.Fatalf("%d %s：隱身=%v 狀態=%v 穿著=%v，預期隱身=%v 穿著=%v", id, when, p.Invisible, handler.IsSkillInvisible(p), cloak.Equipped, invisible, worn)
			}
		}
		attack := func() bool {
			hp := mob.HP
			for range 20 { // 會落空，打 20 次
				p.AttackGate = world.ActionGate{} // 不受攻擊頻率上限影響
				b := packet.NewWriterWithOpcode(0)
				b.WriteD(mob.ID)
				b.WriteH(uint16(mob.X))
				b.WriteH(uint16(mob.Y))
				handler.HandleAttack(p.Session, packet.NewReader(b.RawBytes()), w.deps)
				w.combat.Update(0)
				w.drain()
			}
			return mob.HP < hp
		}

		w.drain()
		click()
		state("穿上", true, true)
		if !hasRemoveObjectPacket(drainSkillTestPackets(viewer.Session), p.CharID) {
			t.Errorf("%d 穿上後路人畫面上應移除", id)
		}
		if attack() {
			t.Errorf("%d 隱身中不能攻擊", id)
		}
		state("攻擊之後", true, true)

		click()
		state("點一下", false, true)
		if !hasPutObjectPacket(drainSkillTestPackets(viewer.Session), p.CharID) {
			t.Errorf("%d 現身後路人應看得到", id)
		}
		if !attack() {
			t.Errorf("%d 現身後穿著斗篷要能攻擊", id)
		}
		click()
		state("再點一下", false, false)
		click()
		state("重穿", true, true)

		// 受傷現身，斗篷還在身上；沒有時限，不會自己到期
		w.deps.World.RemoveNpc(mob.ID) // 被打過的怪物會還手，打中就會現身
		w.tick(5)
		state("過了一秒", true, true)
		hurtPlayer(w.deps, p, 0)
		state("沒有傷害", true, true)
		hp := p.HP
		hurtPlayer(w.deps, p, 10)
		state("受傷", false, true)
		if p.HP != hp-10 || !p.Dirty {
			t.Errorf("%d HP=%d，預期 %d", id, p.HP, hp-10)
		}
		hurtPlayer(w.deps, p, 1<<30)
		if p.HP != 0 {
			t.Errorf("HP=%d，不可低於 0", p.HP)
		}
		w.deps.World.RemovePlayer(p.SessionID)
		w.deps.World.RemovePlayer(viewer.SessionID)
	}
}

// 已經用暗隱術隱身時穿上斗篷，暗隱術到期不會讓人現身；登入時由裝備還原。
func TestInvisCloakReplacesBlindHiding(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "黑妖")
	info := w.deps.Items.Get(20077)
	cloak := p.Inv.AddItem(20077, 1, info.Name, info.InvGfx, info.Weight, false, 1)
	w.skill.applyBuffEffect(p, w.deps.Skills.Get(skillBlindHiding))
	w.deps.Equip.EquipArmor(p.Session, p, cloak, info)
	w.tick(200)
	if !p.Invisible || p.HasBuff(skillBlindHiding) || !p.HasBuff(skillInvisibility) {
		t.Fatalf("暗隱術到期後應維持斗篷的隱身：隱身=%v 狀態=%v", p.Invisible, p.ActiveBuffs)
	}

	p.ActiveBuffs, p.Invisible = nil, false
	w.deps.Equip.InitEquipStats(p)
	if !p.Invisible || !handler.IsSkillInvisible(p) {
		t.Error("穿著隱身斗篷登入應該隱身")
	}
	if len(handler.BuffRowsFromPlayer(p)) != 0 {
		t.Error("斗篷的隱身不該存檔")
	}
}

// GM 的隱身是另外的開關，攻擊、受傷與無所遁形術都不會解除。
func TestGMInvisibilityIsNotCancelled(t *testing.T) {
	w := newFullWorld(t)
	gm := w.player(t, 1, "管理員")
	viewer := w.player(t, 2, "路人")
	gm.AccessLevel, gm.Invisible = 200, true
	w.drain()
	hurtPlayer(w.deps, gm, 10)
	w.skill.CancelInvisibility(gm)
	if !gm.Invisible {
		t.Error("GM 的隱身不該被解除")
	}
	if hasPutObjectPacket(drainSkillTestPackets(viewer.Session), gm.CharID) {
		t.Error("路人不該看到隱身的 GM")
	}
}

// 同一個狀態重新施放，或另一個狀態也設了同一個旗標時，旗標不能被舊的那個清掉。
func TestRecastKeepsStateFlags(t *testing.T) {
	w := newFullWorld(t)
	flags := map[int32]func(*world.PlayerInfo) bool{
		skillBlindHiding: func(p *world.PlayerInfo) bool { return p.Invisible },
		87:               func(p *world.PlayerInfo) bool { return p.Paralyzed },
		66:               func(p *world.PlayerInfo) bool { return p.Sleeped },
		64:               func(p *world.PlayerInfo) bool { return p.Silenced },
	}
	for id, has := range flags {
		p := w.player(t, 100+id, "甲")
		skill := w.deps.Skills.Get(id)
		for i := range 2 {
			w.skill.applyBuffEffect(p, skill)
			w.drain()
			if !has(p) {
				t.Errorf("%s 第 %d 次施放後沒有效果", skill.Name, i+1)
			}
		}
		w.skill.removeBuffAndRevert(p, id)
		if has(p) {
			t.Errorf("%s 解除後還有效果", skill.Name)
		}
	}

	// 絕對屏障走自己的流程；兩個麻痺同時存在時，解掉一個還是麻痺
	p := w.player(t, 1, "乙")
	for range 2 {
		w.skill.executeSelfSkill(p.Session, p, w.deps.Skills.Get(78))
		w.drain()
	}
	if !p.AbsoluteBarrier {
		t.Error("重新施放絕對屏障後應還有屏障")
	}
	for _, id := range []int32{87, 157} {
		w.skill.applyBuffEffect(p, w.deps.Skills.Get(id))
	}
	w.skill.removeBuffAndRevert(p, 87)
	if !p.Paralyzed {
		t.Error("還有大地屏障時應維持麻痺")
	}
	w.skill.removeBuffAndRevert(p, 157)
	if p.Paralyzed {
		t.Error("兩個都解除後不該麻痺")
	}
}
