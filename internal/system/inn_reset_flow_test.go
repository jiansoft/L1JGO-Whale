package system

import (
	"math"
	"slices"
	"testing"

	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/persist"
	"github.com/l1jgo/server/internal/scripting"
	"github.com/l1jgo/server/internal/world"
	"go.uber.org/zap"
)

const flowInnNpc = int32(70012)

func newInnFlow(t *testing.T) (*InnSystem, *handler.Deps) {
	t.Helper()
	deps := newFlowDeps(t)
	deps.ItemCreate = NewItemCreateSystem(deps)
	deps.InnRooms = map[int32]map[int32]*persist.InnRoom{flowInnNpc: {0: {NpcID: flowInnNpc}, 1: {NpcID: flowInnNpc, RoomNumber: 1}}}
	return NewInnSystem(deps), deps
}

func TestInnRentAndReturn(t *testing.T) {
	s, deps := newInnFlow(t)
	p, sess := newFlowPlayer(t, deps, 1, "甲")
	give(t, deps, p, world.AdenaItemID, 1000)
	rent := func(amount int32) {
		s.RentRoom(sess, p, 900, flowInnNpc, amount)
		drainSkillTestPackets(sess)
	}

	rent(4) // 1200，錢不夠
	p.PendingInnRoomNum = 5
	rent(1) // 房間不存在
	if total(p, world.AdenaItemID) != 1000 || total(p, innKeyItemID) != 0 {
		t.Fatalf("金=%d 鑰匙=%d", total(p, world.AdenaItemID), total(p, innKeyItemID))
	}
	p.PendingInnRoomNum = 0
	rent(2)
	if total(p, world.AdenaItemID) != 400 || total(p, innKeyItemID) != 2 {
		t.Fatalf("租房後 金=%d 鑰匙=%d", total(p, world.AdenaItemID), total(p, innKeyItemID))
	}
	rent(1) // 房間仍在租期內
	if total(p, world.AdenaItemID) != 400 {
		t.Fatal("租期內不可重複租")
	}
	s.ReturnRoom(sess, p, 900, flowInnNpc)
	// 退房：未到期退 60，每支鑰匙退 20
	if total(p, world.AdenaItemID) != 500 || total(p, innKeyItemID) != 0 || deps.InnRooms[flowInnNpc][0].LodgerID != 0 {
		t.Fatalf("退房後 金=%d 鑰匙=%d", total(p, world.AdenaItemID), total(p, innKeyItemID))
	}
	s.ReturnRoom(sess, p, 900, flowInnNpc)
	s.ReturnRoom(sess, p, 900, 1)
}

// newResetFlow 建立一名 55 級騎士：等級屬性點 5 點全加在力量、用過 2 瓶萬能藥（加在體質），
// 身上有 +3 力量的裝備與 +5 敏捷的 buff，背包有回憶蠟燭。
func newResetFlow(t *testing.T) (*CharResetSystem, *handler.Deps, *world.PlayerInfo, world.StatBlock) {
	t.Helper()
	deps := newFlowDeps(t)
	engine := scripting.NewEngine(zap.NewNop())
	deps.Scripting = engine
	d := engine.GetCharCreateData(1)
	base := world.StatBlock{
		Str: int16(d.BaseSTR + d.BonusAmount + 5), Intel: int16(d.BaseINT), Wis: int16(d.BaseWIS),
		Dex: int16(d.BaseDEX), Con: int16(d.BaseCON + 2), Cha: int16(d.BaseCHA), MaxHP: 900, MaxMP: 100,
	}
	if got := statTotal(base); got != 82 {
		t.Fatalf("騎士初始總點數應為 75，目前基礎值合計=%d", got)
	}
	p, _ := newFlowPlayer(t, deps, 1, "甲")
	p.ClassType, p.Level, p.BonusStats, p.ElixirStats = 1, 55, 5, 2
	p.Str, p.Intel, p.Wis = base.Str+3, base.Intel, base.Wis
	p.Dex, p.Con, p.Cha = base.Dex+5, base.Con, base.Cha
	p.HP, p.MP, p.MaxHP, p.MaxMP = 700, 80, base.MaxHP, base.MaxMP
	p.EquipBonuses.AddStr = 3
	p.AddBuff(&world.ActiveBuff{SkillID: 42, DeltaDex: 5, TicksLeft: 1000})
	give(t, deps, p, 49142, 1)
	return NewCharResetSystem(deps), deps, p, base
}

