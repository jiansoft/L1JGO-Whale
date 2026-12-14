package handler_test

// CN 商店、強化物品商店、分頁傳送與火神精煉。
// 前三者在正式資料中沒有內容，測試用暫存的設定檔。

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/world"
)

func tempYAML(t *testing.T, name, content string) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return dir
}

func npcAt(deps *handler.Deps, objID, npcID int32, impl string, p *world.PlayerInfo) *world.NpcInfo {
	npc := &world.NpcInfo{ID: objID, NpcID: npcID, Impl: impl, MapID: p.MapID, X: p.X, Y: p.Y + 1}
	deps.World.AddNpc(npc)
	return npc
}

func TestCnShopBuyAndRecycle(t *testing.T) {
	deps := newServerDeps(t)
	deps.Items = itemsWithCnCurrency(t)
	var err error
	deps.ShopCn, err = data.LoadShopCn(tempYAML(t, "shop_cn.yaml", `
- npc_id: 70001
  items:
    - {item_id: 40010, selling_price: 10, pack_count: 5}
    - {item_id: 35, selling_price: 100, enchant_level: 7}
    - {item_id: 20028, selling_price: 2000000000}
`))
	if err != nil {
		t.Fatal(err)
	}
	p, sess := newPlayer(t, deps, 1, "甲")
	p.Str, p.Con = 30, 30
	npcAt(deps, 7200, 70001, "L1Cn", p)
	coins := give(t, deps, p, handler.CnCurrencyItemID, 500)

	handler.HandleNpcAction(sess, request(int32(7200), "buy"), deps)
	buy := func(order, count int32) {
		handler.HandleBuySell(sess, request(int32(7200), byte(0), uint16(1), order, count), deps)
		drain(sess)
	}
	buy(1, 2) // 兩包紅水
	if total(p, 40010) != 10 || coins.Count != 480 {
		t.Fatalf("紅水 %d 天寶幣 %d", total(p, 40010), coins.Count)
	}
	buy(2, 1)
	if it := p.Inv.FindByItemID(35); it == nil || it.EnchantLvl != 7 || coins.Count != 380 {
		t.Fatalf("強化武器 天寶幣 %d", coins.Count)
	}
	for _, bad := range [][2]int32{{3, 1}, {3, 2}, {1, -1}, {0, 1}, {9, 1}, {1, 2_000_000_000}} {
		buy(bad[0], bad[1])
	}
	if coins.Count != 380 || total(p, 40010) != 10 {
		t.Fatalf("不成立的購買不應扣款 %d", coins.Count)
	}

	handler.HandleNpcAction(sess, request(int32(7200), "sell"), deps)
	potions := p.Inv.FindByItemID(40010)
	sell := func(objID, count int32) {
		handler.HandleBuySell(sess, request(int32(7200), byte(1), uint16(1), objID, count), deps)
		drain(sess)
	}
	sell(potions.ObjectID, 4)
	sell(potions.ObjectID, -1)
	sell(999999, 1)
	sell(coins.ObjectID, 1)
	if potions.Count != 6 || total(p, handler.CnCurrencyItemID) != 380+4 {
		t.Fatalf("回收後 紅水 %d 天寶幣 %d", potions.Count, total(p, handler.CnCurrencyItemID))
	}
	sell(potions.ObjectID, 100) // 超過持有量只回收持有量
	if total(p, 40010) != 0 || total(p, handler.CnCurrencyItemID) != 390 {
		t.Fatalf("全數回收 %d", total(p, handler.CnCurrencyItemID))
	}
}

