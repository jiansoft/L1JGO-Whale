package handler

import (
	"strings"
	"testing"

	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/data/datatest"
	gonet "github.com/l1jgo/server/internal/net"
	"github.com/l1jgo/server/internal/net/packet"
	"github.com/l1jgo/server/internal/persist"
	"github.com/l1jgo/server/internal/world"
)

// loadYAML 把內容寫成檔案再用正式的載入函式讀進來。
func loadYAML[T any](t *testing.T, load func(string) (T, error), content string) T {
	t.Helper()
	table, err := load(writeHandlerTestYAML(t, t.TempDir(), "table.yaml", content))
	if err != nil {
		t.Fatal(err)
	}
	return table
}

const craftYAML = `recipes:
  - action: A
    npc_id: 900
    note: 配方甲
    required_level: 40
    required_class: 3
    bonus_item_id: 40010
    bonus_item_count: 2
    items: [{item_id: 1, amount: 2, enchant_lvl: 3}]
    materials: [{item_id: 2, amount: 1, enchant_lvl: 5}]
  - {action: anywhere, npc_id: 0, note: 誰都能做}
`

func TestCraftPages(t *testing.T) {
	deps, p, sess := soloDeps(t)
	deps.ItemMaking = loadYAML(t, data.LoadItemMakingTable, craftYAML)
	smith := &world.NpcInfo{ID: 70, NpcID: 900, MapID: 4, X: 33000, Y: 33000}
	sendCraftItemBlend(sess, p, smith, deps, 0)
	page := sent(sess)
	for _, want := range []string{"+3 ", "+5 ", "(2)"} {
		if !anyContains(page, packet.S_OPCODE_HYPERTEXT, []byte(want)) {
			t.Errorf("配方頁沒有 %q", want)
		}
	}
	handleRequestCraft(sess, p, smith, deps)
	if !anyContains(sent(sess), packet.S_OPCODE_HYPERTEXT, []byte("smithitem1")) {
		t.Error("沒有配方清單")
	}
	if craftRecipeFor(deps, 901, "A") != nil {
		t.Error("別的 NPC 不能做他的配方")
	}
	if craftRecipeFor(deps, 901, "anywhere") == nil {
		t.Error("不限 NPC 的配方誰都能做")
	}
}

func TestCraftAmount(t *testing.T) {
	deps, p, sess := soloDeps(t)
	c := &calls{}
	deps.ItemMaking, deps.Craft = loadYAML(t, data.LoadItemMakingTable, craftYAML), craftSpy{c}
	deps.World.AddNpc(&world.NpcInfo{ID: 70, NpcID: 900, MapID: 4, X: 33000, Y: 33000})
	ask := func(npc int32, pending, typed string) {
		p.PendingCraftAction = pending
		HandleHypertextInputResult(sess, wire(npc, int32(3), byte(0), typed), deps)
	}
	ask(70, "A", "")
	c.expect(t, "記住的配方", "製作 A 3")
	ask(70, "x", "A")
	c.expect(t, "客戶端送回的配方", "製作 A 3")
	ask(70, "x", "y")
	ask(71, "A", "")
	c.expect(t, "沒有這個配方或 NPC")
}

// NPC 動作依序找：傳送、變身、任務、升級、配方。
func TestNpcActionTables(t *testing.T) {
	deps, p, sess := soloDeps(t)
	c := &calls{}
	deps.Craft, deps.NpcSvc, deps.Quest = craftSpy{c}, npcSvcSpy{calls: c}, questSpy{c}
	deps.Warehouse, deps.Shops = warehouseSpy{calls: c}, loadYAML(t, data.LoadShopTable, "shops: []")
	deps.Teleports, _ = data.LoadTeleportTable("../../data/yaml/teleport_list.yaml")
	deps.NpcServices, _ = data.LoadNpcServiceTable("../../data/yaml/npc_services.yaml")
	deps.ItemMaking = loadYAML(t, data.LoadItemMakingTable, craftYAML)
	deps.ItemUpgrades = loadYAML(t, data.LoadItemUpgradeTable, "upgrades:\n  - {id: 1, npc_id: 900, action_id: up}\n")
	npc := &world.NpcInfo{ID: 70, NpcID: 900, MapID: 4, X: 33000, Y: 33000}
	deps.World.AddNpc(npc)
	p.ClanID = 5
	for action, want := range map[string]string{
		"skeleton nbmorph": "變身", "quest": "任務", "up": "升級", "anywhere": "製作", "history": "倉庫紀錄",
	} {
		HandleNpcAction(sess, npcActionReader(70, action), deps)
		c.expect(t, action, want)
	}
	HandleNpcAction(sess, npcActionReader(70, "A"), deps)
	if p.PendingCraftKey != "A" {
		t.Error("選了配方要記住")
	}
	sent(sess)
	npc.NpcID, deps.Race = 70041, raceSpy{}
	HandleNpcAction(sess, npcActionReader(70, "status"), deps)
	if !anyContains(sent(sess), packet.S_OPCODE_HYPERTEXT, []byte("RUNNER")) {
		t.Error("賽跑管理員沒有顯示選手")
	}
}

