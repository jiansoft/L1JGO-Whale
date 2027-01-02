package system

import (
	"context"
	"slices"
	"strconv"
	"testing"
	"time"

	coresys "github.com/l1jgo/server/internal/core/system"
	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/itemflow"
	l1net "github.com/l1jgo/server/internal/net"
	"github.com/l1jgo/server/internal/net/packet"
	"github.com/l1jgo/server/internal/persist"
	"github.com/l1jgo/server/internal/world"
	"go.uber.org/zap"
)

// flowStore 收下道具流向紀錄供檢查。
type flowStore struct{ rows []persist.ItemFlowRow }

func (s *flowStore) Insert(_ context.Context, rows []persist.ItemFlowRow) error {
	s.rows = append(s.rows, rows...)
	return nil
}
func (s *flowStore) Purge(context.Context, time.Time) (int64, error) { return 0, nil }

// 人很多時分給幾個核心比對，還是要一個不漏、也不能記錯人。
func TestItemFlowFindsEveryChange(t *testing.T) {
	ws, st := world.NewState(), &flowStore{}
	flow := itemflow.New(st, zap.NewNop(), 0)
	const crowd = 5*itemFlowShare + 3
	for i := range int32(crowd) {
		p := &world.PlayerInfo{CharID: i + 1, SessionID: uint64(i + 1), Name: strconv.Itoa(int(i)), Inv: world.NewInventory()}
		p.Inv.Items = []*world.InvItem{{ObjectID: i + 1, ItemID: 40001, Count: 1}}
		ws.AddPlayer(p)
		flow.Baseline(p)
		if i%7 == 0 {
			p.Inv.Items[0].Count = 5
		}
	}
	sys := NewItemFlowSystem(flow, ws)
	sys.Update(0)
	sys.Update(0) // 已經記錄過的不可以再記一次
	flow.Close()
	names := map[string]bool{}
	for _, r := range st.rows {
		if n, _ := strconv.Atoi(r.CharName); n%7 != 0 || r.Delta != 4 || r.Reason != reasonSystem {
			t.Errorf("記錯了：%+v", r)
		}
		names[r.CharName] = true
	}
	if want := (crowd + 6) / 7; len(names) != want || len(st.rows) != want {
		t.Errorf("%d 個人有變動，記了 %d 筆、%d 個人", want, len(st.rows), len(names))
	}
	if len(sys.players) != 0 {
		t.Error("不要留著已經離線的人")
	}
}

type flowEntry struct {
	char, reason, other string
	itemID              int32
	delta               int64
}

// watchFlow 開始記錄；回傳的函式停止記錄並取出所有紀錄。
func watchFlow(t *testing.T, deps *handler.Deps, players ...*world.PlayerInfo) func() []flowEntry {
	t.Helper()
	st := &flowStore{}
	deps.ItemFlow = itemflow.New(st, zap.NewNop(), 0)
	for _, p := range players {
		deps.ItemFlow.Baseline(p)
	}
	return func() []flowEntry {
		deps.ItemFlow.Close()
		deps.ItemFlow = nil
		var out []flowEntry
		for _, r := range st.rows {
			out = append(out, flowEntry{r.CharName, r.Reason, r.Other, r.ItemID, r.Delta})
		}
		return out
	}
}

func wantFlow(t *testing.T, got []flowEntry, want ...flowEntry) {
	t.Helper()
	for _, w := range want {
		if !slices.Contains(got, w) {
			t.Errorf("缺少紀錄 %+v\n實際 %+v", w, got)
		}
	}
	if len(got) != len(want) {
		t.Errorf("紀錄 %d 筆，預期 %d 筆：%+v", len(got), len(want), got)
	}
}

func TestItemFlowTrade(t *testing.T) {
	w := newFullWorld(t)
	a, b := w.player(t, 1, "甲"), w.player(t, 2, "乙")
	sword := give(t, w.deps, a, itemDagger, 1)
	give(t, w.deps, b, world.AdenaItemID, 1000)
	stop := watchFlow(t, w.deps, a, b)
	open := func() {
		w.deps.Trade.InitiateTrade(a.Session, a, b)
		w.deps.Trade.HandleYesNo(b.Session, b, a.CharID, true)
	}

	open()
	w.deps.Trade.AddItem(a.Session, a, sword.ObjectID, 1)
	w.deps.ItemFlow.Record(a, "放入交易欄", "")
	w.deps.Trade.AddItem(b.Session, b, 0, 300)
	w.deps.ItemFlow.Record(b, "放入交易欄", "")
	w.deps.Trade.Cancel(b)

	open()
	w.deps.Trade.AddItem(a.Session, a, sword.ObjectID, 1)
	w.deps.ItemFlow.Record(a, "放入交易欄", "")
	w.deps.Trade.Accept(a.Session, a)
	w.deps.Trade.Accept(b.Session, b)
	wantFlow(t, stop(),
		flowEntry{"甲", "放入交易欄", "", itemDagger, -1},
		flowEntry{"甲", "放入交易欄", "", itemDagger, -1},
		flowEntry{"乙", "放入交易欄", "", world.AdenaItemID, -300},
		flowEntry{"甲", reasonTradeCancel, "乙", itemDagger, 1},
		flowEntry{"乙", reasonTradeCancel, "", world.AdenaItemID, 300},
		flowEntry{"乙", reasonTrade, "甲", itemDagger, 1},
	)
}

