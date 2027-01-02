package main

import (
	"cmp"
	"fmt"
	"iter"
	"slices"
	"time"

	"github.com/l1jgo/server/internal/data"

	"github.com/l1jgo/server/internal/net/packet"
)

// ============================================================
// 隊伍：13 級離開隱藏之谷以後沒有免費的治療，一個人打一隻怪掉的血要坐好幾分鐘才補得回來。
// 自己練功時編成四、五人一隊：很快打倒、受的傷大家分擔，就不太需要喝水。
// 隊長挑地方、挑怪，人到齊才出發，血不夠時整隊一起休息。
// ============================================================

const (
	squadFull  = 3                // 一個隊長至少帶幾個人；先把人不夠的隊伍補滿
	squadMost  = 4                // 最多帶幾個人：打得比較快、傷有人分擔，抵得過經驗分得比較薄
	squadNear  = 3                // 跟到隊長幾格內
	squadFresh = 15 * time.Second // 多久沒有近況就當作不在
	squadGrace = time.Minute      // 隊長沒有消息時，隊員等他多久
	squadWait  = 15 * time.Second // 隊長一次最多停下來等落後的人多久
	eliteLife  = 1200             // 滿血這麼多的人不怕附近的怪物，兩個人一隊就好，人多只是分掉經驗
	squadGap   = 6                // 等級差幾級以內才編在一起：經驗照等級分，也打不了同樣的怪物
	squadBand  = 8                // 離隊長幾格內算在隊伍裡
	squadReach = 400              // 隊長在同一張地圖的幾格內才去找他，再遠一個人趕路太危險
	squadSoon  = 16               // 幾格內的隊友幾秒就到，開打時算得上幫手；要比 squadLag 大，否則隊長不等人又不敢打
	squadLag   = 14               // 落後超過幾格，隊長才停下來等；太近就等會走走停停
	squadStray = 60               // 幾格內落後的人才等；這個距離內他自己會跟上，不必回村集合
	pullFrom   = 8                // 隊長離怪物幾格內時，拿弓和放魔法的就先把怪物引過來，省下一半走路的時間
	rallyFor   = 2 * time.Minute  // 回村裡集合，連走路最多花多久
	rallyStay  = 45 * time.Second // 到了村裡，最多等大家買東西多久
	rallyEvery = 4 * time.Minute  // 隔多久才再集合一次；回村買水的話加倍
	scrollFrom = 60               // 離集合的地方超過幾格，就用卷軸回去
	townNear   = 40               // 卷軸送到離集合點幾格內才算回得去
	squadDry   = 3                // 平均每人剩幾瓶水以下，才一起回村買
	squadHaul  = 6                // 平均每人買得起幾瓶以上，才值得跑一趟
	frontWater = 20               // 有幾瓶水以上才接手走在最前面
	frontDry   = 10               // 走在最前面的人剩不到幾瓶水，就換別人
	squadHurt  = 60               // 隊伍平均血量低於幾 % 就一起休息
	squadHale  = 85               // 休息到幾 %
	squadWeak  = 40               // 有人血量低於幾 % 也休息，等他回到六成
	squadRest  = 90 * time.Second // 一次最多休息多久
	squadParty = time.Minute      // 隔多久邀一次還沒入隊的隊員

	bottleGold = 50               // 一瓶治癒藥水連稅大約多少錢
	bottleHeal = 15               // 一瓶大約補多少血
	sitting    = 0.4              // 坐著時一個人平均每秒回多少血
	shopStop   = 20 * time.Second // 在村裡買一趟東西大約要多久

	whySquad = "去找隊長"
	whyRally = "去集合"
)

// rally 是第一個基地：銀騎士村中間，商店多，13 級離開隱藏之谷時也會被送到這裡。
var rally = place{4, point{33084, 33391}}

// squadding 判斷現在要不要編隊：自己練功、已經離開隱藏之谷。
func (b *companion) squadding() bool {
	return b.growing() && b.grown() && b.mode == modeFree && !inValley(b.mapID) && !b.graduating()
}

// grown 判斷是不是不靠隱藏之谷了：13 級以上，或是那裡太擠而提早離開。
func (b *companion) grown() bool { return b.level >= tutorBelow || b.weaned && b.level >= leaveLevel }

// leads 是能當隊長的職業：耐打的，或伺服器會給隊伍經驗加成的王族。
func leads(class int) bool {
	return class == classRoyal || class == classKnight || class == classDragonKnight
}

