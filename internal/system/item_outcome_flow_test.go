package system

// 衝裝各種結果、自動分配掉落與萬能藥上限。

import (
	"slices"
	"testing"

	"github.com/l1jgo/server/internal/net/packet"
	"github.com/l1jgo/server/internal/world"
)

// 反覆衝裝：每次卷軸只扣一張，碎裂的裝備不可留在背包或裝備欄。
func TestEnchantOutcomesKeepInventoryConsistent(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")
	kinds := []struct{ target, scroll, slotItem int32 }{
		{itemDagger, 40087, 0}, {itemDagger, 140087, 0}, {itemDagger, 240087, 0}, // 象牙塔武器（35 等）不能用一般卷軸
		{20016, 40074, 0}, {20016, 140074, 0}, {20016, 240074, 0},
	}
	seen := map[string]bool{}
	for _, kind := range kinds {
		for round := range 60 {
			p.Inv = world.NewInventory()
			p.Equip = world.Equipment{}
			target := give(t, w.deps, p, kind.target, 1)
			target.EnchantLvl = int8(round%12 - 1)
			target.Bless = byte(round % 2)
			if round%3 == 0 {
				w.deps.Equip.EquipWeapon(p.Session, p, target, w.deps.Items.Get(kind.target))
				if kind.target == 20016 {
					p.Equip = world.Equipment{}
					target.Equipped = false
					w.deps.Equip.EquipArmor(p.Session, p, target, w.deps.Items.Get(kind.target))
				}
			}
			scroll := give(t, w.deps, p, kind.scroll, 2)
			scroll.Bless = byte(w.deps.Items.Get(kind.scroll).Bless)
			before := target.EnchantLvl
			w.deps.ItemUse.(*ItemUseSystem).EnchantItem(p.Session, dwords(target.ObjectID), p, scroll, w.deps.Items.Get(kind.scroll))
			if n := total(p, kind.scroll); n != 1 {
				t.Fatalf("道具 %d 卷軸 %d：剩 %d 張", kind.target, kind.scroll, n)
			}
			after := p.Inv.FindByObjectID(target.ObjectID)
			switch {
			case after == nil:
				seen["碎裂"] = true
				for slot := world.EquipSlot(1); slot < world.SlotMax; slot++ {
					if p.Equip.Get(slot) == target {
						t.Fatalf("碎裂的 %d 還在裝備欄", kind.target)
					}
				}
			case after.EnchantLvl > before:
				seen["成功"] = true
			case after.EnchantLvl < before:
				seen["降級"] = true
			default:
				seen["無變化"] = true
			}
			w.drain()
		}
	}
	for _, want := range []string{"成功", "碎裂", "降級"} {
		if !seen[want] {
			t.Errorf("360 次衝裝沒有出現「%s」：%v", want, seen)
		}
	}
}

// 自動分配隊伍：掉落只分給範圍內的存活隊員。
func TestAutoShareDropsOnlyReachSameMapMembers(t *testing.T) {
	w := newFullWorld(t)
	killer, near, far := w.player(t, 1, "甲"), w.player(t, 2, "乙"), w.player(t, 3, "丙")
	party := w.deps.World.Parties.CreateParty(killer.CharID, near.CharID, world.PartyTypeAutoShare)
	w.deps.World.Parties.AddMember(party.LeaderID, far.CharID)
	killer.PartyID, near.PartyID, far.PartyID = party.LeaderID, party.LeaderID, party.LeaderID
	w.deps.World.UpdatePosition(far.SessionID, far.X, far.Y, 5, 0)
	w.deps.Config.Rates.DropRate, w.deps.Config.Rates.GoldRate = 1000, 1000

	var npcIDs []int32
	for id := int32(45000); id < 46000 && len(npcIDs) < 12; id++ {
		if len(w.deps.Drops.Get(id)) > 0 && w.deps.Npcs.Get(id) != nil {
			npcIDs = append(npcIDs, id)
		}
	}
	if len(npcIDs) == 0 {
		t.Fatal("找不到有掉落的怪物")
	}
	received := map[int32]int{}
	for i := range 200 {
		npc := w.npc(t, npcIDs[i%len(npcIDs)], killer.X, killer.Y+1)
		switch i % 3 {
		case 0:
			npc.HateList = map[uint64]int32{killer.SessionID: 1, near.SessionID: 500}
		case 1:
			npc.HateList = nil
		}
		for _, p := range []*world.PlayerInfo{killer, near, far} {
			p.Inv = world.NewInventory()
		}
		w.deps.ItemUse.(*ItemUseSystem).GiveDrops(killer, npc)
		for _, p := range []*world.PlayerInfo{killer, near, far} {
			received[p.CharID] += p.Inv.Size()
		}
		w.drain()
	}
	if received[killer.CharID] == 0 || received[near.CharID] == 0 || received[far.CharID] != 0 {
		t.Fatalf("分配結果：%v", received)
	}
}

// 萬能藥：每瓶 +1，單一屬性與總次數都有上限，達上限不消耗。
func TestElixirLimits(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")
	fields := map[int32]*int16{40033: &p.Str, 40034: &p.Con, 40035: &p.Dex, 40036: &p.Intel, 40037: &p.Wis, 40038: &p.Cha}
	use := func(itemID int32) (used bool) {
		info := w.deps.Items.Get(itemID)
		item := give(t, w.deps, p, itemID, 1)
		w.deps.ItemUse.(*ItemUseSystem).UseConsumable(p.Session, p, item, info)
		used = total(p, itemID) == 0
		p.Inv = world.NewInventory()
		w.drain()
		return used
	}
	for itemID, field := range fields {
		p.ElixirStats = 0
		*field = 10
		if !use(itemID) || *field != 11 || p.ElixirStats != 1 {
			t.Fatalf("萬能藥 %d：屬性=%d 次數=%d", itemID, *field, p.ElixirStats)
		}
		*field = maxElixirStat
		if use(itemID) || *field != maxElixirStat {
			t.Fatalf("萬能藥 %d 超過屬性上限", itemID)
		}
		*field, p.ElixirStats = 10, maxElixirUsage
		if use(itemID) || *field != 10 {
			t.Fatalf("萬能藥 %d 超過使用次數上限", itemID)
		}
	}
}

// +9 以上失敗時，大約六次有一次只發白光：武器留著，卷軸照樣用掉，也要告訴玩家。
func TestEnchantMayOnlyGlow(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")
	for range 500 {
		p.Inv = world.NewInventory()
		sword := give(t, w.deps, p, testTwoHandSword, 1)
		sword.EnchantLvl = 9
		scroll := give(t, w.deps, p, scrollWeapon, 2)
		w.drain()
		w.deps.ItemUse.(*ItemUseSystem).EnchantItem(p.Session, dwords(sword.ObjectID), p, scroll, w.deps.Items.Get(scrollWeapon))
		packets := drainSkillTestPackets(p.Session)
		if p.Inv.FindByObjectID(sword.ObjectID) == nil || sword.EnchantLvl != 9 {
			continue
		}
		if scroll.Count != 1 || !slices.ContainsFunc(packets, func(pkt []byte) bool { return pkt[0] == packet.S_OPCODE_MESSAGE_CODE && pkt[1] == 160 }) {
			t.Fatalf("剩 %d 張卷軸，收到 %v", scroll.Count, packets)
		}
		return
	}
	t.Fatal("500 次都沒有只發白光")
}
