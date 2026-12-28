package handler

// 新手圖示、死亡經驗找回與船票檢查。

import (
	"bytes"
	"strconv"
	"testing"
	"time"

	"github.com/l1jgo/server/internal/charcalc"
	"github.com/l1jgo/server/internal/config"
	"github.com/l1jgo/server/internal/data"
	gonet "github.com/l1jgo/server/internal/net"
	"github.com/l1jgo/server/internal/net/packet"
	"github.com/l1jgo/server/internal/persist"
	"github.com/l1jgo/server/internal/world"
	"go.uber.org/zap"
)

func TestNoviceIconOnlyOnChange(t *testing.T) {
	cfg := &config.Config{}
	cfg.Gameplay.NoviceProtection, cfg.Gameplay.NoviceMaxLevel = true, 20
	deps := &Deps{Config: cfg}
	p := &world.PlayerInfo{Level: 10, Session: builderSession(t, 1)}
	UpdateNoviceStatus(p, deps)
	UpdateNoviceStatus(p, deps)
	if !p.Novice || len(sent(p.Session)) != 1 {
		t.Fatal("成為新手應送一次圖示")
	}
	p.Level = 50
	UpdateNoviceStatus(p, deps)
	if p.Novice || len(sent(p.Session)) != 1 {
		t.Fatal("超過等級應移除圖示")
	}
	cfg.Gameplay.NoviceProtection = false
	p.Level = 1
	UpdateNoviceStatus(p, deps)
	if p.Novice || len(sent(p.Session)) != 0 {
		t.Fatal("停用時不處理")
	}
}

// 每個碼頭：航班開放且持有船票才可通行。
func TestShipDockNeedsTicket(t *testing.T) {
	p := &world.PlayerInfo{Inv: world.NewInventory()}
	if dock, _ := CheckShipDock(0, 0, 0, p); dock {
		t.Fatal("非碼頭")
	}
	now := world.GameTimeNow().Seconds() / 3600 % 24
	t.Cleanup(func() { world.SetGameTimeOffset(now) })
	open := map[shipScheduleGroup]int{} // 一天裡有幾個整點能搭
	for hour := range 24 {
		world.SetGameTimeOffset(hour)
		for key, info := range shipDocks {
			p.Inv = world.NewInventory()
			if dock, allowed := CheckShipDock(key.x, key.y, key.mapID, p); !dock || allowed {
				t.Fatalf("%+v：沒有船票不可通行", key)
			}
			p.Inv.AddItem(info.ticketID, 1, "船票", 0, 0, false, 1)
			if _, allowed := CheckShipDock(key.x, key.y, key.mapID, p); allowed != isShipScheduleOpen(info.group) {
				t.Fatalf("%d 點 %+v：通行=%v", hour, key, allowed)
			}
		}
		for _, group := range []shipScheduleGroup{shipGroupA, shipGroupB} {
			if isShipScheduleOpen(group) {
				open[group]++
			}
		}
	}
	if open[shipGroupA] == 0 || open[shipGroupB] == 0 || open[shipGroupA] == 24 || open[shipGroupB] == 24 {
		t.Errorf("往程與返程都要有開有關：%v", open)
	}
}

// 子系統沒有掛上時（例如測試或精簡部署），這些入口都應安靜地略過，不能 panic。
func TestHandlerEntryPointsTolerateMissingSubsystems(t *testing.T) {
	ws := world.NewState()
	deps := &Deps{World: ws, Log: zap.NewNop()}
	sess := builderSession(t, 1)
	p := &world.PlayerInfo{CharID: 1, SessionID: 1, Session: sess, Inv: world.NewInventory(), Level: 10}
	other := &world.PlayerInfo{CharID: 2, SessionID: 2, Session: builderSession(t, 2), Inv: world.NewInventory(), Level: 10}
	ws.AddPlayer(p)
	ws.AddPlayer(other)

	cancelAllBuffs(p, deps)
	TickPlayerBuffs(p, deps)
	recalcEquipStats(sess, p, deps)
	RecalcEquipStats(sess, p, deps)
	GiveDrops(p, &world.NpcInfo{ID: 1}, deps)
	handleItemUpgrade(sess, p, &data.ItemUpgrade{}, deps)
	handleNpcPoly(sess, p, 1, deps)
	SendItemNameUpdate(sess, &world.InvItem{ItemID: 1}, nil)
	sendAddSingleSkill(sess, &data.SkillInfo{SkillLevel: 0})
	sendAddSingleSkill(sess, &data.SkillInfo{SkillLevel: 99})
	if buildShopStatusBytes(nil) != nil {
		t.Fatal("沒有道具資料時不產生狀態位元")
	}
	for _, c := range []struct{ x1, y1, x2, y2, want int32 }{{0, 0, 3, 1, 3}, {5, 5, 1, 2, 4}, {0, 0, -2, -7, 7}} {
		if got := chebyshevDist(c.x1, c.y1, c.x2, c.y2); got != c.want {
			t.Errorf("距離 %v = %d", c, got)
		}
	}
	for class, want := range map[int32]bool{0: true, 3: false} {
		if checkClassBitmask(class, 1) != want {
			t.Errorf("職業 %d 遮罩判斷錯誤", class)
		}
	}
	if !checkClassBitmask(5, 0) {
		t.Fatal("遮罩 0 代表不限職業")
	}
	sent(sess)
}

