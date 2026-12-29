package main

import (
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/net/packet"
)

const (
	ivoryClaw   = 156   // 象牙塔鋼爪
	ivoryCloak  = 21138 // 象牙塔的斗篷
	ivoryGloves = 20173 // 修練者皮手套
)

// 旅人諮詢員賣的兩種卷軸、按鈕與價錢，和伺服器的資料一樣；能強化的裝備都強化得了。
func TestIvoryScrollsMatchServer(t *testing.T) {
	book, err := testBook()
	if err != nil {
		t.Fatal(err)
	}
	var file data.NpcScriptFile
	if err := loadYAML("../../data/yaml/npc_scripts.yaml", &file); err != nil {
		t.Fatal(err)
	}
	for scrollID, s := range ivoryScrolls {
		found := false
		for _, script := range file.Scripts {
			if script.Name != s.action || !slices.Contains(script.NpcIDs, guideNPC) {
				continue
			}
			m := script.Do[0].Make
			found = m.Items[0].ItemID == scrollID && m.Items[0].Amount == 1 && m.Materials[0].ItemID == adenaID && int64(m.Materials[0].Amount) == s.price
		}
		if !found {
			t.Errorf("旅人諮詢員的按鈕 %q 不是用 %d 元換一張%s", s.action, s.price, book.items.Get(scrollID).Name)
		}
		for _, id := range tempers(scrollID) {
			info := book.items.Get(id)
			if info == nil || info.SafeEnchant <= 0 || (info.Category == data.CategoryWeapon) != (scrollID == ivoryWeaponScrollID) {
				t.Errorf("%d 不能用%s強化", id, book.items.Get(scrollID).Name)
			}
		}
	}
	if len(ivoryScrolls) != 2 || len(tempers(weaponScrollID)) != 0 {
		t.Error("只有這兩種卷軸")
	}
}

// 黑妖新手拿的象牙塔鋼爪強化到 +6，比店裡賣的還好用；到了 +6、換成更好的，或等級太高太低時就不用。
func TestTempersIvoryWeapon(t *testing.T) {
	claw := func(t *testing.T) *companion {
		b, _ := banker(t, classDarkElf, 20)
		b.wields(t, ivoryClaw)
		return b
	}
	b := claw(t)
	p := b.temper(ivoryWeaponScrollID)
	if p.info == nil || p.info.ItemID != ivoryClaw || p.id != 900 || p.left() != 6 || p.each < 50 {
		t.Fatalf("要強化象牙塔鋼爪：%+v，還要 %d 張", p, p.left())
	}
	b.give(t, 901, ivoryWeaponScrollID, 2, " (2)")
	if n := b.scrollsShort(ivoryWeaponScrollID); n != 4 {
		t.Errorf("已經有兩張，還差四張，卻是 %d", n)
	}
	for name, change := range map[string]func(b *companion){
		"已經是 +6":   func(b *companion) { b.bag[len(b.bag)-1].enchant = 6 },
		"有更好的武器":   func(b *companion) { b.wields(t, 159) }, // 大馬士革 鋼爪
		"等級太低":     func(b *companion) { b.level = 12 },
		"旅人諮詢員不幫忙": func(b *companion) { b.level, b.crew.cfg.goal = 46, 60 },
		"諸神":       func(b *companion) { b.mentor = true },
		"跟著主人的人":   func(b *companion) { b.mode = modeFollow },
		"主人給的":     func(b *companion) { b.bag[len(b.bag)-1].gift = true },
		"沒有資料":     func(b *companion) { b.crew.book = nil },
	} {
		if b = claw(t); true {
			change(b)
			if p := b.temper(ivoryWeaponScrollID); p.info != nil || p.left() != 0 {
				t.Errorf("%s：不用強化%s", name, p.info.Name)
			}
		}
	}
}

