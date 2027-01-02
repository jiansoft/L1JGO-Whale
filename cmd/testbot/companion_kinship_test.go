package main

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/net/packet"
	"github.com/l1jgo/server/internal/world"
)

const (
	towerShield = 20239 // 小盾牌
	ironGloves  = 20163 // 鋼鐵手套，向海克特做
	plainGloves = 20182 // 手套
	mightBookID = 40269 // 黑暗精靈水晶(力量提升)
)

// clansman 是和 b 同一個血盟、不同隊、離得很遠的人，沒有盾牌，拿單手武器。
func (b *companion) clansman(t *testing.T, name string, class int, level byte) *companion {
	t.Helper()
	m := trainee(t, class, level)
	m.crew, m.charName, m.str, m.dex = b.crew, name, 18, 12
	m.clan, m.standing = b.clan, world.ClanRankProbation
	m.crew.members[name] = m
	return m
}

// banker 是威頓的倉庫管理員旁邊、基地就在威頓的盟員。
func banker(t *testing.T, class int, level byte) (b *companion, now time.Time) {
	t.Helper()
	b, now = porter(t, class, level)
	b.camp, b.str, b.dex = 4, 18, 12
	b.lose(950)
	b.holds(t, 3000)
	return b, now
}

// ---------- 錢 ----------

// 有錢的盟員把多的錢存進血盟倉庫：自己留八千，快存夠錢買想要的東西時先留著，倉庫裡的錢夠用了就不用再存。
func TestRichMembersFillTheVault(t *testing.T) {
	for name, tt := range map[string]struct {
		gold, pot int32
		prep      func(b *companion, now time.Time)
		want      int32
	}{
		"多的不到兩千，不用跑一趟":  {gold: 9_999, want: 0},
		"多出兩千":          {gold: 10_000, want: 2_000},
		"多很多":           {gold: 30_000, want: 22_000},
		"倉庫快滿了":         {gold: 30_000, pot: 45_000, want: 5_000},
		"倉庫夠用了":         {gold: 30_000, pot: 48_001, want: 0},
		"快存夠錢買巨斧了":      {gold: 15_000, prep: func(b *companion, _ time.Time) { b.desire = ambition{item: bigAxe, price: 14_300} }, want: 0},
		"買了巨斧還剩很多":      {gold: 25_000, prep: func(b *companion, _ time.Time) { b.desire = ambition{item: bigAxe, price: 14_300} }, want: 5_910},
		"離買得起卷軸還很遠":     {gold: 30_000, prep: func(b *companion, _ time.Time) { b.desire = ambition{item: weaponScrollID, price: 75_000} }, want: 22_000},
		"快存夠錢買卷軸了":      {gold: 60_000, prep: func(b *companion, _ time.Time) { b.desire = ambition{item: weaponScrollID, price: 75_000} }, want: 0},
		"有城堡的血盟自己管錢":    {gold: 30_000, prep: func(b *companion, _ time.Time) { b.crew.war.crown(diad, wolfName, time.Time{}) }, want: 0},
		"諸神殿堂的人":        {gold: 30_000, prep: func(b *companion, _ time.Time) { b.mentor = true }, want: 0},
		"跟著主人":          {gold: 30_000, prep: func(b *companion, _ time.Time) { b.mode = modeFollow }, want: 0},
		"最低階級不能用倉庫":     {gold: 30_000, prep: func(b *companion, _ time.Time) { b.standing = world.ClanRankPublic }, want: 0},
		"不在村裡":          {gold: 30_000, prep: func(b *companion, _ time.Time) { b.at.y -= 2 * townNear }, want: 0},
		"剛剛才存過":         {gold: 30_000, prep: func(b *companion, now time.Time) { b.nextTribute = now.Add(time.Second) }, want: 0},
		"還沒有血盟，要存錢創立血盟": {gold: 30_000, prep: func(b *companion, _ time.Time) { b.clan = "" }, want: 0},
	} {
		t.Run(name, func(t *testing.T) {
			b, now := banker(t, classKnight, 20)
			b.holds(t, tt.gold)
			b.crew.fund.see(wolfName, tt.pot)
			if tt.prep != nil {
				tt.prep(b, now)
			}
			if got := b.tribute(now); got != tt.want {
				t.Errorf("要存 %d，應該是 %d", got, tt.want)
			}
		})
	}

	b, now := banker(t, classKnight, 20)
	f := &b.crew.fund
	b.holds(t, 30_000)
	pkt, _, _ := b.errands(now)
	if kind, _, item, qty := b.opens(t, pkt, 500); kind != vaultPut || item != 800+b.id || qty != 22_000 {
		t.Fatalf("要存兩萬二，卻是 %d：%d 個 %d", kind, qty, item)
	}
	b.holds(t, 8000)
	if _, _, ok := b.bank(now); ok || b.levy != 0 || f.pot(wolfName) != 22_500 || f.Given != 22_000 || !strings.Contains(f.report(), "存進 22000 元") {
		t.Fatalf("存好了，身上還有 %d，倉庫裡 %d：%s", b.levy, f.pot(wolfName), f.report())
	}
	b.holds(t, 30_000)
	if _, _, ok := b.bank(now.Add(time.Minute)); ok {
		t.Error("剛存過，不要一直存")
	}
	if gap := b.nextTribute.Sub(now); gap < 20*time.Minute || gap > time.Hour {
		t.Errorf("%v 後再存", gap)
	}
}

