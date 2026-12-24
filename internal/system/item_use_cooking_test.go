package system

import (
	"testing"

	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/world"
)

// dishSheet 是料理會改變的數值。
type dishSheet struct {
	hp, mp                               int32
	hit, dmg, bowHit, bowDmg, ac, mr, sp int16
	hpr, mpr, fire, water, wind, earth   int16
}

func dishSheetOf(p *world.PlayerInfo) dishSheet {
	return dishSheet{p.MaxHP, p.MaxMP, p.HitMod, p.DmgMod, p.BowHitMod, p.BowDmgMod, p.AC, p.MR, p.SP,
		p.HPR, p.MPR, p.FireRes, p.WaterRes, p.WindRes, p.EarthRes}
}

func (a dishSheet) minus(b dishSheet) dishSheet {
	return dishSheet{a.hp - b.hp, a.mp - b.mp, a.hit - b.hit, a.dmg - b.dmg, a.bowHit - b.bowHit, a.bowDmg - b.bowDmg, a.ac - b.ac, a.mr - b.mr, a.sp - b.sp,
		a.hpr - b.hpr, a.mpr - b.mpr, a.fire - b.fire, a.water - b.water, a.wind - b.wind, a.earth - b.earth}
}

// 48 種料理與象牙塔妙藥，每一種吃下去的效果都對照 l1j-tw。
func TestDishEffects(t *testing.T) {
	d := newDuel(t)
	p := d.target
	items := &ItemUseSystem{deps: d.deps}
	eat := func(itemID int32) bool {
		d.drain()
		return items.UseConsumable(p.Session, p, give(t, d.deps, p, itemID, 1), d.deps.Items.Get(itemID))
	}
	type dish struct {
		normal, special int32
		want            dishSheet
		exp             float64
	}
	dishes := []dish{
		{41277, 41285, dishSheet{fire: 10, water: 10, wind: 10, earth: 10}, 1},
		{41278, 41286, dishSheet{hp: 30}, 1},
		{41279, 41287, dishSheet{mpr: 3}, 1},
		{41280, 41288, dishSheet{ac: -1}, 1},
		{41281, 41289, dishSheet{mp: 20}, 1},
		{41282, 41290, dishSheet{hpr: 3}, 1},
		{41283, 41291, dishSheet{mr: 5}, 1},
		{41284, 41292, dishSheet{}, 1.01},
		{49049, 49057, dishSheet{hit: 1, dmg: 1}, 1},
		{49050, 49058, dishSheet{hp: 30, mp: 30}, 1},
		{49051, 49059, dishSheet{ac: -2}, 1},
		{49052, 49060, dishSheet{bowHit: 1, bowDmg: 1}, 1},
		{49053, 49061, dishSheet{hpr: 2, mpr: 2}, 1},
		{49054, 49062, dishSheet{mr: 10}, 1},
		{49055, 49063, dishSheet{sp: 1}, 1},
		{49056, 49064, dishSheet{}, 1.02},
		{49244, 49252, dishSheet{bowHit: 1, bowDmg: 1}, 1},
		{49245, 49253, dishSheet{hp: 50, mp: 50}, 1},
		{49246, 49254, dishSheet{hit: 2, dmg: 1}, 1},
		{49247, 49255, dishSheet{ac: -3}, 1},
		{49248, 49256, dishSheet{mr: 15, fire: 10, water: 10, wind: 10, earth: 10}, 1},
		{49249, 49257, dishSheet{sp: 2, mpr: 2}, 1},
		{49250, 49258, dishSheet{hp: 30, hpr: 2}, 1},
		{49251, 49259, dishSheet{}, 1.03},
		{itemWonderDrug, 0, dishSheet{hpr: 10, mpr: 2}, 1},
	}
	for _, tt := range dishes {
		for i, itemID := range []int32{tt.normal, tt.special} {
			if itemID == 0 {
				continue
			}
			resetPlayer(p, 1)
			p.Food = soupMinFood
			before, reduction := dishSheetOf(p), dishReduction(p)
			if !eat(itemID) {
				t.Errorf("%d 不能吃", itemID)
				continue
			}
			if got := dishSheetOf(p).minus(before); got != tt.want {
				t.Errorf("%d 的效果 %+v，應為 %+v", itemID, got, tt.want)
			}
			if got := dishExpRate(p); got != tt.exp {
				t.Errorf("%d 的經驗倍率 %v，應為 %v", itemID, got, tt.exp)
			}
			if got := dishReduction(p) - reduction; got != int32(i*specialDishReduction) {
				t.Errorf("%d 少受 %d 點傷害", itemID, got)
			}
			d.deps.Skill.CancelAllBuffs(p)
			if left := len(p.ActiveBuffs); (left == 1) != (itemID == itemWonderDrug) {
				t.Errorf("%d：相消後還有 %d 個狀態", itemID, left)
			}
		}
	}
}