// 防具先強化穿著的斗篷；手套還沒有，旅人諮詢員免費給一雙。
func TestTempersFreeArmor(t *testing.T) {
	b, _ := banker(t, classKnight, 20)
	b.wields(t, bigAxe)
	b.give(t, 711, 20011, 1, " ($117)") // 抗魔法頭盔
	b.give(t, 712, 20110, 1, " ($117)") // 抗魔法鏈甲
	b.give(t, 713, 20205, 1, " ($117)") // 長靴
	b.give(t, 710, ivoryCloak, 1, " ($117)")
	if p := b.temper(ivoryArmorScrollID); p.info == nil || p.info.ItemID != ivoryCloak || p.id != 710 || p.left() != 4 {
		t.Fatalf("先強化斗篷：%+v", p)
	}
	b.bag[len(b.bag)-1].enchant = 4
	p := b.temper(ivoryArmorScrollID)
	if p.info == nil || p.info.ItemID != ivoryGloves || p.id != 0 || p.left() != 4 {
		t.Fatalf("斗篷好了，換手套：%+v", p)
	}
	b.give(t, 714, ivoryGloves, 1, "")
	if p := b.temper(ivoryArmorScrollID); p.id != 714 {
		t.Errorf("領到手套了：%+v", p)
	}
	if it := b.bag[len(b.bag)-1]; !b.tempering(it) || b.useless(it) {
		t.Error("正要強化的手套不能丟掉")
	}
	b.bag[len(b.bag)-1].gift = true
	if p := b.temper(ivoryArmorScrollID); p.id == 714 {
		t.Error("主人給的手套不要動")
	}
	b.bag[len(b.bag)-1].gift, b.bag[len(b.bag)-1].enchant = false, 4
	if p := b.temper(ivoryArmorScrollID); p.info != nil && p.info.ItemID == ivoryGloves {
		t.Error("手套也好了")
	}
}

// 買幾張要看錢夠不夠：先買武器的，買完還要有錢買水；一趟最多四張。
func TestBuysIvoryScrolls(t *testing.T) {
	for name, tt := range map[string]struct {
		gold int32
		prep func(t *testing.T, b *companion)
		want []string
	}{
		"差一塊錢":       {gold: 4_999, want: nil},
		"一張武器的":      {gold: 5_000, want: []string{"4"}},
		"剩下的錢先存起來":   {gold: 6_400, want: []string{"4"}},
		"最多四張":       {gold: 30_000, want: []string{"4", "4", "4", "4"}},
		"不用存錢買魔法袋":   {gold: 3_000, prep: func(t *testing.T, b *companion) { b.give(t, 905, potionBagID, 1, "") }, want: []string{"4"}},
		"已經有五張武器的":   {gold: 30_000, prep: func(t *testing.T, b *companion) { b.give(t, 906, ivoryWeaponScrollID, 5, " (5)") }, want: []string{"4"}},
		"先存錢買更好的鋼爪":  {gold: 30_000, prep: func(t *testing.T, b *companion) { wants(b, 164) }, want: []string{"4", "4", "4", "4"}},
		"武器好了，先存錢買盾": {gold: 9_000, prep: func(t *testing.T, b *companion) { b.wields(t, 159); wants(b, 164) }, want: nil},
		"武器好了，強化防具":  {gold: 9_000, prep: func(t *testing.T, b *companion) { b.wields(t, 159) }, want: []string{"3", "3", "3", "3"}},
		"卷軸太貴，先強化防具": {gold: 9_000, prep: func(t *testing.T, b *companion) {
			b.wields(t, 159)
			b.desire = ambition{item: weaponScrollID, price: 75_000}
		}, want: []string{"3", "3", "3", "3"}},
	} {
		t.Run(name, func(t *testing.T) {
			b, _ := banker(t, classDarkElf, 20)
			b.wields(t, ivoryClaw)
			b.give(t, 710, ivoryCloak, 1, " ($117)")
			if tt.prep != nil {
				tt.prep(t, b)
			}
			b.holds(t, tt.gold)
			if got := b.temperings(); !slices.Equal(got, tt.want) {
				t.Errorf("要按 %v，應該是 %v", got, tt.want)
			}
		})
	}
}

// wants 讓 b 正在存錢買 item，一萬元。
func wants(b *companion, item int32) { b.desire = ambition{item: item, price: 10_000} }