// 存到一半走遠了，或倉庫一直沒有回答，就下次再說，不要擋住別的事。
func TestGivesUpOnTribute(t *testing.T) {
	b, now := banker(t, classKnight, 20)
	b.holds(t, 30_000)
	if _, _, ok := b.bank(now); !ok || b.levy != 22_000 {
		t.Fatalf("要去存錢，卻是 %d", b.levy)
	}
	b.at.y -= 2 * townNear
	if _, _, ok := b.bank(now); ok || b.levy != 0 || !b.openedAt.IsZero() {
		t.Errorf("已經離開村莊，還記著要存 %d", b.levy)
	}

	b, now = banker(t, classKnight, 20)
	b.holds(t, 30_000)
	b.bank(now)
	if _, _, ok := b.bank(now.Add(choreWait)); ok || b.levy != 0 || !now.Before(b.nextVault) {
		t.Errorf("倉庫沒有回答，還記著要存 %d", b.levy)
	}
}

// 沒錢買水的人領一些；錢夠買水、但差一點就買得起想要的東西的，補上差的。
func TestHelpsMembersShortOfMoney(t *testing.T) {
	for name, tt := range map[string]struct {
		class     int
		gold, pot int32
		prep      func(t *testing.T, b *companion)
		want      int32
	}{
		"沒錢買水，領倉庫的五分之一":    {gold: 1_499, pot: 5_000, want: 1_000},
		"倉庫很有錢，最多領兩千五":     {gold: 200, pot: 100_000, want: 2_500},
		"還有錢買水":            {gold: 1_500, pot: 100_000, want: 0},
		"差一點就買得起巨斧":        {gold: 10_000, pot: 55_450, prep: func(_ *testing.T, b *companion) { b.desire = ambition{item: bigAxe, price: 14_300} }, want: 11_090},
		"差太多，留給別人用":        {gold: 10_000, pot: 55_449, prep: func(_ *testing.T, b *companion) { b.desire = ambition{item: bigAxe, price: 14_300} }, want: 0},
		"已經買得起了":           {gold: 30_000, pot: 100_000, prep: func(_ *testing.T, b *companion) { b.desire = ambition{item: bigAxe, price: 14_300} }, want: 0},
		"強化普通裝備的卷軸太貴":      {gold: 60_000, pot: 500_000, prep: func(_ *testing.T, b *companion) { b.desire = ambition{item: weaponScrollID, price: 75_000} }, want: 0},
		"象牙塔鋼爪一次強化四級":      {class: classDarkElf, gold: 3_000, pot: 32_500, prep: func(t *testing.T, b *companion) { b.wields(t, ivoryClaw) }, want: 6_500},
		"沒有城堡的諸神不用":        {gold: 200, pot: 100_000, prep: func(_ *testing.T, b *companion) { b.mentor = true }, want: 0},
		"有城堡的血盟照每個人缺多少錢買水": {gold: 500, pot: 100_000, prep: func(_ *testing.T, b *companion) { b.crew.war.crown(diad, wolfName, time.Time{}) }, want: 4_500},
	} {
		t.Run(name, func(t *testing.T) {
			b, _ := banker(t, max(tt.class, classKnight), 20)
			b.wields(t, bigAxe)
			b.holds(t, tt.gold)
			b.crew.fund.see(wolfName, tt.pot)
			if tt.prep != nil {
				tt.prep(t, b)
			}
			if !b.saving() {
				t.Fatal("前提是要留兩千買魔法袋")
			}
			if got, _ := b.allowance(); got != tt.want {
				t.Errorf("可以領 %d，應該是 %d", got, tt.want)
			}
		})
	}
}

// 倉庫的錢不夠、沒領到時，等一下再來，不用等兩個小時。
func TestTriesDoleAgainSoon(t *testing.T) {
	b, now := banker(t, classKnight, 20)
	b.holds(t, 200)
	b.crew.fund.see(wolfName, 5000)
	pkt, _, _ := b.dole(now)
	b.opens(t, pkt, 10)
	b.dole(now.Add(choreWait))
	if gap := b.nextDole.Sub(now); gap < vaultRest || gap > 2*vaultRest {
		t.Errorf("%v 後才能再領", gap)
	}
}

