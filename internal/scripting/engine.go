// Package scripting 是遊戲規則計算的統一入口。
//
// 這個套件原本包著 gopher-lua 虛擬機執行 scripts/ 下的 Lua；現在所有規則都已搬到 Go
// 的各個計算套件（combat、charcalc、itemcalc、skillcalc、worldcalc、expcalc、mobai），
// Engine 只剩下轉呼叫，方法名稱維持不變，呼叫端不必改。
package scripting

import (
	"go.uber.org/zap"

	"github.com/l1jgo/server/internal/charcalc"
	"github.com/l1jgo/server/internal/combat"
	"github.com/l1jgo/server/internal/expcalc"
	"github.com/l1jgo/server/internal/itemcalc"
	"github.com/l1jgo/server/internal/mobai"
	"github.com/l1jgo/server/internal/skillcalc"
	"github.com/l1jgo/server/internal/worldcalc"
)

// Engine 提供遊戲規則計算。只在遊戲迴圈的單一 goroutine 使用。
type Engine struct {
	log *zap.Logger
	ai  func(AIContext) []AICommand
}

// NewEngine 建立規則引擎。scriptsDir 已不再使用（Lua 腳本全部移到 Go），保留參數只是為了
// 相容既有的呼叫端；回傳的 error 永遠是 nil。
func NewEngine(_ string, log *zap.Logger) (*Engine, error) {
	return &Engine{log: log, ai: mobai.Run}, nil
}

// Close 釋放資源；目前沒有東西要釋放，保留是為了相容既有的呼叫端。
func (e *Engine) Close() {}

// SetNpcAI 換掉怪物 AI 的決策函式，給測試注入固定的指令用；傳 nil 還原成 mobai.Run。
func (e *Engine) SetNpcAI(fn func(AIContext) []AICommand) {
	if fn == nil {
		fn = mobai.Run
	}
	e.ai = fn
}

// CombatContext 等型別已搬到 combat 套件；保留別名讓呼叫端不用改。
type (
	CombatContext       = combat.CombatContext
	RangedCombatContext = combat.RangedCombatContext
	CombatResult        = combat.CombatResult
)

// CalcMeleeAttack 是玩家近戰判定（Go 實作，見 combat.MeleeAttack）。
func (e *Engine) CalcMeleeAttack(ctx CombatContext) CombatResult { return combat.MeleeAttack(ctx) }

// CalcRangedAttack 是玩家弓箭判定（Go 實作，見 combat.RangedAttack）。
func (e *Engine) CalcRangedAttack(ctx RangedCombatContext) CombatResult {
	return combat.RangedAttack(ctx)
}

// SkillDamageContext／SkillDamageResult 已搬到 combat 套件。
type (
	SkillDamageContext = combat.SkillDamageContext
	SkillDamageResult  = combat.SkillDamageResult
)

// CalcSkillDamage 是技能傷害計算（Go 實作，見 combat.SkillDamage）。
func (e *Engine) CalcSkillDamage(ctx SkillDamageContext) SkillDamageResult {
	return combat.SkillDamage(ctx)
}

// LevelFromExp 由累積經驗反查等級（Go 實作，見 expcalc.LevelFromExp）。
func (e *Engine) LevelFromExp(exp int) int { return expcalc.LevelFromExp(exp) }

// ExpForLevel 回傳升到指定等級所需的累積經驗（見 expcalc.ForLevel）。
func (e *Engine) ExpForLevel(level int) int { return expcalc.ForLevel(level) }

// --- Buff System Bridge ---

// BuffEffect 已搬到 combat 套件。
type BuffEffect = combat.BuffEffect

// GetBuffEffect 回傳技能的 buff 效果；沒有定義回傳 nil（一般計時 buff）。見 combat.BuffEffectFor。
func (e *Engine) GetBuffEffect(skillID, targetLevel int) *BuffEffect {
	return combat.BuffEffectFor(skillID, targetLevel)
}

// IsNonCancellable 回報技能效果是否不可被相消術解除。見 combat.IsNonCancellable。
func (e *Engine) IsNonCancellable(skillID int) bool { return combat.IsNonCancellable(skillID) }

