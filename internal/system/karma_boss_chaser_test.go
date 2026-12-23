package system

import (
	"slices"
	"testing"

	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/world"
)

// wield 讓玩家拿著指定的武器。
func wield(t *testing.T, deps *handler.Deps, p *world.PlayerInfo, itemID int32) {
	t.Helper()
	weapon := give(t, deps, p, itemID, 1)
	weapon.Equipped = true
	p.Equip.Set(world.SlotWeapon, weapon)
}

func TestKillKarma(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")
	for _, tt := range []struct {
		name         string
		karma, npcID int32
		want         int32
	}{
		{"沒有陣營", 0, 45226, 2},
		{"同陣營", 10000, 45226, 10002},
		{"背叛炎魔", 10000, 45315, 9990},
		{"背叛火焰之影", -10000, 45226, -9990},
		{"沒有友好度的怪物", 0, 45001, 0},
		{"查無此怪", 0, -1, 0},
	} {
		p.Karma = tt.karma
		addKillKarma(w.deps, p, tt.npcID)
		if p.Karma != tt.want {
			t.Errorf("%s：%d，預期 %d", tt.name, p.Karma, tt.want)
		}
	}
	p.Karma = 0
	orc := w.npc(t, 45226, p.X, p.Y+1)
	handleNpcDeath(orc, p, nil, w.deps)
	if p.Karma != 2 {
		t.Fatalf("打倒怪物要加友好度：%d", p.Karma)
	}
}

func TestBossesNeedStatusToHurt(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")
	p.Str, p.HitMod, p.DmgMod = 100, 100, 50
	for npcID, status := range npcWeakness {
		boss := &world.NpcInfo{NpcID: npcID}
		p.ActiveBuffs = nil
		if !npcImmuneToPlayer(p, boss) || !npcImmuneToPlayer(nil, boss) || w.skill.rollNpcStatus(p, boss, w.deps.Skills.Get(29)) {
			t.Errorf("%d 沒有狀態時傷不了", npcID)
		}
		p.AddBuff(&world.ActiveBuff{SkillID: status, TicksLeft: 100})
		if npcImmuneToPlayer(p, boss) {
			t.Errorf("%d 有狀態時可以傷害", npcID)
		}
		boss.AddDebuff(npcIceLanceSkillID, 10)
		if !npcImmuneToPlayer(p, boss) {
			t.Errorf("%d 被冰凍時仍然免疫", npcID)
		}
	}

	p.ActiveBuffs = nil
	boss := w.npc(t, 45752, p.X, p.Y+1)
	boss.AC, boss.HP, boss.MaxHP = 100, 1_000_000, 1_000_000
	strike := func() bool {
		before := boss.HP
		for range 30 {
			w.combat.processMeleeAttack(p.SessionID, boss.ID)
		}
		w.drain()
		return boss.HP < before
	}
	if strike() {
		t.Fatal("沒有烙印打不動炎魔")
	}
	p.AddBuff(&world.ActiveBuff{SkillID: skillBrandBarlog, TicksLeft: 100})
	if !strike() {
		t.Fatal("有烙印就打得動")
	}
}

