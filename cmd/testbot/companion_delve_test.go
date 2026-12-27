package main

import (
	"fmt"
	"slices"
	"testing"
	"time"
)

// delvers 是一隊 26 級的人，都在銀騎士村：隊長是騎士，其他人照 classes。
func delvers(t *testing.T, classes ...int) (team []*companion, now time.Time) {
	t.Helper()
	now = time.Now()
	captain := growingCompanion(t, classKnight, 26)
	captain.onTerrain(t)
	captain.crew.cfg.goal = 45
	pit := slices.IndexFunc(camps, camp.deep)
	for i, class := range append([]int{classKnight}, classes...) {
		b := captain
		if i > 0 {
			b = growingCompanion(t, class, 26)
			b.crew = captain.crew
		}
		b.charName, b.id, b.number = fmt.Sprintf("員%d", i), int32(100+i), i
		b.mode, b.mapID, b.at, b.camp = modeFree, rally.mapID, point{rally.at.x + int32(i), rally.at.y}, pit
		b.hp, b.maxHP, b.str, b.dex, b.con, b.ac, b.exp, b.mr = 400, 400, 18, 14, 16, -9, 500000, 20
		b.give(t, 900, 148, 1, " ($9)")
		b.give(t, 901, healPotionID, 30, " (30)")
		b.give(t, 902, homeScrollID, 3, " (3)")
		b.give(t, 903, adenaID, 20000, "")
		captain.crew.members[b.charName] = b
		captain.crew.mu.Lock()
		if captain.crew.lodgings == nil {
			captain.crew.lodgings = map[string]lodging{}
		}
		captain.crew.lodgings[b.charName] = lodging{pit, now}
		captain.crew.mu.Unlock()
		team = append(team, b)
	}
	reports(team, now)
	captain.crew.mu.Lock()
	for _, b := range team[1:] {
		captain.crew.follow(b.charName, captain.charName, now)
	}
	captain.crew.mu.Unlock()
	return team, now
}

// lose 讓背包裡的一件道具不見了。
func (b *companion) lose(id int32) {
	b.bag = slices.DeleteFunc(b.bag, func(it bagItem) bool { return it.id == id })
	b.takeStock()
}

func reports(team []*companion, now time.Time) {
	for _, b := range team {
		b.report(now)
	}
}

func TestDelveNeedsAFullTeam(t *testing.T) {
	for name, tt := range map[string]struct {
		classes []int
		spoil   func(team []*companion)
		want    bool
	}{
		"人和職業都齊":   {classes: []int{classElf, classDragonKnight, classDarkElf}, want: true},
		"人太少":      {classes: []int{classElf, classDragonKnight}},
		"沒有人會補血":   {classes: []int{classDarkElf, classDragonKnight, classDarkElf, classKnight}},
		"有人等級不夠":   {classes: []int{classElf, classDragonKnight, classDarkElf}, spoil: func(team []*companion) { team[3].level = 18 }},
		"有人還沒來":    {classes: []int{classElf, classDragonKnight, classDarkElf}, spoil: func(team []*companion) { team[2].at.x += townNear + 10 }},
		"沒有回村的卷軸":  {classes: []int{classElf, classDragonKnight, classDarkElf}, spoil: func(team []*companion) { team[1].lose(902) }},
		"有人付不起傳送費": {classes: []int{classElf, classDragonKnight, classDarkElf}, spoil: func(team []*companion) { team[2].lose(903) }},
		"水不夠": {classes: []int{classElf, classDragonKnight, classDarkElf}, spoil: func(team []*companion) {
			for _, b := range team {
				b.lose(901)
			}
		}},
	} {
		t.Run(name, func(t *testing.T) {
			team, now := delvers(t, tt.classes...)
			if tt.spoil != nil {
				tt.spoil(team)
			}
			reports(team, now)
			captain := team[0]
			captain.sortie(captain.band(), now)
			if captain.delving != tt.want {
				t.Errorf("出發：%v，應該是 %v", captain.delving, tt.want)
			}
		})
	}
}

// 還沒準備好的人留在村裡，去跟下一隊；不要讓大家在傳送點等他。
func TestDelveLeavesTheUnreadyBehind(t *testing.T) {
	team, now := delvers(t, classElf, classDragonKnight, classDarkElf, classKnight)
	team[4].lose(903)
	reports(team, now)
	captain := team[0]
	if captain.regroup(now); !captain.delving || len(captain.band()) != 3 {
		t.Errorf("應該帶另外三個人出發，出發：%v，隊員 %d 個", captain.delving, len(captain.band()))
	}
}

