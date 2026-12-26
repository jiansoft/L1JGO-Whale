package main

import (
	"fmt"
	"testing"
	"time"
)

// tutoring 是一個帶隊的騎士和一個有血盟的妖精，都在銀騎士村外。
func tutoring(t *testing.T) (mentor, pupil *companion) {
	t.Helper()
	mentor, pupil = squadOf(t)
	mentor.mentor, mentor.level, mentor.hp, mentor.maxHP = true, 50, eliteLife, eliteLife
	pupil.level = mentorFrom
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

func TestMentorGoesWherePupilsWait(t *testing.T) {
	mentor, pupil := tutoring(t)
	c, now := mentor.crew, time.Now()
	mentor.report(now)
	pupil.report(now)
	c.lodgings = map[string]lodging{pupil.charName: {5, now}, mentor.charName: {0, now.Add(-2 * mentorStay)}}
	if got := c.settle(mentor.charName, now); got != 5 {
		t.Errorf("去了第 %d 個基地，等著人帶的在第 5 個", got)
	}
	c.follow(pupil.charName, mentor.charName, now)
	c.lodgings[pupil.charName] = lodging{4, now}
	mentor.at = camps[5].at
	mentor.report(now)
	if got := c.settle(mentor.charName, now.Add(2*mentorStay)); got != 5 {
		t.Errorf("還有人跟著，不應該搬去第 %d 個基地", got)
	}
}

func TestMentorRallyPointStaysClose(t *testing.T) {
	mentor, pupil := tutoring(t)
	c, now := mentor.crew, time.Now()
	mentor.at = camps[4].at
	pupil.at = mentor.at
	mentor.report(now)
	pupil.report(now)
	c.follow(pupil.charName, mentor.charName, now)
	c.lodgings = map[string]lodging{mentor.charName: {0, now}, pupil.charName: {0, now}}
	if got := c.settle(mentor.charName, now); got != 4 {
		t.Errorf("帶著人在第 4 個基地旁邊，集合地點卻在第 %d 個", got)
	}
	for range 2 { // 16 級平常不能待在這裡
		if got := c.settle(pupil.charName, now); got != 4 || !c.mentored(pupil.charName) {
			t.Errorf("有人帶時等級不合也要留下，卻去了第 %d 個（還跟著 %v）", got, c.mentored(pupil.charName))
		}
	}
}

func TestMentorDoesNotRallyForStragglers(t *testing.T) {
	mentor, pupil := tutoring(t)
	c, now := mentor.crew, time.Now()
	mentor.at = point{33300, 33391}
	pupil.at = point{mentor.at.x + 1, mentor.at.y}
	mentor.report(now)
	pupil.report(now)
	for _, name := range []string{pupil.charName, "走散一", "走散二", "走散三"} {
		p := c.posts[pupil.charName]
		if name != pupil.charName {
			p.at = point{33100, 33391}
			c.members[name] = pupil
		}
		c.posts[name] = p
		c.follow(name, mentor.charName, now)
	}
	if mentor.regroup(now); !mentor.nextRally.IsZero() {
		t.Error("身邊還有人，不用為了走散的人整隊回村")
	}
	mentor.mentor, c.cfg.goal = false, 60
	if mentor.regroup(now); mentor.nextRally.IsZero() {
		t.Error("一般的隊伍大半走散時要回村集合")
	}
}

func TestMentorStaysNearbyUntilPupilsShowUp(t *testing.T) {
	mentor, pupil := tutoring(t)
	c, now := mentor.crew, time.Now()
	mentor.at = camps[3].at
	mentor.report(now)
	if got := c.settle(mentor.charName, now); got != 3 {
		t.Errorf("還沒有人等著，應該留在附近的第 3 個基地，卻去了第 %d 個", got)
	}
	pupil.report(now)
	c.lodgings[pupil.charName] = lodging{4, now}
	if got := c.settle(mentor.charName, now); got != 4 {
		t.Errorf("有人在第 4 個基地等著，應該馬上過去，卻去了第 %d 個", got)
	}
}

func TestMentorIsNotFooledByOthersPace(t *testing.T) {
	mentor, pupil := tutoring(t)
	now := time.Now()
	for _, b := range []*companion{mentor, pupil} {
		b.trip = journey{why: whyHunt}
		b.noteHarvest(now)
		b.exp += 100
	}
	pupil.guided = true
	mentor.noteHarvest(now.Add(time.Second))
	pupil.noteHarvest(now.Add(time.Second))
	if len(mentor.feats) != 1 || len(mentor.crew.harvests) != 0 {
		t.Errorf("帶隊時練得快，不能算進大家的紀錄：自己 %v、大家 %v", mentor.feats, mentor.crew.harvests)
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
