package main

import (
	"cmp"
	"encoding/json"
	"fmt"

	maps2 "maps"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/net/packet"
)

// ============================================================
// 攻城：開戰後盟主挑一座城，帶等級夠的盟員打破城門、打倒守護塔，盟主再去摸皇冠。
// 沒有主人的城直接打；有主人的要先在旗子外面集合，由盟主宣戰。占領後留下來守到結束。
// ============================================================

const (
	declareLevel = 25  // 盟主幾級才能宣布攻城戰（伺服器的規則）
	siegeLevel   = 15  // 盟員幾級才參加
	siegeLeast   = 3   // 至少幾個人才去，太少打不破城門
	siegeCrowd   = 100 // 一個血盟最多去幾個，再多城裡站不下

	planEvery    = 3 * time.Second
	musterReach  = 6               // 離集合點幾格內算到了
	musterFor    = 3 * time.Minute // 盟主到了之後，最多等大家多久
	declareWait  = 8 * time.Second // 宣戰後多久沒有消息就再試
	declareTries = 3
	avoidFor     = 15 * time.Minute // 打不成的城，多久之後再考慮
	lostFor      = 30 * time.Second // 找不到路過去時，先去忙別的多久
	musterGap    = 12               // 集合點離旗子幾步
	surveyEvery  = 30 * time.Second // 多久重算一次走到塔要過哪些城門
	surveyStray  = 12               // 離上次算的地方幾格就重算
	surveyPad    = 80
	wallEvery    = time.Minute // 多久看一次自己是不是被關在城牆裡

	guardRing   = 4  // 守城時站在塔的幾格內
	guardSight  = 12 // 守城時幾格內的外人要趕走
	brawlSight  = 3  // 攻城時幾格內的敵人先打
	lordBehind  = 7  // 有人守的城，塔倒下之前盟主留在幾格外
	towerSight  = 8
	freshOwner  = 5 * time.Second
	whySiege    = "攻城"
	someoneElse = "？" // 城堡被占領了，但不知道是誰

	doorOpen, doorShut, doorDown = 28, 29, 37

	eventWarBegin, eventWarEnd, eventWarOn, eventWarLead, eventWarTaken = 0, 1, 2, 3, 4
	warDeclared, warSurrendered, warCeased                              = 1, 2, 3

	towerNpcID, mainTowerNpcID, crownNpcID = 81111, 81189, 81125
)

// bulwark 是一道城門。關著的時候過不去，打倒或打開才能通行；大家看到的狀況是共用的。
type bulwark struct {
	at          point
	slant       int // 0 是「/」：擋住南北；1 是「\」：擋住東西
	left, right int32
	hp          int32 // 0 是打不壞的
	keeper      int32 // 哪個守門人管的
	open        atomic.Bool
}

// parts 判斷 from 和 to 是不是在門的兩邊。
func (w *bulwark) parts(from, to point) bool {
	near := func(v int32) bool { return v >= w.left && v <= w.right }
	if w.slant == 0 {
		return min(from.y, to.y) == w.at.y && max(from.y, to.y) == w.at.y+1 && (near(from.x) || near(to.x))
	}
	return min(from.x, to.x) == w.at.x-1 && max(from.x, to.x) == w.at.x && (near(from.y) || near(to.y))
}

// seal 把城門和城牆之間的窄縫也當成門的一部分：城門只封住四格，開口卻常常寬個一兩格，不能從旁邊鑽過去。
func (w *bulwark) seal(maps *data.MapDataTable, mapID int16) {
	const narrow = 2
	open := func(v int32) bool { // 不管門的話，這一格過不過得去
		if w.slant == 0 {
			return maps.IsPassableIgnoreOccupant(mapID, v, w.at.y, 4) && maps.IsPassableIgnoreOccupant(mapID, v, w.at.y+1, 0)
		}
		return maps.IsPassableIgnoreOccupant(mapID, w.at.x-1, v, 2) && maps.IsPassableIgnoreOccupant(mapID, w.at.x, v, 6)
	}
	slit := func(from, step int32) int32 {
		for k := range int32(narrow + 1) {
			if !open(from + step*(k+1)) {
				return step * k
			}
		}
		return 0 // 旁邊是空地，不是縫
	}
	w.left += slit(w.left, -1)
	w.right += slit(w.right, 1)
}

// squeezed 判斷這一格是不是只有一格寬的縫，例如城牆和塔樓之間；攻城時不從那裡鑽進去。
func squeezed(maps *data.MapDataTable, mapID int16, at point) bool {
	free := func(heading int) bool { return maps.IsPassableIgnoreOccupant(mapID, at.x, at.y, heading) }
	return !free(0) && !free(4) && (free(2) || free(6)) || !free(2) && !free(6) && (free(0) || free(4))
}

// stronghold 是一座城堡的地形。
type stronghold struct {
	name      string
	id        int32
	mapID     int16
	low, high point // 旗子圍起來的範圍
	tower     point
	subs      []point // 要先打倒三座的子塔，只有亞丁城有
	muster    point   // 旗子外面集合的地方
	inner     int16   // 城裡面是哪張地圖
	tough     bool    // 只有很強的血盟打得進去
	gates     []*bulwark
	posts     [][]point // 守每一道城門時站的地方，和 gates 同樣順序
}

// holds 判斷這個位置是不是在旗子裡面。
func (h *stronghold) holds(mapID int16, at point) bool {
	return mapID == h.mapID && at.x >= h.low.x && at.x <= h.high.x && at.y >= h.low.y && at.y <= h.high.y
}

