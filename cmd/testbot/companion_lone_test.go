package main

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"
)

// 每個人隔一段時間重抽要不要自己練：比例要對，同一段時間裡不變，也不會大家同時重抽。
func TestLonersAreDrawnByTurns(t *testing.T) {
	c, now := &crew{}, time.Unix(1_800_000_000, 0)
	if c.loner("隊長", now) {
		t.Error("沒有設定時，大家都編隊")
	}
	for _, share := range []int{30, 50, 100} {
		c.cfg.lone = share
		const people = 4000
		alone := 0
		var switched [12]int // 接下來每一小時有幾個人改變
		var atOnce [60]int   // 接下來每一分鐘有幾個人改變
		for i := range people {
			name := fmt.Sprintf("機器人%d", i)
			if c.loner(name, now) {
				alone++
			}
			for h := range switched {
				if at := now.Add(time.Duration(h) * loneFor); c.loner(name, at) != c.loner(name, at.Add(loneFor)) {
					switched[h]++
				}
			}
			for m := range atOnce {
				if at := now.Add(time.Duration(m) * time.Minute); c.loner(name, at) != c.loner(name, at.Add(time.Minute)) {
					atOnce[m]++
				}
			}
		}
		if want := people * share / 100; alone < want*9/10 || alone > want*11/10 {
			t.Errorf("每一百人要有 %d 個自己練，%d 人裡卻有 %d 個", share, people, alone)
		}
		if n := slices.Max(atOnce[:]); n > people/20 {
			t.Errorf("大家要錯開來重抽，一分鐘裡卻有 %d 個人改變", n)
		}
		if share == 50 && (slices.Min(switched[:]) < people*42/100 || slices.Max(switched[:]) > people*58/100) {
			t.Errorf("每小時重抽和上一次無關，大約一半的人會改變：%v", switched)
		}
	}
}

// 輪到自己練的人不跟隊長，原本跟著他的人去找別人；去地下時還是整隊去。
func TestLonersLeaveTheirSquad(t *testing.T) {
	captain, archer := squadOf(t)
	c, now := captain.crew, time.Now()
	step := func() {
		captain.report(now)
		archer.report(now)
		for _, b := range []*companion{captain, archer} {
			b.nextEnlist = time.Time{}
			b.march(now)
		}
	}
	step()
	if archer.captain != "隊長" {
		t.Fatalf("前提是妖精跟著騎士，隊長卻是 %q", archer.captain)
	}
	c.cfg.lone = 100
	step()
	if archer.captain != "" || captain.teamed() || archer.teamed() {
		t.Errorf("都輪到自己練，還有人在一起：%q %v", archer.captain, c.bands)
	}

	c.mu.Lock()
	defer c.mu.Unlock()
	lead := c.posts["隊長"]
	if !lead.lone || !lead.solo() || lead.squadRoom() != 0 {
		t.Error("自己練的人不收隊員")
	}
	for i := range camps {
		if lead.camp = i; lead.solo() != (camps[i].field.mapID == 0 || camps[i].field.mapID == 4 && !camps[i].pack) {
			t.Errorf("第 %d 個基地（出征 %v）：自己練 %v；去地下或怪物會叫同伴的地方一定要整隊", i, camps[i].field, lead.solo())
		}
	}
	lead.camp, lead.lone = 0, false
	c.posts["隊長"], c.squads = lead, nil
	follower := c.posts["隊員"]
	follower.lone = false
	c.posts["隊員"] = follower
	c.follow("隊員", "隊長", now)
	lead.lone = true
	c.posts["隊長"] = lead
	c.mu.Unlock()
	c.enlist("隊長", now)
	c.mu.Lock()
	if len(c.bands["隊長"]) != 0 {
		t.Error("隊長要自己練了，跟著他的人去找別的隊伍")
	}
}

