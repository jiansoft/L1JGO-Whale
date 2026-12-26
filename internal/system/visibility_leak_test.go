package system

import (
	"runtime"
	"testing"
	"time"
	"weak"

	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/world"
)

// 離線的人要能被回收：不可以還留在更新畫面的暫存清單裡，也不可以被其他離線的人留住。
func TestLeaversAreCollected(t *testing.T) {
	ws := world.NewState()
	s := NewVisibilitySystem(ws, &handler.Deps{World: ws})
	enter := func(id int32) weak.Pointer[world.PlayerInfo] {
		p := &world.PlayerInfo{SessionID: uint64(id), CharID: id, Session: newSkillTestSession(t, uint64(id)), X: 100 + id%5, Y: 100, MapID: 4, HP: 10, MaxHP: 10, Known: world.NewKnownEntities()}
		ws.AddPlayer(p)
		return weak.Make(p)
	}
	look := func() {
		for range visibilityTurns {
			s.Update(time.Millisecond)
		}
		ws.GetNearbyPlayers(100, 100, 4, 0)
	}

	stays := enter(1)
	var left []weak.Pointer[world.PlayerInfo]
	for round := range int32(3) { // 一批人來了又走，下一批人比較少，蓋不掉上一批留下的
		for i := range 30 - round*10 {
			left = append(left, enter(100*(round+1)+i))
		}
		look()
		for i := range 30 - round*10 {
			ws.RemovePlayer(uint64(100*(round+1) + i))
		}
	}
	look()
	kept := left[3].Value() // 別的地方還記著其中一個人時，不可以連累其他人
	runtime.GC()
	held := 0
	for _, p := range left {
		if v := p.Value(); v != nil && v != kept {
			held++
		}
	}
	runtime.KeepAlive(s) // 伺服器開著時這些清單一直都在
	runtime.KeepAlive(kept)
	if held > 0 {
		t.Errorf("%d 個離線的人裡，有 %d 個還不能回收", len(left), held)
	}
	if stays.Value() == nil || len(ws.GetNearbyPlayers(100, 100, 4, 0)) != 1 {
		t.Error("還在線上的人應該留著")
	}
}
