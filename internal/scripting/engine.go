package scripting

import (
	"fmt"

	"github.com/l1jgo/server/internal/charcalc"
	"github.com/l1jgo/server/internal/combat"
	"github.com/l1jgo/server/internal/expcalc"
	"github.com/l1jgo/server/internal/itemcalc"
	"github.com/l1jgo/server/internal/skillcalc"
	"os"
	"path/filepath"

	lua "github.com/yuin/gopher-lua"
	"go.uber.org/zap"
)

// Engine wraps a single gopher-lua VM for game logic execution.
// Single-goroutine access only (game loop). Hot-reload planned via atomic swap.
type Engine struct {
	vm  *lua.LState
	log *zap.Logger
}

// NewEngine creates a Lua engine and loads all scripts from the given directory.
func NewEngine(scriptsDir string, log *zap.Logger) (*Engine, error) {
	vm := lua.NewState(lua.Options{
		SkipOpenLibs: false,
	})

	// Set API version global
	vm.SetGlobal("API_VERSION", lua.LNumber(1))

	e := &Engine{vm: vm, log: log}

	// Load core scripts first, then feature scripts
	corePath := filepath.Join(scriptsDir, "core")
	if err := e.loadDir(corePath); err != nil {
		vm.Close()
		return nil, fmt.Errorf("load core scripts: %w", err)
	}

	// Load optional feature script directories
	for _, sub := range []string{"item", "character", "skill", "world", "ai"} {
		p := filepath.Join(scriptsDir, sub)
		if err := e.loadDir(p); err != nil {
			vm.Close()
			return nil, fmt.Errorf("load %s scripts: %w", sub, err)
		}
	}

	return e, nil
}

// loadDir loads all .lua files in a directory.
func (e *Engine) loadDir(dir string) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil // skip missing dirs
		}
		return err
	}
	for _, entry := range entries {
		if entry.IsDir() || filepath.Ext(entry.Name()) != ".lua" {
			continue
		}
		path := filepath.Join(dir, entry.Name())
		if err := e.vm.DoFile(path); err != nil {
			return fmt.Errorf("load %s: %w", path, err)
		}
		e.log.Debug("loaded lua script", zap.String("file", path))
	}
	return nil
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

// RespawnLocation holds a respawn coordinate.
type RespawnLocation struct {
	X, Y int
	Map  int
}

// GetRespawnLocation calls Lua get_respawn_location(map_id).
func (e *Engine) GetRespawnLocation(mapID int) *RespawnLocation {
	fn := e.vm.GetGlobal("get_respawn_location")
	if fn == lua.LNil {
		return nil
	}

	if err := e.vm.CallByParam(lua.P{
		Fn:      fn,
		NRet:    1,
		Protect: true,
	}, lua.LNumber(mapID)); err != nil {
		e.log.Error("lua get_respawn_location error", zap.Error(err))
		return nil
	}

	result := e.vm.Get(-1)
	e.vm.Pop(1)

	if result == lua.LNil {
		return nil
	}

	rt, ok := result.(*lua.LTable)
	if !ok {
		return nil
	}

	return &RespawnLocation{
		X:   lInt(rt, "x"),
		Y:   lInt(rt, "y"),
		Map: lInt(rt, "map"),
	}
}

