package system

import (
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

func TestCharResetFlow(t *testing.T) {
	deps := newFlowDeps(t)
	engine, err := scripting.NewEngine("../../scripts", zap.NewNop())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(engine.Close)
	deps.Scripting = engine
	s := NewCharResetSystem(deps)
	p, sess := newFlowPlayer(t, deps, 1, "甲")
	p.ClassType, p.Level = 1, 55
	d := engine.GetCharCreateData(1)
	p.Str, p.Intel, p.Wis = int16(d.BaseSTR)+5, int16(d.BaseINT), int16(d.BaseWIS)
	p.Dex, p.Con, p.Cha = int16(d.BaseDEX), int16(d.BaseCON), int16(d.BaseCHA)
	drainAll := func() { drainSkillTestPackets(sess) }

	s.Start(sess, p) // 沒有回憶蠟燭
	if p.InCharReset {
		t.Fatal("缺道具不可開始")
	}
	give(t, deps, p, 49142, 1)
	s.Start(sess, p)
	drainAll()
	s.Start(sess, p)
	if !p.InCharReset || p.Level != 1 || p.Str != int16(d.BaseSTR) {
		t.Fatalf("開始後 Lv=%d Str=%d", p.Level, p.Str)
	}

	base := [6]int16{int16(d.BaseSTR), int16(d.BaseINT), int16(d.BaseWIS), int16(d.BaseDEX), int16(d.BaseCON), int16(d.BaseCHA)}
	s.ResetStage1(sess, p, base[0]-1, base[1], base[2], base[3], base[4], base[5])
	s.ResetStage1(sess, p, base[0], base[1], base[2], base[3], base[4], base[5]) // 點數沒分完
	if p.Str != base[0] {
		t.Fatal("無效分配不應套用")
	}
	s.ResetStage1(sess, p, base[0]+int16(d.BonusAmount), base[1], base[2], base[3], base[4], base[5])
	drainAll()
	if p.Str != base[0]+int16(d.BonusAmount) {
		t.Fatalf("Str=%d", p.Str)
	}

	p.ResetMaxLevel = 20
	for kind := byte(1); kind <= 6; kind++ {
		s.ResetStage2(sess, p, kind)
		drainAll()
	}
	s.ResetStage2(sess, p, 0)
	s.ResetStage2(sess, p, 7) // 1+7=8，可再升 10
	drainAll()
	if p.ResetTempLevel != 18 {
		t.Fatalf("暫時等級=%d", p.ResetTempLevel)
	}
	s.ResetStage2(sess, p, 7) // 剩 2 級，不可升 10
	s.ResetStage2(sess, p, 0)
	s.ResetStage2(sess, p, 0)
	drainAll()
	str := p.Str
	s.ResetStage2(sess, p, 1) // 已達上限
	if p.ResetTempLevel != 20 || p.Str != str {
		t.Fatalf("超過上限 Lv=%d Str=%d", p.ResetTempLevel, p.Str)
	}
	s.ResetStage2Finish(sess, p, 6)
	if p.InCharReset || p.Level != 20 || total(p, 49142) != 0 || p.X != 32628 || p.MapID != 4 {
		t.Fatalf("完成後 Lv=%d 蠟燭=%d 座標=%d", p.Level, total(p, 49142), p.X)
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
