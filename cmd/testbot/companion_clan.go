package main

import (
	"cmp"
	"fmt"
	"iter"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/l1jgo/server/internal/net/packet"
	"github.com/l1jgo/server/internal/world"
)

// ============================================================
// 血盟：每個王族各創一個，其他人隨機加入附近的一個
// ============================================================
//
// 創盟要三萬金幣，一個人要存很久。輪到的王族在基地的村莊裡等，大家買完東西以後，把多的錢用交易拿給他。
// 王族沒有完成 45 級試煉時不能收別的王族，所以有幾個王族就有幾個血盟。
//
// 血盟還沒收滿時，盟主輪流去村裡等人：自己的基地沒有人可以收，就去別的基地。還沒有血盟的人聽說村裡有盟主在等，會回去申請。

const (
	clanCost = 30000
	clanMost = 26 // 沒完成 45 級試煉的盟主最多收幾個人（魅力 13），包括自己

	duesLeast = 200              // 少於這些錢不特地拿過去
	callEvery = 6 * time.Second  // 多久看一次有沒有要找的王族
	callFor   = 45 * time.Second // 找他最多花多久
	callHold  = 5 * time.Second  // 一次只讓一個人去找同一個王族，這麼久沒有更新就換人
	callAgain = 8 * time.Second  // 沒有回答時多久再問一次
	callSight = 12               // 在野外，盟主在幾格內才過去申請
	snubFor   = 5 * time.Minute  // 找不成的王族多久之後再試

	hostEvery  = 3 * time.Second
	hostFor    = 8 * time.Minute  // 沒有人拿錢來或加入時，在村裡等多久
	hostRest   = 15 * time.Minute // 沒有等到，先去練功多久
	hostPeople = 60               // 基地裡每多少人，多一個王族同時在村裡等
	deskPeople = 8                // 基地裡每多少個還沒有血盟的人，多一個盟主來收

	pledgeFor  = 4 * time.Minute  // 回村裡申請入盟，最多花多久
	pledgeRest = 10 * time.Minute // 沒有加入成功，先去練功多久

	crossGold = 1500 // 盟主身上至少要有多少錢才去說話之島收人：過去最多 900 元，還要回得來

	whyClan = "去村裡等盟員"
	whyJoin = "去加入血盟"
)

// 血盟的名稱由前後兩段組成；兩段的個數互質，前 165 個不會重複。
var (
	clanHeads = []string{"蒼狼", "烈焰", "銀月", "暴風", "黎明", "榮耀", "曙光", "星辰", "龍魂", "鐵血", "聖光", "寒冰", "雷霆", "暗影", "逐日"}
	clanTails = []string{"騎士團", "聯盟", "軍團", "王朝", "之翼", "戰隊", "遠征隊", "守護者", "兄弟會", "之刃", "旅團"}
)

// lateHeads 是後來才加的王族用的前段，個數也和後段互質。
var lateHeads = []string{"蒼穹", "赤焰", "冰霜", "破曉", "狂風", "落雷", "幻夜"}

// leadersOf 解讀 -secede：「血盟:盟主」用逗號分開。
func leadersOf(list string) map[string]string {
	leaders := map[string]string{}
	for _, pair := range strings.Split(list, ",") {
		if clan, leader, ok := strings.Cut(pair, ":"); ok && clan != "" && leader != "" {
			leaders[clan] = leader
		}
	}
	return leaders
}

// secession 讓很強的人裡不是盟主的王族改當一般人：退團、自己創血盟、收人。
func (b *companion) secession() {
	leaders := b.crew.cfg.secede
	if len(leaders) == 0 || !b.veteran || b.class != classRoyal || slices.Contains(slices.Collect(maps.Values(leaders)), b.charName) {
		return
	}
	b.veteran, b.mentor, b.warden, b.seceder = false, false, false, true
}

// secede 讓要自創血盟的王族退出原本的血盟；盟主退出會解散血盟，所以不送。
func (b *companion) secede(now time.Time) *packet.Writer {
	leader := b.crew.cfg.secede[b.clan]
	if !b.seceder || leader == "" || leader == b.charName || b.standing == world.ClanRankPrince || now.Before(b.nextFound) {
		return nil
	}
	b.nextFound = now.Add(callAgain)
	w := packet.NewWriterWithOpcode(packet.C_OPCODE_LEAVE_PLEDGE)
	w.WriteS(b.clan)
	return w
}

