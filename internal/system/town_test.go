package system

import (
	"context"
	"errors"
	"testing"

	"github.com/l1jgo/server/internal/net/packet"
	"github.com/l1jgo/server/internal/persist"
	"github.com/l1jgo/server/internal/world"
)

// fakeTownStore 記下呼叫，err 不為 nil 時全部失敗。
type fakeTownStore struct {
	rows             []persist.TownRow
	err, loadErr     error
	days             int
	sales, tax, base int64
	online           []persist.TownResident
	pays             map[int32]int32
}

func (f *fakeTownStore) LoadAll(context.Context) ([]persist.TownRow, error) { return f.rows, f.loadErr }
func (f *fakeTownStore) AddSales(_ context.Context, _ int32, sales, tax, fixTax int64) error {
	f.sales, f.tax, f.base = sales, tax, fixTax
	return f.err
}
func (f *fakeTownStore) StartDay(context.Context) error { f.days++; return f.err }
func (f *fakeTownStore) SettleMonth(_ context.Context, online []persist.TownResident) (map[int32]int32, error) {
	f.online = online
	return f.pays, f.err
}

func newTown(t *testing.T) (*fullWorld, *TownSystem, *fakeTownStore) {
	t.Helper()
	w := newFullWorld(t)
	store := &fakeTownStore{rows: []persist.TownRow{{TownID: 1, LeaderID: 1, LeaderName: "村長"}, {TownID: 6, TaxRate: 5}}}
	s := NewTownSystem(w.deps.World, w.deps, store)
	s.day = 1
	s.today = func() int { return s.day }
	if err := s.Load(t.Context()); err != nil {
		t.Fatal(err)
	}
	w.deps.Town = s
	_ = s.Phase()
	return w, s, store
}

func TestTownRegistration(t *testing.T) {
	w, s, _ := newTown(t)
	p := w.player(t, 1, "甲")
	island := &world.NpcInfo{ID: 9001, NpcID: 70528}
	kent := &world.NpcInfo{ID: 9002, NpcID: 70546}
	act := func(npc *world.NpcInfo, action string) [][]byte {
		drainSkillTestPackets(p.Session)
		if !s.Action(p.Session, p, npc, action) {
			t.Fatalf("%s 應由村莊處理", action)
		}
		return drainSkillTestPackets(p.Session)
	}
	expect := func(npc *world.NpcInfo, action string, msg uint16, home int32) {
		t.Helper()
		if got := act(npc, action); msg != 0 && !hasServerMessage(got, msg) || p.HomeTownID != home {
			t.Fatalf("%s：沒有訊息 %d 或村莊 %d，預期 %d", action, msg, p.HomeTownID, home)
		}
	}
	p.Level = 9
	expect(island, "set", 757, 0)
	p.Level = 20
	expect(island, "SET", 337, 0) // 金幣不足
	give(t, w.deps, p, world.AdenaItemID, 5000)
	p.Contribution = 3
	expect(island, "set", 0, 1)
	if countOf(p, world.AdenaItemID) != 1000 || p.Contribution != 0 {
		t.Fatalf("費用是等級平方的 10 倍：剩 %d", countOf(p, world.AdenaItemID))
	}
	expect(island, "set", 0, 1)
	expect(kent, "set", 758, 1)
	expect(kent, "clear", 756, 1)
	p.Contribution = 700
	act(island, "townscore")
	expect(island, "clear", 0, townWithdrawn)
	if p.Contribution != 0 {
		t.Fatal("退出後貢獻度歸零")
	}
	expect(kent, "clear", 0, townWithdrawn)
	expect(kent, "set", 759, townWithdrawn)
	act(kent, "townscore")
	if !hasOpcodePacket(act(island, "ask"), packet.S_OPCODE_HYPERTEXT) || !hasOpcodePacket(act(kent, "ask"), packet.S_OPCODE_HYPERTEXT) {
		t.Fatal("要回答村長是誰")
	}
	p.HomeTownID = 99 // 已不存在的村莊
	expect(island, "set", 0, 99)
	if s.Action(p.Session, p, island, "buy") || s.Action(p.Session, p, &world.NpcInfo{NpcID: 1}, "set") {
		t.Fatal("其他動作與 NPC 不處理")
	}
}

func TestTownTalk(t *testing.T) {
	w, s, _ := newTown(t)
	p := w.player(t, 1, "甲")
	for _, tt := range []struct {
		npc, home, char int32
		page            string
	}{
		{70528, 1, 1, "hometown"}, {70528, 6, 1, "othertown"},
		{70534, 1, 1, "secretary1"}, {70534, 1, 2, "secretary2"}, {70534, 0, 1, "secretary2"},
	} {
		p.HomeTownID, p.CharID = tt.home, tt.char
		drainSkillTestPackets(p.Session)
		if !s.Talk(p.Session, p, &world.NpcInfo{ID: 9001, NpcID: tt.npc}) {
			t.Fatalf("%d 應由村莊處理", tt.npc)
		}
		if got := drainSkillTestPackets(p.Session); !containsText(got, tt.page) {
			t.Errorf("NPC %d 居民 %d：沒有顯示 %s", tt.npc, tt.home, tt.page)
		}
	}
	p.CharID = 1
	if s.Talk(p.Session, p, &world.NpcInfo{NpcID: 50001}) {
		t.Fatal("其他 NPC 不處理")
	}
}

