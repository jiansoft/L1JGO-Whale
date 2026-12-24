package system

import (
	"math"
	"testing"

	"github.com/l1jgo/server/internal/world"
)

const testKiringku = 270

// 耐久損傷與負強化都會降低近戰的命中與傷害；弓不受耐久影響。
func TestStrikeCountsWearAndNegativeEnchant(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")
	info := w.deps.Items.Get(35)
	for _, tt := range []struct {
		enchant, worn int8
		bonus, hit    int
	}{{0, 0, 0, 0}, {7, 0, 7, 3}, {7, 3, 4, 2}, {0, 4, -4, -2}, {-3, 0, -3, -1}} {
		resetPlayer(p, 1)
		p.HitMod, p.DmgMod, p.EquipBonuses = 0, 0, world.EquipStats{}
		wpn := &world.InvItem{ItemID: 35, Count: 1, Equipped: true, EnchantLvl: tt.enchant, Durability: tt.worn}
		p.Equip.Set(world.SlotWeapon, wpn)
		applyEquipStats(p, w.deps.Items, nil, nil)
		s, _ := newPlayerStrike(p, w.deps.Items, false)
		if s.WeaponBonus != info.DmgMod+tt.bonus || s.DmgMod != 0 || s.Hit != info.HitMod+tt.hit {
			t.Errorf("強化 %d、損傷 %d：武器傷害 %d、其他傷害 %d、命中 %d", tt.enchant, tt.worn, s.WeaponBonus, s.DmgMod, s.Hit)
		}
	}
}

// 單手弓也是弓：加成要算在射擊上。
func TestSingleBowBonusesGoToShooting(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")
	const singleBow = 179
	p.Equip.Set(world.SlotWeapon, &world.InvItem{ItemID: singleBow, Count: 1, Equipped: true, EnchantLvl: 6})
	hit, dmg, melee := p.BowHitMod, p.BowDmgMod, p.DmgMod
	applyEquipStats(p, w.deps.Items, nil, nil)
	if p.BowHitMod-hit < 3 || p.BowDmgMod-dmg < 6 || p.DmgMod != melee {
		t.Errorf("+6 單手弓讓射擊命中 +%d、傷害 +%d，近戰傷害 +%d", p.BowHitMod-hit, p.BowDmgMod-dmg, p.DmgMod-melee)
	}
	if s, weaponType := newPlayerStrike(p, w.deps.Items, false); !s.Fist || weaponType != "" {
		t.Error("拿弓揮打應和空手一樣")
	}
}

func TestLoadLowersHit(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")
	limit := float64(world.PlayerMaxWeight(p))
	for load, want := range map[int]int{0: 0, 75: 0, 90: 1, 118: 1, 126: 3, 158: 3, 165: 5, 198: 5, 215: 0} {
		p.Inv.Items = []*world.InvItem{{ItemID: 1, Count: 1, Weight: int32(math.Ceil(limit*float64(load)/242)) * 1000}}
		if got := loadHitPenalty(p); got != want {
			t.Errorf("負重 %d/242（實際 %d）扣 %d 命中，應為 %d", load, p.Inv.Weight242(int32(limit)), got, want)
		}
	}
	if loadHitPenalty(&world.PlayerInfo{}) != 0 {
		t.Error("沒有背包資料不扣命中")
	}
}

