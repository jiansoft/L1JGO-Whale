package main

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/net/packet"
)

const (
	karifObj = 970
	bootsID  = 20205 // 長靴
)

// artisanAt 讓 b 看到自己旁邊就是工匠 npc。
func (b *companion) artisanAt(t *testing.T, npc int32) {
	t.Helper()
	s := b.crew.book.helpers[npc][0]
	b.mapID, b.at = s.mapID, point{s.at.x + 1, s.at.y + 1}
	b.actors[karifObj] = actor{at: s.at, name: s.nameID}
}

// request 是剛剛排好、要對工匠說的話。
func (b *companion) request(t *testing.T) string {
	t.Helper()
	r := b.queued(t)
	if r.ReadD() != karifObj {
		t.Fatal("要向工匠說")
	}
	return r.ReadS()
}

// howMany 是工匠問要換幾份；伺服器把選項從空格分成兩段。
func howMany(npc, most int32, action string) []byte {
	head, tail, _ := strings.Cut(action, " ")
	w := packet.NewWriterWithOpcode(packet.S_OPCODE_INPUTAMOUNT)
	w.WriteD(npc)
	w.WriteD(0)
	w.WriteD(0)
	w.WriteD(0)
	w.WriteD(most)
	w.WriteH(0)
	w.WriteS(head)
	w.WriteS(tail)
	return w.Bytes()
}

// 工匠的選項在伺服器的資料裡都找得到，站的地方附近有倉庫；材料與任務道具也分得清楚。
func TestLearnsTradesFromServer(t *testing.T) {
	book, err := testBook()
	if err != nil {
		t.Fatal(err)
	}
	for i, a := range artisans {
		if got := book.artisans[i]; got.npc != a.npc || len(got.trades) != len(a.actions) {
			t.Errorf("%s有 %d 個選項，讀到 %d 個", a.name, len(a.actions), len(got.trades))
		}
		if stands := book.helpers[a.npc]; len(stands) == 0 || !book.vaultNear(stands[0].place, 2*townNear) {
			t.Errorf("%s附近沒有倉庫：%v", a.name, stands)
		}
	}
	cloak := book.artisans[0].trades[0]
	if cloak.classes != "P" || cloak.makes != 20065 || !slices.Equal(cloak.needs, []lot{{40565, 1}}) {
		t.Errorf("紅色斗篷讀成 %+v", cloak)
	}
	for id := int32(49005); id <= 49012; id++ {
		info := book.items.Get(id)
		if seen := book.identify(info.Name, uint16(info.InvGfx), byte(info.Bless)); !book.boxes[id] || !book.boxes[seen.ItemID] {
			t.Errorf("%d 是卡立普的袋子，在背包裡看起來是 %d", id, seen.ItemID)
		}
	}
	for id, want := range map[int32]bool{diamondID: true, boneID: true, 40304: true, 40408: true, adenaID: false, healPotionID: false, clawID: false, 41: false, huntProofID: false} {
		if book.stuff[id] != want {
			t.Errorf("%s是不是材料：%v", book.items.Get(id).Name, !want)
		}
	}
	for id, want := range map[int32]string{clawID: "K", lifeID: "P", 40609: "E", 40653: "", 40641: "PWEKDRI"} {
		if r, ok := book.relics[id]; !ok || len(r.classes) != len(want) || strings.Trim(r.classes, want) != "" {
			t.Errorf("%s是 %q 的任務道具，卻是 %q", book.items.Get(id).Name, want, r.classes)
		}
	}
	if n := book.relics[49169].count; n != 10 {
		t.Errorf("污濁妖魔之心一次要交十個，卻是 %d", n)
	}
}

// 條件裡寫的職業。
func TestFindsClassesInConditions(t *testing.T) {
	for when, want := range map[string]string{
		"":                             "",
		"level >= 15":                  "",
		"knight && level >= 15":        "K",
		"royal || darkelf":             "PD",
		"dragonknight || illusionist":  "RI",
		"wizard && item(40586) >= 1":   "W",
		"elf":                          "E",
		"!knight && level >= 15":       "",
		"quest(2) == 0 || elven_quest": "",
	} {
		if got := classesIn(when); got != want {
			t.Errorf("%q 是 %q，卻是 %q", when, want, got)
		}
	}
}

