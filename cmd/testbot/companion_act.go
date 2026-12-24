package main

import (
	"cmp"
	"context"
	"math/rand/v2"
	"slices"
	"strings"
	"time"

	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/net/packet"
)

// activity 是自由活動時正在做的事。
type activity int

const (
	activityRest activity = iota
	activityHunt
	activityStroll
	activityVisit // 走去找主人或別的機器人
)

const (
	thinkEvery = 300 * time.Millisecond // 沒事做時多久想一次

	followReach = 2  // 跟到主人幾格以內就停下
	followFar   = 10 // 離主人超過幾格就先不打怪
	huntRange   = 15
	walkRange   = 40  // 一次找路的範圍
	huntTravel  = 120 // 最遠走幾格去練功
	spellRange  = 8
)

// live 不斷決定下一個動作並送出，直到 ctx 結束。
func (b *companion) live(ctx context.Context) {
	for sleep(ctx, b.turn(time.Now())) {
	}
}

// turn 送出一個動作，回傳多久之後再做下一個。
func (b *companion) turn(now time.Time) time.Duration {
	if pkt := b.dueTask(now); pkt != nil {
		_ = b.sendPacket(pkt) // 斷線由收封包的那一邊處理
		return thinkEvery / 2
	}
	b.mu.Lock()
	pkt, wait := b.decide(now)
	b.mu.Unlock()
	if pkt != nil {
		_ = b.sendPacket(pkt)
	}
	return wait
}

// decide 決定現在要做什麼；pkt 是 nil 代表這次不動作。呼叫端要持有 mu。
func (b *companion) decide(now time.Time) (pkt *packet.Writer, wait time.Duration) {
	if !b.entered || b.maxHP == 0 {
		return nil, thinkEvery
	}
	if b.hp <= 0 {
		return b.recover(now), thinkEvery
	}
	if b.held {
		return nil, thinkEvery
	}
	b.restartAt = time.Time{}
	if b.trading {
		if now.Before(b.confirmAt) {
			return nil, thinkEvery
		}
		b.confirmAt = now.Add(3 * time.Second)
		return packet.NewWriterWithOpcode(packet.C_OPCODE_ACCEPT_XCHG), thinkEvery
	}
	if pkt := b.takeCare(now); pkt != nil {
		return pkt, thinkEvery
	}
	switch b.mode {
	case modeFollow:
		return b.follow(now)
	case modeStay:
		if pkt, wait, ok := b.fight(now); ok {
			return pkt, wait
		}
		return b.idle(now)
	default:
		return b.roam(now)
	}
}

// recover 倒地幾秒後回村重生。
func (b *companion) recover(now time.Time) *packet.Writer {
	if b.restartAt.IsZero() {
		b.target, b.chasing, b.store = 0, false, merchant{}
		clear(b.buffed) // 倒下後輔助魔法都會消失
		b.restartAt = now.Add(jitter(6 * time.Second))
		return nil
	}
	if now.Before(b.restartAt) {
		return nil
	}
	b.restartAt = now.Add(10 * time.Second)
	b.say(3*time.Second, pick(linesDeath))
	return packet.NewWriterWithOpcode(packet.C_OPCODE_RESTART)
}

// takeCare 處理裝備、喝水、補血與輔助魔法。
func (b *companion) takeCare(now time.Time) *packet.Writer {
	if b.weapon == 0 && now.After(b.nextArm) {
		b.nextArm = now.Add(30 * time.Second)
		if id := b.pickWeapon(); id != 0 {
			return useItem(id)
		}
	}
	if b.hp*2 < b.maxHP && now.After(b.nextPotion) {
		for _, it := range b.bag {
			if strings.Contains(it.name, "治癒藥水") {
				b.nextPotion = now.Add(time.Second)
				return useItem(it.id)
			}
		}
	}
	if pkt := b.support(now); pkt != nil {
		b.nextSpell = now.Add(2 * time.Second)
		return pkt
	}
	if b.target != 0 || b.crew.book == nil || now.Before(b.nextGrowth) {
		return nil
	}
	b.nextGrowth = now.Add(time.Second)
	if pkt := b.wear(now); pkt != nil {
		return pkt
	}
	if pkt := b.enchant(now); pkt != nil {
		return pkt
	}
	return b.study(now)
}