// 整隊從村裡走到地下：隊長先過傳送點時會等大家，人都到了才繼續；剩兩個人時一起用卷軸回村裡。
func TestDelveTravelsTogether(t *testing.T) {
	team, now := delvers(t, classElf, classDragonKnight, classDarkElf)
	captain, field := team[0], camps[team[0].camp].field
	if captain.regroup(now); !captain.delving {
		t.Fatal("湊齊了卻沒有出發")
	}
	if !captain.seekGround(now) || captain.trip.mapID != field.mapID || len(captain.trip.legs) != 2 {
		t.Fatalf("應該搭傳送到風木村旁邊，再走進地下：%+v", captain.trip)
	}

	leg := captain.trip.legs[0]
	now = now.Add(convoyWait * 2)
	captain.at, captain.jumped = leg.to, true // 隊長先被傳送過去
	reports(team, now)
	if _, _, waits := captain.regroup(now); !waits || !captain.rallyBy.IsZero() || !captain.delving {
		t.Fatal("後面的人還沒到，隊長應該在原地等，不要回村集合")
	}
	mate := team[1]
	if mate.march(now); !mate.delving || mate.trip.why != whySquad || mate.trip.legs[0].to != leg.to {
		t.Fatalf("隊員應該搭同一個傳送跟上去：%+v", mate.trip)
	}
	for _, b := range team[1:] {
		b.at, b.trip = leg.to, journey{}
	}
	reports(team, now)
	if _, _, waits := captain.regroup(now); waits {
		t.Fatal("大家都到了，應該繼續走")
	}
	if captain.travel(now); len(captain.trip.legs) != 1 {
		t.Fatalf("過了傳送點，還剩 %d 段", len(captain.trip.legs))
	}

	now = now.Add(convoyWait * 2)
	captain.mapID, captain.at = field.mapID, field.at // 隊長先走進地下
	reports(team, now)
	if _, _, waits := captain.regroup(now); !waits || !captain.rallyBy.IsZero() || !captain.delving {
		t.Fatal("剛走進地下，隊長應該等大家，不要回村集合")
	}

	for _, b := range team {
		b.mapID, b.at, b.trip, b.camp = field.mapID, field.at, journey{}, captain.camp
	}
	reports(team, now)
	if captain.astray() || !captain.seekGround(now) || captain.trip.mapID != field.mapID || len(captain.trip.legs) != 0 {
		t.Fatalf("到了地下，應該在這一層找怪打：%+v", captain.trip)
	}

	now = now.Add(convoyWait + time.Second)
	for _, b := range team[2:] { // 兩個人倒下，回到村裡；其中一個已經跟了別的隊伍
		b.mapID, b.at = rally.mapID, rally.at
	}
	captain.crew.part(team[3].charName)
	captain.nextRally = now.Add(time.Hour) // 剛集合過也一樣
	reports(team, now)
	pkt, _, _ := captain.regroup(now)
	if used(pkt) != 902 {
		t.Fatal("剩兩個人，應該用卷軸回村裡")
	}
	captain.report(now)
	mate.nextHome = time.Time{}
	if pkt, _, _ = mate.march(now); used(pkt) != 902 {
		t.Error("隊長要回去，隊員也要一起用卷軸回去")
	}
	captain.mapID, captain.at = rally.mapID, rally.at
	captain.report(now)
	if captain.regroup(now); captain.delving {
		t.Error("回到村裡，要重新湊齊才能再去")
	}
}

// 出來以後走不回集合的地方，就結束出征在附近練功，不要一直重複想回村。
func TestDelveEndsWhenVillageIsOutOfReach(t *testing.T) {
	team, now := delvers(t, classElf)
	captain := team[0]
	for _, b := range team {
		b.delving, b.camp = true, captain.camp
		b.at.x += 200
		b.lose(902) // 沒有卷軸
	}
	now = now.Add(convoyWait * 2)
	captain.passed = place{captain.mapID, captain.at}
	captain.noWay = map[place]time.Time{captain.base(): now.Add(time.Hour)}
	reports(team, now)
	if captain.regroup(now); captain.delving {
		t.Error("走不回村裡，還當作在出征")
	}
}