func TestPowerItemShop(t *testing.T) {
	deps := newServerDeps(t)
	var err error
	deps.PowerItems, err = data.LoadPowerItems(tempYAML(t, "power_items.yaml", `
- npc_id: 70002
  items:
    - {item_id: 35, price: 1000, enchant_level: 9, bless: 0, attr_kind: 1, attr_level: 3}
`))
	if err != nil {
		t.Fatal(err)
	}
	p, sess := newPlayer(t, deps, 1, "甲")
	npcAt(deps, 7201, 70002, "L1Merchant", p)
	give(t, deps, p, world.AdenaItemID, 1500)

	handler.HandleNpcAction(sess, request(int32(7201), "poweritem"), deps)
	buy := func(order, qty int32) {
		handler.HandleBuySell(sess, request(int32(7201), byte(12), uint16(1), order, qty), deps)
		drain(sess)
	}
	buy(1, 5)
	buy(2, 1)
	buy(1, 1)
	buy(1, 1) // 金幣不足
	it := p.Inv.FindByItemID(35)
	if it == nil || it.EnchantLvl != 9 || it.AttrEnchantLevel != 3 {
		t.Fatalf("強化物品 %+v", it)
	}
	if total(p, 35) != 1 || total(p, world.AdenaItemID) != 500 {
		t.Fatalf("數量 %d 金幣 %d", total(p, 35), total(p, world.AdenaItemID))
	}
}

func TestPagedTeleport(t *testing.T) {
	deps := newServerDeps(t)
	yaml := "npc_ids: [70003]\ncategories:\n  town:\n"
	for range 23 {
		yaml += "    - {name: 村, x: 33080, y: 33390, map_id: 4, item_id: 40308, price: 100}\n"
	}
	yaml += "  low:\n    - {name: 新手區, x: 32600, y: 32800, map_id: 0, max_level: 10}\n"
	path := filepath.Join(tempYAML(t, "page.yaml", yaml), "page.yaml")
	deps.TeleportPages = must[*data.TeleportPageTable](t)(data.LoadTeleportPageTable(path))

	p, sess := newPlayer(t, deps, 1, "甲")
	p.Level = 50
	npcAt(deps, 7202, 70003, "L1Teleporter", p)
	give(t, deps, p, world.AdenaItemID, 150)
	act := func(action string) {
		handler.HandleNpcAction(sess, request(int32(7202), action), deps)
		drain(sess)
	}
	handler.HandleNpcTalk(sess, request(int32(7202)), deps)
	act("town")
	for _, a := range []string{"up", "dn", "dn", "dn", "up", "del", "nowhere"} {
		act(a)
	}
	if p.TelePage != 1 {
		t.Fatalf("頁碼 %d", p.TelePage)
	}
	act("9") // 第 2 頁第 10 個
	if p.ScrollTPMap != 4 || p.ScrollTPX != 33080 || total(p, world.AdenaItemID) != 50 {
		t.Fatalf("傳送 %d 金幣 %d", p.ScrollTPX, total(p, world.AdenaItemID))
	}
	p.ScrollTPX = 0
	act("town")
	act("0") // 金幣不足
	act("low")
	act("0") // 超過等級上限
	act("5") // 超出清單
	if p.ScrollTPX != 0 || total(p, world.AdenaItemID) != 50 {
		t.Fatal("不成立的傳送不應扣款")
	}
}

func TestFireSmithRefine(t *testing.T) {
	deps := newServerDeps(t)
	p, sess := newPlayer(t, deps, 1, "甲")
	p.Str, p.Con = 35, 35
	npcAt(deps, 7203, 70004, "L1Merchant", p)
	refine := func(npc, item, assist int32) {
		handler.HandlePledgeWatch(sess, request(byte(13), npc, item, assist), deps)
		drain(sess)
	}
	worn := give(t, deps, p, 9, 1)
	worn.EnchantLvl, worn.Equipped = 7, true
	potion := give(t, deps, p, 40010, 1)
	weak := give(t, deps, p, 9, 1)
	sword := give(t, deps, p, 9, 1)
	sword.EnchantLvl = 7
	tear := give(t, deps, p, data.FireSmithTearItemID, 1)
	for _, c := range [][2]int32{{1, sword.ObjectID}, {7203, 999999}, {7203, worn.ObjectID}, {7203, potion.ObjectID}, {7203, weak.ObjectID}} {
		refine(c[0], c[1], 0)
	}
	if total(p, data.FireSmithCrystalItemID) != 0 {
		t.Fatal("不成立的精煉不應給結晶")
	}
	refine(7203, sword.ObjectID, tear.ObjectID)
	if p.Inv.FindByObjectID(sword.ObjectID) != nil || p.Inv.FindByObjectID(tear.ObjectID) != nil {
		t.Fatal("武器與輔助道具應消耗")
	}
	if total(p, data.FireSmithCrystalItemID) <= 30 {
		t.Fatalf("結晶 %d", total(p, data.FireSmithCrystalItemID))
	}
	p.X += 100
	other := give(t, deps, p, 9, 1)
	other.EnchantLvl = 7
	refine(7203, other.ObjectID, 0)
	handler.HandlePledgeWatch(sess, request(byte(14), int32(7203), uint16(1), int32(0), int32(0)), deps)
	if p.Inv.FindByObjectID(other.ObjectID) == nil {
		t.Fatal("離 NPC 太遠不應精煉")
	}
}

