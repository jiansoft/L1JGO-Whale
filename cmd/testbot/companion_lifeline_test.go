package main

import (
	"slices"
	"testing"
	"time"

	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/net/packet"
)

// 血剩不到一成又還在挨打時，先用卷軸脫身，不要再喝那一瓶水；沒有在挨打，或已經在村裡時不用。
func TestBailsOutBeforeFalling(t *testing.T) {
	if err := testForts(); err != nil {
		t.Fatal(err)
	}
	const scroll, water = 910, 911
	wilds := point{33000, 33000}
	for name, tt := range map[string]struct {
		hp   int32
		prep func(b *companion, now time.Time)
		want int32
	}{
		"血剩半成":   {hp: 15, want: scroll},
		"血剛好一成":  {hp: 30, want: water},
		"兩秒內會倒下": {hp: 90, prep: func(b *companion, now time.Time) { b.gashes = []gash{{now, 225}} }, want: scroll},
		"還撐得過兩秒": {hp: 90, prep: func(b *companion, now time.Time) { b.gashes = []gash{{now, 220}} }, want: water},
		"剛離開村莊":  {hp: 15, prep: func(b *companion, _ time.Time) { b.at = b.townEdge(bailGap+1, true) }, want: scroll},
		"村莊的邊上":  {hp: 15, prep: func(b *companion, _ time.Time) { b.at = b.townEdge(bailGap, false) }, want: water},
		"剛瞬間移動過": {hp: 15, prep: func(b *companion, now time.Time) { b.nextVanish = now.Add(vanishRest) }, want: scroll},
		"正在攻城": {hp: 15, prep: func(b *companion, now time.Time) {
			b.clan, b.sieging, b.at = "神盟", true, b.crew.book.hold(kent).tower
			b.crew.war.assign("神盟", campaign{castle: kent, since: now})
		}, want: water},
		"沒有在挨打":    {hp: 15, prep: func(b *companion, _ time.Time) { clear(b.foes) }, want: water},
		"看不到誰在打自己": {hp: 15, prep: func(b *companion, now time.Time) { clear(b.foes); b.gashes = []gash{{now, 40}} }, want: scroll},
		"已經在村裡":    {hp: 15, prep: func(b *companion, _ time.Time) { b.at = b.nearestTown().at }, want: water},
		"剛用過卷軸":    {hp: 15, prep: func(b *companion, now time.Time) { b.nextBail = now.Add(time.Second) }, want: water},
		"正跟著主人":    {hp: 15, prep: func(b *companion, _ time.Time) { b.mode = modeFollow }, want: water},
	} {
		t.Run(name, func(t *testing.T) {
			b := trainee(t, classKnight, 20)
			now := time.Now()
			b.entered, b.at, b.hp = true, wilds, tt.hp
			b.give(t, scroll, homeScrollID, 1, "")
			b.give(t, water, healPotionID, 10, " (10)")
			b.actors[500], b.foes[500] = actor{monster: true, foe: b.template(t, wolfID), at: wilds.step(2), hp: 100}, foe{seen: now, mine: true}
			b.target = 500
			if tt.prep != nil {
				tt.prep(b, now)
			}
			pkt, _ := b.decide(now)
			if got := used(pkt); got != tt.want {
				t.Errorf("用了 %d，應該是 %d", got, tt.want)
			}
			if tt.want == scroll && (b.target != 0 || !now.Before(b.nextVanish) || !now.Before(b.nextBail)) {
				t.Error("走了就不要再打那一隻，也不要馬上再用一張")
			}
		})
	}
	b, now := trainee(t, classKnight, 20), time.Now() // 沒有卷軸時照舊喝水
	b.entered, b.at, b.hp = true, wilds, 15
	b.gashes = []gash{{now, 40}}
	if b.bailOut(now) != nil {
		t.Error("沒有卷軸，沒辦法脫身")
	}
	b.give(t, scroll, homeScrollID, 1, "")
	b.nextShop, b.store = now.Add(time.Hour), b.crew.book.merchants[0]
	if used(b.bailOut(now)) != scroll || now.Before(b.nextShop) || b.store.shop != nil {
		t.Error("回到村裡要馬上再買一張，原本要去的店就不去了")
	}
}

// townEdge 是村莊南邊的一點：回家的卷軸每次送到的地方不太一樣，outside 時離每一個落點至少 gap 格，不然最多 gap 格。
func (b *companion) townEdge(gap int32, outside bool) point {
	at := b.nearestTown().at
	for range 500 {
		if to := b.nearestTown().at; outside && to.y > at.y || !outside && to.y < at.y {
			at = to
		}
	}
	at.y += gap
	return at
}

