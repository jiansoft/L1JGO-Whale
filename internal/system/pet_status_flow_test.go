package system

import (
	"testing"

	"github.com/l1jgo/server/internal/world"
)

// 寵物各種指令的行為：太遠或不同地圖就傳到主人身邊；休息時放下仇恨；遠離、警戒、口哨各自移動；
// 被打死時交給寵物系統；主人離線就收走。
func TestPetStatusBehaviours(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")
	w.inField(t, p)
	ws := w.deps.World
	ai := w.compAI
	pet := func(status world.PetStatus, x, y int32) *world.PetInfo {
		info := &world.PetInfo{ID: world.NextNpcID(), OwnerCharID: p.CharID, NpcID: highWolf, Level: 30,
			HP: 500, MaxHP: 500, STR: 60, AtkSpeed: 200, Ranged: 1, Status: status, X: x, Y: y, MapID: p.MapID}
		ws.AddPet(info)
		return info
	}
	tick := func() { ai.tickPets(); w.drain() }
	drop := func(info *world.PetInfo) { ws.RemovePet(info.ID) }

	far := pet(world.PetStatusDefensive, p.X+20, p.Y)
	tick()
	if chebyshev32(far.X, far.Y, p.X, p.Y) > 2 {
		t.Errorf("離太遠應傳回主人身邊：(%d,%d)", far.X, far.Y)
	}
	far.MapID = 0
	tick()
	if far.MapID != p.MapID {
		t.Error("不同地圖應傳到主人所在地圖")
	}
	drop(far)

	rest := pet(world.PetStatusRest, p.X+2, p.Y)
	rest.AggroTarget, rest.AggroPlayerID = 123, 456
	tick()
	if rest.AggroTarget != 0 || rest.AggroPlayerID != 0 {
		t.Error("休息應放下仇恨")
	}
	drop(rest)

	extend := pet(world.PetStatusExtend, p.X+1, p.Y)
	tick()
	if chebyshev32(extend.X, extend.Y, p.X, p.Y) < 2 {
		t.Errorf("遠離指令應離主人更遠：(%d,%d)", extend.X, extend.Y)
	}
	drop(extend)

	alert := pet(world.PetStatusAlert, p.X+8, p.Y)
	alert.HomeX, alert.HomeY = p.X+2, p.Y
	tick()
	if alert.X == p.X+8 {
		t.Error("警戒寵物離崗位太遠應走回去")
	}
	drop(alert)

	whistle := pet(world.PetStatusWhistle, p.X+4, p.Y)
	for range 20 {
		tick()
	}
	if whistle.Status != world.PetStatusRest || chebyshev32(whistle.X, whistle.Y, p.X, p.Y) > 2 {
		t.Errorf("口哨召回後應走到身邊並休息：狀態=%d (%d,%d)", whistle.Status, whistle.X, whistle.Y)
	}
	drop(whistle)

	// 寵物比賽：主動模式追著目標寵物並攻擊
	a, b := pet(world.PetStatusAggressive, p.X+1, p.Y), pet(world.PetStatusRest, p.X+3, p.Y)
	a.AggroPetID = b.ID
	for range 30 {
		tick()
	}
	if b.HP >= b.MaxHP {
		t.Error("比賽中的寵物應打到對手")
	}
	a.AggroPetID = 99999999
	a.AttackTimer = 0
	tick()
	if a.AggroPetID != 0 {
		t.Error("對手不在時應放下目標")
	}
	drop(a)
	drop(b)

	// 主人離線：寵物收走
	orphan := pet(world.PetStatusRest, p.X, p.Y)
	orphan.OwnerCharID = 424242
	tick()
	if ws.GetPet(orphan.ID) != nil {
		t.Error("主人不在線上時寵物應收走")
	}
}