func TestChaserFollowsUp(t *testing.T) {
	w := newFullWorld(t)
	p, foe := w.player(t, 1, "甲"), w.player(t, 2, "乙")
	npc := w.npc(t, 45226, p.X, p.Y+1)
	npc.HP, npc.MaxHP, npc.MR = 100_000, 100_000, 0
	foe.HP, foe.MaxHP = 900, 1000
	ticks := func(n int) {
		for range n {
			tickChasers(p, w.deps)
		}
		w.drain()
	}

	rollChaser(p, npc.ID)
	wield(t, w.deps, p, 304)
	for range 1000 {
		rollChaser(p, npc.ID)
	}
	if n := len(p.Chasers); n < 10 || n > 90 {
		t.Fatalf("觸發機率約 4%%：1000 次觸發 %d 次", n)
	}

	p.Chasers = []world.Chaser{{TargetID: npc.ID, HitsLeft: chaserHits}, {TargetID: foe.CharID, HitsLeft: chaserHits}}
	hits := []int32{npc.HP}
	for range chaserHits {
		ticks(1)
		hits = append(hits, npc.HP)
		ticks(chaserInterval - 1)
	}
	if !slices.IsSortedFunc(hits, func(a, b int32) int { return int(b - a) }) || hits[0] == hits[1] || hits[2] == hits[3] ||
		len(p.Chasers) != 0 || foe.HP >= 900 {
		t.Fatalf("要連續追擊三次：怪物 %v 玩家 %d 剩 %d", hits, foe.HP, len(p.Chasers))
	}

	// 不會致死，而且目標免疫、換武器或死亡時沒有傷害
	npc.HP, foe.HP = 1, 1
	hit := func() (int32, int32) {
		p.Chasers = []world.Chaser{{TargetID: npc.ID, HitsLeft: 1}, {TargetID: foe.CharID, HitsLeft: 1}}
		ticks(1)
		return npc.HP, foe.HP
	}
	if a, b := hit(); a != 1 || b != 1 {
		t.Fatalf("追擊不能打死目標：%d %d", a, b)
	}
	npc.HP, foe.HP, foe.AbsoluteBarrier = 5000, 500, true
	npc.AddDebuff(npcAbsoluteBarrierSkillID, 100)
	if a, b := hit(); a != 5000 || b != 500 {
		t.Fatalf("絕對屏障擋下追擊：%d %d", a, b)
	}
	foe.AbsoluteBarrier = false
	npc.RemoveDebuff(npcAbsoluteBarrierSkillID)
	p.Equip.Set(world.SlotWeapon, give(t, w.deps, p, 1, 1))
	if a, b := hit(); a != 5000 || b != 500 {
		t.Fatalf("換成其他武器沒有傷害：%d %d", a, b)
	}
	p.Equip.Set(world.SlotWeapon, nil)
	if a, b := hit(); a != 5000 || b != 500 {
		t.Fatalf("空手沒有傷害：%d %d", a, b)
	}
	npc.Dead, foe.Dead = true, true
	p.Chasers = []world.Chaser{{TargetID: npc.ID, HitsLeft: 3}, {TargetID: foe.CharID, HitsLeft: 3}, {TargetID: -1, HitsLeft: 3}}
	ticks(1)
	if len(p.Chasers) != 0 {
		t.Fatal("目標死亡或離開就停止")
	}
}

func TestChaserDamageGrowsWithIntel(t *testing.T) {
	last := 0.0
	for _, intel := range []int16{8, 15, 18, 25, 35} {
		p := &world.PlayerInfo{Intel: intel, Level: 60, ClassType: 3}
		p.SP = int16(calcPlayerTrueSPLikeJava(p))
		sum := 0.0
		for range 300 {
			d := chaserDamage(p)
			if d <= 0 {
				t.Fatalf("智力 %d 傷害 %f", intel, d)
			}
			sum += d
		}
		if sum <= last {
			t.Errorf("智力 %d 的傷害沒有比較高", intel)
		}
		last = sum
	}
}

func TestChaserTriggersOnPvPHits(t *testing.T) {
	w := newFullWorld(t)
	p, foe := w.player(t, 1, "甲"), w.player(t, 2, "乙")
	w.inField(t, p)
	w.inField(t, foe)
	p.Str, p.Dex, p.HitMod = 100, 100, 100
	pvp := w.deps.PvP.(*PvPSystem)
	attack := func(weapon int32, hit func(attacker, target *world.PlayerInfo)) {
		t.Helper()
		p.Chasers = nil
		wield(t, w.deps, p, weapon)
		for range 1000 {
			foe.HP, foe.MaxHP = 30_000, 30_000
			if hit(p, foe); len(p.Chasers) > 0 {
				break
			}
			w.drain()
		}
		if len(p.Chasers) != 1 || p.Chasers[0].TargetID != foe.CharID {
			t.Errorf("武器 %d 應對玩家觸發追擊：%+v", weapon, p.Chasers)
		}
	}
	attack(304, pvp.HandlePvPAttack)
	give(t, w.deps, p, 40743, 2000) // 箭
	attack(305, pvp.HandlePvPFarAttack)
}
