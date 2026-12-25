package system

import (
	"time"

	coresys "github.com/l1jgo/server/internal/core/system"
	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/world"
)

// BuffTickSystem decrements spell buff durations and item magic enchant timers
// for all online players every tick. Phase 2 (Update).
type BuffTickSystem struct {
	world     *world.State
	deps      *handler.Deps
	lightTick int
}

func NewBuffTickSystem(ws *world.State, deps *handler.Deps) *BuffTickSystem {
	return &BuffTickSystem{world: ws, deps: deps}
}

func (s *BuffTickSystem) Phase() coresys.Phase { return coresys.PhaseUpdate }

func (s *BuffTickSystem) Update(_ time.Duration) {
	s.lightTick++
	tickLight := s.lightTick >= 5 // 每 5 ticks（約 1 秒）扣一次照明燃料與時限裝備
	if tickLight {
		s.lightTick = 0
	}
	s.world.AllPlayers(func(p *world.PlayerInfo) {
		// Track buff count to detect expirations (dirty flag for persistence).
		prevBuffCount := len(p.ActiveBuffs)
		handler.TickPlayerBuffs(p, s.deps)
		tickItemMagicEnchants(p, s.deps)
		TickPlayerPoison(p, s.deps)
		TickPlayerCurse(p, s.deps)
		TickCatapultSilence(p)
		tickChasers(p, s.deps)
		if p.Fishing && s.deps.Fishing != nil {
			s.deps.Fishing.Tick(p)
		}
		if tickLight {
			handler.TickPlayerLightFuel(p, s.deps)
			tickTimedEquipment(p, s.deps)
			tickHell(s.deps, p)
		}
		// 升級、加點、萬能藥、裝備、buff 改到等級、敏捷、精神時重算基礎 AC 與抗魔
		if handler.SyncBaseACMR(p) {
			handler.SendPlayerStatus(p.Session, p)
		}
		if len(p.ActiveBuffs) < prevBuffCount {
			p.Dirty = true
		}
	})
}

const msgEnchantFaded = 308 // 你的 %0 失去了光芒。

// tickItemMagicEnchants 遞減裝備魔法附魔計時器。
// 到期時歸零並重新計算裝備屬性。
func tickItemMagicEnchants(p *world.PlayerInfo, deps *handler.Deps) {
	equippedChanged := false
	if p.Inv == nil {
		return
	}
	for _, item := range p.Inv.Items {
		if item == nil {
			continue
		}
		changed := tickItemMagicEnchant(item)
		if changed {
			handler.SendServerMessageArgs(p.Session, msgEnchantFaded, itemLogName(item))
		}
		if changed && item.Equipped {
			equippedChanged = true
		}
	}

	if equippedChanged && p.Session != nil && deps.Equip != nil {
		deps.Equip.RecalcEquipStats(p.Session, p)
	}
}

func tickItemMagicEnchant(item *world.InvItem) bool {
	changed := false
	if item.DmgMagicExpiry > 0 {
		item.DmgMagicExpiry--
		if item.DmgMagicExpiry <= 0 {
			item.DmgByMagic = 0
			item.HitByMagic = 0
			item.DmgMagicExpiry = 0
			changed = true
		}
	}
	if item.AcMagicExpiry > 0 {
		item.AcMagicExpiry--
		if item.AcMagicExpiry <= 0 {
			item.AcByMagic = 0
			item.AcMagicExpiry = 0
			changed = true
		}
	}
	return changed
}