// clanName 是第 number 個機器人創的血盟的名稱；tries 是前面幾個名稱已經有人用。
func (b *companion) clanName(tries int) string {
	if b.seceder { // 用自己的名字，不會和別人撞
		return b.charName + clanTails[(b.number+tries)%len(clanTails)]
	}
	k, heads := b.number/len(companionClasses), clanHeads
	if b.number >= royalAgain {
		k, heads = (b.number-royalAgain)/clanMost, lateHeads
	}
	tail := clanTails[(k+tries)%len(clanTails)]
	if tries == 0 {
		return heads[k%len(heads)] + tail
	}
	return b.charName + tail
}

// call 是去找一個王族辦的事：gold 是要拿給他的錢，0 代表申請加入他的血盟。
type call struct {
	to    string
	gold  int32
	given bool      // 錢已經放進交易視窗
	by    time.Time // 到時候還沒辦好就算了
	asked time.Time
	asks  int
}

// clanlife 是一個機器人和血盟有關的狀態。
type clanlife struct {
	clan    string // 自己的血盟，沒有時是空的
	number  int    // 第幾個機器人
	partner string // 正在和誰交易

	call     call
	nextCall time.Time
	snubs    map[string]time.Time // 找不成的王族，這個時間之前不再找
	seceder  bool                 // 很強的王族：退出原本的血盟自己創一個

	hosting    bool  // 王族：正在村裡等大家
	fund       int32 // 上次看的時候有多少錢
	hostBy     time.Time
	nextHost   time.Time // 什麼時候可以再等
	nextReview time.Time
	nextFound  time.Time
	nameTries  int

	desk       int       // 盟主：去第幾個基地等人加入，從 1 算起；0 是自己的基地
	flock      int       // 上次看的時候血盟有幾個人
	pledgeBy   time.Time // 正在村裡等盟主收自己，到這時候為止
	nextPledge time.Time
}

// founding 判斷是不是在存錢創立血盟的王族。
func (b *companion) founding() bool {
	return b.class == classRoyal && b.clan == "" && b.squadding() && !b.elite()
}

// joinClan 記下自己現在的血盟；空的代表沒有。
func (b *companion) joinClan(clan string) {
	if clan == b.clan {
		return
	}
	asked := b.call.to != "" && b.call.gold == 0 || b.class == classRoyal && time.Now().Before(b.nextFound)
	b.clan = clan
	switch {
	case clan == "":
		b.standing = 0
	case b.class == classRoyal && asked:
		b.standing = world.ClanRankPrince
	default:
		b.standing = world.ClanRankPublic
	}
	// 騎士團的血盟不收這裡的人，不算進名冊；分到其他血盟的騎士團成員要算。
	if b.elite() && len(b.crew.cfg.secede) == 0 || b.crew.cfg.secede[clan] != "" {
		return
	}
	b.crew.enroll(b.charName, clan)
	if clan == "" || !asked { // 上線時本來就有的不用說
		return
	}
	if b.class == classRoyal {
		b.hostBy = time.Now().Add(hostFor)
		fmt.Printf("⚑ %s 創立血盟「%s」\n", b.charName, clan)
		return
	}
	fmt.Printf("⚑ %s 加入血盟「%s」\n", b.charName, clan)
	b.hangUp()
	b.later(jitter(3*time.Second), chatPacket(channelClan, pick([]string{"大家好", "請多指教", "我來了", "謝謝盟主收留"})))
}

// ---------- 大家共用的名冊 ----------

// enroll 記下 name 的血盟；下線以後也留著，人數才不會算錯。
func (c *crew) enroll(name, clan string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.clans == nil {
		c.clans = map[string]string{}
	}
	c.clans[name] = clan
}

// filled 判斷 clan 是不是已經有 clanMost 個人。
func (c *crew) filled(clan string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.roster()[clan] >= clanMost
}

// royals 是這一批機器人裡有幾個王族。
func (c companionConfig) royals() int {
	n := 0
	for i := range c.bots {
		if classFor(i) == classRoyal {
			n++
		}
	}
	if len(c.secede) == 0 {
		return n
	}
	for _, strong := range []int{c.mentors, c.wardens} {
		for i := range strong {
			if classFor(i) == classRoyal {
				n++
			}
		}
	}
	return n - len(c.secede) // 盟主留在原本的血盟
}