func containsText(packets [][]byte, text string) bool {
	for _, p := range packets {
		for i := range p {
			if i+len(text) <= len(p) && string(p[i:i+len(text)]) == text {
				return true
			}
		}
	}
	return false
}

func TestTownPay(t *testing.T) {
	w, s, _ := newTown(t)
	npc := &world.NpcInfo{ID: 9001, NpcID: 70528}
	for i, tt := range []struct {
		pay, contribution, home, char, want int32
		msg                                 uint16
	}{
		{0, 5000, 6, 9, 0, 767},
		{100, 499, 6, 9, 0, 766},
		{100, 500, 0, 9, 0, 0},
		{100, 500, 6, 9, 100, 761}, {100, 999, 6, 9, 100, 761}, {100, 1000, 6, 9, 150, 761}, {100, 1500, 6, 9, 200, 761},
		{100, 2000, 6, 9, 250, 761}, {100, 2500, 6, 9, 300, 761}, {100, 3000, 6, 9, 400, 761}, {100, 9000, 6, 9, 400, 761},
		{100, 500, 1, 1, 200, 761}, // 村長多一倍
	} {
		p := w.player(t, int32(100+i), "甲")
		p.CharID = tt.char
		p.TownPay, p.Contribution, p.HomeTownID = tt.pay, tt.contribution, tt.home
		drainSkillTestPackets(p.Session)
		s.Action(p.Session, p, npc, "get")
		got := drainSkillTestPackets(p.Session)
		if countOf(p, world.AdenaItemID) != tt.want || tt.msg != 0 && !hasServerMessage(got, tt.msg) || tt.want > 0 && p.TownPay != 0 {
			t.Errorf("第 %d 組：領到 %d，預期 %d 與訊息 %d", i, countOf(p, world.AdenaItemID), tt.want, tt.msg)
		}
	}
	rich := w.player(t, 200, "富翁")
	rich.TownPay, rich.Contribution, rich.HomeTownID = 100, 500, 6
	give(t, w.deps, rich, world.AdenaItemID, 2_000_000_000)
	s.payResident(rich.Session, rich)
	if !hasServerMessage(drainSkillTestPackets(rich.Session), 166) || rich.TownPay != 100 {
		t.Fatal("金幣超過上限時不發放")
	}
	rich.Inv = world.NewInventory()
	for rich.Inv.Size() < world.MaxInventorySize {
		give(t, w.deps, rich, 1, 1)
	}
	s.payResident(rich.Session, rich)
	if rich.TownPay != 100 {
		t.Fatal("背包放不下時保留福利金")
	}
}

func TestTownCalendar(t *testing.T) {
	w, s, store := newTown(t)
	resident, quitter := w.player(t, 1, "甲"), w.player(t, 2, "乙")
	resident.HomeTownID, resident.Contribution = 1, 30
	quitter.HomeTownID, quitter.Contribution = townWithdrawn, 5
	day := 2
	s.today = func() int { return day }

	s.Update(0)
	s.Update(0)
	if store.days != 1 {
		t.Fatalf("一天只處理一次：%d", store.days)
	}
	day, store.err = 3, errors.New("斷線")
	s.Update(0)
	s.Update(0)
	if store.days != 2 {
		t.Fatalf("失敗後要隔一陣子才重試：%d", store.days)
	}
	for range townRetryTicks {
		s.Update(0)
	}
	if store.days != 3 {
		t.Fatalf("時間到要重試：%d", store.days)
	}

	store.err, s.wait = errors.New("斷線"), 0
	day = townSettleDay
	s.Update(0)
	if resident.Contribution != 30 {
		t.Fatal("結算失敗時保留貢獻度")
	}
	store.err, store.loadErr, s.wait = nil, errors.New("斷線"), 0
	store.pays = map[int32]int32{1: 777}
	drainSkillTestPackets(resident.Session)
	s.Update(0)
	if len(store.online) != 2 || resident.TownPay != 777 || resident.Contribution != 0 || resident.HomeTownID != 1 {
		t.Fatalf("居民 %+v：福利 %d 貢獻 %d", store.online, resident.TownPay, resident.Contribution)
	}
	if quitter.HomeTownID != 0 || quitter.Contribution != 0 {
		t.Fatalf("退出的人下個月可以再登記：%d", quitter.HomeTownID)
	}
	if !hasExactPrefix(drainSkillTestPackets(resident.Session), buildTownLeader("村長")) {
		t.Fatal("要公布村長")
	}
	if err := s.Load(t.Context()); err == nil {
		t.Fatal("載入失敗要回報")
	}
}

