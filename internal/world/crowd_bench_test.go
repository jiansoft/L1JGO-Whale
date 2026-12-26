package world

import "testing"

// crowdedWorld 是 5,000 人分在 40 個練功的地方，每個地方約 60×60 格，旁邊還有站著不動的怪物。
func crowdedWorld() (*State, []*PlayerInfo) {
	s := NewState()
	var players []*PlayerInfo
	for i := range int32(5000) {
		x, y := 32600+i%40*200+i*7%60, 32600+i*13%60
		p := &PlayerInfo{SessionID: uint64(i + 1), CharID: i + 1, X: x, Y: y, MapID: 4}
		s.AddPlayer(p)
		players = append(players, p)
	}
	for i := range int32(30000) {
		s.AddNpc(&NpcInfo{ID: 200_000_000 + i, X: 32000 + i%300*30, Y: 32000 + i/300*30, MapID: 4})
	}
	return s, players
}

// BenchmarkCrowdWalk 是一個人走一步，再找出畫面內看得到這一步的人。
func BenchmarkCrowdWalk(b *testing.B) {
	s, players := crowdedWorld()
	seen, i := 0, 0
	for b.Loop() {
		p := players[i%len(players)]
		step := int32(1 - i/len(players)%2*2) // 大家走一步，再走回來
		s.UpdatePosition(p.SessionID, p.X+step, p.Y, p.MapID, 0)
		s.EachNearbyInShow(p.X, p.Y, p.MapID, p.SessionID, p.ShowID, func(*PlayerInfo) { seen++ })
		i++
	}
	if seen == 0 {
		b.Fatal("旁邊應該有人")
	}
}

// BenchmarkNobodyAround 是一隻怪物確認附近有沒有人。
func BenchmarkNobodyAround(b *testing.B) {
	s, _ := crowdedWorld()
	npcs, i, alone := s.NpcList(), 0, 0
	for b.Loop() {
		if npc := npcs[i%len(npcs)]; s.NobodyAround(npc.X, npc.Y, npc.MapID) {
			alone++
		}
		i++
	}
	if alone == 0 {
		b.Fatal("大部分怪物附近應該沒有人")
	}
}