// 每個人隨時要有一張回家的卷軸：付得起就先買，比水還優先；錢少的買一張，寬裕的買兩張。
func TestAlwaysCarriesAScrollHome(t *testing.T) {
	general := func(b *companion) *data.Shop {
		i := slices.IndexFunc(b.crew.book.merchants, func(m merchant) bool { return sells(m.shop, homeScrollID) && sells(m.shop, healPotionID) })
		return b.crew.book.merchants[i].shop
	}
	order := func(shop *data.Shop, w *packet.Writer) (itemID, count int32) {
		if w == nil {
			return 0, 0
		}
		r := packet.NewReader(w.RawBytes())
		_, _, _ = r.ReadD(), r.ReadC(), r.ReadH()
		return shop.SellingItems[r.ReadD()].ItemID, r.ReadD()
	}
	for _, tt := range []struct{ gold, scrolls, want int32 }{
		{scrollGold - 1, 0, 0},
		{scrollGold, 0, 1},
		{scrollPair, 0, 2},
		{scrollPair, 1, 0},
		{scrollRich - 1, 1, 0},
		{scrollRich, 1, 3},
	} {
		b := trainee(t, classKnight, 20)
		b.give(t, 1, adenaID, tt.gold, "")
		if tt.scrolls > 0 {
			b.give(t, 2, homeScrollID, tt.scrolls, "")
		}
		if got := b.wanted(homeScrollID, general(b)); got != tt.want {
			t.Errorf("有 %d 元、%d 張卷軸，要買 %d 張，應該是 %d 張", tt.gold, tt.scrolls, got, tt.want)
		}
		if bare := tt.scrolls == 0 && tt.gold >= scrollGold; b.bare() != bare {
			t.Errorf("有 %d 元、%d 張卷軸，缺卷軸：%v", tt.gold, tt.scrolls, b.bare())
		}
	}

	b := trainee(t, classKnight, 20) // 沒有水也沒有卷軸，兩百元先買卷軸
	b.give(t, 900, 35, 1, " ($9)")
	b.give(t, 1, adenaID, 200, "")
	shop := general(b)
	if id, n := order(shop, b.deal(shop, 77)); id != homeScrollID || n != 1 {
		t.Errorf("應該先買一張回家的卷軸，卻買了 %d ×%d", id, n)
	}
	if id, _ := order(shop, b.deal(shop, 77)); id == homeScrollID {
		t.Error("他不賣，先買別的")
	}

	b.mapID, b.at = camps[islandCamp].mapID, camps[islandCamp].at
	if b.bare() {
		t.Error("該離開說話之島的人，錢要留著付傳送費")
	}

	b = trainee(t, classKnight, 20) // 有的地方賣得很貴，買不起兩張就買一張
	b.give(t, 900, 35, 1, " ($9)")
	b.give(t, 1, adenaID, scrollPair, "")
	b.give(t, 2, potionBagID, 1, "") // 不用再存錢買魔法袋
	i := slices.IndexFunc(b.crew.book.merchants, func(m merchant) bool {
		return slices.ContainsFunc(m.shop.SellingItems, func(it *data.ShopItem) bool { return it.ItemID == homeScrollID && it.SellingPrice > 200 })
	})
	shop = b.crew.book.merchants[i].shop
	if id, n := order(shop, b.deal(shop, 0)); id != homeScrollID || n != 1 {
		t.Errorf("買得起一張就先買一張，卻買了 %d ×%d", id, n)
	}
}

// 出征途中不能一個人回村辦事，但是可以分卷軸給旁邊的人：沒有卷軸的人在地下最危險。
func TestSharesScrollsUnderground(t *testing.T) {
	team, now := delvers(t, classElf, classDragonKnight, classDarkElf)
	descend(team, now)
	mate := team[1]
	mate.lose(902)
	for _, b := range team {
		b.nextShop, b.nextGift = time.Time{}, time.Time{}
	}
	reports(team, now)
	captain := team[0]
	if !captain.afield() {
		t.Fatal("前提不對：應該在出征途中")
	}
	pkt, _, ok := captain.errands(now)
	if !ok || pkt == nil || pkt.RawBytes()[0] != packet.C_OPCODE_DROP {
		t.Fatal("應該分一張卷軸給他")
	}
	if _, _, ok := captain.errands(now.Add(almsEvery + time.Second)); ok {
		t.Error("其他的事等大家一起回村再辦")
	}
}

// 逃跑時要不要用掉卷軸：自己練功的人血剩三成才用；高手與還在新手村的早點走，剩一半、怪太多或撐不了多久就用。
func TestDesperateEnoughForAScroll(t *testing.T) {
	now := time.Now()
	for name, tt := range map[string]struct {
		level    byte
		hp, bled int32
		chasers  int
		want     bool
	}{
		"剩四成，五隻怪":  {level: 26, hp: 160, chasers: 5},
		"剩兩成五":     {level: 26, hp: 100, chasers: 1, want: true},
		"高手，剩四成":   {level: 50, hp: 160, chasers: 1, want: true},
		"高手，血還多":   {level: 50, hp: 300, chasers: 3},
		"高手，四隻怪":   {level: 50, hp: 300, chasers: 4, want: true},
		"高手，撐不了十秒": {level: 50, hp: 300, bled: 200, chasers: 1, want: true},
		"新手村，剩四成":  {level: 8, hp: 160, chasers: 1, want: true},
		"新手村，血還多":  {level: 8, hp: 300, chasers: 1},
	} {
		t.Run(name, func(t *testing.T) {
			b := trainee(t, classKnight, tt.level)
			b.crew.cfg.goal, b.hp, b.maxHP, b.exp = 60, tt.hp, 400, 400_000_000
			if tt.bled > 0 {
				b.gashes = []gash{{now, tt.bled}}
			}
			if got := b.desperate(tt.chasers, now); got != tt.want {
				t.Errorf("用掉卷軸：%v，應該是 %v", got, tt.want)
			}
		})
	}
}

