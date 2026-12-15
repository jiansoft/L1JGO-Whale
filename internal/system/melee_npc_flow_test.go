package system

import (
	"testing"

	"github.com/l1jgo/server/internal/world"
)

// 玩家近戰打 NPC 的前置條件、特殊目標與命中後效果。
func TestMeleeAgainstNpcRules(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")
	w.inField(t, p)
	c := w.combat
	sword := give(t, w.deps, p, 35, 1)
	p.Equip.Set(world.SlotWeapon, sword)
	sword.Equipped = true
	p.HitMod, p.DmgMod = 100, 50

	fresh := func(impl string) *world.NpcInfo {
		n := w.npc(t, 45005, p.X+1, p.Y)
		n.Impl, n.HP, n.MaxHP, n.MP, n.MaxMP, n.AC = impl, 100000, 100000, 100, 100, 10
		return n
	}
	hit := func(n *world.NpcInfo) {
		c.processMeleeAttack(p.SessionID, n.ID)
		w.drain()
	}

	mob := fresh("L1Monster")
	p.Paralyzed = true
	hit(mob)
	p.Paralyzed = false
	if mob.HP != mob.MaxHP {
		t.Fatal("麻痺時不能攻擊")
	}

	// 攻擊會解除絕對屏障與隱身，並觸發吸血吸魔
	p.AbsoluteBarrier, p.Invisible = true, true
	p.AddBuff(&world.ActiveBuff{SkillID: 78, TicksLeft: 100, SetAbsoluteBarrier: true})
	p.AddBuff(&world.ActiveBuff{SkillID: 60, TicksLeft: 100, SetInvisible: true})
	p.HP, p.MP = 100, 100
	p.DrainDiceHP, p.DrainSuckingHP, p.DrainDiceMP, p.DrainSuckingMP = 100, 30, 100, 20
	p.AttackView = true
	mob.Sleeped = true
	for range 20 {
		hit(mob)
	}
	if p.AbsoluteBarrier || p.Invisible {
		t.Errorf("攻擊應解除絕對屏障與隱身：%v %v", p.AbsoluteBarrier, p.Invisible)
	}
	if mob.HP == mob.MaxHP || mob.Sleeped {
		t.Fatalf("應造成傷害並打醒：HP=%d 睡眠=%v", mob.HP, mob.Sleeped)
	}
	if p.HP <= 100 || p.MP <= 100 || mob.MP >= 100 {
		t.Errorf("吸血吸魔沒有作用：HP=%d MP=%d 怪物 MP=%d", p.HP, p.MP, mob.MP)
	}
	p.DrainDiceHP, p.DrainDiceMP, p.AttackView = 0, 0, false

	// 不同 ShowID、太遠、隱藏中的怪物都打不到
	other := fresh("L1Monster")
	other.ShowID = 9
	hit(other)
	far := fresh("L1Monster")
	w.deps.World.UpdateNpcPosition(far.ID, p.X+10, p.Y, 0)
	hit(far)
	hidden := fresh("L1Monster")
	hidden.HiddenStatus = world.NpcHiddenSink
	hit(hidden)
	for _, n := range []*world.NpcInfo{other, far, hidden} {
		if n.HP != n.MaxHP {
			t.Errorf("NPC %d 不應受傷", n.ID)
		}
	}

	// 商人等不可攻擊的 NPC 只播動畫
	merchant := fresh("L1Merchant")
	hit(merchant)
	if merchant.HP != merchant.MaxHP {
		t.Error("商人不應受傷")
	}

	// 需要特定武器的副本怪
	picky := fresh("L1Monster")
	picky.WeaponRequired = 850
	for range 10 {
		hit(picky)
	}
	if picky.HP != picky.MaxHP {
		t.Error("沒拿指定武器不應造成傷害")
	}

	// 破壞盔甲讓傷害變高；NPC 的反擊屏障把傷害打回玩家
	broken := fresh("L1Monster")
	broken.AddDebuff(112, 100)
	for range 10 {
		hit(broken)
	}
	if broken.HP == broken.MaxHP {
		t.Error("破壞盔甲的怪物應受傷")
	}
	barrier := fresh("L1Monster")
	barrier.AddDebuff(11060, 100)
	barrier.STR, barrier.Level = 20, 50
	p.HP = 1000
	for i := 0; i < 50 && p.HP == 1000; i++ {
		hit(barrier)
	}
	if barrier.HP != barrier.MaxHP || p.HP >= 1000 {
		t.Errorf("基爾塔斯屏障應反彈：怪物 HP=%d 玩家 HP=%d", barrier.HP, p.HP)
	}
	p.HP = 1
	for i := 0; i < 50 && !p.Dead; i++ {
		hit(barrier)
	}
	if !p.Dead {
		t.Error("反彈傷害應能打死玩家")
	}
}