func TestPlayerER(t *testing.T) {
	for class, want := range map[int16]int{0: 7, 1: 15, 2: 7, 3: 6, 4: 10, 5: 8, 6: 6} {
		if got := playerER(&world.PlayerInfo{ClassType: class, Level: 60, Dex: 8}); got != want {
			t.Errorf("職業 %d 的遠距離迴避 %d，應為 %d", class, got, want)
		}
	}
	p := &world.PlayerInfo{ClassType: 1, Level: 60, Dex: 18, Dodge: 5}
	if got := playerER(p); got != 20 {
		t.Errorf("敏捷 18 應多 5，近距離迴避不算在內：%d", got)
	}
	for skillID, bonus := range map[int32]int{90: 15, 111: 12, 160: 5} {
		p.AddBuff(activeBuff(skillID, 100))
		if got := playerER(p); got != 20+bonus {
			t.Errorf("狀態 %d 讓遠距離迴避變成 %d，應為 %d", skillID, got, 20+bonus)
		}
		p.RemoveBuff(skillID)
	}
	p.AddBuff(activeBuff(skillStrikerGale, 100))
	if playerER(p) != 0 || playerER(nil) != 0 || playerER(&world.PlayerInfo{Dex: 1}) != 0 {
		t.Error("精準射擊、沒有玩家或敏捷太低時應為 0")
	}
}

// 固定點數的減傷先扣，聖結界再把剩下的減半。
func TestGuardPlayerOrder(t *testing.T) {
	for _, tt := range []struct {
		name   string
		level  int16
		armor  int
		buffs  []int32
		damage int32
		want   int32
	}{
		{"沒有減傷", 60, 0, nil, 100, 100},
		{"增幅防禦 50 級以下扣 1", 30, 0, []int32{88}, 100, 99},
		{"增幅防禦 75 級扣 6", 75, 0, []int32{88}, 100, 94},
		{"龍之護鎧與耐力各扣 2", 60, 0, []int32{181, 211}, 100, 96},
		{"聖結界減半", 60, 0, []int32{68}, 21, 10},
		{"先扣裝備 10 點再減半", 60, 10, []int32{68}, 100, 45},
		{"不會變成負的", 60, 50, []int32{68}, 20, 0},
	} {
		p := &world.PlayerInfo{Level: tt.level}
		p.EquipBonuses.DmgReduction = tt.armor
		for _, id := range tt.buffs {
			p.AddBuff(activeBuff(id, 100))
		}
		if got := guardPlayer(p, tt.damage); got != tt.want {
			t.Errorf("%s：%d，應為 %d", tt.name, got, tt.want)
		}
	}
}

func TestMeleeBuffDamage(t *testing.T) {
	for _, tt := range []struct {
		name       string
		buffs      []int32
		weaponType string
		damage     int32
		boosted    int32
	}{
		{"燃燒鬥志", []int32{102}, "sword", 40, 60},
		{"屬性之火", []int32{171}, "sword", 40, 60},
		{"兩個一起也只算一次", []int32{102, 171}, "sword", 40, 60},
		{"火焰武器的 4 點不加倍", []int32{102, 148}, "sword", 44, 64},
		{"烈炎氣息與狂暴術的 10 點不加倍", []int32{171, 155, 55}, "sword", 50, 70},
		{"烈炎武器的 6 點不加倍", []int32{171, 163}, "sword", 46, 66},
		{"沒有狀態", nil, "sword", 40, 40},
		{"空手", []int32{102}, "", 2, 2},
	} {
		p := &world.PlayerInfo{}
		for _, id := range tt.buffs {
			p.AddBuff(activeBuff(id, 100))
		}
		const n = 20000
		boosted := 0
		for range n {
			switch got := meleeBuffDamage(p, tt.damage, tt.weaponType, 7); {
			case got == tt.boosted && tt.boosted != tt.damage:
				boosted++
			case got != tt.damage:
				t.Fatalf("%s：傷害 %d", tt.name, got)
			}
		}
		if rate := boosted * 100 / n; tt.boosted != tt.damage && (rate < 31 || rate > 35) {
			t.Errorf("%s：機率 %d%%，應約 33%%", tt.name, rate)
		}
	}

	p := &world.PlayerInfo{WeaknessTargetID: 7, WeaknessLevel: 2}
	if meleeBuffDamage(p, 10, chainSwordType, 7) != 16 || meleeBuffDamage(p, 10, chainSwordType, 8) != 10 || meleeBuffDamage(p, 10, "sword", 7) != 10 {
		t.Error("弱點曝光只讓鎖鏈劍打同一個目標時每階多 3 點")
	}
}