// 多的卷軸分一張給附近沒有的人，不是同一隊也給；自己要留一張。
func TestSharesScrolls(t *testing.T) {
	now := time.Now()
	for name, tt := range map[string]struct {
		mine, ivory int32
		prep        func(b, mate *companion)
		want        bool
	}{
		"多一張":         {mine: 2, want: true},
		"只有一張":        {mine: 1},
		"另外有象牙塔的":     {mine: 1, ivory: 1, want: true},
		"都是象牙塔的，不能給人": {ivory: 3},
		"他有了":         {mine: 2, prep: func(_, mate *companion) { mate.give(t, 5, homeScrollID, 1, "") }},
		"他有象牙塔的":      {mine: 2, prep: func(_, mate *companion) { mate.give(t, 5, ivoryHomeID, 1, "") }},
		"他正在挨打": {mine: 2, prep: func(_, mate *companion) {
			mate.actors[500], mate.foes[500] = actor{monster: true, foe: mate.template(t, wolfID), at: mate.at.step(2), hp: 100}, foe{seen: now, mine: true}
		}},
		"他倒下了":   {mine: 2, prep: func(_, mate *companion) { mate.hp = 0 }},
		"他離得遠":   {mine: 2, prep: func(_, mate *companion) { mate.at.x += 10 }},                                          // 本來就隔兩格
		"他走不過來":  {mine: 2, prep: func(b, mate *companion) { b.at, mate.at = point{33059, 33391}, point{33055, 33391} }}, // 在牆裡
		"別人先給他了": {mine: 2, prep: func(b, mate *companion) { b.crew.leaveFor(mate.charName, place{b.mapID, b.at}, now) }},
		"自己正在挨打": {mine: 2, prep: func(b, _ *companion) {
			b.actors[500], b.foes[500] = actor{monster: true, foe: b.template(t, wolfID), at: b.at.step(2), hp: 100}, foe{seen: now, mine: true}
		}},
	} {
		t.Run(name, func(t *testing.T) {
			b, mate := squadOf(t)
			b.captain, mate.captain = "", ""
			if tt.mine > 0 {
				b.give(t, 910, homeScrollID, tt.mine, "")
			}
			if tt.ivory > 0 {
				b.give(t, 911, ivoryHomeID, tt.ivory, "")
			}
			if tt.prep != nil {
				tt.prep(b, mate)
			}
			reports([]*companion{b, mate}, now)
			pkt := b.donate(now)
			if (pkt != nil) != tt.want {
				t.Fatalf("分給他：%v，應該是 %v", pkt != nil, tt.want)
			}
			if tt.want {
				r := packet.NewReader(pkt.RawBytes())
				_, _ = r.ReadH(), r.ReadH()
				if id, n := r.ReadD(), r.ReadD(); r.Opcode() != packet.C_OPCODE_DROP || id != 910 || n != 1 {
					t.Errorf("要放下一張回家的卷軸，卻放下 %d ×%d", id, n)
				}
			}
		})
	}
}

// 海音與肯特的商人離卷軸回來的地方有五十格，沒有卷軸時也要走過去買；已經有的就不用特地跑。
func TestWalksFartherToBuyAScroll(t *testing.T) {
	for _, camp := range []int{1, 2} {
		b := trainee(t, classKnight, 20)
		b.onTerrain(t)
		later := time.Now().Add(time.Hour)
		b.camp, b.at, b.nextFarShop = camp, camps[camp].at, later
		b.give(t, 900, 35, 1, " ($9)")
		b.give(t, 1, adenaID, 1000, "")
		b.give(t, 2, healPotionID, 40, " (40)")
		b.food = foodFull
		m, trip, ok := b.planShopping(shopRange, time.Now())
		if !ok || !sells(m.shop, homeScrollID) || trip.apart {
			t.Errorf("第 %d 個基地：應該走過去買卷軸：%v %v", camp, ok, m.place)
		}
		if !b.nextFarShop.Equal(later) {
			t.Errorf("第 %d 個基地：只是去買卷軸，下次去遠處買裝備的時間不要往後延", camp)
		}
		b.give(t, 3, homeScrollID, 2, " (2)")
		if m, _, ok := b.planShopping(shopRange, time.Now()); ok {
			t.Errorf("第 %d 個基地：已經有卷軸了，卻還要去 %v", camp, m.place)
		}
	}
}
