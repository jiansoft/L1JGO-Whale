package system

import (
	"testing"

	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/world"
)

func equipForTest(w *fullWorld, p *world.PlayerInfo, slot world.EquipSlot, itemID int32) {
	p.Equip.Set(slot, &world.InvItem{ItemID: itemID, Count: 1, Equipped: true})
	applyEquipStats(p, w.deps.Items, w.deps.ArmorSets, w.deps.ItemPowers)
}

// 正式資料的裝備屬性（l1j-tw armor.sql／weapon.sql）要讀得到，穿脫後能完整還原。
func TestEquipmentAttributesFromData(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")
	applyEquipStats(p, w.deps.Items, w.deps.ArmorSets, w.deps.ItemPowers)
	for _, tt := range []struct {
		name   string
		slot   world.EquipSlot
		itemID int32
		value  func() int
		want   int
	}{
		{"歐吉皮帶負重", world.SlotBelt, 20317, func() int { return int(p.EquipWeightPct) }, 40},
		{"火龍鱗盔甲火抗", world.SlotArmor, 20159, func() int { return int(p.FireRes) }, 20},
		{"水屬性斗篷水抗", world.SlotCloak, 20059, func() int { return int(p.WaterRes) }, 10},
		{"混沌頭盔昏迷耐性", world.SlotHelm, 20048, func() int { return int(p.RegistStun) }, 9},
		{"梅杜莎盾牌石化耐性", world.SlotShield, 20227, func() int { return int(p.RegistStone) }, 30},
	} {
		before := tt.value()
		equipForTest(w, p, tt.slot, tt.itemID)
		if got := tt.value() - before; got != tt.want {
			t.Errorf("%s 增加 %d，應為 %d", tt.name, got, tt.want)
		}
		p.Equip.Set(tt.slot, nil)
		applyEquipStats(p, w.deps.Items, w.deps.ArmorSets, w.deps.ItemPowers)
		if got := tt.value(); got != before {
			t.Errorf("%s 脫下後剩 %d，應為 %d", tt.name, got, before)
		}
	}

	items := w.deps.Items
	if !items.Get(63).HasteItem || !items.Get(85).HasteItem || !items.Get(12).CanBeDamaged {
		t.Error("惡魔之劍、惡魔雙刀應有加速效果，風刃短劍應會損壞")
	}
	p.Equip.Set(world.SlotWeapon, nil)
	if got := weaponMagicDmgMod(p, items); got != 0 {
		t.Errorf("空手的魔法加成 %d", got)
	}
	for itemID, want := range map[int32]int{128: 1, 129: 3, 4: 0, 1 << 30: 0} {
		p.Equip.Set(world.SlotWeapon, &world.InvItem{ItemID: itemID})
		if got := weaponMagicDmgMod(p, items); got != want {
			t.Errorf("武器 %d 的魔法加成 %d，應為 %d", itemID, got, want)
		}
	}
}

// 負重皮帶只放大基礎負重，不放大負重強化術的固定加成（Java: L1PcInstance.getMaxWeight）。
func TestWeightReductionRaisesMaxWeight(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")
	if got, want := world.PlayerMaxWeight(p), world.MaxWeight(p.Str, p.Con); got != want {
		t.Fatalf("沒有加成時負重 %d，應為 %d", got, want)
	}
	equipForTest(w, p, world.SlotBelt, 20317)
	base := world.MaxWeight(p.Str, p.Con) // 皮帶本身也可能加力量或體質
	p.AddBuff(&world.ActiveBuff{SkillID: 14, TicksLeft: 100})
	if got, want := world.PlayerMaxWeight(p), base*140/100+180; got != want {
		t.Fatalf("歐吉皮帶加負重強化 %d，應為 %d", got, want)
	}
}

