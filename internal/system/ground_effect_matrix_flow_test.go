package system

import (
	"testing"
	"time"

	"github.com/l1jgo/server/internal/world"
)

// 每種地面效果作用在各種狀態的玩家與怪物上：免疫者不受傷、被打死的 HP 歸零而非負值，
// 效果到期後從世界移除。
func TestGroundEffectsOnPlayersAndMonsters(t *testing.T) {
	w := newFullWorld(t)
	owner := w.player(t, 1, "施放者")
	foe := w.player(t, 2, "敵人")
	ally := w.player(t, 3, "盟友")
	w.inField(t, owner)
	ws := w.deps.World
	sys := NewGroundEffectSystem(ws, w.deps)
	mob := w.npc(t, 45008, owner.X+1, owner.Y)

	states := []func(){
		func() {},
		func() { foe.AbsoluteBarrier = true; mob.AddDebuff(78, 500) },
		func() { foe.AddBuff(activeBuff(157, 500)); mob.AddDebuff(157, 500) },
		func() { foe.AddBuff(activeBuff(68, 500)); foe.Sleeped = true; mob.Sleeped = true },
		func() { foe.HP, mob.HP = 1, 1 },
		func() { foe.Dead, foe.HP, mob.Dead, mob.HP = true, 0, true, 0 },
		func() { mob.MP, mob.MaxMP = 0, 100; mob.FireRes, foe.FireRes = 200, -200 },
	}
	for typ := world.GroundEffectFireWall; typ <= world.GroundEffectFreezingBreath; typ++ {
		for i, state := range states {
			for _, p := range []*world.PlayerInfo{owner, foe, ally} {
				resetPlayer(p, 0)
				p.HP, p.MaxHP, p.MP, p.MaxMP = 1000, 1000, 10, 100
			}
			owner.ClanID, ally.ClanID = 7, 7
			ws.UpdatePosition(foe.SessionID, owner.X+1, owner.Y+1, owner.MapID, 0)
			ws.UpdatePosition(ally.SessionID, owner.X, owner.Y+1, owner.MapID, 0)
			mob.HP, mob.Dead, mob.ActiveDebuffs, mob.Sleeped, mob.FireRes = mob.MaxHP, false, nil, false, 0
			state()

			effect := &world.GroundEffect{
				ID: world.NextNpcID(), Type: typ, X: owner.X, Y: owner.Y, MapID: owner.MapID,
				OwnerCharID: owner.CharID, OwnerSession: owner.SessionID, OwnerClanID: 7, OwnerIntel: 30, TicksLeft: 60,
			}
			if typ == world.GroundEffectTomb {
				owner.TombEffectID = effect.ID
			}
			ws.AddGroundEffect(effect)
			for range 61 {
				sys.Update(200 * time.Millisecond)
				for _, p := range []*world.PlayerInfo{owner, foe, ally} {
					if p.HP < 0 || p.MP > p.MaxMP {
						t.Fatalf("效果 %d 狀態 %d：%s HP=%d MP=%d", typ, i, p.Name, p.HP, p.MP)
					}
				}
				if mob.HP < 0 || mob.MP > max(mob.MaxMP, mob.MP) {
					t.Fatalf("效果 %d 狀態 %d：怪物 HP=%d", typ, i, mob.HP)
				}
				w.drain()
			}
			if len(ws.GetNearbyGroundEffects(owner.X, owner.Y, owner.MapID)) != 0 {
				t.Fatalf("效果 %d 到期後應移除", typ)
			}
			if typ == world.GroundEffectTomb && owner.TombEffectID != 0 {
				t.Fatal("墓碑到期後應清除角色上的紀錄")
			}
		}
	}
}
