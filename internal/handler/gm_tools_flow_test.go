package handler_test

import (
	"math"
	"slices"
	"strings"
	"testing"

	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/handler"
	l1net "github.com/l1jgo/server/internal/net"
	"github.com/l1jgo/server/internal/net/packet"
	"github.com/l1jgo/server/internal/persist"
	"github.com/l1jgo/server/internal/system"
	"github.com/l1jgo/server/internal/world"
)

// says 回報封包裡有沒有這段文字。
func says(packets [][]byte, text string) bool {
	w := packet.NewWriterWithOpcode(0)
	w.WriteS(text)
	raw := w.RawBytes()
	return strings.Contains(string(joinPackets(packets)), string(raw[1:len(raw)-1]))
}

// gmRunner 回傳執行指令並取回 GM 收到的封包的函式。
func gmRunner(t *testing.T, deps *handler.Deps, gm *world.PlayerInfo, sess *l1net.Session) func(string) [][]byte {
	return func(cmd string) [][]byte {
		t.Helper()
		drain(sess)
		if !handler.HandleGMCommand(sess, gm, cmd, deps) {
			t.Fatalf("%q 應視為指令", cmd)
		}
		return drain(sess)
	}
}

func TestGMCleaning(t *testing.T) {
	deps, gm, sess := newGMFlow(t)
	db := newFlowDB(t)
	deps.PetRepo = persist.NewPetRepo(db)
	run := gmRunner(t, deps, gm, sess)
	other, otherSess := newPlayer(t, deps, 2, "乙")
	other.X, other.Y = 33010, 33000
	drop := func(id, itemID, x int32, item *world.InvItem) *world.GroundItem {
		g := &world.GroundItem{ID: id, ItemID: itemID, Count: 1, Item: item, X: x, Y: 33000, MapID: 4}
		deps.World.AddGroundItem(g)
		return g
	}
	drop(901, 40010, 33005, nil)
	drop(902, 40010, other.X, nil) // 乙站在上面
	drop(903, 40010, 33006, nil).NoExpire = true
	drop(904, 40314, 33007, &world.InvItem{ObjectID: 5001, ItemID: 40314})
	drop(905, 40314, 33007, nil)
	for _, objID := range []int32{5001, 5002} {
		if err := deps.PetRepo.Save(t.Context(), &persist.PetRow{ItemObjID: objID, NpcID: 45034, Name: "小狼", Level: 5}); err != nil {
			t.Fatal(err)
		}
	}
	hasPet := func(objID int32) bool {
		rows := must[[]persist.PetRow](t)(deps.PetRepo.LoadByItemObjIDs(t.Context(), []int32{objID}))
		return len(rows) == 1
	}

	got := run(".cleaning")
	for id, want := range map[int32]bool{901: false, 902: true, 903: true, 904: false, 905: false} {
		if (deps.World.GetGroundItem(id) != nil) != want {
			t.Errorf("道具 %d 留在地上=%v，應為 %v", id, !want, want)
		}
	}
	if !contains(got, packet.S_OPCODE_REMOVE_OBJECT, le32(901)) || contains(got, packet.S_OPCODE_REMOVE_OBJECT, le32(902)) {
		t.Error("清掉的道具要從畫面移除，沒清的要留著")
	}
	if !says(drain(otherSess), "地上的垃圾被GM清除了。") {
		t.Error("應公告給所有人")
	}
	if hasPet(5001) || !hasPet(5002) {
		t.Error("只有清掉的項圈要刪除寵物資料")
	}

	deps.PetRepo = persist.NewPetRepo(closedDB(t))
	drop(906, 40316, 33007, &world.InvItem{ObjectID: 5002, ItemID: 40316})
	run(".cleaning")
	if deps.World.GetGroundItem(906) != nil {
		t.Error("寵物資料刪除失敗時仍要清掉道具")
	}
}

