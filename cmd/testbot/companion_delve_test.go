package main

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/net/packet"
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

// descend 讓整隊站在地下的入口旁邊，正在出征。
func descend(team []*companion, now time.Time) {
	for i, b := range team {
		field := camps[b.camp].field
		b.mapID, b.at, b.delving, b.crossedAt = field.mapID, point{field.at.x + int32(i), field.at.y}, true, now.Add(-convoyWait)
	}
	reports(team, now)
}

// 隊長一個人用卷軸離開，或倒下了，就把隊伍交給還在地下的人。以前他先回到村裡，發現旁邊沒有人就叫大家都回去。
func TestCaptainHandsOverTheDelve(t *testing.T) {
	for name, tt := range map[string]struct {
		classes []int
		spoil   func(team []*companion)
		heir    string
	}{
		"交給能走在前面的": {classes: []int{classElf, classDarkElf, classDragonKnight, classWizard}, heir: "員3"},
		"血太少的不行":   {classes: []int{classElf, classDarkElf, classDragonKnight, classWizard}, spoil: func(team []*companion) { team[3].hp = 100 }, heir: "員2"},
		"水多的優先":    {classes: []int{classElf, classKnight, classKnight}, spoil: func(team []*companion) { team[3].give(t, 905, healPotionID, 9, "") }, heir: "員3"},
		"沒有人能走在前面": {classes: []int{classElf, classWizard, classIllusionist}},
		"剩不到三個人":   {classes: []int{classElf, classDragonKnight}},
		"沒有人有水": {classes: []int{classElf, classDarkElf, classDragonKnight, classWizard}, spoil: func(team []*companion) {
			for _, b := range team {
				b.lose(901)
			}
		}},
		"有人不在這一層": {classes: []int{classElf, classDragonKnight, classDarkElf}, spoil: func(team []*companion) { team[1].mapID = rally.mapID }},
	} {
		for _, way := range []string{"用卷軸離開", "倒下"} {
			t.Run(name+"/"+way, func(t *testing.T) {
				team, now := delvers(t, tt.classes...)
				descend(team, now)
				if tt.spoil != nil {
					tt.spoil(team)
					reports(team, now)
				}
				captain := team[0]
				if way == "倒下" {
					captain.learnDeath(now)
				} else if pkt := captain.vanish(); pkt == nil || packet.NewReader(pkt.RawBytes()).Opcode() != packet.C_OPCODE_USE_ITEM {
					t.Fatal("應該用回家的卷軸")
				}
				captain.mapID, captain.at = rally.mapID, rally.at
				captain.report(now)
				for _, b := range team[1:] {
					want := tt.heir
					if tt.heir == "" {
						want = captain.charName // 照舊跟著他回村裡
					} else if b.charName == tt.heir {
						want = ""
					}
					if got, _ := captain.crew.enlist(b.charName, now); b.mapID == camps[b.camp].field.mapID && got != want {
						t.Errorf("%s 跟著 %q，應該是 %q", b.charName, got, want)
					}
				}
				if tt.heir == "" {
					return
				}
				if n := len(captain.band()); n != 0 {
					t.Errorf("離開的隊長還帶著 %d 個人", n)
				}
				heir := captain.crew.members[tt.heir]
				for range 10 { // 接手的人繼續練功，不會馬上叫大家回去
					now = now.Add(time.Second)
					reports(team, now)
					heir.march(now)
				}
				if !heir.delving || !heir.rallyBy.IsZero() || len(heir.band()) != len(team)-2 {
					t.Errorf("接手的人：出征 %v，要回村 %v，帶 %d 個人", heir.delving, !heir.rallyBy.IsZero(), len(heir.band()))
				}
			})
		}
	}
}

