package main

import (
	"slices"
	"testing"
	"time"

	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/net/packet"
)

// 限時地圖的分組要和伺服器一樣，不然會把別的地監當成不能去。
func TestTimedMapsMatchServer(t *testing.T) {
	for id := range int16(10000) {
		want := 0
		if g := handler.GetMapTimerGroup(id); g != nil {
			want = g.OrderID
		}
		if timedMaps[id] != want {
			t.Errorf("圖 %d 是第 %d 組，伺服器是第 %d 組", id, timedMaps[id], want)
		}
	}
}

// 照伺服器送來的剩餘時間決定還能不能去；倒下時的 0 不是用完，隔天重新計算。
func TestReadsMapTimer(t *testing.T) {
	now := time.Now()
	b := growingCompanion(t, classKnight, 32)
	enter := func(mapID int16) {
		w := packet.NewWriterWithOpcode(packet.S_OPCODE_WORLD)
		w.WriteH(uint16(mapID))
		b.observe(w.RawBytes())
	}
	clock := func(seconds uint16) {
		w := packet.NewWriterWithOpcode(packet.S_OPCODE_EVENT)
		w.WriteC(eventMapTimer)
		w.WriteH(seconds)
		b.observe(w.RawBytes())
	}
	shut := func() bool { return b.closed(307, now) }

	enter(307)
	clock(5000)
	clock(0) // 倒下了
	if enter(4); shut() {
		t.Error("只是倒下，還有很多時間")
	}
	enter(308)
	clock(600)
	if len(b.spent(now)) != 0 || b.closed(309, now) {
		t.Error("人在裡面，還有十分鐘可以練")
	}
	clock(30)
	if len(b.spent(now)) != 1 {
		t.Error("快沒時間了，該走了")
	}
	if enter(4); !shut() || b.closed(7, now) || b.closed(4, now) {
		t.Error("只有地下洞穴今天不能再去")
	}
	b.rations = nil
	enter(307)
	clock(0) // 早就用完了，一進來就被送走
	if enter(4); !shut() {
		t.Error("一進去就是 0，今天不能再去")
	}
	if b.closed(307, now.AddDate(0, 0, 1)) {
		t.Error("隔天可以再去")
	}
}

// 今天時間用完的人不排去那裡，也不跟去那裡的隊伍。
func TestSpentStaysOut(t *testing.T) {
	now := time.Now()
	c := &crew{members: map[string]*companion{}, posts: map[string]post{}, lodgings: map[string]lodging{}}
	me := post{mapID: rally.mapID, at: rally.at, level: 32, hp: 100, squad: true, when: now, class: classKnight}
	home := func(spent ...int) camp {
		me.spent = spent
		c.members["甲"], c.posts["甲"], c.lodgings["甲"], c.lastCount = &companion{}, me, lodging{0, now.Add(-campStay)}, nil
		return camps[c.settle("甲", now)]
	}
	if k := home(); k.field.mapID != 309 {
		t.Fatalf("32 級應該去地下洞穴三樓，卻去 %+v", k)
	}
	if k := home(6); timedMaps[k.field.mapID] == 6 {
		t.Errorf("今天沒有時間了，還去 %+v", k)
	}
	pit := slices.IndexFunc(camps, func(k camp) bool { return k.field.mapID == 309 })
	c.lodgings["甲"], c.lastCount = lodging{pit, now}, nil // 剛決定住這裡，時間就用完了
	if k := camps[c.settle("甲", now)]; timedMaps[k.field.mapID] == 6 {
		t.Error("時間用完了還留在地下洞穴的隊伍")
	}
	c.posts["隊長"] = post{camp: pit, class: classElf}
	if c.seated("隊長", me) {
		t.Error("今天不能去的人不該加入")
	}
	if me.spent = nil; !c.seated("隊長", me) {
		t.Error("有時間的人可以加入")
	}

	team, at := delvers(t, classElf, classWizard, classKnight)
	b := team[0]
	band := map[string]post{"乙": {mapID: b.mapID, at: b.at, level: 26, hp: 100, scroll: true, stock: map[int32]int32{adenaID: 20000}}}
	if len(b.packed(band)) != 1 {
		t.Fatal("準備好的人可以出發")
	}
	p := band["乙"]
	p.spent = []int{timedMaps[camps[b.camp].field.mapID]}
	band["乙"] = p
	if len(b.packed(band)) != 0 {
		t.Error("沒有時間的人不能一起出發")
	}
	b.rations = map[int]ration{6: {0, at.YearDay()}}
	if _, ok := b.tripTo(camps[b.camp].field, squadBand, whyHunt, at); ok {
		t.Error("今天進不去，不要走過去")
	}
}

// 去地監深處的路上一直打怪、等人，也要走得到，不能因為逾時就把前面的入口當成走不到。
func TestFightsOnTheWayToTheDepths(t *testing.T) {
	team, now := delvers(t, classKnight, classElf, classWizard, classKnight)
	b := team[0]
	b.camp = slices.IndexFunc(camps, func(k camp) bool { return k.field.mapID == 10 })
	b.mapID, b.at, b.delving = camps[b.camp].mapID, camps[b.camp].at, true
	reports(team, now)
	if !b.seekGround(now) {
		t.Fatal("要出發去四樓")
	}
	for n := 1; n < 4000 && b.trip.why != "" && b.mapID != 10; n++ {
		_, wait, _ := b.travel(now)
		now = now.Add(max(wait, thinkEvery))
		if len(b.trip.legs) > 0 && b.trip.legs[0].at == b.at && b.trip.legs[0].mapID == b.mapID {
			b.mapID, b.at, b.jumped = b.trip.legs[0].toMap, b.trip.legs[0].to, true
		}
		if n%20 == 0 {
			now = now.Add(25 * time.Second) // 打一隻怪
		}
	}
	if b.mapID != 10 {
		t.Errorf("停在圖 %d %v，沒有走到四樓", b.mapID, b.at)
	}
}