func TestGMPartyRecall(t *testing.T) {
	deps, gm, sess := newGMFlow(t)
	run := gmRunner(t, deps, gm, sess)
	a, aSess := newPlayer(t, deps, 2, "乙")
	b, _ := newPlayer(t, deps, 3, "丙")
	alone, _ := newPlayer(t, deps, 4, "丁")
	for _, p := range []*world.PlayerInfo{a, b, alone} {
		deps.World.UpdatePosition(p.SessionID, 32700, 32800, 0, 0)
	}
	deps.World.Parties.CreateParty(a.CharID, b.CharID, world.PartyTypeNormal)
	deps.World.Parties.AddMember(a.CharID, gm.CharID)
	deps.World.Parties.AddMember(a.CharID, 99) // 不在線上的隊員

	for cmd, want := range map[string]string{
		".partyrecall": "用法", ".partyrecall 沒這個人": "找不到玩家", ".partyrecall 丁": "沒有隊伍",
	} {
		if !says(run(cmd), want) || a.MapID != 0 {
			t.Errorf("%q 應回覆「%s」且不傳送", cmd, want)
		}
	}
	x, y := gm.X, gm.Y
	if !says(run(".partyrecall 丙"), "共 2 人") {
		t.Error("應告知召喚了幾人")
	}
	for _, p := range []*world.PlayerInfo{a, b} {
		if p.X != x || p.Y != y+2 || p.MapID != gm.MapID {
			t.Errorf("%s 在 %d,%d 地圖 %d", p.Name, p.X, p.Y, p.MapID)
		}
	}
	if gm.X != x || gm.Y != y || alone.MapID != 0 {
		t.Error("GM 自己與不同隊的人不該移動")
	}
	if !says(drain(aSess), "您被傳喚到GM身邊。") {
		t.Error("隊員應收到通知")
	}
}

func TestGMViewToggles(t *testing.T) {
	deps, gm, sess := newGMFlow(t)
	run := gmRunner(t, deps, gm, sess)
	for cmd, flag := range map[string]*bool{"findinvis": &gm.FindInvis, "hpbar": &gm.HPBars, "showtrap": &gm.ShowTraps} {
		if run("." + cmd + " on"); !*flag {
			t.Errorf(".%s on 沒有開啟", cmd)
		}
		if got := run("." + cmd); !*flag || !says(got, "."+cmd+" on|off") {
			t.Errorf(".%s 沒有參數時應說明用法，不變更", cmd)
		}
		if run("." + cmd + " OFF"); *flag {
			t.Errorf(".%s off 沒有關閉", cmd)
		}
	}
}

func TestGMItemSet(t *testing.T) {
	deps, gm, sess := newGMFlow(t)
	gm.Str, gm.Con = 100, 100 // 負重
	run := gmRunner(t, deps, gm, sess)
	if got := run(".itemset"); !says(got, "用法") { // 沒有載入套裝也不能出錯
		t.Error("應說明用法")
	}
	deps.ItemSets = must[*data.ItemSetTable](t)(data.LoadItemSetTable("../../data/yaml/gm_item_sets.yaml", deps.Items))
	if !says(run(".itemset"), "DKSet") || !says(run(".itemset 沒這套"), "未定義") || gm.Inv.Size() != 0 {
		t.Fatal("應列出套裝，不存在的套裝不給道具")
	}
	run(".itemset dkset")
	if gm.Inv.Size() != 5 {
		t.Fatalf("拿到 %d 件", gm.Inv.Size())
	}
	for _, it := range gm.Inv.Items {
		if it.EnchantLvl != 10 {
			t.Errorf("%s 強化 %d", it.Name, it.EnchantLvl)
		}
	}
	for !gm.Inv.IsFull() {
		give(t, deps, gm, 58, 1)
	}
	if !says(run(".itemset DKSet"), "背包已滿") {
		t.Error("背包滿了應告知")
	}
}