// --- Level Up Bridge ---

// LevelUpResult 已搬到 charcalc 套件。
type LevelUpResult = charcalc.LevelUpResult

// CalcLevelUp 計算一次升級的 HP/MP 增量（Go 實作，見 charcalc.LevelUp）。
func (e *Engine) CalcLevelUp(classType, con, wis int) LevelUpResult {
	return charcalc.LevelUp(classType, con, wis)
}

// --- Potion Bridge ---

// PotionEffect 已搬到 itemcalc 套件。
type PotionEffect = itemcalc.PotionEffect

// GetPotionEffect 回傳藥水效果；不是藥水回傳 nil（見 itemcalc.PotionFor）。
func (e *Engine) GetPotionEffect(itemID int) *PotionEffect { return itemcalc.PotionFor(itemID) }

// --- Heal Formula Bridge ---

// CalcHeal 是治療量計算（Go 實作，見 combat.HealAmount）。
func (e *Engine) CalcHeal(damageValue, damageDice, damageDiceCount, intel, lawful, leverage int) int {
	return combat.HealAmount(damageValue, damageDice, damageDiceCount, intel, lawful, leverage)
}

// --- Character Creation Bridge ---

// CharCreateData 已搬到 charcalc 套件。
type CharCreateData = charcalc.CharCreateData

// GetCharCreateData 回傳職業的建立資料；沒有這個職業回傳 nil（見 charcalc.CreateData）。
func (e *Engine) GetCharCreateData(classType int) *CharCreateData {
	return charcalc.CreateData(classType)
}

// CalcInitHP 是建立角色的初始 HP。
func (e *Engine) CalcInitHP(classType, con int) int { return charcalc.InitHP(classType, con) }

// CalcInitMP 是建立角色的初始 MP。
func (e *Engine) CalcInitMP(classType, wis int) int { return charcalc.InitMP(classType, wis) }

// --- Resurrection Bridge ---

// ResurrectResult 已搬到 skillcalc 套件。
type ResurrectResult = skillcalc.ResurrectResult

// GetResurrectEffect 回傳復活術的效果；不是復活技能回傳 nil（見 skillcalc.ResurrectEffect）。
func (e *Engine) GetResurrectEffect(skillID int) *ResurrectResult {
	return skillcalc.ResurrectEffect(skillID)
}

// SpellTierInfo 已搬到 skillcalc 套件。
type SpellTierInfo = skillcalc.SpellTier

// GetSpellTiers 回傳職業的魔法商店分段；沒有這個職業回傳 nil（見 skillcalc.SpellTiers）。
func (e *Engine) GetSpellTiers(classType int) []SpellTierInfo { return skillcalc.SpellTiers(classType) }

// --- Death/Respawn Bridge ---

// RespawnLocation 已搬到 worldcalc 套件。
type RespawnLocation = worldcalc.Location

// GetRespawnLocation 回傳死亡後的重生點（見 worldcalc.RespawnLocation）。
func (e *Engine) GetRespawnLocation(mapID int) *RespawnLocation {
	loc := worldcalc.RespawnLocation(mapID)
	return &loc
}

// GetHomeScrollLocation 回家卷軸依地圖和座標找最近城鎮（見 worldcalc.HomeScrollLocation）。
func (e *Engine) GetHomeScrollLocation(mapID, x, y int) *RespawnLocation {
	loc := worldcalc.HomeScrollLocation(mapID, x, y)
	return &loc
}

// CalcDeathExpPenalty 是死亡扣除的經驗（Go 實作，見 expcalc.DeathPenalty）。
func (e *Engine) CalcDeathExpPenalty(level, exp int) int {
	return expcalc.DeathPenalty(level, exp)
}

// CalcResExp 回傳找回死亡經驗時加回的經驗（見 expcalc.ResExp）。
func (e *Engine) CalcResExp(level int) int {
	return expcalc.ResExp(level)
}

