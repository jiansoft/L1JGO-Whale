package system

import (
	"testing"
	"time"

	"github.com/l1jgo/server/internal/world"
)

// 怪物近戰與遠程攻擊玩家：絕對屏障擋下、打醒睡眠、反彈技能打死怪物、守衛殺死通緝犯會減 PK 次數。
func TestNpcAttacksOnPlayers(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")
	w.inField(t, p)
	ai := w.npcAI
	mob := func() *world.NpcInfo {
		n := w.npc(t, 45005, p.X+1, p.Y)
		n.Impl, n.HP, n.MaxHP, n.AtkDmg, n.Level, n.STR = "L1Monster", 100, 100, 200, 60, 30
		n.AggroTarget = p.SessionID
		return n
	}
	both := func(n *world.NpcInfo, times int) {
		for range times {
			if n.Dead {
				return
			}
			ai.npcMeleeAttack(n, p)
			ai.npcRangedAttack(n, p)
		}
		w.drain()
	}

	m := mob()
	p.AbsoluteBarrier = true
	both(m, 1)
	if m.AggroTarget != 0 || p.HP != 500 {
		t.Fatal("絕對屏障應擋下攻擊並讓怪物放棄目標")
	}
	p.AbsoluteBarrier = false

	p.Sleeped = true
	p.AddBuff(&world.ActiveBuff{SkillID: 62, TicksLeft: 100})
	both(m, 1)
	if p.Sleeped {
		t.Fatal("被打應醒來")
	}

	// 致命身軀與反擊屏障會反彈傷害，把血少的怪打死
	p.HP, p.MaxHP = 100000, 100000
	p.AddBuff(&world.ActiveBuff{SkillID: skillMortalBody, TicksLeft: 10000})
	weak := mob()
	weak.HP = 1
	both(weak, 200)
	if !weak.Dead {
		t.Error("致命身軀應反彈打死怪物")
	}
	p.RemoveBuff(skillMortalBody)
	wield(t, w.deps, p, testTwoHandSword) // 拿雙手劍才會彈回去
	p.AddBuff(&world.ActiveBuff{SkillID: 91, TicksLeft: 10000})
	p.Level = 99
	weak2 := mob()
	weak2.HP = 1
	both(weak2, 200)
	if !weak2.Dead {
		t.Error("反擊屏障應反彈打死怪物")
	}
	p.RemoveBuff(91)

	// 有毒的怪物
	venom := mob()
	venom.PoisonAtk = 1
	both(venom, 100)

	// 守衛打死通緝犯：守衛與死亡各抵一次 PK，通緝解除
	guard := mob()
	guard.Impl = "L1Guard"
	p.HP, p.PKCount, p.LastPK = 1, 3, new(time.Now())
	both(guard, 100)
	if !p.Dead || p.PKCount != 1 || p.LastPK != nil {
		t.Fatalf("守衛擊殺：死亡=%v PK=%d 通緝=%v", p.Dead, p.PKCount, p.LastPK)
	}
}

// 近身或射箭把玩家打倒之後，怪物都要放掉這個目標。
func TestNpcLetsGoOfTheFallen(t *testing.T) {
	w := newFullWorld(t)
	for i, strike := range []func(*world.NpcInfo, *world.PlayerInfo){w.npcAI.npcMeleeAttack, w.npcAI.npcRangedAttack} {
		p := w.player(t, int32(i+1), string(rune('甲'+i)))
		w.inField(t, p)
		n := w.npc(t, 45005, p.X+1, p.Y)
		n.Impl, n.AtkDmg, n.Level, n.STR, n.AggroTarget = "L1Monster", 200, 60, 30, p.SessionID
		p.HP = 1
		for tries := 0; !p.Dead && tries < 500; tries++ { // 有時候打不中
			strike(n, p)
			w.drain()
		}
		if !p.Dead || p.HP != 0 || n.AggroTarget != 0 {
			t.Errorf("第 %d 種攻擊：倒下 %v、血 %d、還盯著 %d", i+1, p.Dead, p.HP, n.AggroTarget)
		}
	}
}
