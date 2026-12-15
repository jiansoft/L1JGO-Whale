package handler

// 新手圖示、死亡經驗找回與船票檢查。

import (
	"strconv"
	"testing"

	"github.com/l1jgo/server/internal/config"
	"github.com/l1jgo/server/internal/data"
	gonet "github.com/l1jgo/server/internal/net"
	"github.com/l1jgo/server/internal/net/packet"
	"github.com/l1jgo/server/internal/persist"
	"github.com/l1jgo/server/internal/scripting"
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
	for key, info := range shipDocks {
		p.Inv = world.NewInventory()
		if dock, allowed := CheckShipDock(key.x, key.y, key.mapID, p); !dock || allowed {
			t.Fatalf("%+v：沒有船票不可通行", key)
		}
		p.Inv.AddItem(info.ticketID, 1, "船票", 0, 0, false, 1)
		if _, allowed := CheckShipDock(key.x, key.y, key.mapID, p); allowed != isShipScheduleOpen(info.group) {
			t.Fatalf("%+v：通行=%v", key, allowed)
		}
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
	unequipSlot(sess, p, world.SlotWeapon, deps)
	recalcEquipStats(sess, p, deps)
	RecalcEquipStats(sess, p, deps)
	GiveDrops(p, &world.NpcInfo{ID: 1}, deps)
	handleItemUpgrade(sess, p, &data.ItemUpgrade{}, deps)
	handleNpcPoly(sess, p, 1, deps)
	sendSpeedToAll(p, deps, 1, 10)
	sendBraveToAll(p, deps, 1, 10)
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

// 沒有載入寄賣商城資料時，買賣入口一律回應「不賣」或直接略過。
func TestCnShopWithoutCatalogue(t *testing.T) {
	ws := world.NewState()
	deps := &Deps{World: ws, Log: zap.NewNop()}
	sess := builderSession(t, 1)
	p := &world.PlayerInfo{CharID: 1, SessionID: 1, Session: sess, Inv: world.NewInventory()}
	ws.AddPlayer(p)
	npc := &world.NpcInfo{ID: 5, NpcID: 70001}

	handleCnShopBuy(sess, 70001, 5, deps)
	handleCnShopSell(sess, 70001, 5, deps)
	if n := len(sent(sess)); n != 2 {
		t.Fatalf("應回應兩次「不賣」，實際 %d 個封包", n)
	}
	r := packet.NewReader(packet.NewWriterWithOpcode(0).RawBytes())
	handleCnBuyResult(sess, r, 1, p, npc, deps)
	handleCnSellResult(sess, r, 1, p, npc, deps)
	if len(sent(sess)) != 0 {
		t.Fatal("沒有商城資料時不應有回應")
	}
	// 沒有登入的連線也一樣
	handleCnShopBuy(builderSession(t, 9), 70001, 5, deps)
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

	sendCharResetInfo(p.Session, &persist.CharacterRow{ClassType: 1}, p, &Deps{Log: zap.NewNop()})
	if len(sent(p.Session)) != 0 {
		t.Fatal("沒有腳本時不送配點資訊")
	}
	engine, err := scripting.NewEngine("../../scripts", zap.NewNop())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(engine.Close)
	sendCharResetInfo(p.Session, &persist.CharacterRow{ClassType: 99}, p, &Deps{Log: zap.NewNop(), Scripting: engine})
	sendCharResetInfo(p.Session, &persist.CharacterRow{ClassType: 1, Str: 60, Dex: 1, Con: 12, Wis: 12, Intel: 12, Cha: 12}, p, &Deps{Log: zap.NewNop(), Scripting: engine})
	if n := len(sent(p.Session)); n != 1 {
		t.Fatalf("有效職業應送一個配點封包，實際 %d", n)
	}
	if playerHasInnKey(p, 70012) {
		t.Fatal("沒有鑰匙")
	}
	key := p.Inv.AddItem(innKeyItemID, 1, "鑰匙", 1, 0, false, 1)
	key.InnNpcID = 70012
	if !playerHasInnKey(p, 70012) || playerHasInnKey(p, 70013) {
		t.Fatal("鑰匙只對應自己的旅館")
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