// 沒水又沒錢的人，知道回村裡領得到錢買水，才會回去。
func TestCountsOnTheVaultForWater(t *testing.T) {
	broke := func(t *testing.T) (*companion, time.Time) {
		b, now := banker(t, classKnight, 20)
		b.lose(951)
		b.holds(t, 40)
		b.crew.fund.see(wolfName, 50_000)
		return b, now
	}
	b, now := broke(t)
	if b.report(now); b.grant != 2_470 || b.refill() < 50 || b.crew.posts[b.charName].refill != b.refill() {
		t.Errorf("領得到 %d 元，買得到 %d 瓶水", b.grant, b.refill())
	}
	for name, bad := range map[string]func(b *companion){
		"付不起倉庫的手續費": func(b *companion) { b.holds(t, 29) },
		"剛領過":       func(b *companion) { b.nextDole = now.Add(time.Hour) },
		"不能用倉庫":     func(b *companion) { b.standing = world.ClanRankPublic },
		"倉庫沒有錢":     func(b *companion) { b.crew.fund.see(wolfName, 0) },
	} {
		if b, now := broke(t); true {
			bad(b)
			if b.report(now); b.grant != 0 || b.refill() != 0 {
				t.Errorf("%s：以為領得到 %d 元", name, b.grant)
			}
		}
	}
	b, now = broke(t)
	b.holds(t, 10_000)
	b.desire = ambition{item: bigAxe, price: 10_000}
	if b.report(now); b.grant != 0 {
		t.Errorf("領來買裝備的錢不能算成買水的，卻以為有 %d 元", b.grant)
	}
	if gold, _ := b.allowance(); gold == 0 {
		t.Error("前提是領得到買裝備的錢")
	}
}

// ---------- 裝備與技能書 ----------

// 盟友離得很遠也看得到他用不到的東西；好得夠多的才值得經過血盟倉庫，工匠做得出來的排在後面。
func TestCovetsWhatClanmatesSpare(t *testing.T) {
	b, now := banker(t, classDragonKnight, 20)
	b.wields(t, ivoryAxe)
	far := b.clansman(t, "乙", classDragonKnight, 20)
	for i, id := range []int32{greatShield, 40269, 148} {
		far.give(t, 700+int32(i), id, 1, "")
	}
	far.wields(t, bigAxe)
	far.mapID = 307 // 不在同一張地圖
	tell(now, far)
	if spares := far.spares(); !slices.Contains(spares, 40269) || !slices.Contains(spares, 148) {
		t.Fatalf("自己用不到的只有 %v", spares)
	}
	wants := b.covet(now)
	if !slices.Contains(wants, bigAxe) || slices.Contains(wants, 40269) {
		t.Errorf("想要 %v：巨斧比象牙塔斧頭好很多，黑妖的技能書騎士用不到", wants)
	}
	if i := slices.IndexFunc(wants, func(id int32) bool { return slices.Contains(b.crew.book.crafts, id) }); i >= 0 && i < len(wants)-1 && !slices.Contains(b.crew.book.crafts, wants[len(wants)-1]) {
		t.Errorf("現成的要排在工匠做的前面：%v", wants)
	}

	before := slices.Clone(wants)
	far.lose(702)
	tell(now, far)
	if later := b.covet(now.Add(covetEvery)); slices.Contains(later, bigAxe) || !slices.Equal(wants, before) {
		t.Errorf("他沒有了，卻還想要 %v；公佈出去的 %v 被改成 %v", later, before, wants)
	}
	if b.covet(now.Add(covetEvery + time.Second)); !b.nextCovet.Equal(now.Add(2 * covetEvery)) {
		t.Error("不用每次都重新看一遍")
	}

	far.clan = "曙光旅團"
	far.give(t, 702, 148, 1, "")
	tell(now, far)
	if b.nextCovet = (time.Time{}); slices.Contains(b.covet(now), bigAxe) {
		t.Error("別的血盟的東西不能要")
	}
	b.crew.fund.stock(wolfName, map[int32]int32{bigAxe: 1, 40408: 500})
	if b.nextCovet = (time.Time{}); !slices.Contains(b.covet(now), bigAxe) {
		t.Error("血盟倉庫裡有一把")
	}
	if b.mentor = true; b.covet(now) != nil {
		t.Error("諸神有自己的血盟，不要拿")
	}
}

