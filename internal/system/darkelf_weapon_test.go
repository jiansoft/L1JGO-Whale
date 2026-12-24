package system

import (
	"testing"

	"github.com/l1jgo/server/internal/combat"
	"github.com/l1jgo/server/internal/net/packet"
	"github.com/l1jgo/server/internal/world"
)

// 正式資料：雙刀 23 把 25%、鋼爪 21 把 33%，其他武器沒有特殊機率（l1j-tw weapon.sql）。
func TestDarkElfWeaponData(t *testing.T) {
	w := newFullWorld(t)
	type key struct {
		kind   string
		chance int
	}
	got := map[key]int{}
	for id := range int32(400_000) {
		if info := w.deps.Items.Get(id); info != nil && info.DoubleDmgChance != 0 {
			got[key{info.Type, info.DoubleDmgChance}]++
		}
	}
	if len(got) != 2 || got[key{"edoryu", 25}] != 23 || got[key{"claw", 33}] != 21 {
		t.Fatalf("特殊機率 %v", got)
	}
}

func TestApplyDarkElfWeaponChance(t *testing.T) {
	const edoryu, claw, sword = 73, 152, 4
	for _, tt := range []struct {
		name          string
		class         int16
		item          world.InvItem
		maxHit, twice int
		weaponMod     int
	}{
		{name: "雙刀含強化與魔法附加", class: 4, item: world.InvItem{ItemID: edoryu, EnchantLvl: 7, DmgByMagic: 5, DmgMagicExpiry: 10}, twice: 25, weaponMod: 12},
		{name: "魔法附加已過期、強化為負", class: 4, item: world.InvItem{ItemID: edoryu, EnchantLvl: -2, DmgByMagic: 5}, twice: 25, weaponMod: -2},
		{name: "黑妖鋼爪", class: 4, item: world.InvItem{ItemID: claw, EnchantLvl: 7}, maxHit: 33, weaponMod: 7},
		{name: "其他職業拿鋼爪", class: 1, item: world.InvItem{ItemID: claw}},
		{name: "一般武器", class: 4, item: world.InvItem{ItemID: sword}},
		{name: "沒有資料的武器", class: 4, item: world.InvItem{ItemID: 1 << 30}},
		{name: "空手", class: 4},
	} {
		t.Run(tt.name, func(t *testing.T) {
			w := newFullWorld(t)
			p := w.player(t, 1, "甲")
			p.ClassType = tt.class
			if tt.item.ItemID != 0 {
				p.Equip.Set(world.SlotWeapon, &tt.item)
			}
			ctx, _ := newPlayerStrike(p, w.deps.Items, false)
			if ctx.MaxHitChance != tt.maxHit || ctx.DoubleHitChance != tt.twice || ctx.WeaponBonus != tt.weaponMod {
				t.Fatalf("得到 %+v", ctx)
			}
		})
	}
}