// clanRoom 是一個血盟現在最多收幾個人（包括盟主）：先平均分，王族都創好以後才收到滿。呼叫端要持有 mu。
func (c *crew) clanRoom(founded int) int {
	royals := c.cfg.royals()
	if royals == 0 || founded >= royals {
		return clanMost
	}
	return min((c.cfg.bots+royals-1)/royals, clanMost)
}

// roster 是每個血盟的人數。呼叫端要持有 mu。
func (c *crew) roster() map[string]int {
	size := map[string]int{}
	for _, clan := range c.clans {
		if clan != "" {
			size[clan]++
		}
	}
	return size
}

// clanReport 是目前創了幾個血盟、幾個人已經加入。
func (c *crew) clanReport() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	size := c.roster()
	total, most := 0, 0
	for _, n := range size {
		total += n
		most = max(most, n)
	}
	return fmt.Sprintf("◎ 血盟 %d／%d 個，%d／%d 隻已加入，最多的有 %d 人", len(size), c.cfg.royals(), total, c.cfg.bots, most)
}

// pledge 是各血盟收人的情況。
type pledge struct {
	size     map[string]int   // 血盟 → 人數
	room     int              // 一個血盟最多收幾個人
	loose    map[int]int      // 基地 → 還沒有血盟的人數
	hosts    map[int]int      // 基地 → 在村裡等人加入的盟主有幾個
	founders map[int][]string // 基地 → 輪到創盟的王族，錢最多的先；人多的基地可以同時有好幾個
}

// full 判斷這個血盟是不是已經收滿了。
func (g *pledge) full(clan string) bool { return g.size[clan] >= g.room }

// pledges 是現在各血盟收人的情況。
func (c *crew) pledges(now time.Time) *pledge {
	if bd := c.glimpse(); bd != nil {
		return bd.pledge()
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	size := c.roster()
	return canvass(c.present(), size, c.clanRoom(len(size)), now)
}

// canvass 由大家的近況算出各基地有幾個人在找血盟、幾個盟主在收人。
func canvass(posts iter.Seq2[string, post], size map[string]int, room int, now time.Time) *pledge {
	g := &pledge{size: size, room: room, loose: map[int]int{}, hosts: map[int]int{}, founders: map[int][]string{}}
	people, gold := map[int]int{}, map[string]int32{}
	for who, p := range posts {
		if p.hp <= 0 || p.mentor || p.elite || now.Sub(p.when) >= squadFresh {
			continue
		}
		if p.desk > 0 && !g.full(p.clan) {
			g.hosts[p.desk-1]++
		}
		if !p.grown {
			continue
		}
		people[p.camp]++
		switch {
		case p.founding:
			home := p.camp
			if p.desk > 0 { // 到別的村莊等的
				home = p.desk - 1
			}
			g.founders[home] = append(g.founders[home], who)
			gold[who] = p.stock[adenaID]
		case p.clan == "" && p.class != classRoyal:
			g.loose[p.camp]++
		}
	}
	for home, names := range g.founders {
		slices.SortFunc(names, func(p, q string) int { return cmp.Or(cmp.Compare(gold[q], gold[p]), cmp.Compare(p, q)) })
		g.founders[home] = names[:min(len(names), 1+people[home]/hostPeople)]
	}
	return g
}

// deskFor 挑一個還缺盟主去收人的基地，自己的 home 優先，再來是缺最多的；都不缺時是 -1。
// 剛離開新手區的人幾乎都在說話之島，那裡沒有盟主住，要有人從大陸過去收。
func (g *pledge) deskFor(home int, from int16, level byte, gold int32) int {
	best, most := -1, 0
	for i, k := range camps {
		short := (g.loose[i]+deskPeople-1)/deskPeople - g.hosts[i]
		crosses := i == islandCamp && from == rally.mapID && gold >= crossGold
		if short <= 0 || !k.reaches(from) && !crosses || k.from >= strongFrom && level < strongFrom {
			continue
		}
		if i == home {
			return i
		}
		if short > most {
			best, most = i, short
		}
	}
	return best
}

// liegeFor 從附近還收人、沒有別人正在找他的盟主裡隨機挑一個。
func (c *crew) liegeFor(name string, reach int32, snubs map[string]time.Time, now time.Time) string {
	me, _ := c.post(name)
	g := c.pledges(now)
	var open []string
	for who, p := range c.around(place{me.mapID, me.at}, reach) {
		if p.class != classRoyal || p.clan == "" || p.mentor || p.elite || p.hunted || p.hp <= 0 || now.Sub(p.when) >= squadFresh || g.full(p.clan) || now.Before(snubs[who]) {
			continue
		}
		if by := c.guest(who, now); by == "" || by == name {
			open = append(open, who)
		}
	}
	if len(open) == 0 {
		return ""
	}
	return pick(open)
}

// reachable 判斷這個人現在在線上而且醒著。呼叫端要持有 mu。
func (c *crew) reachable(name string, p post, now time.Time) bool {
	return c.members[name] != nil && p.hp > 0 && now.Sub(p.when) < squadFresh
}

// visit 是某個人正要去找這個王族。
type visit struct {
	by    string
	until time.Time
}

// knock 讓 name 去找 host，或說明自己還在路上；已經有別人在找他時回傳 false。
func (c *crew) knock(host, name string, now time.Time) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if v := c.visits[host]; v.by != name && now.Before(v.until) {
		return false
	}
	if c.visits == nil {
		c.visits = map[string]visit{}
	}
	c.visits[host] = visit{name, now.Add(callHold)}
	return true
}

