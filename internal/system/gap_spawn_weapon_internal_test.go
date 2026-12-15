package system

// NPC 出生點挑選的退路，以及武器特殊技能的傷害下限。

import (
	"math/rand"
	"testing"

	"github.com/l1jgo/server/internal/world"
)

func TestNpcSpawnPointFallsBackSafely(t *testing.T) {
	w := newFullWorld(t)
	ws := w.deps.World
	p := w.player(t, 1, "甲")
	rng := rand.New(rand.NewSource(1))
	open := NpcSpawnRule{MapID: sweepMap, X: sweepX, Y: sweepY, Count: 2}
	rules := []NpcSpawnRule{
		open,
		{MapID: sweepMap, X: sweepX, Y: sweepY, Count: 20},
		{MapID: sweepMap, X: sweepX, Y: sweepY, RandomX: 80, RandomY: 1},
		{MapID: sweepMap, X: sweepX, Y: sweepY, LocX1: sweepX, LocY1: sweepY, LocX2: sweepX + 2, LocY2: sweepY + 2},
		{MapID: sweepMap, X: sweepX, Y: sweepY, Count: 1, AvoidPC: true},
		// 整張地圖不可走：退回未被佔用的座標
		{MapID: sweepMap, X: 100, Y: 100, Count: 2},
		{MapID: sweepMap, X: 100, Y: 100, LocX1: 100, LocY1: 100, LocX2: 102, LocY2: 102},
	}
	for _, rule := range rules {
		x, y, ok := FindNpcSpawnPoint(rule, ws, w.deps.MapData, 0, rng)
		if ok == rule.AvoidPC || x == 0 && y == 0 {
			t.Fatalf("%+v → %d,%d %v", rule, x, y, ok)
		}
		if ok && rule.AvoidPC && len(ws.GetNearbyPlayersAt(x, y, rule.MapID)) != 0 {
			t.Fatalf("應避開玩家：%d,%d", x, y)
		}
		if r := spawnSearchRadius(rule); r < 3 || r > 50 {
			t.Fatalf("半徑 %d", r)
		}
	}
	p.X, p.Y = 100, 100
	if !isUsableNpcFallbackPoint(sweepMap, 5, 5, nil, 0, true) || isUsableNpcFallbackPoint(sweepMap, 0, 0, ws, 0, false) {
		t.Fatal("退路判定")
	}
	if randomJavaDelta(0, rng) != 0 || randIntn(nil, 0) != 0 || randomInHalfOpenRange(5, 5, rng) != 5 {
		t.Fatal("亂數邊界")
	}
	ApplyNpcSpawnRule(nil, open)
}

func TestWeaponSkillDamageNeverNegative(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")
	npc := w.npc(t, 45005, p.X+1, p.Y)
	other := w.npc(t, 45005, p.X+2, p.Y)
	nearby := []*world.PlayerInfo{p}
	sword := give(t, w.deps, p, 35, 1)
	p.Equip.Set(world.SlotWeapon, sword)
	p.ActiveBuffs = map[int32]*world.ActiveBuff{55: activeBuff(55, 100), 219: activeBuff(219, 100)}
	for _, c := range []struct {
		mr, intel, sp int16
		enchant       int8
	}{{0, 18, 0, 0}, {60, 50, 10, 9}, {500, 3, 0, 0}, {0, 0, 0, -20}} {
		npc.MR, p.Intel, p.SP, sword.EnchantLvl = c.mr, c.intel, c.sp, c.enchant
		for range 400 {
			npc.HP, other.HP = 1000, 1000
			for _, dmg := range []int32{
				processKiringku(p, npc, 270, nearby, w.deps),
				processKiringku(p, npc, 290, nearby, w.deps),
				processLightningEdge(p, npc, nearby, w.deps),
				processAreaSkillWeapon(p, npc, 260, nearby, w.deps),
				processAreaSkillWeapon(p, npc, 263, nearby, w.deps),
			} {
				if dmg < 0 {
					t.Fatalf("%+v：傷害 %d", c, dmg)
				}
			}
			w.drain()
		}
	}
	if processAreaSkillWeapon(p, npc, 35, nearby, w.deps) != 0 {
		t.Fatal("非特殊武器")
	}
	npc.AddDebuff(50, 100)
	npc.Paralyzed = true
	for range 200 {
		if isNpcFrozen(npc) && processKiringku(p, npc, 270, nearby, w.deps)+processAreaSkillWeapon(p, npc, 263, nearby, w.deps) != 0 {
			t.Fatal("凍結目標不受傷害")
		}
	}
	for _, res := range []int16{-100, 0, 100, 300} {
		for _, intel := range []int16{0, 40} {
			if calcFireWallDamage(intel, res) < 0 {
				t.Fatal("火牢傷害不可為負")
			}
		}
	}
}