func TestGMPresent(t *testing.T) {
	deps := newServerDeps(t)
	db := connectFlowDB(t)
	deps.GMCmd = system.NewGMCommandSystem(deps)
	gm, sess := newPlayer(t, deps, 1, "甲")
	gm.AccessLevel = 200
	run := gmRunner(t, deps, gm, sess)
	ctx := t.Context()
	for name, level := range map[string]int16{"low": 10, "high": 50} {
		must[*persist.AccountRow](t)(deps.AccountRepo.Create(ctx, name, "pw-123456", "", ""))
		if err := deps.CharRepo.Create(ctx, &persist.CharacterRow{AccountName: name, Name: name + "角色", Level: level}); err != nil {
			t.Fatal(err)
		}
	}
	type stock map[string][3]int32 // 帳號 → 藥水總數、劍的件數、劍的強化值
	check := func(cmd string, want stock) {
		t.Helper()
		got := stock{}
		for name := range want {
			var n [3]int32
			if err := db.Pool.QueryRow(ctx, `SELECT COALESCE(SUM(count) FILTER (WHERE item_id = 40010), 0),
				COUNT(*) FILTER (WHERE item_id = 58), COALESCE(MAX(enchant_lvl) FILTER (WHERE item_id = 58), 0)
				FROM warehouse_items WHERE account_name = $1 AND wh_type = 3`, name).Scan(&n[0], &n[1], &n[2]); err != nil {
				t.Fatal(err)
			}
			got[name] = n
		}
		for name := range want {
			if got[name] != want[name] {
				t.Fatalf("%q 後 %s 的倉庫 %v，應為 %v", cmd, name, got[name], want[name])
			}
		}
	}

	for cmd, reply := range map[string]string{
		".present": "用法", ".present low": "用法", ".present 沒這個人 40010": "找不到角色或帳號", ".present low 沒這個道具": "找不到物品",
		".present low 58 11": "禁止超過10", ".present low 40010 +3": "只有武器或防具", ".present low 40010 5000000000": "找不到物品",
		".lvpresent 1 99": "用法", ".lvpresent x 99 40010": "用法", ".lvpresent 1 x 40010": "用法", ".lvpresent 20 10 40010": "用法",
		".lvpresent 1 99 沒這個道具": "找不到物品", ".lvpresent 98 99 40010": "沒有符合條件的帳號",
	} {
		if got := run(cmd); !says(got, reply) {
			t.Errorf("%q 應回覆「%s」", cmd, reply)
		}
		check(cmd, stock{"low": {}, "high": {}})
	}

	for _, tt := range []struct {
		cmd  string
		want stock
	}{
		{".present low角色 40010 5", stock{"low": {5}, "high": {}}},    // 用角色名稱
		{".present HIGH 58 +7 2", stock{"high": {0, 2, 7}}},          // 用帳號，不分大小寫
		{".present * 40010 3", stock{"low": {8}, "high": {3, 2, 7}}}, // 併入同一疊
		{".lvpresent 40 60 40010", stock{"low": {8}, "high": {4, 2, 7}}},
	} {
		run(tt.cmd)
		check(tt.cmd, tt.want)
	}
	if !says(run(".present low 58 +9"), "+9 ") {
		t.Error("訊息應包含強化值")
	}

	repo := deps.WarehouseRepo
	deps.WarehouseRepo = persist.NewWarehouseRepo(closedDB(t))
	if !says(run(".present low 40010"), "資料庫錯誤") {
		t.Error("寫入失敗應告知")
	}
	deps.WarehouseRepo, deps.CharRepo = repo, persist.NewCharacterRepo(closedDB(t))
	if !says(run(".present low 40010"), "資料庫錯誤") {
		t.Error("查詢失敗應告知")
	}
	check("資料庫錯誤", stock{"low": {8, 1, 9}})
}

func TestGMSummonAndSpawnByName(t *testing.T) {
	deps, gm, sess, _ := newGMSweep(t)
	deps.PetLife, deps.Summon = system.NewPetSystem(deps), system.NewSummonSystem(deps)
	run := gmRunner(t, deps, gm, sess)

	for cmd, reply := range map[string]string{
		".summon": "用法", ".summon 45005 0": "用法", ".summon 45005 51": "用法", ".spawn 45005 51": "用法",
		".summon 沒這種怪物": "找不到NPC", ".summon 999999999": "找不到NPC模板", ".summon 龍": "請改用編號",
	} {
		if got := run(cmd); !says(got, reply) {
			t.Errorf("%q 應回覆「%s」", cmd, reply)
		}
	}
	if n := len(deps.World.GetSummonsByOwner(gm.CharID)); n != 0 {
		t.Fatalf("參數不正確時召喚了 %d 隻", n)
	}

	got := run(".summon 45005 3")
	summons := deps.World.GetSummonsByOwner(gm.CharID)
	if len(summons) != 3 || deps.PetLife.CalcUsedPetCost(gm.CharID) != 0 {
		t.Fatalf("召喚 %d 隻，佔用魅力 %d", len(summons), deps.PetLife.CalcUsedPetCost(gm.CharID))
	}
	if !contains(got, packet.S_OPCODE_PUT_OBJECT, le32(summons[0].ID)) || !says(got, "moncom") {
		t.Error("應顯示召喚獸與控制選單")
	}

	// 找一個名稱唯一的怪物與一個同名多編號的怪物
	unique, repeated := "", ""
	for id := int32(45000); id < 46000 && (unique == "" || repeated == ""); id++ {
		if n := deps.Npcs.Get(id); n != nil && !strings.Contains(n.Name, " ") {
			switch len(slices.DeleteFunc(deps.Npcs.FindByName(n.Name), func(m *data.NpcTemplate) bool { return m.Name != n.Name })) {
			case 1:
				unique = n.Name
			default:
				repeated = n.Name
			}
		}
	}
	if !says(run(".spawn "+unique+" 2"), "x2") {
		t.Errorf("用名稱召喚 %s", unique)
	}
	if !says(run(".spawn "+repeated), "請改用編號") {
		t.Errorf("%s 有多個編號，應列出來", repeated)
	}
	deps.Npcs = nil
	if !says(run(".spawn "+unique), "未載入") {
		t.Error("沒有 NPC 資料應告知")
	}
}