// fortify 讀取城堡與城門，並找出從外面走到塔的路。
func (h *handbook) fortify(maps *data.MapDataTable) error {
	castles, err := data.LoadCastleTable("data/yaml/castles.yaml")
	if err != nil {
		return fmt.Errorf("載入城堡: %w", err)
	}
	h.seams = map[int16]map[point][]*bulwark{}
	h.bulwarks = map[place]*bulwark{}
	h.cracks = map[int16]map[point]bool{}
	for _, c := range castles.All() {
		if h.cracks[c.WarArea.Map] == nil {
			h.cracks[c.WarArea.Map] = map[point]bool{}
		}
		for x := c.WarArea.X1; x <= c.WarArea.X2; x++ {
			for y := c.WarArea.Y1; y <= c.WarArea.Y2; y++ {
				if squeezed(maps, c.WarArea.Map, point{x, y}) {
					h.cracks[c.WarArea.Map][point{x, y}] = true
				}
			}
		}
	}
	for _, d := range h.doors.Spawns() {
		gfx := h.doors.GetGfx(d.GfxID)
		if gfx == nil || castles.GetCastleIDByArea(d.X, d.Y, d.MapID) == 0 {
			continue
		}
		w := &bulwark{at: point{d.X, d.Y}, slant: gfx.Direction, hp: d.HP, keeper: d.Keeper}
		middle := d.X
		if w.slant != 0 {
			middle = d.Y
		}
		w.left, w.right = middle+int32(gfx.LeftEdgeOffset), middle+int32(gfx.RightEdgeOffset)
		w.seal(maps, d.MapID)
		w.open.Store(d.IsOpening)
		h.bulwarks[place{d.MapID, w.at}] = w
		if h.seams[d.MapID] == nil {
			h.seams[d.MapID] = map[point][]*bulwark{}
		}
		for v := w.left - 1; v <= w.right+1; v++ { // 門兩邊的格子
			sides := [2]point{{v, d.Y}, {v, d.Y + 1}}
			if w.slant != 0 {
				sides = [2]point{{d.X, v}, {d.X - 1, v}}
			}
			for _, p := range sides {
				h.seams[d.MapID][p] = append(h.seams[d.MapID][p], w)
			}
		}
	}
	for _, c := range castles.All() {
		hold := &stronghold{
			id: c.ID, name: c.Name, mapID: c.WarArea.Map, inner: c.InnerMap, tower: point{c.Tower.X, c.Tower.Y},
			low: point{c.WarArea.X1, c.WarArea.Y1}, high: point{c.WarArea.X2, c.WarArea.Y2},
		}
		for _, sub := range c.SubTowers {
			hold.subs = append(hold.subs, point{sub.X, sub.Y})
		}
		hold.tough = len(hold.subs) > 0 || slices.ContainsFunc(h.grounds, func(g ground) bool { return g.foe.Agro && hold.holds(g.mapID, g.at) })
		if h.breach(hold, c, maps) {
			h.sift(hold, maps)
			h.holds = append(h.holds, hold)
		}
	}
	slices.SortFunc(h.holds, func(p, q *stronghold) int { return int(p.id - q.id) })
	h.flag()
	return nil
}

// breach 找出從外面走到塔的路，記下集合點與路上要打破的城門；走不到時是 false。
func (h *handbook) breach(hold *stronghold, c *data.CastleConfig, maps *data.MapDataTable) bool {
	var starts []point
	for _, t := range h.towns {
		if t.ID == c.GetbackTown && t.MapID == hold.mapID {
			starts = append(starts, t.place().at)
		}
	}
	for _, p := range c.Getback {
		if p.Map == hold.mapID {
			starts = append(starts, point{p.X, p.Y})
		}
	}
	for _, g := range h.gates {
		if g.toMap == hold.mapID && !hold.holds(g.toMap, g.to) {
			starts = append(starts, g.to)
		}
	}
	slices.SortStableFunc(starts, func(p, q point) int { return int(p.distance(hold.tower) - q.distance(hold.tower)) })
	for _, from := range starts[:min(len(starts), 6)] {
		way, gates, ok := h.wayIn(maps, hold.mapID, from, hold.tower, padMax)
		if !ok {
			continue
		}
		at, trail := from, []point{from}
		hold.muster, hold.gates = point{}, gates
		for _, heading := range way {
			if at = at.step(heading); hold.muster == (point{}) && hold.holds(hold.mapID, at) {
				hold.muster = trail[max(len(trail)-musterGap, 0)]
			}
			trail = append(trail, at)
		}
		h.stations(hold, maps, from, way)
		return hold.muster != point{}
	}
	return false
}

// sift 從一格寬的縫裡，只留下會繞過城門、從外面直通塔的那些；其他的只是窄路，例如海音城外的小徑，照常可以走。
func (h *handbook) sift(hold *stronghold, maps *data.MapDataTable) {
	const margin = 40 // 連城外一起看，才知道哪些地方本來就相通
	low, high := point{hold.low.x - margin, hold.low.y - margin}, point{hold.high.x + margin, hold.high.y + margin}
	width := high.x - low.x + 1
	index := func(p point) int { return int((p.y-low.y)*width + p.x - low.x) }
	cell := func(i int) point { return point{low.x + int32(i)%width, low.y + int32(i)/width} }
	crack := func(p point) bool { return h.cracks[hold.mapID][p] }
	group := make([]int, int(width*(high.y-low.y+1))) // 走得通的格子是同一群
	for i := range group {
		group[i] = i
	}
	find := func(i int) int {
		for group[i] != i {
			group[i] = group[group[i]]
			i = group[i]
		}
		return i
	}
	bridges := map[int][]int{} // 一段縫 → 兩端是哪些地方
	var ends [][2]int
	for i := range group {
		p := cell(i)
		for heading := range byte(8) {
			to := p.step(heading)
			if to.x < low.x || to.x > high.x || to.y < low.y || to.y > high.y || !maps.IsPassableIgnoreOccupant(hold.mapID, p.x, p.y, int(heading)) ||
				slices.ContainsFunc(h.seams[hold.mapID][p], func(w *bulwark) bool { return !w.open.Load() && w.parts(p, to) }) {
				continue
			}
			switch j := index(to); {
			case crack(p) == crack(to):
				group[find(i)] = find(j)
			case crack(p):
				ends = append(ends, [2]int{i, j})
			default:
				ends = append(ends, [2]int{j, i})
			}
		}
	}
	for _, e := range ends {
		bridges[find(e[0])] = append(bridges[find(e[0])], e[1])
	}
	tower, outer := index(hold.tower), index(hold.muster)
	banned := map[int]bool{}
	for _, gap := range slices.Sorted(maps2.Keys(bridges)) {
		touches := func(side int) bool {
			return slices.ContainsFunc(bridges[gap], func(i int) bool { return find(i) == find(side) })
		}
		if find(tower) != find(outer) && touches(tower) && touches(outer) {
			banned[gap] = true
			continue
		}
		for _, i := range bridges[gap] {
			group[find(i)] = find(gap)
		}
	}
	for i := range group {
		if p := cell(i); crack(p) && !banned[find(i)] {
			delete(h.cracks[hold.mapID], p)
		}
	}
}

const (
	gateCost  = 1500 // 打破一道城門很花時間，寧可繞三百步；城門兩邊的格子各算一次
	crackCost = 5000
)

