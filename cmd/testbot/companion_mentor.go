package main

import (
	"cmp"
	"errors"
	"fmt"
	"time"

	"github.com/l1jgo/server/internal/net/packet"
	"github.com/l1jgo/server/internal/world"
	"github.com/l1jgo/server/internal/worldcalc"
)

// ============================================================
// 帶隊：很強的一群機器人（例如神之騎士團）各帶一隊其他血盟的人，去他們自己不敢去的地方練功。
// 那裡沒有人搶怪，經驗也多；如果留在大家平常練功的地方帶，只是把別人的怪物搶走。
// 隊員自己搭傳送到帶隊的人的基地，在村裡等他來接；走散或倒下了也回村裡等，不一個人穿過野外。
// 同一隊的經驗照等級平方分，多帶一個人，別人幾乎不會少拿，所以盡量帶滿。
// 帶隊的人不分錢和東西給別人，也不收別人的，只幫忙打怪。
// ============================================================

const (
	mostMentors = 100
	mentorFrom  = 20                     // 幾級以上才帶：更低的人在那些地方很容易倒下，分到的經驗也少
	mentorMost  = world.MaxPartySize - 1 // 一隊滿了就不能再收人
	mentorFew   = 4                      // 身邊不到幾個人時，有人在村裡等就馬上回去接
	mentorRound = 5 * time.Minute        // 身邊人夠時，隔多久才為了等著的人回去一趟
	pupilTravel = 10 * time.Minute       // 隊員最多花多久到帶隊的人的基地
	fetchEvery  = 10 * time.Second       // 隔多久看一次有沒有人在等
	mentorLeash = 300                    // 帶隊的人在基地幾格內練功，太遠的話接人要走很久

	whyFetch = "回村接人"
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

// total 是全部要上線的人數；第 bots 個起是帶隊的，再來是護衛。
func (c companionConfig) total() int { return c.bots + c.mentors + c.wardens }

// isMentor 判斷第 i 個是不是另外的那些很強的人：帶隊的與護衛。他們不分錢和東西，也不編進別人的隊伍。
func (c companionConfig) isMentor(i int) bool { return i >= c.bots }

func (c companionConfig) account(i int) string {
	if c.isWarden(i) {
		return fmt.Sprintf("%s%02d", c.wardenPrefix, i-c.bots-c.mentors+1)
	}
	if c.isMentor(i) {
		return fmt.Sprintf("%s%02d", c.mentorPrefix, i-c.bots+1)
	}
	return fmt.Sprintf("%s%02d", c.prefix, i+1)
}

func (c companionConfig) class(i int) int {
	switch {
	case c.isWarden(i):
		i -= c.bots + c.mentors
	case c.isMentor(i):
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

// adrift 判斷有人帶的人是不是到不了那個基地。呼叫端要持有 mu。
func (c *crew) adrift(name string, now time.Time) bool {
	m, p := c.squads[name], c.posts[name]
	lead := c.posts[m.captain]
	if !lead.mentor || lead.delving { // 已經去地下的，和一般的隊伍一樣看，見 missed
		return false
	}
	if !c.serving(m.captain) && (p.mapID != lead.mapID || p.at.distance(lead.at) > squadStray) { // 他還沒到基地，不要在村裡空等
		return true
	}
	return !camps[c.lodgings[m.captain].camp].within(p.mapID, p.at, squadReach) && (p.stuck || now.Sub(m.since) > pupilTravel)
}

// serving 判斷帶隊的人是不是已經到自己的基地了。呼叫端要持有 mu。
func (c *crew) serving(who string) bool {
	home, lodged := c.lodgings[who]
	p := c.posts[who]
	return lodged && camps[home.camp].within(p.mapID, p.at, squadReach)
}

// mentorFor 是還收人的帶隊者：先找等級適合的地方，再補滿快滿的；沒有時是空的。呼叫端要持有 mu。
func (c *crew) mentorFor(name string, able func(string) bool, size func(string) int) string {
	me := c.posts[name]
	if !c.learns(name, me) || me.broke || me.mapID != rally.mapID {
		return ""
	}
	best, most, fits, depth := "", -1, false, byte(0)
	for who := range c.mentors {
		home, lodged := c.lodgings[who]
		n := size(who)
		if !lodged || !c.posts[who].mentor || !able(who) || n >= mentorMost || !c.serving(who) {
			continue
		}
		k := camps[home.camp]
		suits := k.takes(me.level)
		if k.deep() && !suits {
			continue
		}
		if best == "" || cmp.Or(compareBool(suits, fits), cmp.Compare(k.from, depth), cmp.Compare(n, most), cmp.Compare(best, who)) > 0 { // 都適合時去怪物最強的地方，那裡最沒有人搶
			best, most, fits, depth = who, n, suits, k.from
		}
	}
	return best
}

// assign 決定帶隊的人去哪個基地：照每個地方適合幾個人帶平均分散，才不會互相搶怪。呼叫端要持有 mu。
func (c *crew) assign(name string, now time.Time) int {
	home, had := c.lodgings[name]
	idle := had && camps[home.camp].deep() && !c.posts[name].delving && c.dawdled(name, home, now)
	if had && !idle {
		return home.camp
	}
	staff := make([]int, len(camps))
	for who := range c.mentors {
		if home, lodged := c.lodgings[who]; lodged {
			staff[home.camp]++
		}
	}
	best := 0
	for i, k := range camps {
		if idle && k.deep() { // 湊不到人去地下，改去別的地方帶
			continue
		}
		if k.tutors*(staff[best]+1) > camps[best].tutors*(staff[i]+1) {
			best = i
		}
	}
	c.lodge(name, lodging{best, now})
	return best
}

// stranded 是跟著 name、正在他的基地村裡等他來接的人數。
func (c *crew) stranded(name string, now time.Time) int {
	c.mu.Lock()
	defer c.mu.Unlock()
	n, home := 0, camps[c.lodgings[name].camp]
	for who := range c.bands[name] {
		if p := c.posts[who]; c.reachable(who, p, now) && p.follows && home.within(p.mapID, p.at, townNear) {
			n++
		}
	}
	return n
}

// commute 讓落單的帶隊者直接趕回基地，不停下來打路上的怪物，牠們打在他身上不痛。ok 是 false 代表不用趕。
// 帶隊去地下時也不用：先傳送過去的時候旁邊沒有人，趕回去就會在兩個村莊之間來回。
func (b *companion) commute(now time.Time) (pkt *packet.Writer, wait time.Duration, ok bool) {
	if !b.mentor || b.warden || !b.squadding() || b.crew.book == nil || b.delving || b.hp*2 < b.maxHP || b.trip.why != whyFetch && b.atBase(squadReach) || len(b.squad(squadStray)) > 0 {
		return nil, 0, false
	}
	if b.trip.why != whyFetch {
		if now.Before(b.nextFetch) {
			return nil, 0, false
		}
		b.nextFetch = now.Add(fetchEvery)
		if pkt := b.townward(now); pkt != nil {
			return pkt, 2 * time.Second, true
		}
		trip, found := b.tripTo(b.base(), townNear/2, whyFetch, now)
		if !found {
			return nil, 0, false
		}
		b.trip = trip
	}
	return b.travel(now)
}

// getback 是回家的卷軸現在會送到哪裡，倒下後也在那裡重生。
func (b *companion) getback() worldcalc.Location {
	return worldcalc.Getback(int(b.mapID), int(b.at.x), int(b.at.y), b.class == classElf)
}

// townward 用卷軸回最近的村莊，那裡有傳送師；已經在村莊附近時是 nil。
func (b *companion) townward(now time.Time) *packet.Writer {
	scroll := cmp.Or(b.find(ivoryHomeID), b.find(homeScrollID))
	to := b.getback()
	if scroll == 0 || now.Before(b.nextHome) || int16(to.Map) == b.mapID && b.at.distance(point{int32(to.X), int32(to.Y)}) <= squadStray {
		return nil
	}
	b.nextHome, b.trip = now.Add(shopStop), journey{}
	return useItem(scroll)
}

// seekPupils 讓帶隊的人回村裡接人；ok 是 false 代表不用。
func (b *companion) seekPupils(now time.Time) (pkt *packet.Writer, wait time.Duration, ok bool) {
	if !b.mentor || b.warden || !b.squadding() || b.crew.book == nil || b.delving {
		return nil, 0, false
	}
	if camps[b.camp].deep() && b.atBase(townNear) { // 等人湊齊了一起去地下，不要去搶村莊附近的怪物
		pkt, wait = b.idle(now)
		return pkt, wait, true
	}
	if b.trip.why == whyFetch {
		return b.travel(now)
	}
	if now.Before(b.nextFetch) || b.atBase(squadStray) { // 已經在村裡，等著的人會自己跟上來
		return nil, 0, false
	}
	b.nextFetch = now.Add(fetchEvery)
	near := len(b.squad(squadStray))
	if !camps[b.camp].deep() && b.crew.stranded(b.charName, now) == 0 || near >= mentorFew && now.Before(b.fetched.Add(mentorRound)) {
		return nil, 0, false
	}
	b.fetched = now
	if near == 0 { // 身邊有人時一起走回去，不要丟下他們
		if pkt := b.homeward(now); pkt != nil {
			return pkt, 2 * time.Second, true
		}
	}
	trip, found := b.tripTo(b.base(), townNear/2, whyFetch, now)
	if !found {
		return nil, 0, false
	}
	b.trip = trip
	return b.travel(now)
}

// awaitMentor 回村裡等帶隊的人來接；ok 是 false 代表去不了，先自己練功。
func (b *companion) awaitMentor(now time.Time) (pkt *packet.Writer, wait time.Duration, ok bool) {
	if b.atBase(townNear / 2) {
		b.trip = journey{}
		pkt, wait = b.idle(now)
		return pkt, wait, true
	}
	if pkt := b.homeward(now); pkt != nil {
		return pkt, 2 * time.Second, true
	}
	if b.trip.why != whySquad || b.trip.place != b.base() {
		if now.Before(b.nextMarch) {
			return nil, 0, false
		}
		trip, found := b.tripTo(b.base(), townNear/2, whySquad, now)
		if !found || b.tooFar(trip, now) {
			b.nextMarch = now.Add(shopCheck)
			return nil, 0, false
		}
		b.trip = trip
	}
	return b.travel(now)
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

// elite 判斷是不是另外的那些很強的人。他們有自己的血盟，也練得比別人高，不管有沒有在帶別人都一樣。
func (b *companion) elite() bool { return b.veteran || b.mentor }

// alms 判斷是不是要分送稅金的血盟的人。
func (b *companion) alms() bool { return b.almoner || b.warden }