// support 施放治癒與輔助魔法：先顧自己，再顧跟著的主人。
func (b *companion) support(now time.Time) *packet.Writer {
	if now.Before(b.nextSpell) {
		return nil
	}
	ownerID, ownerAt := int32(0), point{}
	for id, a := range b.actors {
		if b.mode == modeFollow && a.player && a.name == b.crew.cfg.owner && b.at.distance(a.at) <= spellRange {
			ownerID, ownerAt = id, a.at
		}
	}
	if heal := b.bestHeal(); heal != nil {
		if b.hp*10 < b.maxHP*6 {
			return castSpell(heal.SkillID, b.id, b.at)
		}
		if ownerID != 0 && b.ownerHP < 80 {
			return castSpell(heal.SkillID, ownerID, ownerAt)
		}
	}
	if pkt := b.buff(now, b.id, b.at); pkt != nil || ownerID == 0 {
		return pkt
	}
	return b.buff(now, ownerID, ownerAt)
}

// pickWeapon 挑一把還沒裝備的武器：先找職業適合的新手武器，沒有就用第一把。
func (b *companion) pickWeapon() int32 {
	want := "象牙塔單手劍"
	switch b.class {
	case classWizard:
		want = "象牙塔魔杖"
	case classIllusionist:
		want = "象牙塔斧頭"
	}
	first := int32(0)
	for _, it := range b.bag {
		if it.use != 1 || it.equipped {
			continue
		}
		if strings.Contains(it.name, want) {
			return it.id
		}
		if first == 0 {
			first = it.id
		}
	}
	return first
}

// follow 跟著主人，並幫忙打他的目標。
func (b *companion) follow(now time.Time) (*packet.Writer, time.Duration) {
	owner, visible := b.owner()
	if !visible {
		if b.chasing {
			if b.at != b.lostAt {
				if pkt, wait, ok := b.walk(b.lostAt, 0); ok {
					return pkt, wait
				}
			}
			b.chasing = false
		}
		return b.idle(now)
	}
	d := b.at.distance(owner.at)
	if d <= followFar {
		if pkt, wait, ok := b.fight(now); ok {
			return pkt, wait
		}
		if pkt, wait, ok := b.shopping(now, followFar); ok {
			return pkt, wait
		}
	}
	if d > followReach {
		if pkt, wait, ok := b.walk(owner.at, followReach); ok {
			return pkt, wait
		}
	}
	return b.idle(now)
}

// roam 自由活動：輪流打怪、散步、休息、找人。
func (b *companion) roam(now time.Time) (*packet.Writer, time.Duration) {
	if pkt, wait, ok := b.fight(now); ok {
		return pkt, wait
	}
	if owner, ok := b.owner(); ok && facing(owner, b.at) {
		return b.idle(now) // 主人正對著自己，可能要說話或交易，先不要走開
	}
	if pkt, wait, ok := b.shopping(now, shopRange); ok {
		return pkt, wait
	}
	if b.hp*10 < b.maxHP*4 {
		b.activity, b.activeTill = activityRest, now.Add(20*time.Second)
	}
	if now.After(b.activeTill) {
		b.chooseActivity(now)
	}
	switch b.activity {
	case activityHunt:
		if id, ok := b.prey(now); ok {
			b.engage(id, false)
			return b.roam(now)
		}
		if b.at.distance(b.goal) <= 3 {
			b.goal = b.huntGoal()
		}
		if pkt, wait, ok := b.walk(b.goal, 2); ok { // 邊走邊找怪
			return pkt, wait
		}
		b.activity, b.goal = activityStroll, b.randomGoal()
	case activityStroll, activityVisit:
		if b.at.distance(b.goal) > 1 {
			if pkt, wait, ok := b.walk(b.goal, 1); ok {
				return pkt, wait
			}
		}
		b.activeTill = now.Add(rand.N(4 * time.Second)) // 到了，站一下再想下一件事
		b.activity = activityRest
	}
	return b.idle(now)
}

func (b *companion) chooseActivity(now time.Time) {
	b.activeTill = now.Add(20*time.Second + rand.N(40*time.Second))
	switch n := rand.IntN(10); {
	case n < 7:
		b.activity, b.goal = activityHunt, b.huntGoal()
		b.activeTill = now.Add(time.Minute + rand.N(time.Minute)) // 走到練功的地方要一段時間
	case n < 8:
		b.activity, b.goal = activityStroll, b.randomGoal()
	case n < 9:
		b.activity = activityRest
		b.activeTill = now.Add(5*time.Second + rand.N(10*time.Second))
	default:
		b.activity, b.goal = activityVisit, b.friendGoal()
	}
}

func (b *companion) randomGoal() point {
	const reach = 10
	return point{b.at.x + rand.Int32N(2*reach+1) - reach, b.at.y + rand.Int32N(2*reach+1) - reach}
}