// wayIn 找出從 from 走到 to 的路，以及路上要依序打破的城門。開著的門直接走，打不壞又關著的門過不去。
func (h *handbook) wayIn(maps *data.MapDataTable, mapID int16, from, to point, pad int32) (way []byte, gates []*bulwark, ok bool) {
	shut := func(w *bulwark) bool { return !w.open.Load() }
	way = findPathWithin(from, to, 1, pad, func(at point, heading byte) bool {
		next := at.step(heading)
		for _, w := range h.seams[mapID][at] {
			if w.hp <= 1 && shut(w) && w.parts(at, next) {
				return false
			}
		}
		return !h.portals[mapID][next] && maps.IsPassableIgnoreOccupant(mapID, at.x, at.y, int(heading))
	}, func(at point, _ byte) int32 {
		switch {
		case h.cracks[mapID][at]:
			return crackCost
		case slices.ContainsFunc(h.seams[mapID][at], shut):
			return gateCost
		}
		return 0
	})
	at := from
	for _, heading := range way {
		next := at.step(heading)
		for _, w := range h.seams[mapID][at] {
			if shut(w) && w.parts(at, next) && !slices.Contains(gates, w) {
				gates = append(gates, w)
			}
		}
		at = next
	}
	return way, gates, at.distance(to) <= 1
}

func (h *handbook) hold(id int32) *stronghold {
	if i := slices.IndexFunc(h.holds, func(s *stronghold) bool { return s.id == id }); i >= 0 {
		return h.holds[i]
	}
	return nil
}

// shutGates 把城堡裡的城門都當成修好、關上了：開戰、換城主與攻城結束時伺服器都會修。
func (c *crew) shutGates(id int32) {
	hold := c.book.hold(id)
	if hold == nil {
		return
	}
	for at, w := range c.book.bulwarks {
		if w.hp > 1 && hold.holds(at.mapID, w.at) {
			c.war.move(w, false)
		}
	}
}

// ---------- 大家共用的戰況 ----------

// battle 是一座城的戰況。
type battle struct {
	on      bool
	owner   string // 城主血盟；空的代表沒有主人
	ownerAt time.Time
	next    time.Time // 下次什麼時候開戰；還沒問到時是零值
}

// campaign 是一個血盟正在打或正在守哪一座城。
type campaign struct {
	enemy    string // 要宣戰的對象；空的代表不用宣戰
	castle   int32
	declared bool
	defend   bool
	muster   bool // 要先到旗子外面集合
	since    time.Time
	arrived  time.Time // 盟主什麼時候到集合點的
	asked    time.Time
	asks     int
}

// warroom 是攻城的共用資料；零值就能用。
type warroom struct {
	mu        sync.Mutex
	picking   sync.Mutex // 盟主一次一個挑城；同時挑會看到同一份人數，全擠到同一座
	battles   map[int32]battle
	campaigns map[string]campaign              // 血盟 → 目標
	avoid     map[string]map[int32]time.Time   // 血盟 → 城堡 → 這個時間之前不考慮
	raging    atomic.Bool                      // 有沒有城堡正在攻城
	turn      atomic.Int64                     // 城門開關過幾次
	realms    atomic.Pointer[map[string]realm] // 血盟 → 他們的城堡

	told      []tiding // 上次轉告別人的
	nextHeard time.Time
}

// move 記下城門打開或關上；和本來不一樣時是 true。
func (w *warroom) move(gate *bulwark, open bool) bool {
	if gate.open.Swap(open) == open {
		return false
	}
	w.turn.Add(1)
	return true
}

func (w *warroom) campaign(clan string) (campaign, bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	c, ok := w.campaigns[clan]
	return c, ok
}

func (w *warroom) battle(castle int32) battle {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.battles[castle]
}

func (w *warroom) change(castle int32, f func(*battle)) (old, now battle) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.battles == nil {
		w.battles = map[int32]battle{}
	}
	old = w.battles[castle]
	now = old
	f(&now)
	w.battles[castle] = now
	raging, realms := false, map[string]realm{}
	for id, s := range w.battles {
		raging = raging || s.on
		if s.owner != "" && s.owner != someoneElse {
			realms[s.owner] = realm{castle: id, on: s.on, next: s.next}
		}
	}
	w.raging.Store(raging)
	w.realms.Store(&realms)
	return old, now
}

// onWar 處理攻城開始、結束與城堡被占領的廣播。
func (b *companion) onWar(kind byte, castle int32, now time.Time) {
	if b.crew.book == nil {
		return
	}
	hold := b.crew.book.hold(castle)
	if hold == nil {
		return
	}
	w := &b.crew.war
	switch kind {
	case eventWarBegin, eventWarOn:
		if old, _ := w.change(castle, func(s *battle) { s.on = true }); !old.on {
			if kind == eventWarBegin {
				b.crew.shutGates(castle)
			}
			fmt.Printf("⚔ %s城 攻城戰開始\n", hold.name)
		}
	case eventWarEnd:
		if old, _ := w.change(castle, func(s *battle) { s.on = false }); old.on {
			b.crew.shutGates(castle)
			fmt.Printf("⚔ %s城 攻城戰結束，城主是%s\n", hold.name, ownerName(old.owner))
		}
	case eventWarTaken:
		// 皇冠換人的通知和這個廣播幾乎同時到，剛剛才知道是誰占領的就不要蓋掉
		if old, _ := w.change(castle, func(s *battle) {
			if now.Sub(s.ownerAt) > freshOwner {
				s.owner, s.ownerAt = someoneElse, now
			}
		}); now.Sub(old.ownerAt) > freshOwner {
			b.crew.shutGates(castle) // 城門會一起修好
		}
	}
}

// tiding 是「誰是哪座城的城主」與下次攻城的時間。皇冠只有在盟主附近才看得到，分開執行的兩批機器人要靠檔案互相轉告，
// 就像玩家用別的聊天軟體報消息一樣；檔案放在練功紀錄旁邊，每一批寫自己的一份、讀全部。
type tiding struct {
	Castle int32     `json:"castle"`
	Owner  string    `json:"owner"`
	At     time.Time `json:"at"`
	Next   time.Time `json:"next,omitzero"`
}

const hearEvery = 5 * time.Second

func (c *crew) tidingsPath(who string) string {
	return filepath.Join(filepath.Dir(c.cfg.notes), "wars-"+who+".json")
}

// passOn 把自己知道的城主與攻城時間寫給別的執行程序看，自己重新上線時也會讀；沒有變就不寫。
func (c *crew) passOn() {
	if c.cfg.notes == "" {
		return
	}
	w := &c.war
	w.mu.Lock()
	defer w.mu.Unlock()
	var news []tiding
	for _, id := range slices.Sorted(maps2.Keys(w.battles)) {
		if s := w.battles[id]; !s.ownerAt.IsZero() && s.owner != someoneElse {
			news = append(news, tiding{id, s.owner, s.ownerAt, s.next})
		}
	}
	if slices.EqualFunc(news, w.told, func(p, q tiding) bool { return p.Castle == q.Castle && p.Owner == q.Owner && p.Next.Equal(q.Next) }) {
		return
	}
	raw, err := json.Marshal(news)
	if err == nil {
		err = os.WriteFile(c.tidingsPath(c.cfg.prefix), raw, 0o600)
	}
	if err != nil {
		fmt.Println("寫不了城主名單:", err)
		return
	}
	w.told = news
}

