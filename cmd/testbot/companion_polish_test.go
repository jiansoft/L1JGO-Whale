package main

import (
	"testing"
	"time"

	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/net/packet"
	"github.com/l1jgo/server/internal/world"
)

// goodWeapon 是這個人買得到最強的武器，不會很快就想換掉。
func goodWeapon(t *testing.T, b *companion) int32 {
	t.Helper()
	best, most := int32(0), 0.0
	for _, w := range b.crew.book.wares {
		if slotOf(w.info) != world.SlotWeapon || w.info.Category != data.CategoryWeapon || !usable(w.info, b.class, b.level+polishAhead) || w.info.SafeEnchant <= 0 {
			continue
		}
		if f := b.force(w.info, 0); f > most {
			best, most = w.info.ItemID, f
		}
	}
	if best == 0 {
		t.Fatal("沒有買得到的武器")
	}
	return best
}

// 卷軸很貴，只強化不會很快換掉的好裝備；普通的裝備不強化，卷軸拿去換錢。
func TestPolishesOnlyGoodGear(t *testing.T) {
	const plainSword = 31 // 長劍：店裡有強得多的。傷害是擲骰估的，差太少的話偶爾會估成沒有更好的
	b := growingCompanion(t, classKnight, 30)
	b.charName, b.mode, b.crew.cfg.goal, b.str, b.maxHP, b.hp = "乙", modeFree, 45, 18, 500, 500 // 乙不偏好武士刀
	now := time.Now()
	good := goodWeapon(t, b)
	for name, c := range map[string]struct {
		weapon  int32
		level   byte
		enchant int
		want    bool
	}{
		"買得到更好的": {plainSword, 30, 0, false},
		"最好的":    {good, 30, 0, true},
		"等級還低":   {good, 15, 0, false},
		"到安全值了":  {good, 30, b.crew.book.items.Get(good).SafeEnchant, false},
	} {
		b.level, b.bag, b.nextEnchant, b.gains = c.level, nil, time.Time{}, nil
		b.give(t, 900, c.weapon, 1, " ($9)")
		b.bag[0].enchant = c.enchant
		b.give(t, 901, weaponScrollID, 1, "")
		scroll := b.bag[1]
		pkt := b.enchant(now)
		if (pkt != nil) != c.want {
			t.Errorf("%s：強化了 %v", name, pkt != nil)
		}
		if b.useless(scroll) == c.want {
			t.Errorf("%s：窮的時候要不要賣掉卷軸 %v", name, !c.want)
		}
		if pkt == nil {
			continue
		}
		if r := packet.NewReader(pkt.RawBytes()); r.ReadD() != 901 || r.ReadD() != 900 {
			t.Errorf("%s：卷軸或目標不對", name)
		}
	}
}

// 妖精的箭射完時暫時拿斧頭，不要把卷軸用在上面；沒有弓的才是真的拿斧頭。
func TestDoesNotPolishMakeshiftWeapon(t *testing.T) {
	const battleAxe, longBow = 143, 169
	b := growingCompanion(t, classElf, 60)
	b.mode, b.crew.cfg.goal, b.str, b.maxHP, b.hp = modeFree, 65, 18, 1000, 1000
	now := time.Now()
	b.give(t, 900, battleAxe, 1, " ($9)")
	b.give(t, 901, weaponScrollID, 1, "")
	if b.enchant(now) == nil {
		t.Fatal("沒有弓的妖精會一直拿著斧頭，應該強化")
	}
	b.give(t, 902, longBow, 1, "")
	b.nextEnchant, b.gains = time.Time{}, nil
	if b.enchant(now) != nil {
		t.Error("有弓只是沒有箭，斧頭是暫時拿的，不該強化")
	}
}

// 更好的弓只有去不了的店在賣時，手上的照樣強化；去得了的店有賣就等著換，去過買不到的也不等。
func TestPolishesWhenBetterIsOutOfReach(t *testing.T) {
	const hunterBow, lastabadBow = 169, 176
	b := growingCompanion(t, classElf, 49)
	b.mode, b.crew.cfg.goal, b.str, b.dex, b.maxHP, b.hp = modeFree, 60, 12, 18, 600, 600
	now := time.Now()
	b.give(t, 900, hunterBow, 1, " ($9)")
	b.give(t, 902, arrowID, 500, " (500)")
	b.give(t, 901, weaponScrollID, 1, "")
	sells := func(item int32) []ware { return []ware{{info: b.crew.book.items.Get(item), price: 5000}} }
	enchants := func() bool {
		b.nextEnchant, b.gains = time.Time{}, nil
		return b.enchant(now) != nil
	}
	b.offered = sells(lastabadBow)
	if enchants() {
		t.Error("去得了的店有賣更好的弓，先不要強化")
	}
	b.shunned = map[int32]time.Time{lastabadBow: time.Now().Add(time.Hour)}
	if !enchants() {
		t.Error("去過買不到，先強化手上的")
	}
	b.shunned, b.offered = nil, sells(healPotionID)
	if !enchants() {
		t.Error("去得了的店都沒有更好的弓，手上的就是最好的")
	}
}

