package system

// 商店、信件、血盟、婚姻與存檔：資料庫出錯或條件不符時，誰的東西都不能不見。

import (
	"context"
	"math"
	"testing"

	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/net/packet"
	"github.com/l1jgo/server/internal/persist"
	"github.com/l1jgo/server/internal/world"
	"go.uber.org/zap"
)

// ticketRace 只記下玩家買了哪些彩券。
type ticketRace struct {
	handler.RaceManager
	bets map[int32]int32
}

func (r *ticketRace) RecordBet(itemID, count int32) { r.bets[itemID] += count }

func TestNpcShopOddOrders(t *testing.T) {
	s, deps, p := newNpcShopFlow(t)
	race := &ticketRace{bets: map[int32]int32{}}
	deps.Race = race
	shop := &data.Shop{
		SellingItems: []*data.ShopItem{
			{ItemID: 999999999, SellingPrice: 1, PackCount: 1},
			{ItemID: itemPotion, SellingPrice: 1, PackCount: math.MaxInt32},
			{ItemID: itemPotion, SellingPrice: 1, PackCount: 1},
		},
		PurchasingItems: []*data.ShopItem{{ItemID: itemPotion, PurchasingPrice: 30}},
	}
	give(t, deps, p, world.AdenaItemID, 1000)
	buy := func(pairs ...int32) { s.BuyFromNpc(p.Session, dwords(pairs...), len(pairs)/2, p, shop, nil) }
	buy(0, 1) // 道具表沒有
	buy(1, 2) // 數量超過上限
	if total(p, world.AdenaItemID) != 1000 {
		t.Fatal("買不成就不能扣錢")
	}
	drainSkillTestPackets(p.Session)
	buy(2, 3)
	if total(p, itemPotion) != 3 || race.bets[itemPotion] != 3 {
		t.Errorf("藥水 %d 紀錄 %v", total(p, itemPotion), race.bets)
	}
	drainSkillTestPackets(p.Session)
	potion := p.Inv.FindByItemID(itemPotion)
	deps.ItemCreate = refuseItems{}
	buy(2, 1)
	s.SellToNpc(p.Session, dwords(potion.ObjectID, 1), 1, p, shop)
	if len(race.bets) != 1 || race.bets[itemPotion] != 3 {
		t.Error("沒拿到的東西不記")
	}
}

func TestPrivateShopLedger(t *testing.T) {
	db := newFlowDB(t)
	s, deps, owner, visitor := newShopFlow(t)
	deps.WALRepo = persist.NewWALRepo(db)
	potion := give(t, deps, owner, itemPotion, 5)
	give(t, deps, visitor, world.AdenaItemID, 1000)
	s.SetupShop(owner, []*world.PrivateShopSell{{ItemObjectID: potion.ObjectID, SellTotal: 5, SellPrice: 10}}, nil, nil)
	visitor.ShopPartnerCount = 1

	restore := failOn(t, db, "economic_wal", "INSERT")
	s.ExecuteBuy(visitor, owner, []handler.ShopBuyOrder{{Order: 0, Count: 1}})
	if total(visitor, itemPotion) != 0 || total(visitor, world.AdenaItemID) != 1000 {
		t.Error("交易紀錄寫不進去就不成交")
	}
	restore()
	// 同一次送兩筆：第一筆就買光了
	s.ExecuteBuy(visitor, owner, []handler.ShopBuyOrder{{Order: 0, Count: 5}, {Order: 0, Count: 1}})
	if total(visitor, itemPotion) != 5 || total(visitor, world.AdenaItemID) != 950 {
		t.Errorf("藥水 %d 金幣 %d", total(visitor, itemPotion), total(visitor, world.AdenaItemID))
	}

	// 換成收購
	drainSkillTestPackets(owner.Session)
	drainSkillTestPackets(visitor.Session)
	mine := visitor.Inv.FindByItemID(itemPotion)
	give(t, deps, owner, world.AdenaItemID, 1000)
	stock := give(t, deps, owner, itemPotion, 1)
	stock.Count = math.MaxInt32
	stock.Weight = 0
	mine.Weight = 0
	s.SetupShop(owner, nil, []*world.PrivateShopBuy{{ItemID: itemPotion, BuyTotal: 2, BuyPrice: 10}}, nil)
	sell := func() {
		s.ExecuteSell(visitor, owner, []handler.ShopSellOrder{{Order: 0, ItemObjID: mine.ObjectID, Count: 1}})
	}
	sell()
	if mine.Count != 5 {
		t.Error("對方那一疊放不下就不收")
	}
	stock.Count = 1
	restore = failOn(t, db, "economic_wal", "INSERT")
	sell()
	if mine.Count != 5 {
		t.Error("交易紀錄寫不進去就不成交")
	}
	restore()
	sell()
	if mine.Count != 4 {
		t.Errorf("要賣掉一瓶，剩 %d", mine.Count)
	}
}