// 在村莊附近練功時也一樣：隊長一個人先離開，其他人留在原地繼續打。以前隊長血剩一半用卷軸回村，血和水都夠的隊員也全部跟著回去。
func TestCaptainHandsOverTheHunt(t *testing.T) {
	for name, tt := range map[string]struct {
		classes []int
		spoil   func(team []*companion, now time.Time)
		heir    string
	}{
		"交給能走在前面的": {classes: []int{classElf, classDarkElf, classDragonKnight, classWizard}, heir: "員3"},
		"剩兩個人也行":   {classes: []int{classElf, classDragonKnight}, heir: "員2"},
		"只剩一個人":    {classes: []int{classDragonKnight}},
		"沒有人能走在前面": {classes: []int{classElf, classWizard}},
		"本來就要回村裡":  {classes: []int{classElf, classDragonKnight}, spoil: func(team []*companion, now time.Time) { team[0].rallyBy = now.Add(rallyFor) }},
		"已經在村裡": {classes: []int{classElf, classDragonKnight}, spoil: func(team []*companion, _ time.Time) {
			for _, b := range team {
				b.at = rally.at
			}
		}},
	} {
		for _, way := range []string{"用卷軸離開", "倒下"} {
			t.Run(name+"/"+way, func(t *testing.T) {
				team, now := delvers(t, tt.classes...)
				for i, b := range team {
					b.camp, b.at = 0, point{rally.at.x + 150 + int32(i), rally.at.y}
					b.crew.lodgings[b.charName] = lodging{0, now}
				}
				if tt.spoil != nil {
					tt.spoil(team, now)
				}
				reports(team, now)
				captain := team[0]
				if way == "倒下" {
					captain.learnDeath(now)
				} else if pkt := captain.vanish(); pkt == nil || packet.NewReader(pkt.RawBytes()).Opcode() != packet.C_OPCODE_USE_ITEM {
					t.Fatal("應該用回家的卷軸")
				}
				captain.at = rally.at
				captain.report(now)
				for _, b := range team[1:] {
					want := tt.heir
					if tt.heir == "" {
						want = captain.charName // 照舊跟著他回村裡
					} else if b.charName == tt.heir {
						want = ""
					}
					if got, _ := captain.crew.enlist(b.charName, now); got != want {
						t.Errorf("%s 跟著 %q，應該是 %q", b.charName, got, want)
					}
				}
				if tt.heir == "" {
					return
				}
				heir := captain.crew.members[tt.heir]
				for range 10 { // 留下的人繼續練功，不會馬上回去
					now = now.Add(time.Second)
					reports(team, now)
					for _, b := range team[1:] {
						if pkt, _, _ := b.march(now); pkt != nil && packet.NewReader(pkt.RawBytes()).Opcode() == packet.C_OPCODE_USE_ITEM {
							t.Fatalf("%s 用卷軸回村裡", b.charName)
						}
					}
				}
				if !heir.rallyBy.IsZero() || len(heir.band()) != len(team)-2 {
					t.Errorf("接手的人：要回村 %v，帶 %d 個人", !heir.rallyBy.IsZero(), len(heir.band()))
				}
			})
		}
	}
}