// guest 是正要來找 host 的人，沒有時是空的。
func (c *crew) guest(host string, now time.Time) string {
	c.mu.Lock()
	defer c.mu.Unlock()
	if v := c.visits[host]; now.Before(v.until) {
		return v.by
	}
	return ""
}

func (c *crew) farewell(host, name string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.visits[host].by == name {
		delete(c.visits, host)
	}
}

// ---------- 去找王族 ----------

// hangUp 結束這次去找王族的事。
func (b *companion) hangUp() {
	b.crew.farewell(b.call.to, b.charName)
	b.call = call{}
}

// visitRoyal 去找王族申請入盟，或把多的錢拿給要創盟的王族；ok 是 false 代表沒有要去。
func (b *companion) visitRoyal(now time.Time) (pkt *packet.Writer, wait time.Duration, ok bool) {
	if len(b.attackers(now)) > 0 {
		if b.call.to != "" {
			b.hangUp()
		}
		return nil, 0, false
	}
	if b.call.to == "" {
		if now.Before(b.nextCall) {
			return nil, 0, false
		}
		b.nextCall = now.Add(jitter(callEvery))
		b.call = b.nextVisit(now)
		if b.call.to == "" {
			return nil, 0, false
		}
	}
	c := &b.call
	b.crew.mu.Lock()
	p := b.crew.posts[c.to]
	there := b.crew.reachable(c.to, p, now) && p.mapID == b.mapID && !p.hunted && (c.gold == 0 || p.founding)
	b.crew.mu.Unlock()
	failed := now.After(c.by) || c.asks >= mostAsks && now.Sub(c.asked) > callAgain
	if failed {
		if b.snubs == nil {
			b.snubs = map[string]time.Time{}
		}
		b.snubs[c.to] = now.Add(snubFor)
	}
	filled := c.gold == 0 && b.crew.pledges(now).full(p.clan) // 走過去的期間別人先收滿了
	if failed || !there || filled || !b.crew.knock(c.to, b.charName, now) {
		b.hangUp()
		return nil, 0, false
	}
	near := int32(2) // 伺服器只看三格內的盟主
	if c.gold > 0 {
		near = 1
	}
	if b.at.distance(p.at) > near {
		if pkt, wait, ok := b.walk(p.at, near); ok {
			return pkt, wait, true
		}
		return nil, thinkEvery, true // 旁邊站滿了人，等一下
	}
	if c.gold > 0 { // 交易要面對面
		if h := b.at.headingTo(p.at); h != b.heading {
			return b.turnTo(h), thinkEvery, true
		}
		if host, seen := b.player(c.to); !seen || !facing(host, b.at) {
			return nil, thinkEvery, true
		}
	}
	if now.Sub(c.asked) < callAgain {
		return nil, thinkEvery, true
	}
	c.asked = now
	c.asks++
	if c.gold > 0 {
		return packet.NewWriterWithOpcode(packet.C_OPCODE_ASK_XCHG), thinkEvery, true
	}
	return packet.NewWriterWithOpcode(packet.C_OPCODE_JOIN_PLEDGE), thinkEvery, true
}

