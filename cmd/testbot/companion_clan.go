package main

import (
	"cmp"
	"fmt"
	"slices"
	"time"

	"github.com/l1jgo/server/internal/net/packet"
)

// ============================================================
// 血盟：每個王族各創一個，其他人就近加入
// ============================================================
//
// 創盟要三萬金幣，一個人要存很久。輪到的王族在基地的村莊裡等，大家買完東西以後，把多的錢用交易拿給他。
// 王族沒有完成 45 級試煉時不能收別的王族，所以有幾個王族就有幾個血盟。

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

	whyClan = "去村裡等盟員"
)

// 血盟的名稱由前後兩段組成；兩段的個數互質，前 165 個不會重複。
var (
	clanHeads = []string{"蒼狼", "烈焰", "銀月", "暴風", "黎明", "榮耀", "曙光", "星辰", "龍魂", "鐵血", "聖光", "寒冰", "雷霆", "暗影", "逐日"}
	clanTails = []string{"騎士團", "聯盟", "軍團", "王朝", "之翼", "戰隊", "遠征隊", "守護者", "兄弟會", "之刃", "旅團"}
)

// clanName 是第 number 個機器人創的血盟的名稱；tries 是前面幾個名稱已經有人用。
func (b *companion) clanName(tries int) string {
	k := b.number / len(companionClasses)
	tail := clanTails[(k+tries)%len(clanTails)]
	if tries == 0 {
		return clanHeads[k%len(clanHeads)] + tail
	}
	return b.charName + tail
}

// call 是去找一個王族辦的事：gold 是要拿給他的錢，0 代表申請加入他的血盟。
type call struct {
	to    string
	gold  int32
	by    time.Time // 到時候還沒辦好就算了
	asked time.Time
	asks  int
	given bool // 錢已經放進交易視窗
}

// clanlife 是一個機器人和血盟有關的狀態。
type clanlife struct {
	clan    string // 自己的血盟，沒有時是空的
	number  int    // 第幾個機器人
	partner string // 正在和誰交易

	call     call
	nextCall time.Time
	snubs    map[string]time.Time // 找不成的王族，這個時間之前不再找

	hosting    bool // 王族：正在村裡等大家
	hostBy     time.Time
	nextHost   time.Time // 什麼時候可以再等
	nextReview time.Time
	fund       int32 // 上次看的時候有多少錢
	nextFound  time.Time
	nameTries  int
}

// founding 判斷是不是在存錢創立血盟的王族。
func (b *companion) founding() bool {
	return b.class == classRoyal && b.clan == "" && b.squadding() && !b.mentor
}