func TestItemFlowPrivateShopAndDrops(t *testing.T) {
	w := newFullWorld(t)
	a, b := w.player(t, 1, "賣家"), w.player(t, 2, "買家")
	sword := give(t, w.deps, a, itemDagger, 1)
	give(t, w.deps, b, world.AdenaItemID, 1000)
	stop := watchFlow(t, w.deps, a, b)
	shop := NewPrivateShopSystem(w.deps)
	shop.TransferItem(a, b, sword, 1)
	shop.TransferGold(b, a, 400)

	npc := &world.NpcInfo{Name: "妖魔", Fed: map[int32]int32{world.AdenaItemID: 50}}
	(&ItemUseSystem{deps: w.deps}).dropFed(npc, []dropTaker{{a, 1}})
	for b.Inv.FindByItemID(itemDagger) != nil { // 隨機挑到金幣時不會掉落
		(&DeathSystem{deps: w.deps}).dropOneItem(b, reasonPKDrop)
	}
	wantFlow(t, stop(),
		flowEntry{"買家", reasonPKDrop, "", itemDagger, -1},
		flowEntry{"賣家", reasonShopItem, "買家", itemDagger, -1},
		flowEntry{"買家", reasonShopItem, "賣家", itemDagger, 1},
		flowEntry{"買家", reasonShopGold, "賣家", world.AdenaItemID, -400},
		flowEntry{"賣家", reasonShopGold, "買家", world.AdenaItemID, 400},
		flowEntry{"賣家", reasonDrop, "妖魔", world.AdenaItemID, 50},
	)
}

func TestWarehouseLabel(t *testing.T) {
	for typ, want := range map[int16]string{handler.WhTypeClan: "血盟倉庫", handler.WhTypeElf: "精靈倉庫", handler.WhTypePersonal: "個人倉庫"} {
		if got := warehouseLabel(typ); got != want {
			t.Errorf("%d = %s", typ, got)
		}
	}
}

// 經由真正的封包處理流程：丟棄、撿取、沒標明原因的變動、離線歸還交易。
func TestItemFlowThroughPackets(t *testing.T) {
	f := newDisconnectFlow(t)
	p, partner := f.saved(t, "甲"), f.saved(t, "乙")
	item := give(t, f.deps, p, itemDagger, 1)
	give(t, f.deps, p, 40010, 5)
	give(t, f.deps, partner, world.AdenaItemID, 900)
	stop := watchFlow(t, f.deps, p, partner)
	f.in.SetItemFlow(f.deps.ItemFlow)
	f.in.registry = packet.NewRegistry(zap.NewNop())
	handler.RegisterAll(f.in.registry, f.deps)
	send := func(sess *l1net.Session, pk []byte) {
		t.Helper()
		sess.SetState(packet.StateInWorld)
		if err := f.in.dispatch(sess, slices.Clone(pk)); err != nil {
			t.Fatal(err)
		}
	}

	f.deps.ItemGround.DropItem(p.Session, p, item.ObjectID, 1)
	send(p.Session, []byte{packet.C_OPCODE_DROP}) // 內容不足的封包不會再丟東西，但會記下剛才的變動
	for _, g := range f.deps.World.GetNearbyGroundItems(p.X, p.Y, p.MapID) {
		f.deps.ItemGround.PickupItem(p.Session, p, g.ID)
	}
	p.Inv.RemoveItem(p.Inv.FindByItemID(40010).ObjectID, 2)
	send(p.Session, []byte{packet.C_OPCODE_MOVE}) // 走路不比對背包，留給 tick 結束時記
	sys := NewItemFlowSystem(f.deps.ItemFlow, f.deps.World)
	if sys.Phase() != coresys.PhasePersist {
		t.Error("要在存檔階段執行")
	}
	sys.Update(0)
	if err := f.in.dispatch(p.Session, nil); err == nil {
		t.Error("空封包要回報錯誤")
	}

	f.deps.Trade.InitiateTrade(p.Session, p, partner)
	f.deps.Trade.HandleYesNo(partner.Session, partner, p.CharID, true)
	f.deps.Trade.AddItem(partner.Session, partner, 0, 100)
	f.deps.ItemFlow.Record(partner, "放入交易欄", "")
	f.in.handleDisconnect(p.Session)

	got := stop()
	wantFlow(t, got,
		flowEntry{"甲", "丟棄", "", itemDagger, -1},
		flowEntry{"甲", reasonPickup, "原道具編號 " + strconv.Itoa(int(item.ObjectID)), itemDagger, 1},
		flowEntry{"甲", reasonSystem, "", 40010, -2},
		flowEntry{"乙", "放入交易欄", "", world.AdenaItemID, -100},
		flowEntry{"乙", reasonTradeCancel, "甲", world.AdenaItemID, 100},
	)
}