// 打怪、打玩家、打木人都要能觸發，且攻擊封包帶特效；落空時不可有特效。
func TestDarkElfWeaponEffectsReachClient(t *testing.T) {
	for name, tt := range map[string]struct {
		itemID int32
		effect byte
	}{"雙刀": {73, combat.EffectDoubleHit}, "鋼爪": {152, combat.EffectClaw}} {
		for _, target := range []string{"怪物", "木人", "玩家"} {
			t.Run(name+"打"+target, func(t *testing.T) {
				w := newFullWorld(t)
				p, enemy := w.player(t, 1, "甲"), w.player(t, 2, "乙")
				resetPlayer(p, 4)
				w.inField(t, p) // 出生點在安全區，不能打玩家
				w.deps.World.UpdatePosition(enemy.SessionID, p.X+1, p.Y, p.MapID, 0)
				p.Equip.Set(world.SlotWeapon, &world.InvItem{ItemID: tt.itemID, Count: 1, Equipped: true})
				npc := &world.NpcInfo{
					ID: world.NextNpcID(), NpcID: 45008, Impl: "L1Monster", Size: "small", Level: 1, AC: 10,
					HP: 1 << 30, MaxHP: 1 << 30, X: p.X, Y: p.Y + 1, MapID: p.MapID,
				}
				if target == "木人" {
					npc.Impl = "L1Scarecrow"
				}
				w.deps.World.AddNpc(npc)
				seen := map[byte]int{}
				for range 200 {
					w.drain()
					enemy.HP, enemy.MaxHP = 30000, 30000
					if target == "玩家" {
						NewPvPSystem(w.deps).HandlePvPAttack(p, enemy)
					} else {
						w.combat.processMeleeAttack(p.SessionID, npc.ID)
					}
					for _, pkt := range drainSkillTestPackets(p.Session) {
						if pkt[0] != packet.S_OPCODE_ATTACK {
							continue
						}
						effect, damage := pkt[17], int(pkt[10])|int(pkt[11])<<8
						seen[effect]++
						if damage == 0 && effect != 0 {
							t.Fatal("沒有造成傷害時不可有特效")
						}
					}
				}
				if len(seen) != 2 || seen[tt.effect] == 0 || seen[0] == 0 {
					t.Fatalf("特效分布 %v，應只有 0 與 %d", seen, tt.effect)
				}
			})
		}
	}
}

// 目標中了破壞盔甲時，近戰武器（含鋼爪）的傷害是 1.58 倍；鐵手甲是遠程武器，不加成。
func TestArmorBreakBoostsClawButNotGauntlet(t *testing.T) {
	const armorBreak = 112
	for name, tt := range map[string]struct {
		itemID  int32
		boosted bool
	}{"鋼爪": {152, true}, "雙刀": {73, true}, "鐵手甲": {193, false}} {
		t.Run(name, func(t *testing.T) {
			w := newFullWorld(t)
			p, enemy := w.player(t, 1, "甲"), w.player(t, 2, "乙")
			resetPlayer(p, 4)
			w.inField(t, p)
			w.deps.World.UpdatePosition(enemy.SessionID, p.X+1, p.Y, p.MapID, 0)
			p.Equip.Set(world.SlotWeapon, &world.InvItem{ItemID: tt.itemID, Count: 1, Equipped: true})
			p.DmgMod, p.HitMod, p.BowDmgMod, p.BowHitMod = 1000, 500, 1000, 500 // 固定加成遠大於武器骰子，才能從傷害看出倍率
			npc := &world.NpcInfo{
				ID: world.NextNpcID(), NpcID: 45008, Impl: "L1Monster", Size: "small", Level: 1, AC: 10,
				HP: 1 << 30, MaxHP: 1 << 30, X: p.X, Y: p.Y + 1, MapID: p.MapID,
			}
			w.deps.World.AddNpc(npc)
			npc.AddDebuff(armorBreak, 1000)
			enemy.AddBuff(&world.ActiveBuff{SkillID: armorBreak, TicksLeft: 1000})
			// 最大的一次傷害：沒有倍率時不超過 1000 加上武器與能力加成
			check := func(target string, hp *int32, attack func()) {
				t.Helper()
				best := int32(0)
				for range 60 {
					*hp = 30000
					attack()
					best = max(best, 30000-*hp)
					w.drain()
				}
				if best < 900 || (best > 1400) != tt.boosted {
					t.Errorf("打%s最大傷害 %d，倍率應生效=%v", target, best, tt.boosted)
				}
			}
			if tt.itemID == 193 { // 鐵手甲丟飛刀
				give(t, w.deps, p, 40738, 1000)
				check("怪物", &npc.HP, func() { w.combat.processRangedAttackForPlayer(p, npc.ID) })
				check("玩家", &enemy.HP, func() { NewPvPSystem(w.deps).HandlePvPFarAttack(p, enemy) })
				return
			}
			check("怪物", &npc.HP, func() { w.combat.processMeleeAttack(p.SessionID, npc.ID) })
			check("玩家", &enemy.HP, func() { NewPvPSystem(w.deps).HandlePvPAttack(p, enemy) })
		})
	}
}
