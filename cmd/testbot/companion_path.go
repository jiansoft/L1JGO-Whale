package main

import (
	"cmp"
	"maps"
	"math/bits"
	"slices"
	"sync"
	"time"

	"github.com/l1jgo/server/internal/net/packet"
)

// ============================================================
// 找路：整條路線一次算好再照著走，繞過牆壁、站著人或怪物的格子、
// 傳送點，以及會主動攻擊又打不贏的怪物。
// ============================================================

const (
	stepCost   = 10 // 走一步的代價；斜走多 1，路線才不會左右搖擺
	threatCost = 40 // 走進危險範圍的每一格多幾分，相當於寧可多繞四步
	threatNear = 8  // 主動怪看得到人的距離

	mostDetour  = 60              // 趕路時為了繞過別人，最多願意多走幾步
	crowdFar    = 20              // 目的地在這麼多格以內時，照旁邊站的人決定擠不擠得過去
	crowdRing   = 4               // 停下來的地方離目的地還有這麼多格時，是路上被擋住，不是大家圍著目的地
	detourSteps = 25              // 有人擋路或遇到危險時，只重算接下來的這幾步
	rethink     = 2 * time.Second // 附近有危險的怪物時，多久重看一次路

	padMin, padMax = 40, 250          // 只在起點與終點圍成的長方形再往外這幾格內找
	chartEvery     = 30 * time.Second // 放大範圍找路很花時間，隔這麼久才再找一次
)

// path 是一條算好的路線。
type path struct {
	goal  point
	reach int32
	at    point  // 走到這一格時，下一步是 steps[0]
	steps []byte // 剩下每一步的方向
	check time.Time
}

// leads 判斷這條路線還能不能用。目標稍微移動時，走近一點再重算。
func (p path) leads(at, goal point, reach int32) bool {
	return len(p.steps) > 0 && p.at == at && p.reach == reach && goal.distance(p.goal) <= int32(len(p.steps))/5
}

// walk 往 goal 走一步，走到 reach 格以內為止；到了或沒有路時 ok 是 false。
func (b *companion) walk(goal point, reach int32) (pkt *packet.Writer, wait time.Duration, ok bool) {
	if b.at.distance(goal) <= reach {
		return nil, 0, false
	}
	now := time.Now()
	taken := b.occupied()
	threats := b.threats(now)
	switch {
	case !b.path.leads(b.at, goal, reach):
		b.path = path{goal: goal, reach: reach, steps: b.route(goal, reach, taken, b.tolls(threats), now)}
	case taken[b.at.step(b.path.steps[0])], len(threats) > 0 && now.After(b.path.check):
		b.detour(taken, threats, now)
	}
	if now.After(b.path.check) {
		b.path.check = now.Add(rethink)
	}
	if len(b.path.steps) == 0 {
		return nil, 0, false
	}
	heading := b.path.steps[0]
	if next := b.at.step(heading); taken[next] && next != goal { // 窄路上站了人，等他走開
		aside, ok := b.sidestep(heading, taken)
		if !ok {
			return nil, thinkEvery, true
		}
		heading, b.path.steps = aside, nil // 走一步以後重新找路
	} else {
		b.path.steps = b.path.steps[1:]
	}
	b.at, b.heading = b.at.step(heading), heading
	b.path.at = b.at
	return b.stepPacket(), b.stepEvery(), true
}

// wedgeReach 是陷在牆裡時，最多往旁邊找幾格。
const wedgeReach = 3

// boxed 判斷 at 是不是在牆裡，往哪裡都走不出去。
func (b *companion) boxed(at point) bool {
	l := b.crew.lands.of(b.crew.maps, b.mapID)
	i := l.index(at)
	return i < 0 || l.ways[i] == 0
}

// cutOff 判斷自己是不是在走不出去的地方。瞬間移動的落點是隨機的，有時候會掉進山裡的空地。
func (b *companion) cutOff() bool {
	here := b.crew.lands.of(b.crew.maps, b.mapID).at(b.at)
	return here != 0 && b.crew.enclosed(isle{b.mapID, here})
}

