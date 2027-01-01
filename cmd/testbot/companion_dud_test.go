package main

import (
	"strings"
	"testing"
	"time"

	"github.com/l1jgo/server/internal/net/packet"
)

const ghostID = 45912 // 士兵的怨靈，要先喝聖水才打得傷

// spellPacket 是放魔法打中的封包。
func spellPacket(attacker, victim int32, damage uint16) []byte {
	w := packet.NewWriterWithOpcode(packet.S_OPCODE_ATTACK)
	w.WriteC(actionSpell)
	w.WriteD(attacker)
	w.WriteD(victim)
	w.WriteH(damage)
	w.WriteC(0)
	return w.Bytes()
}

// flails 讓機器人對著怪物白打幾下。
func (b *companion) flails(victim int32, times int) {
	for range times {
		b.observe(hitPacket(b.id, victim, 0))
	}
}

// 有的怪物怎麼打都沒有傷害：一起打的人發現了，大家就都不去打，正在打的也馬上停手。
func TestLeavesHarmlessGhostsAlone(t *testing.T) {
	now := time.Now()
	b, mate := squadOf(t)
	b.crew.expect(place{b.mapID, b.at}, now) // 主人在，練到了就不挑經驗多的
	for _, p := range []*companion{b, mate} {
		p.level, p.hp, p.maxHP, p.str, p.dex = 24, 700, 700, 24, 24 // 傷害是擲骰估的：打得快一點，才不會偶爾估成打太久
		p.wild(t, mobID, ghostID, point{b.at.x + 1, b.at.y})
		if _, ok := p.prey(now); !ok {
			t.Fatal("還不知道打不傷時，看起來是可以打的怪")
		}
	}
	b.engage(mobID, false)
	b.flails(mobID, 199)
	if _, ok := mate.prey(now); !ok {
		t.Fatal("才打了 199 下，還不能確定")
	}
	b.flails(mobID, 1)
	for _, p := range []*companion{b, mate} {
		if _, ok := p.prey(now); ok {
			t.Error("打了 200 下都沒有傷害，大家都不該再去打")
		}
	}
	if b.target != mobID {
		t.Fatal("正在打牠")
	}
	if _, _, ok := b.fight(now); ok || b.target != 0 || !b.skip[mobID].After(now) {
		t.Error("正在打的人應該停手")
	}
	b.observe(attackPacket(mobID, b.id)) // 被牠追著打也不要還手
	if _, _, ok := b.fight(now); ok || b.target != 0 {
		t.Error("還手也沒有用")
	}
	if got := b.reluctance(now); !strings.Contains(got, "沒有傷害") {
		t.Errorf("主人問為什麼不打時，回答「%s」", got)
	}
	b.flails(mobID, 1)
	if _, ok := mate.prey(now.Add(3 * time.Hour)); !ok {
		t.Error("過了很久應該再試一次")
	}
	b.observe(hitPacket(b.id, mobID, 7))
	if _, ok := mate.prey(now); !ok {
		t.Error("有人打得傷了，就可以打")
	}
}

// 打不傷的怪物再多，那一區也沒有價值。
func TestDudsAreWorthNothing(t *testing.T) {
	b := fighter(t, 20, 500)
	b.onTerrain(t)
	wolf := b.wild(t, mobID, wolfID, point{32678, 32843})
	den := spot{mapID: b.mapID, at: b.at, herds: []herd{{foe: wolf, count: 6}}}
	if b.worth(den, b.reward) <= 0 {
		t.Fatal("狼人打得贏，應該值得去")
	}
	b.crew.duds.mark(wolfID, time.Now().Add(time.Minute))
	if v := b.worth(den, b.reward); v != 0 {
		t.Errorf("怎麼打都沒有傷害，不該覺得值得去（%.2f）", v)
	}
}

// 只要有人打得傷就重新算；本來就幾乎打不傷的人不能證明什麼。
func TestDudsNeedProof(t *testing.T) {
	now := time.Now()
	b := fighter(t, 24, 700)
	ghost := b.wild(t, mobID, ghostID, point{32678, 32843})
	known := func() bool { return b.crew.duds.known(ghost.NpcID, now) }
	b.hitDamage(ghost)
	b.flails(mobID, 150)
	b.observe(hitPacket(b.id, mobID, 3))
	b.flails(mobID, 150)
	if known() {
		t.Error("中間有打出傷害，要重新算")
	}
	b.observe(spellPacket(b.id, mobID, 9))
	b.flails(mobID, 199)
	if known() {
		t.Error("魔法打得傷也算")
	}
	for range 300 {
		b.observe(spellPacket(b.id, mobID, 0))
	}
	if known() {
		t.Error("魔法可能是被抵抗，不能算")
	}
	b.crew.rates.current().Range(func(key, _ any) bool {
		b.crew.rates.store(key.(batterKey), 0.5)
		return true
	})
	b.flails(mobID, 300)
	if known() {
		t.Error("本來就幾乎打不傷的人，打再多下也不能算")
	}
	b.crew.duds.mark(ghostID, now.Add(time.Minute))
	b.crew.duds.mark(wolfID, now.Add(time.Minute))
	if !known() {
		t.Error("又發現一種打不傷的，不能忘了前一種")
	}
}

// 魔法的傷害不能算成揮武器的傷害，不然沒有魔力時會去打太強的怪。
func TestSpellsAreNotWeaponHits(t *testing.T) {
	b := fighter(t, 10, 120)
	wolf := b.wild(t, mobID, wolfID, point{32678, 32843})
	before := b.hitDamage(wolf)
	for range 50 {
		b.observe(spellPacket(b.id, mobID, 90))
	}
	if got := b.hitDamage(wolf); got != before {
		t.Errorf("放了魔法之後，以為揮一下武器從 %.1f 變成 %.1f", before, got)
	}
}