// TestFireSmithKeepsItemsWhenCrystalsDoNotFit 結晶放不下時，裝備與輔助道具都必須保留。
func TestFireSmithKeepsItemsWhenCrystalsDoNotFit(t *testing.T) {
	deps := newServerDeps(t)
	p, sess := newPlayer(t, deps, 1, "甲")
	npcAt(deps, 7203, 70004, "L1Merchant", p)

	// 超重：單件精煉
	sword := give(t, deps, p, 9, 1)
	sword.EnchantLvl = 9
	tear := give(t, deps, p, data.FireSmithTearItemID, 1)
	handler.HandlePledgeWatch(sess, request(byte(13), int32(7203), sword.ObjectID, tear.ObjectID), deps)
	if p.Inv.FindByObjectID(sword.ObjectID) == nil || p.Inv.FindByObjectID(tear.ObjectID) == nil {
		t.Fatal("超重時不可消耗裝備或火神之淚")
	}

	// 賣出介面：同一件重複列出只算一次
	p.Str, p.Con = 35, 35
	sell := func(ids ...int32) {
		p.FireSmithNpcObjID = 7203
		values := []any{int32(7203), byte(1), uint16(len(ids))}
		for _, id := range ids {
			values = append(values, id, int32(1))
		}
		handler.HandleBuySell(sess, request(values...), deps)
		drain(sess)
	}
	sell(sword.ObjectID, sword.ObjectID)
	once := total(p, 41246)
	if once <= 0 || p.Inv.FindByObjectID(sword.ObjectID) != nil {
		t.Fatalf("應分解武器並取得結晶 %d", once)
	}

	// 背包滿且沒有結晶堆疊：分解堆疊中的一件不會空出格子時，整批不動
	p.Inv = world.NewInventory()
	stack := give(t, deps, p, 9, 1)
	stack.EnchantLvl, stack.Count = 9, 2
	for p.Inv.Size() < world.MaxInventorySize {
		p.Inv.AddItem(40010, 1, "雜物", 0, 0, false, 1)
	}
	sell(stack.ObjectID)
	if p.Inv.FindByObjectID(stack.ObjectID) == nil || stack.Count != 2 || total(p, 41246) != 0 {
		t.Fatal("放不下結晶時不可消耗裝備")
	}
	// 整件分解會空出格子，可以放入結晶
	stack.Count = 1
	sell(stack.ObjectID)
	if p.Inv.FindByObjectID(stack.ObjectID) != nil || total(p, 41246) != once {
		t.Fatalf("應分解並取得結晶 %d", total(p, 41246))
	}
}

// itemsWithCnCurrency 在道具表補上天寶幣；正式資料沒有這項道具。
func itemsWithCnCurrency(t *testing.T) *data.ItemTable {
	t.Helper()
	raw, err := os.ReadFile("../../data/yaml/etcitem_list.yaml")
	if err != nil {
		t.Fatal(err)
	}
	extra := "\n  - {item_id: 6100, name: 天寶幣, item_type: other, use_type: none, stackable: true, tradeable: true}\n"
	dir := tempYAML(t, "etcitem.yaml", string(raw)+extra)
	items, err := data.LoadItemTable("../../data/yaml/weapon_list.yaml", "../../data/yaml/armor_list.yaml", filepath.Join(dir, "etcitem.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	return items
}
