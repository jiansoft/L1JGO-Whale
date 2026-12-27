package system

import (
	"slices"
	"time"

	coresys "github.com/l1jgo/server/internal/core/system"
	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/parallel"
	"github.com/l1jgo/server/internal/world"
)

// BuffTickSystem decrements spell buff durations and item magic enchant timers
// for all online players every tick. Phase 2 (Update).
type BuffTickSystem struct {
	world   *world.State
	deps    *handler.Deps
	ticks   uint64
	players []*world.PlayerInfo // Update 重複使用
	quiet   []bool              // 對應 players，這個 tick 只要扣時間
}

func NewBuffTickSystem(ws *world.State, deps *handler.Deps) *BuffTickSystem {
	return &BuffTickSystem{world: ws, deps: deps}
}

func (s *BuffTickSystem) Phase() coresys.Phase { return coresys.PhaseUpdate }

const (
	buffShare = 256 // 一份看幾個人

	// secondTurns 是隔幾個 tick 才看一次背包與裝備：裝備附魔、照明燃料與時限裝備都以秒計算。
	// 每個玩家輪到的時間不同，才不會擠在同一圈。
	secondTurns = 5
)

// Update 先由幾個核心一起處理這個 tick 只要扣時間的人，幾乎所有人都是；
// 有狀態要到期、中毒、釣魚等等會影響別人或要送封包的，再一個一個做。
func (s *BuffTickSystem) Update(_ time.Duration) {
	s.ticks++
	s.world.AllPlayers(func(p *world.PlayerInfo) { s.players = append(s.players, p) })
	s.quiet = slices.Grow(s.quiet[:0], len(s.players))[:len(s.players)]
	parallel.Do(len(s.players), buffShare, func(_, _, from, to int) {
		for i := from; i < to; i++ {
			p := s.players[i]
			if s.quiet[i] = quietTick(p, s.newSecond(p), s.deps); s.quiet[i] {
				countDown(p)
			}
		}
	})
	for i, p := range s.players {
		if !s.quiet[i] {
			tickPlayer(p, s.newSecond(p), s.deps)
		}
	}
	clear(s.players) // 不要留著已經離線的人
	s.players = s.players[:0]
}

// newSecond 判斷這個 tick 是不是輪到 p 看背包與裝備。
func (s *BuffTickSystem) newSecond(p *world.PlayerInfo) bool {
	return (s.ticks+p.SessionID)%secondTurns == 0
}

// quietTick 判斷 tickPlayer 除了扣時間以外是不是什麼都不會做；只讀不改，可以同時看不同的人。
func quietTick(p *world.PlayerInfo, second bool, deps *handler.Deps) bool {
	if p.PoisonType != 0 || p.CurseType != 0 || len(p.Chasers) > 0 || p.Fishing {
		return false
	}
	for _, buff := range p.ActiveBuffs {
		if buff.TicksLeft == 1 || buff.SetParalyzed { // 要到期，或要重送灰色色調
			return false
		}
	}
	if second && (p.HellTime > 0 || carriesTimed(p) || wearsTimed(p, deps)) {
		return false
	}
	return handler.BaseACMRSettled(p)
}

// countDown 扣掉一個 tick，只改 p 自己的資料。
func countDown(p *world.PlayerInfo) {
	for _, buff := range p.ActiveBuffs {
		if buff.TicksLeft > 0 {
			buff.TicksLeft--
		}
	}
	tickPotionTimers(p)
}

// carriesTimed 判斷背包裡有沒有點著的燈或附魔中的裝備。
func carriesTimed(p *world.PlayerInfo) bool {
	return p.Inv != nil && slices.ContainsFunc(p.Inv.Items, func(it *world.InvItem) bool {
		return it != nil && (it.Lit || it.DmgMagicExpiry > 0 || it.AcMagicExpiry > 0)
	})
}

// tickPlayer 處理一個玩家這個 tick 的所有倒數與到期。
func tickPlayer(p *world.PlayerInfo, second bool, deps *handler.Deps) {
	// Track buff count to detect expirations (dirty flag for persistence).
	prevBuffCount := len(p.ActiveBuffs)
	handler.TickPlayerBuffs(p, deps)
	TickPlayerPoison(p, deps)
	TickPlayerCurse(p, deps)
	tickChasers(p, deps)
	if p.Fishing && deps.Fishing != nil {
		deps.Fishing.Tick(p)
	}
	if second {
		tickItemMagicEnchants(p, secondTurns, deps)
		handler.TickPlayerLightFuel(p, deps)
		tickTimedEquipment(p, deps)
		tickHell(deps, p)
	}
	// 升級、加點、萬能藥、裝備、buff 改到等級、敏捷、精神時重算基礎 AC 與抗魔
	if handler.SyncBaseACMR(p) {
		handler.SendPlayerStatus(p.Session, p)
	}
	if len(p.ActiveBuffs) < prevBuffCount {
		p.Dirty = true
	}
}

const msgEnchantFaded = 308 // 你的 %0 失去了光芒。

// tickItemMagicEnchants 把裝備魔法附魔的剩餘時間扣掉 ticks。
// 到期時歸零並重新計算裝備屬性。
func tickItemMagicEnchants(p *world.PlayerInfo, ticks int, deps *handler.Deps) {
	equippedChanged := false
	if p.Inv == nil {
		return
	}
	for _, item := range p.Inv.Items {
		if item == nil {
			continue
		}
		changed := tickItemMagicEnchant(item, ticks)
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

func tickItemMagicEnchant(item *world.InvItem, ticks int) bool {
	changed := false
	if item.DmgMagicExpiry > 0 {
		item.DmgMagicExpiry -= ticks
		if item.DmgMagicExpiry <= 0 {
			item.DmgByMagic = 0
			item.HitByMagic = 0
			item.DmgMagicExpiry = 0
			changed = true
		}
	}
	if item.AcMagicExpiry > 0 {
		item.AcMagicExpiry -= ticks
		if item.AcMagicExpiry <= 0 {
			item.AcByMagic = 0
			item.AcMagicExpiry = 0
			changed = true
		}
	}
	return changed
}
