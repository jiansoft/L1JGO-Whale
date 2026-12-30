package main

import (
	"strings"
	"testing"
	"time"

	"github.com/l1jgo/server/internal/net/packet"
)

// hitPacket 是帶有傷害的攻擊封包。
func hitPacket(attacker, victim int32, damage uint16) []byte {
	w := packet.NewWriterWithOpcode(packet.S_OPCODE_ATTACK)
	w.WriteC(1)
	w.WriteD(attacker)
	w.WriteD(victim)
	w.WriteH(damage)
	w.WriteC(0)
	return w.Bytes()
}

func TestLearnsFromRealDamage(t *testing.T) {
	b := fighter(t, 10, 120)
	wolf := b.wild(t, mobID, wolfID, point{32678, 32843})
	hurt, dealt := b.hurtRate(wolf), b.damageRate(wolf)
	for range 30 {
		b.observe(hitPacket(mobID, b.id, 60))
		b.observe(hitPacket(b.id, mobID, 0))
	}
	if got := b.hurtRate(wolf); got < hurt*2 {
		t.Errorf("被打得很痛，估算卻只從 %.1f 變成 %.1f", hurt, got)
	}
	if got := b.damageRate(wolf); got > dealt/2 {
		t.Errorf("一直打不中，估算卻只從 %.1f 變成 %.1f", dealt, got)
	}
}

func TestLearnsFromDeath(t *testing.T) {
	now := time.Now()
	b := fighter(t, 12, 200)
	b.give(t, 1, healPotionID, 20, " (20)")
	wolf := b.wild(t, mobID, wolfID, point{32678, 32843})
	if _, ok := b.prey(now); !ok {
		t.Fatal("本來應該打得贏")
	}
	b.observe(attackPacket(mobID, b.id))
	b.learnDeath(now)
	if _, ok := b.prey(now); ok || !b.afraid(wolf) {
		t.Error("剛被牠打倒，不該馬上又去打")
	}
	b.level += fearLevels
	if b.afraid(wolf) {
		t.Error("變強之後應該可以再打")
	}

	b.wild(t, mobID+1, wolfID, point{32679, 32843})
	b.observe(attackPacket(mobID+1, b.id))
	b.learnDeath(now)
	if !b.crew.dangerous(b.mapID, b.at, b.level, now) || b.crew.dangerous(b.mapID, b.at, b.level, now.Add(2*dangerFor)) {
		t.Error("被圍攻的地方應該避開一段時間")
	}
}

func TestRaidsStrongMonstersTogether(t *testing.T) {
	now := time.Now()
	b := fighter(t, 8, 130)
	b.wild(t, mobID, wolfID, point{32679, 32843})
	if _, ok := b.raid(now); ok {
		t.Fatal("沒有隊友不能合力")
	}
	mate := fighter(t, 8, 130)
	mate.crew, mate.charName = b.crew, "乙"
	mate.wild(t, mobID, wolfID, point{32679, 32843})
	b.crew.join(mate)
	b.crew.posts = map[string]post{"丙": {}}
	b.crew.members["丙"] = mate
	b.crew.posts["乙"] = post{mapID: b.mapID, at: b.at, hp: 100, level: 8}
	b.crew.posts["丙"] = post{mapID: b.mapID, at: b.at, hp: 100, level: 8}
	id, ok := b.raid(now)
	if !ok || id != mobID {
		t.Fatal("三個人應該敢一起打狼人")
	}
	b.crew.duds.mark(wolfID, now.Add(time.Minute))
	if _, ok := b.raid(now); ok {
		t.Error("怎麼打都沒有傷害的，不用找大家來")
	}
	b.crew.duds.mark(wolfID, now)
	b.engage(id, false)
	b.raiding = true
	b.report(now)
	if got, _ := mate.nextFoe(now); got != mobID {
		t.Error("隊友沒有來幫忙")
	}
	b.engage(id, false)
	b.report(now)
	if _, ok := mate.nextFoe(now); ok {
		t.Error("沒有求助時不用幫忙")
	}
}