type petMatchSpy struct {
	entered []int32
	accept  bool
}

func (s *petMatchSpy) EnterPetMatch(_ *gonet.Session, _ *world.PlayerInfo, amulet int32) bool {
	s.entered = append(s.entered, amulet)
	return s.accept
}
func (s *petMatchSpy) TickPetMatches() {}

// 寵物比賽報名：格式錯誤、項圈不存在都不呼叫報名；報名失敗只由系統自己回覆訊息。
func TestPetMatchEntryActionParsing(t *testing.T) {
	spy := &petMatchSpy{}
	deps := &Deps{Log: zap.NewNop(), PetMatch: spy}
	sess := builderSession(t, 1)
	p := &world.PlayerInfo{CharID: 1, Session: sess, Inv: world.NewInventory()}
	collar := p.Inv.AddItem(40314, 1, "項圈", 1, 1, false, 1)

	for _, action := range []string{"ent", "ent,", "ent,,0", "ent,,-3", "ent,,abc", "ent,,999999"} {
		handlePetMatchEntry(sess, p, action, deps)
	}
	if len(spy.entered) != 0 {
		t.Fatalf("不合法的報名不應送出：%v", spy.entered)
	}
	handlePetMatchEntry(sess, p, "ent,,"+strconv.Itoa(int(collar.ObjectID)), deps)
	spy.accept = true
	handlePetMatchEntry(sess, p, "ent,,"+strconv.Itoa(int(collar.ObjectID)), deps)
	if len(spy.entered) != 2 {
		t.Fatalf("合法的報名應送出兩次：%v", spy.entered)
	}
	deps.PetMatch = nil
	handlePetMatchEntry(sess, p, "ent,,1", deps)
}

// 傳送員按鈕：查不到目的地不動作；沒有 NPC 服務系統時只記錄。
func TestTeleportActionWithoutDestinationOrService(t *testing.T) {
	table, err := data.LoadTeleportTable("../../data/yaml/teleport_list.yaml")
	if err != nil {
		t.Fatal(err)
	}
	deps := &Deps{Log: zap.NewNop(), Teleports: table}
	sess := builderSession(t, 1)
	p := &world.PlayerInfo{CharID: 1, Name: "甲", Session: sess, Inv: world.NewInventory()}
	handleTeleport(sess, p, 1, "沒有這個動作", deps)
	handleTeleport(sess, p, 50002, "teleport dungeon-out", deps)
	if len(sent(sess)) != 0 {
		t.Fatal("沒有服務系統時不應送出封包")
	}
}