// 同一種任務道具有好幾個地方收時，要的職業合在一起，數量用最多的。
func TestMergesRelics(t *testing.T) {
	book, err := testBook()
	if err != nil {
		t.Fatal(err)
	}
	h := &handbook{items: book.items, stuff: map[int32]bool{}, relics: map[int32]relic{}}
	for _, tt := range []struct {
		count int32
		class string
		want  relic
	}{{1, "K", relic{"K", 1}}, {3, "K", relic{"K", 3}}, {2, "E", relic{"KE", 3}}, {0, "", relic{"", 3}}, {1, "W", relic{"", 3}}} {
		if h.addMaterial(clawID, tt.count, tt.class); h.relics[clawID] != tt.want {
			t.Errorf("加上 %q×%d 是 %+v，應該是 %+v", tt.class, tt.count, h.relics[clawID], tt.want)
		}
	}
	h.addMaterial(1, 1, "") // 武器不是材料，也沒有這種道具時不會壞掉
	h.addMaterial(-1, 1, "")
	if len(h.stuff) != 0 || len(h.relics) != 1 {
		t.Errorf("多了 %v %v", h.stuff, h.relics)
	}
}

// 威頓的盟員把大家放在倉庫裡的寶石領出來，向卡立普換袋子，一種一種換完。
func TestTradesGemsForBags(t *testing.T) {
	b, now := porter(t, classKnight, 20)
	f := &b.crew.fund
	f.stock(wolfName, map[int32]int32{rubyID: 4, sapphire: 40, fineRuby: 2})
	b.give(t, 960, rubyID, 1, " (1)")
	pkt, _, ok := b.errands(now)
	if !ok || b.pact == nil || len(b.pact.orders) != 2 {
		t.Fatalf("要去換：%+v", b.pact)
	}
	if kind, list := b.shelves(t, pkt, lot{rubyID, 4}, lot{sapphire, 35}, lot{fineRuby, 2}); kind != vaultTake || !slices.Equal(list, []lot{{100_000 + sapphire, 35}, {100_000 + rubyID, 4}}) {
		t.Fatalf("別人先拿走五顆，剩下的都領，卻是 %d：%v", kind, list)
	}
	if got := f.shelf(wolfName)[sapphire]; got != 0 {
		t.Errorf("領走了，倉庫裡卻記著 %d", got)
	}
	if _, _, ok := b.barter(now); !ok || b.parcel == nil {
		t.Fatal("等倉庫拿出來")
	}
	b.lose(960)
	b.give(t, 960, rubyID, 5, " (5)")
	b.give(t, 961, sapphire, 35, " (35)")
	if _, _, ok := b.barter(now); !ok || b.parcel != nil || b.trip.why != whyTrade || !b.trip.apart {
		t.Fatalf("領到了，要走去找卡立普：%q", b.trip.why)
	}

	b.artisanAt(t, 70762)
	pkt, _, _ = b.barter(now)
	if pkt == nil || pkt.RawBytes()[0] != packet.C_OPCODE_DIALOG {
		t.Fatal("先和卡立普說話")
	}
	if got := b.request(t); got != "request karif bag4" {
		t.Fatalf("先換藍寶石，卻說 %q", got)
	}
	queued := len(b.tasks)
	b.observe(howMany(karifObj, 30, "request karif bag1"))
	if len(b.tasks) != queued {
		t.Error("問的不是自己要換的，不要回答")
	}
	b.observe(howMany(karifObj, 30, "request karif bag4"))
	r := b.queued(t)
	if npc, n, _, action := r.ReadD(), r.ReadD(), r.ReadC(), r.ReadS(); npc != karifObj || n != 30 || action != "request karif bag4" {
		t.Fatalf("最多換三十份，卻說 %d：%q", n, action)
	}
	if _, _, ok := b.barter(now.Add(time.Second)); !ok {
		t.Error("等卡立普給袋子")
	}
	b.lose(961)
	b.give(t, 961, sapphire, 5, " (5)")
	b.give(t, 980, karifID, 30, " (30)")
	now = now.Add(2 * time.Second)
	b.barter(now)
	if got := b.request(t); got != "request karif bag3" || b.pact.made != 30 {
		t.Fatalf("換了 %d 份，接著換紅寶石，卻說 %q", b.pact.made, got)
	}
	b.observe(howMany(karifObj, 30, "request karif bag3"))
	if r := b.queued(t); r.ReadD() != karifObj || r.ReadD() != 5 {
		t.Error("只有五顆")
	}
	now = now.Add(choreWait) // 沒有回答
	if _, _, ok := b.barter(now); ok || b.pact != nil || f.Traded != 30 || !now.Before(b.balked["request karif bag3"]) {
		t.Fatalf("辦完了，記的是 %d 份，不肯換的 %v", f.Traded, b.balked)
	}
	if gap := b.nextTrade.Sub(now); gap < tradeRest {
		t.Errorf("%v 後又去換", gap)
	}
	if !f.hire(wolfName, "別人", now) {
		t.Error("換好了，輪到別人")
	}
	b.observe(howMany(karifObj, 5, "request karif bag3")) // 沒有在換東西時不會壞掉
	if !strings.Contains(f.report(), "換了 30 份") {
		t.Error(f.report())
	}
}

