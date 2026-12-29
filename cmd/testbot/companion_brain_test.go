package main

import (
	"fmt"
	"testing"
	"time"

	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/net/packet"
)

// wild 讓一隻真的怪物出現在 at，回傳牠的資料。
func (b *companion) wild(t *testing.T, id, npcID int32, at point) *data.NpcTemplate {
	t.Helper()
	foe := b.template(t, npcID)
	w := packet.NewWriterWithOpcode(packet.S_OPCODE_PUT_OBJECT)
	w.WriteH(uint16(at.x))
	w.WriteH(uint16(at.y))
	w.WriteD(id)
	w.WriteH(uint16(foe.GfxID))
	w.WriteD(0) // 動作、面向、亮度、速度
	w.WriteD(foe.Exp)
	w.WriteH(0)
	w.WriteS(foe.NameID + "#1:2")
	w.WriteS("")
	w.WriteC(0)
	w.WriteD(0)
	w.WriteS("")
	w.WriteS("")
	for _, v := range []byte{0, 0xff, 0, byte(foe.Level)} {
		w.WriteC(v)
	}
	b.observe(w.Bytes())
	if b.actors[id].foe == nil {
		t.Fatalf("認不出怪物 %s", foe.Name)
	}
	return foe
}

// template 是一種怪物的資料，包括頭目。
func (b *companion) template(t *testing.T, npcID int32) *data.NpcTemplate {
	t.Helper()
	for _, foe := range b.crew.book.foes {
		if foe.NpcID == npcID {
			return foe
		}
	}
	t.Fatalf("沒有怪物 %d", npcID)
	return nil
}

// 人很多時照位置分區找，找到的要和一個一個看一樣；別張地圖與太遠的不算。
func TestMatesInBigCrew(t *testing.T) {
	c := &crew{members: map[string]*companion{}, posts: map[string]post{}}
	me := &companion{TestClient: &TestClient{charName: "自己"}, crew: c}
	me.mapID, me.at = 4, point{32000, 32000}
	want := map[int32]int{}
	for i := range int32(boardFrom + 100) {
		name, at := fmt.Sprint("隊友", i), point{32000 + (i%40-20)*5, 32000 + (i/40-5)*13}
		c.members[name] = me
		c.posts[name] = post{mapID: 4 + int16(i%2), at: at}
		for _, reach := range []int32{8, 60, 150} {
			if i%2 == 0 && me.at.distance(at) <= reach {
				want[reach]++
			}
		}
	}
	c.members["自己"], c.posts["自己"] = me, post{mapID: 4, at: me.at}
	c.posts["離線的"] = post{mapID: 4, at: me.at}
	c.redraw()
	for reach, n := range want {
		near := me.mates(reach)
		if _, self := near["自己"]; len(near) != n || n == 0 || self || c.board.Load() == nil {
			t.Errorf("%d 格內找到 %d 個隊友，應該是 %d", reach, len(near), n)
		}
	}
	c.posts["隊友0"] = post{mapID: 4, at: me.at}
	if _, ok := me.mates(0)["隊友0"]; ok {
		t.Error("剛畫好的快照應該再用一陣子")
	}
	c.board.Load().when = time.Now().Add(-boardFor)
	if _, ok := me.mates(0)["隊友0"]; !ok {
		t.Error("過一陣子要看最新的位置")
	}
	clear(c.posts)
	c.board.Load().when = time.Now().Add(-boardFor)
	if len(me.mates(150)) != 0 || c.board.Load() != nil {
		t.Error("人變少了就不用快照")
	}
}

const (
	goblinID = 97000 // 哥布林 2 級
	wolfID   = 97004 // 狼人 9 級
	zombieID = 45065 // 人形殭屍 6 級，會主動攻擊
)

func fighter(t *testing.T, level byte, hp int32) *companion {
	t.Helper()
	b := growingCompanion(t, classKnight, level)
	b.hp, b.maxHP, b.str, b.dex, b.ac = hp, hp, 18, 14, 6
	b.give(t, 900, 35, 1, " ($9)")
	return b
}