// huntGoal 挑一處附近、怪物等級適合的地方，沒有就隨便走走。
func (b *companion) huntGoal() point {
	if b.crew.book == nil {
		return b.randomGoal()
	}
	var near []point
	for _, g := range b.crew.book.grounds {
		d := b.at.distance(g.at)
		if g.mapID == b.mapID && g.level <= b.preyLimit() && d > 3 && d <= huntTravel && !slices.Contains(near, g.at) {
			near = append(near, g.at)
		}
	}
	if len(near) == 0 {
		return b.randomGoal()
	}
	slices.SortFunc(near, func(p, q point) int { return cmp.Compare(b.at.distance(p), b.at.distance(q)) })
	return near[rand.IntN(min(len(near), 3))] // 從最近的三處挑，大家才會分散
}

// friendGoal 找畫面內的主人或別的機器人，沒有就隨便走走。
func (b *companion) friendGoal() point {
	if owner, ok := b.owner(); ok {
		return owner.at
	}
	for _, a := range b.actors {
		if a.player && b.crew.member(a.name) != nil {
			return a.at
		}
	}
	return b.randomGoal()
}

// preyLimit 是敢打的最高等級。血量充足時才敢打比自己強的；新手村最弱的怪也有 2 級。
func (b *companion) preyLimit() byte {
	if b.hp*10 >= b.maxHP*7 {
		return b.level + 2 + b.level/5
	}
	return b.level
}

// prey 找最近、打得過的怪物。
func (b *companion) prey(now time.Time) (int32, bool) {
	limit := b.preyLimit()
	best, found := int32(0), false
	for id, a := range b.actors {
		if !a.monster || a.level > limit || now.Before(b.skip[id]) {
			continue
		}
		d := b.at.distance(a.at)
		if d <= huntRange && (!found || d < b.at.distance(b.actors[best].at)) {
			best, found = id, true
		}
	}
	return best, found
}

// fight 打目前的目標；沒有目標或打不到時 ok 是 false。
func (b *companion) fight(now time.Time) (pkt *packet.Writer, wait time.Duration, ok bool) {
	if b.target == 0 {
		return nil, 0, false
	}
	enemy, seen := b.actors[b.target]
	if !seen {
		b.target = 0
		return nil, 0, false
	}
	d := b.at.distance(enemy.at)
	if d <= spellRange && now.After(b.nextSpell) && now.Before(b.targetBy) {
		if s := b.bestAttack(); s != nil {
			b.nextSpell = now.Add(2 * time.Second)
			return castSpell(s.SkillID, b.target, enemy.at), thinkEvery, true
		}
	}
	if d <= 1 && now.Before(b.targetBy) {
		if now.Before(b.nextAttack) {
			return nil, b.nextAttack.Sub(now), true
		}
		b.heading = b.at.headingTo(enemy.at)
		b.nextAttack = now.Add(b.attackEvery())
		w := packet.NewWriterWithOpcode(packet.C_OPCODE_ATTACK)
		w.WriteD(b.target)
		w.WriteH(uint16(enemy.at.x))
		w.WriteH(uint16(enemy.at.y))
		return w, thinkEvery, true
	}
	if now.Before(b.targetBy) {
		if pkt, wait, ok := b.walk(enemy.at, 1); ok {
			return pkt, wait, true
		}
	}
	b.skip[b.target] = now.Add(time.Minute)
	b.target = 0
	return nil, 0, false
}

// idle 站著：轉向面前的主人、做動作、聊天。
func (b *companion) idle(now time.Time) (*packet.Writer, time.Duration) {
	if owner, ok := b.owner(); ok && facing(owner, b.at) {
		if h := b.at.headingTo(owner.at); h != b.heading {
			b.heading = h
			w := packet.NewWriterWithOpcode(packet.C_OPCODE_CHANGE_DIRECTION)
			w.WriteC(h)
			return w, thinkEvery
		}
	}
	b.chat(now)
	if rand.IntN(200) == 0 { // 平均一分鐘一次
		return emote(emotes[rand.IntN(len(emotes))]), thinkEvery
	}
	return nil, thinkEvery
}

// facing 判斷 a 是不是站在 at 的旁邊並面向它。
func facing(a actor, at point) bool {
	return a.at != at && a.at.step(a.heading) == at
}