// listen 讀別的執行程序轉告的城主與攻城時間，比自己知道的新才採用。
func (c *crew) listen(now time.Time) {
	if c.cfg.notes == "" {
		return
	}
	w := &c.war
	w.mu.Lock()
	early := now.Before(w.nextHeard)
	if !early {
		w.nextHeard = now.Add(hearEvery)
	}
	w.mu.Unlock()
	if early {
		return
	}
	files, _ := filepath.Glob(c.tidingsPath("*"))
	for _, name := range files {
		var news []tiding
		if raw, err := os.ReadFile(name); err != nil || json.Unmarshal(raw, &news) != nil {
			continue // 對方正在寫，下次再讀
		}
		for _, n := range news {
			if s := w.battle(n.Castle); n.At.After(s.ownerAt) || s.owner == someoneElse && n.At.After(s.ownerAt.Add(-freshOwner)) {
				w.change(n.Castle, func(s *battle) { s.owner, s.ownerAt = n.Owner, n.At })
			}
			if n.Next.After(now) && !w.battle(n.Castle).next.After(now) {
				w.change(n.Castle, func(s *battle) { s.next = n.Next })
			}
		}
	}
}

func ownerName(clan string) string {
	if clan == "" || clan == someoneElse {
		return "沒有人"
	}
	return "「" + clan + "」"
}

// onCrown 處理頭上皇冠的變化：castle 是 0 代表不再是城主。
func (b *companion) onCrown(castle, lord int32, now time.Time) {
	clan := b.clan
	if lord == b.id {
		b.crowned(castle, now)
	} else {
		clan = b.actors[lord].clan
	}
	if clan == "" || b.crew.book == nil {
		return
	}
	defer b.crew.passOn()
	if castle == 0 {
		for _, h := range b.crew.book.holds {
			if b.crew.war.battle(h.id).owner == clan {
				b.crew.war.change(h.id, func(s *battle) { s.owner, s.ownerAt = "", now })
			}
		}
		return
	}
	old, _ := b.crew.war.change(castle, func(s *battle) { s.owner, s.ownerAt = clan, now })
	if hold := b.crew.book.hold(castle); hold != nil && old.owner != clan {
		if old.on {
			b.crew.shutGates(castle)
		}
		fmt.Printf("♛ %s %s城 的城主是「%s」（原本是%s）\n", now.Format("15:04:05"), hold.name, clan, ownerName(old.owner))
	}
}

// onDeclare 處理宣戰、投降與戰爭結束的廣播。
func (b *companion) onDeclare(kind byte, attacker, defender string) {
	w := &b.crew.war
	w.mu.Lock()
	defer w.mu.Unlock()
	c, ok := w.campaigns[attacker]
	if !ok || c.enemy != defender {
		return
	}
	switch declared := kind == warDeclared; {
	case declared == c.declared:
		return
	case declared:
		c.declared, c.muster = true, false
	default: // 盟主倒下或城堡換人了，要重新集合
		c.declared, c.muster, c.arrived, c.asks = false, true, time.Time{}, 0
	}
	w.campaigns[attacker] = c
}

// ---------- 盟主 ----------

// troops 是血盟裡會去打仗的人，編號小的先；第一個王族是盟主。
func (c *crew) troops(clan string) (lord string, names []string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	leader := -1
	for name, m := range c.members {
		p, ok := c.posts[name]
		if !ok || p.clan != clan {
			continue
		}
		if p.class == classRoyal && (leader < 0 || m.number < leader) {
			lord, leader = name, m.number
		}
		if p.level >= siegeLevel && p.mapID != lostIsland { // 離開遺忘之島要搭船
			names = append(names, name)
		}
	}
	slices.SortFunc(names, func(p, q string) int { return c.members[p].number - c.members[q].number })
	return lord, names[:min(len(names), siegeCrowd)]
}

// command 讓盟主每隔幾秒決定血盟要做什麼。
func (b *companion) command(now time.Time) {
	if b.class != classRoyal || b.level < declareLevel || now.Before(b.nextPlan) {
		return
	}
	b.nextPlan = now.Add(jitter(planEvery))
	lord, troops := b.crew.troops(b.clan)
	if lord != b.charName {
		return
	}
	b.crew.listen(now)
	w := &b.crew.war
	c, busy := w.campaign(b.clan)
	if busy {
		s := w.battle(c.castle)
		switch {
		case !s.on && !(c.defend && b.mustering(now)): // 打完了
			busy = false
		case s.owner == b.clan:
			if c.defend {
				return
			}
			c = campaign{castle: c.castle, defend: true, since: now}
			b.crew.rouse(b, "城堡是我們的了 大家守住塔!")
			w.assign(b.clan, c)
			return
		case c.defend || s.owner != c.enemy: // 被搶走，或被別人先占領
			busy = false
		case c.muster:
			b.declare(c, troops, now)
			return
		default:
			return
		}
	}
	if !busy {
		w.dismiss(b.clan)
	}
	if len(troops) < siegeLeast {
		return
	}
	hold, enemy, ok := b.pickCastle(troops, now)
	if !ok {
		return
	}
	c = campaign{castle: hold.id, enemy: enemy, muster: enemy != "", since: now, defend: enemy == b.clan}
	if c.defend {
		c.enemy, c.muster = "", false
	}
	w.assign(b.clan, c)
	what, words := "去攻打%s城，直接打進去", "去打%s城了 等級夠的都來"
	switch {
	case b.mustering(now):
		what, words = "提早進%s城準備守城", "%s城快開戰了 水帶夠 先進城 開戰後城門就關了"
	case c.defend:
		what, words = "去守%s城", "開戰了 大家回來守%s城"
	case c.muster:
		what = "去攻打%s城，先集合再向「" + enemy + "」宣戰"
	}
	fmt.Printf("⚔ %s「%s」%d 人%s\n", now.Format("15:04:05"), b.clan, len(troops), fmt.Sprintf(what, hold.name))
	b.crew.rouse(b, fmt.Sprintf(words, hold.name))
}

func (w *warroom) assign(clan string, c campaign) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.campaigns == nil {
		w.campaigns = map[string]campaign{}
	}
	w.campaigns[clan] = c
}