func TestArcherStepsBack(t *testing.T) {
	now := time.Now()
	b := growingCompanion(t, classElf, 10)
	b.onTerrain(t)
	b.hp, b.maxHP = 100, 100
	b.give(t, 1, 175, 1, " ($9)")
	b.give(t, 2, arrowID, 300, " (300)")
	foe := b.wild(t, mobID, goblinID, point{b.at.x + 1, b.at.y})
	b.engage(mobID, false)
	b.nextAttack = now.Add(time.Second)
	from := b.at
	_, _, ok := b.backstep(b.actors[mobID], now)
	if want := int64(foe.PassiveSpeed) >= b.stepEvery().Milliseconds(); ok != want || ok && b.at.distance(b.actors[mobID].at) < 2 {
		t.Errorf("後退 %v（應該是 %v），從 %v 到 %v", ok, want, from, b.at)
	}
	b.mode = modeStay
	if _, _, ok := b.backstep(b.actors[mobID], now); ok {
		t.Error("叫他等著時不該走動")
	}
}

func TestStandsAroundOwner(t *testing.T) {
	b := fighter(t, 10, 100)
	b.onTerrain(t)
	owner := actor{at: point{32677, 32843}, heading: 0}
	seen := map[point]bool{}
	var mates []*companion
	for _, name := range []string{"乙", "丙", "丁"} {
		mate := fighter(t, 10, 100)
		mate.crew, mate.charName = b.crew, name
		b.crew.join(mate)
		mates = append(mates, mate)
	}
	for _, mate := range mates {
		seen[mate.station(owner)] = true
	}
	if len(seen) < 2 {
		t.Error("大家都站在同一格")
	}
}

func TestReturnsHomeForWater(t *testing.T) {
	now := time.Now()
	b := fighter(t, 10, 100)
	b.at = point{32600, 32700} // 離村莊很遠
	b.give(t, 1, adenaID, 5000, "")
	if b.resupply(now) != nil {
		t.Fatal("沒有卷軸不能回村")
	}
	b.give(t, 2, homeScrollID, 1, "")
	if b.resupply(now.Add(2*time.Minute)) == nil {
		t.Error("沒水了應該回村補給")
	}
	b.give(t, 3, healPotionID, 5, " (5)")
	if b.resupply(now.Add(4*time.Minute)) != nil {
		t.Error("還有水不用回去")
	}
}

func TestWalksFarForWater(t *testing.T) {
	b := fighter(t, 16, 230)
	b.mapID, b.at = 4, point{33071, 32799} // 肯特的藥水店在 66 格外
	b.give(t, 1, adenaID, 10000, "")
	if m, _, ok := b.planShopping(shopRange, time.Now()); !ok || !sells(m.shop, healPotionID) {
		t.Error("沒水了卻不去藥水店")
	}
	b.mode = modeFollow
	if _, _, ok := b.planShopping(followFar, time.Now()); ok {
		t.Error("跟著主人時不該跑遠")
	}
}

func TestNoticesBeingStuck(t *testing.T) {
	now := time.Now()
	b := fighter(t, 10, 100)
	walks := func() (stuck bool) { // 每秒走一步，走到超過 stuckAfter
		for range int(stuckAfter/time.Second) + 1 {
			stuck = b.stuck(now) || stuck
			now = now.Add(time.Second)
		}
		return stuck
	}
	if !walks() {
		t.Error("在原地太久應該算卡住")
	}
	b.marked = time.Time{}
	b.stuck(now)
	now = now.Add(stuckAfter + time.Second)
	if b.stuck(now) {
		t.Error("停下來打怪不算卡住")
	}
	b.marked = time.Time{}
	b.stuck(now)
	b.at.x += 10
	now = now.Add(time.Second)
	if b.stuck(now.Add(stuckAfter - 2*time.Second)) {
		t.Error("有在移動不算卡住")
	}
}