// hasExactPrefix 檢查有沒有以 want 開頭的封包（封包結尾可能補零）。
func hasExactPrefix(packets [][]byte, want []byte) bool {
	return hasPacket(packets, want[:min(len(want), 8)])
}

func TestTownTaxAndSales(t *testing.T) {
	w, s, store := newTown(t)
	if s.TaxRate(70010) != 2 || s.TaxRate(70018) != 7 || s.TaxRate(1) != 0 {
		t.Fatalf("稅率 %d %d %d", s.TaxRate(70010), s.TaxRate(70018), s.TaxRate(1))
	}
	for _, tt := range []struct {
		npc             int32
		sales, tax, fix int64
	}{{70010, 10_000, 0, 200}, {70010, 50, 0, 0}, {70018, 10_000, 500, 200}, {70018, 50, 1, 1}} {
		s.AddSales(tt.npc, tt.sales)
		if s.SaveSales(); store.sales != tt.sales || store.tax != tt.tax || store.base != tt.fix {
			t.Errorf("%+v：%d %d %d", tt, store.sales, store.tax, store.base)
		}
	}
	store.err = errors.New("斷線")
	s.AddSales(70018, 7)
	s.AddSales(1, 999)
	s.AddSales(70018, 0)
	if s.SaveSales(); store.sales != 7 {
		t.Fatal("不屬於村莊或沒有營業額時不記錄")
	}
	store.err = nil // 寫不進去的留著，和後來的一起寫；隔一段時間才寫一次
	s.AddSales(70018, 100)
	for range taxEvery - 1 {
		s.Update(0)
	}
	if store.sales != 7 {
		t.Errorf("還沒到時間就寫了 %d", store.sales)
	}
	if s.Update(0); store.sales != 107 || len(s.sold) != 0 {
		t.Errorf("應該一起寫入 107，卻是 %d", store.sales)
	}

	// 商店扣款含村莊稅，營業額是未稅價
	p := w.player(t, 1, "甲")
	p.Str, p.Con = 100, 100
	give(t, w.deps, p, world.AdenaItemID, 10_000)
	npc := &world.NpcInfo{NpcID: 70018, X: 1, Y: 1, MapID: 4}
	shop := w.deps.Shop.(*ShopSystem)
	shop.BuyFromNpc(p.Session, dwords(1, 1), 1, p, flowShop, npc)
	s.SaveSales()
	rate := shop.TaxRate(npc)
	if rate < warTaxRate+7 || countOf(p, world.AdenaItemID) != 10_000-1000-10*rate || store.sales != 1000 {
		t.Fatalf("稅率 %d 剩 %d 營業額 %d", rate, countOf(p, world.AdenaItemID), store.sales)
	}
}

func TestTownWelfareClerk(t *testing.T) {
	w, _, _ := newTown(t)
	p := w.player(t, 1, "甲")
	p.Str, p.Con = 100, 100
	clerk := w.npc(t, 81260, p.X, p.Y+1)
	scripts := w.deps.NpcScript.(*NpcScriptSystem)
	give(t, w.deps, p, world.AdenaItemID, 10_000)
	give(t, w.deps, p, 40068, 3)
	if scripts.TalkNpcScript(p.Session, p, clerk) || scripts.RunNpcScript(p.Session, p, clerk, "1", 0) {
		t.Fatal("福利員只服務居民")
	}
	p.HomeTownID = 2
	if !scripts.TalkNpcScript(p.Session, p, clerk) {
		t.Fatal("居民有專屬對話")
	}
	scripts.RunNpcScript(p.Session, p, clerk, "1", 0)
	if countOf(p, 49304) != 1 || p.Contribution != 4 {
		t.Fatalf("森林藥水 %d 貢獻 %d", countOf(p, 49304), p.Contribution)
	}
	scripts.RunNpcScript(p.Session, p, clerk, "1", 0)
	if countOf(p, 49304) != 1 || p.Contribution != 4 {
		t.Fatal("材料不足時沒有貢獻")
	}
	scripts.RunNpcScript(p.Session, p, clerk, "A", 0)
	if countOf(p, 49297) != 1 || countOf(p, world.AdenaItemID) != 8600 {
		t.Fatalf("銀騎士傳送卷軸 %d 金幣 %d", countOf(p, 49297), countOf(p, world.AdenaItemID))
	}

	// 沒有血盟時，血盟傳送卷軸回到居住的村莊
	w.use(t, p, give(t, w.deps, p, 40124, 1), nil)
	town := w.deps.Towns.Get(2)
	if p.MapID != town.MapID || p.X < 33071 || p.X > 33110 {
		t.Fatalf("要回到銀騎士村莊：%d,%d", p.X, p.Y)
	}
}
