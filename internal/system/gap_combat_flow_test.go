package system

// 限定武器才能傷害的怪、各種道具消耗與失敗退款。

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/persist"
	"github.com/l1jgo/server/internal/world"
)

// 需要特定武器才能傷害的怪，任何攻擊技能都不可讓牠扣血。
func TestSkillsCannotHurtWeaponRequiredMonster(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")
	w.inField(t, p)
	npc := w.npc(t, 45005, p.X, p.Y+1)
	npc.WeaponRequired = 999999
	npc.HP, npc.MaxHP = 100000, 100000
	cast := 0
	for id := int32(1); id < 250; id++ {
		sk := w.deps.Skills.Get(id)
		if sk == nil || sk.DamageValue+sk.DamageDice == 0 {
			continue
		}
		for _, class := range []int16{2, 3, 5} {
			resetPlayer(p, class)
			p.Level, p.Str, p.Intel, p.SP = 99, 35, 35, 30
			p.HP, p.MaxHP, p.MP, p.MaxMP = 5000, 5000, 5000, 5000
			p.Equip = world.Equipment{}
			p.Inv = world.NewInventory()
			sword := give(t, w.deps, p, 35, 1)
			p.Equip.Set(world.SlotWeapon, sword)
			npc.HP = npc.MaxHP
			w.skill.executeAttackSkill(p.Session, p, sk, npc.ID)
			w.skill.executeSelfSkill(p.Session, p, sk)
			w.skill.applyFoeSlayerNpcDamage(p.Session, p, npc, 500, []*world.PlayerInfo{p})
			w.skill.applySelfAreaSkillDamageToNpcNoVisual(p.Session, p, sk, npc, 500, []*world.PlayerInfo{p})
			w.skill.applyAreaSkillDamageToNpc(p.Session, p, sk, npc, []*world.PlayerInfo{p})
			if npc.HP != npc.MaxHP {
				t.Fatalf("技能 %d 傷害了限定武器的怪：%d/%d", id, npc.HP, npc.MaxHP)
			}
			cast++
			w.drain()
		}
	}
	if cast == 0 {
		t.Fatal("沒有施放任何技能")
	}
}

// 製造魔石：背包已滿或超重時的結果仍只消耗一顆原石。
func TestBringStoneWithFullBag(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")
	w.inField(t, p)
	skill := w.deps.Skills.Get(100)
	p.Level, p.Wis = 99, 127
	stone := give(t, w.deps, p, 40320, 100)
	for p.Inv.Size() < world.MaxInventorySize {
		give(t, w.deps, p, 35, 1)
	}
	for range 100 {
		before := total(p, 40320)
		if before == 0 {
			break
		}
		w.skill.executeBringStone(p.Session, p, skill, stone.ObjectID)
		if total(p, 40320) != before-1 || p.Inv.Size() > world.MaxInventorySize {
			t.Fatalf("原石 %d → %d，背包 %d 格", before, total(p, 40320), p.Inv.Size())
		}
		w.drain()
	}
	w.deps.ItemCreate = nil
	stone = give(t, w.deps, p, 40320, 50)
	for range 50 {
		w.skill.executeBringStone(p.Session, p, skill, stone.ObjectID)
		w.drain()
	}
	if total(p, 40320) != 0 {
		t.Fatalf("原石剩 %d", total(p, 40320))
	}
}

// 天寶商城：道具發不出去時退回天寶幣。
func TestCnShopRefundsWhenItemCannotBeGiven(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")
	s := w.deps.ShopCnMgr.(*ShopCnSystem)
	w.deps.Items = itemTableWithCnCurrency(t)
	// 超重拿不下：無強化、指定強化、堆疊道具三種都要退款
	for _, goods := range []data.ShopCnItem{
		{ItemID: 35, SellingPrice: 10, PackCount: 1},
		{ItemID: 35, SellingPrice: 10, PackCount: 1, EnchantLevel: 5},
		{ItemID: 40010, SellingPrice: 10, PackCount: 1},
	} {
		p.Inv = world.NewInventory()
		p.Str, p.Con = 1, 1
		p.Inv.AddItem(handler.CnCurrencyItemID, 1000, "天寶幣", 0, 0, true, 1)
		s.BuyCnItem(p.Session, p, &goods, 1, 100000)
		if total(p, handler.CnCurrencyItemID) != 1000 || total(p, goods.ItemID) != 0 {
			t.Fatalf("道具 %d：天寶幣 %d 道具 %d", goods.ItemID, total(p, handler.CnCurrencyItemID), total(p, goods.ItemID))
		}
		w.drain()
	}
	// 正常購買與扣到剛好用完
	p.Inv = world.NewInventory()
	p.Str, p.Con = 50, 50
	p.Inv.AddItem(handler.CnCurrencyItemID, 10, "天寶幣", 0, 0, true, 1)
	s.BuyCnItem(p.Session, p, &data.ShopCnItem{ItemID: 40010, SellingPrice: 10, PackCount: 1}, 1, 3)
	if p.Inv.FindByItemID(handler.CnCurrencyItemID) != nil || total(p, 40010) != 3 {
		t.Fatalf("購買後天寶幣 %d 道具 %d", total(p, handler.CnCurrencyItemID), total(p, 40010))
	}
}

// NPC 服務消耗道具：整疊用完移除，部分消耗更新數量。
func TestNpcServiceConsumeItem(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")
	s := NewNpcServiceSystem(w.deps)
	stack := give(t, w.deps, p, 40010, 10)
	if !s.ConsumeItem(p.Session, p, stack.ObjectID, 4) || stack.Count != 6 {
		t.Fatalf("部分消耗：%d", stack.Count)
	}
	if s.ConsumeItem(p.Session, p, 999999, 1) || total(p, 40010) != 6 {
		t.Fatal("數量不足或不存在時不可消耗")
	}
	if !s.ConsumeItem(p.Session, p, stack.ObjectID, 6) || p.Inv.Size() != 0 {
		t.Fatalf("整疊消耗後應移除：%d", p.Inv.Size())
	}
}

// 個人商店的 WAL 寫入失敗時交易中止。
func TestPrivateShopWALFailureBlocksTrade(t *testing.T) {
	w := newFullWorld(t)
	seller, buyer := w.player(t, 1, "甲"), w.player(t, 2, "乙")
	s := w.deps.PrivShop.(*PrivateShopSystem)
	item := give(t, w.deps, seller, 35, 1)
	if !s.writePrivateShopWAL(seller, buyer, buyer, seller, item, 1, 100) {
		t.Fatal("沒有 WAL 時應放行")
	}
	w.deps.WALRepo = persist.NewWALRepo(closedDB(t))
	if s.writePrivateShopWAL(seller, buyer, buyer, seller, item, 1, 100) {
		t.Fatal("WAL 寫入失敗不可交易")
	}
}

// itemTableWithCnCurrency 正式資料沒有天寶幣模板，另載一份補上的道具表。
func itemTableWithCnCurrency(t *testing.T) *data.ItemTable {
	t.Helper()
	const dir = "../../data/yaml/"
	raw, err := os.ReadFile(dir + "etcitem_list.yaml")
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "etcitem.yaml")
	extra := "\n  - {item_id: 6100, name: 天寶幣, item_type: other, use_type: none, stackable: true, tradeable: true}\n"
	if err := os.WriteFile(path, append(raw, extra...), 0o600); err != nil {
		t.Fatal(err)
	}
	items, err := data.LoadItemTable(dir+"weapon_list.yaml", dir+"armor_list.yaml", path)
	if err != nil {
		t.Fatal(err)
	}
	return items
}