// 隊友用不到的，好一點點也要；離得遠的，好一點點不值得跑一趟倉庫。一次最多要四樣，同一個部位只要最好的。
func TestCovetsOnlyWhatIsWorthTheTrip(t *testing.T) {
	b, now := banker(t, classKnight, 20)
	b.wields(t, bigAxe)
	for i, id := range []int32{20011, 20110, 20205} { // 抗魔法頭盔、抗魔法鏈甲、長靴
		b.give(t, 710+int32(i), id, 1, " ($117)")
	}
	small := int32(0)
	for id := int32(20000); id < 20300 && small == 0; id++ {
		if info := b.crew.book.items.Get(id); info != nil && info.Tradeable && !slices.Contains(b.crew.book.crafts, id) {
			if g := b.gain(info, 0); g > 0 && g < worthTravel {
				small = id
			}
		}
	}
	if small == 0 {
		t.Fatal("找不到只好一點點的防具")
	}
	far := b.clansman(t, "乙", classKnight, 20)
	far.give(t, 700, small, 1, "")
	far.give(t, 701, small, 1, " ($117)") // 自己穿著一件，多的這件用不到
	tell(now, far)
	if wants := b.covet(now); slices.Contains(wants, small) {
		t.Errorf("%s只好千分之 %d，不用特地送", b.crew.book.items.Get(small).Name, b.gain(b.crew.book.items.Get(small), 0))
	}
	far.at, far.mapID = point{b.at.x + 3, b.at.y}, b.mapID
	tell(now, far)
	if b.nextCovet = (time.Time{}); !slices.Contains(b.covet(now), small) {
		t.Error("就在旁邊，順手拿過來就好")
	}

	b.bag = nil
	all := map[int32]int32{}
	for id := int32(20000); id < 20400; id++ {
		if info := b.crew.book.items.Get(id); info != nil && info.Tradeable {
			all[id] = 1
		}
	}
	b.crew.fund.stock(wolfName, all)
	b.nextCovet = time.Time{}
	wants, parts := b.covet(now), map[world.EquipSlot]bool{}
	for _, id := range wants {
		info := b.crew.book.items.Get(id)
		parts[slotOf(info)] = true
		for other := range all {
			if o := b.crew.book.items.Get(other); slotOf(o) == slotOf(info) && b.merit(o) > b.merit(info) {
				t.Errorf("%s比%s好", o.Name, info.Name)
			}
		}
	}
	if len(wants) != 4 || len(parts) != 4 || b.merit(b.crew.book.items.Get(wants[0])) < b.merit(b.crew.book.items.Get(wants[3])) {
		t.Errorf("四個部位各一樣，好的在前面，卻是 %v", wants)
	}
}

// 用不到的東西有盟友要就留著；倉庫裡已經夠了、自己還用得到、不能給人、背太重時不留。
func TestKeepsWhatClanmatesWant(t *testing.T) {
	axe := func(b *companion) bagItem {
		return b.bag[slices.IndexFunc(b.bag, func(it bagItem) bool { return it.id == 702 })]
	}
	for name, tt := range map[string]struct {
		prep func(t *testing.T, b, mate *companion)
		want bool
	}{
		"盟友想要":      {nil, true},
		"倉庫裡已經有一把":  {func(_ *testing.T, b, _ *companion) { b.crew.fund.stock(wolfName, map[int32]int32{bigAxe: 1}) }, false},
		"別的血盟的人想要":  {func(_ *testing.T, _, mate *companion) { mate.clan = "曙光旅團" }, false},
		"盟友已經有更好的":  {func(t *testing.T, _, mate *companion) { mate.wields(t, bigAxe) }, false},
		"自己還用得到":    {func(t *testing.T, b, _ *companion) { b.wields(t, ivoryAxe) }, false},
		"背太重了":      {func(_ *testing.T, b, _ *companion) { b.load = loadNoRegen - loadSlack }, false},
		"跟著主人的人不管":  {func(_ *testing.T, b, _ *companion) { b.mode = modeFollow }, false},
		"沒有血盟":      {func(_ *testing.T, b, _ *companion) { b.clan = "" }, false},
		"主人給的不能送人":  {func(_ *testing.T, b, _ *companion) { b.bag[len(b.bag)-1].gift = true }, false},
		"不能交易的不能送人": {func(_ *testing.T, b, _ *companion) { untradeable(&b.bag[len(b.bag)-1]) }, false},
	} {
		t.Run(name, func(t *testing.T) {
			b, now := banker(t, classDragonKnight, 20)
			b.wields(t, bigAxe)
			mate := b.clansman(t, "乙", classDragonKnight, 20)
			mate.wields(t, ivoryAxe)
			b.give(t, 702, bigAxe, 1, "")
			if tt.prep != nil {
				tt.prep(t, b, mate)
			}
			tell(now, b, mate)
			mate.nextCovet = time.Time{}
			tell(now, mate)
			if got := b.bespoken(axe(b)); got != tt.want {
				t.Errorf("要不要留給盟友：%v", got)
			}
			if tt.want && (b.useless(axe(b)) || !b.pooled(axe(b)) || b.excess(axe(b)) != 0) {
				t.Error("要留給盟友的，不能賣掉或丟掉")
			}
		})
	}

	// 兩個人想要，倉庫裡只有一把，還要再放一把
	b, now := banker(t, classKnight, 20)
	b.wields(t, bigAxe)
	b.give(t, 702, bigAxe, 1, "")
	tell(now, b)
	for _, name := range []string{"乙", "丙"} {
		mate := b.clansman(t, name, classDragonKnight, 20)
		mate.wields(t, ivoryAxe)
		tell(now, mate)
	}
	b.crew.fund.stock(wolfName, map[int32]int32{bigAxe: 1})
	if n := b.askers(axe(b)); n != 2 || !b.bespoken(axe(b)) {
		t.Errorf("有 %d 個人想要", n)
	}
}

