package system

// 召喚獸、魔法娃娃、跟隨者、隨身祭司與寵物的 AI 行為。

import (
	"testing"
	"time"

	"github.com/l1jgo/server/internal/world"
)

func chebyshev(ax, ay, bx, by int32) int32 { return chebyshev32(ax, ay, bx, by) }

func (w *fullWorld) companionTick(n int) {
	for range n {
		w.compAI.Update(200 * time.Millisecond)
		w.drain()
	}
}

// inField 把角色移到城外，安全區內的召喚物不會主動攻擊。
func (w *fullWorld) inField(t *testing.T, p *world.PlayerInfo) {
	t.Helper()
	md := w.deps.MapData
	for y := p.Y; y < p.Y+2000; y += 10 {
		safe := false
		for dx := int32(-12); dx <= 12; dx += 2 {
			safe = safe || md.IsSafetyZone(p.MapID, p.X+dx, y)
		}
		if !safe {
			w.deps.World.UpdatePosition(p.SessionID, p.X, y, p.MapID, p.Heading)
			return
		}
	}
	t.Fatal("找不到非安全區")
}

func TestSummonStatusBehaviour(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")
	w.inField(t, p)
	ws := w.deps.World

	spawn := func(dx int32, status world.SummonStatus) *world.SummonInfo {
		sum := &world.SummonInfo{
			ID: world.NextNpcID(), OwnerCharID: p.CharID, NpcID: 45005, Level: 30,
			HP: 500, MaxHP: 500, AtkDmg: 40, Ranged: 1, Status: status,
			X: p.X + dx, Y: p.Y, MapID: p.MapID, HomeX: p.X + dx, HomeY: p.Y,
		}
		ws.AddSummon(sum)
		return sum
	}
	mobAt := func(dx int32) *world.NpcInfo {
		n := w.npc(t, 45005, p.X+dx, p.Y)
		n.Impl, n.HP, n.MaxHP = "L1Monster", 100000, 100000
		return n
	}

	cases := []struct {
		name       string
		status     world.SummonStatus
		start, mob int32 // 相對主人的 X 位移；mob 0 表示沒有怪
		check      func(sum *world.SummonInfo, mob *world.NpcInfo) bool
	}{
		{"攻擊態勢會打附近的怪", world.SummonAggressive, 1, 2, func(_ *world.SummonInfo, m *world.NpcInfo) bool { return m.HP < m.MaxHP }},
		{"攻擊態勢離主人太遠會回來", world.SummonAggressive, 9, 0, func(s *world.SummonInfo, _ *world.NpcInfo) bool { return chebyshev(s.X, s.Y, p.X, p.Y) < 9 }},
		{"攻擊態勢沒目標時跟隨", world.SummonAggressive, 4, 0, func(s *world.SummonInfo, _ *world.NpcInfo) bool { return chebyshev(s.X, s.Y, p.X, p.Y) < 4 }},
		{"防禦態勢不主動攻擊", world.SummonDefensive, 1, 2, func(_ *world.SummonInfo, m *world.NpcInfo) bool { return m.HP == m.MaxHP }},
		{"防禦態勢跟隨主人", world.SummonDefensive, 9, 0, func(s *world.SummonInfo, _ *world.NpcInfo) bool { return chebyshev(s.X, s.Y, p.X, p.Y) < 9 }},
		{"休憩不移動不攻擊", world.SummonRest, 4, 5, func(s *world.SummonInfo, m *world.NpcInfo) bool { return s.X == p.X+4 && m.HP == m.MaxHP }},
		{"散開會遠離主人", world.SummonExtend, 1, 0, func(s *world.SummonInfo, _ *world.NpcInfo) bool { return chebyshev(s.X, s.Y, p.X, p.Y) > 1 }},
		{"警戒會打附近的怪", world.SummonAlert, 1, 2, func(_ *world.SummonInfo, m *world.NpcInfo) bool { return m.HP < m.MaxHP }},
		{"警戒離太遠會回來", world.SummonAlert, 9, 0, func(s *world.SummonInfo, _ *world.NpcInfo) bool { return chebyshev(s.X, s.Y, p.X, p.Y) < 9 }},
	}
	for _, c := range cases {
		sum := spawn(c.start, c.status)
		var mob *world.NpcInfo
		if c.mob != 0 {
			mob = mobAt(c.mob)
		}
		w.companionTick(20)
		if !c.check(sum, mob) {
			t.Errorf("%s：召喚獸 (%d,%d) 主人 (%d,%d)", c.name, sum.X, sum.Y, p.X, p.Y)
		}
		ws.RemoveSummon(sum.ID)
		for _, n := range ws.NpcList() {
			ws.RemoveNpc(n.ID)
		}
	}

	// 換地圖時跟著主人；時間到或主人離線時消失
	far := spawn(1, world.SummonRest)
	p.MapID = 0
	w.companionTick(1)
	if far.MapID != 0 {
		t.Error("召喚獸應跟到主人的地圖")
	}
	p.MapID = sweepMap
	timed := spawn(1, world.SummonRest)
	timed.TimerTicks = 2
	w.companionTick(3)
	if ws.GetSummon(timed.ID) != nil {
		t.Error("時間到應消失")
	}
	ws.RemovePlayer(p.SessionID)
	w.companionTick(1)
	if ws.GetSummon(far.ID) != nil {
		t.Error("主人離線應消失")
	}
}