// member 是編進小隊的隊員。
type member struct {
	captain string
	when    time.Time // 最近一次確認隊長還在
	since   time.Time // 什麼時候開始跟他
}

// follow 讓 who 跟著 captain。呼叫端要持有 mu。
func (c *crew) follow(who, captain string, now time.Time) {
	if old, had := c.squads[who]; !had || old.captain != captain {
		c.part(who)
		if c.squads == nil {
			c.squads, c.bands = map[string]member{}, map[string]map[string]bool{}
		}
		if c.bands[captain] == nil {
			c.bands[captain] = map[string]bool{}
		}
		c.bands[captain][who] = true
		c.squads[who] = member{captain, now, now}
	}
	c.squads[who] = member{captain, now, c.squads[who].since}
}

// part 讓 who 離開隊伍。呼叫端要持有 mu。
func (c *crew) part(who string) {
	old, had := c.squads[who]
	if !had {
		return
	}
	delete(c.squads, who)
	delete(c.bands[old.captain], who)
	if len(c.bands[old.captain]) == 0 {
		delete(c.bands, old.captain)
	}
}

// able 判斷 who 現在能不能編隊。呼叫端要持有 mu。
func (c *crew) able(who string, now time.Time) bool {
	p, ok := c.posts[who]
	return ok && p.squad && c.members[who] != nil && now.Sub(p.when) < squadFresh
}

// following 是 captain 帶了幾個人，不算暫時離隊的。呼叫端要持有 mu。
func (c *crew) following(captain string, now time.Time) (n int) {
	for who := range c.bands[captain] {
		if c.able(who, now) {
			n++
		}
	}
	return n
}

// enlist 回傳自己的隊長；自己就是隊長或沒有人可以跟時是空的。changed 代表換了隊長。
func (c *crew) enlist(name string, now time.Time) (captain string, changed bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	able := func(who string) bool { return c.able(who, now) }
	if !able(name) {
		c.part(name)
		return "", false
	}
	if p := c.posts[name]; p.mentor || p.solo() { // 自己帶隊或自己打，不跟別人
		c.part(name)
		if !p.mentor {
			for who := range c.bands[name] { // 輪到自己練了，本來帶著的人去找別的隊伍
				c.part(who)
			}
		}
		return "", false
	}
	size := func(captain string) int { return c.following(captain, now) }
	if c.adrift(name, now) {
		c.part(name)
		return "", true
	}
	old, had := c.squads[name]
	if had && (c.missed(name, old.captain, now) || c.surplus(name, old.captain)) {
		c.part(name)
		old, had = member{}, false
	}
	if lead := c.posts[old.captain]; had && !lead.mentor && able(old.captain) && levelGap(lead, c.posts[name]) > squadGap {
		c.part(name) // 他升得太快，跟著去的地方自己打不動
		old, had = member{}, false
	}
	mentor := ""
	if !c.mentored(name) {
		mentor = c.mentorFor(name, able, size)
	}
	if had && able(old.captain) && mentor == "" {
		c.follow(name, old.captain, now)
		return old.captain, false
	}
	if p, known := c.posts[old.captain]; mentor == "" && had && known && p.squad && now.Sub(old.when) < squadGrace {
		return "", false // 等他回來，先自己練
	}
	c.part(name)
	if mentor != "" {
		for who := range c.bands[name] { // 原本跟著自己的人，自己去找別的隊伍
			c.part(who)
		}
		c.follow(name, mentor, now)
		return mentor, true
	}
	if size(name) > 0 { // 已經有人跟著自己
		if lead := c.merge(name, now); lead != "" {
			return lead, true
		}
		return c.yield(name, now), false
	}
	best := c.captainFor(name, now)
	if best == "" {
		return "", false
	}
	c.follow(name, best, now)
	return best, !had || best != old.captain
}

// levelGap 是兩個人差幾級。
func levelGap(p, q post) byte { return max(p.level, q.level) - min(p.level, q.level) }

// solo 判斷是不是自己打就好：很強的人在怪物密集的村外，等隊友的時間比打怪還久；
// 其他人輪到自己練的時候也是，但是去地下或很遠的野外時整隊去，除非是大陸上開闊的野外。
func (p post) solo() bool {
	home := camps[p.camp]
	return p.life >= eliteLife && home.from >= strongFrom && !home.deep() || p.lone && (!home.deep() || home.open())
}

// squadRoom 是當隊長時最多帶幾個人。
func (p post) squadRoom() int {
	switch {
	case p.mentor:
		return mentorMost
	case p.solo():
		return 0
	case p.life >= eliteLife && !camps[p.camp].deep(): // 出征要整隊去
		return 1
	}
	return squadMost
}