// 主餐、湯與妙藥各一格；同一格換新的，登入後恢復的狀態也算。湯要吃飽才能喝。
func TestDishSlots(t *testing.T) {
	d := newDuel(t)
	p := d.target
	resetPlayer(p, 1)
	items := &ItemUseSystem{deps: d.deps}
	eat := func(itemID int32) bool {
		d.drain()
		return items.UseConsumable(p.Session, p, give(t, d.deps, p, itemID, 1), d.deps.Items.Get(itemID))
	}
	const steak, crab, eggSoup, mushroomSoup int32 = 41286, 49252, 49259, 41284
	p.Food = 100
	if eat(eggSoup) || total(p, eggSoup) != 1 {
		t.Error("沒有吃飽不能喝湯，也不能消耗")
	}
	p.Food = soupMinFood
	hp := p.MaxHP
	for _, itemID := range []int32{steak, eggSoup, itemWonderDrug} {
		eat(itemID)
	}
	if len(p.ActiveBuffs) != 3 || dishReduction(p) != 2*specialDishReduction {
		t.Errorf("三格應同時有效：%d 個狀態，少受 %d", len(p.ActiveBuffs), dishReduction(p))
	}
	eat(crab)
	eat(mushroomSoup)
	if len(p.ActiveBuffs) != 3 || p.MaxHP != hp || p.BowDmgMod != 1 || dishReduction(p) != specialDishReduction || dishExpRate(p) != 1.01 {
		t.Errorf("新的料理應取代同一格的：%d 個狀態，血量 %d→%d，少受 %d，經驗 %v", len(p.ActiveBuffs), hp, p.MaxHP, dishReduction(p), dishExpRate(p))
	}
	if got := applyReductionArmorDamage(p, 100); got != 95 {
		t.Errorf("扣掉料理的減傷後 %d", got)
	}
	d.deps.Skill.ClearAllBuffsOnDeath(p)
	if len(p.ActiveBuffs) != 0 || p.BowDmgMod != 0 {
		t.Error("死亡後料理應失效")
	}
}

// 圖示：普通與特別的共用，收掉時送 0 秒；不是料理的狀態不送。
func TestDishIcons(t *testing.T) {
	d := newDuel(t)
	d.drain()
	for _, tt := range []struct {
		skillID int32
		icon    byte
	}{{3000, 0}, {3015, 7}, {3017, 17}, {3029, 21}, {3033, 38}, {3047, 44}, {3049, 158}, {handler.SkillWonderDrug, 54}} {
		if !handler.SendCookingIcon(d.caster.Session, d.caster, tt.skillID, 900) {
			t.Fatalf("狀態 %d 沒有圖示", tt.skillID)
		}
		pkt := drainSkillTestPackets(d.caster.Session)
		if len(pkt) != 1 || pkt[0][11] != tt.icon || pkt[0][13] != 0x84 || pkt[0][14] != 3 {
			t.Errorf("狀態 %d 的圖示封包 %x，應為圖示 %d", tt.skillID, pkt, tt.icon)
		}
	}
	for _, id := range []int32{2999, 3051, 3053, 159} {
		if handler.SendCookingIcon(d.caster.Session, d.caster, id, 900) || slotOf(id) != notDish {
			t.Errorf("狀態 %d 不是料理", id)
		}
	}
}