// 值得跑一趟才去：在附近五份就去，要特地跑一趟時三十份；有隊伍時不離開。一個血盟一次一個人。
func TestTradesWhenWorthTheTrip(t *testing.T) {
	for _, tt := range []struct {
		name string
		gems int32
		prep func(t *testing.T, b *companion, now time.Time)
		want bool
	}{
		{name: "附近湊到五份", gems: 5, want: true},
		{name: "附近只有四份", gems: 4},
		{name: "很遠，二十九份", gems: 29, prep: afar},
		{name: "很遠，三十份", gems: 30, prep: afar, want: true},
		{name: "很遠，還有隊伍", gems: 30, prep: func(t *testing.T, b *companion, now time.Time) { afar(t, b, now); b.captain = "隊長" }},
		{name: "附近，有隊伍", gems: 5, prep: func(_ *testing.T, b *companion, _ time.Time) { b.captain = "隊長" }, want: true},
		{name: "已經快背不動", gems: 40, prep: func(_ *testing.T, b *companion, _ time.Time) { b.load = loadNoRegen - 2 }},
		{name: "等級太低", gems: 40, prep: func(_ *testing.T, b *companion, _ time.Time) { b.level = 14 }},
		{name: "剛看過", gems: 40, prep: func(_ *testing.T, b *companion, now time.Time) { b.nextTrade = now.Add(time.Second) }},
		{name: "跟著主人", gems: 40, prep: func(_ *testing.T, b *companion, _ time.Time) { b.mode = modeFollow }},
		{name: "先存稅金", gems: 40, prep: func(_ *testing.T, b *companion, _ time.Time) { b.levy = 1 }},
		{name: "先領錢", gems: 40, prep: func(_ *testing.T, b *companion, _ time.Time) { b.draw = 1 }},
		{name: "正在攻城", gems: 40, prep: func(_ *testing.T, b *companion, _ time.Time) { b.crew.war.raging.Store(true) }},
		{name: "沒有資料", gems: 40, prep: func(_ *testing.T, b *companion, _ time.Time) { b.crew.book = nil }},
		{name: "不能用倉庫", gems: 40, prep: func(_ *testing.T, b *companion, _ time.Time) { b.standing = 0 }},
		{name: "倉庫剛剛沒有回答", gems: 40, prep: func(_ *testing.T, b *companion, now time.Time) { b.nextVault = now.Add(time.Second) }},
		{name: "倉庫不在旁邊", gems: 40, prep: func(_ *testing.T, b *companion, _ time.Time) { b.at.y -= 2 * townNear }},
		{name: "他不肯換", gems: 40, prep: func(_ *testing.T, b *companion, now time.Time) {
			b.balked = map[string]time.Time{"request karif bag3": now.Add(time.Second)}
		}},
		{name: "走不到", gems: 40, prep: func(_ *testing.T, b *companion, now time.Time) {
			b.noWay[b.crew.book.helpers[70762][0].place] = now.Add(time.Hour)
		}},
		{name: "別人正在辦", gems: 40, prep: func(_ *testing.T, b *companion, now time.Time) { b.crew.fund.hire(wolfName, "別人", now) }},
		{name: "別人辦太久了", gems: 40, prep: func(_ *testing.T, b *companion, now time.Time) {
			b.crew.fund.hire(wolfName, "別人", now.Add(-tradeFor))
		}, want: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			b, now := porter(t, classKnight, 20)
			b.crew.fund.stock(wolfName, map[int32]int32{rubyID: tt.gems})
			if tt.prep != nil {
				tt.prep(t, b, now)
			}
			if d := b.seekTrade(now); (d != nil) != tt.want {
				t.Errorf("要不要去換：%v", d != nil)
			}
			if tt.want && b.trip.why != "" {
				t.Error("還沒領材料，先不要走")
			}
		})
	}
}

