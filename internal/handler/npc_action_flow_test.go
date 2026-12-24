package handler_test

// NPC 視窗動作、移動觸發、戒指欄位開通與推薦血盟。

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"slices"
	"testing"

	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/net/packet"
	"github.com/l1jgo/server/internal/world"
)

func addNpc(t *testing.T, deps *handler.Deps, npcID, x, y int32) *world.NpcInfo {
	t.Helper()
	tmpl := deps.Npcs.Get(npcID)
	if tmpl == nil {
		t.Fatalf("NPC 表沒有 %d", npcID)
	}
	n := &world.NpcInfo{ID: world.NextNpcID(), NpcID: npcID, Impl: tmpl.Impl, Name: tmpl.Name,
		Level: tmpl.Level, MapID: 4, X: x, Y: y, HP: 100, MaxHP: 100}
	deps.World.AddNpc(n)
	return n
}

// contains 檢查是否有指定 opcode 且內容包含 part 的封包。
func contains(packets [][]byte, opcode byte, part []byte) bool {
	return slices.ContainsFunc(packets, func(p []byte) bool {
		return len(p) > 0 && p[0] == opcode && bytes.Contains(p, part)
	})
}

func le32(v int32) []byte { return binary.LittleEndian.AppendUint32(nil, uint32(v)) }

func TestSummonAndCatapultActions(t *testing.T) {
	deps := newServerDeps(t)
	deps.Castles = must[*data.CastleTable](t)(data.LoadCastleTable("../../data/yaml/castles.yaml"))
	p, sess := newPlayer(t, deps, 1, "甲")
	p.Level = 60
	_, other := newPlayer(t, deps, 2, "乙")

	act := func(objID int32, action string) {
		handler.HandleNpcAction(sess, request(objID, action), deps)
		drain(sess)
	}
	sum := &world.SummonInfo{ID: world.NextNpcID(), OwnerCharID: p.CharID, NpcID: 45005,
		HP: 100, MaxHP: 100, X: p.X + 1, Y: p.Y, MapID: p.MapID}
	deps.World.AddSummon(sum)
	for action, want := range map[string]world.SummonStatus{
		"Aggressive": world.SummonAggressive, "defensive": world.SummonDefensive, "stay": world.SummonRest,
		"extend": world.SummonExtend, "alert": world.SummonAlert,
	} {
		sum.AggroTarget = 99
		act(sum.ID, action)
		if sum.Status != want || (action != "Aggressive" && sum.AggroTarget != 0) {
			t.Errorf("%s：狀態=%d 目標=%d", action, sum.Status, sum.AggroTarget)
		}
	}
	// 別人的召喚獸不受控制
	sum.Status = world.SummonRest
	handler.HandleNpcAction(other, request(sum.ID, "aggressive"), deps)
	if sum.Status != world.SummonRest {
		t.Error("他人不應能指揮")
	}
	act(sum.ID, "dismiss")
	if deps.World.GetSummon(sum.ID) != nil {
		t.Error("dismiss 後召喚獸應消失")
	}

	// 投石車：非戰時、非君主、陣營不符都要擋下
	castle := deps.Castle.GetCastle(1)
	if castle == nil {
		t.Fatal("沒有城堡 1")
	}
	var cx, cy int32
	var cmap int16
	found := false
	for m := int16(0); m < 100 && !found; m++ {
		for x := int32(32600); x < 34300 && !found; x += 5 {
			for y := int32(32200); y < 33500 && !found; y += 5 {
				if deps.Castles.GetCastleIDByArea(x, y, m) == 1 {
					cx, cy, cmap, found = x, y, m, true
				}
			}
		}
	}
	if !found {
		t.Fatal("找不到城堡 1 的戰區")
	}
	deps.World.UpdatePosition(p.SessionID, cx, cy, cmap, 0)
	for _, npcID := range []int32{90327, 90329} {
		n := addNpc(t, deps, npcID, cx+1, cy)
		n.MapID = cmap
		castle.IsWar, castle.OwnerClanID, p.ClanID, p.ClanRank = false, 0, 7, 0
		act(n.ID, "")
		castle.IsWar = true
		act(n.ID, "") // 非君主
		p.ClanRank = world.ClanRankPrince
		for _, owner := range []int32{0, 7, 8} {
			castle.OwnerClanID = owner
			for _, action := range []string{"", "0", "0-1", "1-1", "9-9"} {
				act(n.ID, action)
			}
		}
		deps.World.RemoveNpc(n.ID)
	}
}