// front 是這個人有多適合走在最前面，0 代表不行。走在前面的人受的傷最多，十分鐘就喝掉一整袋，
// 而袋子裡的水不能給別人，所以有水的先上；水量相同時讓耐打的上。enough 是至少要有幾瓶才算有水。
func (p post) front(enough int32) int {
	switch {
	case p.class == classWizard || p.class == classIllusionist:
		return 0
	case leads(p.class) && p.water >= enough:
		return 4
	case p.water >= enough:
		return 3
	case leads(p.class):
		return 2
	}
	return 1
}

// yield 把隊長讓給旁邊更適合走在前面的隊員，回傳新的隊長；不用讓時是空的。呼叫前要先鎖住 c.mu。
func (c *crew) yield(name string, now time.Time) string {
	me, heir := c.posts[name], ""
	enough := int32(frontDry)
	if camps[me.camp].within(me.mapID, me.at, townNear) { // 出發前就先換好，不要走到半路才發現水不夠
		enough = frontWater
	}
	best, most := me.front(enough), int32(0)
	for who := range c.bands[name] {
		p, ok := c.posts[who]
		if !ok || c.members[who] == nil || !p.squad || now.Sub(p.when) >= squadFresh || p.hp < 50 || p.mapID != me.mapID || p.at.distance(me.at) > squadBand {
			continue
		}
		fit := p.front(frontWater)
		if fit > best || heir != "" && fit == best && cmp.Or(cmp.Compare(p.water, most), cmp.Compare(heir, who)) > 0 {
			heir, best, most = who, fit, p.water
		}
	}
	if heir == "" {
		return ""
	}
	c.part(heir)
	for who := range c.bands[name] {
		c.follow(who, heir, now)
	}
	c.follow(name, heir, now)
	c.relay(name, heir)
	return heir
}

// astray 判斷是不是離大家練功的地方太遠，找不到隊伍。
func (b *companion) astray() bool {
	return b.squadding() && !b.hunts(b.mapID, b.at, squadReach)
}

// appeal 是帶著 size 個人的隊長有多值得跟：先補滿快滿的隊伍，再加入已經滿的，最後才找落單的人重新組隊。
func appeal(size int) int {
	switch {
	case size == 0:
		return 0
	case size >= squadFull:
		return 1
	}
	return 1 + size
}

func compareBool(a, b bool) int {
	switch {
	case a == b:
		return 0
	case a:
		return 1
	}
	return -1
}

// band 是跟著自己的所有隊員，不管在哪裡；自己不是隊長時是空的。
func (b *companion) band() map[string]post {
	all := map[string]post{}
	for who, p := range b.followers() {
		all[who] = *p
	}
	return all
}

// followers 一個一個看 band 的人，不另外抄一份；看到的是大家共用的快照，不可以修改。
func (b *companion) followers() iter.Seq2[string, *post] {
	return func(yield func(string, *post) bool) {
		if !b.squadding() || b.captain != "" {
			return
		}
		if bd := b.crew.glimpse(); bd != nil {
			if _, follows := bd.squads[b.charName]; !follows { // 剛接手帶隊時，快照還以為自己跟著別人；要看最新的名冊，不然會以為只剩自己一個人
				for _, who := range bd.bands[b.charName] {
					if p := bd.posts[who]; p != nil && !yield(who, &p.post) {
						return
					}
				}
				return
			}
		}
		for who, p := range b.enrolled() {
			if !yield(who, &p) {
				return
			}
		}
	}
}

// enrolled 是最新名冊上跟著自己的人；抄一份，看的時候才不用拿著鎖。
func (b *companion) enrolled() map[string]post {
	all := map[string]post{}
	b.crew.mu.Lock()
	defer b.crew.mu.Unlock()
	for who := range b.crew.bands[b.charName] {
		if p, ok := b.crew.posts[who]; ok && b.crew.members[who] != nil {
			all[who] = p
		}
	}
	return all
}

// squad 是和自己同一隊、在 reach 格內的隊友；沒有編隊時是空的。
func (b *companion) squad(reach int32) map[string]post {
	near := map[string]post{}
	for name, p := range b.beside(reach) {
		near[name] = *p
	}
	return near
}

