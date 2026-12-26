package system

import (
	"math/rand"
	"slices"
	"time"

	coresys "github.com/l1jgo/server/internal/core/system"
	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/parallel"
	"github.com/l1jgo/server/internal/world"
)

// NpcAISystem processes NPC AI via Lua: Go handles target detection + command
// execution, Lua handles all decision logic. Guard NPCs use a simpler Go-only
// AI path. Phase 2 (Update).
type NpcAISystem struct {
	world *world.State
	deps  *handler.Deps
	awake sieve
	seen  []glance // 這一圈每隻要處理的 NPC 看到的，Update 重複使用
}

type npcShockStunApplier interface {
	ApplyNpcShockStun(caster *world.NpcInfo, target *world.PlayerInfo, skill *data.SkillInfo, leverage int)
}

type npcAreaShockStunApplier interface {
	ApplyNpcAreaShockStun(caster *world.NpcInfo, targets []*world.PlayerInfo)
}

const (
	mobSkillPotionTurnToDamage      int32 = 4011
	mobSkillPolluteWater            int32 = 4012
	mobSkillHealTurnToDamage        int32 = 4013
	mobSkillDecayPotion             int32 = 71
	mobSkillAreaWeaponBreakGfxID    int32 = 172
	mobSkillPotionTurnToDamageGfxID int32 = 7781
	mobSkillPolluteWaterGfxID       int32 = 7782
	mobSkillHealTurnToDamageGfxID   int32 = 7780
	mobSkillSpecialAreaStatusTicks        = 60
	mobSkillCurseParalyzeDelayTicks       = 25
	mobSkillTurnUndeadID                  = 18
	mobSkillKirtasBarrier4          int32 = 11057
	mobSkillKirtasBarrier3          int32 = 11058
	mobSkillKirtasBarrier2          int32 = 11059
	mobSkillKirtasBarrier1          int32 = 11060
	mobSkillLindviorSkySpiked       int32 = 11061
	mobSkillPoisonMist                    = 20011 // 毒霧
	poisonMistNpc                   int32 = 93002
	mobSkillKirtasBarrierTicks            = 1 << 30
)

func NewNpcAISystem(ws *world.State, deps *handler.Deps) *NpcAISystem {
	return &NpcAISystem{world: ws, deps: deps}
}

func (s *NpcAISystem) Phase() coresys.Phase { return coresys.PhaseUpdate }

func (s *NpcAISystem) Update(_ time.Duration) {
	awake := s.awake.pick(s.world.NpcList(), func(npc *world.NpcInfo) bool { return !s.resting(npc) })
	// 沒有目標的怪物每一圈都要看附近有誰，最花時間；先由幾個核心一起看好，再一隻一隻照順序行動
	s.seen = slices.Grow(s.seen[:0], len(awake))[:len(awake)]
	parallel.Do(len(awake), glanceShare, func(_, _, from, to int) {
		for i, npc := range awake[from:to] {
			if npc.Impl == "L1Monster" && npc.AggroTarget == 0 && len(npc.CompanionHate) == 0 {
				s.seen[from+i] = s.look(npc)
			}
		}
	})
	for i, npc := range awake {
		if npc.Dead || s.world.GetNpc(npc.ID) != npc { // 輪到牠之前就死掉或被移走了
			continue
		}
		x, y := npc.X, npc.Y
		s.tickNpc(npc, s.seen[i])
		if (npc.X != x || npc.Y != y) && strayed(npc) {
			s.npcTeleport(npc, npc.SpawnMapID, npc.SpawnX, npc.SpawnY, npc.Heading)
		}
	}
	clear(s.seen) // 沒看的下一圈才會是空的，也不要留著已經離線的人
}

// glanceShare 是一份看幾隻怪物的附近。
const glanceShare = 128

// glance 是怪物往四周看一眼的結果；零值是還沒看。
type glance struct {
	done    bool
	company bool              // 畫面內有玩家
	prey    *world.PlayerInfo // 最近的、看到就會攻擊的玩家
}

// sightRange 是怪物會主動攻擊的距離。
const sightRange = 8

// look 看 npc 附近有誰。會同時在好幾個 goroutine 執行，只可以讀。
func (s *NpcAISystem) look(npc *world.NpcInfo) glance {
	g := glance{done: true}
	best := int32(sightRange + 1)
	s.world.EachNearbyInShow(npc.X, npc.Y, npc.MapID, 0, npc.ShowID, func(p *world.PlayerInfo) {
		g.company = true
		if dist := chebyshev32(npc.X, npc.Y, p.X, p.Y); dist < best && s.huntable(npc, p) {
			best, g.prey = dist, p
		}
	})
	return g
}