type questSpy struct{ *calls }

func (s questSpy) ExecuteQuestAction(_ *gonet.Session, _ *world.PlayerInfo, _, _ int32, action string) bool {
	if action != "quest" {
		return false
	}
	s.add("任務")
	return true
}

func TestShopLists(t *testing.T) {
	deps, _, sess := soloDeps(t)
	deps.Shops = loadYAML(t, data.LoadShopTable, `shops:
  - npc_id: 900
    items: [{item_id: 999999, selling_price: 10, purchasing_price: 5}]
`)
	if deps.Shops.Get(900) == nil {
		t.Fatal("商店沒有讀到")
	}
	handleShopBuy(sess, 900, 70, deps)
	if !anyContains(sent(sess), packet.S_OPCODE_SELL_LIST, []byte("item#999999")) {
		t.Error("道具表沒有的商品要顯示編號")
	}
	stranger := builderSession(t, 99)
	handleShopSell(stranger, 900, 70, deps)
	if !anyContains(sent(stranger), packet.S_OPCODE_HYPERTEXT, []byte("nosell")) {
		t.Error("不在世界裡的人不能賣東西")
	}
	HandleBuySell(sess, wire(int32(70), byte(0), uint16(1)), deps) // 不是 NPC
	deps.World.AddNpc(&world.NpcInfo{ID: 71, NpcID: 901, MapID: 4, X: 33000, Y: 33000})
	HandleBuySell(sess, wire(int32(71), byte(0), uint16(1)), deps) // 沒有開店的 NPC
	if len(sent(sess)) != 0 {
		t.Error("沒有商店不能買東西")
	}
}

func TestPrivateShopRules(t *testing.T) {
	deps, p, sess := soloDeps(t)
	c := &calls{}
	deps.PrivShop = privShopSpy{calls: c}
	sword := p.Inv.AddItem(1, 1, "劍", 1, 1, false, 1)
	open := func(sellPrice, buyPrice int32) {
		openPrivateShop(sess, wire(uint16(1), sword.ObjectID, sellPrice, int32(1), uint16(1), sword.ObjectID, buyPrice, int32(1)), p, deps)
	}
	open(5, 5)
	c.expect(t, "一般擺攤", "擺攤 1 1")
	open(5, 0)
	c.expect(t, "收購價是 0 不收", "擺攤 1 0")
	sword.Bless = 129
	open(5, 5)
	c.expect(t, "封印的不能賣", "不能交易")
	bound := &world.InvItem{}
	for id := int32(40000); id < 50000 && bound.ItemID == 0; id++ {
		if info := deps.Items.Get(id); info != nil && !info.Tradeable {
			bound.ItemID = id
		}
	}
	if bound.ItemID == 0 || validateShopItem(sess, bound, p, deps) {
		t.Errorf("不能交易的道具 %d 擺攤成功", bound.ItemID)
	}
}

type privShopSpy struct {
	PrivateShopManager
	*calls
}

func (s privShopSpy) SetupShop(_ *world.PlayerInfo, sell []*world.PrivateShopSell, buy []*world.PrivateShopBuy, _ []byte) {
	s.add("擺攤 " + Itoa(int32(len(sell))) + " " + Itoa(int32(len(buy))))
}
func (s privShopSpy) CancelShopNotTradable(*world.PlayerInfo) { s.add("不能交易") }