// beside 一個一個看 squad 的人，隊長在第一個。一次決定要看好幾遍，所以不另外抄一份；
// 看到的是大家共用的快照，不可以修改。
func (b *companion) beside(reach int32) iter.Seq2[string, *post] {
	return func(yield func(string, *post) bool) {
		if !b.squadding() {
			return
		}
		bd := b.crew.glimpse()
		if bd == nil {
			for name, p := range b.huddle(reach) {
				if !yield(name, &p) {
					return
				}
			}
			return
		}
		meet := func(name string) bool {
			p := bd.posts[name]
			return p == nil || name == b.charName || p.mapID != b.mapID || b.at.distance(p.at) > reach || yield(name, &p.post)
		}
		captain, band := bd.team(b.charName)
		if !meet(captain) {
			return
		}
		for _, name := range band {
			if !meet(name) {
				return
			}
		}
	}
}

// huddle 是人少、沒有快照時的 squad：從最新的名冊抄一份，看的時候才不用拿著鎖。
func (b *companion) huddle(reach int32) map[string]post {
	near := map[string]post{}
	join := func(name string) {
		p, ok := b.crew.posts[name]
		if ok && name != b.charName && b.crew.members[name] != nil && p.mapID == b.mapID && b.at.distance(p.at) <= reach {
			near[name] = p
		}
	}
	b.crew.mu.Lock()
	defer b.crew.mu.Unlock()
	captain := b.charName
	if m, follows := b.crew.squads[captain]; follows {
		captain = m.captain
	}
	join(captain)
	for name := range b.crew.bands[captain] {
		join(name)
	}
	return near
}

// squadHelp 是 reach 格內的隊友加起來有自己的幾倍強。隊長的火力比較強，隊員保守一點算。
func (b *companion) squadHelp(reach int32) float64 {
	help := 0.0
	for _, p := range b.beside(reach) {
		if p.hp < 50 {
			continue
		}
		power := b.strength(p)
		if p.alone { // 手上的打完才能過來
			power /= 2
		}
		help += power
	}
	return help
}

// strength 是一個隊友大約有自己的幾倍強。
func (b *companion) strength(p *post) float64 {
	power := 0.5
	if leads(p.class) {
		power = 1
	}
	if leads(b.class) {
		power *= 0.8
	}
	return power * float64(p.level) / float64(max(b.level, 1))
}

// hurtKey 是估算過的魔法傷害：哪一種怪物、打在魔防多少的人身上。
type hurtKey struct {
	npcID int32
	mr    int16
}

// asSoftest 讓接下來的估算只算一個人受的傷，而且是隊伍裡魔防最低的那個人；回傳的函式會還原。
// 帶隊的人魔防很高，照自己算會以為不痛，結果隊員一次全倒。
func (b *companion) asSoftest() (restore func()) {
	crowd, mr := b.crowd, b.mr
	b.crowd, b.mr = 0, b.softest
	return func() { b.crowd, b.mr = crowd, mr }
}

// scorch 是這種怪放一次範圍魔法，隊伍裡魔防最低的人大約受多少傷；不會放時是 0。
func (b *companion) scorch(t *data.NpcTemplate) float64 {
	if t == nil || b.crew.book == nil {
		return 0
	}
	key := hurtKey{t.NpcID, int16(b.softest)}
	if hurt, known := b.crew.blasts.load(key); known {
		return hurt
	}
	defer b.asSoftest()()
	hurt := 0.0
	for _, trick := range b.crew.book.tricks.Get(t.NpcID) {
		if s := b.crew.book.skills.Get(int32(trick.SkillID)); trick.Type == 2 && s != nil && s.Area != 0 {
			hurt = max(hurt, b.magicHurt(trick))
		}
	}
	b.crew.blasts.store(key, hurt)
	return hurt
}

// jolt 是這種怪最痛的一次魔法平均多少傷害；不會放攻擊魔法時是 0。
func (b *companion) jolt(t *data.NpcTemplate) float64 {
	if t == nil || b.crew.book == nil {
		return 0
	}
	key := hurtKey{t.NpcID, int16(b.softest)}
	if hurt, known := b.crew.jolts.load(key); known {
		return hurt
	}
	defer b.asSoftest()()
	hurt := 0.0
	for _, trick := range b.crew.book.tricks.Get(t.NpcID) {
		if trick.Type == 2 {
			hurt = max(hurt, b.magicHurt(trick))
		}
	}
	b.crew.jolts.store(key, hurt)
	return hurt
}

// unlucky 是骰得比較高時，傷害是平均的幾倍。
const unlucky = 1.3