// breakOut 離開走不出去的地方：有卷軸就用掉，沒有就等別人給或叫他出去；ok 是 false 代表現在沒有辦法。
func (b *companion) breakOut(now time.Time) (pkt *packet.Writer, wait time.Duration, ok bool) {
	if pkt := b.lendScroll(now); pkt != nil {
		return pkt, thinkEvery, true
	}
	if pkt := b.vanishFrom(now); pkt != nil {
		return pkt, 2 * time.Second, true
	}
	if pkt := b.enterValley(now); pkt != nil { // 12 級以下還有隱藏之谷的卷軸
		b.trip = journey{}
		return pkt, 2 * time.Second, true
	}
	b.awaitCall(now) // 同血盟的王族可以呼喚他出去
	return b.collect(now)
}

// vanishFrom 用卷軸離開這裡；沒有卷軸或剛用過時是 nil。
func (b *companion) vanishFrom(now time.Time) *packet.Writer {
	if now.Before(b.nextVanish) || !b.mayEscape() {
		return nil
	}
	pkt := b.vanish()
	if pkt != nil {
		b.nextVanish, b.trip = now.Add(10*time.Second), journey{}
	}
	return pkt
}

// lendScroll 把多的一張卷軸放在旁邊的人腳邊，他也出不去，身上又一張都沒有；沒有這樣的人，或自己只剩一張時是 nil。
func (b *companion) lendScroll(now time.Time) *packet.Writer {
	spare, blink, useful := b.find(homeScrollID), int32(0), []int32{homeScrollID, ivoryHomeID}
	if b.crew.maps.GetInfo(b.mapID).Teleportable {
		blink = b.count(teleportScrollID)
		spare, useful = cmp.Or(b.find(teleportScrollID), spare), append(useful, teleportScrollID, ivoryTeleportID)
	}
	if blink+b.count(homeScrollID) < 2 {
		return nil
	}
	for name, p := range b.nearby(almsReach) {
		escapes := slices.ContainsFunc(useful, func(id int32) bool { return p.stock[id] > 0 })
		if p.trapped && !escapes && b.crew.leaveFor(name, place{b.mapID, b.at}, now) {
			return b.putDown(spare, 1)
		}
	}
	return nil
}

// unwedge 離開牆裡：有一步和伺服器對不上時會走進牆裡，照地圖資料就再也找不到路，一直站著不動。
// 先用卷軸回村；沒有卷軸就走回旁邊最近、走得到村莊的地方。伺服器和 Java 一樣相信客戶端，不會擋；關著的門還是不能穿。
func (b *companion) unwedge(now time.Time) (pkt *packet.Writer, wait time.Duration, ok bool) {
	if b.crew.maps == nil || b.crew.book == nil || b.crew.maps.GetInfo(b.mapID) == nil {
		return nil, 0, false
	}
	if b.trapped = b.cutOff(); b.trapped {
		return b.breakOut(now)
	}
	halfway := len(b.wayOut) > 0 && b.wayAt == (place{b.mapID, b.at}) // 走到一半，旁邊可能只是一小塊封閉的空地
	boxed := b.boxed(b.at)
	if !halfway && !boxed {
		return nil, 0, false
	}
	taken := b.occupied() // 站了人或 NPC 的格子伺服器會擋
	if halfway && !taken[b.at.step(b.wayOut[0])] {
		return b.squeeze(b.wayOut)
	}
	if !boxed {
		return nil, 0, false
	}
	if scroll := b.townScroll(); scroll != 0 && b.mayEscape() && !now.Before(b.nextHome) {
		b.nextHome, b.trip = now.Add(shopStop), journey{}
		return useItem(scroll), 2 * time.Second, true
	}
	town := b.nearestTown()
	out := func(at point) bool {
		return !b.boxed(at) && b.crew.maps.IsPassablePoint(b.mapID, at.x, at.y) && (town.mapID != b.mapID || b.crew.lands.joined(b.crew.maps, b.mapID, at, town.at))
	}
	type step struct {
		at  point
		way []byte
	}
	seen, ring := map[point]bool{b.at: true}, []step{{at: b.at}}
	for range wedgeReach {
		var next []step
		for _, s := range ring {
			for h := range byte(8) {
				to := s.at.step(h)
				if seen[to] || taken[to] || b.crew.book.portals[b.mapID][to] || slices.ContainsFunc(b.crew.book.seams[b.mapID][s.at], func(w *bulwark) bool { return w.parts(s.at, to) }) {
					continue
				}
				seen[to] = true
				way := append(slices.Clone(s.way), h)
				if out(to) {
					return b.squeeze(way)
				}
				next = append(next, step{to, way})
			}
		}
		ring = next
	}
	b.trapped = true // 旁邊都是牆
	return b.breakOut(now)
}