// walk 往 goal 走一步，走到 reach 格以內為止；找不到路時 ok 是 false。
func (b *companion) walk(goal point, reach int32) (pkt *packet.Writer, wait time.Duration, ok bool) {
	taken := make(map[point]bool, len(b.actors))
	for _, a := range b.actors {
		taken[a.at] = true
	}
	heading, ok := route(b.at, waypoint(b.at, goal), reach, func(from point, h byte) bool {
		return !taken[from.step(h)] && b.crew.maps.IsPassableIgnoreOccupant(b.mapID, from.x, from.y, int(h))
	})
	if !ok {
		return nil, 0, false
	}
	b.at, b.heading = b.at.step(heading), heading
	w := packet.NewWriterWithOpcode(packet.C_OPCODE_MOVE)
	w.WriteH(uint16(b.at.x))
	w.WriteH(uint16(b.at.y))
	w.WriteC(heading ^ 0x49)
	return w, b.stepEvery(), true
}

// waypoint 是往 goal 走時這一段的目的地；goal 超過找路的範圍時，先往那個方向走一段。
func waypoint(from, goal point) point {
	const leg = walkRange - 5
	d := from.distance(goal)
	if d <= walkRange {
		return goal
	}
	return point{from.x + (goal.x-from.x)*leg/d, from.y + (goal.y-from.y)*leg/d}
}

// route 找出從 from 走到 goal 的 reach 格內的第一步。走不到時先走到能到的最近的地方；
// 太遠、已經在範圍內或無法更靠近時 ok 是 false。
func route(from, goal point, reach int32, open func(from point, heading byte) bool) (first byte, ok bool) {
	const (
		maxRange = walkRange // 只在這個範圍內找
		maxSeen  = 7000      // 最多看幾格，要能涵蓋整個範圍
	)
	if d := from.distance(goal); d <= reach || d > maxRange {
		return 0, false
	}
	type node struct {
		at    point
		first byte
	}
	queue := []node{{at: from}}
	seen := map[point]bool{from: true}
	nearest := from.distance(goal)
	for i := 0; i < len(queue) && len(seen) < maxSeen; i++ {
		n := queue[i]
		toward := n.at.headingTo(goal) // 先試正對目標的方向，路線比較直
		for turn := range byte(8) {
			h := (toward + turn) % 8
			next := n.at.step(h)
			if seen[next] || from.distance(next) > maxRange || !open(n.at, h) {
				continue
			}
			seen[next] = true
			step := n.first
			if i == 0 {
				step = h
			}
			d := next.distance(goal)
			if d <= reach {
				return step, true
			}
			if d < nearest {
				nearest, first, ok = d, step, true
			}
			queue = append(queue, node{next, step})
		}
	}
	return first, ok
}

// stepEvery 是走一步的時間，與真的客戶端播放動作的速度相同。
func (b *companion) stepEvery() time.Duration {
	return scaled(b.crew.sprites, 640, b.haste, b.brave, func(s *data.SprTable) int { return s.GetMoveSpeed(int(b.gfx), int(b.weapon)) })
}

// attackEvery 是攻擊一次的時間。
func (b *companion) attackEvery() time.Duration {
	return scaled(b.crew.sprites, 1000, b.haste, 0, func(s *data.SprTable) int { return s.GetAttackSpeed(int(b.gfx), int(b.weapon)+1) })
}

func scaled(sprites *data.SprTable, fallback int, haste, brave byte, speed func(*data.SprTable) int) time.Duration {
	ms := fallback
	if sprites != nil {
		if v := speed(sprites); v > 0 {
			ms = v
		}
	}
	factor := 1.05 // 比理論值慢一點，不會被伺服器當成加速
	if haste == 1 {
		factor *= 0.75
	}
	switch brave {
	case 1, 4:
		factor *= 0.75
	case 3:
		factor *= 0.87
	}
	return time.Duration(float64(ms) * factor * float64(time.Millisecond))
}

func useItem(id int32) *packet.Writer {
	w := packet.NewWriterWithOpcode(packet.C_OPCODE_USE_ITEM)
	w.WriteD(id)
	return w
}

func castSpell(skill, target int32, at point) *packet.Writer {
	w := packet.NewWriterWithOpcode(packet.C_OPCODE_USE_SPELL)
	w.WriteC(byte((skill - 1) / 8))
	w.WriteC(byte((skill - 1) % 8))
	w.WriteD(target)
	w.WriteH(uint16(at.x))
	w.WriteH(uint16(at.y))
	return w
}

// emotes 是 Alt+1～4 的動作：敬禮、歡呼、挑釁、思考。
var emotes = []byte{68, 69, 67, 66}

func emote(action byte) *packet.Writer {
	w := packet.NewWriterWithOpcode(packet.C_OPCODE_ACTION)
	w.WriteC(action)
	return w
}