func TestExplainsItself(t *testing.T) {
	now := time.Now()
	b := fighter(t, 15, 200)
	b.give(t, 1, healPotionID, 7, " (7)")
	for text, want := range map[string]string{
		"你在幹嘛": "晃晃", "還有幾瓶水": "7", "這隻打得贏嗎": "沒看到怪", "去哪練比較好": "打", "你在哪": "32677,32843", "天氣真好": "",
	} {
		if got := b.explain(text, now); !strings.Contains(got, want) || want == "" && got != "" {
			t.Errorf("問「%s」回答「%s」", text, got)
		}
	}
	b.wild(t, mobID, wolfID, point{32678, 32843})
	b.engage(mobID, false)
	if got := b.explain("在幹嘛", now); got != "正在打狼人" {
		t.Errorf("回答「%s」", got)
	}
	if got := b.explain("打得贏嗎", now); !strings.Contains(got, "狼人沒問題") {
		t.Errorf("回答「%s」", got)
	}
	b.level, b.hp, b.maxHP, b.mode = 5, 30, 30, modeFollow
	b.crew.rates = shelf[batterKey, float64]{}
	b.warn(now)
	if len(b.tasks) == 0 || !b.nextWarn.After(now) {
		t.Error("主人要打太強的怪時應該提醒")
	}
}

// 蛇女走得慢，弓手邊退邊射就打得贏；狼人追得上，隔一格時不用白費力氣退。
func TestArcherKitesSlowMonsters(t *testing.T) {
	const snakeID = 45222
	b := growingCompanion(t, classElf, 13)
	b.onTerrain(t)
	b.hp, b.maxHP, b.str, b.dex, b.ac = 130, 130, 11, 15, -2
	b.mapID, b.at, b.heading = 4, point{33084, 33391}, 0
	now := time.Now()
	b.wild(t, mobID, snakeID, point{b.at.x + 2, b.at.y})
	sword, _, _ := b.brawl([]actor{b.actors[mobID]})
	b.give(t, 901, 174, 1, " ($9)")
	b.give(t, 902, arrowID, 500, " (500)")
	b.target, b.nextAttack = mobID, now.Add(time.Second)
	if !b.kites(b.actors[mobID].foe) {
		t.Fatalf("應該可以邊退邊射蛇女（拿刀要打 %.0f 秒）", sword)
	}
	before := b.at
	if _, _, ok := b.backstep(b.actors[mobID], now); !ok || b.at.distance(b.actors[mobID].at) != 3 {
		t.Errorf("應該從 %v 往後退，現在在 %v", before, b.at)
	}
	b.wild(t, mobID, wolfID, point{b.at.x + 2, b.at.y})
	if _, _, ok := b.backstep(b.actors[mobID], now); ok {
		t.Error("狼人追得上，隔一格時不用退")
	}
}

func TestLearnsHowWellKitingWorks(t *testing.T) {
	const snakeID = 45222
	b := growingCompanion(t, classElf, 13)
	b.hp, b.maxHP, b.ac = 5000, 5000, -2
	b.give(t, 901, 174, 1, " ($9)")
	b.give(t, 902, arrowID, 500, " (500)")
	snake := b.wild(t, mobID, snakeID, point{b.at.x + 2, b.at.y})
	b.target = mobID
	now := time.Now()
	b.kiteHP, b.kiteAt = b.hp, now
	for range 120 { // 被逼到牆邊，跟站著打一樣痛
		now = now.Add(time.Second)
		b.foes[mobID] = foe{mine: true, seen: now}
		b.hp -= int32(b.hurtRate(snake) + 0.5)
		b.noteKiting(now)
	}
	if share := b.crew.kiteShare(); share < 0.8 {
		t.Errorf("一直挨打，卻以為只會挨到 %.0f%%", share*100)
	}
	for range 600 { // 之後都沒被打到
		now = now.Add(time.Second)
		b.foes[mobID] = foe{mine: true, seen: now}
		b.noteKiting(now)
	}
	if share := b.crew.kiteShare(); share > 0.3 {
		t.Errorf("後來都沒挨打，還以為會挨到 %.0f%%", share*100)
	}
}