// squeeze 照 way 走一步，剩下的下次再走。
func (b *companion) squeeze(way []byte) (*packet.Writer, time.Duration, bool) {
	b.at, b.heading, b.path = b.at.step(way[0]), way[0], path{}
	b.wayOut, b.wayAt = way[1:], place{b.mapID, b.at}
	return b.stepPacket(), b.stepEvery(), true
}

// stepPacket 是走到 b.at 那一步的封包。
func (b *companion) stepPacket() *packet.Writer {
	w := packet.NewWriterWithOpcode(packet.C_OPCODE_MOVE)
	w.WriteH(uint16(b.at.x))
	w.WriteH(uint16(b.at.y))
	w.WriteC(b.heading ^ 0x49)
	return w
}

// trek 是走到 goal 旁邊實際要幾步；ok 是 false 代表走不到。
func (b *companion) trek(goal point) (steps int, ok bool) {
	way := findPath(b.at, goal, 1, b.opening(goal, nil), noToll)
	return len(way), walked(b.at, way).distance(goal) <= 1
}

// detour 重新算接下來的一小段，接回原本的路線；接不回去就整條重算。
func (b *companion) detour(taken map[point]bool, threats []point, now time.Time) {
	open, extra := b.opening(b.path.goal, taken), b.tolls(threats)
	at := b.at
	for i, h := range b.path.steps {
		at = at.step(h)
		if i+1 < min(detourSteps, len(b.path.steps)) || taken[at] {
			continue
		}
		around := findPath(b.at, at, 0, open, extra)
		if len(around) == 0 || walked(b.at, around) != at {
			break
		}
		b.path.steps = append(around, b.path.steps[i+1:]...)
		return
	}
	b.path.steps = b.route(b.path.goal, b.path.reach, taken, extra, now)
}

// route 找出走到 goal 的整條路。中間隔著很長的牆時，附近這一塊裡找不到路；
// 趕路時會把範圍放大再找一次，追怪物時不繞那麼遠。
func (b *companion) route(goal point, reach int32, taken map[point]bool, extra toll, now time.Time) []byte {
	open := b.opening(goal, taken)
	steps := findPath(b.at, goal, reach, open, extra)
	if b.trip.why != "" && b.trip.bound == goal && len(taken) > 0 {
		short := walked(b.at, steps).distance(goal) - reach // 停下來的地方還差幾格
		arrives := short <= 0
		blocked := !arrives && (b.at.distance(goal) > crowdFar || short > crowdRing)
		if blocked || arrives && len(steps) > int(b.at.distance(goal))+mostDetour { // 窄路上剛好站了人：走到那裡時他們早就走開了，不要為此繞遠路
			direct := findPath(b.at, goal, reach, b.opening(goal, nil), extra)
			if walked(b.at, direct).distance(goal) <= reach && (!arrives || len(steps) > len(direct)+mostDetour) {
				return direct
			}
		}
	}
	if b.trip.why == "" || b.trip.bound != goal || walked(b.at, steps).distance(goal) <= reach {
		return steps
	}
	if old := b.path; old.at == b.at && old.goal == goal && len(old.steps) > 0 && walked(b.at, old.steps).distance(goal) <= reach { // 本來就在繞遠路，只是前面站了人：等他走開，不要又走回牆邊
		return old.steps
	}
	if now.Before(b.nextChart) || !b.crew.borders(stretch{place{b.mapID, b.at}, goal}, reach) {
		return steps
	}
	b.nextChart = now.Add(chartEvery)
	long := findPathWithin(b.at, goal, reach, padMax, open, extra)
	if walked(b.at, long).distance(goal) > reach {
		return steps
	}
	if direct := findPath(b.at, goal, reach, b.opening(goal, nil), extra); len(taken) > 0 && walked(b.at, direct).distance(goal) <= reach && len(long) > len(direct)+mostDetour {
		return direct // 薄薄的牆只隔幾格，缺口剛好站了人
	}
	b.trip.left, b.trip.wasted = 0, 0
	if by := now.Add(time.Duration(len(long)*3/2)*b.stepEvery() + time.Minute); by.After(b.trip.by) {
		b.trip.by = by
	}
	return long
}