// 賣完、已經不在身上的商品不列出。
func TestPrivateShopListsSkipGoneItems(t *testing.T) {
	deps, viewer, sess := soloDeps(t)
	owner := joinWorld(t, deps, 2, "乙")
	owner.PrivateShop = true
	sendPrivateShopSellList(sess, viewer, owner, deps)
	empty := sent(sess)[0]
	sword := owner.Inv.AddItem(1, 1, "SWORD", 1, 1, false, 1)
	mine := viewer.Inv.AddItem(1, 1, "SWORD", 1, 1, false, 1)
	owner.ShopSellList = []*world.PrivateShopSell{{ItemObjectID: 12345, SellTotal: 1}, {ItemObjectID: sword.ObjectID, SellTotal: 1, SoldCount: 1}}
	owner.ShopBuyList = []*world.PrivateShopBuy{{ItemObjectID: 12345, BuyTotal: 1}, {ItemObjectID: sword.ObjectID, ItemID: 1, BuyTotal: 1, BoughtCount: 1}}
	sendPrivateShopSellList(sess, viewer, owner, deps)
	sendPrivateShopBuyList(sess, viewer, owner, deps)
	for _, pkt := range sent(sess) {
		if strings.Contains(string(pkt), "SWORD") || strings.Contains(string(pkt), string(d32(mine.ObjectID))) {
			t.Errorf("列出了賣完的商品：%v（沒有商品時是 %v）", pkt, empty)
		}
	}
}

func TestRefineCrystals(t *testing.T) {
	deps, p, sess := soloDeps(t)
	deps.FireCrystals = loadYAML(t, data.LoadFireCrystalTable, "items:\n  - {item_id: 1, enchant_levels: [4, 0]}\n")
	if deps.FireCrystals.Get(1) == nil {
		t.Fatal("結晶表沒有讀到")
	}
	base := deps.Items.Get(1)
	if base == nil {
		t.Fatal("道具表沒有 1")
	}
	for name, tt := range map[string]struct {
		item *world.InvItem
		want int32
	}{
		"一般":         {&world.InvItem{ItemID: 1, Bless: 1}, 4},
		"祝福但沒有對應的編號": {&world.InvItem{ItemID: 1, Bless: 0}, 4},
		"詛咒但沒有對應的編號": {&world.InvItem{ItemID: 1, Bless: 2}, 4},
		"強化到沒有結晶":    {&world.InvItem{ItemID: 1, Bless: 1, EnchantLvl: 1}, 0},
		"表裡沒有的裝備":    {&world.InvItem{ItemID: 2, Bless: 1}, 0},
		"雜物":         {&world.InvItem{ItemID: 40010, Bless: 1}, 0},
	} {
		if got := refineCrystals(tt.item, deps); got != tt.want {
			t.Errorf("%s：%d 個結晶，應該是 %d", name, got, tt.want)
		}
	}
	junk := p.Inv.AddItem(40010, 1, "藥水", 1, 1, true, 1)
	handleFireSmithSell(sess, wire(junk.ObjectID, int32(1)), 1, p, 70, deps) // 沒有接 NPC 服務；換不到結晶就不會叫到它
	if p.Inv.FindByObjectID(junk.ObjectID) == nil {
		t.Error("不能精煉的東西被收走")
	}
}

func TestSpellShopEdges(t *testing.T) {
	deps, p, sess := soloDeps(t)
	deps.Skills, _ = data.LoadSkillTable("../../data/yaml/skill_list.yaml")
	p.ClassType, p.Level = 3, 50
	openSpellShop(sess, deps)
	if len(sent(sess)) == 0 {
		t.Fatal("法師應該有魔法可以學")
	}
	all := getAvailableSpells(p, deps)
	for _, sk := range all {
		p.KnownSpells = append(p.KnownSpells, sk.SkillID)
	}
	if got := getAvailableSpells(p, deps); len(got) != 0 {
		t.Errorf("都學會了還列出 %d 個", len(got))
	}
	openSpellShop(sess, deps)
	if len(sent(sess)) != 0 {
		t.Error("沒有可以學的就不開視窗")
	}
	p.Level = 1
	tiers := deps.Scripting.GetSpellTiers(3)
	if _, ok := getSpellCost(&data.SkillInfo{SkillLevel: tiers[len(tiers)-1].MinSkillLevel}, tiers, 1); ok {
		t.Error("等級不夠不能學")
	}
	if p.ClassType = 6; len(deps.Scripting.GetSpellTiers(6)) == 0 && getAvailableSpells(p, deps) != nil {
		t.Error("商店沒有賣這個職業的魔法")
	}
}