// 法師自己練時魔力一下子就用光，經驗只有編隊的四分之一到一半，所以不自己練；很強的法師不受影響。
func TestWizardsStayInSquads(t *testing.T) {
	for _, tt := range []struct {
		class int
		level byte
		alone bool
	}{
		{classRoyal, 20, true}, {classKnight, 20, true}, {classElf, 20, true}, {classDarkElf, 20, true},
		{classDragonKnight, 20, true}, {classIllusionist, 20, true},
		{classWizard, 20, false}, {classWizard, 44, false}, {classWizard, 45, true},
	} {
		b, now := trainee(t, tt.class, tt.level), time.Now()
		b.crew.cfg.goal, b.crew.cfg.lone = 60, 100
		if b.report(now); b.lone != tt.alone {
			t.Errorf("職業 %d、%d 級：自己練 %v，應該是 %v", tt.class, tt.level, b.lone, tt.alone)
		}
		if line := b.bulletin(map[string]*progress{}, true, time.Minute, now); strings.Contains(line, "自己練") != tt.alone {
			t.Errorf("職業 %d、%d 級：近況寫的和實際不一樣：%s", tt.class, tt.level, line)
		}
	}
}

// holdsOnly 讓背包裡編號 id 的那一疊剛好是 count 個。
func (b *companion) holdsOnly(t *testing.T, id, itemID, count int32) {
	t.Helper()
	b.lose(id)
	b.give(t, id, itemID, count, fmt.Sprintf(" (%d)", count))
}

// titled 是叫這個名字的出征地點。
func titled(t *testing.T, title string) int {
	t.Helper()
	i := slices.IndexFunc(camps, func(c camp) bool { return c.title == title })
	if i < 0 {
		t.Fatalf("沒有%s", title)
	}
	return i
}

// 大陸上開闊的野外，輪到自己練的人一個人就能去：不用等人，東西備齊就走，水快喝完了自己回來。
func TestLonersGoToOpenFields(t *testing.T) {
	field := titled(t, "歐瑞南邊的野外")
	cave := slices.IndexFunc(camps, func(c camp) bool { return c.field.mapID == 308 })
	for name, tt := range map[string]struct {
		pit   int
		share int
		spoil func(b *companion)
		goes  bool
	}{
		"東西都備齊":     {field, 100, func(*companion) {}, true},
		"沒有輪到自己練":   {field, 0, func(*companion) {}, false},
		"地下":        {cave, 100, func(*companion) {}, false},
		"沒有回村的卷軸":   {field, 100, func(b *companion) { b.lose(902) }, false},
		"水不夠":       {field, 100, func(b *companion) { b.holdsOnly(t, 901, healPotionID, 29) }, false},
		"剛好帶夠水":     {field, 100, func(b *companion) { b.holdsOnly(t, 901, healPotionID, 30) }, true},
		"錢不多，水還不夠":  {field, 100, func(b *companion) { b.holdsOnly(t, 903, adenaID, 1500); b.holdsOnly(t, 901, healPotionID, 19) }, false},
		"錢不多，少帶一點":  {field, 100, func(b *companion) { b.holdsOnly(t, 903, adenaID, 1500); b.holdsOnly(t, 901, healPotionID, 20) }, true},
		"一個人打不動":    {field, 100, func(b *companion) { b.wields(t, 172) }, false},
		"付不起傳送費":    {field, 100, func(b *companion) { b.holdsOnly(t, 903, adenaID, 149) }, false},
		"受傷了":       {field, 100, func(b *companion) { b.hp = b.maxHP * 6 / 10 }, false},
		"等級還不夠":     {field, 100, func(b *companion) { b.level = camps[field].from - 2 }, false},
		"不在村裡也直接出發": {field, 100, func(b *companion) { b.at.x -= 120 }, true},
	} {
		t.Run(name, func(t *testing.T) {
			team, now := delvers(t)
			b := team[0]
			b.camp, b.crew.cfg.lone, b.at = tt.pit, tt.share, camps[tt.pit].at
			if tt.spoil(b); b.level < camps[tt.pit].from && tt.goes {
				t.Fatal("前提是等級夠")
			}
			b.report(now)
			b.trip = journey{why: whyHunt, spot: -1}
			if b.sortie(b.band(), now); b.delving != tt.goes {
				t.Fatalf("出發=%v，應該是 %v", b.delving, tt.goes)
			}
			if tt.goes != (b.trip.why == "") {
				t.Errorf("出發才重新安排要去哪裡：%q", b.trip.why)
			}
		})
	}
}

// wields 把手上的武器換成 itemID。
func (b *companion) wields(t *testing.T, itemID int32) {
	t.Helper()
	b.lose(900)
	b.give(t, 900, itemID, 1, " ($9)")
}