// 自己還用得到的，盟友想要也不給。
func TestDoesNotGiveAwayOwnGear(t *testing.T) {
	b, now := banker(t, classDragonKnight, 20)
	b.wields(t, ivoryAxe)
	b.give(t, 702, bigAxe, 1, "")
	mate := b.clansman(t, "乙", classDragonKnight, 20)
	mate.coveted, mate.nextCovet = []int32{bigAxe}, now.Add(time.Hour)
	tell(now, b, mate)
	if it := b.bag[len(b.bag)-1]; b.askers(it) != 0 || b.pooled(it) {
		t.Error("巨斧比手上的象牙塔斧頭好")
	}
	b.lose(900)
	b.give(t, 901, bigAxe, 1, " ($9)")
	if it := b.bag[slices.IndexFunc(b.bag, func(it bagItem) bool { return it.id == 702 })]; b.askers(it) != 1 {
		t.Error("手上已經有一把，多的可以給")
	}
}

// untradeable 把這一件換成不能交易的。
func untradeable(it *bagItem) {
	info := *it.info
	info.Tradeable, it.info = false, &info
}

// 背太重要丟東西時，剛撿到、還沒問過盟友的先留著；沒有人要才丟。
func TestAsksClanBeforeThrowingAway(t *testing.T) {
	b, now := banker(t, classKnight, 20)
	b.wields(t, bigAxe)
	b.give(t, 702, bigAxe, 1, "")
	book := *b.crew.book // 所有測試共用一份，不能直接改
	book.price = nil     // 沒有店收購
	b.crew.book, b.load = &book, loadTidy+1
	if b.unburden(now) != nil {
		t.Fatal("才剛撿到，先問問盟友")
	}
	if b.unburden(now.Add(kinLook-time.Second)) != nil {
		t.Error("還在等盟友回答")
	}
	if pkt := b.unburden(now.Add(kinLook)); pkt == nil || pkt.RawBytes()[0] != packet.C_OPCODE_DESTROY_ITEM || packet.NewReader(pkt.RawBytes()).ReadD() != 702 {
		t.Error("沒有人要，應該丟掉")
	}

	for name, prep := range map[string]func(b *companion){
		"重到不能回血了": func(b *companion) { b.load = loadNoRegen },
		"沒有血盟":    func(b *companion) { b.clan = "" },
		"不能交易":    func(b *companion) { untradeable(&b.bag[len(b.bag)-1]) },
	} {
		b, now := banker(t, classKnight, 20)
		b.wields(t, bigAxe)
		b.give(t, 702, bigAxe, 1, "")
		if prep(b); b.offering(b.bag[len(b.bag)-1], now) {
			t.Errorf("%s：不用等盟友回答", name)
		}
	}

	b.shown = map[int32]time.Time{}
	for id := range int32(101) {
		b.shown[id] = now
	}
	if b.offering(b.bag[len(b.bag)-1], now); len(b.shown) != 1 {
		t.Errorf("早就丟掉的不用再記著，卻記了 %d 個", len(b.shown))
	}
}

