package system

import (
	"testing"

	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/world"
)

func newNpcService(t *testing.T) (*fullWorld, *NpcServiceSystem, *world.PlayerInfo) {
	t.Helper()
	w := newFullWorld(t)
	return w, w.deps.NpcSvc.(*NpcServiceSystem), w.player(t, 1, "甲")
}

func equip(t *testing.T, w *fullWorld, p *world.PlayerInfo, itemID int32) *world.InvItem {
	t.Helper()
	it := give(t, w.deps, p, itemID, 1)
	handler.HandleUseItem(p.Session, reqBytes(it.ObjectID), w.deps)
	w.drain()
	if !it.Equipped {
		t.Fatalf("無法裝備 %d %s", itemID, it.Name)
	}
	return it
}

// TestNpcUpgradeSkipsEquippedItems 升級合成不可吃掉身上穿著的裝備。
func TestNpcUpgradeSkipsEquippedItems(t *testing.T) {
	w, svc, p := newNpcService(t)
	upg := w.deps.ItemUpgrades.Get(70009, "ut0")
	if upg == nil {
		t.Fatal("找不到升級配方")
	}
	worn := equip(t, w, p, upg.MainItemID)
	need := give(t, w.deps, p, upg.NeedItemIDs[0], upg.NeedCounts[0])

	svc.NpcUpgrade(p.Session, p, upg)
	if p.Inv.FindByObjectID(worn.ObjectID) == nil || need.Count != upg.NeedCounts[0] {
		t.Fatal("只有裝備中的那一把時，不可升級")
	}
	if p.Equip.Weapon() != worn {
		t.Fatal("裝備欄應維持原樣")
	}

	// 另有一把沒穿的：用沒穿的那把
	spare := give(t, w.deps, p, upg.MainItemID, 1)
	svc.NpcUpgrade(p.Session, p, upg)
	if p.Inv.FindByObjectID(spare.ObjectID) != nil || p.Inv.FindByObjectID(worn.ObjectID) == nil {
		t.Fatal("應消耗未裝備的那一把")
	}
	if total(p, upg.NeedItemIDs[0]) != 0 {
		t.Fatal("材料應扣除")
	}
}

func TestNpcUpgradeOutcomes(t *testing.T) {
	w, svc, p := newNpcService(t)
	base := *w.deps.ItemUpgrades.Get(70009, "ut0")
	for _, c := range []struct {
		name            string
		chance, del     int
		wantNew         bool
		success, failed string
	}{
		{"成功", 100, 0, true, "ok", ""},
		{"失敗", 0, 0, false, "", "no"},
		{"失敗破壞", 0, 100, false, "", ""},
		{"成功無頁面", 100, 0, true, "", ""},
		{"失敗無頁面", 0, 0, false, "", ""},
	} {
		upg := base
		upg.UpgradeChance, upg.DeleteChance = c.chance, c.del
		upg.SuccessHTML, upg.FailureHTML, upg.DeleteHTML = c.success, c.failed, c.failed
		upg.PlusItemIDs, upg.PlusCounts, upg.PlusAddChance = []int32{40318}, []int32{1}, []int{0}
		resetPlayer(p, 1)
		give(t, w.deps, p, upg.MainItemID, 1)
		give(t, w.deps, p, upg.NeedItemIDs[0], upg.NeedCounts[0])
		give(t, w.deps, p, 40318, 1)
		svc.NpcUpgrade(p.Session, p, &upg)
		w.drain()
		if got := total(p, upg.NewItemID) == 1; got != c.wantNew || total(p, upg.MainItemID) != 0 || total(p, 40318) != 0 {
			t.Errorf("%s：新道具=%v 主材料=%d 加成=%d", c.name, got, total(p, upg.MainItemID), total(p, 40318))
		}
	}
	// 缺材料
	resetPlayer(p, 1)
	svc.NpcUpgrade(p.Session, p, &base)
	give(t, w.deps, p, base.MainItemID, 1)
	svc.NpcUpgrade(p.Session, p, &base)
	if total(p, base.MainItemID) != 1 {
		t.Fatal("缺材料時不可消耗主材料")
	}
}