func (w *warroom) dismiss(clan string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	delete(w.campaigns, clan)
}

// shunCastle 讓這個血盟暫時不考慮這座城。
func (w *warroom) shunCastle(clan string, castle int32, until time.Time) {
	w.mu.Lock()
	defer w.mu.Unlock()
	delete(w.campaigns, clan)
	if w.avoid == nil {
		w.avoid = map[string]map[int32]time.Time{}
	}
	if w.avoid[clan] == nil {
		w.avoid[clan] = map[int32]time.Time{}
	}
	w.avoid[clan][castle] = until
}

// rouse 讓盟主在血盟頻道說一句話。
func (c *crew) rouse(b *companion, words string) {
	b.later(jitter(2*time.Second), chatPacket(channelClan, words))
}

// might 是一群人合起來多強。
func (c *crew) might(names []string) (total int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, name := range names {
		total += int(c.posts[name].level)
	}
	return total
}

// pickCastle 挑一座城：沒有主人的、沒有別人在打的、近的優先；很強的血盟才去難打的，而且優先去。
func (b *companion) pickCastle(troops []string, now time.Time) (best *stronghold, enemy string, ok bool) {
	const elite = 45
	w := &b.crew.war
	might := b.crew.might(troops)
	strong := might >= elite*len(troops)
	reached := b.explore(farthest, int64(b.count(adenaID)), now)
	w.picking.Lock()
	defer w.picking.Unlock()
	w.mu.Lock()
	rivals := map[int32]int{}
	for clan, c := range w.campaigns {
		if clan != b.clan {
			rivals[c.castle]++
		}
	}
	battles, avoid := map[int32]battle{}, map[int32]time.Time{}
	for id, s := range w.battles {
		battles[id] = s
	}
	for id, until := range w.avoid[b.clan] {
		avoid[id] = until
	}
	w.mu.Unlock()
	least := 0.0
	for _, h := range b.crew.book.holds {
		s := battles[h.id]
		if s.owner == b.clan {
			return h, b.clan, s.on || b.mustering(now) // 自己的城要守
		}
		if !s.on || h.tough && !strong || now.Before(avoid[h.id]) || s.owner == someoneElse {
			continue
		}
		i, cost := nearest(reached, place{h.mapID, h.muster})
		if i < 0 {
			if b.scrollOut() == 0 {
				continue
			}
			cost = farthest // 先用卷軸回村莊再說
		}
		cost += 1500 * float64(rivals[h.id])
		if s.owner != "" {
			if _, foes := b.crew.troops(s.owner); 10*might < 6*b.crew.might(foes) {
				continue // 對方強太多
			}
			cost += 3000
		}
		if strong && !h.tough {
			cost += 10_000 // 好打的留給別人
		}
		if best == nil || cost < least {
			best, enemy, least = h, s.owner, cost
		}
	}
	if best != nil {
		w.assign(b.clan, campaign{castle: best.id}) // 先佔住，下一個挑的人才算得到；完整的目標由呼叫端記
	}
	return best, enemy, best != nil
}

// declare 等盟員都到旗子外面之後宣戰；還有盟員在裡面時伺服器不准宣戰。
func (b *companion) declare(c campaign, troops []string, now time.Time) {
	hold := b.crew.book.hold(c.castle)
	if hold == nil || b.mapID != hold.mapID || b.at.distance(hold.muster) > musterReach {
		return
	}
	w := &b.crew.war
	if c.arrived.IsZero() {
		c.arrived = now
	}
	here, inside := b.crew.assembled(b.clan, troops, hold)
	switch {
	case inside > 0 && now.Sub(c.arrived) < 2*musterFor, 3*here < 2*len(troops) && now.Sub(c.arrived) < musterFor, now.Sub(c.asked) < declareWait:
	case c.asks >= declareTries:
		fmt.Printf("⚔ 「%s」對「%s」宣戰沒有成功，換一座城\n", b.clan, c.enemy)
		w.shunCastle(b.clan, c.castle, now.Add(avoidFor))
		return
	default:
		if !b.crested { // 沒有盟徽不能宣戰
			b.crested = true
			crest := packet.NewWriterWithOpcode(packet.C_OPCODE_UPLOAD_EMBLEM)
			crest.WriteBytes(crestOf(b.clan))
			b.later(0, crest)
		}
		c.asked = now
		c.asks++
		call := packet.NewWriterWithOpcode(packet.C_OPCODE_WAR)
		call.WriteC(0)
		call.WriteS(c.enemy)
		b.later(2*time.Second, call)
		fmt.Printf("⚔ %s「%s」%d 人到齊，向「%s」宣戰\n", now.Format("15:04:05"), b.clan, here, c.enemy)
	}
	w.assign(b.clan, c)
}

// assembled 數一數有幾個人到了集合點，以及血盟裡有幾個人還在旗子裡面。
func (c *crew) assembled(clan string, troops []string, hold *stronghold) (here, inside int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for name, p := range c.posts {
		if p.clan != clan || c.members[name] == nil {
			continue
		}
		if hold.holds(p.mapID, p.at) {
			inside++
		} else if p.mapID == hold.mapID && p.at.distance(hold.muster) <= 2*musterReach && slices.Contains(troops, name) {
			here++
		}
	}
	return here, inside
}

// crestOf 替血盟畫一個盟徽：16×24 的盾牌，兩種顏色由名稱決定。
func crestOf(clan string) []byte {
	const width, height = 16, 24
	sum := 0
	for _, r := range clan {
		sum = sum*31 + int(r)
	}
	main, trim := byte(1+uint(sum)%200), byte(1+uint(sum/200)%200)
	crest := make([]byte, width*height)
	for i := range crest {
		x, y := i%width, i/width
		edge := max(0, y-height/2) * width / height // 下半部往中間收
		switch {
		case x < edge || x >= width-edge:
		case x == edge || x == width-1-edge || y == 0 || x == width/2 || y == height/3:
			crest[i] = trim
		default:
			crest[i] = main
		}
	}
	return crest
}

// ---------- 每一個參加的人 ----------

// siegework 是一個機器人和攻城有關的狀態。
type siegework struct {
	nextPlan time.Time
	benched  time.Time          // 這個時間之前不參加（找不到路）
	troopAt  time.Time          // 什麼時候再確認自己有沒有被點到
	lord     string             // 自己的盟主
	rank     int                // 自己是第幾個去打仗的，-1 代表沒有被點到
	inquiry  plea               // 城主：去問攻城時間
	rooted   time.Time          // 站不到自己的位置時，這個時間之前先不動
	doors    map[int32]*bulwark // 看得到的城門
	fallen   map[point]bool     // 已經倒下的子塔
	sieging  bool
	crested  bool // 盟主：這次上線設過盟徽了

	walled     bool // 沒有在攻城，卻被關在城牆裡
	nextWall   time.Time
	blocking   []*bulwark // 走到 surveyFor 的路上關著的城門，由近到遠
	surveyFor  point
	surveyAt   point // 上次在哪裡算的
	surveyTurn int64
	nextSurvey time.Time
}