// felled 判斷會不會被一次魔法打倒。這種魔法不常放，平均起來不痛，但只要中一次就倒下。
func (b *companion) felled(group []actor, hp int32) bool {
	left := min(hp, b.maxHP) // 有隊友分擔時 hp 會大於滿血，但魔法只打一個人
	if b.squadding() && b.frail > 0 {
		left = min(left, b.frail)
	}
	return slices.ContainsFunc(group, func(a actor) bool { return b.jolt(a.foe)*unlucky >= float64(left) })
}

// deadly 判斷這種怪物是不是會主動攻擊、又兩次魔法就能打倒自己或血最少的隊員，例如說話之島的長者。
// 魔法只打一個人，隊友再多也分擔不了，所以不去惹牠，也不去牠出沒的地方。跟著主人時只怕一次就倒的。
func (b *companion) deadly(t *data.NpcTemplate) bool {
	if t == nil || !t.Agro {
		return false
	}
	least, casts := b.maxHP, 1.0
	if b.growing() {
		casts = 2
		if b.squadding() && b.frail > 0 {
			least = min(least, b.frail)
		}
	}
	return b.jolt(t)*unlucky*casts >= float64(least)
}

// blown 判斷這群怪物一起放範圍魔法時，血最少的隊員撐不撐得過去。
func (b *companion) blown(group []actor) bool {
	if b.frail == 0 {
		return false
	}
	total := 0.0
	for _, a := range group {
		total += b.scorch(a.foe)
	}
	return total*1.5 > float64(b.frail)
}

// weakest 是整隊滿血時血最少的人有多少血，以及最低的魔防。
func (b *companion) weakest() (least int32, mr int) {
	least, mr = b.maxHP, b.mr
	for _, p := range b.followers() {
		if p.life > 0 {
			least = min(least, p.life)
			mr = min(mr, p.mr)
		}
	}
	return least, mr
}

// shared 是有幫手時，受的傷大約由幾個人分擔。
func (b *companion) shared(help float64) float64 { return 1 + help*0.75 }

// orders 是隊長正在打、自己該幫忙的怪物；隊長沒有在打時，幫被攻擊或叫大家過去的隊友。
func (b *companion) orders(now time.Time) (int32, bool) {
	if id, ok := b.captainFoe(now); ok {
		return id, true
	}
	for _, p := range b.beside(followFar) {
		if a, seen := b.actors[p.target]; seen && (p.hunted || p.calls) && a.monster && !now.Before(b.skip[p.target]) && !now.Before(b.distant[p.target]) {
			return p.target, true
		}
	}
	return 0, false
}

func (b *companion) captainFoe(now time.Time) (int32, bool) {
	p, ok := b.captainPost(now)
	if !ok || p.mapID != b.mapID || p.target == 0 || b.at.distance(p.at) > followFar {
		return 0, false
	}
	a, seen := b.actors[p.target]
	if !seen || !a.monster || now.Before(b.skip[p.target]) || now.Before(b.distant[p.target]) {
		return 0, false
	}
	gap := p.at.distance(a.at)
	pull := !p.mentor && b.reach() > 1 && gap <= pullFrom && b.hp*10 >= b.maxHP*7 && b.scorch(a.foe) == 0
	if p.mentor && !p.hunted { // 這種怪物打在自己身上很痛，一定要等牠盯著帶隊的人
		return 0, false
	}
	if gap > 2 && !p.hunted && !pull && p.class != classElf { // 等隊長先靠近，怪物才會打他；拿弓的隊長不會靠近
		return 0, false
	}
	return p.target, true
}

func (b *companion) captainPost(now time.Time) (post, bool) {
	if b.captain == "" || !b.squadding() {
		return post{}, false
	}
	if bd := b.crew.glimpse(); bd != nil {
		p := bd.posts[b.captain]
		if p == nil || now.Sub(p.when) >= squadFresh {
			return post{}, false
		}
		return p.post, true
	}
	b.crew.mu.Lock()
	defer b.crew.mu.Unlock()
	p, ok := b.crew.posts[b.captain]
	return p, ok && now.Sub(p.when) < squadFresh
}

const enlistEvery = 2 * time.Second // 多久重新編隊一次

// reassigned 判斷上次編隊之後，隊長是不是把隊伍交給別人了：他已經要回村裡，不能再照他的狀況做決定。
func (b *companion) reassigned() bool {
	if b.captain == "" {
		return false
	}
	if bd := b.crew.glimpse(); bd != nil {
		return bd.when.After(b.nextEnlist.Add(-enlistEvery)) && bd.squads[b.charName].captain != b.captain
	}
	b.crew.mu.Lock()
	defer b.crew.mu.Unlock()
	return b.crew.squads[b.charName].captain != b.captain
}