// 接手的人要馬上知道自己是隊長，也看得到有誰跟著；不能照舊隊長的狀況做決定，或看到交接之前的快照就以為只剩自己一個人。
func TestHeirTakesOverAtOnce(t *testing.T) {
	for name, tt := range map[string]struct {
		crowd, stale bool // 人多時看快照；stale 是交接之前畫的
		after        time.Duration
	}{
		"人少時":             {after: time.Second},
		"快照是新的":           {crowd: true, after: time.Second},
		"快照是舊的，還沒重新編隊":    {crowd: true, stale: true, after: time.Second},
		"快照是舊的，剛好重新編隊":    {crowd: true, stale: true, after: 3 * time.Second},
		"人少時，剛好重新編隊":      {after: 3 * time.Second},
		"快照是新的，剛好重新編隊的時候": {crowd: true, after: 3 * time.Second},
	} {
		t.Run(name, func(t *testing.T) {
			team, now := delvers(t, classElf, classDarkElf, classDragonKnight, classWizard)
			descend(team, now)
			captain, heir, c := team[0], team[3], team[0].crew
			team[1].at.x += 2 * squadSoon
			reports(team, now)
			for _, b := range team { // 大家都記得誰是隊長
				b.march(now)
			}
			if heir.captain != captain.charName {
				t.Fatalf("前提不對：跟著 %q", heir.captain)
			}
			draw := func() {
				for i := range boardFrom {
					who := fmt.Sprint("路人", i)
					c.members[who], c.posts[who] = &companion{TestClient: &TestClient{charName: who}, crew: c}, post{mapID: rally.mapID, at: rally.at, when: now}
				}
				bd := c.sketch(time.Now())
				bd.when = time.Now().Add(time.Hour) // 測試時不要重畫
				c.board.Store(bd)
			}
			if tt.crowd && tt.stale {
				draw()
			}
			captain.learnDeath(now)
			captain.mapID, captain.at, captain.hp = rally.mapID, rally.at, 400
			later := now.Add(tt.after)
			captain.nextEnlist = time.Time{}
			captain.march(later) // 他回到村裡，不算在出征了
			if captain.delving && !tt.stale {
				t.Fatal("前提不對：舊隊長還在出征")
			}
			reports(team, later)
			if tt.crowd && !tt.stale {
				draw()
			}
			if lone := team[1]; lone.squadHelp(squadSoon) > 0 || lone.deserted(later) {
				t.Errorf("離大家遠一點的人：幫手 %.1f，覺得被丟下 %v", lone.squadHelp(squadSoon), lone.deserted(later))
			}
			for _, b := range []*companion{heir, team[1], team[2], team[4]} {
				if pkt, _, _ := b.march(later); pkt != nil && packet.NewReader(pkt.RawBytes()).Opcode() == packet.C_OPCODE_USE_ITEM {
					t.Errorf("%s 用卷軸回村裡", b.charName)
				}
				if !b.delving || !b.rallyBy.IsZero() || b.deserted(later) {
					t.Errorf("%s：出征 %v，要回村 %v，覺得被丟下 %v", b.charName, b.delving, !b.rallyBy.IsZero(), b.deserted(later))
				}
			}
			if early := tt.stale && tt.after < enlistEvery; !early && (heir.captain != "" || len(heir.band()) != 3) {
				t.Errorf("接手的人跟著 %q，帶 %d 個人", heir.captain, len(heir.band()))
			}
		})
	}
}