// siege 參加自己血盟的攻城；ok 是 false 代表沒有要參加。
func (b *companion) siege(now time.Time) (pkt *packet.Writer, wait time.Duration, ok bool) {
	early := b.mustering(now)
	if b.walled = b.mode == modeFree && !b.crew.war.raging.Load() && !early && (b.walled || b.immured(now)); b.walled {
		if len(b.attackers(now)) > 0 {
			if pkt, wait, ok = b.fight(now); ok {
				return pkt, wait, true
			}
		}
		return b.demob(now)
	}
	if !b.crew.war.raging.Load() && !early && !b.sieging {
		return nil, 0, false
	}
	if b.clan == "" || b.crew.book == nil || b.mode != modeFree || b.level < siegeLevel || inValley(b.mapID) || now.Before(b.benched) {
		b.sieging = false
		return nil, 0, false
	}
	b.command(now)
	c, called := b.crew.war.campaign(b.clan)
	if called && now.After(b.troopAt) {
		var troops []string
		b.lord, troops = b.crew.troops(b.clan)
		b.rank, b.troopAt = slices.Index(troops, b.charName), now.Add(jitter(10*time.Second))
	}
	if !called || b.rank < 0 {
		return b.demob(now)
	}
	hold := b.crew.book.hold(c.castle)
	if hold == nil {
		return nil, 0, false
	}
	if !b.sieging { // 放下手邊的事
		b.sieging, b.captain, b.fallen, b.refused = true, "", map[point]bool{}, nil
		b.dropPlans()
	}
	inside := hold.holds(b.mapID, b.at)
	if len(b.attackers(now)) > 0 || b.target != 0 { // 路上或城裡的怪物打過來了
		if pkt, wait, ok = b.fight(now); ok {
			b.marked = time.Time{} // 停下來打怪不是卡住
			return pkt, wait, true
		}
	}
	awaited := b.lord == b.charName && c.enemy == "" && !c.defend // 沒有主人的城先搶先贏，大家都在等盟主點皇冠，不要跑去買水
	if !inside && !awaited && b.potions() < b.thirstyBelow() {
		if pkt, wait, ok = b.shopping(now, shopRange); ok {
			return pkt, wait, true
		}
	}
	if !inside && c.defend && b.recalls(hold, now) {
		b.nextVanish = now.Add(lostFor)
		return useItem(b.find(clanScrollID)), 3 * time.Second, true
	}
	if !inside && (b.mapID != hold.mapID || b.at.distance(hold.muster) > musterReach && (c.muster || b.at.distance(hold.tower) > hold.tower.distance(hold.muster))) {
		return b.deploy(hold, now)
	}
	if c.muster { // 有主人的城：在旗子外面等盟主宣戰
		if b.at.distance(hold.muster) > musterReach {
			if pkt, wait, ok = b.approach(hold.muster, 2, now); ok {
				return pkt, wait, true
			}
		}
		pkt, wait = b.idle(now)
		return pkt, wait, true
	}
	crown, _ := b.npcAt(hold, hold.tower, crownNpcID)
	if crown == 0 || b.lord != b.charName { // 皇冠出現後盟主不和人糾纏，先去點
		if pkt, wait, ok = b.repel(hold, c, now); ok {
			return pkt, wait, true
		}
	}
	if c.defend {
		return b.garrison(hold, now)
	}
	return b.assault(hold, c, now)
}

// storming 判斷是不是正在城裡攻打或防守。這時候不躲頭目也不逃：塔倒了、皇冠被點走才算數，
// 亞丁城的反王肯恩就站在塔的旁邊，躲著他永遠打不下來。盟主倒下會結束戰爭，所以宣戰之後還是會逃。
func (b *companion) storming() bool {
	if !b.sieging {
		return false
	}
	c, called := b.crew.war.campaign(b.clan)
	if !called || c.muster || b.lord == b.charName && c.enemy != "" {
		return false
	}
	hold := b.crew.book.hold(c.castle)
	return hold != nil && hold.holds(b.mapID, b.at)
}

// immured 判斷是不是被關在城牆裡：攻城結束時城門會修好並關上，平常也沒有人會來開。
// 剛重新上線的人不記得自己攻過城，所以不能只看 sieging。
func (b *companion) immured(now time.Time) bool {
	if b.crew.book == nil || b.auditing() || now.Before(b.nextWall) {
		return false
	}
	b.nextWall = now.Add(jitter(wallEvery))
	i := slices.IndexFunc(b.crew.book.holds, func(h *stronghold) bool { return h.holds(b.mapID, b.at) })
	if i < 0 {
		return false
	}
	out := b.crew.book.holds[i].muster
	way := findPathWithin(b.at, out, 1, surveyPad, b.opening(out, nil), noToll)
	return walked(b.at, way).distance(out) > 1
}

// demob 攻城結束或換目標時離開城堡，再回去做平常的事。
func (b *companion) demob(now time.Time) (pkt *packet.Writer, wait time.Duration, ok bool) {
	if !b.sieging && !b.walled {
		return nil, 0, false
	}
	for _, hold := range b.crew.book.holds {
		if !hold.holds(b.mapID, b.at) {
			continue
		}
		if scroll := cmp.Or(b.find(homeScrollID), b.find(ivoryHomeID)); scroll != 0 && now.After(b.nextVanish) {
			b.nextVanish = now.Add(10 * time.Second)
			return useItem(scroll), 2 * time.Second, true
		}
		if gate := b.barred(hold.muster, now); gate != nil { // 沒有卷軸，關在裡面時只能打出去
			return b.batterGate(gate, now)
		}
		if pkt, wait, ok = b.approach(hold.muster, musterReach, now); ok {
			return pkt, wait, true
		}
	}
	b.sieging, b.walled, b.trip, b.target = false, false, journey{}, 0
	return nil, 0, false
}

// scrollOut 是一張用了會回到別張地圖的卷軸，沒有時是 0；在遺忘之島用只會回到島上的村莊。
func (b *companion) scrollOut() int32 {
	if to := b.getback(); int16(to.Map) == b.mapID {
		return 0
	}
	return cmp.Or(b.find(homeScrollID), b.find(ivoryHomeID))
}

