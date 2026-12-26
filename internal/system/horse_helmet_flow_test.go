package system

import (
	"strings"
	"testing"

	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/net/packet"
	"github.com/l1jgo/server/internal/world"
)

// 軍馬頭盔：戴一次少一次，用完不能騎馬，花 10 萬金幣補滿（l1j-tw L1EquipmentSlot、L1ArmorSet）。
func TestHorseHelmetCharges(t *testing.T) {
	const femaleHorse, maleHorse = 6080, 6094
	w := newFullWorld(t)
	p := w.player(t, 1, "王子")
	p.ClassType, p.Level = 0, 60
	helmet, ok := w.deps.ItemCreate.GiveItem(p.Session, p, handler.HorseHelmet, 1)
	if !ok {
		t.Fatal("拿不到軍馬頭盔")
	}
	info := w.deps.Items.Get(handler.HorseHelmet)
	helmet.Identified = true
	if helmet.ChargeCount != 50 || !strings.HasSuffix(handler.BuildViewName(helmet, info), " (50)") {
		t.Fatalf("新的可以戴 %d 次，名稱 %q", helmet.ChargeCount, handler.BuildViewName(helmet, info))
	}
	toggle := func() {
		w.deps.Equip.EquipArmor(p.Session, p, helmet, info)
		w.drain()
	}

	p.AddBuff(&world.ActiveBuff{SkillID: handler.SkillStatusBrave, TicksLeft: 100, SetBraveSpeed: 1})
	p.BraveSpeed = 1
	toggle()
	if helmet.ChargeCount != 49 || p.TempCharGfx != maleHorse || p.HasBuff(handler.SkillStatusBrave) || p.BraveSpeed != 0 {
		t.Fatalf("戴上：剩 %d 次、外型 %d、勇敢 %d", helmet.ChargeCount, p.TempCharGfx, p.BraveSpeed)
	}
	if name := handler.BuildViewName(helmet, info); !strings.HasSuffix(name, " (49) ($117)") {
		t.Errorf("名稱 %q", name)
	}

	p.TempCharGfx, p.PolyID, p.ActiveSetID = 0, 0, 0 // 重新登入等於重新戴上
	w.deps.Equip.InitEquipStats(p)
	if helmet.ChargeCount != 48 || p.TempCharGfx != maleHorse {
		t.Errorf("登入：剩 %d 次、外型 %d", helmet.ChargeCount, p.TempCharGfx)
	}
	if toggle(); helmet.ChargeCount != 48 || p.TempCharGfx != 0 {
		t.Errorf("脫下：剩 %d 次、外型 %d", helmet.ChargeCount, p.TempCharGfx)
	}

	p.Sex, helmet.ChargeCount = 1, 1
	if toggle(); helmet.ChargeCount != 0 || p.TempCharGfx != femaleHorse {
		t.Errorf("最後一次還能騎：剩 %d 次、外型 %d", helmet.ChargeCount, p.TempCharGfx)
	}
	toggle()
	if toggle(); helmet.ChargeCount != 0 || !helmet.Equipped || p.TempCharGfx != 0 {
		t.Errorf("用完只是一頂頭盔：剩 %d 次、外型 %d", helmet.ChargeCount, p.TempCharGfx)
	}
	p.ActiveSetID = 0
	if w.deps.Equip.InitEquipStats(p); p.TempCharGfx != 0 {
		t.Error("用完之後登入也不能騎")
	}
	p.TempCharGfx, p.PolyID = 938, 938 // 用別的方法變身，脫頭盔不該解除
	if toggle(); p.TempCharGfx != 938 {
		t.Error("脫下頭盔不應解除別的變身")
	}
}

