package system

import (
	"testing"

	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/net/packet"
	"github.com/l1jgo/server/internal/world"
)

// groundCount 是地圖上某樣道具的總數。
func groundCount(w *fullWorld, near *world.PlayerInfo, itemID int32) (count int32, piles []*world.GroundItem) {
	for _, g := range w.deps.World.GetNearbyGroundItemsInShow(near.X, near.Y, near.MapID, near.ShowID) {
		if g.ItemID == itemID {
			count += g.Count
			piles = append(piles, g)
		}
	}
	return count, piles
}

// 沒有組隊也依仇恨的比例分，不是全部給最後一擊的人；走遠的人分不到。
func TestDropsGoToAttackersByHate(t *testing.T) {
	w := newFullWorld(t)
	killer, helper, gone, idle := w.player(t, 1, "甲"), w.player(t, 2, "乙"), w.player(t, 3, "丙"), w.player(t, 4, "丁")
	w.inField(t, killer)
	ws := w.deps.World
	ws.UpdatePosition(helper.SessionID, killer.X+1, killer.Y, killer.MapID, 0)
	ws.UpdatePosition(idle.SessionID, killer.X, killer.Y+1, killer.MapID, 0)
	ws.UpdatePosition(gone.SessionID, killer.X+40, killer.Y, killer.MapID, 0)
	w.deps.Config.Rates.DropRate = 1
	w.deps.Drops = dropTableFrom(t, "drops:\n  - mob_id: 45005\n    items:\n      - {item_id: 40010, min: 1, max: 1, chance: 1000000}\n")
	mob := w.npc(t, 45005, killer.X, killer.Y+2)
	mob.HateList = map[uint64]int32{killer.SessionID: 10, helper.SessionID: 30, gone.SessionID: 900}
	for range 100 {
		w.deps.ItemUse.GiveDrops(killer, mob)
	}
	w.drain()
	got := func(p *world.PlayerInfo) int32 { return total(p, 40010) }
	if got(killer)+got(helper) != 100 || got(helper) <= got(killer) || got(killer) == 0 {
		t.Errorf("仇恨 10 比 30，分到 %d 比 %d", got(killer), got(helper))
	}
	if got(gone) != 0 || got(idle) != 0 {
		t.Errorf("走遠的 %d、沒動手的 %d 都不應分到", got(gone), got(idle))
	}

	// 寵物的仇恨算主人的
	mob.HateList = nil
	mob.CompanionHate = map[int32]world.CompanionHate{77: {Owner: idle.CharID, Hate: 5}}
	w.deps.ItemUse.GiveDrops(killer, mob)
	if got(idle) != 1 {
		t.Errorf("寵物打倒的應給主人：%d", got(idle))
	}

	// 打過的人都不在附近：掉在怪物旁邊走得到的地方
	mob.CompanionHate = nil
	mob.HateList = map[uint64]int32{gone.SessionID: 900}
	w.deps.ItemUse.GiveDrops(killer, mob)
	count, piles := groundCount(w, killer, 40010)
	if count != 1 || chebyshev32(piles[0].X, piles[0].Y, mob.X, mob.Y) != 1 || piles[0].OwnerID != 0 {
		t.Errorf("應掉一瓶在怪物旁邊：%+v", piles)
	}
	if x, y := besideNpc(mob, nil); x != mob.X || y != mob.Y {
		t.Errorf("四周都不通時掉在腳下：%d,%d", x, y)
	}
}

// 拿不下的掉落物放在腳邊：背包滿、太重、金幣到上限。撿起來要和直接拿到的一樣。
func TestDropsFallAtFeetWhenBagIsFull(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")
	w.inField(t, p)
	w.deps.Config.Rates.DropRate, w.deps.Config.Rates.GoldRate = 1, 1
	w.deps.Drops = dropTableFrom(t, `drops:
  - mob_id: 45005
    items:
      - {item_id: 40010, min: 3, max: 3, chance: 1000000}
      - {item_id: 1, min: 2, max: 2, chance: 1000000, enchant_level: 3}
      - {item_id: 40308, min: 50, max: 50, chance: 1000000}
`)
	mob := w.npc(t, 45005, p.X, p.Y+2)
	for p.Inv.Size() < world.MaxInventorySize {
		p.Inv.AddItem(99999998, 1, "佔位", 0, 0, false, 1)
	}
	w.drain()
	w.deps.ItemUse.GiveDrops(p, mob)
	packets := drainSkillTestPackets(p.Session)
	if !hasServerMessage(packets, 263) {
		t.Error("要告訴玩家背包滿了")
	}
	if !hasOpcodePacket(packets, packet.S_OPCODE_PUT_OBJECT) {
		t.Error("看不到掉在地上的東西")
	}
	potions, _ := groundCount(w, p, 40010)
	gold, _ := groundCount(w, p, world.AdenaItemID)
	_, daggers := groundCount(w, p, 1)
	if potions != 3 || gold != 50 || len(daggers) != 2 || daggers[0].X != p.X || daggers[0].Y != p.Y {
		t.Fatalf("腳邊有藥水 %d、金幣 %d、匕首 %d 把", potions, gold, len(daggers))
	}

	p.Inv.Items = nil
	w.deps.ItemGround.PickupItem(p.Session, p, daggers[0].ID)
	want := w.deps.Items.Get(1)
	if it := p.Inv.FindByItemID(1); it == nil || it.Identified || it.EnchantLvl != 3 ||
		it.UseType != want.UseTypeID || it.InvGfx != want.InvGfx || it.Weight != want.Weight || it.Count != 1 {
		t.Errorf("撿起來的匕首：%+v", it)
	}

	// 金幣到上限：照樣掉在腳邊，不會變少
	p.Inv.Items = nil
	p.Inv.AddItem(world.AdenaItemID, world.MaxStackCount-10, "金幣", 0, 0, true, 1)
	w.drain()
	w.deps.ItemUse.(*ItemUseSystem).shareDrop(mob, []dropTaker{{p, 1}}, data.DropItem{ItemID: world.AdenaItemID}, 50)
	if !hasServerMessage(drainSkillTestPackets(p.Session), 166) {
		t.Error("要告訴玩家金幣到上限")
	}
	if now, _ := groundCount(w, p, world.AdenaItemID); now != 100 || total(p, world.AdenaItemID) != world.MaxStackCount-10 {
		t.Errorf("地上有 %d 金幣，身上 %d", now, total(p, world.AdenaItemID))
	}
}

