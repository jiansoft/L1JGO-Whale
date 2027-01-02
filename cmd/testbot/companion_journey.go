package main

import (
	"cmp"
	"maps"
	"math"
	"math/rand/v2"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/expcalc"
	"github.com/l1jgo/server/internal/net/packet"
)

// ============================================================
// 世界與旅行：哪裡值得去練功、怎麼走過去。
// 傳送師與踩上去就會被送走的格子都當成「門」，連成一張路網，
// 所以機器人會自己換村莊、進地監，也能跨地圖去找主人。
// ============================================================

const (
	blockSize  = 40   // 評估練功點時，把地圖切成幾格見方
	gateSteps  = 10   // 搭一次門相當於走幾格
	goldSteps  = 20   // 傳送師的費用，每幾元相當於走一格
	detourRate = 1.3  // 實際要走的路大約是直線的幾倍
	farthest   = 1500 // 最遠願意走幾格
	nearby     = 150  // 幾格內算在附近
	kinShare   = float64((2*kinRange+1)*(2*kinRange+1)) / (blockSize * blockSize)

	stayFor    = 10 * time.Minute // 估計會在一個地方練多久，用來衡量值不值得跑遠
	patrolFor  = 90 * time.Second // 走多久以內算順路
	peekEvery  = time.Minute      // 多久和遠處的地方比一次
	muchBetter = 2                // 遠處的分數要是附近的幾倍，才放棄附近
	detour     = 0.3              // 不順路的地方好處打幾折：扣掉三成
	regrow     = 2 * time.Minute  // 看過的怪物數多久之後就不準了
	countEvery = 2 * time.Second  // 多久數一次附近的怪物
	inView     = 18               // 看得到幾格內的怪物
	noWayFor   = 10 * time.Minute // 走不到的地方多久內不再試
	jamFor     = 2 * time.Minute  // 只是旁邊站滿了人時，多久後再試
	queueFor   = convoyWait       // 在洞口前最多排隊多久；隊長過了洞口也只等這麼久
	jamPeople  = 15               // NPC 旁邊有這麼多人，就是擠不過去
	roamRange  = 14               // 村裡的 NPC 會在原位 8 格內閒晃，一次最多走 6 格
	exitFor    = 10 * time.Minute // 選好從哪裡離開這張地圖後，多久內不改
	leaveLevel = 5                // 幾級以後才離開新手村
	fareShare  = 5                // 一次傳送最多花掉身上的幾分之一
	company    = 60               // 主人幾格內算在他身邊
)

// gate 是一道門：傳送師的一個選項，或踩上去就會被送走的格子。
type gate struct {
	keeper string // 傳送師的中文名稱
	nameID string // 傳送師在畫面上的名稱
	action string // 空的代表是用踩的
	at     point
	to     point
	mapID  int16
	toMap  int16
	price  int32
}

func (g gate) stepped() bool { return g.action == "" }

// within 是要走到幾格以內才搭得到：格子要踩上去，傳送師走到旁邊就好。
func (g gate) within() int32 {
	if g.stepped() {
		return 0
	}
	return dealRange
}

// place 是某張地圖上的一格。
type place struct {
	mapID int16
	at    point
}

// noEntry 是機器人不進去的地圖：船要有船票與時刻，城堡內城有守衛。
var noEntry = []int16{5, 6, 83, 84, 446, 447, 15, 29, 52, 64, 300}

const firstInnMap = 16384 // 這個編號以上是旅館房間，要有鑰匙

func openMap(mapID int16) bool { return mapID < firstInnMap && !slices.Contains(noEntry, mapID) }

// sealed 是四周都不能站的門：入口在山壁或城堡裡，外面的人走不進去。
func (c *crew) sealed(g gate) bool {
	if c.maps == nil || c.book == nil || !g.stepped() {
		return false
	}
	c.sealOnce.Do(func() {
		c.seals = map[place]bool{}
		for _, g := range c.book.gates {
			open := !g.stepped()
			for h := byte(0); h < 8 && !open; h++ {
				next := g.at.step(h)
				open = c.maps.IsPassablePoint(g.mapID, next.x, next.y)
			}
			if !open {
				c.seals[place{g.mapID, g.at}] = true
			}
		}
	})
	return c.seals[place{g.mapID, g.at}]
}

// addPortals 登記踩上去就會被送走的格子。
func (h *handbook) addPortals(entries []data.PortalEntry) {
	h.portals = map[int16]map[point]bool{}
	for _, p := range entries {
		if h.portals[p.SrcMapID] == nil {
			h.portals[p.SrcMapID] = map[point]bool{}
		}
		h.portals[p.SrcMapID][point{p.SrcX, p.SrcY}] = true
		if openMap(p.SrcMapID) && openMap(p.DstMapID) {
			h.gates = append(h.gates, gate{at: point{p.SrcX, p.SrcY}, mapID: p.SrcMapID, to: point{p.DstX, p.DstY}, toMap: p.DstMapID})
		}
	}
}

// arrival 是從現在的位置出發，搭過某一道門之後會到的地方。
type arrival struct {
	gate, prev int // 最後搭的門，以及搭門之前在第幾個 arrival；還沒搭門時 gate 是 -1
	place
	cost float64 // 大約要走幾格
}

// survey 算出從 from 出發、走 limit 格以內能搭哪些門、各會到哪裡，由近到遠排列；第一個是原地。
func (c *crew) survey(from place, limit float64, usable func(gate) bool) []arrival {
	return c.surveyAround(from, limit, usable, nil)
}