// 盟友要的裝備回村裡時馬上放進血盟倉庫，不用湊滿八個材料；他回村時領走，穿起來。
func TestHandsOverThroughTheVault(t *testing.T) {
	b, now := banker(t, classKnight, 20)
	f := &b.crew.fund
	b.wields(t, bigAxe)
	b.nextStash = now.Add(time.Hour)
	b.give(t, 702, bigAxe, 1, "")
	b.give(t, 960, boneID, 5, " (5)")
	mate := b.clansman(t, "乙", classDragonKnight, 20)
	mate.wields(t, ivoryAxe)
	if _, _, ok := b.stash(now); ok {
		t.Fatal("還沒有人說要")
	}
	tell(now, b, mate)
	mate.nextCovet = time.Time{}
	tell(now, mate)

	pkt, _, _ := b.stash(now)
	if kind, list := b.shelves(t, pkt); kind != vaultPut || !slices.Equal(list, []lot{{702, 1}, {960, 5}}) {
		t.Fatalf("先放盟友要的巨斧，材料順便放，卻是 %d：%v", kind, list)
	}
	if _, _, ok := b.stash(now); !ok {
		t.Fatal("等倉庫收下")
	}
	b.lose(702)
	b.lose(960)
	if _, _, ok := b.stash(now); ok || f.Left != 1 || f.Stored != 5 || f.stocked(wolfName, bigAxe) != 1 {
		t.Fatalf("留了 %d 件給盟友，放了 %d 個材料", f.Left, f.Stored)
	}

	// 盟友回到村裡
	mate.mapID, mate.at, mate.camp = b.mapID, point{b.at.x + 1, b.at.y}, 4
	mate.actors[keeperObj] = b.actors[keeperObj]
	mate.holds(t, 29)
	if mate.nextCovet = (time.Time{}); slices.Contains(mate.covet(now), bigAxe) {
		if _, _, ok := mate.claim(now); ok {
			t.Error("付不起手續費")
		}
	} else {
		t.Fatal("倉庫裡有巨斧，應該想要")
	}
	mate.holds(t, 500)
	for name, busy := range map[string]func(){
		"先存錢":    func() { mate.levy = 1 },
		"先領錢":    func() { mate.draw = 1 },
		"正在放材料":  func() { mate.parcel = &parcel{} },
		"正在找工匠":  func() { mate.pact = &bargain{} },
		"剛被拒絕":   func() { mate.nextVault = now.Add(time.Second) },
		"正在攻城":   func() { b.crew.war.raging.Store(true) },
		"最低階級":   func() { mate.standing = world.ClanRankPublic },
		"離倉庫很遠":  func() { mate.at.y -= 2 * townNear },
		"跟著主人的人": func() { mate.mode = modeFollow },
	} {
		if busy(); true {
			if _, _, ok := mate.claim(now); ok {
				t.Errorf("%s：不該去領", name)
			}
		}
		mate.levy, mate.draw, mate.parcel, mate.pact, mate.nextVault, mate.standing, mate.mode = 0, 0, nil, nil, time.Time{}, world.ClanRankProbation, modeFree
		b.crew.war.raging.Store(false)
		mate.at = point{b.at.x + 1, b.at.y}
	}
	mate.nextGift, mate.nextBag, mate.nextShop, mate.food = now.Add(time.Hour), now.Add(time.Hour), now.Add(time.Hour), 225
	pkt, _, _ = mate.errands(now)
	if kind, list := mate.shelves(t, pkt, lot{bigAxe, 1}, lot{boneID, 5}); kind != vaultTake || !slices.Equal(list, []lot{{100_000 + bigAxe, 1}}) {
		t.Fatalf("要領巨斧，卻是 %d：%v", kind, list)
	}
	if _, _, ok := mate.claim(now); !ok {
		t.Fatal("等倉庫拿出來")
	}
	mate.give(t, 703, bigAxe, 1, "")
	if _, _, ok := mate.claim(now); ok || mate.parcel != nil || f.Claimed != 1 || f.stocked(wolfName, bigAxe) != 0 {
		t.Errorf("領走了 %d 件，倉庫裡還有 %d 件", f.Claimed, f.stocked(wolfName, bigAxe))
	}
	if used(mate.wear(now)) != 703 {
		t.Error("領到了要換上")
	}
	if !strings.Contains(f.report(), "留給盟友 1 件，領走 1 件") {
		t.Error(f.report())
	}
}

// 別人先領走了就按取消，下次不會再去。
func TestSomeoneElseClaimedIt(t *testing.T) {
	b, now := banker(t, classDragonKnight, 20)
	b.wields(t, ivoryAxe)
	b.crew.fund.stock(wolfName, map[int32]int32{bigAxe: 1})
	pkt, _, ok := b.claim(now)
	if !ok {
		t.Fatal("應該去領")
	}
	if kind, list := b.shelves(t, pkt, lot{boneID, 5}); kind != vaultTake || len(list) != 0 {
		t.Fatalf("沒有了，要按取消，卻是 %v", list)
	}
	later := now.Add(choreWait)
	if _, _, ok := b.claim(later); ok || b.parcel != nil || b.crew.fund.Claimed != 0 {
		t.Error("沒領到")
	}
	if b.nextVault = (time.Time{}); true {
		if _, _, ok := b.claim(later); ok {
			t.Error("倉庫裡沒有了，不用再去")
		}
	}
	if !b.crew.fund.hold(wolfName, "別人", later) {
		t.Error("要讓別人用")
	}
}