func TestJudgesFightsByMonsterData(t *testing.T) {
	near := point{32679, 32843}
	rookie := fighter(t, 1, 19)
	rookie.wild(t, mobID, wolfID, near)
	if _, ok := rookie.prey(time.Now()); ok {
		t.Error("1 級沒有水不該去打 9 級的狼人")
	}
	rookie.wild(t, mobID+1, goblinID, near)
	if id, _ := rookie.prey(time.Now()); id != mobID+1 {
		t.Errorf("1 級應該選哥布林，卻選了 %d", id)
	}
	weak := growingCompanion(t, classWizard, 1) // 沒有武器、血最少的新手也要有怪可以打
	weak.hp, weak.maxHP = 13, 13
	weak.onTerrain(t)
	weak.wild(t, mobID, goblinID, near)
	if _, ok := weak.prey(time.Now()); !ok {
		t.Error("新手沒有怪可以練習")
	}
	if _, ok := weak.huntTrip(false, time.Now()); !ok {
		t.Error("新手沒有地方可以練功")
	}
	weak.hp = 5
	if _, ok := weak.prey(time.Now()); ok {
		t.Error("血少的新手不該再找怪打")
	}
	veteran := fighter(t, 15, 200)
	veteran.give(t, 1, healPotionID, 20, " (20)")
	veteran.wild(t, mobID, wolfID, near)
	veteran.wild(t, mobID+1, goblinID, near)
	if id, _ := veteran.prey(time.Now()); id != mobID {
		t.Errorf("15 級應該選經驗多的狼人，卻選了 %d", id)
	}
}

func TestDoesNotStealKills(t *testing.T) {
	b := fighter(t, 15, 200)
	b.wild(t, mobID, goblinID, point{32679, 32843})
	b.observe(objectPacket(objectSpec{id: 50, at: point{32680, 32843}, name: "路人"}))
	b.observe(attackPacket(50, mobID))
	if _, ok := b.prey(time.Now()); ok {
		t.Error("搶了路人的怪")
	}
	if _, ok := b.prey(time.Now().Add(stealGuard * 2)); !ok {
		t.Error("路人走了之後應該可以打")
	}

	mate := fighter(t, 15, 200)
	mate.crew, mate.charName = b.crew, "乙"
	b.crew.join(mate)
	mate.target = mobID
	mate.report(time.Now())
	if _, ok := b.prey(time.Now().Add(stealGuard * 2)); ok {
		t.Error("隊友已經選了同一隻")
	}
	mate.target = 0
	b.crew.leave(mate)
}

func TestFleesWhenLosingAndRests(t *testing.T) {
	b := fighter(t, 5, 60)
	b.wild(t, mobID, wolfID, point{32678, 32843})
	b.observe(attackPacket(mobID, b.id))
	b.hp = 15
	now := time.Now()
	if !b.losing(now) {
		t.Fatal("血少又沒水，應該知道打不贏")
	}
	b.give(t, 901, homeScrollID, 1, "")
	pkt, _, ok := b.flee(now)
	if !ok || pkt == nil || pkt.RawBytes()[0] != packet.C_OPCODE_USE_ITEM || b.target != 0 {
		t.Error("有回家的卷軸卻沒有用")
	}
	later := now.Add(foeMemory * 2)
	if b.resting(later) {
		t.Error("新手導師就在旁邊，去找他補滿就好，不用坐著等")
	}
	b.mapID = 0
	if !b.resting(later) {
		t.Error("脫離戰鬥後應該先休息")
	}
	b.hp = 58
	if b.resting(later) {
		t.Error("血滿了還在休息")
	}
}

func TestStaysAndFightsWithWater(t *testing.T) {
	b := fighter(t, 5, 60)
	b.wild(t, mobID, goblinID, point{32678, 32843})
	b.observe(attackPacket(mobID, b.id))
	b.give(t, 901, healPotionID, 20, " (20)")
	b.hp = 20
	if b.losing(time.Now()) {
		t.Error("還有水就逃跑")
	}
	if pkt := b.drink(time.Now()); pkt == nil {
		t.Error("血少沒有喝水")
	}
}

func TestDrinksTheRightPotion(t *testing.T) {
	b := fighter(t, 30, 300)
	b.give(t, 901, healPotionID, 5, " (5)")
	b.give(t, 902, strongPotionID, 5, " (5)")
	drank := func(hp int32) int32 {
		b.hp, b.nextPotion = hp, time.Time{}
		pkt := b.drink(time.Now())
		if pkt == nil {
			return 0
		}
		return packet.NewReader(pkt.RawBytes()).ReadD()
	}
	if got := drank(100); got != 902 {
		t.Errorf("缺 200 血喝了 %d，應該喝強力的", got)
	}
	b.maxHP = 40
	if got := drank(15); got != 902 {
		t.Errorf("缺 25 血喝了 %d，小瓶補不滿", got)
	}
	b.maxHP = 20
	if got := drank(8); got != 901 {
		t.Errorf("缺 12 血喝了 %d，小瓶就夠", got)
	}
	if got := drank(20); got != 0 {
		t.Error("滿血還喝水")
	}
}