// queue 是等著去看的門，最近的排在第一個；第 i 個的下面是第 2i+1 和 2i+2 個，都不會比它近。
type queue []arrival

// nearer 判斷 p 是不是該先看；一樣近的照固定的順序，每次才會走同一條路。
func nearer(p, q *arrival) bool {
	return p.cost < q.cost || p.cost == q.cost && p.gate < q.gate
}

func (q *queue) push(a arrival) {
	all := append(*q, a)
	for i := len(all) - 1; i > 0; {
		up := (i - 1) / 2
		if !nearer(&all[i], &all[up]) {
			break
		}
		all[i], all[up] = all[up], all[i]
		i = up
	}
	*q = all
}

// pop 拿出最近的一個。
func (q *queue) pop() arrival {
	all := *q
	first, last := all[0], len(all)-1
	all[0] = all[last]
	all = all[:last]
	for i := 0; 2*i+1 < last; {
		down := 2*i + 1
		if down+1 < last && nearer(&all[down+1], &all[down]) {
			down++
		}
		if !nearer(&all[down], &all[i]) {
			break
		}
		all[i], all[down] = all[down], all[i]
		i = down
	}
	*q = all
	return first
}

// surveyScratch 是 surveyAround 用的暫存空間，用完給下一次用。
type surveyScratch struct {
	least  []float64 // 搭到每一道門最少要走幾格；0 是還沒有走法
	offers queue     // 還沒去看過的門
}

var surveys = sync.Pool{New: func() any { return new(surveyScratch) }}

func (s *surveyScratch) reset(gates int) ([]float64, queue) {
	s.least = slices.Grow(s.least[:0], gates)[:gates]
	clear(s.least)
	return s.least, s.offers[:0]
}

// surveyAround 和 survey 相同，但不走 shut 裡的路段。
// 隔著山壁或海、走不到的門不算：大洞穴的通道分成三塊，直線最近的出口常常在另外一塊。
func (c *crew) surveyAround(from place, limit float64, usable func(gate) bool, shut map[stretch]bool) []arrival {
	reached := make([]arrival, 1, 16)
	reached[0] = arrival{-1, -1, from, 0}
	s := surveys.Get().(*surveyScratch)
	defer surveys.Put(s)
	least, offers := s.reset(len(c.book.gates))
	defer func() { s.offers = offers }()
	for i := 0; i < len(reached); i++ {
		here := reached[i]
		ground := c.lands.of(c.maps, here.mapID)
		shores := ground.shores(here.at)
		for _, g := range c.book.gatesOn[here.mapID] {
			way := &c.book.gates[g]
			cost := here.cost + float64(here.at.distance(way.at))*detourRate + gateSteps + float64(way.price)/goldSteps
			if cost > limit || least[g] > 0 && least[g] <= cost || !ground.joins(shores, way.at, way.within()) ||
				!usable(*way) || shut[stretch{here.place, way.at}] {
				continue
			}
			least[g] = cost
			offers.push(arrival{g, i, place{way.toMap, way.to}, cost})
		}
		for len(offers) > 0 && len(reached) == i+1 {
			if o := offers.pop(); o.cost == least[o.gate] { // 不相等的，是後來找到更近的走法
				reached = append(reached, o)
			}
		}
	}
	return reached
}

// ---------- 路上的危險 ----------

type dread struct {
	npcID int32
	level byte
	help  uint8 // 有幾個幫手
	ac    int16
}

// dreads 判斷這種怪物是不是會主動攻擊、又打不贏；會叫同伴的當成三隻一起來。和隊伍一起走時用整隊的實力算。
func (b *companion) dreads(t *data.NpcTemplate) bool {
	if !t.Agro || harmless(t) {
		return false
	}
	help := 0.0
	if b.squadding() {
		help = math.Floor(b.crowd)
	}
	key := dread{t.NpcID, b.level, uint8(help), int16(b.ac)}
	v, known := b.dreaded.load(key)
	if !known {
		group := []actor{{foe: t, hp: 100}}
		if t.AgroFamily > 0 {
			group = append(group, group[0], group[0])
		}
		v = !b.survives(group, int32(float64(b.maxHP)*b.shared(help)), help)
		b.dreaded.store(key, v)
	}
	return v
}

// perils 估計在一張地圖上從 from 直走到 to，會被幾隻打不贏的怪物盯上。
func (b *companion) perils(mapID int16, from, to point) float64 {
	const share = 0.4 // 走過一區時，大約會經過這個比例的怪物身邊
	total, last := 0.0, -1
	steps := from.distance(to)/blockSize + 1
	for i := range steps + 1 {
		at := point{from.x + (to.x-from.x)*i/steps, from.y + (to.y-from.y)*i/steps}
		block, ok := b.crew.book.spotAt[place{mapID, point{at.x / blockSize * blockSize, at.y / blockSize * blockSize}}]
		if !ok || block == last {
			continue
		}
		last = block
		for _, h := range b.crew.book.spots[block].herds {
			if b.dreads(h.foe) {
				total += h.count * share
				if b.deadly(h.foe) {
					total += h.count * share
				}
			}
		}
	}
	return total
}

// hazard 是走到 reached 的第 i 個地方，路上會被幾隻打不贏的怪物盯上。
func (b *companion) hazard(reached []arrival, i int) float64 {
	total := 0.0
	for ; reached[i].gate >= 0; i = reached[i].prev {
		from, way := reached[reached[i].prev], b.crew.book.gates[reached[i].gate]
		total += b.perils(from.mapID, from.at, way.at)
	}
	return total
}