func TestExpRecovery(t *testing.T) {
	deps, p, sess := soloDeps(t)
	c := &calls{}
	p.ExpRes = 1
	handleExpRecoveryRequest(sess, p, deps)
	if p.PendingYesNoType != msgExpRecoverConfirm || !hasHandlerOpcode(sent(sess), packet.S_OPCODE_YES_NO) {
		t.Error("沒有詢問要不要付費")
	}
	deps.NpcSvc = npcSvcSpy{calls: c, refuse: true}
	handleExpRecoveryYesNo(sess, p, true, deps)
	if !hasHandlerServerMessage(sent(sess), msgNotEnoughAdena) || p.ExpRes != 1 {
		t.Error("錢不夠要提示，而且保留機會")
	}
	deps.NpcSvc = npcSvcSpy{calls: c}
	handleExpRecoveryYesNo(sess, p, true, deps)
	if p.ExpRes != 0 {
		t.Error("付費後要用掉這次機會")
	}
	c.expect(t, "扣款", "扣款", "扣款")
}

func TestHousekeeperEdges(t *testing.T) {
	auction := newAuctionStub()
	deps, _, leader, clan := newSellHouseTestDeps(t, auction)
	leader.Session = builderSession(t, 1)
	sess := leader.Session
	deps.NpcActions, _ = data.LoadNpcActionTable("../../data/yaml/npc_action_list.yaml")
	npcs, err := datatest.Npcs()
	if err != nil {
		t.Fatal(err)
	}
	if deps.Npcs = npcs; keeperName(1, deps) != "" {
		t.Error("沒有這個管家")
	}
	if area := houseArea(&data.HouseLocation{X1: 10, X2: 1, Y1: 1, Y2: 5}); area != 0 {
		t.Errorf("座標顛倒的面積 = %d", area)
	}
	for _, home := range [][2]int32{{50626, 524289}, {50527, 262145}} { // 後面接著用第二間，順序不能變
		keeper, houseID := home[0], home[1]
		clan.HasHouse = houseID
		deps.Houses = houseTable(t, houseID, keeper)
		handleHouseUpgrade(sess, leader, 1, keeper, deps)
		if !hasHandlerServerMessage(sent(sess), 189) {
			t.Errorf("管家 %d：沒有地下室的小屋不能買", keeper)
		}
	}
	handleHouseHall(sess, leader, 50527, deps)
	if !hasHandlerServerMessage(sent(sess), 1098) {
		t.Error("沒有地下室要提示")
	}
	clan.HasHouse = 99 // 不屬於任何城鎮
	deps.Houses = houseTable(t, 99, 50527)
	if !handleHouseTeleport(sess, leader, 50527, "tel0", deps) || leader.X != 0 {
		t.Error("沒有傳送點的小屋不能傳送")
	}
	deps.Houses = loadYAML(t, data.LoadHouseTable, "houses:\n  - {house_id: 99, keeper_id: 50527, basement_map_id: 3000}\n")
	if !handleHouseHall(sess, leader, 50527, deps) || len(sent(sess)) != 0 {
		t.Error("沒有接資料庫時安靜略過")
	}
	handleHousekeeperTalk(sess, leader, 1, 50527, deps)
}

func houseTable(t *testing.T, houseID, keeper int32) *data.HouseTable {
	t.Helper()
	return loadYAML(t, data.LoadHouseTable, "houses:\n  - {house_id: "+Itoa(houseID)+", keeper_id: "+Itoa(keeper)+"}\n")
}

func TestTownHouseRanges(t *testing.T) {
	for npc, want := range map[[2]int32][2]int32{
		{33421, 32823}: {262145, 262189}, {33585, 33235}: {327681, 327691}, {33959, 33253}: {458753, 458819},
		{32611, 32775}: {524289, 524294}, {1, 1}: {0, 0},
	} {
		if lo, hi := TownHouseRange(npc[0], npc[1]); [2]int32{lo, hi} != want {
			t.Errorf("%v → %d %d", npc, lo, hi)
		}
	}
}

// 輸入價格的期間小屋被別處上架，或上架時資料庫拒絕，都不能當成成功。
func TestSellHouseRaces(t *testing.T) {
	auction := newAuctionStub()
	deps, _, leader, clan := newSellHouseTestDeps(t, auction)
	sell := func() {
		leader.PendingSellHouseID = clan.HasHouse
		HandleSellHouseAmount(builderSession(t, 9), wire(int32(1), int32(200_000), byte(0), ""), leader, deps)
	}
	auction.entries[clan.HasHouse] = &persist.AuctionEntry{HouseID: clan.HasHouse}
	sell()
	delete(auction.entries, clan.HasHouse)
	deps.Auction = rejectSale{auction}
	sell()
	if auction.createdN != 0 {
		t.Errorf("上架了 %d 次", auction.createdN)
	}
}