// 重置到一半斷線或自動存檔，存下來的必須是重置前的角色。
func TestCharResetInterruptedKeepsCharacter(t *testing.T) {
	s, _, p, base := newResetFlow(t)
	s.Start(p.Session, p)
	s.ResetStage2(p.Session, p, 0)
	drainSkillTestPackets(p.Session)
	row := handler.CharacterSaveRow(p)
	if row.Level != 55 || row.Str != base.Str || row.Dex != base.Dex || row.Con != base.Con ||
		row.MaxHP != base.MaxHP || row.MaxMP != base.MaxMP || row.HP != 700 || row.MP != 80 {
		t.Fatalf("存檔應保留重置前的狀態: %+v", row)
	}
}

func TestCharResetFlow(t *testing.T) {
	s, deps, p, base := newResetFlow(t)
	sess := p.Session
	d := deps.Scripting.GetCharCreateData(1)
	drainAll := func() { drainSkillTestPackets(sess) }

	s.Start(sess, p)
	s.Start(sess, p) // 重置中再次觸發不影響
	drainAll()
	// 裝備與 buff 加成不能換成等級
	if !p.InCharReset || p.Level != 1 || p.Str != int16(d.BaseSTR) || p.ResetMaxLevel != 55 {
		t.Fatalf("開始後 Lv=%d Str=%d 目標=%d", p.Level, p.Str, p.ResetMaxLevel)
	}

	knight := [6]int16{int16(d.BaseSTR), int16(d.BaseINT), int16(d.BaseWIS), int16(d.BaseDEX), int16(d.BaseCON), int16(d.BaseCHA)}
	s.ResetStage1(sess, p, knight[0]-1, knight[1], knight[2], knight[3], knight[4], knight[5])
	s.ResetStage1(sess, p, knight[0], knight[1], knight[2], knight[3], knight[4], knight[5]) // 點數沒分完
	if p.Str != knight[0] {
		t.Fatal("無效分配不應套用")
	}
	start := knight[0] + int16(d.BonusAmount)
	s.ResetStage1(sess, p, start, knight[1], knight[2], knight[3], knight[4], knight[5])
	drainAll()
	if p.Str != start {
		t.Fatalf("Str=%d", p.Str)
	}

	for range 4 {
		s.ResetStage2(sess, p, 7)
		drainAll()
	}
	for range 6 { // 只有 5 點可加
		s.ResetStage2(sess, p, 1)
		drainAll()
	}
	if p.ResetTempLevel != 46 || p.Str != start+5 {
		t.Fatalf("屬性點上限 Lv=%d Str=%d", p.ResetTempLevel, p.Str)
	}
	s.ResetStage2(sess, p, 7) // 剩 9 級，不可升 10
	for range 10 {
		s.ResetStage2(sess, p, 0)
		drainAll()
	}
	s.ResetStage2Finish(sess, p, 1) // 點數已用完
	drainAll()
	if p.ResetTempLevel != 55 || p.Str != start+5 || !p.InCharReset {
		t.Fatalf("等萬能藥分配 Lv=%d Str=%d", p.ResetTempLevel, p.Str)
	}

	s.ResetStage3(sess, p, p.Str, p.Intel, p.Wis, p.Dex, p.Con+3, p.Cha)   // 超過萬能藥點數
	s.ResetStage3(sess, p, p.Str-1, p.Intel, p.Wis, p.Dex, p.Con+2, p.Cha) // 不可搬移已分配的點
	if !p.InCharReset {
		t.Fatal("不合法的分配不應完成重置")
	}
	s.ResetStage3(sess, p, p.Str, p.Intel, p.Wis, p.Dex, p.Con+2, p.Cha)
	drainAll()

	// 重新分配的初始能力要記下來，加成跟著更新並存檔
	if want := int16(start); p.Initial.Str != want || p.InitBonus.Dmg != p.Initial.Bonus(1).Dmg || p.InitBonus.Dmg == 0 ||
		!slices.Equal(handler.CharacterSaveRow(p).InitialStats, p.Initial.Values()) || p.ResetInitial.Str != 0 {
		t.Fatalf("初始能力 %+v 加成 %+v", p.Initial, p.InitBonus)
	}
	if p.InCharReset || p.Level != 55 || total(p, 49142) != 0 || p.X != 32628 || p.MapID != 4 {
		t.Fatalf("完成後 Lv=%d 蠟燭=%d 座標=%d", p.Level, total(p, 49142), p.X)
	}
	if p.Str != base.Str+3 || p.Con != base.Con || p.Dex != base.Dex+5 {
		t.Fatalf("加成要疊回去 Str=%d Con=%d Dex=%d", p.Str, p.Con, p.Dex)
	}
	if row := handler.CharacterSaveRow(p); row.Str != base.Str || row.Con != base.Con || row.Dex != base.Dex {
		t.Fatalf("存檔基礎值 Str=%d Con=%d Dex=%d", row.Str, row.Con, row.Dex)
	}
}