// nextVisit 決定要不要去找王族：還沒有血盟的先加入，再來是在村裡把多的錢拿給要創盟的人。
func (b *companion) nextVisit(now time.Time) call {
	if b.elite() {
		return call{}
	}
	home := b.atBase(townNear)
	if b.class != classRoyal && b.clan == "" {
		reach := int32(callSight)
		if home {
			reach = townNear
		}
		if to := b.crew.liegeFor(b.charName, reach, b.snubs, now); to != "" {
			return call{to: to, by: now.Add(callFor)}
		}
	}
	if !home || !b.squadding() || b.founding() || b.store.shop != nil || b.crew.book == nil {
		return call{}
	}
	spare := post{saving: b.saving(), pocket: b.pocket()}.spare(b.count(adenaID))
	if spare < duesLeast {
		return call{}
	}
	for _, to := range b.crew.pledges(now).founders[b.camp] {
		p, ok := b.neighbour(to)
		lack := clanCost - p.stock[adenaID]
		if ok && lack > 0 && b.crew.guest(to, now) == "" && now.After(b.snubs[to]) {
			return call{to: to, gold: min(spare, lack), by: now.Add(callFor)}
		}
	}
	return call{}
}

// goPledge 讓還沒有血盟的人在盟主來基地收人時回村裡申請，輪到自己之前在旁邊等；ok 是 false 代表沒有要去。
func (b *companion) goPledge(now time.Time) (pkt *packet.Writer, wait time.Duration, ok bool) {
	if b.clan != "" || b.class == classRoyal || b.elite() || !b.squadding() || len(b.attackers(now)) > 0 {
		if b.trip.why == whyJoin {
			b.trip = journey{}
		}
		b.pledgeBy = time.Time{}
		return nil, 0, false
	}
	if b.pledgeBy.IsZero() {
		if now.Before(b.nextPledge) {
			return nil, 0, false
		}
		b.nextPledge = now.Add(jitter(callEvery))
		if b.crew.pledges(now).hosts[b.camp] == 0 {
			return nil, 0, false
		}
		b.pledgeBy, b.nextPledge = now.Add(pledgeFor), now.Add(jitter(pledgeRest))
	}
	if b.atBase(townNear) {
		if b.trip.why == whyJoin {
			b.trip = journey{}
		}
		if pkt, wait, ok := b.visitRoyal(now); ok {
			return pkt, wait, true
		}
		if now.Before(b.pledgeBy) && b.crew.pledges(now).hosts[b.camp] > 0 {
			pkt, wait = b.idle(now)
			return pkt, wait, true
		}
	} else if now.Before(b.pledgeBy) {
		if pkt, wait, ok := b.headFor(b.base(), whyJoin, now); ok {
			return pkt, wait, true
		}
	}
	if b.trip.why == whyJoin {
		b.trip = journey{}
	}
	b.pledgeBy = time.Time{}
	return nil, 0, false
}

// neighbour 是同樣在基地村莊裡的隊友。
func (b *companion) neighbour(name string) (post, bool) {
	b.crew.mu.Lock()
	defer b.crew.mu.Unlock()
	p, ok := b.crew.posts[name]
	return p, ok && b.base().within(p.mapID, p.at, townNear)
}

// player 是畫面上叫這個名字的玩家。
func (b *companion) player(name string) (actor, bool) {
	for _, a := range b.actors {
		if a.player && a.name == name {
			return a, true
		}
	}
	return actor{}, false
}

func (b *companion) turnTo(heading byte) *packet.Writer {
	b.heading = heading
	w := packet.NewWriterWithOpcode(packet.C_OPCODE_CHANGE_DIRECTION)
	w.WriteC(heading)
	return w
}

// payDues 把說好要給王族的錢放進交易視窗；不是在和他交易，或已經放過時是 nil。
func (b *companion) payDues() *packet.Writer {
	c := &b.call
	if c.gold == 0 || c.given || b.partner != c.to {
		return nil
	}
	c.given = true
	w := packet.NewWriterWithOpcode(packet.C_OPCODE_ADD_XCHG)
	w.WriteD(0)
	w.WriteD(min(c.gold, b.count(adenaID)))
	return w
}

// ---------- 王族 ----------