// 對話動作的執行端：缺少依賴時回報失敗；扣道具只拿未穿戴且數量足夠的；已註冊的處理器會被呼叫。
func TestDialogEffectAdapterGuards(t *testing.T) {
	sess := builderSession(t, 1)
	p := &world.PlayerInfo{CharID: 1, Session: sess, Inv: world.NewInventory()}
	bare := newDialogEffectAdapter(&Deps{Log: zap.NewNop()})
	if bare.GiveItem(sess, p, 1, 1) || newDialogEffectAdapter(nil).GiveItem(sess, p, 1, 1) {
		t.Fatal("沒有建立器不可發放")
	}
	bare.EnterDungeon(p, 1)
	bare.EnterDungeon(nil, 1)
	bare.ExitDungeon(p)
	bare.ExitDungeon(nil)
	bare.Teleport(nil, 4, 1, 1, 0)
	bare.Teleport(p, 4, 3300, 3301, 3)
	if p.X != 3300 || p.Y != 3301 || p.MapID != 4 || p.Heading != 3 || !p.Dirty {
		t.Fatalf("傳送後座標 %d,%d 地圖 %d", p.X, p.Y, p.MapID)
	}
	bare.SendSystemMessage(sess, "訊息")

	worn := p.Inv.AddItem(40010, 1, "藥水", 1, 1, true, 1)
	worn.Equipped = true
	if bare.TakeItem(sess, p, 40010, 1) || bare.TakeItem(sess, nil, 40010, 1) || bare.TakeItem(sess, &world.PlayerInfo{}, 40010, 1) {
		t.Fatal("穿戴中的道具不可扣除")
	}
	worn.Equipped = false
	worn.Count = 5
	if !bare.TakeItem(sess, p, 40010, 2) || worn.Count != 3 || bare.TakeItem(sess, p, 40010, 9) {
		t.Fatalf("部分扣除後剩 %d", worn.Count)
	}
	if !bare.TakeItem(sess, p, 40010, 3) || p.Inv.FindByItemID(40010) != nil {
		t.Fatal("全部扣除後應移除")
	}

	called := 0
	RegisterDialogCallHandler("gap-test", func(*gonet.Session, *world.PlayerInfo, *Deps) { called++ })
	t.Cleanup(func() { delete(dialogCallHandlers, "gap-test") })
	bare.CallHandler("gap-test", sess, p)
	bare.CallHandler("不存在", sess, p)
	if called != 1 {
		t.Fatalf("處理器呼叫 %d 次", called)
	}

	for _, deps := range []*Deps{nil, {Log: zap.NewNop()}} {
		if TryDispatchTalk(sess, p, 1, deps) || TryDispatchAction(sess, p, 1, "x", deps) || TryDispatchTalk(nil, p, 1, deps) || TryDispatchTalk(sess, nil, 1, deps) {
			t.Fatal("沒有對話管理器時不處理")
		}
	}
	if renderYamlDialog(nil, "k", p, 1, &Deps{Log: zap.NewNop()}) != "" {
		t.Fatal("沒有登錄資料時不渲染")
	}
	sent(sess)
}

// 登入還原：加速道具穿著時略過重複的速度 buff；沒有腳本或職業資料時不送配點資訊。
func TestRestoreHelpersGuards(t *testing.T) {
	if skipRestoredMoveSpeedBuffForHasteItem(nil, 29, 1) {
		t.Fatal("沒有玩家")
	}
	p := &world.PlayerInfo{CharID: 1, Session: builderSession(t, 1), Inv: world.NewInventory()}
	if skipRestoredMoveSpeedBuffForHasteItem(p, 29, 1) {
		t.Fatal("沒有穿加速道具")
	}
	p.HasteItemEquipped = 1
	for id, want := range map[int32]bool{29: true, 43: true, 54: true, 76: true, 152: true, SkillStatusHaste: true, 1: false} {
		if skipRestoredMoveSpeedBuffForHasteItem(p, id, 1) != want {
			t.Errorf("技能 %d 應為 %v", id, want)
		}
		if skipRestoredMoveSpeedBuffForHasteItem(p, id, 0) {
			t.Errorf("技能 %d 沒有速度效果不需略過", id)
		}
	}

	sendRestoredBuffIcons(p, &Deps{Log: zap.NewNop()})
	p.ActiveBuffs = map[int32]*world.ActiveBuff{1: {SkillID: 1, TicksLeft: 3}} // 不到一秒，不送圖示
	sendRestoredBuffIcons(p, &Deps{Log: zap.NewNop()})
	if len(sent(p.Session)) != 0 {
		t.Fatal("不到一秒的 buff 不送圖示")
	}

	p.ClassType = 99
	SendInitialGrowth(p.Session, p)
	if len(sent(p.Session)) != 0 {
		t.Fatal("不存在的職業不送配點資訊")
	}
	p.ClassType = 1
	p.SetInitial(charcalc.InitialStats{Str: 18, Dex: 12, Con: 60, Wis: 10, Cha: 1, Int: 9})
	SendInitialGrowth(p.Session, p)
	// 智力與力量、敏捷與精神、魅力與體質各合成一個位元組；比預設值低的算 0，最多 15
	if got := sent(p.Session); len(got) != 1 || !bytes.Equal(got[0][:5], []byte{packet.S_OPCODE_CHARSYNACK, 4, 0x12, 0x01, 0x0F}) {
		t.Fatalf("配點封包 %x", got)
	}
	// 已經租過的說明只看自己租的那一間；鑰匙只對應自己的旅館
	now := time.Now()
	rooms := map[int32]*persist.InnRoom{
		0: {NpcID: 70012, LodgerID: 2, DueTime: now.Add(time.Hour), Hall: true},
		1: {NpcID: 70012, RoomNumber: 1, LodgerID: p.CharID, DueTime: now.Add(-time.Hour)},
	}
	page := func(npcID int32) string { return rentedInnPage(p, npcID, rooms, now) }
	if page(70012) != "" {
		t.Fatal("別人的會議廳與到期的房間都不算")
	}
	rooms[1].DueTime = now.Add(time.Hour)
	if got := page(70012); got != "inn5" {
		t.Fatalf("租普通房間應顯示 inn5，得到 %q", got)
	}
	rooms[1].Hall = true
	if got := page(70012); got != "inn15" {
		t.Fatalf("租會議廳應顯示 inn15，得到 %q", got)
	}
	rooms[1].LodgerID = 0
	key := p.Inv.AddItem(innKeyItemID, 1, "鑰匙", 1, 0, false, 1)
	key.InnNpcID = 70012
	if page(70012) != "inn5" || page(70013) != "" {
		t.Fatal("鑰匙只對應自己的旅館")
	}
	key.InnHall = true
	if page(70012) != "inn15" {
		t.Fatal("會議廳的鑰匙應顯示 inn15")
	}
	if room, used := freeInnRoom(rooms, true, now); room != nil || used != 2 {
		t.Fatalf("兩間會議廳都租出去了，得到 %+v、%d", room, used)
	}
}