// afar 讓 b 站在銀騎士村的倉庫旁邊，離卡立普很遠，身上有錢搭傳送師。
func afar(t *testing.T, b *companion, now time.Time) {
	t.Helper()
	b.at = point{33082, 33391}
	b.lose(950)
	b.give(t, 950, adenaID, 20_000, " (20000)")
	s, ok := b.standNear(vaultKeeper, now)
	if !ok {
		t.Fatal("銀騎士村沒有倉庫管理員")
	}
	b.actors[keeperObj] = actor{at: s.at, name: s.nameID}
}

// 自己打到的任務道具夠換自己職業的裝備時，穿得上又比較好才去；換一件就好，工錢付完要留錢買水。
func TestTradesRelicsForGear(t *testing.T) {
	royal := func(t *testing.T) (*companion, time.Time) {
		b, now := porter(t, classRoyal, 15)
		b.give(t, 960, 40565, 1, "")
		b.give(t, 961, 40565, 1, "")
		b.artisanAt(t, 70554)
		return b, now
	}
	b, now := royal(t)
	if pkt, _, ok := b.barter(now); !ok || pkt == nil || b.request(t) != "request cloak of red" || b.pact.orders[0].sets != 1 {
		t.Fatal("拿搜索狀向傑羅換一件紅色斗篷")
	}
	b.lose(960)
	b.give(t, 962, 20065, 1, "")
	if _, _, ok := b.barter(now.Add(time.Second)); ok || b.crew.fund.Traded != 1 {
		t.Errorf("換一件就好，卻換了 %d 份", b.crew.fund.Traded)
	}
	b.nextTrade = now
	if b.seekTrade(now) != nil {
		t.Error("已經有一件了")
	}

	b, now = royal(t)
	b.class = classKnight
	if b.seekTrade(now) != nil {
		t.Error("騎士不能換王族的東西")
	}

	smith := func(t *testing.T, gold int32) *companion {
		b, _ := porter(t, classKnight, 30)
		b.lose(950)
		b.give(t, 950, adenaID, gold, " (9)")
		b.give(t, 960, bootsID, 1, "")
		b.give(t, 961, 40408, 400, " (400)")
		b.artisanAt(t, 70642)
		return b
	}
	b = smith(t, 8000+tradeKeep)
	if d := b.seekTrade(now); d == nil || len(d.orders) != 1 || d.orders[0].action != "request iron boots" || d.orders[0].sets != 1 {
		t.Errorf("做得出一雙鋼鐵長靴：%+v", d)
	}
	if smith(t, 8000+tradeKeep-1).seekTrade(now) != nil {
		t.Error("付了工錢就沒錢買水")
	}
	b = smith(t, 8000+tradeKeep)
	b.bag[len(b.bag)-2].equipped = true
	if b.spare(bootsID) != 0 || b.seekTrade(now) != nil {
		t.Error("穿在腳上的不能拿去做")
	}
	b.bag[len(b.bag)-2].equipped, b.bag[len(b.bag)-2].enchant = false, 3
	if b.spare(bootsID) != 0 {
		t.Error("強化過的不能拿去做")
	}
	b.bag[len(b.bag)-2].enchant, b.bag[len(b.bag)-2].gift = 0, true
	if b.spare(bootsID) != 0 {
		t.Error("主人給的不能拿去做")
	}
}