func TestMailDatabaseFailures(t *testing.T) {
	db := newFlowDB(t)
	deps := newFlowDeps(t)
	deps.MailRepo, deps.CharRepo = persist.NewMailRepo(db), persist.NewCharacterRepo(db)
	deps.Config.Gameplay.MailSendCost, deps.Config.Gameplay.MailMaxPerBox = 50, 20
	s := NewMailSystem(deps)
	a, sa := newFlowPlayer(t, deps, 1, "甲")
	b, _ := newFlowPlayer(t, deps, 2, "乙")
	give(t, deps, a, world.AdenaItemID, 1000)
	exec := func(sql string) {
		t.Helper()
		if _, err := db.Pool.Exec(context.Background(), sql); err != nil {
			t.Fatal(err)
		}
	}

	// 收件人那一份寫不進去：不收錢
	exec(`ALTER TABLE mail ADD CONSTRAINT refuse_b CHECK (inbox_id <> 2)`)
	s.SendMail(sa, a, b.Name, mailText)
	if len(inbox(t, deps, b, handler.MailTypeNormal)) != 0 || total(a, world.AdenaItemID) != 1000 {
		t.Error("對方收不到就不能收錢")
	}

	// 血盟信：寫不進去的人略過
	clan := &world.ClanInfo{ClanID: 9, ClanName: "月光", LeaderID: a.CharID, Members: map[int32]*world.ClanMember{}}
	deps.World.Clans.AddClan(clan)
	deps.World.Clans.AddMember(9, &world.ClanMember{CharID: b.CharID, CharName: b.Name})
	a.ClanID = 9
	s.sendClanMail(sa, a, clan, mailText, nil)
	if len(inbox(t, deps, b, handler.MailTypeClan)) != 0 {
		t.Error("寫不進去就沒有信")
	}
	exec(`ALTER TABLE mail DROP CONSTRAINT refuse_b`)

	// 保管箱數不出有幾封：信留在原來的地方
	exec(`INSERT INTO mail (id, type, sender, receiver, date, read_status, inbox_id, subject, content) VALUES
		(1001, 0, '乙', '甲', now(), 0, 1, '', ''), (1002, 0, '乙', '甲', now(), 0, 1, '', '')`)
	exec(`ALTER TABLE mail RENAME TO letters`)
	exec(`CREATE VIEW mail AS SELECT id, (type / CASE WHEN id = 1002 THEN 0 ELSE 1 END)::smallint AS type,
		sender, receiver, date, read_status, inbox_id, subject, content FROM letters`)
	s.MoveToStorage(sa, a, 1001, 0)
	var kind int16
	if err := db.Pool.QueryRow(context.Background(), `SELECT type FROM letters WHERE id = 1001`).Scan(&kind); err != nil || kind != handler.MailTypeNormal {
		t.Errorf("信要留在收件匣 %d %v", kind, err)
	}

	deps.MailRepo = persist.NewMailRepo(closedDB(t))
	s.sendClanMail(sa, a, clan, mailText, nil)
	drainSkillTestPackets(sa)
}

func TestClanMergeRefusals(t *testing.T) {
	f := newClanFlow(t)
	king, sk := f.member(t, "大王", 0)
	prince, sp := f.member(t, "小王", 0)
	big, small := f.found(t, king, sk, "大國"), f.found(t, prince, sp, "小國")
	king.SetQuestStep(questLevel45, 255)
	f.deps.Config.Gameplay.ClanAlliance = true
	merge := func(limit int) bool {
		f.s.mergeClans(sk, king, prince, big, limit)
		drainSkillTestPackets(sk)
		drainSkillTestPackets(sp)
		return prince.ClanID == big.ClanID
	}
	small.LeaderID = king.CharID
	if merge(50) {
		t.Error("不是盟主不能併盟")
	}
	small.LeaderID = prince.CharID
	if merge(1) {
		t.Error("人數超過上限不能併盟")
	}
	repo := f.deps.ClanRepo
	f.deps.ClanRepo = persist.NewClanRepo(closedDB(t))
	if merge(50) || f.deps.World.Clans.GetClan(small.ClanID) == nil {
		t.Error("資料庫沒寫成功就不能併盟")
	}
	f.deps.ClanRepo = repo
	if !merge(50) {
		t.Error("條件都符合就可以併盟")
	}
}

func TestMarriageNeedsRingsAndDatabase(t *testing.T) {
	w := newFullWorld(t)
	a, b := w.player(t, 1, "甲"), w.player(t, 2, "乙")
	m := NewMarriageSystem(w.deps)
	give(t, w.deps, a, weddingRing, 1)
	m.AcceptProposal(b.Session, b, a.CharID, true)
	if a.PartnerID != 0 || b.PartnerID != 0 {
		t.Error("兩個人都要有戒指")
	}
	w.deps.CharRepo = persist.NewCharacterRepo(closedDB(t))
	a.PartnerID = 77 // 離線的配偶
	m.ConfirmDivorce(a.Session, a, true)
	if a.PartnerID != 77 || total(a, weddingRing) != 1 {
		t.Error("對方的資料沒改成功就不能離婚")
	}
}