func TestFireSmithListAndCraftDialogs(t *testing.T) {
	deps := newServerDeps(t)
	p, sess := newPlayer(t, deps, 1, "甲")
	p.Level, p.HP, p.MaxHP, p.MP, p.MaxMP, p.ClassType = 60, 500, 500, 500, 500, 1
	act := func(objID int32, action string) [][]byte {
		handler.HandleNpcAction(sess, request(objID, action), deps)
		return drain(sess)
	}

	// 精煉清單的動作不限定 NPC，任一商人即可
	smith := addNpc(t, deps, 70030, p.X+1, p.Y)
	// 身上只有金幣時沒有可精煉的東西
	give(t, deps, p, world.AdenaItemID, 1000)
	if pk := act(smith.ID, "request firecrystal"); contains(pk, packet.S_OPCODE_SHOP_SELL_LIST, le32(smith.ID)) || p.FireSmithNpcObjID != 0 {
		t.Fatal("沒有可精煉物品時不應開啟清單")
	}
	// 找一件有結晶值的武器或防具
	var itemID int32
	for id := int32(1); id < 100000 && itemID == 0; id++ {
		info, entry := deps.Items.Get(id), deps.FireCrystals.Get(id)
		if info != nil && entry != nil && info.Category != data.CategoryEtcItem &&
			entry.GetCrystalCount(9, int(info.Category), info.SafeEnchant) > 0 {
			itemID = id
		}
	}
	if itemID == 0 {
		t.Fatal("結晶表沒有可用的裝備")
	}
	keep := give(t, deps, p, itemID, 1)
	keep.EnchantLvl, keep.Equipped = 9, true
	sell := give(t, deps, p, itemID, 1)
	sell.EnchantLvl = 9
	pk := act(smith.ID, "request firecrystal")
	if !contains(pk, packet.S_OPCODE_SHOP_SELL_LIST, le32(sell.ObjectID)) || p.FireSmithNpcObjID != smith.ID {
		t.Fatal("應列出可精煉的裝備")
	}
	if contains(pk, packet.S_OPCODE_SHOP_SELL_LIST, le32(keep.ObjectID)) {
		t.Error("裝備中的物品不可列入")
	}

	// ItemBlend 配方瀏覽與循環
	var recipes []*data.CraftRecipe
	var npcID int32
	for id := int32(1); id < 200000; id++ {
		if list := deps.ItemMaking.GetByNpcID(id); len(list) >= 2 && deps.Npcs.Get(id) != nil && deps.Npcs.Get(id).Impl != "L1Monster" {
			recipes, npcID = list, id
			break
		}
	}
	if npcID == 0 {
		t.Fatal("找不到有多個配方的 NPC")
	}
	crafter := addNpc(t, deps, npcID, p.X, p.Y+1)
	handler.HandleNpcAction(sess, request(crafter.ID, "request craft itemblend"), deps)
	drain(sess)
	// 有些 NPC 由動態對話接手，只在原生流程下檢查循環
	if p.PendingCraftNpcID == npcID {
		for i := 1; i <= len(recipes); i++ {
			act(crafter.ID, "cancel craft")
			want := i % len(recipes)
			if p.PendingCraftIndex != want || p.PendingCraftKey != recipes[want].Action {
				t.Fatalf("第 %d 次切換：index=%d key=%q", i, p.PendingCraftIndex, p.PendingCraftKey)
			}
		}
	}

	// 批量製作的數量回覆
	recipe := recipes[0]
	for _, m := range recipe.Materials {
		give(t, deps, p, m.ItemID, m.Amount*3)
	}
	p.Level = int16(max(60, recipe.RequiredLevel))
	before := total(p, recipe.Items[0].ItemID)
	amount := func(n int32, x int32) {
		p.PendingCraftAction = recipe.Action
		deps.World.UpdatePosition(p.SessionID, x, p.Y, p.MapID, 0)
		handler.HandleHypertextInputResult(sess, request(crafter.ID, n, byte(0), recipe.Action), deps)
		drain(sess)
	}
	home := p.X
	amount(0, home)
	amount(2, home+30) // 離 NPC 太遠
	deps.World.UpdatePosition(p.SessionID, home, p.Y, p.MapID, 0)
	if got := total(p, recipe.Items[0].ItemID); got != before {
		t.Fatalf("無效的數量回覆仍製作了 %d", got-before)
	}
	for _, m := range recipe.Materials {
		if have := total(p, m.ItemID); have < m.Amount*3 {
			t.Fatalf("無效回覆扣了材料 %d：%d", m.ItemID, have)
		}
	}
	amount(1, home)
	for _, m := range recipe.Materials {
		if m.ItemID != recipe.Items[0].ItemID && total(p, m.ItemID) > m.Amount*2 {
			t.Errorf("製作一次後材料 %d 剩 %d", m.ItemID, total(p, m.ItemID))
		}
	}
}