// huntable 回報 npc 看到這名玩家時會不會主動攻擊；安全區域裡的不會（Java: getZoneType() == 1）。
func (s *NpcAISystem) huntable(npc *world.NpcInfo, p *world.PlayerInfo) bool {
	return npcAttacksOnSight(npc, p) && s.npcCanAcquireTargetLikeJava(npc, p) &&
		(s.deps.MapData == nil || !s.deps.MapData.IsSafetyZone(p.MapID, p.X, p.Y))
}

// resting 回報這一圈不用理這隻 NPC：tickNpc 對牠不會做任何事。會同時在好幾個 goroutine 執行，只可以讀。
func (s *NpcAISystem) resting(npc *world.NpcInfo) bool {
	switch {
	case npc.Dead:
		return true
	case npc.Impl == "L1Guard" || npc.Impl == "L1Guardian":
		return false
	case npc.Impl != "L1Monster":
		return npc.MoveSpeed <= 0 || npc.StandStill
	}
	return npc.AggroTarget == 0 && npc.X == npc.SpawnX && npc.Y == npc.SpawnY && s.world.NobodyAround(npc.X, npc.Y, npc.MapID) &&
		npc.AttackTimer <= 0 && npc.MoveTimer <= 0 && npc.PoisonDmgAmt <= 0 && npc.PickupID == 0 && !npc.Mimicking &&
		len(npc.Held) == 0 && len(npc.HateList) == 0 && len(npc.CompanionHate) == 0 && len(npc.ActiveDebuffs) == 0 &&
		len(npc.MobSkillDelayTicks) == 0 && len(npc.MobSkillTypeDelayTicks) == 0
}

// tickNpc 讓 npc 行動一圈；seen 是事先看好的附近，沒看過時用零值。
func (s *NpcAISystem) tickNpc(npc *world.NpcInfo, seen glance) {
	switch npc.Impl {
	case "L1Guard":
		s.tickGuardAI(npc)
	case "L1Guardian":
		s.tickGuardianAI(npc)
	case "L1Monster":
		s.monsterTurn(npc, seen)
	default:
		// 非戰鬥 NPC：有 passive_speed 的才隨機行走（鳥、村莊 NPC 等）
		if npc.MoveSpeed > 0 && !npc.StandStill {
			s.tickNpcRandomWalk(npc)
		}
	}
}

// 墓園的範圍與只能待在裡面的怨靈（士兵的怨靈～哈蒙將軍的怨靈）。
const (
	firstGraveGhost, lastGraveGhost int32 = 45912, 45916
	graveX1, graveY1                int32 = 32591, 32643
	graveX2, graveY2                int32 = 32644, 32688
	graveMap                        int16 = 4
)

// strayed 回報 NPC 是否走出了活動範圍（l1j-tw L1NpcInstance.setDirectionMove）。
func strayed(npc *world.NpcInfo) bool {
	if npc.NpcID >= firstGraveGhost && npc.NpcID <= lastGraveGhost {
		if npc.MapID != graveMap || npc.X < graveX1 || npc.X > graveX2 || npc.Y < graveY1 || npc.Y > graveY2 {
			return true
		}
	}
	if npc.RoamLimit <= 0 || (npc.Impl != "L1Monster" && npc.Impl != "L1Guard" && npc.Impl != "L1Merchant") {
		return false
	}
	dx, dy := npc.X-npc.SpawnX, npc.Y-npc.SpawnY
	return dx*dx+dy*dy > npc.RoamLimit*npc.RoamLimit
}

// ---------- Non-combat NPC Random Walk ----------

// tickNpcRandomWalk 處理非戰鬥 NPC 的隨機行走（鳥、村莊 NPC 等）。
// Java 參考：L1NpcInstance.noTarget() — 方向 0-7 = 8 方位移動，8-39 = 暫停。
// 距離出生點超過 8 格時，強制走向出生點。
func (s *NpcAISystem) tickNpcRandomWalk(npc *world.NpcInfo) {
	if npc.MoveTimer > 0 {
		npc.MoveTimer--
		return
	}

	// 距離出生點超過 8 格 → 走回家
	if chebyshev32(npc.X, npc.Y, npc.SpawnX, npc.SpawnY) > 8 {
		npcWander(s.world, npc, -2, s.deps.MapData)
		return
	}

	// 還有剩餘步數 → 繼續同方向走
	if npc.WanderDist > 0 {
		npcWander(s.world, npc, -1, s.deps.MapData)
		return
	}

	// 隨機選擇新動作（Java: random 0-39）
	dir := rand.Intn(40)
	if dir < 8 {
		// 0-7: 向該方向移動
		npcWander(s.world, npc, dir, s.deps.MapData)
	} else {
		// 8-39: 暫停不動（機率 80%）
		npc.MoveTimer = calcNpcMoveTicks(npc)
	}
}