func TestClanRankingOrder(t *testing.T) {
	w := newFullWorld(t)
	s := NewRankingSystem(w.deps.World, w.deps)
	for id, name := range map[int32]string{5: "小盟", 6: "大盟"} {
		w.deps.World.Clans.AddClan(&world.ClanInfo{ClanID: id, ClanName: name, Members: map[int32]*world.ClanMember{}})
	}
	for i, clanID := range []int32{5, 6, 6, 404} { // 404 是已經解散的血盟
		p := w.player(t, int32(i+1), string(rune('A'+i)))
		p.ClanID = clanID
		w.deps.World.Clans.AddMember(clanID, &world.ClanMember{CharID: p.CharID, CharName: p.Name})
	}
	s.recalcClan()
	if c := s.GetClanRanking(); len(c) != 2 || c[0].Name != "大盟" || c[1].Name != "小盟" {
		t.Errorf("人多的排前面 %v", c)
	}
}

func TestMapTimerOddStates(t *testing.T) {
	w := newFullWorld(t)
	w.deps.Config.Gameplay.DungeonTimeLimit = true
	w.deps.CharRepo = persist.NewCharacterRepo(closedDB(t))
	p := w.player(t, 1, "甲")
	s := NewMapTimerSystem(w.deps.World, w.deps)
	s.resetAllOnlinePlayers() // 資料庫壞了也不能停下來
	const timed = 30
	s.OnEnterTimedMap(p, timed)
	if p.MapTimeUsed == nil || p.MapTimerRemaining == 0 {
		t.Fatal("要開始計時")
	}
	p.MapTimerRemaining, p.MapTimerTickAcc = 1, 4 // 人已經被別的系統送出去了
	s.Update(0)
	if p.MapTimerGroupIdx != -1 || p.MapID != sweepMap {
		t.Errorf("不在限時地圖就停止計時 %d", p.MapTimerGroupIdx)
	}
}

func TestPersistenceLedgerFailures(t *testing.T) {
	w := newFullWorld(t)
	db := closedDB(t)
	s := NewPersistenceSystem(w.deps.World, persist.NewCharacterRepo(db), persist.NewItemRepo(db), nil, persist.NewWALRepo(db), zap.NewNop(), 1)
	s.walUpTo = 1
	s.finishRound()
	s.SaveAllPlayers() // 沒有人在線上，只剩交易紀錄要標記

	p := w.player(t, 1, "甲")
	before := inventoryFingerprint(p.Inv, &p.Equip)
	p.Equip.Set(world.SlotWeapon, &world.InvItem{ObjectID: 5})
	if inventoryFingerprint(p.Inv, &p.Equip) == before {
		t.Error("換了裝備就要重新存檔")
	}
}

func TestSecondClanJoinsCastleWar(t *testing.T) {
	s := newSiege(t)
	s.info.IsWar = true
	s.declare()
	third := s.player(t, 3, "第三方")
	third.ClassType, third.Level, third.ClanID = 0, 60, 102
	s.deps.World.Clans.AddClan(&world.ClanInfo{ClanID: 102, ClanName: "第三盟", LeaderID: third.CharID, EmblemID: 1, Members: map[int32]*world.ClanMember{}})
	s.war.DeclareWar(third.Session, third, s.blue.ClanName)
	if wars := s.war.GetActiveWars(); len(wars) != 1 || !wars[0].AttackClans["第三盟"] || !wars[0].AttackClans[s.red.ClanName] {
		t.Errorf("同一座城只有一場戰爭 %d", len(wars))
	}
}

func TestAddCharacterSlot(t *testing.T) {
	w := newFullWorld(t)
	db := newFlowDB(t)
	accounts := persist.NewAccountRepo(db)
	p := w.player(t, 1, "slotuser")
	if _, err := accounts.Create(t.Context(), "slotuser", "pw-123456", "", ""); err != nil {
		t.Fatal(err)
	}
	r := &scriptRun{s: w.deps.NpcScript.(*NpcScriptSystem), sess: p.Session, player: p}
	w.deps.AccountRepo = accounts
	if !r.addCharacterSlot() {
		t.Error("要多一個角色欄位")
	}
	w.deps.AccountRepo = persist.NewAccountRepo(closedDB(t))
	w.drain()
	if r.addCharacterSlot() || !hasOpcodePacket(drainSkillTestPackets(p.Session), packet.S_OPCODE_MESSAGE_CODE) {
		t.Error("寫不進去要說沒有任何事情發生")
	}
}