// 亞丁騎兵團團員收 10 萬金幣，把王族的軍馬頭盔補到 50 次（l1j-tw C_NPCAction，NPC 80105）。
func TestHorseHelmetRecharge(t *testing.T) {
	const rider = 80105
	w := newFullWorld(t)
	p := w.player(t, 1, "王子")
	p.ClassType = 0
	helmet := give(t, w.deps, p, handler.HorseHelmet, 1)
	helmet.ChargeCount = 0
	w.drain()

	npc := w.npc(t, rider, p.X+1, p.Y)
	recharge := func() { handler.HandleNpcAction(p.Session, reqBytes(npc.ID, "c"), w.deps) }
	recharge()
	if packets := drainSkillTestPackets(p.Session); helmet.ChargeCount != 0 || !hasServerMessage(packets, 337) {
		t.Errorf("金幣不夠：%d 次", helmet.ChargeCount)
	}
	give(t, w.deps, p, world.AdenaItemID, 250_000)
	p.ClassType = 1
	if recharge(); helmet.ChargeCount != 0 {
		t.Error("只有王族能補")
	}
	p.ClassType = 0
	recharge()
	recharge() // 已經是滿的，不再收錢
	if helmet.ChargeCount != 50 || total(p, world.AdenaItemID) != 150_000 {
		t.Errorf("補滿：%d 次、金幣 %d", helmet.ChargeCount, total(p, world.AdenaItemID))
	}
}

// 丟在地上的軍馬頭盔與魔杖也看得到剩幾次；沒鑑定過的看不到。
func TestGroundItemShowsCharges(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")
	for _, tt := range []struct {
		itemID     int32
		identified bool
		want       string
	}{
		{handler.HorseHelmet, true, "[7]"},
		{40006, true, "(7)"},
		{40006, false, ""},
	} {
		item := give(t, w.deps, p, tt.itemID, 1)
		item.ChargeCount, item.Identified = 7, tt.identified
		w.deps.ItemGround.DropItem(p.Session, p, item.ObjectID, 1)
		var name string
		for _, g := range w.deps.World.GetNearbyGroundItems(p.X, p.Y, p.MapID) {
			if g.Item != nil && g.ItemID == tt.itemID {
				name = g.Name
				w.deps.World.RemoveGroundItem(g.ID)
			}
		}
		if want := strings.TrimSpace(item.Name + " " + tt.want); name != want {
			t.Errorf("地上的名稱 %q，應該是 %q", name, want)
		}
	}
}

// 精靈盾牌只有妖精拿才多 5 點魔防。
func TestElvenShieldForElves(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")
	p.Equip.Set(world.SlotShield, give(t, w.deps, p, elvenShield, 1))
	mr := func(class int16) int {
		p.ClassType = class
		return calcEquipStats(p, w.deps.Items, w.deps.ArmorSets, w.deps.ItemPowers).MDef
	}
	if mr(2) != mr(1)+5 {
		t.Errorf("妖精 %d、騎士 %d", mr(2), mr(1))
	}
}

// 擺攤時換成玩家選的攤販外型，收攤恢復（l1j-tw C_Shop）。
func TestPrivateShopCostume(t *testing.T) {
	for chat, want := range map[string]int32{
		"好貨tradezone1": 11479, "tradezone8\x00": 10032, "tradezone0": 0, "tradezone9": 0, "tradezone": 0, "便宜賣": 0,
	} {
		if got := shopShape([]byte(chat)); got != want {
			t.Errorf("%q 的外型 %d，應該是 %d", chat, got, want)
		}
	}

	w := newFullWorld(t)
	p, other := w.player(t, 1, "店主"), w.player(t, 2, "客人")
	other.X, other.Y = p.X+1, p.Y
	shop := NewPrivateShopSystem(w.deps)
	sword := give(t, w.deps, p, 1, 1)
	sell := []*world.PrivateShopSell{{ItemObjectID: sword.ObjectID, SellTotal: 1, SellPrice: 10}}
	p.TempCharGfx, p.PolyID = 938, 938
	w.drain()
	shop.SetupShop(p, sell, nil, []byte("tradezone3"))
	seen := drainSkillTestPackets(other.Session)
	if p.TempCharGfx != 10047 || !hasOpcodePacket(seen, packet.S_OPCODE_POLY) || !hasOpcodePacket(seen, packet.S_OPCODE_CHANGE_DESC) {
		t.Fatalf("擺攤的外型 %d", p.TempCharGfx)
	}
	w.drain()
	shop.CloseShop(p)
	if p.TempCharGfx != 0 || p.PolyID != 0 || !hasOpcodePacket(drainSkillTestPackets(other.Session), packet.S_OPCODE_POLY) {
		t.Errorf("收攤後的外型 %d", p.TempCharGfx)
	}

	p.TempCharGfx, p.PolyID = 938, 938
	shop.SetupShop(p, sell, nil, []byte("便宜賣"))
	if shop.CloseShop(p); p.TempCharGfx != 938 {
		t.Error("沒選外型就維持原本的變身")
	}
}