// GetHomeScrollLocation 呼叫 Lua get_home_scroll_location(map_id, x, y)。
// 回家卷軸依地圖和座標找最近城鎮（非主大陸查映射表，主大陸找最近城鎮）。
func (e *Engine) GetHomeScrollLocation(mapID, x, y int) *RespawnLocation {
	fn := e.vm.GetGlobal("get_home_scroll_location")
	if fn == lua.LNil {
		return nil
	}

	if err := e.vm.CallByParam(lua.P{
		Fn:      fn,
		NRet:    1,
		Protect: true,
	}, lua.LNumber(mapID), lua.LNumber(x), lua.LNumber(y)); err != nil {
		e.log.Error("lua get_home_scroll_location error", zap.Error(err))
		return nil
	}

	result := e.vm.Get(-1)
	e.vm.Pop(1)

	if result == lua.LNil {
		return nil
	}

	rt, ok := result.(*lua.LTable)
	if !ok {
		return nil
	}

	return &RespawnLocation{
		X:   lInt(rt, "x"),
		Y:   lInt(rt, "y"),
		Map: lInt(rt, "map"),
	}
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

// --- NPC AI Bridge ---

// MobSkillEntry holds a single mob skill passed into AI context.
type MobSkillEntry struct {
	ActNo              int
	SkillID            int
	Type               int // 1=物理, 2=魔法, 3=召喚, 4=群體變形, 5=範圍衝暈
	MpConsume          int
	TriggerRandom      int
	TriggerHP          int
	TriggerCompanionHP int
	TriggerRange       int
	TriggerCount       int
	ReuseDelay         int
	TargetDist         int
	Range              int
	AreaWidth          int
	AreaHeight         int
	ActID              int
	GfxID              int // mob-specific override for spell effect (0 = use skill's CastGfx)
	Leverage           int // 物理技能傷害倍率（type 1 用，damage = STR * leverage / 10）
	ChangeTarget       int // 0=攻擊目標, 1=不變, 2=自己, 3=隨機
	CompanionTargetID  int32
	SummonID           int32 // 召喚 NPC ID（type 3 用）
	SummonMin          int   // 召喚最小數量
	SummonMax          int   // 召喚最大數量
	PolyID             int32 // 變形 GFX ID（type 4 用）
}

// AIContext holds pre-packed data for NPC AI decisions.
type AIContext struct {
	NpcID     int
	X, Y      int
	MapID     int
	HP, MaxHP int
	MP, MaxMP int
	Level     int
	AtkDmg    int
	AtkSpeed  int // ms
	MoveSpeed int // ms
	Ranged    int // 1=melee, >1=ranged range
	Agro      bool

	// Target (detected by Go; 0 = no target)
	TargetID    int
	TargetX     int
	TargetY     int
	TargetDist  int // Chebyshev distance
	TargetAC    int
	TargetLevel int

	// Cooldown state
	CanAttack bool
	CanMove   bool

	// Mob skills
	Skills []MobSkillEntry

	// Wander state
	WanderDist int
	SpawnDist  int // distance from spawn point
}

// AICommand is a single action returned by Lua AI.
type AICommand struct {
	Type              string // "attack", "ranged_attack", "skill", "move_toward", "wander", "lose_aggro", "idle", "flee", "summon", "poly", "area_shock_stun"
	ActNo             int
	SkillType         int
	SkillID           int
	ActID             int
	GfxID             int   // mob-specific spell effect override (0 = use skill's CastGfx)
	Leverage          int   // 物理技能傷害倍率（type 1 用）
	Dir               int   // heading 0-7 for wander (-1 = continue current)
	ChangeTarget      int   // 0/1=攻擊目標, 2=自己
	TriggerRange      int   // Yiwei mobskill TriRange，change_target=3 重新選目標時使用
	ReuseDelay        int   // Yiwei mobskill reuseDelay, milliseconds
	Range             int   // Yiwei mobskill range column
	AreaWidth         int   // Yiwei mobskill area_width column
	AreaHeight        int   // Yiwei mobskill area_height column
	CompanionTargetID int32 // Yiwei TriCompanionHp 重新指定的 NPC 目標
	SummonID          int32 // 召喚 NPC ID
	SummonMin         int
	SummonMax         int
	PolyID            int32 // 變形 GFX ID
}

// RunNpcAI calls Lua npc_ai(ctx) and returns a list of commands.
func (e *Engine) RunNpcAI(ctx AIContext) []AICommand {
	fn := e.vm.GetGlobal("npc_ai")
	if fn == lua.LNil {
		return nil
	}

	// Build context table
	t := e.vm.NewTable()
	t.RawSetString("npc_id", lua.LNumber(ctx.NpcID))
	t.RawSetString("x", lua.LNumber(ctx.X))
	t.RawSetString("y", lua.LNumber(ctx.Y))
	t.RawSetString("map_id", lua.LNumber(ctx.MapID))
	t.RawSetString("hp", lua.LNumber(ctx.HP))
	t.RawSetString("max_hp", lua.LNumber(ctx.MaxHP))
	t.RawSetString("mp", lua.LNumber(ctx.MP))
	t.RawSetString("max_mp", lua.LNumber(ctx.MaxMP))
	t.RawSetString("level", lua.LNumber(ctx.Level))
	t.RawSetString("atk_dmg", lua.LNumber(ctx.AtkDmg))
	t.RawSetString("atk_speed", lua.LNumber(ctx.AtkSpeed))
	t.RawSetString("move_speed", lua.LNumber(ctx.MoveSpeed))
	t.RawSetString("ranged", lua.LNumber(ctx.Ranged))
	if ctx.Agro {
		t.RawSetString("agro", lua.LTrue)
	} else {
		t.RawSetString("agro", lua.LFalse)
	}

	t.RawSetString("target_id", lua.LNumber(ctx.TargetID))
	t.RawSetString("target_x", lua.LNumber(ctx.TargetX))
	t.RawSetString("target_y", lua.LNumber(ctx.TargetY))
	t.RawSetString("target_dist", lua.LNumber(ctx.TargetDist))
	t.RawSetString("target_ac", lua.LNumber(ctx.TargetAC))
	t.RawSetString("target_level", lua.LNumber(ctx.TargetLevel))

	if ctx.CanAttack {
		t.RawSetString("can_attack", lua.LTrue)
	} else {
		t.RawSetString("can_attack", lua.LFalse)
	}
	if ctx.CanMove {
		t.RawSetString("can_move", lua.LTrue)
	} else {
		t.RawSetString("can_move", lua.LFalse)
	}

	t.RawSetString("wander_dist", lua.LNumber(ctx.WanderDist))
	t.RawSetString("spawn_dist", lua.LNumber(ctx.SpawnDist))

	// Build skills array
	skillsTbl := e.vm.NewTable()
	for i, sk := range ctx.Skills {
		row := e.vm.NewTable()
		row.RawSetString("act_no", lua.LNumber(sk.ActNo))
		row.RawSetString("skill_id", lua.LNumber(sk.SkillID))
		row.RawSetString("mp_consume", lua.LNumber(sk.MpConsume))
		row.RawSetString("trigger_random", lua.LNumber(sk.TriggerRandom))
		row.RawSetString("trigger_hp", lua.LNumber(sk.TriggerHP))
		row.RawSetString("trigger_companion_hp", lua.LNumber(sk.TriggerCompanionHP))
		row.RawSetString("trigger_range", lua.LNumber(sk.TriggerRange))
		row.RawSetString("trigger_count", lua.LNumber(sk.TriggerCount))
		row.RawSetString("reuse_delay", lua.LNumber(sk.ReuseDelay))
		row.RawSetString("target_dist", lua.LNumber(sk.TargetDist))
		row.RawSetString("range", lua.LNumber(sk.Range))
		row.RawSetString("area_width", lua.LNumber(sk.AreaWidth))
		row.RawSetString("area_height", lua.LNumber(sk.AreaHeight))
		row.RawSetString("act_id", lua.LNumber(sk.ActID))
		row.RawSetString("gfx_id", lua.LNumber(sk.GfxID))
		row.RawSetString("leverage", lua.LNumber(sk.Leverage))
		row.RawSetString("type", lua.LNumber(sk.Type))
		row.RawSetString("change_target", lua.LNumber(sk.ChangeTarget))
		row.RawSetString("companion_target_id", lua.LNumber(sk.CompanionTargetID))
		row.RawSetString("summon_id", lua.LNumber(sk.SummonID))
		row.RawSetString("summon_min", lua.LNumber(sk.SummonMin))
		row.RawSetString("summon_max", lua.LNumber(sk.SummonMax))
		row.RawSetString("poly_id", lua.LNumber(sk.PolyID))
		skillsTbl.RawSetInt(i+1, row)
	}
	t.RawSetString("skills", skillsTbl)

	if err := e.vm.CallByParam(lua.P{
		Fn:      fn,
		NRet:    1,
		Protect: true,
	}, t); err != nil {
		e.log.Error("lua npc_ai error", zap.Error(err), zap.Int("npc_id", ctx.NpcID))
		return nil
	}

	result := e.vm.Get(-1)
	e.vm.Pop(1)

	rt, ok := result.(*lua.LTable)
	if !ok {
		return nil
	}

	// Parse commands array
	var cmds []AICommand
	rt.ForEach(func(_, v lua.LValue) {
		if row, ok := v.(*lua.LTable); ok {
			cmds = append(cmds, AICommand{
				Type:              lStr(row, "type"),
				ActNo:             lInt(row, "act_no"),
				SkillType:         lInt(row, "skill_type"),
				SkillID:           lInt(row, "skill_id"),
				ActID:             lInt(row, "act_id"),
				GfxID:             lInt(row, "gfx_id"),
				Leverage:          lInt(row, "leverage"),
				Dir:               lInt(row, "dir"),
				ChangeTarget:      lInt(row, "change_target"),
				TriggerRange:      lInt(row, "trigger_range"),
				ReuseDelay:        lInt(row, "reuse_delay"),
				Range:             lInt(row, "range"),
				AreaWidth:         lInt(row, "area_width"),
				AreaHeight:        lInt(row, "area_height"),
				CompanionTargetID: int32(lInt(row, "companion_target_id")),
				SummonID:          int32(lInt(row, "summon_id")),
				SummonMin:         lInt(row, "summon_min"),
				SummonMax:         lInt(row, "summon_max"),
				PolyID:            int32(lInt(row, "poly_id")),
			})
		}
	})
	return cmds
}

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

// --- Lua helpers ---

// lInt reads an integer field from a Lua table.
func lInt(t *lua.LTable, key string) int {
	return int(lua.LVAsNumber(t.RawGetString(key)))
}

// lStr reads a string field from a Lua table.
func lStr(t *lua.LTable, key string) string {
	return lua.LVAsString(t.RawGetString(key))
}

// callIntFunc calls a Lua function with int args and returns an int result.
func (e *Engine) callIntFunc(name string, args ...int) int {
	fn := e.vm.GetGlobal(name)
	if fn == lua.LNil {
		e.log.Error("lua function not found", zap.String("name", name))
		return 0
	}

	lArgs := make([]lua.LValue, len(args))
	for i, a := range args {
		lArgs[i] = lua.LNumber(a)
	}

	if err := e.vm.CallByParam(lua.P{
		Fn:      fn,
		NRet:    1,
		Protect: true,
	}, lArgs...); err != nil {
		e.log.Error("lua call error", zap.String("func", name), zap.Error(err))
		return 0
	}

	result := e.vm.Get(-1)
	e.vm.Pop(1)
	return int(lua.LVAsNumber(result))
}

// Close shuts down the Lua VM.
func (e *Engine) Close() {
	e.vm.Close()
}