// march 讓隊員跟著隊長走；ok 是 false 代表沒有隊長，自己決定要做什麼。
func (b *companion) march(now time.Time) (pkt *packet.Writer, wait time.Duration, ok bool) {
	if now.After(b.nextEnlist) || b.reassigned() {
		b.nextEnlist = now.Add(enlistEvery)
		captain, changed, teamed := "", false, b.squadding()
		if b.growing() && b.level < tutorBelow {
			b.weaned = b.crew.wean(b.charName, now)
		}
		if b.growing() && b.grown() {
			b.camp = b.crew.settle(b.charName, now)
		}
		if b.squadding() {
			captain, changed = b.crew.enlist(b.charName, now)
		} else {
			changed = teamed // 要回隱藏之谷，不跟大家一起了
		}
		if changed && now.Sub(b.partyAt) < partyFresh { // 換了隊長，先離開原本的隊伍
			b.partyAt = time.Time{}
			b.later(0, packet.NewWriterWithOpcode(packet.C_OPCODE_LEAVE_PARTY))
		}
		if captain != "" && captain != b.captain { // 換了隊長，馬上改去他的基地
			b.camp = b.crew.settle(b.charName, now)
		}
		b.captain = captain
		b.muster(now)
	}
	p, ok := b.captainPost(now)
	b.guided = ok && p.mentor
	if !ok {
		if b.trip.why == whySquad {
			b.trip = journey{}
		}
		return b.regroup(now)
	}
	if p.mentor && !p.delving && (p.mapID != b.mapID || b.at.distance(p.at) > squadStray) { // 帶大家去地下時要跟上去，不是等他來接
		return b.awaitMentor(now)
	}
	b.keepPace(p)
	b.rallyBy, b.huddleBy = time.Time{}, time.Time{}                         // 剛把隊長讓給別人時，原本的安排不算了
	if p.homing && (p.scroll || b.base().within(p.mapID, p.at, squadBand)) { // 隊長要大家回村裡
		if b.atBase(townNear) {
			b.trip = journey{}
			pkt, wait = b.idle(now)
			return pkt, wait, true
		}
		if pkt := b.homeward(now); pkt != nil {
			return pkt, 2 * time.Second, true
		}
	}
	d := b.at.distance(p.at)
	if p.mapID == b.mapID && d <= squadNear {
		if b.trip.why != "" {
			b.trip = journey{}
		}
		pkt, wait = b.idle(now)
		return pkt, wait, true
	}
	if p.mapID == b.mapID && d <= rescueRange && !b.roundabout() {
		if pkt, wait, ok := b.walk(p.at, squadNear-1); ok {
			b.trip = journey{}
			return pkt, wait, true
		}
	}
	if b.trip.why != whySquad || b.trip.place.mapID != p.mapID || b.trip.place.at.distance(p.at) > followFar {
		if now.Before(b.nextMarch) && b.trip.why != whySquad {
			return nil, 0, false
		}
		trip, found := b.tripHome(place{p.mapID, p.at}, squadNear, whySquad, now)
		if !found || b.tooFar(trip, now) {
			b.nextMarch = now.Add(shopCheck)
			return nil, 0, false
		}
		b.trip = trip
	}
	return b.travel(now)
}

// muster 讓隊長把旁邊還沒入隊的隊員邀進隊伍。
func (b *companion) muster(now time.Time) {
	if b.captain != "" || now.Before(b.nextMuster) || !b.squadding() {
		return
	}
	for _, p := range b.beside(partyRange) {
		if !p.partied {
			b.nextMuster = now.Add(squadParty)
			b.recruitBy, b.invited = now.Add(recruitFor), map[int32]invitation{}
			return
		}
	}
}

// recruits 判斷要不要邀這個人入隊：自己練功時只邀自己的隊員，不去打擾主人。
func (b *companion) recruits(name string) bool {
	if !b.squadding() {
		return true
	}
	for mate := range b.beside(partyRange) {
		if mate == name {
			return true
		}
	}
	return false
}

// teamed 判斷自己是不是在一支隊伍裡。
func (b *companion) teamed() bool {
	if !b.squadding() || b.captain != "" {
		return b.squadding()
	}
	for range b.followers() {
		return true
	}
	return false
}

