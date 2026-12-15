package system

import (
	"math/rand/v2"
	"testing"
	"time"

	"github.com/l1jgo/server/internal/world"
)

// 召喚獸、寵物、娃娃、祭司、隨從在各種指令、目標與主人狀態的組合下持續運作，
// 不可 panic，任何一方的 HP/MP 不可為負。
func TestCompanionAIAcrossCommandsAndTargets(t *testing.T) {
	w := newFullWorld(t)
	owner := w.player(t, 1, "主人")
	rival := w.player(t, 2, "對手")
	w.inField(t, owner)
	ws := w.deps.World
	r := rand.New(rand.NewPCG(5, 6))
	var ps panics

	for round := range 260 {
		for _, n := range ws.NpcList() {
			ws.RemoveNpc(n.ID)
		}
		for _, p := range []*world.PlayerInfo{owner, rival} {
			for _, s := range ws.GetSummonsByOwner(p.CharID) {
				ws.RemoveSummon(s.ID)
			}
			for _, pet := range ws.GetPetsByOwner(p.CharID) {
				ws.RemovePet(pet.ID)
			}
			resetPlayer(p, 4)
			p.HP, p.MaxHP, p.MP, p.MaxMP = 500, 1000, 50, 1000
		}
		ws.UpdatePosition(owner.SessionID, sweepX, sweepY, sweepMap, 0)
		ws.UpdatePosition(rival.SessionID, sweepX+int32(r.IntN(3)), sweepY+1, sweepMap, 0)
		switch round % 9 {
		case 1:
			owner.Dead, owner.HP = true, 0
		case 2:
			ws.UpdatePosition(owner.SessionID, sweepX+60, sweepY, sweepMap, 0)
		case 3:
			rival.Dead, rival.HP = true, 0
		case 4:
			rival.AbsoluteBarrier = true
		case 5:
			ws.UpdatePosition(rival.SessionID, sweepX+25, sweepY, sweepMap, 0)
		case 6:
			owner.HP, owner.MP = owner.MaxHP, 0
		}

		mob := w.npc(t, 45005, sweepX+int32(r.IntN(9))-4, sweepY+int32(r.IntN(9))-4)
		if round%11 == 0 {
			mob.Dead, mob.HP = true, 0
		}
		target := func() int32 {
			return []int32{0, mob.ID, mob.ID, 999999}[r.IntN(4)]
		}
		var targets []int32
		for i := range 2 {
			sum := &world.SummonInfo{
				ID: world.NextNpcID(), OwnerCharID: owner.CharID, NpcID: 45005, Level: 20, HP: 100, MaxHP: 100,
				X: sweepX + int32(i), Y: sweepY + int32(r.IntN(12)), MapID: sweepMap,
				Status: world.SummonStatus(1 + r.IntN(6)), AtkDmg: int32(r.IntN(3) * 40), Ranged: int16(1 + r.IntN(2)*8),
				STR: int16(r.IntN(40)), DEX: int16(r.IntN(40)), AggroTarget: target(), HomeX: sweepX, HomeY: sweepY,
				TimerTicks: []int{0, 3, 1000}[r.IntN(3)], Tamed: r.IntN(2) == 0,
			}
			if r.IntN(4) == 0 {
				sum.AggroPlayerID = rival.CharID
			}
			ws.AddSummon(sum)
			targets = append(targets, sum.ID)
		}
		for i, who := range []*world.PlayerInfo{owner, rival} {
			pet := &world.PetInfo{
				ID: world.NextNpcID(), OwnerCharID: who.CharID, NpcID: highWolf, Name: "狗", Level: int16(1 + r.IntN(50)),
				HP: int32(1 + r.IntN(300)), MaxHP: 300, X: sweepX - int32(i), Y: sweepY + int32(r.IntN(12)), MapID: sweepMap,
				Status: world.PetStatus(1 + r.IntN(7)), AtkDmg: int32(r.IntN(3) * 60), Ranged: int16(1 + r.IntN(2)*8),
				STR: int16(r.IntN(40)), DEX: int16(r.IntN(40)), AggroTarget: target(),
			}
			if r.IntN(3) == 0 {
				pet.AggroPlayerID = []int32{rival.CharID, owner.CharID, 999999}[r.IntN(3)]
			}
			ws.AddPet(pet)
			targets = append(targets, pet.ID)
		}
		pets := ws.GetPetsByOwner(owner.CharID)
		if len(pets) > 0 && r.IntN(2) == 0 {
			pets[0].AggroPetID = targets[r.IntN(len(targets))]
		}
		ws.AddDoll(&world.DollInfo{ID: world.NextNpcID(), OwnerCharID: owner.CharID, X: sweepX + 20, Y: sweepY, MapID: sweepMap,
			TimerTicks: []int{1, 100}[r.IntN(2)]})
		ws.AddHierarch(&world.HierarchInfo{ID: world.NextNpcID(), OwnerCharID: owner.CharID, X: sweepX, Y: sweepY + 20, MapID: sweepMap})
		ws.AddFollower(&world.FollowerInfo{ID: world.NextNpcID(), OwnerCharID: owner.CharID, X: sweepX - 3, Y: sweepY, MapID: sweepMap})
		if round%13 == 0 {
			ws.RemovePlayer(rival.SessionID)
		}

		for range 40 {
			ps.run("companion", func() { w.compAI.Update(200 * time.Millisecond) })
			checkVitals(t, "companion", owner)
			checkVitals(t, "companion", rival)
			for _, s := range ws.GetSummonsByOwner(owner.CharID) {
				if s.HP < 0 {
					t.Fatalf("召喚獸 HP=%d", s.HP)
				}
			}
			for _, p := range ws.GetPetsByOwner(owner.CharID) {
				if p.HP < 0 {
					t.Fatalf("寵物 HP=%d", p.HP)
				}
			}
			w.drain()
		}
		if ws.GetByCharID(rival.CharID) == nil {
			ws.AddPlayer(rival)
		}
		if t.Failed() {
			break
		}
	}
	ps.report(t)
}