// 奇古獸必中，傷害只看智力與強化，力量與其他近戰加成都不算。
func TestKiringkuIgnoresStrength(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")
	mob := w.npc(t, 45005, p.X+1, p.Y)
	mob.AC, mob.MR = -100, 0
	resetPlayer(p, 6)
	p.Str, p.Intel, p.SP, p.DmgMod = 60, 12, 0, 500
	p.Equip.Set(world.SlotWeapon, &world.InvItem{ItemID: testKiringku, Count: 1, Equipped: true, EnchantLvl: 5})
	low, high := int32(math.MaxInt32), int32(0)
	for range 2000 {
		s, weaponType := meleeOnNpc(p, mob, w.deps.Items)
		damage, _ := swing(p, s, weaponType, mob.ID, mob.CurrentMR(), nil)
		low, high = min(low, damage), max(high, damage)
	}
	if low < 24 || high > 35 || high-low < 6 { // (2～10 + 16) × 1.09 + 5
		t.Errorf("奇古獸傷害 %d～%d", low, high)
	}
}

// 怪物打玩家：防禦越低打中越少、傷害也越低；迴避、遠距離迴避與保護狀態都有效。
func TestMonsterStrikesPlayer(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")
	mob := &world.NpcInfo{Level: 40, STR: 20, X: p.X + 5, Y: p.Y, MapID: p.MapID}
	resetPlayer(p, 1)
	p.AC, p.Dex = 10, 8
	attack := func() (hits, average float64) {
		const n = 8000
		for range n {
			if d := monsterStrike(mob).strikePlayer(mob, p, 0); d > 0 {
				hits++
				average += float64(d)
			}
		}
		return hits * 100 / n, average / n
	}
	check := func(name string, got, want, tolerance float64) {
		t.Helper()
		if math.Abs(got-want) > tolerance {
			t.Errorf("%s：%.1f，應約 %.1f", name, got, want)
		}
	}

	hits, damage := attack()
	check("防禦 10 的命中率", hits, 95, 2)
	check("防禦 10 的平均傷害", damage, 0.95*(19.5+11), 1.5)
	p.AC = -60 // 騎士的防禦最多扣 35 點
	hits, damage = attack()
	if hits > 80 || damage > 15 {
		t.Errorf("防禦 -60 還有 %.1f%% 打中、平均 %.1f", hits, damage)
	}

	p.AC, p.Dodge = 10, 5
	hits, _ = attack()
	check("迴避 5 的命中率", hits, 70, 2)
	p.Dodge, mob.Ranged = 0, rangedCompanionReach
	p.Level, p.ClassType, p.Dex = 40, 3, 100 // 遠距離迴避 4+46
	hits, _ = attack()
	check("遠距離迴避 50% 的命中率", hits, 47.5, 2.5)
	mob.X = p.X + 1
	hits, _ = attack()
	check("貼身時不看遠距離迴避", hits, 95, 2)

	p.AbsoluteBarrier = true
	if hits, _ = attack(); hits != 0 {
		t.Error("絕對屏障下不應受傷")
	}
}

// 近距離迴避的圖示分提高與降低兩種。
func TestDodgeIcons(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")
	for dodge, want := range map[int16][2]byte{5: {5, 0}, -5: {0, 5}, 0: {0, 0}} {
		w.drain()
		p.Dodge = dodge
		sendDodge(p)
		got := map[byte]byte{}
		for _, pkt := range drainSkillTestPackets(p.Session) {
			got[pkt[1]] = pkt[2]
		}
		if len(got) != 2 || got[0x58] != want[0] || got[0x65] != want[1] {
			t.Errorf("迴避 %d 的圖示 %v", dodge, got)
		}
	}
	sendDodge(&world.PlayerInfo{Dodge: 5}) // 沒有連線不送
}