const mostPeril = 2 // 路上估計會遇到超過這麼多隻就不去

// journey 是正要去的地方：先搭完 legs 的每一道門，再走到 at 的 reach 格以內。
type journey struct {
	legs []gate
	place
	reach int32
	why   string    // 去做什麼；空的代表沒有要去哪裡
	who   string    // 要去找的 NPC 名稱
	spot  int       // 去練功時是 handbook.spots 的位置，其他是 -1
	paced place     // 已經照實際要走幾步算過時間的地方
	far   bool      // 要走很遠，路上不找怪打
	apart bool      // 自己去就好，不要整隊跟著
	sure  bool      // 要找的 NPC 就在附近，確認過真的走得到
	foe   string    // 帶主人去打什麼
	label string    // 主人說的名稱，例如倉庫；空的就用地名
	by    time.Time // 到時候還沒到就放棄

	promise float64 // 去練功時，估計每秒有多少好處
	score   float64 // 再扣掉路程、危險與隊友已經要去的，用來和別的地方比

	bound  point // 現在正往哪裡走：下一個傳送點，或是目的地
	left   int   // 走最近的時候，離下一個要到的地方剩幾步
	wasted int   // 之後又走了幾步，都沒有更近

	queue time.Time // 在洞口前排隊時，最多等到什麼時候
}

// mostWasted 是連走幾步都沒有更靠近，就當作在原地打轉。
const mostWasted = 60

// headway 記下離下一個要到的地方還有幾步。路上有打不贏的怪物時，看到就繞開、看不到又走回來，
// 位置一直在變，只看有沒有離開原地是看不出來的。
func (j *journey) headway(left int) {
	if j.left == 0 || left < j.left {
		j.left, j.wasted = left, 0
		return
	}
	j.wasted++
}

// oneWay 判斷離開這張地圖就回不到主人身邊：新手村只能出、不能進。
func (b *companion) oneWay(now time.Time) bool {
	owner, known := b.crew.whereabouts(now)
	if b.mapID == beginnerMap && b.level <= valleyScrollTo && b.count(valleyScrollID) > 0 {
		return false // 有卷軸可以回來
	}
	return known && b.crew.book != nil && owner.mapID == b.mapID && !b.crew.book.entered[b.mapID]
}

// outings 是自己想去的時候能去的地方；離開就回不到主人身邊時，只在這張地圖上找。
func (b *companion) outings(limit float64, now time.Time) []arrival {
	if b.oneWay(now) {
		return []arrival{{-1, -1, place{b.mapID, b.at}, 0}}
	}
	for _, p := range b.followers() {
		if p.mapID == b.mapID && b.at.distance(p.at) <= squadStray { // 帶著隊伍時只走不用錢的路，免得有人付不起而走散
			return b.explore(limit, 0, now)
		}
	}
	return b.survey(limit, now)
}

// survey 看看現在能去哪些地方；太貴的傳送與最近走不到的門不算。
func (b *companion) survey(limit float64, now time.Time) []arrival {
	return b.explore(limit, int64(b.count(adenaID))/fareShare, now)
}

// explore 看看每次最多花 purse 元能去哪些地方。
func (b *companion) explore(limit float64, purse int64, now time.Time) []arrival {
	return b.exploreAround(limit, purse, now, nil)
}

// exploreAround 和 explore 相同，但不走 shut 裡的路段。
func (b *companion) exploreAround(limit float64, purse int64, now time.Time, shut map[stretch]bool) []arrival {
	return b.crew.surveyAround(place{b.mapID, b.at}, limit, func(g gate) bool {
		return int64(g.price) <= purse && now.After(b.noWay[place{g.mapID, g.at}]) && b.suitable(g)
	}, shut)
}

// nearest 找出去 to 最快的走法，回傳要從 reached 的第幾個過去、總共約幾格；去不了時是 -1。
func nearest(reached []arrival, to place) (index int, cost float64) {
	return nearestAround(reached, to, nil)
}

// nearestAround 和 nearest 相同，但不走 shut 裡的路段。
func nearestAround(reached []arrival, to place, shut map[stretch]bool) (index int, cost float64) {
	index, cost = -1, math.Inf(1)
	for i, r := range reached {
		if shut[stretch{r.place, to.at}] {
			continue
		}
		if c := r.cost + float64(r.at.distance(to.at))*detourRate; r.mapID == to.mapID && c < cost {
			index, cost = i, c
		}
	}
	return index, cost
}

// tripTo 安排從現在的位置去 to 的走法。
func (b *companion) tripTo(to place, reach int32, why string, now time.Time) (journey, bool) {
	purse := int64(b.count(adenaID))
	// 出發前已經看過錢夠不夠；困住的，花光也要出來
	sails := why == whyLeave || why == whyRansom || why == whyClan && to.mapID != b.mapID
	if !sails && (!b.astray() || why != whyHunt && why != whySquad) { // 搬去基地或找隊長時，錢全部拿去付傳送費也划算
		purse /= fareShare
	}
	if b.delving && b.captain == "" { // 帶隊去地下時走大家都付得起的路
		purse = min(purse, delveFare)
	}
	if now.Before(b.noWay[to]) {
		return journey{}, false
	}
	var first journey
	shut := map[stretch]bool{}
	for range trailChoice {
		reached := b.exploreAround(farthest, purse, now, shut)
		i, cost := nearestAround(reached, to, shut)
		if i < 0 {
			break
		}
		trip := b.tripFrom(reached, i, cost, to, reach, why, now)
		s, bad := b.broken(reached, i, to.at, now)
		if !bad {
			return trip, true
		}
		if len(shut) == 0 {
			first = trip
		}
		shut[s] = true
	}
	return first, len(shut) > 0 // 每條路都有走不到的地方：照最近的走，走近一點也許就找得到路
}