// 血還有三成以上就邊退邊喝水，不要一低於一半就用卷軸：再走過來要好幾分鐘，用完又不一定有錢再買。高等的人倒下一次損失很大，照舊早點走。
func TestDelversLeaveLate(t *testing.T) {
	for name, tt := range map[string]struct {
		hp, bled int32
		level    byte
		surface  bool
		alone    bool
		want     bool
	}{
		"血剩四成五":       {hp: 180, level: 26},
		"血剩兩成五":       {hp: 100, level: 26, want: true},
		"三秒內會倒下":      {hp: 180, bled: 300, level: 26, want: true},
		"還撐得過三秒":      {hp: 180, bled: 290, level: 26},
		"不是在出征":       {hp: 180, level: 26, surface: true},
		"不是在出征，兩成五":   {hp: 100, level: 26, surface: true, want: true},
		"不是在出征，沒有隊友":  {hp: 180, level: 26, surface: true, alone: true},
		"出征，沒有隊友":     {hp: 180, level: 26, alone: true},
		"倒下一次損失很大的人":  {hp: 180, level: 50, want: true},
		"血還多，但是五隻怪圍著": {hp: 300, level: 50, want: true},
	} {
		t.Run(name, func(t *testing.T) {
			team, now := delvers(t, classElf, classDragonKnight, classDarkElf)
			descend(team, now)
			b := team[0]
			b.crew.cfg.goal, b.level, b.hp, b.delving = 60, tt.level, tt.hp, !tt.surface
			if tt.alone {
				for _, mate := range team[1:] {
					mate.at.x += 2 * squadSoon
				}
				reports(team, now)
			}
			strong := &data.NpcTemplate{NpcID: 1, Level: 60, HP: 9000, STR: 60, AtkSpeed: 800}
			for i := range int32(5) {
				b.actors[500+i] = actor{monster: true, foe: strong, at: b.at.step(byte(i)), hp: 100}
				b.foes[500+i] = foe{seen: now, mine: true}
			}
			if !b.losing(now) || b.doomed(now) {
				t.Fatalf("前提不對：打不贏 %v，馬上要倒下 %v", b.losing(now), b.doomed(now))
			}
			if tt.bled > 0 {
				b.gashes = []gash{{now, tt.bled}}
			}
			pkt, _, _ := b.flee(now)
			if left := pkt != nil && packet.NewReader(pkt.RawBytes()).Opcode() == packet.C_OPCODE_USE_ITEM; left != tt.want {
				t.Errorf("用卷軸離開：%v，應該是 %v", left, tt.want)
			}
		})
	}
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
		"沒有人會補血":   {classes: []int{classDarkElf, classDragonKnight, classDarkElf, classKnight}, want: true},
		"沒有人能走在前面": {classes: []int{classElf, classWizard, classIllusionist}, spoil: func(team []*companion) { team[0].class = classElf }},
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

// 在地下人太少、沒有卷軸又找不到路回村：隔一陣子再試，不要每次想事情都重算整條路、又說一次要回村。
func TestStrandedCaptainTriesAgainLater(t *testing.T) {
	team, now := delvers(t, classElf)
	descend(team, now)
	for _, b := range team {
		b.lose(902)
	}
	now = now.Add(2 * convoyWait)
	captain, tried := team[0], 0
	captain.passed = place{captain.mapID, captain.at}
	captain.noWay = map[place]time.Time{captain.base(): now.Add(time.Hour)}
	for end := now.Add(3 * delveAgain); now.Before(end); now = now.Add(time.Second) {
		reports(team, now)
		last := captain.nextRally
		if captain.regroup(now); captain.nextRally != last {
			tried++
		}
	}
	if tried != 3 || !captain.delving {
		t.Errorf("三分鐘裡試了 %d 次，還在出征：%v", tried, captain.delving)
	}
}

// 等級夠的人離開等級低的隊伍，去地下的基地集合：先去經驗最多的，再來是最空的；滿了的不去，練強了回到村裡才換。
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
	arrive("隊員", 18, 0, long)
	c.follow("隊員", "隊長", now)
	if got := arrive("隊長", 22, 0, long); !camps[got].deep() || !camps[got].takes(22) || len(c.squads) != 0 {
		t.Errorf("22 級的去了第 %d 個基地，還有 %d 個隊員跟著", got, len(c.squads))
	}
	if got := arrive("剛到", 22, 0, now); depth(got) != 0 {
		t.Error("剛決定住哪裡，不該又搬家")
	}
	best := slices.IndexFunc(camps, func(k camp) bool { return k.field.mapID == 309 })
	arrive("先來的", 32, best, now) // 別的地方比較空，還是先去經驗最多的
	c.lastCount = nil
	if got := arrive("最強", 32, 0, long); depth(got) != 309 {
		t.Errorf("32 級的去了第 %d 個基地", got)
	}
	for i := range camps[best].room {
		arrive(fmt.Sprintf("高手%d", i), 32, best, now)
	}
	c.lastCount = nil // 上面直接改了住處，重新統計
	spread := map[int]int{}
	for i := range 2 * (squadMost + 1) { // 分散到別的地方，但要先湊滿一隊再開下一個
		spread[arrive(fmt.Sprintf("晚到%d", i), 32, 0, long)]++
	}
	for i, n := range spread {
		if !camps[i].deep() || depth(i) == 309 || n != squadMost+1 {
			t.Errorf("三樓滿了，要一隊一隊分散到別的地方，卻是 %v", spread)
		}
	}

	// 在地下升級了，回到村裡才換到更難的地方；差不多難的不換
	easy := slices.IndexFunc(camps, camp.deep)
	c.lodgings = map[string]lodging{"升級": {easy, long}}
	c.members["升級"], c.posts["升級"] = &companion{}, post{mapID: 307, at: camps[easy].field.at, level: 26, hp: 100, when: now, delving: true}
	c.out("升級", now)
	c.lastCount = nil
	if got := c.settle("升級", now); got != easy {
		t.Errorf("還在地下就換到第 %d 個基地", got)
	}
	c.lastCount = nil
	c.posts["升級"] = post{mapID: rally.mapID, at: rally.at, level: 26, hp: 100, when: now}
	if got := c.settle("升級", now); camps[got].from < camps[easy].from+pitClimb {
		t.Errorf("回到村裡，應該換到更難的地方，卻是第 %d 個基地", got)
	}
	c.lodgings["升級"], c.lastCount = lodging{easy, long}, nil
	c.posts["升級"] = post{mapID: rally.mapID, at: rally.at, level: 21, hp: 100, when: now}
	c.out("升級", now)
	if got := c.settle("升級", now); got != easy {
		t.Errorf("還適合原本的地方，不用換到第 %d 個基地", got)
	}

	// 一直湊不齊的人先去別的地方練功，一陣子內不再排他來
	c.sorties = nil
	if got := arrive("湊不齊", 22, easy, long.Add(-time.Second)); depth(got) != 0 {
		t.Errorf("等了半小時都沒有出發，還留在第 %d 個基地", got)
	}
	now = now.Add(campStay)
	if got := arrive("湊不齊", 22, 0, long); depth(got) != 0 {
		t.Errorf("剛離開又被排回第 %d 個基地", got)
	}
}