// 旅人諮詢員那裡一次辦完：領手套、買卷軸；拿到以後一張一張用掉，沒穿著的也能強化。
func TestVisitsGuideForScrolls(t *testing.T) {
	b, now := banker(t, classKnight, 20)
	b.wields(t, bigAxe)
	for i, id := range []int32{ivoryCloak, 20011, 20110, 20205, 20239} {
		b.give(t, 710+int32(i), id, 1, " ($117)")
	}
	b.bag[len(b.bag)-5].enchant = 4 // 斗篷好了
	b.holds(t, 6_000)
	b.give(t, 905, potionBagID, 1, "")
	b.nextGift, b.nextBag = time.Time{}, now.Add(time.Hour)
	if got := b.entitled(now); !slices.Equal(got, []string{"2", "3", "3", "3", "3"}) {
		t.Fatalf("先領手套，再買四張卷軸，卻是 %v", got)
	}
	b.nextGift = now.Add(time.Second)
	if got := b.entitled(now); len(got) != 0 {
		t.Errorf("剛去過，卻又要 %v", got)
	}
	b.nextGift = time.Time{}
	b.helper(t, guideNPC)
	pkt, _, ok := b.welfare(shopRange, now)
	if !ok || pkt == nil {
		t.Fatal("就在旁邊，應該跟他說")
	}
	if r := packet.NewReader(pkt.RawBytes()); r.ReadD() != mobID || r.ReadS() != "2" || len(b.tasks) != 4 {
		t.Errorf("先領手套，後面還有四件事，卻排了 %d 件", len(b.tasks))
	}

	b.give(t, 720, ivoryGloves, 1, "")
	b.give(t, 721, ivoryArmorScrollID, 4, " (4)")
	if len(b.entitled(now.Add(giftEvery+time.Second))) != 0 {
		t.Error("手套有了，卷軸也夠了")
	}
	b.nextEnchant = time.Time{}
	pkt = b.enchant(now)
	if pkt == nil || used(pkt) != 721 {
		t.Fatalf("應該用掉卷軸：%v", pkt)
	}
	if r := packet.NewReader(pkt.RawBytes()); r.ReadD() != 721 || r.ReadD() != 720 {
		t.Error("要用在手套上")
	}
	b.bag[slices.IndexFunc(b.bag, func(it bagItem) bool { return it.id == 720 })].enchant = 1
	b.gains = nil
	if used(b.wear(now)) != 720 {
		t.Error("強化過的手套要戴上")
	}
	b.bag = slices.DeleteFunc(b.bag, func(it bagItem) bool { return it.id == 720 })
	if b.nextEnchant = (time.Time{}); b.enchant(now) != nil {
		t.Error("手套還沒領到，卷軸先留著")
	}
	if got := b.entitled(now.Add(giftEvery + time.Second)); !slices.Equal(got, []string{"2"}) {
		t.Errorf("有卷軸了，只差手套，卻是 %v", got)
	}
}

// 只是要買卷軸時不要跑太遠；要領東西時照樣去。
func TestBuysScrollsOnlyNearby(t *testing.T) {
	setup := func(t *testing.T) (*companion, time.Time) {
		b, now := banker(t, classDarkElf, 20)
		b.wields(t, ivoryClaw)
		for i, id := range giftGear {
			b.give(t, 710+int32(i), id, 1, " ($117)")
		}
		b.holds(t, 9_000)
		b.give(t, 905, potionBagID, 1, "")
		b.nextGift, b.nextBag = time.Time{}, now.Add(time.Hour)
		return b, now
	}
	b, now := setup(t)
	if _, _, ok := b.welfare(shopRange*20, now); !ok || b.trip.why != whyGift {
		t.Fatal("就在威頓村裡，應該去買")
	}
	b, now = setup(t)
	b.at = point{33722, 32491 + 3*temperNear}
	if _, _, ok := b.welfare(shopRange*20, now); ok {
		t.Error("太遠了，不要特地跑回去買卷軸")
	}
	b.lose(710)
	b.nextGift = time.Time{}
	if got := b.entitled(now); !slices.Contains(got, "2") {
		t.Fatalf("少了一頂皮頭盔，要去領：%v", got)
	}
	if _, _, ok := b.welfare(shopRange*20, now); !ok {
		t.Error("還要領防具，遠一點也去")
	}
}

// 名稱與說明。
func TestIvoryNames(t *testing.T) {
	book, err := testBook()
	if err != nil {
		t.Fatal(err)
	}
	for id := range maps.Keys(ivoryScrolls) {
		if !strings.HasPrefix(book.items.Get(id).Name, "象牙塔對") {
			t.Errorf("%d 是%s", id, book.items.Get(id).Name)
		}
	}
	for id, name := range map[int32]string{ivoryClaw: "象牙塔鋼爪", ivoryCloak: "象牙塔的斗篷", ivoryGloves: "修練者皮手套"} {
		if book.items.Get(id).Name != name {
			t.Errorf("%d 不是%s", id, name)
		}
	}
}