func (b *companion) tripFrom(reached []arrival, i int, cost float64, to place, reach int32, why string, now time.Time) journey {
	trip := journey{place: to, reach: reach, why: why, spot: -1, far: cost > nearby}
	for ; reached[i].gate >= 0; i = reached[i].prev {
		trip.legs = append(trip.legs, b.crew.book.gates[reached[i].gate])
	}
	slices.Reverse(trip.legs)
	trip.by = now.Add(time.Duration(cost*2)*b.stepEvery() + time.Minute)
	b.jumped, b.marked = false, time.Time{} // 站了很久才出發的，不要當成卡住
	return trip
}

// exitSlack 是選好路以後，離第一道門最多可以變遠幾格；繞著牆走不會超過，變得更遠就是倒下、用了卷軸或改搭別的傳送師。
const exitSlack = 150

// exit 是要去另一張地圖的基地或找隊長時，選好的那條路。
type exit struct {
	from  int16 // 人在這張地圖時選的
	gap   int32 // 選的時候離第一道門幾格
	to    place
	legs  []gate
	until time.Time
}

// kept 判斷 b 要去 to 時，之前選好的路還能不能照著走。離第一道門變得太遠就重新選：
// 出了地下洞穴、中途改搭別的傳送師的人，以前會照舊的路，從歐瑞一路走回風木去找傳送師。
func (e exit) kept(b *companion, to place, now time.Time) bool {
	if e.from != b.mapID || !now.Before(e.until) || !e.to.within(to.mapID, to.at, squadReach) {
		return false
	}
	first := place{e.from, e.legs[0].at}
	if to.mapID == b.mapID && b.at.distance(to.at) < b.at.distance(first.at) { // 要去的地方比傳送師還近，用走的
		return false
	}
	return b.at.distance(first.at) <= e.gap+exitSlack && now.After(b.noWay[first]) &&
		b.walkable(stretch{place{b.mapID, b.at}, first.at}, e.legs[0].within(), now)
}

// tripHome 安排去基地或隊長那裡的路。要換地圖時，路上打完怪重新出發也走原本選的出口：路程是照直線估的，
// 繞著牆走到一半，另一個出口看起來會比較近，每次都重選就一直在兩個出口中間來回。
func (b *companion) tripHome(to place, reach int32, why string, now time.Time) (journey, bool) {
	if e := b.exit; e.kept(b, to, now) {
		steps := b.at.distance(e.legs[0].at) * 4 // 會繞路
		b.jumped, b.marked = false, time.Time{}
		return journey{place: to, reach: reach, why: why, spot: -1, far: true, legs: e.legs, by: now.Add(time.Duration(steps)*b.stepEvery() + time.Minute)}, true
	}
	trip, ok := b.tripTo(to, reach, why, now)
	if ok && len(trip.legs) > 0 && to.mapID != b.mapID && trip.legs[0].mapID == b.mapID {
		b.exit = exit{b.mapID, b.at.distance(trip.legs[0].at), to, trip.legs, now.Add(exitFor)}
	}
	return trip, ok
}

// travel 往目的地前進一步。ok 是 false 代表沒有要去哪裡、已經到了，或是過不去。
func (b *companion) travel(now time.Time) (pkt *packet.Writer, wait time.Duration, ok bool) {
	if b.trip.why == "" {
		return nil, 0, false
	}
	if b.leading && b.lead(now) {
		return nil, thinkEvery, true
	}
	if len(b.trip.legs) > 0 && b.jumped && b.mapID == b.trip.legs[0].toMap && b.at.distance(b.trip.legs[0].to) <= 5 {
		switch e := &b.exit; {
		case len(e.legs) == 0 || e.legs[0] != b.trip.legs[0]:
		case len(e.legs) > 1: // 傳送過去以後從這裡接著走，不要又回去找傳送師
			e.from, e.gap, e.legs = b.mapID, b.at.distance(e.legs[1].at), e.legs[1:]
		default: // 搭完最後一趟就到了
			*e = exit{}
		}
		b.trip.legs, b.jumped = b.trip.legs[1:], false
		b.trip.left, b.trip.wasted = 0, 0
	}
	next, reach, who, g := b.trip.place, b.trip.reach, b.trip.who, gate{}
	if len(b.trip.legs) > 0 {
		g = b.trip.legs[0]
		next, reach, who = place{g.mapID, g.at}, 0, g.nameID
		if !g.stepped() {
			reach = dealRange - 1
		}
	}
	if b.mapID != next.mapID { // 被送到別的地方了，重新安排
		old := b.trip
		trip, found := b.tripTo(old.place, old.reach, old.why, now)
		if !found {
			b.endTrip(false)
			return nil, 0, false
		}
		trip.spot, trip.far, trip.foe, trip.label, trip.apart, trip.who = old.spot, old.far, old.foe, old.label, old.apart, old.who
		b.trip = trip
		return nil, thinkEvery, true
	}
	goal := b.whereis(who, next.at)
	if pause := now.Sub(b.strode); b.delving && pause > strideGap { // 出征路上打怪、等人的時間不算，不然走到三樓就逾時，把前面的入口當成走不到
		b.trip.by = b.trip.by.Add(min(pause, queueFor))
	}
	if now.Before(b.trip.by) && !b.stuck(now) && b.trip.wasted <= mostWasted {
		switch {
		case len(b.trip.legs) == 0:
		case g.stepped() && b.at == goal:
			return nil, thinkEvery, true // 已經踩上去，等伺服器傳送
		case !g.stepped() && b.at.distance(goal) <= dealRange:
			if id := b.npcNear(g.nameID); id != 0 {
				w := packet.NewWriterWithOpcode(packet.C_OPCODE_HACTION)
				w.WriteD(id)
				w.WriteS(g.action)
				return w, 2 * time.Second, true
			}
		}
		b.trip.bound = goal
		if pkt, wait, ok = b.walk(goal, reach); ok {
			b.trip.headway(len(b.path.steps) + 1)
			if b.trip.paced != next { // 出發時照直線估時間，迷宮裡繞來繞去會不夠：古魯丁地監四樓直線 40 格要走 230 步
				b.trip.paced = next
				b.trip.by = latest(b.trip.by, now.Add(time.Duration(len(b.path.steps)*3/2)*b.stepEvery()+time.Minute))
			}
			if len(b.trip.legs) == 0 && b.at.distance(goal) <= huntRange*4 {
				b.trip.far = false // 快到了，可以邊走邊找怪
			}
			return pkt, wait, true
		}
	}
	if len(b.trip.legs) > 0 && g.stepped() && b.queuing(goal, now) {
		return nil, thinkEvery, true
	}
	if len(b.trip.legs) > 0 || b.at.distance(goal) > reach {
		b.noWay[next] = now.Add(noWayFor)
		if b.jammed(goal) {
			b.noWay[next] = now.Add(jitter(jamFor))
		}
	}
	b.endTrip(len(b.trip.legs) == 0 && b.at.distance(goal) <= reach+2)
	return nil, 0, false
}