// 等級夠的人離開等級低的隊伍，去地下的基地集合；越強的去越深的地方，位子滿了就去淺一點的。
func TestStrongerOnesGatherForDelving(t *testing.T) {
	now := time.Now()
	c := &crew{members: map[string]*companion{}, posts: map[string]post{}, lodgings: map[string]lodging{}}
	arrive := func(name string, level byte, home int, since time.Time) int {
		c.members[name] = &companion{}
		c.posts[name] = post{mapID: rally.mapID, at: rally.at, level: level, hp: 100, squad: true, when: now, class: classKnight}
		c.lodgings[name] = lodging{home, since}
		return c.settle(name, now)
	}
	depth := func(i int) int16 { return camps[i].field.mapID }
	long := now.Add(-campStay)
	gludin := func() { // 古魯丁地監四、五樓先坐滿
		for i, k := range camps {
			if k.field.mapID == 10 || k.field.mapID == 11 {
				for n := range k.room {
					arrive(fmt.Sprintf("古魯丁%d-%d", i, n), 26, i, now)
				}
			}
		}
		c.lastCount = nil
	}
	gludin()
	arrive("隊員", 18, 0, long)
	c.follow("隊員", "隊長", now)
	if got := arrive("隊長", 22, 0, long); depth(got) != 307 || len(c.squads) != 0 {
		t.Errorf("22 級的去了第 %d 個基地，還有 %d 個隊員跟著", got, len(c.squads))
	}
	if got := arrive("剛到", 22, 0, now); depth(got) != 0 {
		t.Error("剛決定住哪裡，不該又搬家")
	}
	if got := arrive("更強", 26, 0, long); depth(got) != 308 {
		t.Errorf("26 級的去了第 %d 個基地", got)
	}
	if got := arrive("最強", 32, 0, long); depth(got) != 309 {
		t.Errorf("32 級的去了第 %d 個基地", got)
	}
	second := slices.IndexFunc(camps, func(k camp) bool { return k.field.mapID == 308 })
	for i := range camps[second].room {
		arrive(fmt.Sprintf("路人%d", i), 26, second, now)
	}
	c.lastCount = nil // 上面直接改了住處，重新統計
	valley := arrive("晚到", 26, 0, long)
	if camps[valley].title != "龍之谷" {
		t.Errorf("二樓滿了，26 級的卻去第 %d 個基地", valley)
	}
	for i := range camps[valley].room {
		arrive(fmt.Sprintf("旅人%d", i), 26, valley, now)
	}
	c.lastCount = nil
	if got := arrive("更晚到", 26, 0, long); depth(got) != 307 {
		t.Errorf("龍之谷也滿了，26 級的卻去第 %d 個基地", got)
	}

	// 在地下升級了，回到村裡才換到更深的地方
	first := slices.IndexFunc(camps, camp.deep)
	c.lodgings = map[string]lodging{}
	gludin()
	c.lodgings["升級"] = lodging{first, long}
	c.members["升級"], c.posts["升級"] = &companion{}, post{mapID: 307, at: camps[first].field.at, level: 26, hp: 100, when: now, delving: true}
	c.out("升級", now)
	if got := c.settle("升級", now); got != first {
		t.Errorf("還在地下就換到第 %d 個基地", got)
	}
	c.lastCount = nil
	c.posts["升級"] = post{mapID: rally.mapID, at: rally.at, level: 26, hp: 100, when: now}
	if got := c.settle("升級", now); depth(got) != 308 {
		t.Errorf("回到村裡，應該換到二樓，卻是第 %d 個基地", got)
	}

	// 一直湊不齊的人先去別的地方練功，一陣子內不再排他來
	c.sorties = nil
	if got := arrive("湊不齊", 22, first, long.Add(-time.Second)); depth(got) != 0 {
		t.Errorf("等了半小時都沒有出發，還留在第 %d 個基地", got)
	}
	now = now.Add(campStay)
	if got := arrive("湊不齊", 22, 0, long); depth(got) != 0 {
		t.Errorf("剛離開又被排回第 %d 個基地", got)
	}
}