// 跟著主人的，主人給什麼卷軸就用什麼。
func TestFollowerUsesGivenScroll(t *testing.T) {
	b := growingCompanion(t, classKnight, 10)
	b.mode = modeFollow
	b.give(t, 900, 148, 1, " ($9)")
	b.give(t, 901, weaponScrollID, 1, "")
	if b.growing() || b.enchant(time.Now()) == nil {
		t.Error("主人給的卷軸應該用掉")
	}
}

// 裝備都買到最好的以後，存錢買卷軸；還有更值得買的時先買那個。
func TestSavesForScrollLast(t *testing.T) {
	b := growingCompanion(t, classKnight, 30)
	b.onTerrain(t)
	b.charName = "乙" // 不偏好武士刀
	b.mode, b.mapID, b.at, b.crew.cfg.goal, b.str, b.maxHP, b.hp = modeFree, 4, rally.at, 45, 18, 500, 500
	now := time.Now()
	scroll := ware{info: b.crew.book.items.Get(weaponScrollID), price: 75000}
	axe := ware{info: b.crew.book.items.Get(148), price: 14300}
	b.nextOffers, b.offered = now.Add(time.Hour), []ware{scroll, axe}
	b.give(t, 902, adenaID, 200_000, "")
	b.aspire(now)
	if b.desire.item != 148 {
		t.Fatalf("空手時先買武器，卻想要 %d", b.desire.item)
	}
	b.give(t, 900, goodWeapon(t, b), 1, " ($9)")
	b.aspire(now)
	if b.desire.item != weaponScrollID {
		t.Fatalf("武器已經是最好的，應該買卷軸，卻想要 %d", b.desire.item)
	}
	shop := &data.Shop{SellingItems: []*data.ShopItem{{ItemID: weaponScrollID, SellingPrice: 75000}}}
	if b.deal(shop, 1) == nil {
		t.Fatal("錢夠了，應該買卷軸")
	}
	b.give(t, 901, weaponScrollID, 1, "")
	if b.deal(shop, 1) != nil {
		t.Error("已經有一張了，用掉再買")
	}
	b.bag = b.bag[:len(b.bag)-1]
	b.holds(t, 50_000)
	if b.deal(shop, 1) != nil {
		t.Error("錢不夠，不能買")
	}
}

// 超過安定值失敗會整件消失：背包裡有差不多好的備品才衝，最多多衝三級。錢再多也不算。
func TestGamblesOnlyWhenBacked(t *testing.T) {
	b := growingCompanion(t, classKnight, 30)
	b.charName, b.mode, b.crew.cfg.goal, b.str, b.maxHP, b.hp = "乙", modeFree, 45, 18, 500, 500
	good := goodWeapon(t, b)
	safe := b.crew.book.items.Get(good).SafeEnchant
	for name, c := range map[string]struct {
		enchant int
		gold    int32
		spare   bool
		plus    int // 備品強化到幾
		gift    bool
		want    bool
	}{
		"沒有本錢":      {enchant: safe},
		"有備品":       {enchant: safe, spare: true, plus: safe, want: true},
		"備品沒強化過":    {enchant: safe, spare: true},
		"錢夠再買":      {enchant: safe, gold: 50_000_000},
		"最後一級":      {enchant: safe + gambleSteps - 1, spare: true, plus: safe + gambleSteps - 1, want: true},
		"到上限了":      {enchant: safe + gambleSteps, gold: 50_000_000, spare: true, plus: safe + gambleSteps},
		"主人給的不賭":    {enchant: safe, gold: 50_000_000, spare: true, plus: safe, gift: true},
		"安定值以內不用本錢": {enchant: safe - 1, want: true},
	} {
		b.bag, b.gains = nil, nil
		b.give(t, 900, good, 1, " ($9)")
		b.bag[0].enchant, b.bag[0].gift = c.enchant, c.gift
		if c.spare {
			b.give(t, 902, good, 1, "")
			b.bag[1].enchant = c.plus
			if kept := !b.sheds(b.bag[1]); kept != (c.want && c.enchant >= safe) && !c.gift {
				t.Errorf("%s：備品留著是 %v", name, kept)
			}
		}
		if c.gold > 0 {
			b.give(t, 903, adenaID, c.gold, "")
		}
		if target, ok := b.enchantTarget(weaponScrollID); ok != c.want || ok && target.id != 900 {
			t.Errorf("%s：要強化 %v（目標 %d）", name, ok, target.id)
		}
	}
}

// 修練者系列名稱沒有「象牙塔」，一般卷軸一樣沒有效果，不能一直拿去試。
func TestNoPlainScrollOnNoviceGear(t *testing.T) {
	const gloves = 20173
	b := growingCompanion(t, classKnight, 30)
	b.give(t, 1, gloves, 1, " ($117)")
	if _, ok := b.enchantTarget(armorScrollID); ok {
		t.Error("修練者皮手套不能用一般卷軸強化")
	}
}