// queuing 判斷要不要在洞口前排隊：路是通的，只是擠了別人。很多隊伍會同時走到同一個洞口，掉頭走別條路就跟不上隊長了。
func (b *companion) queuing(goal point, now time.Time) bool {
	if b.at.distance(goal) > crowdFar {
		return false
	}
	if b.trip.queue.IsZero() {
		b.trip.queue = now.Add(queueFor)
	}
	if _, clear := b.trek(goal); !clear || now.After(b.trip.queue) {
		return false
	}
	b.trip.by, b.trip.wasted = latest(b.trip.by, now.Add(queueFor)), 0
	return true
}

// jammed 判斷 at 就在眼前，只是旁邊站滿了人才走不過去。
func (b *companion) jammed(at point) bool {
	people := 0
	for _, a := range b.actors {
		if a.player && a.at.distance(at) <= dealRange+1 {
			people++
		}
	}
	return b.at.distance(at) <= roamRange && people >= jamPeople
}

// endTrip 結束這趟路；主人交代的要回報。
func (b *companion) endTrip(done bool) {
	trip := b.trip
	b.trip = journey{}
	if trip.why == whyOrder {
		b.tripDone(trip, done)
	}
}

// npcNear 找出旁邊叫這個名稱的 NPC，沒有時是 0。
func (b *companion) npcNear(nameID string) int32 {
	for id, a := range b.actors {
		if a.called(nameID) && b.at.distance(a.at) <= dealRange {
			return id
		}
	}
	return 0
}

// whereis 是應該站在 at 的 NPC 現在的位置。看得到本人時以本人為準：
// 他可能走開了，或伺服器沒有放在資料寫的那一格。
func (b *companion) whereis(nameID string, at point) point {
	spot, best := at, int32(roamRange+1)
	for _, a := range b.actors {
		if d := a.at.distance(at); d < best && a.called(nameID) {
			spot, best = a.at, d
		}
	}
	return spot
}

// called 判斷這是不是叫 nameID 的 NPC。
func (a actor) called(nameID string) bool {
	name, _, _ := strings.Cut(a.name, "#") // 伺服器可以設定在名稱後面加上 NPC 編號
	return nameID != "" && !a.player && !a.monster && name == nameID
}

// ---------- 練功的地方 ----------

// herd 是一區裡的一種怪物，count 是平均有幾隻。
type herd struct {
	foe   *data.NpcTemplate
	count float64
}

// spot 是 blockSize 見方、會出現怪物的一區。
type spot struct {
	place // 左上角
	herds []herd
	open  float64 // 有幾成的格子能走
	floor []point // 每隔 floorGap 格看一格，裡面能走的那些
}

// winding 是在這一區走路要比直線多走幾倍：地監到處是牆，得一直繞。
func (s spot) winding() float64 {
	if s.open <= 0 {
		return 1
	}
	return min(max(0.8/s.open, 1), 4)
}

// fit 依地形重新估計每一區的怪物數量。
func (h *handbook) fit(maps *data.MapDataTable) {
	h.spots, h.spotAt = spotsOf(h.grounds, maps.IsPassablePoint)
}

