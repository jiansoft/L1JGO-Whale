package system

import (
	"testing"

	"github.com/l1jgo/server/internal/world"
)

func newRace(t *testing.T, players int) (*fullWorld, *PolyRaceSystem, []*world.PlayerInfo) {
	t.Helper()
	w := newFullWorld(t)
	s := NewPolyRaceSystem(w.deps.World, w.deps)
	w.deps.PolyRace = s
	w.deps.World.AddDoor(&world.DoorInfo{ID: 1, MapID: polyRaceMapID, X: 32762, Y: 32848})
	list := make([]*world.PlayerInfo, players)
	for i := range list {
		list[i] = w.player(t, int32(i+1), "選手")
		give(t, w.deps, list[i], world.AdenaItemID, 5000)
	}
	_ = s.Phase()
	return w, s, list
}

func (s *PolyRaceSystem) run(w *fullWorld, n int) {
	for range n {
		s.Update(0)
	}
	w.drain()
}

// step 把選手放到賽道上的一格。
func (s *PolyRaceSystem) step(w *fullWorld, p *world.PlayerInfo, x, y int32) {
	w.deps.World.UpdatePosition(p.SessionID, x, y, p.MapID, 0)
	s.Moved(p)
}

// lap 依序通過所有檢查點。
func (s *PolyRaceSystem) lap(w *fullWorld, p *world.PlayerInfo) {
	for _, z := range polyRaceCheckpoints {
		x, y := z.x1, z.y1
		if x == raceLow {
			x = z.x2
		}
		if y == raceLow {
			y = z.y2
		}
		s.step(w, p, x, y)
	}
	w.drain()
}

func TestPolyRaceJoin(t *testing.T) {
	w, s, p := newRace(t, 13)
	join := func(p *world.PlayerInfo) [][]byte {
		drainSkillTestPackets(p.Session)
		s.Join(p.Session, p)
		return drainSkillTestPackets(p.Session)
	}
	p[0].Level = 29
	if !hasServerMessage(join(p[0]), 1273) {
		t.Fatal("30 級以上才能參加")
	}
	p[0].Level = 30
	poor := w.player(t, 50, "窮人")
	if !hasServerMessage(join(poor), 189) {
		t.Fatal("報名要 1000 金幣")
	}
	if !hasServerMessage(join(p[0]), 1253) || !hasServerMessage(join(p[0]), 1254) || countOf(p[0], world.AdenaItemID) != 4000 {
		t.Fatalf("重複報名不能再收費：%d", countOf(p[0], world.AdenaItemID))
	}
	join(p[1])
	if s.state != polyRaceEnter || p[0].PendingYesNoType != polyRaceAskEnter || p[1].PendingYesNoType != polyRaceAskEnter {
		t.Fatal("滿 2 人要詢問進場")
	}
	s.Answer(p[0], true)
	s.Answer(p[1], false)
	s.Answer(p[1], true) // 已經拒絕過
	if p[0].MapID != polyRaceMapID || p[1].MapID == polyRaceMapID || len(s.racers) != 1 {
		t.Fatalf("同意的進場、拒絕的不進場：%d 人", len(s.racers))
	}
	for _, late := range p[2:11] { // 進場期間直接入場
		join(late)
		w.drain()
	}
	if len(s.racers) != polyRaceMax {
		t.Fatalf("應有 10 人：%d", len(s.racers))
	}
	join(p[11])
	if countOf(p[11], world.AdenaItemID) != 5000 || len(s.racers) != polyRaceMax {
		t.Fatal("額滿時不收費")
	}
	s.Leave(p[10])
	if len(s.racers) != polyRaceMax-1 {
		t.Fatal("離線的玩家退出比賽")
	}
	s.run(w, polyRaceWait+polyRaceCheck)
	if s.state != polyRaceReady || !hasServerMessage(join(p[12]), 1182) {
		t.Fatalf("比賽開始後不能報名：%d", s.state)
	}
}