// 最後一個位子留給會補血的人；隊伍已經到了地下，倒下回村的人跟別的隊伍走。
func TestDelveSeats(t *testing.T) {
	team, now := delvers(t, classDragonKnight, classDarkElf, classKnight)
	c, captain := team[0].crew, team[0].charName
	c.mu.Lock()
	if c.seated(captain, post{class: classKnight}) || !c.seated(captain, post{class: classElf}) {
		t.Error("還沒有人會補血，最後一個位子要留給妖精或法師")
	}
	c.mu.Unlock()
	team[0].delving = true
	team[0].report(now)
	c.mu.Lock()
	if c.seated(captain, post{class: classElf}) {
		t.Error("已經出發的隊伍不收人")
	}
	c.mu.Unlock()
	for _, b := range team[:3] {
		b.delving, b.mapID, b.at = true, 307, camps[b.camp].field.at
	}
	reports(team, now)
	if got, _ := c.enlist(team[1].charName, now); got != captain {
		t.Errorf("一起在地下的人應該繼續跟著隊長，卻是 %q", got)
	}
	if got, _ := c.enlist(team[3].charName, now); got == captain {
		t.Error("隊伍已經在地下，不該一個人走過去")
	}
}

// 出征在外不去買賣或辦事：隊長一走，後面的人就散了，剛到的整隊又得回村。
func TestDelversRunNoErrandsUntilTheyReturn(t *testing.T) {
	team, now := delvers(t, classElf, classDragonKnight, classDarkElf)
	captain := team[0]
	captain.mapID, captain.at = 4, point{32640, 33203} // 去地下的路上，離集合的村莊很遠
	captain.lose(901)                                  // 沒有水，一定會想去買
	for _, delving := range []bool{true, false} {
		captain.delving, captain.nextShop, captain.nextHome, captain.nextGift = delving, time.Time{}, time.Time{}, now.Add(time.Hour)
		if _, _, busy := captain.errands(now); busy == delving {
			t.Errorf("出征：%v，去辦事：%v", delving, busy)
		}
	}
}

// 龍之谷和村莊在同一張地圖：在威頓湊齊了才走過去，到了只在谷裡打，落單的人用卷軸回村。
func TestDragonValleyExpedition(t *testing.T) {
	valley := slices.IndexFunc(camps, func(k camp) bool { return k.title == "龍之谷" })
	if valley < 0 || !camps[valley].takes(24) || camps[valley].takes(23) {
		t.Fatal("龍之谷收 24 級以上的")
	}
	home := camps[valley]
	if !home.covers(4, home.field.at) || home.covers(4, home.at) || home.covers(307, home.field.at) || camps[0].covers(4, camps[0].at) {
		t.Error("只有谷裡才算出征的地方，村莊與別的地圖都不算")
	}
	few, now := delvers(t, classElf, classDragonKnight, classDarkElf)
	if few[0].camp = valley; few[0].balanced(few[0].band()) {
		t.Error("四個人太少，打不過一群骷髏")
	}
	if few[0].mentor = true; !few[0].balanced(few[0].band()) {
		t.Error("有高手帶，四個人就能去")
	}
	team, now := delvers(t, classElf, classDragonKnight, classDarkElf, classKnight, classWizard, classKnight)
	captain := team[0]
	for i, b := range team {
		b.maxHP, b.hp = 480, 480
		b.camp, b.at = valley, point{home.at.x + int32(i), home.at.y}
		b.crew.lodgings[b.charName] = lodging{valley, now}
	}
	reports(team, now)
	if captain.regroup(now); !captain.delving {
		t.Fatal("在威頓湊齊了，應該出發")
	}
	reports(team, now)
	if !captain.astray() {
		t.Error("還在村裡，應該往龍之谷走")
	}
	if !captain.seekGround(now) || !home.covers(captain.trip.mapID, captain.trip.at) {
		t.Fatalf("應該走去龍之谷，實際 %+v", captain.trip)
	}
	for i, b := range team {
		b.at, b.trip = point{home.field.at.x + int32(i), home.field.at.y}, journey{}
	}
	reports(team, now)
	if trip, ok := captain.huntTrip(true, now); !ok || !home.covers(trip.mapID, trip.at) {
		t.Errorf("到了谷裡應該找得到怪打，實際 %v %+v", ok, trip)
	}

	alone := team[1]
	alone.delving = false
	if !alone.marooned() {
		t.Error("隊伍散了，一個人在谷裡應該用卷軸回村")
	}
	if alone.camp = 1; alone.marooned() {
		t.Error("別的基地的人只是路過，不用回村")
	}
}