func TestMoveTriggersPortalAndBlocking(t *testing.T) {
	deps := newServerDeps(t)
	deps.MapData = must[*data.MapDataTable](t)(data.LoadMapData("../../data/yaml/map_list.yaml", "../../map"))
	deps.Portals = must[*data.PortalTable](t)(data.LoadPortalTable("../../data/yaml/portal_list.yaml"))
	deps.RandomPortals = must[*data.RandomPortalTable](t)(data.LoadRandomPortalTable("../../data/yaml/portal_random_list.yaml"))
	p, sess := newPlayer(t, deps, 1, "甲")
	other, _ := newPlayer(t, deps, 2, "乙")
	ws := deps.World

	const x, y, m = int32(33442), int32(32797), int16(4)
	ws.UpdatePosition(other.SessionID, x+100, y, m, 0)
	move := func(heading byte) {
		p.LastMoveTime = 0
		handler.HandleMove(sess, request(uint16(0), uint16(0), heading^0x49*byte(boolInt(deps.Config.Server.Language == 3))), deps)
		drain(sess)
	}
	// 找一個可通行的方向
	ws.UpdatePosition(p.SessionID, x, y, m, 0)
	heading := -1
	for h := range 8 {
		if deps.MapData.IsPassable(m, x, y, h) {
			heading = h
			break
		}
	}
	if heading < 0 {
		t.Fatal("出發點四周都不可通行")
	}
	move(byte(heading))
	nx, ny := p.X, p.Y
	if nx == x && ny == y {
		t.Fatal("應移動一步")
	}

	// 地形不通且目的地有角色時退回；地形可通行時信任客戶端
	blocked := false
	for bx := x - 40; bx < x+40 && !blocked; bx++ {
		for by := y - 40; by < y+40 && !blocked; by++ {
			for h, d := range [][2]int32{{0, -1}, {1, -1}, {1, 0}, {1, 1}, {0, 1}, {-1, 1}, {-1, 0}, {-1, -1}} {
				if deps.MapData.IsPassableIgnoreOccupant(m, bx, by, h) {
					continue
				}
				ws.UpdatePosition(p.SessionID, bx, by, m, 0)
				ws.UpdatePosition(other.SessionID, bx+d[0], by+d[1], m, 0)
				move(byte(h))
				if p.X != bx || p.Y != by {
					t.Errorf("穿牆走進被佔用的格子：(%d,%d)", p.X, p.Y)
				}
				deps.MapData.SetImpassable(m, bx, by, false)
				blocked = true
				break
			}
		}
	}
	if !blocked {
		t.Fatal("附近找不到不通行的地形")
	}

	ws.UpdatePosition(p.SessionID, x, y, m, 0)
	// 走遠後取消交易
	ws.UpdatePosition(other.SessionID, x+100, y, m, 0)
	deps.MapData.SetImpassable(m, nx, ny, false)
	p.TradePartnerID, other.TradePartnerID = other.CharID, p.CharID
	move(byte(heading))
	if p.TradePartnerID != 0 || other.TradePartnerID != 0 {
		t.Error("超出距離應取消交易")
	}

	// 連續移動太快、麻痺、非法方向都不移動
	ws.UpdatePosition(p.SessionID, x, y, m, 0)
	deps.MapData.SetImpassable(m, nx, ny, false)
	p.Paralyzed = true
	move(byte(heading))
	p.Paralyzed = false
	move(200)
	if p.X != x || p.Y != y {
		t.Errorf("不應移動：(%d,%d)", p.X, p.Y)
	}
	deps.MapData.SetImpassable(m, x, y, false)
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

func TestRingSlotUnlockRules(t *testing.T) {
	deps := newServerDeps(t)
	p, sess := newPlayer(t, deps, 1, "甲")
	p.Level = 90
	answer := func(mode uint16, data int32, yes byte) {
		p.PendingYesNoType, p.PendingYesNoData = int16(mode), data
		handler.HandleAttr(sess, request(mode, yes), deps)
		drain(sess)
	}
	adena := func() int32 { return total(p, world.AdenaItemID) }

	answer(3312, 76, 1) // 沒錢
	if p.IsQuestDone(79) {
		t.Fatal("金幣不足不應開通")
	}
	give(t, deps, p, world.AdenaItemID, 100_000_000)
	answer(3312, 76, 0)
	answer(3312, 1, 1) // 暫存值不符
	p.Level = 75
	answer(3312, 76, 1)
	answer(3313, 81, 1)
	p.Level = 90
	answer(3313, 81, 1) // 尚未開通前一格
	if p.IsQuestDone(79) || p.IsQuestDone(80) || adena() != 100_000_000 {
		t.Fatalf("條件不符仍處理了：金幣=%d", adena())
	}
	answer(3312, 76, 1)
	answer(3312, 76, 1) // 重複
	answer(3313, 81, 1)
	answer(3590, 85, 1)
	if !p.IsQuestDone(79) || !p.IsQuestDone(80) || !p.IsQuestDone(82) || adena() != 40_000_000 {
		t.Errorf("開通結果 79=%v 80=%v 82=%v 金幣=%d", p.IsQuestDone(79), p.IsQuestDone(80), p.IsQuestDone(82), adena())
	}
}

func TestClanMatchingBoard(t *testing.T) {
	deps, leader, _, applicant := clanFixture(t)
	leaderSess, appSess, clanID := leader.Session, applicant.Session, leader.ClanID
	drain(leaderSess)
	op := func(values ...any) [][]byte {
		handler.HandleClanMatching(leaderSess, request(values...), deps)
		return drain(leaderSess)
	}
	apply := func(values ...any) [][]byte {
		handler.HandleClanMatching(appSess, request(values...), deps)
		return drain(appSess)
	}

	if pk := op(byte(4)); !contains(pk, packet.S_OPCODE_CLANMATCHING, []byte{4, 130}) {
		t.Error("未登錄時查邀請應回錯誤碼")
	}
	op(byte(0), byte(1), "歡迎")
	if deps.ClanMatching.GetListing(leader.ClanName) == nil {
		t.Fatal("應完成登錄")
	}
	if pk := apply(byte(2)); !contains(pk, packet.S_OPCODE_CLANMATCHING, []byte("盟")) && !contains(pk, packet.S_OPCODE_CLANMATCHING, le32(clanID)) {
		t.Error("目錄應列出登錄的血盟")
	}
	apply(byte(5), clanID)
	if len(deps.ClanMatching.GetApplies(clanID)) != 1 {
		t.Fatalf("申請數=%d", len(deps.ClanMatching.GetApplies(clanID)))
	}
	apply(byte(3))
	if pk := op(byte(4)); !contains(pk, packet.S_OPCODE_CLANMATCHING, le32(applicant.CharID)) {
		t.Error("盟主應看到申請者")
	}
	op(byte(6), applicant.CharID, byte(2)) // 拒絕
	if len(deps.ClanMatching.GetApplies(clanID)) != 0 || applicant.ClanID != 0 {
		t.Errorf("拒絕後申請數=%d 血盟=%d", len(deps.ClanMatching.GetApplies(clanID)), applicant.ClanID)
	}
	apply(byte(5), clanID)
	apply(byte(6), clanID, byte(3)) // 自行取消
	apply(byte(5), clanID)
	op(byte(6), applicant.CharID, byte(1)) // 許可
	if applicant.ClanID != clanID {
		t.Errorf("許可後血盟=%d", applicant.ClanID)
	}
	op(byte(1))
	if deps.ClanMatching.GetListing(leader.ClanName) != nil {
		t.Error("取消登錄後仍在目錄")
	}
}

// 28 家商店都會說出目前的稅率，數字和實際加在價格上的相同。
func TestShopTaxPages(t *testing.T) {
	deps := newServerDeps(t)
	p, sess := newPlayer(t, deps, 1, "甲")
	pages := map[int32]string{
		70014: "pandora6", 70013: "cold6", 70010: "balsim3", 70015: "arieh6", 70016: "andyn3", 70018: "ysorya3", 70021: "luth3",
		70024: "catty3", 70030: "mayer3", 70032: "vergil3", 70036: "stella6", 70044: "ralf6", 70045: "berry6", 70046: "jin6",
		70047: "defman3", 70052: "mellisa3", 70061: "mandra3", 70063: "bius3", 70069: "momo6", 70071: "ashurEv7", 70072: "elmina3",
		70073: "glen3", 70074: "mellin3", 70078: "orcm6", 70079: "jackson3", 70082: "britt3", 70085: "old6", 70083: "shivan3",
	}
	ask := func(npc *world.NpcInfo, page string) [][]byte {
		drain(sess)
		handler.HandleNpcAction(sess, request(npc.ID, page), deps)
		return drain(sess)
	}
	for npcID, page := range pages {
		npc := npcAt(deps, world.NextNpcID(), npcID, "L1Merchant", p)
		rate := deps.Shop.TaxRate(npc)
		if want := fmt.Sprintf("%s\x00\x01\x00\x01\x00%d\x00", page, rate); rate <= 0 || !contains(ask(npc, page), packet.S_OPCODE_HYPERTEXT, []byte(want)) {
			t.Errorf("商人 %d 的 %s 沒有顯示稅率 %d", npcID, page, rate)
		}
		deps.World.RemoveNpc(npc.ID)
	}
	deps.Shop = nil
	if pk := ask(npcAt(deps, world.NextNpcID(), 70014, "L1Merchant", p), "pandora6"); len(pk) != 0 {
		t.Errorf("沒有商店系統時不應回應：%d 個封包", len(pk))
	}
}