// spotsOf 把怪物的出生範圍切成一區一區。伺服器只讓怪物出現在能走的格子上，
// 所以牆壁和海占掉的份量要分給其他區；walkable 是 nil 時當成都能走。
func spotsOf(grounds []ground, walkable func(mapID int16, x, y int32) bool) (spots []spot, index map[place]int) {
	index = map[place]int{}
	known := map[place]spot{} // 看過地形的區
	survey := func(at place) spot {
		s, ok := known[at]
		if !ok {
			s.place = at
			for x := range int32(blockSize) {
				for y := range int32(blockSize) {
					if cell := (point{at.at.x + x, at.at.y + y}); walkable == nil || walkable(at.mapID, cell.x, cell.y) {
						s.open++
						if x%floorGap == floorGap/2 && y%floorGap == floorGap/2 {
							s.floor = append(s.floor, cell)
						}
					}
				}
			}
			s.open /= blockSize * blockSize
			known[at] = s
		}
		return s
	}
	type piece struct {
		at    place
		cells float64
	}
	for _, g := range grounds {
		low, high := point{g.at.x - g.span.x, g.at.y - g.span.y}, point{g.at.x + g.span.x, g.at.y + g.span.y}
		var pieces []piece
		total := 0.0
		for x := low.x / blockSize * blockSize; x <= high.x; x += blockSize {
			for y := low.y / blockSize * blockSize; y <= high.y; y += blockSize {
				overlap := (min(high.x, x+blockSize-1) - max(low.x, x) + 1) * (min(high.y, y+blockSize-1) - max(low.y, y) + 1)
				at := place{g.mapID, point{x, y}}
				cells := float64(overlap) * survey(at).open
				pieces = append(pieces, piece{at, cells})
				total += cells
			}
		}
		for _, p := range pieces {
			if p.cells == 0 {
				continue
			}
			i, ok := index[p.at]
			if !ok {
				i = len(spots)
				index[p.at] = i
				spots = append(spots, survey(p.at))
			}
			spots[i].add(g.foe, float64(g.count)*p.cells/total)
		}
	}
	return spots, index
}

func (s *spot) add(foe *data.NpcTemplate, count float64) {
	for i := range s.herds {
		if s.herds[i].foe == foe {
			s.herds[i].count += count
			return
		}
	}
	s.herds = append(s.herds, herd{foe, count})
}

// census 是某一區最近看到幾隻怪物。
type census struct {
	count float64
	when  time.Time
}

// countHerds 數一數附近每一區看得到幾隻怪物，記下來給大家參考；只看得到一小部分的區不算。
func (b *companion) countHerds(now time.Time) {
	if b.crew.book == nil || now.Before(b.nextCount) || b.at == (point{}) {
		return
	}
	b.nextCount = now.Add(countEvery)
	seen := map[int]census{}
	low, high := point{b.at.x - inView, b.at.y - inView}, point{b.at.x + inView, b.at.y + inView}
	for x := low.x / blockSize * blockSize; x <= high.x; x += blockSize {
		for y := low.y / blockSize * blockSize; y <= high.y; y += blockSize {
			i, ok := b.crew.book.spotAt[place{b.mapID, point{x, y}}]
			part := float64((min(high.x, x+blockSize-1)-max(low.x, x)+1)*(min(high.y, y+blockSize-1)-max(low.y, y)+1)) / (blockSize * blockSize)
			if !ok || part < 0.35 {
				continue
			}
			count := 0.0
			for _, a := range b.actors {
				if a.monster && a.foe != nil && a.at.x/blockSize*blockSize == x && a.at.y/blockSize*blockSize == y {
					count++
				}
			}
			seen[i] = census{count / part, now}
		}
	}
	b.crew.counted(seen)
}

// counted 記下剛剛看到的各區有幾隻怪物。
func (c *crew) counted(seen map[int]census) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.census == nil {
		c.census = map[int]census{}
	}
	maps.Copy(c.census, seen)
}

// scouted 回傳「某一區現在比平常好多少」：剛有人看到很多怪的比較好，剛看過是空的、或已經有隊友要去的比較差。
func (c *crew) scouted(name string, now time.Time) func(int, spot) float64 {
	var seen map[int]census
	var busy map[int]int
	mine := -1 // 自己要去的那一區，不能算進去
	if bd := c.glimpse(); bd != nil {
		seen, busy = bd.census, bd.busy
		if me := bd.posts[name]; me != nil && me.bound(bd.when) {
			mine = me.hunting
		}
	} else {
		c.mu.Lock()
		seen, busy = maps.Clone(c.census), map[int]int{}
		for who, p := range c.posts {
			if who != name && p.bound(now) {
				busy[p.hunting]++
			}
		}
		c.mu.Unlock()
	}
	return func(i int, s spot) float64 {
		others := busy[i]
		if i == mine {
			others--
		}
		factor := 1 / (1 + 0.7*float64(others))
		n, ok := seen[i]
		if age := now.Sub(n.when); ok && age < regrow {
			usual := 0.0
			for _, h := range s.herds {
				usual += h.count
			}
			ratio := min(max((n.count+0.3)/(usual+0.3), 0.1), 2.5)
			factor *= 1 + (ratio-1)*(1-age.Seconds()/regrow.Seconds())
		}
		return factor
	}
}