// deploy 走到集合點。
func (b *companion) deploy(hold *stronghold, now time.Time) (pkt *packet.Writer, wait time.Duration, ok bool) {
	if b.trip.why != whySiege || b.trip.place != (place{hold.mapID, hold.muster}) {
		trip, found := b.tripTo(place{hold.mapID, hold.muster}, 2, whySiege, now)
		if !found {
			if scroll := b.scrollOut(); scroll != 0 && now.After(b.nextVanish) {
				b.nextVanish = now.Add(lostFor)
				return useItem(scroll), 2 * time.Second, true
			}
			b.benched, b.sieging = now.Add(lostFor), false
			clear(b.noWay) // 下次重新找，少一個人可以，少了盟主就占領不了
			return nil, 0, false
		}
		trip.apart = true
		b.trip = trip
	}
	if pkt, wait, ok = b.travel(now); ok {
		return pkt, wait, true
	}
	return nil, thinkEvery, true
}

// repel 打附近的敵人：守城時趕走所有外人，攻城時打擋路的守軍。
func (b *companion) repel(hold *stronghold, c campaign, now time.Time) (pkt *packet.Writer, wait time.Duration, ok bool) {
	if !hold.holds(b.mapID, b.at) {
		return nil, 0, false
	}
	sight := int32(brawlSight)
	if c.defend {
		sight = guardSight
	} else if b.reach() > 1 {
		sight = b.reach()
	}
	var near []int32
	for id, a := range b.actors {
		boss := c.defend && a.monster && b.tyrant(a.foe) // 守城時大家一起打塔旁邊的頭目
		if !a.player && !boss || a.dead || a.player && a.clan == b.clan || !hold.holds(b.mapID, a.at) || !c.defend && (a.clan == "" || a.clan != c.enemy) {
			continue
		}
		if b.at.distance(a.at) <= sight && b.seesAt(a.at) {
			near = append(near, id)
		}
	}
	slices.SortFunc(near, func(p, q int32) int {
		return cmp.Or(cmp.Compare(b.at.distance(b.actors[p].at), b.at.distance(b.actors[q].at)), cmp.Compare(p, q))
	})
	for _, id := range near[:min(len(near), repelTries)] {
		a := b.actors[id]
		if pkt, wait, ok = b.strikeFrom(id, a, now); ok {
			return pkt, wait, true
		}
		if b.chases(a.at) { // 隔著城門或城牆的不追，不要離開自己的位置
			return b.pound(id, a, now)
		}
	}
	return nil, 0, false
}

// chases 判斷 at 是不是在附近繞幾步就走得到。
func (b *companion) chases(at point) bool {
	way := findPathWithin(b.at, at, 1, chasePad, b.opening(at, nil), noToll)
	return walked(b.at, way).distance(at) <= 1
}

// garrison 守在城門裡面或塔的旁邊。
func (b *companion) garrison(hold *stronghold, now time.Time) (pkt *packet.Writer, wait time.Duration, ok bool) {
	on := b.crew.war.battle(hold.id).on
	goal, atGate := b.gatePost(hold, on)
	if !atGate {
		goal = hold.tower
	}
	if gate := b.barred(goal, now); gate != nil {
		if !on && !slices.Contains(b.refused, gate) { // 還沒開戰，請守門人開門
			if pkt, wait, ok = b.unlatch(gate, now); ok {
				return pkt, wait, true
			}
		}
		// 攻城時守門人不開門，被關在外面就守在城門口
		if pkt, wait, ok = b.approach(gate.at, guardRing-int32(b.number)%3, now); ok {
			return pkt, wait, true
		}
		pkt, wait = b.idle(now)
		return pkt, wait, true
	}
	if atGate {
		return b.standAt(goal, now)
	}
	return b.standBy(hold, now)
}

// standAt 站到 spot；站不過去時先不動，過幾秒再試。
func (b *companion) standAt(spot point, now time.Time) (pkt *packet.Writer, wait time.Duration, ok bool) {
	if b.at != spot && now.After(b.rooted) {
		if pkt, wait, ok = b.approach(spot, 0, now); ok {
			return pkt, wait, true
		}
		b.rooted = now.Add(jitter(5 * time.Second))
	}
	return nil, thinkEvery, true
}

// standBy 站到自己的位置上，守塔或等盟主點皇冠。每個人一格，在塔的四個斜角散開；
// 正對著塔的四條路要空出來，圍成一圈的話盟主會被自己人擋在外面。
func (b *companion) standBy(hold *stronghold, now time.Time) (pkt *packet.Writer, wait time.Duration, ok bool) {
	const lane, wide = 3, 6 // 離塔的正前方幾格、一個角落一排站幾個
	dx, dy := int32(lane+b.rank/4%wide), int32(lane+b.rank/4/wide)
	if b.rank%4 >= 2 {
		dx = -dx
	}
	if b.rank%2 == 1 {
		dy = -dy
	}
	spot := point{hold.tower.x + dx, hold.tower.y + dy}
	if b.at == spot || now.Before(b.rooted) {
		return nil, thinkEvery, true
	}
	if pkt, wait, ok = b.approach(spot, 0, now); ok {
		return pkt, wait, true
	}
	if b.at.distance(hold.tower) < lane { // 自己的位置是牆壁，至少不要擋在塔旁邊
		if pkt, wait, ok = b.approach(hold.muster, b.at.distance(hold.muster)-lane, now); ok {
			return pkt, wait, true
		}
	}
	b.rooted = now.Add(jitter(5 * time.Second))
	return nil, thinkEvery, true
}

// barrier 是走到塔的路上第一道關著的城門；路上沒有擋著的門時是 nil。
func (b *companion) barrier(hold *stronghold, now time.Time) *bulwark {
	return b.barred(hold.tower, now)
}

// barred 是走到這張地圖的 goal，路上第一道關著的城門；路上沒有擋著的門時是 nil。
func (b *companion) barred(goal point, now time.Time) *bulwark {
	turn := b.crew.war.turn.Load()
	if b.surveyTurn != turn || b.surveyFor != goal || b.at.distance(b.surveyAt) > surveyStray || now.After(b.nextSurvey) {
		b.surveyTurn, b.surveyFor, b.surveyAt, b.nextSurvey = turn, goal, b.at, now.Add(jitter(surveyEvery))
		var ok bool
		if _, b.blocking, ok = b.crew.book.wayIn(b.crew.maps, b.mapID, b.at, goal, surveyPad); !ok {
			_, b.blocking, _ = b.crew.book.wayIn(b.crew.maps, b.mapID, b.at, goal, padMax)
		}
	}
	if i := slices.IndexFunc(b.blocking, func(w *bulwark) bool { return !w.open.Load() }); i >= 0 {
		return b.blocking[i]
	}
	return nil
}