// 兩個人同時要放一樣的東西時，後面的人看到倉庫裡已經夠了就不放。
func TestDoesNotPileUpGifts(t *testing.T) {
	b, now := banker(t, classKnight, 20)
	b.wields(t, bigAxe)
	b.give(t, 702, bigAxe, 1, "")
	mate := b.clansman(t, "乙", classDragonKnight, 20)
	mate.wields(t, ivoryAxe)
	tell(now, b, mate)
	mate.nextCovet = time.Time{}
	tell(now, mate)
	pkt, _, _ := b.stash(now)
	if kind, list := b.shelves(t, pkt, lot{bigAxe, 1}); kind != vaultTake || len(list) != 0 {
		t.Errorf("別人剛放了一把，卻還要放 %v", list)
	}
}

// 附近的盟友就算不同隊，沒水的分他水，沒錢的分他錢。
func TestSharesWithNearbyClanmates(t *testing.T) {
	for name, tt := range map[string]struct {
		water, gold int32 // 自己有的
		want        int32
	}{
		"分他水": {water: 40, gold: 500, want: healPotionID},
		"分他錢": {water: 3, gold: 6000, want: adenaID},
		"都不多": {water: 3, gold: 900, want: 0},
	} {
		t.Run(name, func(t *testing.T) {
			b, now := banker(t, classKnight, 20)
			b.wields(t, bigAxe)
			b.holds(t, tt.gold)
			b.holdsOnly(t, 951, healPotionID, tt.water)
			b.give(t, 905, potionBagID, 1, "") // 不用存錢買魔法袋
			mate := b.clansman(t, "乙", classKnight, 20)
			mate.mapID, mate.at = b.mapID, point{b.at.x + 2, b.at.y}
			mate.wields(t, bigAxe)
			mate.holds(t, 50)
			tell(now, b, mate)
			pkt, _, ok := b.passDown(now)
			if ok != (tt.want != 0) {
				t.Fatalf("要不要給：%v", ok)
			}
			if tt.want == 0 {
				return
			}
			if pkt == nil || pkt.RawBytes()[0] != packet.C_OPCODE_DROP {
				t.Fatalf("要放在他腳邊：%v", pkt)
			}
			if r := packet.NewReader(pkt.RawBytes()); r.ReadH() != uint16(b.at.x) || r.ReadH() != uint16(b.at.y) || r.ReadD() != b.find(tt.want) {
				t.Error("給錯東西")
			}
		})
	}
	b, _ := banker(t, classKnight, 20)
	if got := b.itemName(951); got != b.crew.book.items.Get(healPotionID).Name || b.itemName(12345) != "東西" {
		t.Errorf("名稱是 %q", got)
	}
}

// 工匠做得出來、自己用不到但盟友想要的裝備，付了工錢還很有錢的人幫他做。
func TestOrdersGearForClanmates(t *testing.T) {
	smith := func(t *testing.T, gold int32) (*companion, time.Time) {
		b, now := porter(t, classKnight, 30)
		b.lose(950)
		b.give(t, 950, adenaID, gold, " (9)")
		b.give(t, 960, plainGloves, 1, "")
		b.give(t, 961, 40408, 400, " (400)")
		b.give(t, 962, 20174, 1, " ($117)") // 自己戴著一樣好的雪人手套
		b.artisanAt(t, 70642)
		return b, now
	}
	gloves := func(d *bargain) bool {
		return d != nil && slices.ContainsFunc(d.orders, func(o swap) bool { return o.makes == ironGloves })
	}
	b, now := smith(t, 33_000)
	if b.gain(b.crew.book.items.Get(ironGloves), 0) > 0 {
		t.Fatal("前提是自己用不到")
	}
	if gloves(b.seekTrade(now)) {
		t.Error("沒有人要，不用做")
	}
	if !slices.Contains(b.crew.book.crafts, ironGloves) {
		t.Fatalf("工匠做得出來的只有 %v", b.crew.book.crafts)
	}
	for name, tt := range map[string]struct {
		gold int32
		want bool
	}{"付了工錢還有八千": {33_000, true}, "付了工錢就不到八千": {32_999, false}} {
		b, now := smith(t, tt.gold)
		tell(now, b)
		mate := b.clansman(t, "乙", classIllusionist, 20)
		mate.coveted, mate.nextCovet = []int32{ironGloves}, now.Add(time.Hour)
		tell(now, mate)
		if got := gloves(b.seekTrade(now)); got != tt.want {
			t.Errorf("%s：要不要做 %v", name, got)
		}
		b.crew.fund.discharge(wolfName, b.charName)
		b.nextTrade = now
		b.crew.fund.stock(wolfName, map[int32]int32{ironGloves: 1})
		if gloves(b.seekTrade(now)) {
			t.Errorf("%s：已經做好一雙放在倉庫了", name)
		}
	}
}