type rejectSale struct{ *auctionStub }

func (rejectSale) CreateSale(*persist.AuctionEntry) bool { return false }

func TestRepairNeedsWeaponAndMoney(t *testing.T) {
	deps, p, sess := soloDeps(t)
	c := &calls{}
	deps.NpcSvc = npcSvcSpy{calls: c, refuse: true}
	deps.World.AddNpc(&world.NpcInfo{ID: 70, NpcID: 900, MapID: 4, X: 33000, Y: 33000})
	junk := p.Inv.AddItem(40010, 1, "藥水", 1, 1, false, 1)
	junk.Durability = 2
	HandleSelectList(sess, wire(junk.ObjectID, int32(70)), deps)
	c.expect(t, "不是武器")
	sword := p.Inv.AddItem(1, 1, "劍", 1, 1, false, 1)
	sword.Durability = 2
	HandleSelectList(sess, wire(sword.ObjectID, int32(70)), deps)
	c.expect(t, "武器", "修理")
}

func TestInnRentalIgnoresOtherNpcs(t *testing.T) {
	deps, p, sess := soloDeps(t)
	deps.World.AddNpc(&world.NpcInfo{ID: 70, NpcID: 900, MapID: 4, X: 33000, Y: 33000})
	p.PendingInnNpcObjID = 70
	HandleHypertextInputResult(sess, wire(int32(70), int32(1), byte(0), ""), deps)
	handleInnEnter(sess, p, 900, deps)
	if p.PendingInnNpcObjID != 0 || len(sent(sess)) != 0 {
		t.Error("不是旅館的 NPC 不能租房間")
	}
}

func TestTeleportPages(t *testing.T) {
	deps, p, sess := soloDeps(t)
	c := &calls{}
	deps.NpcSvc = npcSvcSpy{calls: c, refuse: true}
	deps.TeleportPages = loadYAML(t, data.LoadTeleportPageTable, "npc_ids: [900]\n")
	handlePagedTeleportTalk(sess, p, 70, deps)
	showTelePage(sess, p, 70, deps)
	if len(sent(sess)) != 0 {
		t.Error("沒有目的地就不開視窗")
	}
	deps.TeleportPages = loadYAML(t, data.LoadTeleportPageTable, "npc_ids: [900]\ncategories:\n  a: [{name: TOWN, x: 1, y: 1, map_id: 4, item_id: 40308, price: 10}]\n")
	joinWorld(t, deps, 2, "乙")
	deps.World.Parties.CreateParty(1, 2, 0)
	p.PartyID = 1
	p.TeleCategory = "a"
	showTelePage(sess, p, 70, deps)
	if !anyContains(sent(sess), packet.S_OPCODE_HYPERTEXT, []byte(":2 (")) {
		t.Error("沒有顯示隊伍人數")
	}
	p.Inv.AddItem(world.AdenaItemID, 100, "金幣", 1, 0, true, 1)
	executeTeleportPage(sess, p, &deps.TeleportPages.GetCategory("a")[0], deps)
	if c.expect(t, "扣款失敗", "扣款"); p.TeleCategory != "a" {
		t.Error("扣款失敗不能傳送")
	}
	deps.NpcActions = loadYAML(t, data.LoadNpcActionTable, "actions:\n  - {npc_id: 900, teleport_urla: URLA}\n")
	deps.TeleportHtml = loadYAML(t, data.LoadTeleportHtmlTable, "html_data:\n  - {npc_id: 901, action_name: teleportURL, html_id: PRICES, data: [\"77\"]}\n")
	handleTeleportURLGeneric(sess, 901, 70, "teleportURL", deps)
	if !anyContains(sent(sess), packet.S_OPCODE_HYPERTEXT, []byte("PRICES")) {
		t.Error("沒有打開價目頁")
	}
	handleTeleportURLGeneric(sess, 900, 70, "teleportURLA", deps)
	if !anyContains(sent(sess), packet.S_OPCODE_HYPERTEXT, []byte("URLA")) {
		t.Error("沒有打開第二頁")
	}
}