// approach 在城堡附近走路。繞城牆的路可能很長，所以要當成一趟旅程，才會放大範圍找。
func (b *companion) approach(goal point, reach int32, now time.Time) (pkt *packet.Writer, wait time.Duration, ok bool) {
	if b.trip.why != whySiege || b.trip.at != goal {
		b.trip = journey{place: place{b.mapID, goal}, reach: reach, why: whySiege, spot: -1, apart: true, bound: goal, by: now.Add(time.Minute)}
	}
	return b.walk(goal, reach)
}

// assault 打城門、塔，皇冠出現後由盟主去摸。
func (b *companion) assault(hold *stronghold, c campaign, now time.Time) (pkt *packet.Writer, wait time.Duration, ok bool) {
	if gate := b.barrier(hold, now); gate != nil { // 塔可能是隔著牆打倒的，門還是要破
		return b.batterGate(gate, now)
	}
	if id, a := b.npcAt(hold, hold.tower, crownNpcID); id != 0 {
		if b.lord != b.charName { // 讓路給盟主
			return b.standBy(hold, now)
		}
		if b.at.distance(a.at) > 1 {
			if pkt, wait, ok = b.approach(a.at, 1, now); ok {
				return pkt, wait, true
			}
			return nil, thinkEvery, true
		}
		return b.strikeAt(id, a.at, false), time.Second, true
	}
	if b.lord == b.charName && c.enemy != "" { // 盟主倒下戰爭就結束了，先躲在後面
		if b.at.distance(hold.tower) > lordBehind {
			if pkt, wait, ok = b.approach(hold.tower, lordBehind, now); ok {
				return pkt, wait, true
			}
		}
		pkt, wait = b.idle(now)
		return pkt, wait, true
	}
	goal := hold.tower
	if sub, left := b.nextSub(hold); left {
		goal = sub
	}
	if id, a := b.npcAt(hold, goal, towerNpcID); id != 0 {
		return b.pound(id, a, now)
	}
	if pkt, wait, ok = b.approach(goal, 2, now); ok {
		return pkt, wait, true
	}
	return nil, thinkEvery, true
}

// nextSub 是下一座要打的子塔；倒了三座就可以打主塔。
func (b *companion) nextSub(hold *stronghold) (next point, left bool) {
	if len(hold.subs) == 0 {
		return point{}, false
	}
	down := 0
	for _, at := range hold.subs {
		if !b.fallen[at] && b.mapID == hold.mapID && b.at.distance(at) <= towerSight {
			if id, _ := b.npcAt(hold, at, towerNpcID); id == 0 { // 走到旁邊卻沒看到，已經倒了
				b.fallen[at] = true
			}
		}
		if b.fallen[at] {
			down++
		} else if !left || b.at.distance(at) < b.at.distance(next) {
			next, left = at, true
		}
	}
	return next, left && down < 3
}

// npcAt 找出站在 at 的守護塔或皇冠。兩個都在塔的位置，用外型分辨。
func (b *companion) npcAt(hold *stronghold, at point, kind int32) (int32, actor) {
	if b.mapID != hold.mapID {
		return 0, actor{}
	}
	for id, a := range b.actors {
		if !a.player && !a.dead && a.at == at && id >= firstNpcID && id < firstDoorID && (a.gfx == b.crew.book.crownGfx) == (kind == crownNpcID) {
			return id, a
		}
	}
	return 0, actor{}
}

// pound 用魔法、弓或手上的武器打一個目標；太遠就走過去。
func (b *companion) pound(id int32, a actor, now time.Time) (pkt *packet.Writer, wait time.Duration, ok bool) {
	if pkt, wait, ok = b.strikeFrom(id, a, now); ok {
		return pkt, wait, true
	}
	if pkt, wait, ok = b.approach(a.at, 1, now); ok {
		return pkt, wait, true
	}
	return nil, thinkEvery, true // 旁邊站滿了人，等一下
}

// strikeFrom 站在原地打一個目標；ok 是 false 代表從這裡打不到。
func (b *companion) strikeFrom(id int32, a actor, now time.Time) (pkt *packet.Writer, wait time.Duration, ok bool) {
	d := b.at.distance(a.at)
	if d <= shootRange && now.After(b.nextSpell) && b.seesAt(a.at) {
		if s := b.nuke(id, now); s != nil {
			b.nextSpell = now.Add(max(spellPause, time.Duration(s.ReuseDelay)*time.Millisecond))
			return castSpell(s.SkillID, id, a.at), thinkEvery, true
		}
	}
	shoot := b.arrows() > 0 && b.holdsBow() && b.at.steps(a.at) <= shootRange && b.seesAt(a.at)
	if d <= 1 || shoot {
		if now.Before(b.nextAttack) {
			return nil, b.nextAttack.Sub(now), true
		}
		return b.strikeAt(id, a.at, shoot), thinkEvery, true
	}
	return nil, 0, false
}

// batterGate 打城門。
func (b *companion) batterGate(w *bulwark, now time.Time) (pkt *packet.Writer, wait time.Duration, ok bool) {
	for id, seen := range b.doors {
		if seen != w {
			continue
		}
		_, known := b.actors[id]
		if !known {
			b.actors[id] = actor{at: w.at, hp: 100} // 讓挑魔法的程式知道目標在哪裡
			defer delete(b.actors, id)
		}
		return b.pound(id, actor{at: w.at, hp: 100}, now)
	}
	if pkt, wait, ok = b.approach(w.at, 2, now); ok {
		return pkt, wait, true
	}
	return nil, thinkEvery, true
}

// seeDoor 記下看到的城門現在是開是關。
func (b *companion) seeDoor(id int32, at point, status byte) {
	if b.crew.book == nil {
		return
	}
	w := b.crew.book.bulwarks[place{b.mapID, at}]
	if w == nil {
		return
	}
	if b.doors == nil {
		b.doors = map[int32]*bulwark{}
	}
	b.doors[id] = w
	b.crew.war.move(w, status == doorOpen || status == doorDown)
}

// doorMoved 處理門打開、關上或被打倒的動作。
func (b *companion) doorMoved(id int32, action byte) {
	w := b.doors[id]
	switch {
	case w == nil:
	case action == doorOpen || action == doorDown:
		if b.crew.war.move(w, true) && action == doorDown {
			fmt.Printf("⚔ %s 城門 (%d,%d) 被打破了\n", time.Now().Format("15:04:05"), w.at.x, w.at.y)
		}
	case action == doorShut:
		b.crew.war.move(w, false)
	}
}