// 技能書也算：盟友學得會、自己學不會的留給他。
func TestSavesLessonsForClanmates(t *testing.T) {
	b, now := banker(t, classKnight, 20)
	b.give(t, 702, mightBookID, 1, "")
	it := b.bag[len(b.bag)-1]
	if it.info.ItemType != "spellbook" || !b.sheds(it) || !b.useless(it) {
		t.Fatalf("%s騎士用不到", it.info.Name)
	}
	mate := b.clansman(t, "乙", classDarkElf, 20)
	mate.maxMP = 200
	tell(now, b)
	if wants := mate.covet(now); !slices.Contains(wants, mightBookID) {
		t.Fatalf("黑妖學得會%s，卻只想要 %v", it.info.Name, wants)
	}
	tell(now, mate)
	if b.useless(it) || !b.pooled(it) {
		t.Error("要留給黑妖")
	}
	if got, ok := b.heirloom(&post{asks: []int32{mightBookID}}); !ok || got.id != 702 {
		t.Error("他就在旁邊時直接給他")
	}
}

// 人多時看的是快照，找到的盟友要和一個一個看一樣。
func TestFindsClansmenInBigCrew(t *testing.T) {
	c := &crew{members: map[string]*companion{}, posts: map[string]post{}}
	me := &companion{TestClient: &TestClient{charName: "自己"}, crew: c}
	for i := range int32(boardFrom + 10) {
		name := fmt.Sprint("人", i)
		c.members[name] = me
		c.posts[name] = post{mapID: 4, clan: []string{wolfName, "曙光旅團", ""}[i%3]}
	}
	c.posts["離線的"] = post{clan: wolfName}
	names := func() (list []string) {
		for _, p := range c.clansmen(wolfName) {
			list = append(list, p.name)
		}
		slices.Sort(list)
		return list
	}
	one := names()
	c.redraw()
	if c.board.Load() == nil {
		t.Fatal("前提是有快照")
	}
	if all := names(); len(all) != 104 || !slices.Equal(one, all) {
		t.Errorf("快照裡有 %d 個盟友，一個一個看是 %d 個", len(all), len(one))
	}
	if c.clansmen("") != nil {
		t.Error("沒有血盟的人沒有盟友")
	}
}

// 免得名稱改了沒發現：這幾樣道具要是我們以為的東西。
func TestKinshipItems(t *testing.T) {
	book, err := testBook()
	if err != nil {
		t.Fatal(err)
	}
	for id, name := range map[int32]string{towerShield: "小盾牌", ironGloves: "鋼鐵手套", plainGloves: "手套", bigAxe: "巨斧"} {
		if info := book.items.Get(id); info == nil || info.Name != name || info.Category == data.CategoryEtcItem {
			t.Errorf("%d 不是%s", id, name)
		}
	}
}

// 練到指定的等級、自己到處練功的人沒有基地，路過有倉庫的村莊時也領得到錢買水，而且很快就能再領。
func TestLoneVeteransDrawTheDole(t *testing.T) {
	setup := func(t *testing.T) (*companion, time.Time) {
		b, now := banker(t, classDragonKnight, 45)
		b.crew.cfg.goal, b.camp = 45, 0
		b.holds(t, 200)
		b.crew.fund.see(wolfName, 50_000)
		if b.squadding() || b.atBase(townNear) {
			t.Fatal("前提是已經不編隊，也不在第一個基地旁邊")
		}
		return b, now
	}
	b, now := setup(t)
	pkt, _, ok := b.dole(now)
	if !ok {
		t.Fatal("在倉庫旁邊，沒有去領")
	}
	if kind, _, _, qty := b.opens(t, pkt, 50_000); kind != vaultTake || qty != doleMost {
		t.Errorf("領的是 %d：%d", kind, qty)
	}
	if gap := b.nextDole.Sub(now); gap != doleSoon {
		t.Errorf("%v 後才能再領", gap)
	}
	b, now = setup(t)
	b.holds(t, doleBelow+100)
	if _, _, ok := b.dole(now); ok {
		t.Error("還有錢，不用領")
	}
	b, now = setup(t)
	b.at.x += 400
	if _, _, ok := b.dole(now); ok {
		t.Error("不在村裡，不用特地跑一趟")
	}
}
