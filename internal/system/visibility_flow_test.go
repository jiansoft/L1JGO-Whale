package system

import (
	"testing"

	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/net"
	"github.com/l1jgo/server/internal/world"
)

// 各種實體進入視野時記錄下來，走遠後移除；隱身的人從畫面消失。
func TestVisibilityTracksEveryEntityKind(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")
	other := w.player(t, 2, "乙")
	w.inField(t, p)
	ws := w.deps.World
	ws.UpdatePosition(other.SessionID, p.X+1, p.Y, p.MapID, 0)
	p.Known = world.NewKnownEntities()
	other.PoisonType, other.CurseType = 1, 1

	id := world.NextNpcID
	ws.AddSummon(&world.SummonInfo{ID: id(), OwnerCharID: 2, NpcID: 45005, X: p.X, Y: p.Y + 1, MapID: p.MapID})
	ws.AddDoll(&world.DollInfo{ID: id(), OwnerCharID: 2, X: p.X, Y: p.Y + 1, MapID: p.MapID})
	ws.AddHierarch(&world.HierarchInfo{ID: id(), OwnerCharID: 2, X: p.X, Y: p.Y + 1, MapID: p.MapID})
	ws.AddFollower(&world.FollowerInfo{ID: id(), OwnerCharID: 2, NpcID: 45005, X: p.X, Y: p.Y + 1, MapID: p.MapID})
	ws.AddPet(&world.PetInfo{ID: id(), OwnerCharID: 2, NpcID: highWolf, X: p.X, Y: p.Y + 1, MapID: p.MapID})
	ws.AddGroundItem(&world.GroundItem{ID: id(), ItemID: world.AdenaItemID, Count: 1, X: p.X, Y: p.Y, MapID: p.MapID})
	corpse := w.npc(t, 45005, p.X+2, p.Y)
	corpse.Dead, corpse.DeleteTimer = true, 100

	sys := NewVisibilitySystem(ws, w.deps)
	run := func() {
		sys.Update(0)
		sys.Update(0) // 每兩個 tick 做一次
		w.drain()
	}
	seen := func() []int {
		k := p.Known
		return []int{len(k.Players), len(k.Npcs), len(k.Summons), len(k.Dolls), len(k.Hierarchs), len(k.Followers), len(k.Pets), len(k.GroundItems)}
	}
	run()
	run() // 持續在視野內只更新位置
	for i, n := range seen() {
		if n == 0 {
			t.Errorf("第 %d 類實體沒有被看見：%v", i, seen())
		}
	}

	other.PoisonType, other.CurseType = 4, 0
	delete(p.Known.Players, other.CharID)
	run()
	other.Invisible = true
	run()
	if len(p.Known.Players) != 0 {
		t.Error("隱身的玩家應從畫面移除")
	}
	other.Invisible = false
	run()

	ws.UpdatePosition(p.SessionID, p.X+200, p.Y, p.MapID, 0)
	run()
	for i, n := range seen() {
		if n != 0 {
			t.Errorf("走遠後第 %d 類實體仍在清單：%v", i, seen())
		}
	}
}

// 每個 tick 只更新一半的人，才不會全部擠在同一圈；兩個 tick 以後每個人剛好各更新一次。
func TestVisibilitySpreadsPlayersOverTicks(t *testing.T) {
	w := newFullWorld(t)
	var players []*world.PlayerInfo
	for i, name := range []string{"甲", "乙", "丙", "丁"} {
		p := w.player(t, int32(i+1), name)
		w.inField(t, p)
		p.Known = world.NewKnownEntities()
		players = append(players, p)
	}
	updated := func() (n int) {
		for _, p := range players {
			if len(p.Known.Players) > 0 {
				n++
			}
		}
		return n
	}
	sys := NewVisibilitySystem(w.deps.World, w.deps)
	sys.Update(0)
	if n := updated(); n != 2 {
		t.Errorf("第一個 tick 更新了 %d 個人，應該是一半", n)
	}
	sys.Update(0)
	if n := updated(); n != len(players) {
		t.Errorf("兩個 tick 後更新了 %d 個人，應該是全部", n)
	}
}