// roundabout 判斷是不是正繞遠路去找隊長：直線距離很近，中間卻隔著牆。
func (b *companion) roundabout() bool {
	return b.trip.why == whySquad && b.path.goal == b.trip.bound && len(b.path.steps) > 2*rescueRange
}

// walked 是照著 steps 走完會到的地方。
func walked(at point, steps []byte) point {
	for _, h := range steps {
		at = at.step(h)
	}
	return at
}

// occupied 是畫面內站著人或怪物的格子。
func (b *companion) occupied() map[point]bool {
	taken := make(map[point]bool, len(b.actors))
	for _, a := range b.actors {
		taken[a.at] = true
	}
	return taken
}

// threats 是走路時該繞開的地方：會主動攻擊又打不贏的怪物，以及最近有隊友倒下的地點。
func (b *companion) threats(now time.Time) []point {
	var spots []point
	for id, a := range b.actors {
		if id != b.target && a.monster && a.foe != nil && a.foe.Agro && !b.winnable(id, now) {
			spots = append(spots, a.at)
		}
	}
	return append(spots, b.crew.dangersNear(b.mapID, b.at, b.level, now)...)
}

func avoiding(threats []point) toll {
	return func(at point, _ byte) int32 {
		if slices.ContainsFunc(threats, func(t point) bool { return t.distance(at) <= threatNear }) {
			return threatCost
		}
		return 0
	}
}

// opening 回傳「從某一格往某個方向走不走得過去」。踩到傳送點就會被送走，所以除非目的地就是它，否則繞開；
// 傳送點常常在地圖資料裡標成不能走，但伺服器先看傳送點才看地形，所以踩得上去。
func (b *companion) opening(goal point, taken map[point]bool) func(point, byte) bool {
	return b.openingOn(b.mapID, goal, taken)
}

// sieve 記住一些格子，用來很快判斷某一格「一定不在裡面」；說在裡面時不一定真的在，要再查一次。
// 找一次路要看幾千格，幾乎每一格都不特別，不用每次都查好幾張表。
type sieve struct {
	bits  []uint64
	shift uint8
}

// newSieve 準備放 n 格的空間；每一格至少分到 32 個位元，看錯的機會在百分之三以內。
func newSieve(n int) *sieve {
	width := max(bits.Len(uint(n))+5, 6)
	return &sieve{make([]uint64, 1<<(width-6)), uint8(32 - width)}
}

// hash 是這一格用第幾個位元；相鄰的格子也會散開。
func (s *sieve) hash(p point) uint32 {
	h := uint32(p.x)*2654435769 ^ uint32(p.y)*2246822519
	h = (h ^ h>>15) * 2869860233
	return (h ^ h>>13) * 3266489917 >> s.shift
}