// worth 是滿血時在這一區練功，平均每秒換到的好處；goal 決定什麼算好處。
// 會主動攻擊又打不贏的怪物越多，分數越低。
func (b *companion) worth(s spot, goal taste) float64 {
	const most = 12 // 同族最多算幾隻
	refill := b.roundTrip(place{s.mapID, point{s.at.x + blockSize/2, s.at.y + blockSize/2}})
	gained, spent, prey, risk := 0.0, 0.0, 0.0, 0.0
	group := make([]actor, 0, most) // 每一種怪物輪流用
	for _, h := range s.herds {
		group = append(group[:0], actor{foe: h.foe, hp: 100})
		for _, other := range s.herds { // 同族會來幫忙
			if kin(h.foe, other.foe) {
				for range min(int(other.count*kinShare+0.5), most-len(group)) {
					group = append(group, actor{foe: other.foe, hp: 100})
				}
			}
		}
		seconds, ok := b.effort(group, refill)
		if deadly := b.deadly(h.foe); deadly || !ok || b.avoids(h.foe, time.Now()) {
			switch {
			case deadly:
				risk += 2 * h.count
			case h.foe.Agro:
				risk += h.count / (1 + b.crowd) // 有隊友時不會一個人被圍
			}
			continue
		}
		reward := 0.0
		for _, a := range group {
			reward += goal(a.foe)
		}
		gained += h.count * reward
		spent += h.count * seconds
		prey += h.count
	}
	if prey < 0.5 || risk > 1 { // 待在這裡一定會遇到
		return 0
	}
	search := blockSize / 2 / math.Sqrt(prey) * b.stepEvery().Seconds() // 走到下一隻要的時間
	moving := blockSize * b.stepEvery().Seconds()                       // 清完這一區，還要走到下一區
	return gained / (spent + (prey*search+moving)*s.winding()) * prey / (prey + 4*risk)
}

// effort 是滿血時打倒這群怪物平均要花的時間，連同之後回復血量與魔力；ok 是 false 代表打不贏。
// refill 是去免費治療的地方來回要幾秒，沒有時是正無限大。
func (b *companion) effort(group []actor, refill float64) (seconds float64, ok bool) {
	recharge := 1.0 / 16
	if b.wis >= 17 {
		recharge = 3.0 / 16
	}
	mp, help := b.mp, 0.0
	if b.squadding() {
		help = b.squadHelp(squadStray)
	}
	defer func() { b.mp = mp }()
	best := math.Inf(1)
	for _, b.mp = range []int32{0, b.maxMP} { // 只用武器，或是放魔法
		if b.mp > 0 && !b.casts() || !(len(group) == 1 && b.practice(group[0].foe)) && !b.survives(group, int32(float64(b.maxHP)*b.shared(help)), help) {
			continue
		}
		fight, damage, _ := b.brawl(group)
		fight, damage = fight/(1+help), damage/(1+help)/b.shared(help)
		mana := 0.0
		for _, a := range group {
			if b.mp > 0 {
				mana += b.manaFor(a.foe)
			}
		}
		loot := 0.0
		for _, a := range group {
			loot += b.crew.book.coins[a.foe.NpcID]
		}
		rest := b.mend(damage, fight, loot) + mana/recharge
		if !math.IsInf(refill, 1) { // 血剩一半或沒魔力時回去補一次
			rest = min(rest, max(damage/(float64(b.maxHP)*0.5), mana/float64(max(b.maxMP, 1)))*refill)
		}
		best = min(best, fight+rest)
	}
	return best, !math.IsInf(best, 1)
}

// reward 是打倒一隻的好處，用經驗值計算：掉的錢與想要的裝備也算進去。
func (b *companion) reward(t *data.NpcTemplate) float64 {
	if t == nil {
		return 1
	}
	need := float64(expcalc.ForLevel(int(b.level)+1) - expcalc.ForLevel(int(b.level)))
	goal := float64(b.level) * 1500 // 這個等級大約想存多少錢買東西
	perGold := min(max(need/max(goal, 1), 0.02), 2)
	value := float64(t.Exp) + 0.5 + perGold*b.crew.book.loot[t.NpcID]
	if b.wish(t.NpcID) {
		value = value*20 + 200 // 主人交代要打的
	}
	return value
}

// huntTrip 挑一處值得去練功的地方：好處多、不用走太遠、剛剛沒去過。far 代表也考慮別的村莊與地監。
func (b *companion) huntTrip(far bool, now time.Time) (journey, bool) {
	limit := float64(nearby)
	if far {
		limit = farthest
	}
	return b.scout(limit, b.reward, func(spot) float64 { return 1 }, now)
}