// CalcResExpCost 回傳向 NPC 找回經驗的金幣費用（見 expcalc.ResExpCost）。
func (e *Engine) CalcResExpCost(level, lawful int) int {
	return expcalc.ResExpCost(level, lawful)
}

// --- Enchant Bridge ---

// 強化型別已搬到 itemcalc 套件。
type (
	EnchantContext = itemcalc.EnchantContext
	EnchantResult  = itemcalc.EnchantResult
)

// CalcEnchant 判定一次強化（Go 實作，見 itemcalc.Enchant）。
func (e *Engine) CalcEnchant(ctx EnchantContext) EnchantResult { return itemcalc.Enchant(ctx) }

// --- NPC AI ---

// 怪物 AI 的型別已搬到 mobai 套件。
type (
	MobSkillEntry = mobai.MobSkillEntry
	AIContext     = mobai.AIContext
	AICommand     = mobai.AICommand
)

// RunNpcAI 對一隻怪物做一次決策（見 mobai.Run）。
func (e *Engine) RunNpcAI(ctx AIContext) []AICommand { return e.ai(ctx) }

// CalcNpcMelee 是怪物近戰判定（Go 實作，見 combat.NpcMelee）。
func (e *Engine) CalcNpcMelee(ctx CombatContext) CombatResult { return combat.NpcMelee(ctx) }

// CalcNpcRanged 是怪物遠程判定（Go 實作，見 combat.NpcRanged）。
func (e *Engine) CalcNpcRanged(ctx CombatContext) CombatResult { return combat.NpcRanged(ctx) }

// --- PK ---

// PK 型別已搬到 combat 套件。
type (
	PKLawfulResult   = combat.PKLawfulResult
	PKItemDropResult = combat.PKItemDropResult
	PKTimers         = combat.PKTimers
	PKThresholds     = combat.PKThresholds
)

// CalcPKLawfulPenalty 回傳 PK 後的新正義值。見 combat.PKLawfulPenalty。
func (e *Engine) CalcPKLawfulPenalty(killerLevel int, killerLawful int32) PKLawfulResult {
	return combat.PKLawfulPenalty(killerLevel, killerLawful)
}

// CalcPKItemDrop 決定被 PK 死亡是否掉寶。見 combat.PKItemDrop。
func (e *Engine) CalcPKItemDrop(victimLawful int32) PKItemDropResult {
	return combat.PKItemDrop(victimLawful)
}

// GetPKTimers 回傳 PK 計時。
func (e *Engine) GetPKTimers() PKTimers { return combat.PKTimersValue() }

// GetPKThresholds 回傳 PK 次數門檻。
func (e *Engine) GetPKThresholds() PKThresholds { return combat.PKThresholdsValue() }

// --- Durability Bridge ---

// 武器耐久型別已搬到 itemcalc 套件。
type (
	DurabilityContext = itemcalc.DurabilityContext
	DurabilityResult  = itemcalc.DurabilityResult
)

// CalcDurabilityDamage 判定武器這次是否損壞（Go 實作，見 itemcalc.DurabilityDamage）。
func (e *Engine) CalcDurabilityDamage(ctx DurabilityContext) DurabilityResult {
	return itemcalc.DurabilityDamage(ctx)
}

// --- Regen Bridge ---

// GetHPRegenInterval 回傳 HP 回復事件的間隔秒數（見 charcalc.HPRegenInterval）。
func (e *Engine) GetHPRegenInterval(level, classType int) int {
	return charcalc.HPRegenInterval(level, classType)
}

// 回復量的型別已搬到 charcalc 套件。
type (
	HPRegenContext = charcalc.HPRegenContext
	MPRegenContext = charcalc.MPRegenContext
)

// CalcHPRegenAmount 是一次 HP 回復量（見 charcalc.HPRegenAmount）。
func (e *Engine) CalcHPRegenAmount(ctx HPRegenContext) int { return charcalc.HPRegenAmount(ctx) }

// CalcMPRegenAmount 是一次 MP 回復量（見 charcalc.MPRegenAmount）。
func (e *Engine) CalcMPRegenAmount(ctx MPRegenContext) int { return charcalc.MPRegenAmount(ctx) }