func TestGMToSpawn(t *testing.T) {
	deps, gm, sess, _ := newGMSweep(t)
	run := gmRunner(t, deps, gm, sess)
	spot := func(npcID, x int32, count int) data.SpawnEntry {
		return data.SpawnEntry{NpcID: npcID, MapID: 4, X: x, Y: 33100, Count: count}
	}
	deps.Spawns = []data.SpawnEntry{spot(45005, 33100, 1), spot(45008, 33200, 1), spot(45005, 33300, 0), spot(45005, 33400, 2), spot(45005, 33500, 1)}

	x := gm.X
	for cmd, reply := range map[string]string{
		".tospawn": "用法", ".tospawn +": "用法", ".tospawn -": "用法", ".tospawn 沒這種怪物": "找不到NPC", ".tospawn 45034": "沒有重生點",
	} {
		if got := run(cmd); !says(got, reply) || gm.X != x {
			t.Errorf("%q 應回覆「%s」且不傳送", cmd, reply)
		}
	}
	for _, tt := range []struct {
		cmd  string
		x    int32
		text string
	}{
		{".tospawn 45005", 33100, "第 1/3 個"},
		{".tospawn +", 33400, "第 2/3 個"},
		{".tospawn", 33500, "第 3/3 個"},
		{".tospawn", 33100, "第 1/3 個"}, // 繞回第一個
		{".tospawn -", 33500, "第 3/3 個"},
		{".tospawn 沒這種怪物", 33500, "找不到NPC"}, // 找不到時保留原來的清單
		{".tospawn -", 33400, "第 2/3 個"},
		{".tospawn " + deps.Npcs.Get(45008).Name, 33200, "第 1/1 個"},
	} {
		if got := run(tt.cmd); gm.X != tt.x || !says(got, tt.text) {
			t.Errorf("%q 後在 %d，應在 %d 並顯示「%s」", tt.cmd, gm.X, tt.x, tt.text)
		}
	}
	if gm.Y != 33100 || gm.SpawnTourIndex > math.MaxInt8 {
		t.Errorf("Y=%d", gm.Y)
	}
}

// 重生點或隊伍要站的格子不能走時，換成附近可以站的格子。
func TestGMTeleportAvoidsBlockedTiles(t *testing.T) {
	deps, gm, sess, other := newGMSweep(t)
	deps.MapData = must[*data.MapDataTable](t)(data.LoadMapData("../../data/yaml/map_list.yaml", "../../map"))
	run := gmRunner(t, deps, gm, sess)
	const x, y = 33442, 32797
	deps.World.UpdatePosition(gm.SessionID, x, y, 4, 0)
	deps.MapData.SetImpassable(4, x, y, true)
	deps.Spawns = []data.SpawnEntry{{NpcID: 45005, MapID: 4, X: x, Y: y, Count: 1}}
	deps.World.UpdatePosition(gm.SessionID, x+50, y, 4, 0)
	run(".tospawn 45005")
	if dx, dy := gm.X-x, gm.Y-y; dx*dx+dy*dy == 0 || dx*dx+dy*dy > 2 {
		t.Errorf("GM 站在 %d,%d，應在重生點旁邊", gm.X, gm.Y)
	}
	deps.Spawns[0].X, deps.Spawns[0].Y = 1, 1 // 地圖外，附近都不能站
	if run(".tospawn 45005"); gm.X != 1 || gm.Y != 1 {
		t.Errorf("附近都不能站時應到原來的位置，GM 在 %d,%d", gm.X, gm.Y)
	}

	deps.World.UpdatePosition(gm.SessionID, x, y, 4, 0)
	deps.MapData.SetImpassable(4, x, y+2, true)
	deps.World.Parties.CreateParty(other.CharID, 99, world.PartyTypeNormal)
	if run(".partyrecall 乙"); other.X != x || other.Y != y {
		t.Errorf("GM 南方兩格不能站時應到 GM 的位置，乙在 %d,%d", other.X, other.Y)
	}
}
