package system

// 每一種武器對各類目標出手：血量不可越界、箭矢只會減少。

import (
	"slices"
	"testing"

	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/world"
)

// weaponSamples 每種武器類型與材質各取幾把。
func weaponSamples(w *fullWorld) (out []*data.ItemInfo) {
	seen := map[string]int{}
	for id := int32(1); id < 410000; id++ {
		info := w.deps.Items.Get(id)
		if info == nil || info.Category != data.CategoryWeapon {
			continue
		}
		key := info.Type + "/" + info.Material
		if seen[key] < 2 {
			seen[key]++
			out = append(out, info)
		}
	}
	return out
}

func TestEveryWeaponKindAgainstEveryTargetKind(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")
	victim := w.player(t, 2, "乙")
	w.inField(t, p)
	victim.X, victim.Y, victim.MapID = p.X+1, p.Y, p.MapID
	w.deps.World.UpdatePosition(victim.SessionID, victim.X, victim.Y, victim.MapID, 0)
	weapons := weaponSamples(w)
	if len(weapons) < 10 {
		t.Fatalf("武器樣本只有 %d 把", len(weapons))
	}

	mobs := []*world.NpcInfo{}
	for _, npcID := range []int32{45005, 45040, 45029} {
		mobs = append(mobs, w.npc(t, npcID, p.X, p.Y+1))
	}
	setups := []func(n *world.NpcInfo){
		func(n *world.NpcInfo) { n.Size = "small" },
		func(n *world.NpcInfo) { n.Size = "large" },
		func(n *world.NpcInfo) { n.Size, n.Impl = "", "L1Scarecrow" },
		func(n *world.NpcInfo) { n.Sleeped = true },
		func(n *world.NpcInfo) { n.HP = 1 },
		func(n *world.NpcInfo) { n.MR = 200 },
	}
	for i, info := range weapons {
		for round, setup := range setups {
			resetPlayer(p, int16((i+round)%7))
			p.Level, p.Str, p.Dex, p.Intel = 80, 35, 35, 35
			p.HP, p.MP = p.MaxHP/2, p.MaxMP/2
			p.Inv = world.NewInventory()
			p.Equip = world.Equipment{}
			wpn := give(t, w.deps, p, info.ItemID, 1)
			wpn.EnchantLvl = int8(round * 2)
			wpn.Bless = byte(round % 2)
			p.Equip.Set(world.SlotWeapon, wpn)
			wpn.Equipped = true
			p.CurrentWeapon = world.WeaponVisualID(info.Type)
			if p.CurrentWeapon == 0 {
				t.Fatalf("%s（%s）沒有外觀編號，畫面上會像空手", info.Name, info.Type)
			}
			arrows := give(t, w.deps, p, 40743, 50)
			sting := give(t, w.deps, p, 40736, 50)

			base := mobs[(i+round)%len(mobs)]
			saved := *base
			base.HateList = map[uint64]int32{}
			setup(base)
			for range 3 {
				w.combat.processMeleeAttack(p.SessionID, base.ID)
				w.combat.processRangedAttack(p.SessionID, base.ID)
			}
			if base.HP < 0 || base.HP > base.MaxHP {
				t.Fatalf("%s：怪物血量 %d/%d", info.Name, base.HP, base.MaxHP)
			}
			*base = saved

			resetPlayer(victim, int16(round%7))
			if round%3 == 0 {
				victim.ActiveBuffs = map[int32]*world.ActiveBuff{91: activeBuff(91, 500)}
			}
			for range 3 {
				w.deps.PvP.HandlePvPAttack(p, victim)
				w.deps.PvP.HandlePvPFarAttack(p, victim)
			}
			checkVitals(t, info.Name, p)
			checkVitals(t, info.Name, victim)
			for _, ammo := range []*world.InvItem{arrows, sting} {
				if it := p.Inv.FindByObjectID(ammo.ObjectID); it != nil && (it.Count < 0 || it.Count > 50) {
					t.Fatalf("%s：彈藥數量 %d", info.Name, it.Count)
				}
			}
			if slices.ContainsFunc(p.Inv.Items, func(it *world.InvItem) bool { return it.Count <= 0 }) {
				t.Fatalf("%s：背包出現數量 0 的道具", info.Name)
			}
			w.drain()
		}
	}
}