// joinClan 記下自己現在的血盟；空的代表沒有。
func (b *companion) joinClan(clan string) {
	if clan == b.clan {
		return
	}
	asked := b.call.to != "" && b.call.gold == 0 || b.class == classRoyal && time.Now().Before(b.nextFound)
	b.clan = clan
	if b.mentor { // 他們的血盟不收這裡的人，不算進名冊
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

// royals 是這一批機器人裡有幾個王族。
func (c companionConfig) royals() int {
	n := 0
	for i := range c.bots {
		if classFor(i) == classRoyal {
			n++
		}
	}
	return n
}

// clanRoom 是一個血盟現在最多收幾個人（包括盟主）：先平均分，王族都創好以後才收到滿。呼叫端要持有 mu。
func (c *crew) clanRoom(founded int) int {
	royals := c.cfg.royals()
	if royals == 0 || founded >= royals {
		return clanMost
	}
	return min((c.cfg.bots+royals-1)/royals, clanMost)
}

// roster 是每個血盟的人數，以及其中有幾個職業是 class 的。呼叫端要持有 mu。
func (c *crew) roster(class int) (size, same map[string]int) {
	size, same = map[string]int{}, map[string]int{}
	for name, clan := range c.clans {
		if clan == "" {
			continue
		}
		size[clan]++
		if p, ok := c.posts[name]; ok && p.class == class {
			same[clan]++
		}
	}
	return size, same
}

// clanReport 是目前創了幾個血盟、幾個人已經加入。
func (c *crew) clanReport() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	size, _ := c.roster(-1)
	total, most := 0, 0
	for _, n := range size {
		total += n
		most = max(most, n)
	}
	return fmt.Sprintf("◎ 血盟 %d／%d 個，%d／%d 隻已加入，最多的有 %d 人", len(size), c.cfg.royals(), total, c.cfg.bots, most)
}

// clanFull 判斷這個血盟是不是已經收滿了。
func (c *crew) clanFull(clan string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	size, _ := c.roster(-1)
	return size[clan] >= c.clanRoom(len(size))
}

// liegeFor 找一個可以加入的盟主：自己這個職業最少的血盟優先，再來是人最少的。
func (c *crew) liegeFor(name string, reach int32, snubs map[string]time.Time, now time.Time) string {
	c.mu.Lock()
	defer c.mu.Unlock()
	me := c.posts[name]
	var size, same map[string]int
	best := ""
	for who, p := range c.posts {
		clan := c.clans[who]
		if p.class != classRoyal || clan == "" || !c.reachable(who, p, now) || p.hunted || p.mapID != me.mapID || p.at.distance(me.at) > reach || now.Before(snubs[who]) {
			continue
		}
		if size == nil {
			size, same = c.roster(me.class)
		}
		if size[clan] >= c.clanRoom(len(size)) {
			continue
		}
		other := c.clans[best]
		if best == "" || cmp.Or(cmp.Compare(same[clan], same[other]), cmp.Compare(size[clan], size[other]), cmp.Compare(who, best)) < 0 {
			best = who
		}
	}
	return best
}

// reachable 判斷這個人現在在線上而且醒著。呼叫端要持有 mu。
func (c *crew) reachable(name string, p post, now time.Time) bool {
	return c.members[name] != nil && p.hp > 0 && now.Sub(p.when) < squadFresh
}

// founders 是第 home 個基地裡輪到創盟的王族，錢最多的先；人多的基地可以同時有好幾個。
func (c *crew) founders(home int, now time.Time) []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	people := 0
	var names []string
	for who, p := range c.posts {
		if p.camp != home || !p.grown || !c.reachable(who, p, now) {
			continue
		}
		people++
		if p.founding {
			names = append(names, who)
		}
	}
	slices.SortFunc(names, func(p, q string) int {
		return cmp.Or(cmp.Compare(c.posts[q].stock[adenaID], c.posts[p].stock[adenaID]), cmp.Compare(p, q))
	})
	return names[:min(len(names), 1+people/hostPeople)]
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
	if failed || !there || !b.crew.knock(c.to, b.charName, now) {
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
	if b.mentor {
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
	for _, to := range b.crew.founders(b.camp, now) {
		p, ok := b.neighbour(to)
		lack := clanCost - p.stock[adenaID]
		if ok && lack > 0 && b.crew.guest(to, now) == "" && now.After(b.snubs[to]) {
			return call{to: to, gold: min(spare, lack), by: now.Add(callFor)}
		}
	}
	return call{}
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
	if !b.atBase(townNear) {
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
	gold := b.count(adenaID)
	waiting := b.hosting && !b.crew.clanFull(b.clan)
	if b.clan == "" {
		waiting = b.founding() && now.After(b.nextHost) && slices.Contains(b.crew.founders(b.camp, now), b.charName)
		if waiting && (!b.hosting || gold > b.fund) {
			b.hostBy = now.Add(hostFor)
		}
	}
	b.fund = gold
	if waiting && now.After(b.hostBy) {
		waiting, b.nextHost = false, now.Add(hostRest)
	}
	if waiting && !b.hosting { // 自己留在村裡，隊友先跟別人走
		b.captain = ""
	}
	b.hosting = waiting
}

// goHost 回基地的村莊去等；走不回去時先不等。
func (b *companion) goHost(now time.Time) (*packet.Writer, time.Duration, bool) {
	if b.trip.why != whyClan {
		if pkt := b.homeward(now); pkt != nil {
			return pkt, 2 * time.Second, true
		}
		if trip, ok := b.tripTo(b.base(), squadBand, whyClan, now); ok && !b.tooFar(trip, now) {
			trip.apart = true
			b.trip = trip
		}
	}
	if b.trip.why == whyClan {
		if pkt, wait, ok := b.travel(now); ok {
			return pkt, wait, true
		}
		b.trip = journey{}
	}
	b.hosting, b.nextHost = false, now.Add(hostRest)
	return nil, 0, false
}
