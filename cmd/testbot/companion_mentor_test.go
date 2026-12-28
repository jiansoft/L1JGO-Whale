package main

import (
	"fmt"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

// tutoring 是一個帶隊的騎士和一個有血盟的妖精，都在銀騎士村外。
func tutoring(t *testing.T) (mentor, pupil *companion) {
	t.Helper()
	mentor, pupil = squadOf(t)
	mentor.mentor, mentor.level, mentor.hp, mentor.maxHP = true, 50, eliteLife, eliteLife
	pupil.level, mentor.crew.cfg.goal = mentorFrom, 45
	mentor.crew.lodgings = map[string]lodging{mentor.charName: {camp: 0}}
	pupil.give(t, 905, adenaID, movingGold, " (500)") // 搭傳送的錢
	mentor.crew.mentors = map[string]bool{mentor.charName: true}
	mentor.crew.clans = map[string]string{pupil.charName: "蒼狼聯盟"}
	return mentor, pupil
}

func TestMentorConfig(t *testing.T) {
	cfg := companionConfig{owner: "主人", password: "x", bots: 3, prefix: "buddy", mentors: 2, mentorPrefix: "knight"}
	if err := cfg.validate(true); err != nil {
		t.Fatal(err)
	}
	var got string
	for i := range cfg.total() {
		got += fmt.Sprintf("%s:%d:%v ", cfg.account(i), cfg.class(i), cfg.isMentor(i))
	}
	if want := "buddy01:1:false buddy02:3:false buddy03:2:false knight01:1:true knight02:3:true "; got != want {
		t.Errorf("帳號與職業是 %s，應該是 %s", got, want)
	}
	cfg.skip = 1 // 第一個已經由別的程式開著
	var turns []int
	for k := range cfg.total() - cfg.skip {
		turns = append(turns, cfg.turn(k))
	}
	if want := []int{3, 4, 1, 2}; !slices.Equal(turns, want) {
		t.Errorf("上線的順序是 %v，應該是帶隊的先，再來是其他人：%v", turns, want)
	}
	for _, change := range []func(*companionConfig){
		func(c *companionConfig) { c.mentors = -1 },
		func(c *companionConfig) { c.mentors = mostMentors + 1 },
		func(c *companionConfig) { c.mentorPrefix = "" },
		func(c *companionConfig) { c.mentorPrefix = c.prefix }, // 同一個帳號會登入兩次
	} {
		bad := cfg
		change(&bad)
		if bad.validate(true) == nil {
			t.Errorf("%+v 應該不能用", bad)
		}
	}
}

func TestPupilFollowsMentorOfAnyLevel(t *testing.T) {
	mentor, pupil := tutoring(t)
	now := time.Now()
	mentor.report(now)
	pupil.report(now)
	mentor.march(now)
	pupil.march(now)
	if pupil.captain != mentor.charName || mentor.captain != "" || !pupil.guided {
		t.Fatalf("差很多級也要跟著帶隊的人，隊長卻是 %q", pupil.captain)
	}
	if line := mentor.crew.mentorReport(); line != "◎ 帶隊 1／1 人，帶著 1 個人練功" {
		t.Error(line)
	}
}

func TestMentorOnlyTeachesStrongEnoughClanMembers(t *testing.T) {
	for _, c := range []struct {
		name  string
		level byte
		clan  string
		want  bool
	}{
		{"可以帶", mentorFrom, "蒼狼聯盟", true},
		{"還沒有血盟，先去找血盟", mentorFrom, "", false},
		{"等級太低，分不到多少經驗", mentorFrom - 1, "蒼狼聯盟", false},
	} {
		mentor, pupil := tutoring(t)
		now := time.Now()
		pupil.level, mentor.crew.clans[pupil.charName] = c.level, c.clan
		mentor.report(now)
		pupil.report(now)
		pupil.march(now)
		if got := pupil.captain == mentor.charName; got != c.want {
			t.Errorf("%s：跟著帶隊的人是 %v", c.name, got)
		}
	}
	if line := (&crew{}).mentorReport(); line != "" {
		t.Errorf("沒有人帶隊時不用印「%s」", line)
	}
}

func TestPupilLeavesOldCaptainForMentor(t *testing.T) {
	mentor, pupil := tutoring(t)
	c, now := mentor.crew, time.Now()
	c.members["舊隊長"] = pupil
	mentor.report(now)
	pupil.report(now)
	c.posts["舊隊長"] = c.posts[pupil.charName]
	c.follow(pupil.charName, "舊隊長", now)
	if captain, changed := c.enlist(pupil.charName, now); captain != mentor.charName || !changed {
		t.Errorf("有人可以帶時應該換過去，隊長卻是 %q", captain)
	}
	if captain, changed := c.enlist(pupil.charName, now); captain != mentor.charName || changed {
		t.Errorf("已經有人帶了不用換，隊長卻是 %q（換了 %v）", captain, changed)
	}
}

func TestMentorTakesOnlyFullParty(t *testing.T) {
	mentor, pupil := tutoring(t)
	c, now := mentor.crew, time.Now()
	mentor.report(now)
	pupil.report(now)
	joined := 0
	for i := range mentorMost + 2 {
		name := fmt.Sprint("隊員", i)
		c.members[name], c.posts[name], c.clans[name] = pupil, c.posts[pupil.charName], "蒼狼聯盟"
		if captain, _ := c.enlist(name, now); captain == mentor.charName {
			joined++
		}
	}
	if joined != mentorMost {
		t.Errorf("帶了 %d 個人，一隊最多再收 %d 個", joined, mentorMost)
	}
}

func TestPupilWaitsUntilMentorIsAttacked(t *testing.T) {
	mentor, pupil := tutoring(t)
	now := time.Now()
	near := point{mentor.at.x - 1, mentor.at.y}
	mentor.wild(t, mobID, wolfID, near)
	pupil.wild(t, mobID, wolfID, near)
	mentor.engage(mobID, false)
	mentor.report(now)
	pupil.report(now)
	pupil.march(now)
	if id, _ := pupil.captainFoe(now); id != 0 {
		t.Error("怪物還沒盯著帶隊的人，先動手會被打")
	}
	p := mentor.crew.posts[mentor.charName]
	p.hunted = true
	mentor.crew.posts[mentor.charName] = p
	if id, _ := pupil.captainFoe(now); id != mobID {
		t.Error("怪物盯著帶隊的人了，應該幫忙打")
	}
}

func TestMentorKeepsOutOfSharing(t *testing.T) {
	mentor, pupil := tutoring(t)
	now := time.Now()
	mentor.give(t, 903, healPotionID, 60, " (60)")
	mentor.give(t, 904, adenaID, 200000, " (200000)")
	mentor.report(now)
	pupil.report(now)
	pupil.march(now)
	if mentor.donate(now) != nil {
		t.Error("帶隊的人只幫忙打怪，不分東西給別人")
	}
	if _, _, ok := mentor.sponsor(now); ok {
		t.Error("帶隊的人不出錢買魔法袋")
	}
	if mentor.pooling(nil) {
		t.Error("帶隊的人的錢不能算進大家湊的錢")
	}
	mentor.class, mentor.clan = classRoyal, ""
	if mentor.founding() || mentor.nextVisit(now).to != "" {
		t.Error("帶隊的人不用創盟，也不用找血盟")
	}
	mentor.joinClan("神之騎士團")
	if mentor.crew.clans[mentor.charName] != "" {
		t.Error("帶隊的人的血盟不能算進名冊")
	}
}

// away 讓帶隊的人離村莊 gap 格，隊員在村裡。
func away(t *testing.T, gap int32) (mentor, pupil *companion, now time.Time) {
	t.Helper()
	mentor, pupil = tutoring(t)
	now = time.Now()
	mentor.at, pupil.at = point{rally.at.x + gap, rally.at.y}, rally.at
	mentor.report(now)
	pupil.report(now)
	pupil.march(now)
	pupil.report(now)
	mentor.march(now)
	if pupil.captain != mentor.charName {
		t.Fatalf("隊員應該跟著帶隊的人，隊長卻是 %q", pupil.captain)
	}
	return mentor, pupil, now
}

func TestMentorsSpreadOverGoodGrounds(t *testing.T) {
	mentor, _ := tutoring(t)
	c, now := mentor.crew, time.Now()
	mentor.report(now)
	total := 0
	for _, k := range camps {
		total += k.tutors
	}
	c.lodgings, c.mentors = nil, map[string]bool{}
	went := make([]int, len(camps))
	for i := range total {
		name := fmt.Sprint("高手", i)
		c.members[name], c.posts[name], c.mentors[name] = mentor, c.posts[mentor.charName], true
		home := c.settle(name, now)
		went[home]++
		if c.settle(name, now.Add(delveTry/2)) != home {
			t.Error("決定了就不要再搬，隊員才找得到他")
		}
	}
	for i, k := range camps {
		if went[i] != k.tutors {
			t.Errorf("第 %d 個基地去了 %d 個人帶隊，適合 %d 個：%v", i, went[i], k.tutors, went)
		}
	}
	for name := range c.mentors {
		if home := c.settle(name, now.Add(delveTry*2)); camps[home].deep() || camps[home].tutors == 0 {
			t.Errorf("一直湊不到人去地下，應該改去別的地方帶，不是第 %d 個基地", home)
		}
	}
}

// 帶隊去地下三樓：只收夠強的人，在村裡湊齊了才走；出發以後不回村接人，隊員落後一張地圖也不離隊。
func TestMentorLeadsTeamUnderground(t *testing.T) {
	team, now := delvers(t, classElf, classWizard, classDarkElf)
	mentor, c := team[0], team[0].crew
	third := slices.IndexFunc(camps, func(k camp) bool { return k.field.mapID == 309 })
	if third < 0 {
		t.Fatal("沒有要帶隊去的地下基地")
	}
	mentor.mentor, mentor.level, mentor.hp, mentor.maxHP = true, 50, eliteLife, eliteLife
	c.mentors, c.clans, c.squads, c.bands = map[string]bool{mentor.charName: true}, map[string]string{}, nil, nil
	c.lodgings = map[string]lodging{mentor.charName: {third, now}}
	for _, b := range team[1:] {
		b.level, c.clans[b.charName] = 31, "蒼狼聯盟"
	}
	c.idled = map[string]time.Time{}
	team[3].level = 24
	for _, b := range team {
		b.camp = third
		b.holdsOnly(t, 901, healPotionID, camps[third].water)
	}
	reports(team, now)
	for _, b := range team[1:] {
		if captain, _ := c.enlist(b.charName, now); (captain == mentor.charName) != (b.level >= 30) {
			t.Errorf("%d 級的隊長是 %q", b.level, captain)
		}
	}
	if pkt, _, ok := mentor.seekPupils(now); !ok || pkt != nil && mentor.trip.why != "" {
		t.Error("人還沒湊齊，應該在村裡等，不要去搶附近的怪物")
	}
	team[3].level = 31
	reports(team, now)
	c.enlist(team[3].charName, now)
	if mentor.regroup(now); !mentor.delving {
		t.Fatal("四個人都準備好了，應該出發")
	}
	if _, _, ok := mentor.seekPupils(now.Add(time.Hour)); ok {
		t.Error("已經出發了，不要回村接人")
	}
	mentor.at = camps[8].at // 先傳送到風木，隊員還沒跟過來
	mentor.report(now)
	if _, _, ok := mentor.commute(now); ok {
		t.Error("在等隊員傳送過來，不要又趕回基地")
	}
	mentor.give(t, 950, adenaID, 1_000_000, " (1000000)")
	trip, ok := mentor.tripTo(camps[third].field, squadBand, whyHunt, now)
	if !ok || len(trip.legs) == 0 {
		t.Fatal("前提是從風木走得到")
	}
	mentor.noWay = map[place]time.Time{{4, trip.legs[0].at}: now.Add(time.Hour)} // 入口暫時擠不過去
	trip, _ = mentor.tripTo(camps[third].field, squadBand, whyHunt, now)
	total := int32(0)
	for _, g := range trip.legs {
		total += g.price
	}
	if total > delveFare {
		t.Errorf("繞別的路傳送要花 %d 元，隊員付不起", total)
	}
	mentor.noWay = nil
	pupil := team[1]
	if pupil.march(now); pupil.trip.why != whySquad || !pupil.delving {
		t.Errorf("隊長帶大家去地下了，應該跟上去，不是在村裡等他來接：%q", pupil.trip.why)
	}
	mentor.mapID, mentor.at = 307, point{32761, 32822}
	mentor.report(now)
	late := now.Add(pupilTravel + time.Minute)
	reports(team, late)
	if captain, _ := c.enlist(team[1].charName, late); captain != mentor.charName {
		t.Errorf("還在路上就離隊了，隊長變成 %q", captain)
	}
}

func TestMentorPicksSuitablePupils(t *testing.T) {
	mentor, pupil := tutoring(t)
	c, now := mentor.crew, time.Now()
	mentor.report(now)
	c.members["歐瑞高手"], c.posts["歐瑞高手"], c.mentors["歐瑞高手"] = mentor, c.posts[mentor.charName], true
	c.lodgings = map[string]lodging{mentor.charName: {4, now}, "歐瑞高手": {3, now}}
	if got, _ := c.enlist(pupil.charName, now); got != "" {
		t.Errorf("高手都還沒到自己的基地，不要跟著 %q 空等", got)
	}
	for who, home := range c.lodgings {
		p := c.posts[who]
		p.at = camps[home.camp].at
		c.posts[who] = p
	}
	for level, want := range map[byte]string{20: mentor.charName, 30: mentor.charName} {
		pupil.level = level
		pupil.report(now)
		if level == 30 {
			want = "歐瑞高手" // 都適合時先補滿快滿的
			c.members["學生"], c.posts["學生"] = pupil, c.posts[pupil.charName]
			c.follow("學生", "歐瑞高手", now)
		}
		if got, _ := c.enlist(pupil.charName, now); got != want {
			t.Errorf("%d 級跟了 %q，應該跟 %q", level, got, want)
		}
		c.part(pupil.charName)
		c.part("學生")
	}
	delete(c.posts, "學生")
	pupil.bag = nil
	pupil.report(now)
	if got, _ := c.enlist(pupil.charName, now); got != "" {
		t.Error("沒有錢搭傳送時先自己存錢")
	}
}

func TestCaptainLeavesBandForMentor(t *testing.T) {
	mentor, pupil := tutoring(t)
	c, now := mentor.crew, time.Now()
	mentor.report(now)
	pupil.report(now)
	c.members["舊隊員"], c.posts["舊隊員"] = pupil, c.posts[pupil.charName]
	c.follow("舊隊員", pupil.charName, now)
	if got, _ := c.enlist(pupil.charName, now); got != mentor.charName || len(c.bands[pupil.charName]) != 0 {
		t.Errorf("隊長也可以讓人帶，原本的隊員各自去找隊伍：跟著 %q，還帶著 %v", got, c.bands[pupil.charName])
	}
}

func TestPupilWaitsInTown(t *testing.T) {
	mentor, pupil, now := away(t, squadStray+50)
	if _, _, ok := pupil.march(now); !ok || pupil.at != rally.at || pupil.trip.why != "" {
		t.Errorf("帶隊的人不在旁邊，應該在村裡等，卻要%s", pupil.trip.why)
	}
	pupil.at = point{rally.at.x, rally.at.y - 45}
	before := pupil.at.distance(rally.at)
	if _, _, ok := pupil.march(now); !ok || pupil.at.distance(rally.at) >= before {
		t.Error("走散了要先回村裡，不要一個人去找帶隊的人")
	}
	mentor.at = point{pupil.at.x + 6, pupil.at.y}
	mentor.report(now)
	before = pupil.at.distance(mentor.at)
	if _, _, ok := pupil.march(now); !ok || pupil.at.distance(mentor.at) >= before {
		t.Error("帶隊的人來了就跟上去")
	}
}

func TestMentorReturnsForPupils(t *testing.T) {
	mentor, _, now := away(t, squadStray+50)
	c := mentor.crew
	before := mentor.at.distance(rally.at)
	if _, _, ok := mentor.seekPupils(now); !ok || mentor.trip.why != whyFetch || mentor.at.distance(rally.at) >= before {
		t.Fatalf("有人在村裡等，應該回去接：%+v", mentor.trip)
	}
	mentor.trip, mentor.nextFetch = journey{}, time.Time{}
	for i := range mentorFew {
		name := fmt.Sprint("隊員", i)
		p := c.posts["隊員"]
		p.at = mentor.at
		c.members[name], c.posts[name] = mentor, p
		c.follow(name, mentor.charName, now)
	}
	if _, _, ok := mentor.seekPupils(now); ok {
		t.Error("身邊人夠了，剛接過就先去練功")
	}
	mentor.fetched = now.Add(-2 * mentorRound)
	if _, _, ok := mentor.seekPupils(now.Add(fetchEvery + time.Second)); !ok {
		t.Error("等太久了，還是要回去接")
	}
	mentor.mentor = false
	if _, _, ok := mentor.seekPupils(now.Add(time.Minute)); ok {
		t.Error("一般的隊長不用回去接人")
	}
}

func TestPupilGivesUpWhenOutOfReach(t *testing.T) {
	mentor, pupil, now := away(t, squadStray+50)
	c := mentor.crew
	c.lodgings[mentor.charName] = lodging{3, now} // 很遠的基地
	mentor.at = camps[3].at
	mentor.report(now)
	if got, _ := c.enlist(pupil.charName, now); got != mentor.charName {
		t.Error("還在路上")
	}
	later := now.Add(pupilTravel + time.Second)
	mentor.report(later)
	pupil.report(later)
	if got, changed := c.enlist(pupil.charName, later); got != "" || !changed {
		t.Errorf("一直到不了就不要勉強，卻還跟著 %q", got)
	}
}

func TestPupilLeavesMentorWhoIsAway(t *testing.T) {
	mentor, pupil, now := away(t, squadStray+50)
	c := mentor.crew
	if got, _ := c.enlist(pupil.charName, now); got != mentor.charName {
		t.Fatal("他就在基地附近，等他來接")
	}
	mentor.at = point{rally.at.x, rally.at.y - squadReach - 50}
	mentor.report(now)
	if got, changed := c.enlist(pupil.charName, now); got != "" || !changed {
		t.Errorf("他離基地太遠，不要空等，卻還跟著 %q", got)
	}
}

func TestMentorHurriesBackAlone(t *testing.T) {
	mentor, pupil, now := away(t, squadStray+50)
	mentor.at.x = rally.at.x + squadReach + 50
	mentor.report(now)
	mentor.wild(t, mobID, zombieID, point{mentor.at.x + 3, mentor.at.y})
	from := mentor.at
	mentor.roam(now)
	if mentor.trip.why != whyFetch || mentor.target != 0 || mentor.at == from {
		t.Errorf("一個人在遠處，應該直接趕回去，不要停下來打怪：%+v 目標 %d", mentor.trip, mentor.target)
	}
	mentor.hp = mentor.maxHP / 3
	if _, _, ok := mentor.commute(now); ok {
		t.Error("血不夠時先顧自己")
	}
	mentor.hp, pupil.at = mentor.maxHP, mentor.at
	pupil.report(now)
	pupil.march(now)
	pupil.report(now)
	if _, _, ok := mentor.commute(now); ok {
		t.Error("身邊有隊員，不要丟下他們")
	}
}

func TestMentorTakesScrollToNearestTown(t *testing.T) {
	mentor, _, now := away(t, squadStray+50)
	mentor.at.x = rally.at.x + squadReach + 50
	mentor.crew.lodgings[mentor.charName] = lodging{3, now} // 人在銀騎士村附近，基地在歐瑞
	mentor.report(now)
	mentor.give(t, 960, homeScrollID, 1, "")
	if pkt := mentor.townward(now); pkt == nil {
		t.Error("離城鎮很遠，用卷軸回去搭傳送比較快")
	}
	mentor.nextHome, mentor.at = time.Time{}, rally.at
	if pkt := mentor.townward(now); pkt != nil {
		t.Error("已經在城鎮了，不要浪費卷軸")
	}
}

func TestMentorKeepsOwnNotes(t *testing.T) {
	mentor, pupil := tutoring(t)
	c, now := mentor.crew, time.Now()
	for _, b := range []*companion{mentor, pupil} {
		b.trip = journey{why: whyHunt}
		b.noteHarvest(now)
		b.exp += 100
	}
	pupil.guided = true
	mentor.noteHarvest(now.Add(time.Second))
	pupil.noteHarvest(now.Add(time.Second))
	if len(c.feats) != 1 || len(c.harvests) != 0 {
		t.Fatalf("帶隊時練得快，不能算進大家的紀錄：帶隊 %v、大家 %v", c.feats, c.harvests)
	}
	path := filepath.Join(t.TempDir(), "notes.json")
	c.cfg.mentors = 1
	c.jot(path)()
	again := &crew{cfg: c.cfg}
	if err := again.recallAll(path); err != nil {
		t.Fatal(err)
	}
	if len(again.feats) != 1 || len(again.harvests) != 0 {
		t.Errorf("讀回來的紀錄不對：帶隊 %v、大家 %v", again.feats, again.harvests)
	}
	alone := &crew{}
	if err := alone.recallAll(path); err != nil || len(alone.feats) != 0 {
		t.Errorf("沒有人帶隊時不用讀：%v %v", err, alone.feats)
	}
}

func TestMentorKeepsPupilsAwayFromBlasts(t *testing.T) {
	const doppelBoss = 45546 // 變形怪首領：火風暴打得到周圍每個人
	mentor, pupil := tutoring(t)
	now := time.Now()
	mentor.mr, mentor.level = 180, 50
	mentor.wild(t, mobID, doppelBoss, point{mentor.at.x + 10, mentor.at.y})
	mentor.report(now)
	if len(mentor.menaces(now)) != 0 {
		t.Fatal("自己一個人不怕牠")
	}
	pupil.report(now)
	pupil.march(now)
	pupil.report(now)
	mentor.report(now)
	threats := mentor.menaces(now)
	if len(threats) != 1 || threats[0].room != bossRoom {
		t.Errorf("隊員一次就會倒下，帶著他們時要讓開：%+v", threats)
	}
	if id, ok := mentor.prey(now); ok {
		t.Errorf("帶著隊員不該去打 %d", id)
	}
}

func TestMentorDoesNotRallyForStragglers(t *testing.T) {
	mentor, _, now := away(t, squadStray+50)
	if mentor.regroup(now); !mentor.nextRally.IsZero() {
		t.Error("帶隊的人另外決定什麼時候回去，不用整隊集合")
	}
	mentor.mentor, mentor.crew.cfg.goal = false, 60
	if mentor.regroup(now); mentor.nextRally.IsZero() {
		t.Error("一般的隊伍大半走散時要回村集合")
	}
}