// scout 在 limit 格以內挑一處練功的地方：goal 是看重什麼，suits 是這一區有多適合，1 代表剛好。
func (b *companion) scout(limit float64, goal taste, suits func(spot) float64, now time.Time) (journey, bool) {
	reached := b.outings(limit, now)
	best, bestValue, bestFrom, bestCost := -1, 0.0, 0, 0.0
	var bestAt point
	hazards := map[int]float64{}
	owner, known := b.crew.whereabouts(now)
	crowded, proven, promise := b.crew.scouted(b.charName, now), b.crew.proven(b.elite()), 0.0
	teaming := b.squadding()
	if teaming { // 要去的地方是全隊一起去，落後的人也算
		defer func(crowd float64) { b.crowd = crowd }(b.crowd)
		b.crowd = b.squadHelp(squadStray)
	}
	reach := int32(squadReach)
	if b.mentor {
		reach = mentorLeash
	}
	for i, s := range b.crew.book.spots {
		if !openMap(s.mapID) || teaming && !b.hunts(s.mapID, s.at, reach) {
			continue // 隊伍要常回村裡補水，不跑遠；落單的人也要待在附近才找得到隊伍
		}
		from, cost := nearest(reached, place{s.mapID, point{s.at.x + blockSize/2, s.at.y + blockSize/2}})
		if from < 0 || cost > limit || from > 0 && teaming && b.mapID == s.mapID && (b.mapID == cavernMap || b.mapID == fortressMap || b.delving) {
			continue // 大洞穴有些地方要穿過狄亞得要塞才到得了，走得到的怪物就夠打了
		}
		value := b.worth(s, goal)
		if value == 0 {
			continue
		}
		estimate := value
		if b.growing() {
			value = proven(s.place, value)
		}
		travel := cost * b.stepEvery().Seconds()
		value *= stayFor.Seconds() / (stayFor.Seconds() + travel) * (0.85 + 0.3*rand.Float64())
		if s.mapID == b.mapID {
			value *= 1 - detour*min(travel/patrolFor.Seconds(), 1) // 差不多好的地方由近到遠巡邏
		}
		value *= crowded(i, s) * suits(s)
		if known && s.mapID == owner.mapID && owner.at.distance(s.at) <= company {
			value *= 2 // 主人在附近，陪在他身邊比較重要
		}
		if value <= bestValue {
			continue
		}
		if _, done := hazards[from]; !done {
			hazards[from] = b.hazard(reached, from)
		}
		peril := hazards[from] + b.perils(s.mapID, reached[from].at, point{s.at.x + blockSize/2, s.at.y + blockSize/2})
		if value *= math.Exp(-peril); peril > mostPeril || value <= bestValue {
			continue
		}
		if at, ok := b.standIn(s, reached[from].at, now); ok {
			best, bestValue, bestFrom, bestCost, bestAt, promise = i, value, from, cost, at, estimate
		}
	}
	if best < 0 {
		return journey{}, false
	}
	to := place{b.crew.book.spots[best].mapID, bestAt}
	trip := b.tripFrom(reached, bestFrom, bestCost, to, 2, whyHunt, now)
	trip.spot, trip.promise, trip.score = best, promise, bestValue
	return trip, true
}

// standIn 在一區裡挑一格從 from 好走、最近也沒有人倒下的地方。
func (b *companion) standIn(s spot, from point, now time.Time) (point, bool) {
	for range 8 {
		at := point{s.at.x + rand.Int32N(blockSize), s.at.y + rand.Int32N(blockSize)}
		if b.crew.maps.IsPassablePoint(s.mapID, at.x, at.y) && b.crew.lands.joined(b.crew.maps, s.mapID, from, at) && now.After(b.noWay[place{s.mapID, at}]) && !b.crew.dangerous(s.mapID, at, b.level, now) && b.crew.direct(s.mapID, from, at) {
			return at, true
		}
	}
	return point{}, false
}

const (
	whyHunt  = "去練功"
	whyShop  = "去買東西"
	whyOwner = "去找你"
	whyOrder = "去你說的地方"
)

// bestSpot 是附近最適合自己的一區，沒有時 ok 是 false。
func (b *companion) bestSpot() (spot, bool) {
	best, bestValue := spot{}, 0.0
	for _, s := range b.crew.book.spots {
		if s.mapID == b.mapID && b.at.distance(s.at) <= nearby {
			if v := b.worth(s, b.reward); v > bestValue {
				best, bestValue = s, v
			}
		}
	}
	return best, bestValue > 0
}

// favorite 是這一區裡最值得打的怪物。
func (b *companion) favorite(s spot, goal taste) *data.NpcTemplate {
	return slices.MaxFunc(s.herds, func(p, q herd) int {
		value := func(h herd) float64 {
			if !b.practice(h.foe) && !b.survives([]actor{{foe: h.foe, hp: 100}}, b.maxHP, 0) {
				return 0
			}
			return h.count * goal(h.foe)
		}
		return cmp.Compare(value(p), value(q))
	}).foe
}

// ---------- 地名 ----------

// town 是一個村莊。
type town struct {
	Name  string     `yaml:"name"`
	ID    int32      `yaml:"id"`
	MapID int16      `yaml:"map_id"`
	Back  [][2]int32 `yaml:"return"`
}

func (t town) place() place { return place{t.MapID, point{t.Back[0][0], t.Back[0][1]}} }

// dungeons 是名稱只寫「幾樓」的地圖屬於哪個地監，編號從第一層開始往後算。
var dungeons = []struct {
	first, last int16
	name        string
}{
	{1, 2, "說話之島地監"}, {7, 13, "古魯丁地監"}, {19, 21, "妖精森林地監"}, {23, 24, "風木地監"},
	{25, 28, "銀騎士地監"}, {30, 33, "龍之谷地監"}, {35, 37, "龍之谷地監"}, {53, 56, "奇岩地監"},
	{59, 63, "海音地監"}, {72, 74, "水晶洞穴"}, {75, 82, "象牙塔"},
}

// placeName 是某個地方的說法：地監說哪一層，野外說離哪個村莊近。
func (h *handbook) placeName(p place) string {
	for _, d := range dungeons {
		if p.mapID >= d.first && p.mapID <= d.last {
			floor := p.mapID - d.first + 1
			if d.first == 35 {
				floor = p.mapID - 30 // 龍之谷地監 5 樓以上的地圖編號跳過 34
			}
			return d.name + " " + string(rune('0'+floor)) + " 樓"
		}
	}
	best, bestGap := "", int32(math.MaxInt32)
	for _, t := range h.towns {
		if gap := t.place().at.distance(p.at); t.MapID == p.mapID && gap < bestGap {
			best, bestGap = t.Name, gap
		}
	}
	if best != "" {
		return best
	}
	if name := h.mapNames[p.mapID]; name != "" {
		return name
	}
	return "別的地方"
}