// scattered 判斷有沒有隊員落後：隊長先等一下再去找下一隻。出征的路上，正在打怪或休息的也要等，不然走到一半就散了。
func (b *companion) scattered() bool {
	for _, p := range b.followers() {
		d := b.at.distance(p.at)
		if p.mapID == b.mapID && d > squadLag && d <= squadStray && (b.delving || p.follows && p.hp >= 50) {
			return true
		}
	}
	return false
}

// scrollsHome 判斷在這裡用回家的卷軸，會不會送回基地；伺服器會送到最近的城鎮。
func (b *companion) scrollsHome() bool {
	to := b.nearestTown()
	return b.base().within(to.mapID, to.at, townNear)
}

// homeScroll 是一張現在用了會回到集合村莊的卷軸，沒有時是 0。
func (b *companion) homeScroll() int32 {
	if !b.scrollsHome() {
		return 0
	}
	return b.townScroll()
}

// townScroll 是一張回村莊的卷軸，不管會送到哪一個村莊；沒有時是 0。
func (b *companion) townScroll() int32 {
	return cmp.Or(b.find(ivoryHomeID), b.find(homeScrollID))
}

// deserted 判斷是不是大家都跟著隊長回村了，只剩自己還在這裡打。
func (b *companion) deserted(now time.Time) bool {
	p, ok := b.captainPost(now)
	return ok && (p.homing || b.base().within(p.mapID, p.at, squadBand)) && !b.atBase(squadBand) && b.squadHelp(squadSoon) == 0 && !b.reassigned()
}

// homeward 用卷軸回集合的村莊；已經在附近或沒有卷軸時是 nil。
func (b *companion) homeward(now time.Time) *packet.Writer {
	scroll := b.homeScroll()
	if scroll == 0 || now.Before(b.nextHome) || b.atBase(scrollFrom) {
		return nil
	}
	b.nextHome, b.nextShop, b.trip = now.Add(shopStop), time.Time{}, journey{} // 到了馬上去買東西
	return useItem(scroll)
}

// bottles 是帶著 gold 元回村裡，大約會買幾瓶水；room 是還背得動幾瓶。
func bottles(gold, water, room int32) int32 {
	full := int32(potionsFull)
	if gold > stockGold {
		full = stockFull
	}
	return max(min(gold/bottleGold, room, full-water), 0)
}

// refill 是現在回村裡大約補得到幾瓶水，血盟倉庫領得到的錢也算進去。
func (b *companion) refill() int32 {
	gold := b.purse() + b.grant
	if b.saving() && gold >= potionBagGold {
		return caseBottles
	}
	return bottles(gold, b.potions(), b.canCarry())
}

// worthRestock 判斷整隊現在回村買水划不划算：買得到的水要夠多，補的血也要比同樣的時間坐著回的多。
// 身上只夠買幾瓶時，不如留在原地打怪存錢。
func (b *companion) worthRestock(band map[string]post) bool {
	water := b.refill()
	people, scrolls := int32(1), b.homeScroll() != 0
	for _, p := range band {
		if p.mapID != b.mapID || b.at.distance(p.at) > squadStray {
			continue
		}
		people++
		water += p.refill
		scrolls = scrolls && p.scroll
	}
	if b.pooling(band) { // 大家湊得出一份魔法袋的錢
		water = max(water, caseBottles)
	}
	steps := float64(b.at.distance(b.base().at)) * detourRate
	if b.delving {
		steps = delveSteps
	}
	walk := steps * b.stepEvery().Seconds()
	trip := walk + shopStop.Seconds()
	if !scrolls {
		trip += walk
	}
	return water >= people*squadHaul && float64(water)*bottleHeal > trip*float64(people)*sitting
}