// 一個離開、一個同時進來，數量不變時，離開的也要從畫面移除。
func TestVisibilityNoticesSwap(t *testing.T) {
	w := newFullWorld(t)
	p, gone, came := w.player(t, 1, "甲"), w.player(t, 2, "乙"), w.player(t, 3, "丙")
	w.inField(t, p)
	ws := w.deps.World
	p.Known = world.NewKnownEntities()
	ws.UpdatePosition(gone.SessionID, p.X+1, p.Y, p.MapID, 0)
	ws.UpdatePosition(came.SessionID, p.X+300, p.Y, p.MapID, 0)
	left, entered := w.npc(t, 45005, p.X+2, p.Y), w.npc(t, 45005, p.X+300, p.Y)
	sys := NewVisibilitySystem(ws, w.deps)
	sys.refresh(p)

	ws.UpdatePosition(gone.SessionID, p.X+300, p.Y, p.MapID, 0)
	ws.UpdatePosition(came.SessionID, p.X+1, p.Y, p.MapID, 0)
	ws.UpdateNpcPosition(left.ID, p.X+300, p.Y, 0)
	ws.UpdateNpcPosition(entered.ID, p.X+2, p.Y, 0)
	sys.refresh(p)
	if _, ok := p.Known.Players[gone.CharID]; ok || len(p.Known.Players) != 1 {
		t.Errorf("畫面上的玩家=%v，應該只有剛進來的 %d", p.Known.Players, came.CharID)
	}
	if _, ok := p.Known.Npcs[left.ID]; ok {
		t.Errorf("離開的 NPC %d 還在畫面上", left.ID)
	}
	if _, ok := p.Known.Npcs[entered.ID]; !ok {
		t.Errorf("剛進來的 NPC %d 沒有出現", entered.ID)
	}
}

// BenchmarkVisibilityCrowd 是 500 個人擠在同一個畫面、旁邊還有別人和滿地道具時，更新全部人一次要多久。
func BenchmarkVisibilityCrowd(b *testing.B) {
	ws := world.NewState()
	sys := NewVisibilitySystem(ws, &handler.Deps{World: ws})
	for i := range int32(1500) {
		x := 32000 + i%25
		if i >= 500 {
			x += 100 * (i / 5)
		}
		ws.AddPlayer(&world.PlayerInfo{SessionID: uint64(i + 1), Session: newSkillTestSession(b, uint64(i+1)), CharID: i + 1, X: x, Y: 32000 + i%20, MapID: 4, Known: world.NewKnownEntities()})
		ws.AddGroundItem(&world.GroundItem{ID: world.NextGroundItemID(), X: x, Y: 32500, MapID: 4})
	}
	for b.Loop() {
		for range visibilityTurns {
			sys.Update(0)
		}
	}
}

// 人多時分給好幾個 goroutine 一起更新，結果要和一個一個更新一樣，走掉的人也要從每個人的畫面移除。
func TestVisibilityUpdatesCrowdTogether(t *testing.T) {
	const crowd = visibilityShare * 6
	ws, store := world.NewState(), net.NewSessionStore() // 大家的封包都排進同一份待送名單
	var players []*world.PlayerInfo
	for i := range int32(crowd) {
		p := &world.PlayerInfo{SessionID: uint64(i + 1), Session: newSkillTestSession(t, uint64(i+1)), CharID: i + 1, X: 32000 + i%10, Y: 32000 + i/10, MapID: 4, Known: world.NewKnownEntities()}
		store.Add(p.Session)
		ws.AddPlayer(p)
		players = append(players, p)
	}
	hidden := &world.NpcInfo{ID: world.NextNpcID(), NpcID: 45161, Impl: "L1Monster", X: 32000, Y: 32000, MapID: 4, HP: 100, MaxHP: 100, HiddenStatus: world.NpcHiddenSink}
	ws.AddNpc(hidden)

	sys := NewVisibilitySystem(ws, &handler.Deps{World: ws})
	for len(sys.sights) < 4 { // 單核心的電腦也要測到同時更新
		sys.sights = append(sys.sights, &sight{world: ws, still: map[int32]struct{}{}})
	}
	sys.refresh(players...)
	for _, p := range players {
		if len(p.Known.Players) != crowd-1 || len(p.Known.Npcs) != 1 {
			t.Fatalf("%d 看到 %d 個人、%d 個 NPC，應該是 %d 與 1", p.CharID, len(p.Known.Players), len(p.Known.Npcs), crowd-1)
		}
	}
	if hidden.HiddenStatus != world.NpcHiddenSink {
		t.Error("第一次看到時還不該現身")
	}

	gone := players[0]
	ws.UpdatePosition(gone.SessionID, 33000, 33000, 4, 0)
	sys.refresh(players...)
	if len(gone.Known.Players) != 0 || len(gone.Known.Npcs) != 0 {
		t.Errorf("走掉的人還看到 %d 個人", len(gone.Known.Players))
	}
	for _, p := range players[1:] {
		if _, ok := p.Known.Players[gone.CharID]; ok || len(p.Known.Players) != crowd-2 {
			t.Fatalf("%d 的畫面上還有走掉的人，或少了別人：%d 個", p.CharID, len(p.Known.Players))
		}
	}
	if hidden.HiddenStatus != world.NpcHiddenNone {
		t.Error("有人靠近，躲著的怪物應該現身")
	}
	for _, eye := range sys.sights {
		if len(eye.lurked) != 0 {
			t.Error("處理完的現身名單要清掉")
		}
	}
}