// 一個人打不打得動照自己的武器算：打不動就跟隊伍去；換了武器過一陣子再算，換了地方馬上算。
func TestLonersKnowWhatTheyCanBeat(t *testing.T) {
	const axe, bow = 148, 172
	team, now := delvers(t)
	b, field, other := team[0], titled(t, "歐瑞南邊的野外"), titled(t, "古魯丁往風木的野外")
	b.camp, b.crew.cfg.lone = field, 100
	lone := func(after time.Duration) bool {
		b.exp++ // 一直有收穫
		b.report(now.Add(after))
		return b.lone
	}
	if !lone(0) {
		t.Fatal("拿巨斧的騎士打得動艾爾摩士兵")
	}
	b.wields(t, bow)
	if !lone(4*time.Minute) || lone(5*time.Minute) {
		t.Error("五分鐘重算一次；拿弓只有少數幾區打得贏，要跟隊伍去")
	}
	b.wields(t, axe)
	if lone(9*time.Minute) || !lone(10*time.Minute) {
		t.Error("換回巨斧，下次重算就打得動")
	}

	b.wields(t, bow)
	if b.camp = other; lone(11 * time.Minute) {
		t.Error("換了地方要馬上重算")
	}
	b.wields(t, axe)
	if !lone(16 * time.Minute) {
		t.Error("換了地方，拿巨斧也打得動")
	}
	b.camp = 0
	if b.wields(t, bow); !lone(17 * time.Minute) {
		t.Error("在村莊附近不用看打不打得動")
	}
	b.wields(t, axe)

	b.camp, b.nextCope, b.crowd = field, time.Time{}, 3
	if b.copes(now); b.crowd != 3 {
		t.Error("算完要把隊友的幫忙放回去")
	}
	known := b.bag
	b.bag, b.nextCope = nil, time.Time{}
	if b.copes(now) {
		t.Error("還不知道自己有什麼武器")
	}
	if b.bag = known; !b.copes(now) {
		t.Error("知道有什麼武器以後要馬上算，不能照剛剛不知道的時候")
	}
}

// 一個人出征沒有隊友分擔，要多帶水；錢不多時買得起幾瓶就帶幾瓶。
func TestLonersCarryMoreWater(t *testing.T) {
	team, now := delvers(t)
	b := team[0]
	b.camp = titled(t, "歐瑞南邊的野外")
	for _, tt := range []struct {
		share     int
		gold      int32
		low, full int32
	}{{100, 20000, 30, 120}, {100, 1500, 20, 20}, {0, 20000, stockLow, stockFull}} {
		b.crew.cfg.lone = tt.share
		b.holdsOnly(t, 903, adenaID, tt.gold)
		if b.report(now); b.thirstyBelow() != tt.low || b.stockUpTo() != tt.full {
			t.Errorf("自己練 %d%%、%d 元：少於 %d 瓶去買、買到 %d 瓶，要是 %d、%d", tt.share, tt.gold, b.thirstyBelow(), b.stockUpTo(), tt.low, tt.full)
		}
	}
	b.crew.cfg.lone = 100
	b.holdsOnly(t, 903, adenaID, 20000)
	if b.report(now); b.thirstyBelow() != 30 {
		t.Fatal("前提是自己練")
	}
	if b.delving = true; b.thirstyBelow() != stockLow {
		t.Error("已經在裡面了，不要為了多帶水回村")
	}
}

// 隊員都還沒準備好的隊長，不會丟下他們自己去。
func TestCaptainWaitsForHisTeam(t *testing.T) {
	team, now := delvers(t, classElf, classDragonKnight, classDarkElf)
	for _, b := range team[1:] {
		b.lose(902)
	}
	reports(team, now)
	if team[0].sortie(team[0].band(), now); team[0].delving {
		t.Error("隊員都沒有回村的卷軸，隊長卻自己出發了")
	}
}