func TestPlayerStatusChanceUsesResistance(t *testing.T) {
	resists := world.PlayerInfo{RegistSustain: 1, RegistStone: 2, RegistSleep: 3, RegistFreeze: 4, RegistBlind: 5, RegistStun: 6}
	for skillID, want := range map[int32]int{157: 1, 33: 2, 66: 3, 212: 3, 50: 4, 80: 4, 194: 4, 20: 5, 40: 5, 103: 5, 11: 0, 87: 12} {
		if got := statusResist(&resists, skillID); got != want {
			t.Errorf("技能 %d 的耐性 %d，應為 %d", skillID, got, want)
		}
	}
	// 大地屏障只看等級差：33 + 等級差 × 3
	bind := &data.SkillInfo{SkillID: npcEarthBindSkillID, ProbabilityValue: 33, ProbabilityDice: 30}
	stun := &data.SkillInfo{SkillID: skillShockStun, ProbabilityValue: 50}
	for _, tt := range []struct {
		name             string
		skill            *data.SkillInfo
		casterLv, target int16
		resist           int16
		want             int
	}{
		{"同等級", bind, 50, 50, 0, 33},
		{"扣掉耐性", bind, 50, 50, 25, 8},
		{"上限 90", bind, 99, 1, 0, 90},
		{"上限在扣耐性之後", bind, 99, 1, 30, 90},
		{"衝擊之暈同等級", stun, 50, 50, 0, 50},
		{"衝擊之暈高 5 級", stun, 55, 50, 0, 60},
		{"衝擊之暈低 10 級", stun, 40, 50, 0, 30},
		{"昏迷耐性加倍扣", stun, 50, 50, 10, 30},
	} {
		caster := &world.PlayerInfo{Level: tt.casterLv, Intel: 10}
		target := &world.PlayerInfo{Level: tt.target, RegistSustain: tt.resist, RegistStun: tt.resist}
		if got := playerStatusChance(caster, target, tt.skill); got != tt.want {
			t.Errorf("%s：成功率 %d，應為 %d", tt.name, got, tt.want)
		}
	}
}

// 怪物的狀態技能與屬性魔法都要考慮玩家的抗性。
func TestMonsterSkillsRespectResistance(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")
	w.inField(t, p)
	mob := newRuntimeNpcFromTemplate(w.deps.Npcs.Get(45008), p.X, p.Y+1, p.MapID, 0, 0, 0, w.deps.SprTable)
	w.deps.World.AddNpc(mob)
	cast := func(skillID int) {
		mob.MP, mob.MaxMP = 1000, 1000
		w.npcAI.executeNpcSkill(mob, p, skillID, 0, 0, 0)
		w.drain()
	}

	for _, resist := range []int16{0, 100} {
		p.Sleeped, p.RegistSleep = false, resist
		if cast(66); p.Sleeped != (resist == 0) {
			t.Errorf("睡眠耐性 %d 時被沉睡=%v", resist, p.Sleeped)
		}
	}
	p.Sleeped = false
	p.RemoveBuff(66)

	// 找一個怪物也能用的火系單體傷害技能
	var fire *data.SkillInfo
	for id := range int32(100) {
		if s := w.deps.Skills.Get(id); s != nil && s.Attr == attrFire && s.DamageValue > 0 && s.Area == 0 && s.Target == "attack" {
			fire = s
			break
		}
	}
	if fire == nil {
		t.Fatal("找不到火系技能")
	}
	lost := func(fireRes int16) (sum int32) {
		p.FireRes = fireRes
		for range 200 {
			p.HP, p.MaxHP = 30000, 30000
			cast(int(fire.SkillID))
			sum += 30000 - p.HP
		}
		return sum
	}
	normal, half, weak := lost(0), lost(50), lost(-50)
	if normal == 0 || half >= normal*3/4 || half <= normal/4 || weak <= normal*5/4 {
		t.Errorf("%s 的總傷害：火抗 0=%d、50=%d、-50=%d", fire.Name, normal, half, weak)
	}
}