func TestElfShootsWithBow(t *testing.T) {
	b := growingCompanion(t, classElf, 5)
	b.hp, b.maxHP = 80, 80
	b.give(t, 1, 35, 1, " ($9)")
	b.give(t, 2, 175, 1, "")
	now := time.Now()
	if b.wear(now) != nil {
		t.Error("沒有箭不該換弓")
	}
	b.give(t, 3, arrowID, 300, " (300)")
	pkt := b.wear(now)
	if pkt == nil || packet.NewReader(pkt.RawBytes()).ReadD() != 2 {
		t.Fatal("有箭應該換上弓")
	}
	b.renameItem(1, "象牙塔單手劍")
	b.renameItem(2, "象牙塔長弓 ($9)")
	b.wild(t, mobID, goblinID, point{b.at.x + 1, b.at.y})
	b.engage(mobID, false)
	pkt, _, ok := b.fight(now)
	if !ok || pkt == nil || pkt.RawBytes()[0] != packet.C_OPCODE_FAR_ATTACK {
		t.Error("拿弓應該射箭")
	}
	b.bag = b.bag[:2] // 箭用完
	if !b.outOfArrows() {
		t.Error("不知道箭用完了")
	}
	if pkt := b.wear(now.Add(time.Second)); pkt == nil || packet.NewReader(pkt.RawBytes()).ReadD() != 1 {
		t.Error("箭用完應該換回劍")
	}
}

func TestHelpsMatesInTrouble(t *testing.T) {
	b := fighter(t, 15, 200)
	b.wild(t, mobID, goblinID, point{32682, 32843})
	b.crew.members["乙"] = b
	b.crew.posts = map[string]post{"乙": {mapID: b.mapID, at: point{32681, 32843}, hp: 30, target: mobID, hunted: true}}
	if id, ok := b.nextFoe(time.Now()); !ok || id != mobID {
		t.Error("隊友快倒下卻沒有去幫忙")
	}
	b.crew.posts["乙"] = post{mapID: b.mapID, at: point{32681, 32843}, hp: 90, target: mobID, hunted: true}
	if _, ok := b.nextFoe(time.Now()); ok {
		t.Error("隊友打得好好的不用插手")
	}
}

func TestGuardsOwner(t *testing.T) {
	b := fighter(t, 30, 400)
	b.mode = modeFollow
	b.observe(objectPacket(objectSpec{id: ownerID, at: point{32678, 32843}, name: "主人"}))
	b.wild(t, mobID, zombieID, point{32680, 32843})
	if id, _ := b.nextFoe(time.Now()); id != mobID {
		t.Error("主人旁邊有主動怪卻沒有先清掉")
	}
}

func TestExpectsKinToJoin(t *testing.T) {
	const orcID, orcFighterID = 97001, 97005 // 妖魔 2 級、妖魔鬥士 8 級，打妖魔會引來鬥士
	now := time.Now()
	b := fighter(t, 2, 40)
	b.wild(t, mobID, orcID, point{32679, 32843})
	if id, _ := b.prey(now); id != mobID {
		t.Fatal("只有一隻妖魔時應該敢打")
	}
	b.wild(t, mobID+1, orcFighterID, point{32685, 32843})
	if _, ok := b.prey(now); ok {
		t.Error("打妖魔會引來旁邊的妖魔鬥士，2 級不該去惹")
	}
	b.wild(t, mobID+2, goblinID, point{32680, 32844})
	if id, _ := b.prey(now); id != mobID+2 {
		t.Error("哥布林和妖魔不同族，應該可以打")
	}
	b.observe(objectPacket(objectSpec{id: 50, at: point{32684, 32843}, name: "路人"}))
	b.observe(attackPacket(50, mobID+1))
	if group := b.gang(mobID, now); len(group) != 1 {
		t.Error("正在和路人打的鬥士不會過來")
	}
}

func TestOwnerMakesFightsSafer(t *testing.T) {
	now := time.Now()
	b := fighter(t, 5, 45)
	b.wild(t, mobID, wolfID, point{32679, 32843})
	if b.winnable(mobID, now) {
		t.Fatal("5 級一個人不該打得贏狼人")
	}
	b.mode = modeFollow
	b.observe(objectPacket(objectSpec{id: ownerID, at: point{32678, 32843}, name: "主人"}))
	for range 5 { // 主人一下打 40 點
		b.observe(hitPacket(ownerID, mobID, 40))
	}
	if !b.winnable(mobID, now) {
		t.Error("主人這麼強，跟著打應該沒問題")
	}
}