// 海音西邊的野外：14～19 級的在銀騎士村湊齊一隊才走過去，練到 20 級就換地方；怪物會主動打人，不能一個人去。
func TestWildsWestOfHeine(t *testing.T) {
	wilds := slices.IndexFunc(camps, func(k camp) bool { return k.title == "海音西邊的野外" })
	if wilds < 0 || !camps[wilds].takes(14) || !camps[wilds].takes(19) || camps[wilds].takes(13) || camps[wilds].takes(20) {
		t.Fatal("收 14～19 級的")
	}
	home := camps[wilds]
	if !home.deep() || home.place != rally || !home.covers(4, home.field.at) || home.covers(4, rally.at) {
		t.Error("在銀騎士村集合，野外才算出征的地方")
	}
	gather := func(classes ...int) ([]*companion, time.Time) {
		team, now := delvers(t, classes...)
		for i, b := range team {
			b.level, b.camp, b.at, b.trip = 16, wilds, point{rally.at.x + int32(i), rally.at.y}, journey{}
			b.crew.lodgings[b.charName] = lodging{wilds, now}
		}
		reports(team, now)
		return team, now
	}
	few, now := gather(classElf, classDragonKnight, classDarkElf)
	if few[0].regroup(now); few[0].delving {
		t.Error("四個人太少，不要出發")
	}
	team, now := gather(classElf, classDragonKnight, classDarkElf, classKnight)
	captain := team[0]
	if captain.regroup(now); !captain.delving {
		t.Fatal("湊齊了應該出發")
	}
	reports(team, now)
	if !captain.seekGround(now) || !home.covers(captain.trip.mapID, captain.trip.at) {
		t.Fatalf("應該走去野外，實際 %+v", captain.trip)
	}
	for i, b := range team {
		b.at, b.trip = point{home.field.at.x + int32(i), home.field.at.y}, journey{}
	}
	reports(team, now)
	if trip, ok := captain.huntTrip(true, now); !ok || !home.covers(trip.mapID, trip.at) {
		t.Errorf("到了應該找得到怪打，實際 %v %+v", ok, trip)
	}
}

// 古魯丁地監：照等級分到各樓，練到太強就離開；從村裡走得到每一樓。
func TestGludinDungeon(t *testing.T) {
	now := time.Now()
	c := &crew{members: map[string]*companion{}, posts: map[string]post{}, lodgings: map[string]lodging{}}
	settle := func(name string, level byte) int16 {
		c.members[name] = &companion{}
		c.posts[name] = post{mapID: rally.mapID, at: rally.at, level: level, hp: 100, squad: true, when: now, class: classKnight}
		if _, had := c.lodgings[name]; !had {
			c.lodgings[name] = lodging{0, now.Add(-campStay)}
		}
		return camps[c.settle(name, now)].field.mapID
	}
	for level, want := range map[byte]int16{11: 7, 12: 7, 13: 8, 14: 4, 15: 4, 16: 9, 17: 9, 18: 9, 19: 9, 21: 307, 24: 11, 28: 11, 29: 308} {
		if got := settle(fmt.Sprint(level, "級"), level); got != want {
			t.Errorf("%d 級應該去圖 %d，卻去圖 %d", level, want, got)
		}
	}
	if got := settle("11級", 17); got == 7 {
		t.Error("17 級還留在一樓，太強了")
	}

	team, now := delvers(t, classElf, classDragonKnight, classDarkElf, classKnight, classWizard)
	b := team[0]
	for i, k := range camps {
		if k.field.mapID < 7 || k.field.mapID > 11 {
			continue
		}
		if k.young() {
			t.Error("地監的位子不能跟著新手的人數放大")
		}
		b.camp, b.level, b.delving, b.trip = i, k.from, true, journey{}
		b.mapID, b.at = k.mapID, k.at
		if trip, ok := b.tripTo(k.field, townNear, whyHunt, now); !ok || trip.mapID != k.field.mapID || len(trip.legs) != int(k.field.mapID)-6 {
			t.Errorf("從古魯丁村走不到圖 %d：%v %+v", k.field.mapID, ok, trip)
		}
	}
}

// 沒錢搬家的人只能留在地面的基地練功，不能算成要去地下的人。
func TestBrokeStaysAboveGround(t *testing.T) {
	gludin := post{mapID: 4, at: point{32610, 32762}, class: classKnight, level: 14}
	if i := campNear(gludin); i >= 0 {
		t.Errorf("14 級在古魯丁村，附近沒有適合他的地面基地，卻是第 %d 個", i)
	}
	gludin.level = 6
	if i := campNear(gludin); i < 0 || camps[i].deep() {
		t.Errorf("6 級可以留在古魯丁，卻是 %d", i)
	}
}