// 一個人出征：在裡面照樣練功，輪到編隊也等回村再說；水快喝完了用卷軸回村，補好再去。
func TestLonersComeHomeForWater(t *testing.T) {
	team, now := delvers(t)
	b := team[0]
	b.camp = titled(t, "歐瑞南邊的野外")
	c, home := b.crew, camps[b.camp]
	c.cfg.lone, b.at = 100, home.at
	b.report(now)
	b.regroup(now)
	b.mapID, b.at = home.field.mapID, home.field.at
	b.report(now)
	if pkt, _, ok := b.regroup(now); ok || pkt != nil || !b.delving || !b.arrived {
		t.Fatalf("到了就開始練功：出征=%v，走到=%v", b.delving, b.arrived)
	}
	c.cfg.lone = 0
	if b.report(now); !b.lone {
		t.Error("在裡面輪到編隊，等回村再說")
	}
	for bottles, back := range map[int32]bool{6: false, 5: true} {
		b.holdsOnly(t, 901, healPotionID, bottles)
		b.nextHome = time.Time{}
		if pkt, _, _ := b.regroup(now); (pkt != nil) != back {
			t.Errorf("剩 %d 瓶水：回村=%v", bottles, pkt != nil)
		}
	}
	b.holdsOnly(t, 901, healPotionID, 5)
	b.holdsOnly(t, 903, adenaID, 200)
	b.nextHome = time.Time{}
	if pkt, _, _ := b.regroup(now); pkt != nil {
		t.Error("沒錢買水，回村也沒有用")
	}
	b.holdsOnly(t, 903, adenaID, 20000)

	b.mapID, b.at = home.mapID, home.at
	if b.regroup(now); b.delving {
		t.Error("回到村裡，水還沒補好不要出發")
	}
	if b.report(now); b.lone {
		t.Error("回到村裡就照新的抽籤")
	}
}

// 自己練太久都沒有經驗就去找隊伍，一小時後再試；有經驗就繼續自己練，倒下扣掉的不算有收穫。
func TestLonersWithNothingToHuntJoinTeams(t *testing.T) {
	b, start := trainee(t, classKnight, 20), time.Now()
	b.crew.cfg.lone = 100
	lone := func(after time.Duration) bool {
		b.report(start.Add(after))
		return b.lone
	}
	if !lone(0) || !lone(4*time.Minute) {
		t.Fatal("輪到自己練，剛開始要給一點時間")
	}
	b.exp += 10
	if !lone(5*time.Minute) || !lone(9*time.Minute) {
		t.Error("剛有收穫，再練一陣子")
	}
	if b.exp -= 100; !lone(9*time.Minute + 59*time.Second) {
		t.Error("時間還沒到")
	}
	if lone(10 * time.Minute) {
		t.Error("五分鐘沒有收穫，要去找隊伍；倒下扣經驗不算收穫")
	}
	b.exp += 1000
	if lone(11*time.Minute) || lone(69*time.Minute) {
		t.Error("跟著隊伍有經驗了，也不要馬上又自己走")
	}
	if !lone(70*time.Minute) || !lone(74*time.Minute) {
		t.Error("過了一小時再自己試試看，重新給一點時間")
	}
	b.crew.cfg.lone = 0
	if lone(75 * time.Minute) {
		t.Error("沒有輪到就編隊")
	}
}

func TestLoneShareIsChecked(t *testing.T) {
	cfg := companionConfig{owner: "主人", password: "x", bots: 1}
	for share, ok := range map[int]bool{-1: false, 0: true, 100: true, 101: false} {
		cfg.lone = share
		if err := cfg.validate(true); (err == nil) != ok {
			t.Errorf("-lone %d：%v", share, err)
		}
	}
}

// 巨人會叫同伴，一個人遇到兩隻就輸：那裡雖然是野外，輪到自己練的人也要跟隊伍去，而且練功點附近要真的有巨人。
func TestGiantsTakeATeam(t *testing.T) {
	i := titled(t, "巨人出沒的野外")
	if !camps[i].deep() || camps[i].open() {
		t.Fatal("巨人出沒的野外要整隊去")
	}
	if (post{lone: true, camp: i}).solo() {
		t.Error("輪到自己練的人也不該一個人去打巨人")
	}
	b := fighter(t, 42, 800)
	b.onTerrain(t)
	if at := camps[i].field; !b.crew.maps.IsPassablePoint(at.mapID, at.at.x, at.at.y) {
		t.Errorf("%v 站不上去", at)
	}
	giants := int32(0)
	for _, g := range b.crew.book.grounds {
		if g.foe.Name == "巨人" && camps[i].field.within(g.mapID, g.at, 200) {
			giants += g.count
		}
	}
	if giants < 150 {
		t.Errorf("練功點附近只有 %d 隻巨人", giants)
	}
}