func TestDollFollowerHierarchBehaviour(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")
	ws := w.deps.World

	doll := &world.DollInfo{ID: world.NextNpcID(), OwnerCharID: p.CharID, X: p.X + 6, Y: p.Y, MapID: p.MapID,
		RegenHPAmount: 10, RegenHPInterval: 2, RegenMPAmount: 7, RegenMPInterval: 2}
	ws.AddDoll(doll)
	h := &world.HierarchInfo{ID: world.NextNpcID(), OwnerCharID: p.CharID, X: p.X + 6, Y: p.Y, MapID: p.MapID,
		MP: 100, MaxMP: 100, TimerTicks: 500, HealThreshold: 9, BuffSkills: []int32{26}}
	ws.AddHierarch(h)
	follower := &world.FollowerInfo{ID: world.NextNpcID(), OwnerCharID: p.CharID, OrigNpcID: 45005,
		X: p.X + 6, Y: p.Y, MapID: p.MapID, SpawnX: p.X + 6, SpawnY: p.Y, SpawnMapID: p.MapID}
	ws.AddFollower(follower)

	p.HP, p.MP = 100, 100
	w.companionTick(12)
	if p.HP <= 100 || p.MP <= 100 {
		t.Errorf("娃娃應回復主人 HP=%d MP=%d", p.HP, p.MP)
	}
	if !p.HasBuff(26) || h.MP >= 100 {
		t.Errorf("祭司應施放增益並消耗 MP=%d", h.MP)
	}
	for name, pos := range map[string][2]int32{"娃娃": {doll.X, doll.Y}, "祭司": {h.X, h.Y}, "跟隨者": {follower.X, follower.Y}} {
		if chebyshev(pos[0], pos[1], p.X, p.Y) >= 6 {
			t.Errorf("%s 應靠近主人 %v", name, pos)
		}
	}

	// 主人走遠：娃娃與祭司瞬移，跟隨者離隊並讓原 NPC 回到原位
	p.X += 40
	before := len(ws.NpcList())
	w.companionTick(1)
	if chebyshev(doll.X, doll.Y, p.X, p.Y) > 2 || chebyshev(h.X, h.Y, p.X, p.Y) > 2 {
		t.Error("娃娃與祭司應瞬移到主人身邊")
	}
	if ws.GetFollowerByOwner(p.CharID) != nil || len(ws.NpcList()) != before+1 {
		t.Error("跟隨者應離隊並重生原 NPC")
	}
	p.MapID = 0
	w.companionTick(1)
	if doll.MapID != 0 || h.MapID != 0 {
		t.Error("娃娃與祭司應跨地圖跟隨")
	}

	// 主人隱身時收起
	p.Invisible = true
	w.companionTick(1)
	if len(ws.GetDollsByOwner(p.CharID)) != 0 || ws.GetHierarch(p.CharID) != nil {
		t.Error("隱身時娃娃與祭司應消失")
	}
}

func TestPetStatusBehaviour(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")
	w.inField(t, p)
	ws := w.deps.World
	spawn := func(dx int32, status world.PetStatus) *world.PetInfo {
		pet := &world.PetInfo{ID: world.NextNpcID(), OwnerCharID: p.CharID, NpcID: highWolf, Level: 30,
			HP: 500, MaxHP: 500, AtkDmg: 40, Ranged: 1, Status: status,
			X: p.X + dx, Y: p.Y, MapID: p.MapID, HomeX: p.X + dx, HomeY: p.Y}
		ws.AddPet(pet)
		return pet
	}
	for _, status := range []world.PetStatus{
		world.PetStatusAggressive, world.PetStatusDefensive, world.PetStatusRest,
		world.PetStatusExtend, world.PetStatusAlert, world.PetStatusWhistle,
	} {
		for _, dx := range []int32{1, 4, 9} {
			pet := spawn(dx, status)
			mob := w.npc(t, 45005, p.X+2, p.Y)
			mob.Impl, mob.HP, mob.MaxHP = "L1Monster", 100000, 100000
			w.companionTick(20)
			attacked := mob.HP < mob.MaxHP
			switch status {
			case world.PetStatusAggressive:
				if dx == 1 && !attacked {
					t.Errorf("攻擊態勢應打怪（距離 %d）", dx)
				}
			case world.PetStatusRest, world.PetStatusDefensive:
				if attacked {
					t.Errorf("狀態 %d 不應主動攻擊（距離 %d）", status, dx)
				}
			}
			ws.RemovePet(pet.ID)
			ws.RemoveNpc(mob.ID)
		}
	}
	orphan := spawn(1, world.PetStatusRest)
	ws.RemovePlayer(p.SessionID)
	w.companionTick(1)
	if ws.GetPet(orphan.ID) != nil {
		t.Error("主人離線的寵物應收回")
	}
}
