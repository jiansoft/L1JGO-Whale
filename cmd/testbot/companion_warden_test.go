package main

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/l1jgo/server/internal/net/packet"
)

// guarding 是一支兩個人的隊伍，加上一個很強的護衛站在旁邊。
func guarding(t *testing.T) (warden, captain, archer *companion) {
	t.Helper()
	captain, archer = squadOf(t)
	warden = fighter(t, 60, eliteLife)
	warden.crew, warden.charName = captain.crew, "護衛"
	warden.mentor, warden.warden = true, true
	warden.mode, warden.exp, warden.mapID, warden.at = modeFree, 40000, captain.mapID, point{captain.at.x, captain.at.y + 1}
	captain.crew.members["護衛"], captain.crew.cfg.wardens, captain.crew.cfg.escort = warden, 1, true
	now := time.Now()
	for _, b := range []*companion{captain, archer, warden} {
		b.report(now)
	}
	archer.march(now)
	archer.report(now)
	warden.see(501, captain)
	warden.see(502, archer)
	return warden, captain, archer
}

func TestWardenConfig(t *testing.T) {
	cfg := companionConfig{owner: "主人", password: "x", bots: 2, prefix: "buddy", mentors: 1, mentorPrefix: "knight", wardens: 2, wardenPrefix: "guard"}
	if err := cfg.validate(true); err != nil {
		t.Fatal(err)
	}
	var got string
	for i := range cfg.total() {
		got += fmt.Sprintf("%s:%d:%v:%v ", cfg.account(i), cfg.class(i), cfg.isMentor(i), cfg.isWarden(i))
	}
	if want := "buddy01:1:false:false buddy02:3:false:false knight01:1:true:false guard01:1:true:true guard02:3:true:true "; got != want {
		t.Errorf("帳號與職業是 %s，應該是 %s", got, want)
	}
	cfg.skip = 1
	var turns []int
	for k := range cfg.total() - cfg.skip {
		turns = append(turns, cfg.turn(k))
	}
	if want := []int{2, 3, 4, 1}; !slices.Equal(turns, want) {
		t.Errorf("上線的順序是 %v，應該是很強的人先：%v", turns, want)
	}
	for _, change := range []func(*companionConfig){
		func(c *companionConfig) { c.wardens = -1 },
		func(c *companionConfig) { c.wardens = mostWardens + 1 },
		func(c *companionConfig) { c.wardenPrefix = "" },
		func(c *companionConfig) { c.wardenPrefix = c.prefix },
		func(c *companionConfig) { c.wardenPrefix = c.mentorPrefix },
	} {
		bad := cfg
		change(&bad)
		if bad.validate(true) == nil {
			t.Errorf("%+v 應該不能用", bad)
		}
	}
}

func TestWardenStaysWithSquad(t *testing.T) {
	warden, captain, _ := guarding(t)
	now := time.Now()
	if _, _, ok := warden.shield(now); !ok || warden.ward != captain.charName {
		t.Fatalf("護衛負責的是 %q，應該是隊長", warden.ward)
	}
	if line := warden.crew.wardReport(); line != "◎ 護衛 1／1 人，保護 1 支隊伍共 2 個人" {
		t.Errorf("近況寫成 %q", line)
	}
	if warden.captain != "" || len(captain.band()) != 1 {
		t.Error("護衛不該編進隊伍，會分掉他們的經驗")
	}
	if _, _, ok := captain.shield(now); ok {
		t.Error("一般人不用當護衛")
	}

	captain.at = point{captain.at.x + 9, captain.at.y}
	captain.report(now)
	if pkt, _, ok := warden.shield(now); !ok || pkt == nil {
		t.Error("隊長走遠了要跟上去")
	}
}