// TestFireSmithCraftSkipsEquippedCatalyst 火神合成的催化材料也不可用身上的裝備。
func TestFireSmithCraftSkipsEquippedCatalyst(t *testing.T) {
	w, svc, p := newNpcService(t)
	worn := equip(t, w, p, 1)
	recipe := &data.FireSmithRecipe{NewItemID: 2, NewItemCount: 1, SuccessRate: 100, CatalystItemID: 1, CatalystCount: 1}

	svc.FireSmithCraft(p.Session, p, recipe, 0, 0)
	if p.Inv.FindByObjectID(worn.ObjectID) == nil || total(p, 2) != 0 {
		t.Fatal("裝備中的道具不可當催化材料")
	}
	give(t, w.deps, p, 1, 1)
	svc.FireSmithCraft(p.Session, p, recipe, 0, 0)
	if p.Inv.FindByObjectID(worn.ObjectID) == nil || total(p, 2) != 1 {
		t.Fatal("有備用材料時應合成成功")
	}
}

func TestFireSmithCraftMaterialsAndBonus(t *testing.T) {
	w, svc, p := newNpcService(t)
	recipe := &data.FireSmithRecipe{
		NewItemID: 2, NewItemCount: 1, NewEnchantLvl: 3, NewBless: 2,
		CrystalCount: 5, ContractCount: 2, CatalystItemID: 40318, CatalystCount: 3,
		SuccessRate: 0, PlusTearBonus: 100, PlusHammerBonus: 100,
	}
	supply := func(crystal, contract, catalyst int32) {
		resetPlayer(p, 1)
		for id, n := range map[int32]int32{data.FireSmithCrystalItemID: crystal, data.FireSmithContractItemID: contract, 40318: catalyst} {
			if n > 0 {
				give(t, w.deps, p, id, n)
			}
		}
	}
	for _, short := range [][3]int32{{4, 2, 3}, {5, 1, 3}, {5, 2, 2}} {
		supply(short[0], short[1], short[2])
		svc.FireSmithCraft(p.Session, p, recipe, 0, 0)
		if total(p, data.FireSmithCrystalItemID) != short[0] || total(p, 40318) != short[2] {
			t.Fatalf("材料不足 %v 時不可扣除", short)
		}
	}
	// 成功率 0：扣材料、不給成品
	supply(5, 2, 3)
	svc.FireSmithCraft(p.Session, p, recipe, 0, 0)
	if total(p, data.FireSmithCrystalItemID) != 0 || total(p, 2) != 0 {
		t.Fatal("失敗應扣材料且沒有成品")
	}
	// 成功率低於 0 當作 0
	supply(5, 2, 3)
	never := *recipe
	never.SuccessRate = -50
	svc.FireSmithCraft(p.Session, p, &never, 0, 0)
	if total(p, data.FireSmithCrystalItemID) != 0 || total(p, 2) != 0 {
		t.Fatal("成功率是負的也只會失敗")
	}
	for _, plusID := range []int32{data.FireSmithTearItemID, data.FireSmithHammerItemID} {
		supply(5, 2, 3)
		plus := give(t, w.deps, p, plusID, 2)
		svc.FireSmithCraft(p.Session, p, recipe, plus.ObjectID, 99) // 超過持有量以持有量計
		w.drain()
		made := p.Inv.FindByItemID(2)
		if made == nil || made.EnchantLvl != 3 || made.Bless != 2 || total(p, plusID) != 0 {
			t.Fatalf("加成道具 %d：成品=%+v 剩餘加成=%d", plusID, made, total(p, plusID))
		}
	}
}