func (s *sieve) add(p point) {
	h := s.hash(p)
	s.bits[h/64] |= 1 << (h % 64)
}

func (s *sieve) has(p point) bool {
	h := s.hash(p)
	return s.bits[h/64]>>(h%64)&1 != 0
}

// flag 整理出每張地圖特別的格子，讓 openingOn 大多時候不用查表。
func (h *handbook) flag() {
	cells := map[int16][]point{}
	for id, m := range h.portals {
		cells[id] = slices.AppendSeq(cells[id], maps.Keys(m))
	}
	for id, m := range h.cracks {
		cells[id] = slices.AppendSeq(cells[id], maps.Keys(m))
	}
	for id, m := range h.seams {
		cells[id] = slices.AppendSeq(cells[id], maps.Keys(m))
	}
	h.odd = map[int16]*sieve{}
	for id, all := range cells {
		h.odd[id] = newSieve(len(all))
		for _, p := range all {
			h.odd[id].add(p)
		}
	}
}

// openingOn 和 opening 相同，但可以是別的地圖。
func (b *companion) openingOn(mapID int16, goal point, taken map[point]bool) func(point, byte) bool {
	var portals map[point]bool
	var seams map[point][]*bulwark
	var cracks map[point]bool
	var odd *sieve
	if b.crew.book != nil {
		odd = b.crew.book.odd[mapID]
		portals, seams = b.crew.book.portals[mapID], b.crew.book.seams[mapID]
		if b.sieging {
			cracks = b.crew.book.cracks[mapID]
		}
	}
	terrain := b.crew.lands.of(b.crew.maps, mapID)
	crowd := newSieve(len(taken))
	for p := range taken {
		crowd.add(p)
	}
	return func(from point, h byte) bool {
		to := from.step(h)
		if to == goal && portals[to] {
			return true
		}
		if !terrain.open(from, h) || crowd.has(to) && taken[to] {
			return false
		}
		if odd != nil && !odd.has(to) && !odd.has(from) {
			return true
		}
		if portals[to] || cracks[to] {
			return false
		}
		for _, w := range seams[from] { // 關著的城門
			if !w.open.Load() && w.parts(from, to) {
				return false
			}
		}
		return true
	}
}

// findPath 用 A* 找出從 from 走到 goal 的 reach 格以內的路線，回傳每一步的方向。
// 走不到時回傳到最近處的路線；已經到了或無法更靠近時是空的。
func findPath(from, goal point, reach int32, open func(from point, heading byte) bool, extra toll) []byte {
	return findPathWithin(from, goal, reach, min(max(from.distance(goal)/2, padMin), padMax), open, extra)
}

// pathNode 是等著往外看的一格，以及從起點走到這裡的代價加 1。
type pathNode struct {
	at   point
	cost int32
	next int32 // 同一層裡比它早放的那一格是 nodes 的第 next-1 個，0 代表沒有了
}

// pathScratch 是找一次路要用的暫存空間。六千隻一直在找路，用完放回去給下一次用。
type pathScratch struct {
	costs []int32    // 從起點走到每一格的代價加 1，0 代表還沒走到
	came  []byte     // 走進每一格的方向；沒走到的格子留著上一次的值，不可以看
	nodes []pathNode // 放過的每一格，所有的層共用，才不會每一層各留一塊空間
	tops  []int32    // 第 i 層（預估總代價為 base+i）最後放的那一格是 nodes 的第 tops[i]-1 個
}

// wideCells 是超過幾格就算大範圍。大範圍的一份有好幾 MB，又很少用到；
// sync.Pool 會替每個核心各留兩份，所以另外放，最多只留幾份。
const wideCells = 1 << 16

var (
	pathScratches = sync.Pool{New: func() any { return new(pathScratch) }}
	wideScratch   = make(chan *pathScratch, 4)
)