// 在路上停下來打怪不是卡住：打完要接著走，不能把前面的入口當成過不去，讓整隊留在一樓閒晃。
func TestFightingIsNotStuck(t *testing.T) {
	team, now := delvers(t, classKnight, classElf, classWizard, classKnight)
	captain := team[0]
	first := slices.IndexFunc(camps, func(c camp) bool { return c.field.mapID == 10 })
	for _, b := range team {
		b.camp, b.delving, b.mapID, b.at = first, true, 7, point{32780, 32760} // 古魯丁地監一樓，要去四樓
	}
	reports(team, now)
	if !captain.seekGround(now) || len(captain.trip.legs) != 3 {
		t.Fatalf("要走三道門去四樓：%+v", captain.trip)
	}
	next := captain.trip.legs[0]
	captain.travel(now)
	now = now.Add(stuckAfter + 5*time.Second) // 打了十幾秒的怪
	if _, _, ok := captain.travel(now); !ok || len(captain.trip.legs) != 3 || now.Before(captain.noWay[place{next.mapID, next.at}]) {
		t.Fatal("打完怪要接著往四樓走")
	}
	for range int(stuckAfter/time.Second) + 1 { // 一直在走，卻沒有動
		now, captain.at = now.Add(time.Second), point{32780, 32760}
		captain.travel(now)
	}
	if !now.Before(captain.noWay[place{next.mapID, next.at}]) {
		t.Error("真的卡住了，要換條路")
	}
}

// 去古魯丁地監四、五樓要走十幾分鐘，每人帶不到四十瓶水就到不了：先在村裡買夠再出發。
func TestLongDelveNeedsMoreWater(t *testing.T) {
	for _, field := range []int16{10, 11} {
		pit := slices.IndexFunc(camps, func(k camp) bool { return k.field.mapID == field })
		for water, want := range map[int32]bool{30: false, 45: true} {
			team, now := delvers(t, classElf, classDragonKnight, classDarkElf, classKnight)
			captain := team[0]
			for i, b := range team {
				b.camp, b.at = pit, point{camps[pit].at.x + int32(i), camps[pit].at.y}
				b.crew.lodgings[b.charName] = lodging{pit, now}
				b.lose(901)
				b.give(t, 901, healPotionID, water, fmt.Sprintf(" (%d)", water))
				if thirsty := b.potions() < b.thirstyBelow(); thirsty == want {
					t.Errorf("帶 %d 瓶，要不要先去買應該是 %v", water, !want)
				}
			}
			reports(team, now)
			if captain.regroup(now); captain.delving != want {
				t.Errorf("去圖 %d，每人 %d 瓶水，出發應該是 %v", field, water, want)
			}
			if captain.delving = true; captain.thirstyBelow() >= 40 {
				t.Error("出發以後不要一少於四十瓶就想回村買")
			}
		}
	}
}

// 古魯丁地監四樓到五樓的樓梯，直線四十幾格要繞兩百多步；時間要夠走完，不然以為走不到，就留在四樓閒晃。
func TestMazeGetsEnoughTime(t *testing.T) {
	team, now := delvers(t, classElf, classDragonKnight, classDarkElf)
	b := team[0]
	b.mapID, b.at = 10, point{32763, 32773}
	stairs := point{32726, 32737}
	trip, ok := b.tripTo(place{11, point{32728, 32724}}, 5, whyHunt, now)
	if !ok || len(trip.legs) != 1 || trip.legs[0].at != stairs {
		t.Fatalf("應該走樓梯下去：%v", trip.legs)
	}
	b.trip = trip
	steps := len(b.route(stairs, 0, nil, noToll, now))
	if steps < 200 || trip.by.Sub(now) > time.Duration(steps)*b.stepEvery() {
		t.Fatalf("這條路要夠長，照直線估的時間走不完才有意義：%d 步、%v", steps, trip.by.Sub(now))
	}
	if _, _, ok := b.travel(now); !ok || b.trip.by.Sub(now) < time.Duration(steps)*b.stepEvery() {
		t.Fatalf("%d 步只給 %v", steps, b.trip.by.Sub(now))
	}
	by := b.trip.by
	if b.travel(now.Add(time.Minute)); b.trip.by != by {
		t.Error("同一段路只算一次，不然真的走不到時不會放棄")
	}
}