// 幾樣東西要用同一種材料時，先算的用掉了，後面的就不能再算；只給別的職業的不要換。
func TestSharesMaterialsBetweenTrades(t *testing.T) {
	b, now := porter(t, classKnight, 20)
	b.artisanAt(t, 70762)
	goods := map[int32]int32{rubyID: 10}
	for _, tt := range []struct {
		name    string
		classes [2]string
		want    []int32
	}{
		{"第一樣用光了", [2]string{"", ""}, []int32{10}},
		{"第一樣是王族的", [2]string{"P", ""}, []int32{10}},
		{"兩樣都是別人的", [2]string{"P", "EW"}, nil},
		{"自己也可以", [2]string{"PK", "E"}, []int32{10}},
	} {
		first, second := &trade{"甲", tt.classes[0], []lot{{rubyID, 1}}, 49006}, &trade{"乙", tt.classes[1], []lot{{rubyID, 1}}, 49005}
		var got []int32
		if d := b.propose(artisan{70762, "卡立普", []*trade{first, second}}, goods, now); d != nil {
			for _, o := range d.orders {
				got = append(got, o.sets)
			}
		}
		if !slices.Equal(got, tt.want) {
			t.Errorf("%s：應該換 %v 份，卻是 %v", tt.name, tt.want, got)
		}
	}
}

// 領不到、走不到、花太久時都不要卡住，晚一點再看；倒下時把手上的事放掉，換別人去。
func TestGivesUpTrading(t *testing.T) {
	start := func(t *testing.T) (*companion, time.Time) {
		b, now := porter(t, classKnight, 20)
		b.crew.fund.stock(wolfName, map[int32]int32{rubyID: 10})
		pkt, _, ok := b.barter(now)
		if !ok {
			t.Fatal("要去換")
		}
		if kind, list := b.shelves(t, pkt); kind != vaultTake || len(list) != 0 {
			t.Fatal("被別人領光了，按取消")
		}
		return b, now
	}
	b, now := start(t)
	now = now.Add(choreWait)
	if _, _, ok := b.barter(now); ok || b.pact != nil || b.parcel != nil || b.nextTrade.Sub(now) < tradeRetry || b.nextTrade.Sub(now) > tradeRest/2 {
		t.Errorf("沒有材料，晚一點再看：%v", b.nextTrade.Sub(now))
	}

	b, now = porter(t, classKnight, 20)
	b.give(t, 960, rubyID, 10, " (10)")
	b.pact = b.seekTrade(now)
	b.noWay[b.crew.book.helpers[70762][0].place] = now.Add(time.Hour)
	if _, _, ok := b.barter(now); ok || b.pact != nil || len(b.balked) != 0 {
		t.Error("走不到卡立普那裡")
	}

	b, now = porter(t, classKnight, 20)
	b.give(t, 960, rubyID, 10, " (10)")
	b.barter(now)
	b.pact.since = now.Add(-tradeFor - time.Second)
	if _, _, ok := b.barter(now); ok || b.pact != nil || b.trip.why != "" {
		t.Error("花太久了")
	}

	b, now = start(t)
	b.dropPlans()
	if b.pact != nil || b.parcel != nil || !b.openedAt.IsZero() || !b.crew.fund.hold(wolfName, "別人", now) || !b.crew.fund.hire(wolfName, "別人", now) {
		t.Error("倒下了，倉庫和工匠都讓給別人")
	}
}

// 袋子一秒開一個；快要重到不能自己回血，或背包快滿時先留著。
func TestOpensKarifBags(t *testing.T) {
	b, now := porter(t, classKnight, 20)
	if b.unbox(now) != nil {
		t.Error("沒有袋子")
	}
	b.give(t, 980, karifID, 2, " (2)")
	b.hp, b.weapon, b.food = b.maxHP, 1, 225
	if got := used(b.takeCare(now)); got != 980 {
		t.Fatalf("應該打開袋子，卻用了 %d", got)
	}
	if b.unbox(now) != nil {
		t.Error("一秒開一個")
	}
	now = now.Add(boxEvery)
	if b.unbox(now) != nil || b.unbox(now.Add(boxEvery)) != nil {
		t.Error("打不開，先不要一直試")
	}
	if now = now.Add(retryEvery); used(b.unbox(now)) != 980 {
		t.Error("過一陣子再試試看")
	}
	b.lose(980)
	b.give(t, 980, karifID, 1, " (1)")
	now = now.Add(boxEvery)
	b.load = loadNoRegen - loadSlack
	if b.unbox(now) != nil {
		t.Error("再重就不能自己回血了")
	}
	b.load--
	bag := b.bag
	b.bag = append(slices.Clone(bag), slices.Repeat([]bagItem{{}}, bagRoom-len(bag))...)
	if b.unbox(now) != nil {
		t.Error("背包快滿了")
	}
	if b.bag = b.bag[:bagRoom-1]; used(b.unbox(now)) != 980 {
		t.Error("還放得下，接著開下一個")
	}
}