// 已經有人保護的排後面，隊伍排在一個人練功的前面；去不了的先不考慮。
func TestWardenPicksWhoNeedsHelp(t *testing.T) {
	warden, captain, _ := guarding(t)
	c, now := warden.crew, time.Now()
	captain.at.x += 2 * squadStray // 一個人練功的比較近，還是先去保護隊伍
	captain.report(now)
	loner := fighter(t, 14, 250)
	loner.crew, loner.charName, loner.mode, loner.exp, loner.mapID, loner.at = c, "一人", modeFree, 40000, warden.mapID, warden.at
	c.members["一人"] = loner
	loner.report(now)
	if got := c.guard("護衛", nil, now); got != captain.charName {
		t.Errorf("先保護 %q，應該是有隊員的隊長", got)
	}
	second := warden
	second.charName = "第二個護衛"
	c.members[second.charName] = second
	second.report(now)
	if got := c.guard(second.charName, nil, now); got != "一人" {
		t.Errorf("第二個護衛去保護 %q，應該是還沒有人保護的那個", got)
	}
	c.unguard("護衛")
	if got := c.guard("護衛", map[string]time.Time{captain.charName: now.Add(time.Minute)}, now); got == captain.charName {
		t.Error("剛發現去不了的隊伍，不要馬上又選")
	}
}

func TestWardenFollowsNewCaptain(t *testing.T) {
	warden, captain, archer := guarding(t)
	c, now := warden.crew, time.Now()
	c.guard("護衛", nil, now)
	c.part(archer.charName)
	c.follow(captain.charName, archer.charName, now)
	if got := c.guard("護衛", nil, now); got != archer.charName {
		t.Errorf("隊長換成隊員以後，護衛跟著 %q", got)
	}

	delete(c.posts, archer.charName)
	if got := c.guard("護衛", nil, now.Add(wardGrace/2)); got != archer.charName {
		t.Errorf("他可能只是去買東西，先等一下，卻改成 %q", got)
	}
	if got := c.guard("護衛", nil, now.Add(2*wardGrace)); got == archer.charName {
		t.Error("很久沒有消息了，應該換別的隊伍")
	}
}

// 他們打得贏的不搶；太強的怪物、快倒下的人才出手。
func TestWardenFightsOnlyThreats(t *testing.T) {
	for _, c := range []struct {
		why   string
		foe   int32
		hp    int32 // 被打的人剩幾成血
		level byte
		want  bool
	}{
		{"血還很多，自己打得贏", wolfID, 90, 14, false},
		{"快倒下了", wolfID, 40, 14, true},
		{"怪物比他強很多", wolfID, 90, 1, true},
	} {
		warden, captain, archer := guarding(t)
		now := time.Now()
		foe := warden.wild(t, mobID, c.foe, point{captain.at.x + 1, captain.at.y})
		warden.shield(now)
		archer.level, archer.hp, archer.maxHP = c.level, c.hp, 100
		archer.report(now)
		warden.noteFight(mobID, 502)
		id, ok := warden.nextFoe(now)
		if ok != c.want || ok && id != mobID {
			t.Errorf("%s（怪物 %d 級，人 %d 級）：護衛打 %d %v，應該是 %v", c.why, foe.Level, c.level, id, ok, c.want)
		}
	}

	warden, _, archer := guarding(t)
	now := time.Now()
	warden.shield(now)
	archer.hp, archer.maxHP = 30, 100
	archer.report(now)
	warden.wild(t, mobID, wolfID, warden.at)
	warden.noteFight(mobID, 502)
	if _, ok := warden.menacing(now.Add(2 * foeMemory)); ok || len(warden.assaults) != 0 {
		t.Error("很久以前的攻擊不算")
	}
}