// 提早按完成時等級要回到目標等級，不可掉級。
func TestCharResetEarlyFinishKeepsLevel(t *testing.T) {
	s, _, p, _ := newResetFlow(t)
	p.ElixirStats, p.Con = 0, p.Con-2
	s.Start(p.Session, p)
	s.ResetStage2Finish(p.Session, p, 0)
	drainSkillTestPackets(p.Session)
	if p.InCharReset || p.Level != 55 {
		t.Fatalf("Lv=%d", p.Level)
	}
}

// 鑰匙數量由客戶端送來，300*amount 會溢位；目前靠超重檢查擋下，這裡釘住該行為。

func TestInnRentHugeAmountRejected(t *testing.T) {
	s, deps := newInnFlow(t)
	p, sess := newFlowPlayer(t, deps, 1, "甲")
	give(t, deps, p, world.AdenaItemID, 1000)
	s.RentRoom(sess, p, 900, flowInnNpc, 10_000_000) // 300*10,000,000 溢位為 -1,294,967,296
	if got := total(p, world.AdenaItemID); got > 1000 || total(p, innKeyItemID) != 0 {
		t.Fatalf("金幣=%d 鑰匙=%d", got, total(p, innKeyItemID))
	}
}

// TestInnKeyAmountLimit 鑰匙數量由客戶端提供，超過上限（含會讓總價溢位的數量）一律拒絕。
func TestInnKeyAmountLimit(t *testing.T) {
	s, deps := newInnFlow(t)
	p, sess := newFlowPlayer(t, deps, 1, "甲")
	give(t, deps, p, world.AdenaItemID, 100_000)
	// 300 × 7158279 在 int32 會變成負數；300 × 14316559 會繞回 404
	for _, amount := range []int32{0, -1, 9, 7_158_279, 14_316_559, math.MaxInt32} {
		p.PendingInnRoomNum = 0
		s.RentRoom(sess, p, 900, flowInnNpc, amount)
		drainSkillTestPackets(sess)
		if total(p, world.AdenaItemID) != 100_000 || total(p, innKeyItemID) != 0 {
			t.Fatalf("數量 %d：金=%d 鑰匙=%d", amount, total(p, world.AdenaItemID), total(p, innKeyItemID))
		}
	}
	p.PendingInnRoomNum = 0
	s.RentRoom(sess, p, 900, flowInnNpc, 8)
	if total(p, world.AdenaItemID) != 100_000-8*300 || total(p, innKeyItemID) != 8 {
		t.Fatalf("上限 8 把應可租：金=%d 鑰匙=%d", total(p, world.AdenaItemID), total(p, innKeyItemID))
	}
}

// 每一種屬性都能在升級時加一點；到頂之後加點會退回；最後一點與沒有萬能藥時直接完成。
func TestCharResetEveryStat(t *testing.T) {
	s, deps, p, _ := newResetFlow(t)
	sess := p.Session
	d := deps.Scripting.GetCharCreateData(1)
	p.ElixirStats = 0
	s.Start(sess, p)
	s.ResetStage1(sess, p, int16(d.BaseSTR+d.BonusAmount), int16(d.BaseINT), int16(d.BaseWIS), int16(d.BaseDEX), int16(d.BaseCON), int16(d.BaseCHA))
	for range 4 {
		s.ResetStage2(sess, p, 7)
	}
	before := p.ResetStats
	for _, kind := range []byte{2, 3, 4, 5} {
		s.ResetStage2(sess, p, kind)
	}
	got := p.ResetStats
	if got.Intel != before.Intel+1 || got.Wis != before.Wis+1 || got.Dex != before.Dex+1 || got.Con != before.Con+1 {
		t.Fatalf("各屬性應各加一點：%+v → %+v", before, got)
	}
	for p.ResetTempLevel < p.ResetMaxLevel {
		s.ResetStage2(sess, p, 0)
	}
	// 已到最高等級：加點升級失敗，屬性退回
	cha := p.ResetStats.Cha
	s.ResetStage2(sess, p, 6)
	if p.ResetStats.Cha != cha {
		t.Fatal("無法升級時加的點應退回")
	}
	s.ResetStage2(sess, p, 0)
	// 還有一點：用最後一點加魅力後直接完成（沒有萬能藥）
	s.ResetStage2Finish(sess, p, 6)
	drainSkillTestPackets(sess)
	if p.InCharReset || p.Cha != cha+1 {
		t.Fatalf("完成後 重置中=%v 魅力=%d", p.InCharReset, p.Cha)
	}
	for _, attr := range []byte{1, 2, 3, 4, 5, 6, 9} {
		s.applyLastAttr(p, attr)
	}
}