// 組隊時隊友看得到誰拿到什麼；自動分配平均分給同地圖活著的隊員，除不盡的給抽到的人。
func TestPartySeesLootAndShares(t *testing.T) {
	w := newFullWorld(t)
	a, b, c := w.player(t, 1, "甲"), w.player(t, 2, "乙"), w.player(t, 3, "丙")
	w.inField(t, a)
	ws := w.deps.World
	ws.UpdatePosition(b.SessionID, a.X+1, a.Y, a.MapID, 0)
	ws.UpdatePosition(c.SessionID, a.X+60, a.Y, a.MapID, 0)
	party := ws.Parties.CreateParty(a.CharID, b.CharID, world.PartyTypeNormal)
	ws.Parties.AddMember(a.CharID, c.CharID)
	w.deps.Config.Rates.DropRate = 1
	w.deps.Drops = dropTableFrom(t, "drops:\n  - mob_id: 45005\n    items:\n      - {item_id: 40010, min: 8, max: 8, chance: 1000000}\n")
	mob := w.npc(t, 45005, a.X, a.Y+2)
	mob.HateList = map[uint64]int32{b.SessionID: 5}

	w.drain()
	w.deps.ItemUse.GiveDrops(a, mob)
	if total(b, 40010) != 8 {
		t.Fatalf("一般隊伍全部給抽到的人：%d", total(b, 40010))
	}
	if !hasServerMessage(drainSkillTestPackets(a.Session), msgPartyLoot) || hasServerMessage(drainSkillTestPackets(b.Session), msgPartyLoot) {
		t.Error("隊友要看到誰拿到，自己看到的是「獲得」")
	}

	party.PartyType = world.PartyTypeAutoShare
	b.Inv.Items = nil
	w.deps.ItemUse.GiveDrops(a, mob)
	if total(a, 40010) != 2 || total(b, 40010) != 4 || total(c, 40010) != 2 {
		t.Errorf("8 瓶三個人分：%d、%d、%d", total(a, 40010), total(b, 40010), total(c, 40010))
	}

	// 抽到的人倒下了就不在分的名單裡，除不盡的給隊長；不夠每人一份時照抽籤
	for _, p := range []*world.PlayerInfo{a, b, c} {
		p.Inv.Items = nil
	}
	b.Dead = true
	sys := w.deps.ItemUse.(*ItemUseSystem)
	sys.shareDrop(mob, []dropTaker{{b, 1}}, data.DropItem{ItemID: 40010}, 5)
	sys.shareDrop(mob, []dropTaker{{b, 1}}, data.DropItem{ItemID: 40010}, 1)
	if total(a, 40010) != 3 || total(b, 40010) != 1 || total(c, 40010) != 2 {
		t.Errorf("5 瓶兩個人分、1 瓶照抽籤：%d、%d、%d", total(a, 40010), total(b, 40010), total(c, 40010))
	}
}

// 沒有建立道具的系統時，直接放進背包的退路也要認得背包滿了。
func TestGiveDropWithoutItemCreate(t *testing.T) {
	ws := world.NewState()
	p := addSkillTestPlayer(ws, &world.PlayerInfo{SessionID: 1, Session: newSkillTestSession(t, 1), CharID: 1001, Name: "甲"})
	sys := newPacketBoxDropItemUseSystem(t, ws)
	if sys.giveDropToPlayer(p, data.DropItem{ItemID: 987654321}, 1) {
		t.Error("沒有這種道具")
	}
	for p.Inv.Size() < world.MaxInventorySize {
		p.Inv.AddItem(99999998, 1, "佔位", 0, 0, false, 1)
	}
	if sys.giveDropToPlayer(p, data.DropItem{ItemID: 40010}, 1) {
		t.Error("背包滿了不應收下")
	}
}