// 會主動攻擊的強敵靠近時先清掉，不等牠打到人。
func TestWardenClearsStrongMonstersNearby(t *testing.T) {
	warden, captain, archer := guarding(t)
	now := time.Now()
	warden.shield(now)
	warden.wild(t, mobID, wolfID, point{captain.at.x + 2, captain.at.y})
	wolf := warden.actors[mobID]
	fierce := *wolf.foe
	fierce.Agro = true
	wolf.foe = &fierce
	warden.actors[mobID] = wolf
	if _, ok := warden.nextFoe(now); ok {
		t.Fatal("他們自己打得贏的，不要搶")
	}
	captain.level, archer.level = 1, 1
	captain.report(now)
	archer.report(now)
	calm := fierce
	calm.Agro = false
	wolf.foe = &calm
	warden.actors[mobID] = wolf
	if _, ok := warden.nextFoe(now); ok {
		t.Error("不會主動攻擊的不用管")
	}
	wolf.foe = &fierce
	warden.actors[mobID] = wolf
	if id, ok := warden.nextFoe(now); !ok || id != mobID {
		t.Errorf("比他們強很多又會主動攻擊的怪物要先打，卻選了 %d %v", id, ok)
	}
}

// 護衛替別的血盟的人補血和放輔助魔法，但不放只對自己人有效的。
func TestWardenHealsAndBlesses(t *testing.T) {
	_, captain, archer := guarding(t)
	now := time.Now()
	healer := mage(t, 60)
	healer.crew, healer.charName, healer.mentor, healer.warden = captain.crew, "護衛法師", true, true
	healer.mode, healer.mapID, healer.at = modeFree, captain.mapID, captain.at
	healer.hp, healer.maxHP, healer.mp, healer.maxMP = 800, 800, 500, 500
	captain.crew.members[healer.charName] = healer
	healer.see(501, captain)
	healer.see(502, archer)
	healer.teach(57, 43, 48, 42, uplift)
	healer.report(now)

	captain.haste, archer.haste = 1, 1
	captain.give(t, 950, healPotionID, 50, " (50)")
	captain.hp, archer.hp = captain.maxHP*65/100, archer.maxHP
	captain.report(now)
	archer.report(now)
	if id := healer.patient(); id != 501 {
		t.Errorf("隊長剩 65%% 的血，護衛要補他，卻是 %d", id)
	}
	captain.hp = captain.maxHP
	captain.report(now)

	given := map[int32]bool{}
	for range 10 {
		healer.nextSpell = time.Time{}
		pkt := healer.bless(now)
		if pkt == nil {
			break
		}
		if pkt.RawBytes()[0] != packet.C_OPCODE_USE_SPELL {
			t.Fatalf("送出的不是魔法：%v", pkt.RawBytes())
		}
	}
	for b := range healer.blessings {
		given[b.skill] = true
	}
	if !given[uplift] || !given[48] || given[42] {
		t.Errorf("放了 %v，應該有靈魂昇華與祝福魔法武器，沒有只對自己人有效的體魄強健術", given)
	}
}

// 沒有開 -escort 時，很強的人自己練功：不帶隊、不當護衛、不編進別人的隊伍，但還是自己血盟的人、自己練裝備。
func TestElitesTrainAlone(t *testing.T) {
	captain, archer := squadOf(t)
	b := fighter(t, 60, 900)
	b.crew, b.charName, b.veteran, b.almoner = captain.crew, "高手", true, true
	b.mode, b.exp, b.mapID, b.at = modeFree, 40000, captain.mapID, point{captain.at.x, captain.at.y + 1}
	b.crew.members["高手"], b.crew.cfg.wardens = b, 1
	now := time.Now()
	for _, m := range []*companion{captain, archer, b} {
		m.report(now)
	}
	if p, _ := b.crew.post("高手"); p.mentor || !p.elite {
		t.Errorf("不帶人，但看得出是另外那些很強的人：%+v", p)
	}
	if !b.elite() || !b.alms() || !b.growing() || b.founding() {
		t.Error("他們自己有血盟，練到幾級都繼續練，也照樣分送稅金")
	}
	if line := b.crew.wardReport(); line != "" {
		t.Errorf("沒有護衛，不用報告：%q", line)
	}
	if !b.banned(bagItem{info: b.crew.book.items.Get(148), enchant: 10, use: 1}) {
		t.Error("不帶人也一樣不能拿給的 +10 武器")
	}
}