func TestNpcServicesCostAndEffects(t *testing.T) {
	w, svc, p := newNpcService(t)
	gold := func() int32 { return total(p, world.AdenaItemID) }

	p.HP, p.MP = 10, 10
	svc.NpcFullHeal(p.Session, p, 999999)
	if p.HP != 10 || p.MP != 10 {
		t.Fatal("不是治療師的 NPC 不可補血")
	}
	p.HP = 10
	svc.NpcFullHeal(p.Session, p, 70512)
	if p.HP < 80 || p.HP > 100 {
		t.Fatalf("隨機治療 HP=%d", p.HP)
	}
	p.HP, p.MP = 10, 10
	svc.NpcFullHeal(p.Session, p, 71030) // 收費 5
	if p.HP != 10 {
		t.Fatal("沒錢不可治療")
	}
	give(t, w.deps, p, world.AdenaItemID, 1000)
	svc.NpcFullHeal(p.Session, p, 71030)
	if p.HP != p.MaxHP || gold() != 995 {
		t.Fatalf("收費治療 HP=%d 金=%d", p.HP, gold())
	}

	// 附魔需要裝備
	svc.NpcWeaponEnchant(p.Session, p)
	svc.NpcArmorEnchant(p.Session, p)
	weapon := equip(t, w, p, 35)
	armor := equip(t, w, p, 20110)
	weapon.DmgByMagic, weapon.DmgMagicExpiry = 9, 9
	armor.AcByMagic, armor.AcMagicExpiry = 9, 9
	svc.NpcWeaponEnchant(p.Session, p)
	svc.NpcArmorEnchant(p.Session, p)
	if weapon.DmgByMagic != w.deps.NpcServices.WeaponEnchant().DmgBonus || armor.AcByMagic != w.deps.NpcServices.ArmorEnchant().AcBonus {
		t.Fatalf("附魔值 武器=%d 防具=%d", weapon.DmgByMagic, armor.AcByMagic)
	}

	// 覺醒中不能變身，也不收費（Java C_NPCAction.poly 1384）
	p.AddBuff(&world.ActiveBuff{SkillID: 185})
	awakeGold := gold()
	svc.NpcPoly(p.Session, p, 29)
	if p.PolyID != 0 || gold() != awakeGold {
		t.Fatal("覺醒中不可變身")
	}
	p.RemoveBuff(185)

	// 變身收費
	before := gold()
	svc.NpcPoly(p.Session, p, 29)
	if p.PolyID != 29 || gold() != before-w.deps.NpcServices.Polymorph().Cost {
		t.Fatalf("變身 poly=%d 金=%d", p.PolyID, gold())
	}

	// 傳送收費
	before = gold()
	svc.NpcTeleportWithCost(p.Session, p, &data.TeleportDest{X: 33000, Y: 32000, MapID: 4, Price: before + 1}, 0)
	if p.ScrollTPTick != 0 || gold() != before {
		t.Fatal("錢不夠不可傳送")
	}
	svc.NpcTeleportWithCost(p.Session, p, &data.TeleportDest{X: 33000, Y: 32000, MapID: 4, Price: before}, 0)
	if p.ScrollTPTick == 0 || p.ScrollTPX != 33000 || gold() != 0 {
		t.Fatalf("傳送 tick=%d 金=%d", p.ScrollTPTick, gold())
	}

	// 修理、消耗、精煉
	weapon.Durability = 5
	if svc.RepairWeapon(p.Session, p, weapon, 100) || weapon.Durability != 5 {
		t.Fatal("沒錢不可修理")
	}
	give(t, w.deps, p, world.AdenaItemID, 100)
	if !svc.RepairWeapon(p.Session, p, weapon, 100) || weapon.Durability != 0 || gold() != 0 {
		t.Fatal("修理失敗")
	}
	if svc.ConsumeItem(p.Session, p, 12345, 1) {
		t.Fatal("不存在的道具不可消耗")
	}
	spare := give(t, w.deps, p, 35, 1)
	svc.Refine(p.Session, p, []handler.RefineInput{{ObjectID: spare.ObjectID, Count: 1}}, 40318, 7)
	if p.Inv.FindByObjectID(spare.ObjectID) != nil || total(p, 40318) != 7 {
		t.Fatal("精煉應移除裝備並給結晶")
	}
}