func TestPacketReason(t *testing.T) {
	if packetReason(packet.C_OPCODE_USE_ITEM) != "使用道具" || packetReason(255) != "封包 255" {
		t.Error("封包原因")
	}
}

// 天天發生的消耗不記，貴重的、會換手的一定要記。
func TestRoutineFlow(t *testing.T) {
	const dir = "../../data/yaml/"
	items, err := data.LoadItemTable(dir+"weapon_list.yaml", dir+"armor_list.yaml", dir+"etcitem_list.yaml")
	if err != nil {
		t.Fatal(err)
	}
	skip := RoutineFlow(items)
	for _, tt := range []struct {
		reason string
		item   int32
		want   bool
	}{
		{reasonDrop, world.AdenaItemID, true}, {reasonShop, world.AdenaItemID, false}, {reasonTrade, world.AdenaItemID, false},
		{reasonUse, 40010, true}, {reasonUse, 140010, true}, {reasonShop, 40010, true}, {reasonDrop, 40010, true},
		{reasonDestroy, 40056, true}, {reasonShoot, 40744, true}, {reasonUse, 140100, true}, {reasonUse, 40079, true},
		{reasonPickup, 40010, false}, {reasonDeposit, 40744, false}, {reasonTrade, 40010, false}, {"丟棄", 40010, false},
		{reasonUse, 40033, false}, {reasonUse, 40087, false}, {reasonDrop, 40087, false}, // 萬能藥、對武器施法的卷軸
		{reasonDestroy, 35, false}, {reasonDrop, 35, false}, {reasonUse, -1, false},
	} {
		if got := skip(tt.reason, tt.item, -1); got != tt.want {
			t.Errorf("%s %d：不用記=%v", tt.reason, tt.item, got)
		}
	}
	for delta, want := range map[int64]bool{-90: true, -fareMost: false, 90: false} {
		if got := skip(reasonNpcAction, world.AdenaItemID, delta); got != want {
			t.Errorf("向 NPC 付 %d 元：不用記=%v", -delta, got)
		}
	}
	if skip(reasonNpcAction, 35, -1) {
		t.Error("交給 NPC 的道具要記")
	}
}

func TestJunkFlow(t *testing.T) {
	const dir = "../../data/yaml/"
	items, err := data.LoadItemTable(dir+"weapon_list.yaml", dir+"armor_list.yaml", dir+"etcitem_list.yaml")
	if err != nil {
		t.Fatal(err)
	}
	shops, err := data.LoadShopTable(dir + "shop_list.yaml")
	if err != nil {
		t.Fatal(err)
	}
	junk := JunkFlow(items, shops)
	for _, tt := range []struct {
		name   string
		reason string
		item   int32
		want   bool
	}{
		{"戰斧", reasonDrop, 143, true}, {"戰斧", reasonDestroy, 143, true}, {"戰斧", reasonTrade, 143, false},
		{"受詛咒的銀釘皮甲", reasonDrop, 220147, true}, {"祝福的銀釘皮甲", reasonDrop, 120147, false},
		{"侏儒斗篷", reasonDrop, 20052, true}, {"歐西斯頭盔", reasonDestroy, 20034, true},
		{"巨斧，商店收六千", reasonDrop, 148, false}, {"力量手套", reasonDrop, 20187, false},
		{"魔法書(緩速術)，商店收七千", reasonDrop, 40174, false}, {"黑暗精靈水晶(暗隱術)，沒有商店收", reasonDrop, 40265, false}, {"歐西斯鏈甲", reasonDrop, 20136, true},
		{"金幣", reasonDrop, world.AdenaItemID, false}, {"沒有這種道具", reasonDrop, -1, false},
	} {
		if got := junk(tt.reason, tt.item); got != tt.want {
			t.Errorf("%s %s（%v）：不值錢=%v", tt.reason, tt.name, items.Get(tt.item), got)
		}
	}
}