// 平常照上次的順序比對就好；順序亂掉、有人離開、隱身、清單被清空時，結果都要一樣正確。
func TestVisibilityFollowsLastOrder(t *testing.T) {
	const crowd = 40
	ws := world.NewState()
	var players []*world.PlayerInfo
	for i := range int32(crowd) {
		p := &world.PlayerInfo{SessionID: uint64(i + 1), Session: newSkillTestSession(t, uint64(i+1)), CharID: i + 1, X: 32000 + i%10, Y: 32000 + i/10, MapID: 4, Known: world.NewKnownEntities()}
		ws.AddPlayer(p)
		players = append(players, p)
	}
	sys, me := NewVisibilitySystem(ws, &handler.Deps{World: ws}), players[0]
	check := func(why string, want int) {
		t.Helper()
		drainSkillTestPackets(me.Session)
		sys.refresh(me)
		me.Session.FlushOutput()
		if len(me.Known.Players) != want || len(me.Known.LastPlayers) != want {
			t.Fatalf("%s：看到 %d 個人、清單 %d 個，應該是 %d", why, len(me.Known.Players), len(me.Known.LastPlayers), want)
		}
		for _, other := range me.Known.LastPlayers {
			if _, ok := me.Known.Players[other.CharID]; !ok || !me.InView(other) || ws.GetByCharID(other.CharID) != other {
				t.Fatalf("%s：%d 不該在畫面上", why, other.CharID)
			}
		}
	}
	check("剛進來", crowd-1)
	check("沒有人動", crowd-1)

	for _, p := range players[3:8] { // 從格子裡拿掉再放回去，順序會改變
		ws.UpdatePosition(p.SessionID, 33000, 33000, 4, 0)
		ws.UpdatePosition(p.SessionID, 32000, 32000, 4, 0)
	}
	check("順序改變", crowd-1)

	for _, p := range players[1:15] { // 一次離開很多人，比最多往後找的人數還多
		ws.UpdatePosition(p.SessionID, 33000, 33000, 4, 0)
	}
	ws.RemovePlayer(players[15].SessionID)
	players[16].Invisible = true
	check("有人走掉、離線、隱身", crowd-17)

	for _, p := range players[1:15] {
		ws.UpdatePosition(p.SessionID, 32000, 32000, 4, 0)
	}
	players[16].Invisible = false
	check("又回來了", crowd-2)

	delete(me.Known.Players, players[20].CharID) // 別的地方改過記錄，上次的清單就不能用
	ws.UpdatePosition(players[21].SessionID, 33000, 33000, 4, 0)
	check("記錄被改過，同時有人離開", crowd-3)
	ws.UpdatePosition(players[21].SessionID, 32000, 32000, 4, 0)

	me.Known.Reset()
	if len(me.Known.LastPlayers) != 0 {
		t.Error("清空畫面時，上次的清單也要清掉")
	}
	me.Known.Players[players[20].CharID] = world.KnownPos{} // 傳送時先放進來的
	check("清空以後", crowd-2)
}