// 變形怪會變成玩家的樣子，後來才看到的人只能從等級與經驗值認出牠；認得出來才會躲、會逃。
func TestRecognizesMimics(t *testing.T) {
	b, _ := porter(t, classKnight, 20)
	var mimic *data.NpcTemplate
	for _, m := range b.crew.book.mimics {
		if m.NpcID == 45189 {
			mimic = m
		}
	}
	if mimic == nil {
		t.Fatal("圖鑑裡沒有變形怪")
	}
	at := point{b.at.x + 5, b.at.y}
	b.observe(objectPacket(objectSpec{id: mobID, at: at, name: "某個騎士", exp: mimic.Exp, level: byte(mimic.Level)}))
	if a := b.actors[mobID]; !a.monster || a.foe != mimic {
		t.Errorf("應該認得出是變形怪：%+v", a.foe)
	}
	b.observe(objectPacket(objectSpec{id: mobID, at: at, name: "某個騎士", exp: mimic.Exp + 1, level: byte(mimic.Level)}))
	if a := b.actors[mobID]; a.foe != nil {
		t.Errorf("經驗值不對，不是變形怪：%+v", a.foe)
	}
	b.observe(objectPacket(objectSpec{id: mobID, at: at, name: "某個騎士", exp: mimic.Exp, level: byte(mimic.Level) + 1}))
	if a := b.actors[mobID]; a.foe != nil {
		t.Errorf("等級不對，不是變形怪：%+v", a.foe)
	}
	if (*handbook)(nil).mimic(1, 1) != nil {
		t.Error("沒有圖鑑時認不出來")
	}
}

// 法師、幻術師與妖精沒有水就打不動，龍騎士打不過，11 級起不留在說話之島；湊到船資就走。
func TestCastersLeaveTheIsland(t *testing.T) {
	for class, want := range map[int]byte{
		classRoyal: sailLevel - 1, classDarkElf: sailLevel - 1, classWizard: sailLevel - 1, classIllusionist: sailLevel - 1,
		classElf: sailLevel - 1, classDragonKnight: sailLevel - 1, classKnight: isleTop,
	} {
		if got := isleMax(class); got != want {
			t.Errorf("職業 %d 最多待到 %d 級，卻是 %d", class, want, got)
		}
	}
	b, now := trainee(t, classWizard, 14), time.Now()
	b.mapID, b.at, b.camp = camps[islandCamp].mapID, camps[islandCamp].at, islandCamp
	b.holdsOnly(t, 950, adenaID, 49)
	if !b.islanded() || !b.broke(now) {
		t.Error("該離開了，還差一塊錢")
	}
	b.holdsOnly(t, 950, adenaID, 50)
	if b.broke(now) {
		t.Error("付得起船資了")
	}
}

// 該離開說話之島的人一毛錢都不花，身上用不到的東西照樣賣掉；到了大陸再買。
func TestIslandedPeopleSaveTheirFare(t *testing.T) {
	b := trainee(t, classWizard, 14)
	b.observe(fed(40)) // 肚子餓，肉一塊才一元
	i := slices.IndexFunc(b.crew.book.merchants, func(m merchant) bool { return sells(m.shop, meatID) && buys(m.shop, homeScrollID) })
	if i < 0 {
		t.Fatal("前提是有賣肉、也收東西的商人")
	}
	shop := b.crew.book.merchants[i].shop
	b.holdsOnly(t, 950, adenaID, 49)
	if b.deal(shop, 0) == nil {
		t.Fatal("前提是在大陸上會買肉")
	}
	b.mapID, b.at, b.camp = camps[islandCamp].mapID, camps[islandCamp].at, islandCamp
	if pkt := b.deal(shop, 0); pkt != nil {
		t.Errorf("在島上要存船資，卻花錢買東西：%v", pkt.RawBytes())
	}
	b.give(t, 951, morphScrollID, 5, " (5)")
	if j := slices.IndexFunc(b.crew.book.merchants, func(m merchant) bool { return buys(m.shop, morphScrollID) }); j < 0 || b.deal(b.crew.book.merchants[j].shop, 0) == nil {
		t.Error("用不到的東西照樣賣掉")
	}
}