// host 讓王族創立血盟：錢夠了就創，輪到自己時在村裡等大家拿錢來，創好之後再等人加入。
func (b *companion) host(now time.Time) (pkt *packet.Writer, wait time.Duration, ok bool) {
	if b.class != classRoyal || len(b.attackers(now)) > 0 {
		return nil, 0, false
	}
	if pkt := b.secede(now); pkt != nil {
		return pkt, thinkEvery, true
	}
	if b.founding() && b.count(adenaID) >= clanCost && now.After(b.nextFound) {
		b.nextFound = now.Add(callAgain)
		w := packet.NewWriterWithOpcode(packet.C_OPCODE_CREATE_PLEDGE)
		w.WriteS(b.clanName(b.nameTries))
		return w, thinkEvery, true
	}
	if now.After(b.nextReview) {
		b.nextReview = now.Add(hostEvery)
		b.review(now)
	}
	if !b.hosting {
		return nil, 0, false
	}
	if !b.deskAt().within(b.mapID, b.at, townNear) {
		return b.goHost(now)
	}
	if b.trip.why == whyClan {
		b.trip = journey{}
	}
	if a, seen := b.player(b.crew.guest(b.charName, now)); seen && b.at.distance(a.at) == 1 {
		if h := b.at.headingTo(a.at); h != b.heading {
			return b.turnTo(h), thinkEvery, true
		}
		return nil, thinkEvery, true
	}
	pkt, wait = b.idle(now)
	return pkt, wait, true
}

// review 決定王族現在要不要在村裡等。
func (b *companion) review(now time.Time) {
	if b.clan != "" {
		b.openDesk(now)
		return
	}
	gold := b.count(adenaID)
	g := b.crew.pledges(now)
	if b.seceder && b.desk == 0 && b.founding() && now.After(b.nextHost) { // 住的地方沒有一般人，到還沒有血盟的人多的村莊等，他們才拿得到錢給他
		b.desk = g.deskFor(b.camp, b.mapID, b.level, gold) + 1
	}
	home := b.camp
	if b.desk > 0 {
		home = b.desk - 1
	}
	waiting := b.founding() && now.After(b.nextHost) && slices.Contains(g.founders[home], b.charName)
	if waiting && (!b.hosting || gold > b.fund) {
		b.hostBy = now.Add(hostFor)
	}
	b.fund = gold
	if waiting && now.After(b.hostBy) {
		waiting, b.nextHost = false, now.Add(hostRest)
	}
	if waiting && !b.hosting { // 自己留在村裡，隊友先跟別人走
		b.captain = ""
	}
	if b.hosting && !waiting { // 等完了，下次重新挑村莊
		b.desk = 0
	}
	b.hosting = waiting
}

// openDesk 決定盟主現在要不要去村裡等人加入。
func (b *companion) openDesk(now time.Time) {
	g := b.crew.pledges(now)
	if b.elite() || g.full(b.clan) || !b.squadding() || b.sieging || b.auditing() {
		b.hosting, b.desk = false, 0
		return
	}
	size := g.size[b.clan]
	if b.hosting {
		if size > b.flock {
			b.flock, b.hostBy = size, now.Add(hostFor)
		}
		if now.After(b.hostBy) {
			b.hosting, b.desk, b.nextHost = false, 0, now.Add(hostRest)
		}
		return
	}
	if now.Before(b.nextHost) {
		return
	}
	if i := g.deskFor(b.camp, b.mapID, b.level, b.count(adenaID)); i >= 0 {
		b.hosting, b.desk, b.flock, b.captain = true, i+1, size, ""
		b.hostBy = now.Add(2 * hostFor) // 包括過去的時間
	}
}

// deskAt 是王族等人的村莊。
func (b *companion) deskAt() place {
	if b.desk > 0 {
		return camps[b.desk-1].place
	}
	return b.base()
}

// goHost 去要等人的村莊；去不了時先不等。
func (b *companion) goHost(now time.Time) (*packet.Writer, time.Duration, bool) {
	if pkt, wait, ok := b.headFor(b.deskAt(), whyClan, now); ok {
		return pkt, wait, true
	}
	b.hosting, b.desk, b.nextHost = false, 0, now.Add(hostRest)
	return nil, 0, false
}

// headFor 為了 why 去 to 這個村莊；在自己的基地時先用卷軸。ok 是 false 代表去不了。
func (b *companion) headFor(to place, why string, now time.Time) (*packet.Writer, time.Duration, bool) {
	if b.trip.why != why {
		if to == b.base() {
			if pkt := b.homeward(now); pkt != nil {
				return pkt, 2 * time.Second, true
			}
		}
		if trip, ok := b.tripTo(to, squadBand, why, now); ok && !b.tooFar(trip, now) {
			trip.apart = true
			b.trip = trip
		}
	}
	if b.trip.why == why {
		if pkt, wait, ok := b.travel(now); ok {
			return pkt, wait, true
		}
		b.trip = journey{}
	}
	return nil, 0, false
}