func TestPolyRaceNeedsTwoRacers(t *testing.T) {
	w, s, p := newRace(t, 2)
	s.Update(0)
	s.Join(p[0].Session, p[0])
	s.Join(p[1].Session, p[1])
	s.Answer(p[0], true)
	s.run(w, polyRaceWait+polyRaceCheck) // 乙一直沒有回答
	if s.state != polyRaceOver || countOf(p[0], world.AdenaItemID) != 5000 {
		t.Fatalf("人數不足要退費：%d", countOf(p[0], world.AdenaItemID))
	}
	s.run(w, polyRaceLeave)
	if s.state != polyRaceIdle || p[0].MapID != 4 || len(s.orders) != 0 {
		t.Fatal("要送回村莊並重新開放報名")
	}
}

func startRace(t *testing.T) (*fullWorld, *PolyRaceSystem, []*world.PlayerInfo) {
	t.Helper()
	w, s, p := newRace(t, 2)
	for _, one := range p {
		s.Join(one.Session, one)
	}
	for _, one := range p {
		s.Answer(one, true)
	}
	s.run(w, polyRaceWait+polyRaceCheck)
	if s.state != polyRaceReady || p[0].TempCharGfx == 0 || p[0].BraveSpeed != 5 || p[0].MoveSpeed != 1 {
		t.Fatalf("開始時要變身加速：外型 %d 速度 %d %d", p[0].TempCharGfx, p[0].BraveSpeed, p[0].MoveSpeed)
	}
	s.step(w, p[0], 32762, 32845)
	if s.racers[0].check != 0 {
		t.Fatal("倒數時不計算檢查點")
	}
	s.run(w, polyRaceCountdown)
	if s.state != polyRaceRunning || !w.deps.World.GetDoorsByMap(polyRaceMapID)[0].IsPassable() {
		t.Fatal("倒數結束要開門")
	}
	return w, s, p
}

func TestPolyRaceWinner(t *testing.T) {
	w, s, p := startRace(t)
	outsider := w.player(t, 9, "觀眾")
	s.Moved(outsider)
	s.step(w, p[1], 32762, 32845)
	s.run(w, polyRaceCompare)
	if s.ranking[0].player != p[1] {
		t.Fatal("乙目前領先")
	}
	s.run(w, polyRaceCompare)

	// 機關：冷卻 4 秒
	s.run(w, polyRaceTrapDelay)
	p[1].BraveSpeed = 0
	s.step(w, p[1], 32762, 32811)
	if p[1].BraveSpeed != 5 {
		t.Fatal("加速機關")
	}
	p[1].BraveSpeed = 0
	s.step(w, p[1], 32762, 32812)
	if p[1].BraveSpeed != 0 {
		t.Fatal("冷卻中不再觸發")
	}
	w.deps.Polymorph.UndoPoly(p[1])
	s.step(w, p[1], 32749, 32811)
	if p[1].TempCharGfx == 0 {
		t.Fatal("變身機關")
	}

	for lap := range polyRaceLaps {
		if s.state != polyRaceRunning {
			t.Fatalf("第 %d 圈就結束了", lap)
		}
		s.lap(w, p[0])
	}
	if s.state != polyRaceOver || s.winner == nil || s.winner.player != p[0] {
		t.Fatal("跑完 4 圈獲勝")
	}
	s.run(w, polyRaceLeave)
	if countOf(p[0], polyRacePrize) != 1 || countOf(p[1], polyRacePrize) != 0 {
		t.Fatal("只有勝者有獎品")
	}
	for _, one := range p {
		if one.MapID != 4 || one.TempCharGfx != 0 || one.BraveSpeed != 0 {
			t.Fatalf("回村後要恢復：地圖 %d 外型 %d 速度 %d", one.MapID, one.TempCharGfx, one.BraveSpeed)
		}
	}
	if s.state != polyRaceIdle || len(s.racers) != 0 || w.deps.World.GetDoorsByMap(polyRaceMapID)[0].IsPassable() {
		t.Fatal("要關門並準備下一場")
	}
}

func TestPolyRaceTimeLimit(t *testing.T) {
	w, s, p := startRace(t)
	w.deps.World.UpdatePosition(p[1].SessionID, sweepX, sweepY, sweepMap, 0)
	s.run(w, polyRaceLimit)
	if s.state != polyRaceOver || s.winner != nil || len(s.racers) != 1 {
		t.Fatalf("時間到沒有勝者，離開賽場的不算：%d 人", len(s.racers))
	}
	s.run(w, polyRaceLeave)
	if countOf(p[0], polyRacePrize) != 0 {
		t.Fatal("沒有勝者就沒有獎品")
	}
}