// 還沒有人能走在前面時，最後一個位子留給能的人；隊伍已經到了地下，倒下回村的人跟別的隊伍走。
func TestDelveSeats(t *testing.T) {
	team, now := delvers(t, classIllusionist, classWizard, classElf)
	c, captain := team[0].crew, team[0].charName
	c.mu.Lock()
	if !c.seated(captain, post{class: classKnight}) || !c.seated(captain, post{class: classElf}) {
		t.Error("騎士走在前面，誰來都可以")
	}
	c.mu.Unlock()
	team[0].class = classElf
	team[0].report(now)
	c.mu.Lock()
	if c.seated(captain, post{class: classWizard}) || !c.seated(captain, post{class: classDarkElf}) {
		t.Error("還沒有人能走在前面，最後一個位子要留著")
	}
	if c.part(team[3].charName); !c.seated(captain, post{class: classWizard}) {
		t.Error("還有兩個位子，誰來都可以")
	}
	c.follow(team[3].charName, captain, now)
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
// 走散之後一個人用卷軸回到別的村莊時，不補給就趕回去，沒走幾步又會倒下，所以先在那裡買好。
func TestDelversRunNoErrandsUntilTheyReturn(t *testing.T) {
	team, now := delvers(t, classElf, classDragonKnight, classDarkElf)
	captain, mate := team[0], team[1]
	windwood := point{32640, 33203} // 去地下的路上會經過的村莊，離集合的村莊很遠
	captain.lose(901)               // 沒有水，一定會想去買
	for _, one := range []struct {
		why           string
		at            point
		delving, busy bool
		beside        bool // 隊友也在旁邊
	}{
		{"整隊經過村莊", windwood, true, false, true},
		{"一個人回到村莊", windwood, true, true, false},
		{"一個人在村莊外面，離商店不遠", point{32664, 33155}, true, false, false},
		{"沒有出征", windwood, false, true, true},
	} {
		captain.mapID, captain.at, captain.delving = 4, one.at, one.delving
		mate.mapID, mate.at = 4, one.at.step(2)
		if !one.beside {
			mate.at = point{33080, 33390}
		}
		reports(team, now)
		captain.nextShop, captain.nextHome, captain.nextGift = time.Time{}, time.Time{}, now.Add(time.Hour)
		captain.dropPlans()
		if _, _, busy := captain.errands(now); busy != one.busy {
			t.Errorf("%s，去辦事：%v", one.why, busy)
		}
	}
}

// 龍之谷和村莊在同一張地圖：在威頓湊齊了才走過去，到了只在谷裡打，落單的人用卷軸回村。
func TestDragonValleyExpedition(t *testing.T) {
	valley := slices.IndexFunc(camps, func(k camp) bool { return k.title == "龍之谷" })
	if valley < 0 || !camps[valley].takes(28) || camps[valley].takes(27) {
		t.Fatal("龍之谷收 28 級以上的")
	}
	home := camps[valley]
	if !home.covers(4, home.field.at) || home.covers(4, home.at) || home.covers(307, home.field.at) || camps[0].covers(4, camps[0].at) {
		t.Error("只有谷裡才算出征的地方，村莊與別的地圖都不算")
	}
	grow := func(team []*companion, now time.Time) {
		for _, b := range team {
			b.level = 28
		}
		reports(team, now)
	}
	few, now := delvers(t, classElf, classDragonKnight, classDarkElf)
	grow(few, now)
	if few[0].camp = valley; few[0].balanced(few[0].band()) {
		t.Error("四個人太少，打不過一群骷髏")
	}
	if few[0].mentor = true; !few[0].balanced(few[0].band()) {
		t.Error("有高手帶，四個人就能去")
	}
	team, now := delvers(t, classElf, classDragonKnight, classDarkElf, classKnight, classWizard, classKnight)
	grow(team, now)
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

// 海音西邊的野外：14～21 級的在銀騎士村湊齊一隊才走過去，練到 22 級就換地方。
func TestWildsWestOfHeine(t *testing.T) {
	wilds := slices.IndexFunc(camps, func(k camp) bool { return k.title == "海音西邊的野外" })
	if wilds < 0 || !camps[wilds].takes(14) || !camps[wilds].takes(21) || camps[wilds].takes(13) || camps[wilds].takes(22) {
		t.Fatal("收 14～21 級的")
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
	for _, level := range []byte{14, 17, 19, 21, 24, 28} {
		field := settle(fmt.Sprint(level, "級"), level)
		if i := slices.IndexFunc(camps, func(k camp) bool { return k.field.mapID == field && k.takes(level) }); field == 0 || i < 0 {
			t.Errorf("%d 級去了圖 %d，不適合他", level, field)
		}
	}
	if got := settle("14級", 21); got == 7 {
		t.Error("21 級還留在一樓，太強了")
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

// 去古魯丁地監四、五樓要走十幾分鐘，每人帶不到四十瓶水就到不了；去拉斯塔巴德地下洞穴二、三樓走得到，
// 但是帶三十瓶只能練八分鐘。先在村裡買夠再出發，有錢的一次多帶一點。
func TestLongDelveNeedsMoreWater(t *testing.T) {
	for field, need := range map[int16]int32{10: 40, 11: 40, 308: 30, 309: 40} {
		pit := slices.IndexFunc(camps, func(k camp) bool { return k.field.mapID == field })
		for water, want := range map[int32]bool{need - 1: false, need: true} {
			team, now := delvers(t, classElf, classDragonKnight, classDarkElf, classKnight)
			captain := team[0]
			for i, b := range team {
				b.level, b.camp, b.at = camps[pit].from, pit, point{camps[pit].at.x + int32(i), camps[pit].at.y}
				b.crew.lodgings[b.charName] = lodging{pit, now}
				b.lose(901)
				b.give(t, 901, healPotionID, water, fmt.Sprintf(" (%d)", water))
				if thirsty := b.potions() < b.thirstyBelow(); thirsty == want {
					t.Errorf("帶 %d 瓶，要不要先去買應該是 %v", water, !want)
				}
				if b.stockUpTo() != 120 {
					t.Errorf("有兩萬元，一次買到 %d 瓶", b.stockUpTo())
				}
			}
			reports(team, now)
			if captain.regroup(now); captain.delving != want {
				t.Errorf("去圖 %d，每人 %d 瓶水，出發應該是 %v", field, water, want)
			}
			if captain.delving = true; captain.thirstyBelow() >= need {
				t.Errorf("出發以後不要一少於 %d 瓶就想回村買", need)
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

// 傳送師一步就到的地監，隊長先進去時大家還在村裡排隊：等一陣子才算沒跟上。路上有人停下來打怪，隊長也要等。
func TestDelversWaitForEachOther(t *testing.T) {
	team, now := delvers(t, classElf, classDragonKnight, classDarkElf)
	captain, field := team[0], camps[team[0].camp].field
	if captain.regroup(now); !captain.delving {
		t.Fatal("湊齊了卻沒有出發")
	}
	follows := func(at time.Time) bool {
		reports(team, at)
		got, _ := captain.crew.enlist(team[1].charName, at)
		return got == captain.charName
	}
	captain.mapID, captain.at = field.mapID, field.at
	if !follows(now) {
		t.Error("隊長剛進去，隊員還要跟上去")
	}
	now = now.Add(convoyWait)
	if follows(now) {
		t.Error("等了這麼久還在村裡，應該去跟別的隊伍")
	}

	team, now = delvers(t, classElf, classDragonKnight, classDarkElf)
	captain = team[0]
	captain.regroup(now)
	for i, b := range team {
		b.mapID, b.at = 4, point{32640 + int32(i), 33203}
	}
	reports(team, now)
	captain.regroup(now)
	now = now.Add(convoyWait * 2) // 走了一陣子，大家都還在
	reports(team, now)
	captain.regroup(now)
	fighter := team[3]
	fighter.at.x = captain.at.x + squadLag + 5
	fighter.restUntil = now.Add(time.Minute)
	reports(team, now)
	if !captain.scattered() {
		t.Error("隊員停下來忙別的事，出征時隊長也要等")
	}
	if captain.delving = false; captain.scattered() {
		t.Error("平常不用等正在忙的人")
	}
	captain.delving = true
	fighter.at.x = captain.at.x + squadStray + 40
	reports(team, now)
	if _, _, waits := captain.regroup(now.Add(time.Second)); !waits {
		t.Error("有人落後太遠，隊長要先等")
	}
	if _, _, waits := captain.regroup(now.Add(convoyWait + time.Second)); waits {
		t.Error("等太久就不等了")
	}
}

// 湊不齊的隊伍併進同一個基地人比較多的隊伍；夠了或已經出發的不併。
func TestShortTeamsMerge(t *testing.T) {
	team, now := delvers(t, classElf, classDragonKnight, classDarkElf, classKnight)
	c, lead := team[0].crew, team[0].charName
	c.mu.Lock()
	c.part(team[4].charName)
	c.part(team[3].charName)
	c.follow(team[3].charName, team[4].charName, now) // 三個人一隊、兩個人一隊
	c.mu.Unlock()
	if got, _ := c.enlist(lead, now); got != "" {
		t.Errorf("人比較多的隊伍不用併，卻跟了 %q", got)
	}
	team[4].delving = true
	reports(team, now)
	if got, _ := c.enlist(team[4].charName, now); got != "" {
		t.Errorf("已經出發的隊伍不併，卻跟了 %q", got)
	}
	team[4].delving = false
	reports(team, now)
	c.lastCount = nil
	if got, changed := c.enlist(team[4].charName, now); got != lead || !changed {
		t.Fatalf("湊不齊的應該併過去，卻跟了 %q", got)
	}
	if got, _ := c.enlist(team[3].charName, now); got != lead {
		t.Errorf("原本的隊員也要跟過去，卻跟了 %q", got)
	}
	if len(c.bands[lead]) != 4 {
		t.Errorf("併好應該帶 4 個人，卻是 %d 個", len(c.bands[lead]))
	}
}

// 兩隊都湊齊了，各自出發，不要把其中一隊拆掉。
func TestFullTeamsStayApart(t *testing.T) {
	team, now := delvers(t, classElf, classDragonKnight, classDarkElf, classKnight, classElf, classDragonKnight, classDarkElf)
	c := team[0].crew
	c.mu.Lock()
	for _, b := range team[4:] {
		c.part(b.charName)
	}
	for _, b := range team[5:] {
		c.follow(b.charName, team[4].charName, now)
	}
	c.mu.Unlock()
	for _, captain := range []int{0, 4} {
		if got, _ := c.enlist(team[captain].charName, now); got != "" {
			t.Errorf("員%d 的隊伍已經湊齊了，卻併到 %q", captain, got)
		}
	}
}

// 東西都備齊的隊伍要有時間從遠處走回村裡集合；錢不夠的照舊，先打怪存錢。
func TestReadyTeamsGatherWithoutDelay(t *testing.T) {
	for name, tt := range map[string]struct {
		change func(team []*companion)
		want   time.Duration
	}{
		"都備齊":   {func([]*companion) {}, delveCall},
		"隊員付不起": {func(team []*companion) { team[2].lose(903); team[2].give(t, 903, adenaID, 5, "") }, rallyFor},
		"隊長付不起": {func(team []*companion) { team[0].lose(903); team[0].give(t, 903, adenaID, 5, "") }, rallyFor},
		"沒水也沒錢買": {func(team []*companion) {
			for _, b := range team {
				b.lose(901)
				b.lose(903)
				b.give(t, 903, adenaID, delveFare, "")
			}
		}, rallyFor},
	} {
		t.Run(name, func(t *testing.T) {
			team, now := delvers(t, classElf, classElf, classKnight)
			tt.change(team)
			for _, b := range team {
				b.at.x -= 100
				b.takeStock()
			}
			reports(team, now)
			captain := team[0]
			captain.regroup(now)
			if got := captain.rallyBy.Sub(now); got != tt.want {
				t.Errorf("集合時間 %v，應該是 %v", got, tt.want)
			}
		})
	}
}

// 隊長在路上或地下升級，不能丟下整隊改去別的基地；回到村裡才換。
func TestTeamKeepsItsCampWhileOut(t *testing.T) {
	const cave = 28 // 騎士洞穴一樓，有等級上限
	delvers := func(t *testing.T) ([]*companion, time.Time) {
		team, now := delvers(t, classElf, classElf, classKnight)
		for _, b := range team {
			b.camp, b.level = cave, camps[cave].to
			b.crew.lodgings[b.charName] = lodging{cave, now}
		}
		return team, now
	}
	for name, change := range map[string]func(b *companion){
		"等級太高": func(b *companion) { b.level = camps[b.camp].to + 1 },
		"錢用完了": func(b *companion) { b.lose(903) },
	} {
		t.Run(name, func(t *testing.T) {
			team, now := delvers(t)
			captain := team[0]
			change(captain)
			captain.takeStock()
			captain.delving = true
			reports(team, now)
			if got := captain.crew.settle(captain.charName, now); got != cave {
				t.Errorf("出征到一半改去第 %d 個基地", got)
			}
			if n := len(captain.band()); n != 3 {
				t.Errorf("只剩 %d 個隊員", n)
			}
		})
	}
	team, now := delvers(t)
	captain := team[0]
	captain.level++
	reports(team, now)
	if got := captain.crew.settle(captain.charName, now); got == cave {
		t.Error("在村裡就該換基地")
	}
}

// 滿了卻沒有人能走在前面的隊伍永遠出發不了：一個人讓出位子，換能的人進來。沒有補師也能出發。
func TestFullTeamsMakeRoomForMissingRoles(t *testing.T) {
	for name, tt := range map[string]struct {
		captain int
		crew    []int
		leaves  bool // 該有一個人讓位
		wants   int  // 讓位之後收這種人
		refuses int  // 不收這種人
	}{
		"沒人走前面":   {classIllusionist, []int{classElf, classIllusionist, classIllusionist, classIllusionist}, true, classDarkElf, classIllusionist},
		"沒人補血":    {classKnight, []int{classKnight, classDarkElf, classIllusionist, classIllusionist}, false, 0, 0},
		"還沒滿":     {classIllusionist, []int{classElf, classIllusionist, classIllusionist}, false, 0, 0},
		"黑暗妖精走前面": {classIllusionist, []int{classElf, classDarkElf, classIllusionist, classIllusionist}, false, 0, 0},
	} {
		t.Run(name, func(t *testing.T) {
			team, now := delvers(t, tt.crew...)
			team[0].class = tt.captain
			reports(team, now)
			c, captain := team[0].crew, team[0].charName
			var gone []string
			c.mu.Lock()
			for _, b := range team[1:] {
				if c.surplus(b.charName, captain) {
					gone = append(gone, b.charName)
				}
			}
			c.mu.Unlock()
			if !tt.leaves {
				if len(gone) > 0 {
					t.Errorf("人都齊了，%v 不該離開", gone)
				}
				return
			}
			if len(gone) != 1 {
				t.Fatalf("該有一個人讓位，卻是 %v", gone)
			}
			c.release(gone[0])
			c.mu.Lock()
			defer c.mu.Unlock()
			if !c.seated(captain, post{class: tt.wants}) || c.seated(captain, post{class: tt.refuses}) {
				t.Error("空出來的位子要留給缺的人")
			}
		})
	}
}

// 付不起傳送費的人會讓整隊走不了：不收，已經在隊裡的去別的地方練功存錢。
func TestPennilessLeaveTheDelve(t *testing.T) {
	team, now := delvers(t, classElf, classElf, classKnight)
	c, captain, poor := team[0].crew, team[0], team[2]
	poor.lose(903)
	poor.give(t, 903, adenaID, delveFare-1, "")
	for _, b := range team {
		b.takeStock()
	}
	reports(team, now)
	if got := c.settle(poor.charName, now); camps[got].deep() {
		t.Errorf("付不起的人還要去第 %d 個基地", got)
	}
	if got := c.settle(captain.charName, now); got != captain.camp {
		t.Errorf("付得起的隊長改去第 %d 個基地", got)
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, follows := c.squads[poor.charName]; follows || c.seated(captain.charName, c.posts[poor.charName]) {
		t.Error("付不起的人不該留在隊裡")
	}
}