func TestRaidDoesNotRiskOneShot(t *testing.T) {
	now := time.Now()
	b := fighter(t, 1, 13)
	b.wild(t, mobID, wolfID, point{32679, 32843})
	b.crew.posts = map[string]post{}
	for _, name := range []string{"甲", "乙", "丙"} {
		b.crew.members[name] = &companion{}
		b.crew.posts[name] = post{mapID: b.mapID, at: b.at, hp: 100, level: 1}
	}
	if _, ok := b.raid(now); ok {
		t.Error("1 級被狼人盯上，兩三下就倒了，人再多也不該去")
	}
}

func TestIgnoresMonstersBeyondLongWall(t *testing.T) {
	now := time.Now()
	b := fighter(t, 10, 250) // 傷害是擲骰估的，血量要有餘裕，不然偶爾估成打不贏牆這邊的
	b.onTerrain(t)
	b.mapID, b.at = 4, point{32905, 33461} // 銀騎士村莊西邊，牆有七十格長
	b.wild(t, mobID, zombieID, point{32897, 33461})
	if id, ok := b.prey(now); ok {
		t.Errorf("牆的另一邊要繞很遠，不該去追 %d", id)
	}
	if b.catchable(mobID, now) {
		t.Error("隊友在牆的另一邊打的也追不到")
	}
	b.foes[mobID] = foe{seen: now, mine: true}
	if id, _ := b.nextFoe(now); id != mobID {
		t.Error("牠自己繞過來打人了，要還手")
	}
	delete(b.foes, mobID)
	delete(b.actors, mobID) // 同一種怪物會一起來，先不算牠
	b.wild(t, mobID+1, zombieID, point{32911, 33461})
	if id, _ := b.prey(now); id != mobID+1 {
		t.Errorf("應該打牆這邊的，卻選了 %d", id)
	}
}

// 沒有經驗值、卻會主動打人的也是怪物，被打了才知道要還手或逃；沒有經驗值又溫馴的當成路人。
func TestSeesMonstersWorthNoExperience(t *testing.T) {
	const bandit, cow = 97049, 70984 // 奇岩盜賊、牛
	b := fighter(t, 30, 400)
	now := time.Now()
	b.mapID = 53
	b.wild(t, mobID, bandit, b.at.step(2))
	b.foes[mobID] = foe{seen: now, mine: true}
	if a := b.actors[mobID]; !a.monster || a.foe.Exp != 0 || len(b.attackers(now)) != 1 {
		t.Errorf("奇岩盜賊正在打人，要當成怪物：%+v", a)
	}
	b.mapID = rally.mapID
	b.appear(t, mobID+1, cow, b.at.step(4), 0, 0)
	if b.actors[mobID+1].monster {
		t.Error("牛不是要打的怪物")
	}
}

// 伺服器會放出來的怪物都要認得，不然估不出有多危險：重生點有兩份，還有晚上才出現的、頭目，以及倒下後變成的。
func TestKnowsEveryMonsterOnTheServer(t *testing.T) {
	book, err := testBook()
	if err != nil {
		t.Fatal(err)
	}
	npcs, err := data.LoadNpcTable("../../data/yaml/npc_list.yaml")
	if err != nil {
		t.Fatal(err)
	}
	checked := 0
	for _, name := range []string{"spawn_list", "spawn_supplement", "time_spawn", "boss_spawn"} {
		var file struct {
			Spawns []struct {
				NpcID int32 `yaml:"npc_id"`
				MapID int16 `yaml:"map_id"`
			} `yaml:"spawns"`
		}
		if err := loadYAML("../../data/yaml/"+name+".yaml", &file); err != nil {
			t.Fatal(err)
		}
		if len(file.Spawns) == 0 {
			t.Errorf("%s 沒有讀到怪物", name)
		}
		for _, s := range file.Spawns {
			for npc := npcs.Get(s.NpcID); npc != nil && npc.Impl == "L1Monster" && npc.Level > 0; npc = npcs.Get(npc.TransformID) {
				checked++
				if book.foe(npc.NameID, uint16(npc.GfxID), s.MapID, byte(min(npc.Level, 255))) == nil {
					t.Fatalf("%s 的%s（%d）在 %d 號地圖，機器人不認得", name, npc.Name, npc.NpcID, s.MapID)
				}
			}
		}
	}
	if checked < 5000 {
		t.Errorf("只檢查了 %d 筆", checked)
	}
}