// 交易系統未掛上或朝向不合法時：詢問、加入、確認、取消都只回應基本訊息。
func TestTradeEntryPointsWithoutTradeSystem(t *testing.T) {
	ws := world.NewState()
	deps := &Deps{World: ws, Log: zap.NewNop()}
	sess := builderSession(t, 1)
	p := &world.PlayerInfo{CharID: 1, SessionID: 1, Session: sess, Inv: world.NewInventory(), X: 100, Y: 100, MapID: 4, Heading: 0}
	partner := &world.PlayerInfo{CharID: 2, SessionID: 2, Session: builderSession(t, 2), Inv: world.NewInventory(), X: 100, Y: 99, MapID: 4, Heading: 4}
	ws.AddPlayer(p)
	ws.AddPlayer(partner)
	empty := packet.NewReader(packet.NewWriterWithOpcode(0).RawBytes())

	if findFaceToFace(&world.PlayerInfo{Heading: 9}, deps) != nil || findFaceToFace(&world.PlayerInfo{Heading: -1}, deps) != nil {
		t.Fatal("朝向不合法沒有面對面的人")
	}
	HandleAskTrade(sess, empty, deps) // 找得到人，但沒有交易系統
	p.Heading = 2
	HandleAskTrade(sess, empty, deps) // 面前沒有人
	HandleAddTrade(sess, packet.NewReader(packet.NewWriterWithOpcode(0).RawBytes()), deps)
	HandleAcceptTrade(sess, empty, deps)
	HandleCancelTrade(sess, empty, deps)
	p.TradePartnerID = 2
	HandleCancelTrade(sess, empty, deps)
	cancelTradeIfActive(p, deps)
	CancelTradeIfActive(p, deps)

	// NPC 製作交易：確認與取消
	p.TradePartnerID = 0
	p.PendingCraftKey, p.PendingCraftNpcID, p.CraftTradeTick = "A", 70001, 5
	HandleCancelTrade(sess, empty, deps)
	if p.PendingCraftKey != "A" || p.CraftTradeTick != 0 {
		t.Fatal("取消只關閉視窗，保留配方")
	}
	HandleAcceptTrade(sess, empty, deps)
	if p.PendingCraftKey != "" || p.PendingCraftNpcID != 0 {
		t.Fatal("確認後應清除配方狀態")
	}
	sendYesNoDialog(sess, 1)
	SendTradeOpen(sess, "對方")
	sent(sess)
}