// borrowScratch 拿一份夠找 cells 格的暫存空間，用完要呼叫 giveBack。
func borrowScratch(cells int) *pathScratch {
	var s *pathScratch
	if cells <= wideCells {
		s = pathScratches.Get().(*pathScratch)
	} else {
		select {
		case s = <-wideScratch:
		default:
			s = new(pathScratch)
		}
	}
	s.reset(cells)
	return s
}

func (s *pathScratch) giveBack() {
	if cap(s.costs) <= wideCells {
		pathScratches.Put(s)
		return
	}
	select {
	case wideScratch <- s:
	default: // 已經留夠了
	}
}

// reset 準備好 cells 格的空間，每一格都還沒走到，也沒有等著看的格子。
func (s *pathScratch) reset(cells int) {
	if cap(s.costs) < cells {
		s.costs, s.came = make([]int32, cells), make([]byte, cells)
	}
	s.costs, s.came, s.nodes, s.tops = s.costs[:cells], s.came[:cells], s.nodes[:0], s.tops[:0]
	clear(s.costs)
}

// push 把代價是 cost 的 at 放進第 layer 層。
func (s *pathScratch) push(layer int, at point, cost int32) {
	for len(s.tops) <= layer {
		s.tops = append(s.tops, 0)
	}
	s.nodes = append(s.nodes, pathNode{at, cost, s.tops[layer]})
	s.tops[layer] = int32(len(s.nodes))
}

// pop 拿出第 layer 層最後放的那一格。
func (s *pathScratch) pop(layer int) (n pathNode, ok bool) {
	if s.tops[layer] == 0 {
		return pathNode{}, false
	}
	n = s.nodes[s.tops[layer]-1]
	s.tops[layer] = n.next
	return n, true
}

// findPathWithin 和 findPath 一樣，但由呼叫端決定長方形要往外幾格。
func findPathWithin(from, goal point, reach, pad int32, open func(from point, heading byte) bool, extra toll) []byte {
	if from.distance(goal) <= reach {
		return nil
	}
	low := point{min(from.x, goal.x) - pad, min(from.y, goal.y) - pad}
	w, h := max(from.x, goal.x)+pad-low.x+1, max(from.y, goal.y)+pad-low.y+1
	cell := func(p point) int32 { return (p.x-low.x)*h + p.y - low.y }
	left := func(p point) int32 { // 至少還要的代價
		dx, dy := max(p.x-goal.x, goal.x-p.x), max(p.y-goal.y, goal.y-p.y)
		return stepCost*max(max(dx, dy)-reach, 0) + max(min(dx, dy)-reach, 0)
	}
	scratch := borrowScratch(int(w * h))
	defer scratch.giveBack()
	costs, came := scratch.costs, scratch.came
	base := left(from)
	scratch.push(0, from, 1)
	costs[cell(from)] = 1
	nearest, best := from, base
search:
	for i := 0; i < len(scratch.tops); i++ {
		for {
			n, ok := scratch.pop(i) // 後放的先看，沿著同一個方向往前
			if !ok {
				break
			}
			if n.cost > costs[cell(n.at)] {
				continue // 後來找到更短的走法
			}
			if togo := left(n.at); togo < best {
				nearest, best = n.at, togo
				if togo == 0 {
					break search
				}
			}
			toward := n.at.headingTo(goal)
			for turn := range byte(8) { // 正對目標的方向最後放，最先看
				heading := (toward + 7 - turn) % 8
				next := n.at.step(heading)
				if next.x < low.x || next.y < low.y || next.x >= low.x+w || next.y >= low.y+h || !open(n.at, heading) {
					continue
				}
				cost := n.cost + stepCost + int32(heading%2) + extra(next, heading)
				if old := costs[cell(next)]; old != 0 && old <= cost {
					continue
				}
				costs[cell(next)], came[cell(next)] = cost, heading
				scratch.push(int(cost-1+left(next)-base), next, cost)
			}
		}
	}
	var steps []byte
	for at := nearest; at != from; at = at.step((came[cell(at)] + 4) % 8) {
		steps = append(steps, came[cell(at)])
	}
	slices.Reverse(steps)
	return steps
}
