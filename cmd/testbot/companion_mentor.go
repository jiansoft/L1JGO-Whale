package main

import (
	"errors"
	"fmt"
	"time"

	"github.com/l1jgo/server/internal/world"
)

// ============================================================
// 帶隊：很強的一群機器人（例如神之騎士團）各帶一隊其他血盟的人，去打他們自己打不贏的怪物。
// 同一隊的經驗照等級平方分，多帶一個人，別人幾乎不會少拿，所以盡量帶滿。
// 帶隊的人不分錢和東西給別人，也不收別人的，只幫忙打怪。
// ============================================================

const (
	mostMentors = 100
	mentorFrom  = 16                     // 幾級以上才帶：經驗照等級平方分，更低的人分到的和自己練差不多
	mentorMost  = world.MaxPartySize - 1 // 一隊滿了就不能再收人
	mentorStay  = 5 * time.Minute        // 到一個基地這麼久還沒有人可以帶，才換地方
)

func (c companionConfig) validateMentors() error {
	switch {
	case c.mentors < 0 || c.mentors > mostMentors:
		return fmt.Errorf("-mentors 要在 0 到 %d 之間", mostMentors)
	case c.mentors > 0 && (c.mentorPrefix == "" || c.mentorPrefix == c.prefix):
		return errors.New("-mentor-prefix 不能是空的，也不能和 -prefix 一樣")
	}
	return nil
}

// total 是全部要上線的人數；第 bots 個起是帶隊的。
func (c companionConfig) total() int { return c.bots + c.mentors }

func (c companionConfig) isMentor(i int) bool { return i >= c.bots }

func (c companionConfig) account(i int) string {
	if c.isMentor(i) {
		return fmt.Sprintf("%s%02d", c.mentorPrefix, i-c.bots+1)
	}
	return fmt.Sprintf("%s%02d", c.prefix, i+1)
}

func (c companionConfig) class(i int) int {
	if c.isMentor(i) {
		i -= c.bots
	}
	return classFor(i)
}

// learns 判斷這個人可不可以跟著帶隊的人：等級夠，而且已經有血盟。呼叫端要持有 mu。
func (c *crew) learns(name string, p post) bool {
	return !p.mentor && p.grown && p.level >= mentorFrom && c.clans[name] != ""
}

// mentored 判斷這個人現在是不是有人帶。呼叫端要持有 mu。
func (c *crew) mentored(name string) bool {
	m, follows := c.squads[name]
	return follows && c.posts[m.captain].mentor
}

// mentorFor 是附近還收人的帶隊者，先補滿快滿的；沒有時是空的。呼叫端要持有 mu。
func (c *crew) mentorFor(name string, able func(string) bool, size func(string) int) string {
	me := c.posts[name]
	if !c.learns(name, me) {
		return ""
	}
	best, most := "", -1
	for who := range c.mentors {
		p := c.posts[who]
		if !p.mentor || p.camp != me.camp || p.mapID != me.mapID || p.at.distance(me.at) > squadReach || !able(who) {
			continue
		}
		if n := size(who); n < mentorMost && (n > most || n == most && who < best) {
			best, most = who, n
		}
	}
	return best
}

// assign 決定帶隊的人去哪個基地：等著人帶的最多、又最少人去帶的地方。有人跟著時不換，
// 除非已經在很遠的地方，那就改用附近的，才不會為了集合走很遠。呼叫端要持有 mu。
func (c *crew) assign(name string, now time.Time) int {
	home, had := c.lodgings[name]
	if len(c.bands[name]) > 0 {
		me := c.posts[name]
		if here := campNear(me); here >= 0 && !camps[home.camp].within(me.mapID, me.at, squadReach) {
			home = lodging{here, now}
			c.lodgings[name] = home
		}
		return home.camp
	}
	if had && now.Sub(home.since) < mentorStay {
		return home.camp
	}
	waiting, free := make([]int, len(camps)), make([]int, len(camps))
	for who, p := range c.posts {
		l, lodged := c.lodgings[who]
		switch {
		case who == name || !lodged || c.members[who] == nil:
		case p.mentor && len(c.bands[who]) < mentorMost:
			free[l.camp]++
		case c.learns(who, p) && !c.mentored(who):
			waiting[l.camp]++
		}
	}
	best := home.camp
	if !had {
		best = max(campNear(c.posts[name]), 0)
	}
	for i, k := range camps {
		if k.mapID == rally.mapID && waiting[i]*(free[best]+1) > waiting[best]*(free[i]+1) {
			best = i
		}
	}
	if waiting[best] > 0 { // 大家還沒上線時，先待在附近
		c.lodgings[name] = lodging{best, now}
	}
	return best
}

// mentorReport 是現在有幾個人帶隊、帶著幾個人；沒有人帶隊時是空的。
func (c *crew) mentorReport() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	leading, pupils := 0, 0
	for who := range c.mentors {
		if n := len(c.bands[who]); n > 0 {
			leading, pupils = leading+1, pupils+n
		}
	}
	if len(c.mentors) == 0 {
		return ""
	}
	return fmt.Sprintf("◎ 帶隊 %d／%d 人，帶著 %d 個人練功", leading, len(c.mentors), pupils)
}