// regroup 是隊長出發前要做的事：人不到一半或缺水時回村裡，大家血不夠就一起休息。
// ok 是 false 代表可以繼續練功。
func (b *companion) regroup(now time.Time) (pkt *packet.Writer, wait time.Duration, ok bool) {
	band := b.band()
	b.sortie(band, now)
	if len(band) == 0 {
		if b.trip.why == whyRally {
			b.trip = journey{}
		}
		b.rallyBy, b.huddleBy = time.Time{}, time.Time{}
		if (b.marooned() || b.parchedAlone()) && len(b.attackers(now)) == 0 {
			if pkt := b.homeward(now); pkt != nil {
				return pkt, 2 * time.Second, true
			}
		}
		return nil, 0, false
	}
	if len(b.attackers(now)) > 0 {
		return nil, 0, false
	}
	own := int32(100)
	if b.maxHP > 0 {
		own = b.hp * 100 / b.maxHP
	}
	least := int32(squadDry)
	if b.delving {
		least = delveDry
	}
	near, coming, busy, water, health, lowest, scrolls := int32(1), 0, 0, min(b.potions(), 2*least), own, own, true
	for _, p := range band {
		d := b.at.distance(p.at)
		if p.mapID != b.mapID || d > squadStray {
			continue
		}
		coming++
		scrolls = scrolls && p.scroll
		if !p.follows {
			busy++
		}
		if d > squadBand {
			continue
		}
		near++
		health += p.hp
		lowest = min(lowest, p.hp)
		water += min(p.water, 2*least) // 一個人有很多，別人還是會缺
	}
	if b.convoy(coming, len(band), now) {
		pkt, wait = b.idle(now)
		return pkt, wait, true
	}
	health /= near
	dry := water <= near*least || b.potions() <= fewWater // 大家的水會互相分，全隊都快喝完了才一起回村買；隊長快沒水又沒人能接手時也要回去
	restock := dry && b.worthRestock(band)
	pooling := !b.delving && b.atBase(townNear) && b.pooling(band) // 已經在村裡，湊好錢買了魔法袋再走
	gathered := coming*2 >= len(band) || b.mentor                  // 帶隊的人另外決定什麼時候回去接人
	muster, thin := !b.delving && b.balanced(band), b.thinned(coming+1)
	if gathered = gathered && !thin; muster && now.Before(b.rallyBy) { // 湊得齊去地下的隊伍，等每個人都到
		gathered = coming == len(band)
	}

	if b.rallyBy.IsZero() && now.After(b.noReturn) && (!gathered || restock || pooling || muster) && (thin || now.After(b.nextRally)) {
		b.rallyBy, b.nextRally, b.ralliedAt = now.Add(rallyFor), now.Add(rallyEvery), time.Time{}
		switch {
		case muster && b.stocked(band): // 隨時可以出發，不要集合到一半又散去打怪
			b.rallyBy, b.nextRally = now.Add(delveCall), now.Add(delveCall+delveAgain)
		case restock:
			b.nextRally = now.Add(2 * rallyEvery)
		}
		if b.delving {
			fmt.Printf("⛏ %s「%s」帶隊回村：在一起的 %d 個人（隊員共 %d 個），水 %d\n", now.Format(time.TimeOnly), b.charName, coming+1, len(band), water)
		}
	}
	if now.Before(b.rallyBy) {
		if b.atBase(squadBand) {
			stay := rallyStay
			if pooling {
				stay *= 2
			}
			if b.ralliedAt.IsZero() {
				b.ralliedAt, b.rallyBy = now, now.Add(2*rallyStay)
			}
			b.trip = journey{}
			stayed := now.Sub(b.ralliedAt)
			if stayed < stay && (stayed < squadWait/3 || !gathered || busy > 0 || pooling) { // 等大家到齊、買好東西
				pkt, wait = b.idle(now)
				return pkt, wait, true
			}
			b.rallyBy = time.Time{}
		} else {
			if pkt := b.homeward(now); (scrolls || b.delving) && pkt != nil {
				return pkt, 2 * time.Second, true
			}
			if b.trip.why != whyRally {
				if trip, found := b.tripHome(b.base(), squadNear, whyRally, now); found {
					b.trip = trip
				}
			}
			if b.trip.why == whyRally {
				if pkt, wait, ok := b.travel(now); ok {
					return pkt, wait, true
				}
			}
			b.rallyBy, b.noReturn = time.Time{}, now.Add(delveAgain) // 走不過去，就在這裡繼續，過一會兒再找路
			if b.mapID == b.base().mapID && !camps[b.camp].covers(b.mapID, b.at) {
				b.delving = false // 已經離開地下了，不算出征，不然每次都覺得人太少，一直想回去
				b.logTrek(true, now)
			}
		}
	} else {
		b.rallyBy = time.Time{}
		if b.trip.why == whyRally {
			b.trip = journey{}
		}
	}

	switch {
	case b.huddleBy.IsZero() && (health < squadHurt || lowest < squadWeak) && now.After(b.nextHuddle):
		b.huddleBy = now.Add(squadRest)
	case !b.huddleBy.IsZero() && (health >= squadHale && lowest >= squadHurt || now.After(b.huddleBy)):
		b.huddleBy, b.nextHuddle = time.Time{}, now.Add(squadRest/3)
	}
	if !b.huddleBy.IsZero() {
		pkt, wait = b.idle(now)
		return pkt, wait, true
	}
	return nil, 0, false
}
