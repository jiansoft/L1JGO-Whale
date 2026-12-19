// Package mobai 是怪物 AI 的決策（原 scripts/ai/default.lua）：每個 tick 對每隻活著的怪物，
// 依預先打包好的情境（AIContext）回傳要做的動作（AICommand）。
//
// 亂數一律走 math/rand 全域函式，呼叫順序與舊 Lua（gopher-lua 的 math.random）相同。
package mobai

import "math/rand"

// MobSkillEntry 是傳進 AI 的一個怪物技能。
type MobSkillEntry struct {
	ActNo              int
	SkillID            int
	Type               int // 1=物理, 2=魔法, 3=召喚, 4=群體變形, 5~17=Java 的各種範圍技能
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
	GfxID              int // 這隻怪物專用的法術特效（0 = 用技能本身的 CastGfx）
	Leverage           int // 物理技能傷害倍率（type 1 用，damage = STR * leverage / 10）
	ChangeTarget       int // 0=攻擊目標, 1=不變, 2=自己, 3=隨機
	CompanionTargetID  int32
	SummonID           int32 // 召喚 NPC ID（type 3 用）
	SummonMin          int   // 召喚最小數量
	SummonMax          int   // 召喚最大數量
	PolyID             int32 // 變形 GFX ID（type 4 用）
}

// AIContext 是怪物 AI 決策所需的預先打包資料。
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
	Ranged    int // 1=近戰，>1=遠程射程
	Agro      bool

	// 目標（由 Go 偵測；0 = 沒有目標）
	TargetID    int
	TargetX     int
	TargetY     int
	TargetDist  int // 切比雪夫距離
	TargetAC    int
	TargetLevel int

	// 冷卻狀態
	CanAttack bool
	CanMove   bool

	// 怪物技能
	Skills []MobSkillEntry

	// 閒晃狀態
	WanderDist int
	SpawnDist  int // 與出生點的距離
}

// AICommand 是 AI 回傳的一個動作。
//
// Type：attack、ranged_attack、skill、move_toward、wander、lose_aggro、idle、flee、
// summon、poly，以及各種 area_*、spawn_effect。
type AICommand struct {
	Type              string
	ActNo             int
	SkillType         int
	SkillID           int
	ActID             int
	GfxID             int   // 這隻怪物專用的法術特效（0 = 用技能本身的 CastGfx）
	Leverage          int   // 物理技能傷害倍率（type 1 用）
	Dir               int   // wander 的方向 0~7；-1 = 繼續目前方向；-2 = 朝出生點；8~39 = 停頓
	ChangeTarget      int   // 0/1=攻擊目標, 2=自己
	TriggerRange      int   // Yiwei mobskill TriRange，change_target=3 重新選目標時使用
	ReuseDelay        int   // Yiwei mobskill reuseDelay，毫秒
	Range             int   // Yiwei mobskill range 欄位
	AreaWidth         int   // Yiwei mobskill area_width 欄位
	AreaHeight        int   // Yiwei mobskill area_height 欄位
	CompanionTargetID int32 // Yiwei TriCompanionHp 重新指定的 NPC 目標
	SummonID          int32 // 召喚 NPC ID
	SummonMin         int
	SummonMax         int
	PolyID            int32 // 變形 GFX ID
}

// Run 對一隻怪物做一次決策。
func Run(ctx AIContext) []AICommand {
	// 有仇恨目標
	if ctx.TargetID > 0 {
		return withTarget(ctx)
	}
	// 沒有目標：閒晃
	if ctx.CanMove {
		return []AICommand{{Type: "wander", Dir: pickWanderDir(ctx)}}
	}
	return []AICommand{{Type: "idle"}}
}

func single(typ string) []AICommand { return []AICommand{{Type: typ}} }

// withTarget 是有目標時的決策。
func withTarget(ctx AIContext) []AICommand {
	// 非戰鬥 NPC（鹿、兔等）：無攻擊力 + 有移動力 + 低等級 → 逃跑
	if ctx.AtkSpeed == 0 && ctx.MoveSpeed > 0 && ctx.Level <= 90 {
		if ctx.TargetDist > 17 {
			return single("lose_aggro")
		}
		if ctx.CanMove {
			return single("flee")
		}
		return single("idle")
	}

	// 目標太遠：放棄仇恨
	if ctx.TargetDist > 15 {
		return single("lose_aggro")
	}

	atkRange := 1
	if ctx.Ranged > 1 {
		atkRange = ctx.Ranged
	}

	// 在攻擊範圍內：打，或等冷卻（絕不移動）
	if ctx.TargetDist <= atkRange {
		if !ctx.CanAttack {
			return single("idle")
		}
		if cmd, ok := tryUseSkill(ctx); ok {
			return []AICommand{cmd}
		}
		// 遠程怪物且目標比近戰距離遠：遠程攻擊
		if ctx.Ranged > 1 && ctx.TargetDist > 1 {
			return single("ranged_attack")
		}
		return single("attack")
	}

	// 範圍外：先試能打到的技能，否則追
	if ctx.CanAttack {
		if cmd, ok := tryUseSkill(ctx); ok {
			return []AICommand{cmd}
		}
	}
	if ctx.CanMove {
		return single("move_toward")
	}
	return single("idle")
}

// floorDiv 等同 Lua 的 math.floor(a / b)（b > 0）。
func floorDiv(a, b int) int {
	q := a / b
	if a%b != 0 && a < 0 {
		q--
	}
	return q
}

// areaSkill 是 Java 的範圍特殊技能（type 5~17），不檢查也不消耗 MP。
func areaSkill(t int) bool { return t >= 5 && t <= 17 }

// tryUseSkill 試著使用怪物技能。
func tryUseSkill(ctx AIContext) (AICommand, bool) {
	if len(ctx.Skills) == 0 {
		return AICommand{}, false
	}

	hpPct := 100
	if ctx.MaxHP > 0 {
		hpPct = floorDiv(ctx.HP*100, ctx.MaxHP)
	}

	type candidate struct {
		command       AICommand
		triggerRandom int
	}
	var candidates []candidate
	for _, sk := range ctx.Skills {
		usable := false

		// HP 門檻（0 = 無門檻，否則只在 HP% <= TriggerHP 時使用）
		if sk.TriggerHP > 0 {
			if hpPct > sk.TriggerHP {
				continue
			}
			usable = true
		}

		// 同伴 HP 觸發：Go 端已先確認有有效目標才會帶進來
		if sk.TriggerCompanionHP > 0 {
			usable = true
		}

		// 距離檢查，對應 Yiwei L1MobSkill.isTriggerDistance()
		if sk.TriggerRange != 0 {
			usable = true
			dist := sk.TargetDist
			if sk.CompanionTargetID == 0 && dist == 0 && ctx.TargetDist > 0 {
				dist = ctx.TargetDist
			}
			if !triggerDistanceLikeJava(sk.TriggerRange, dist) {
				continue
			}
		}

		// 觸發次數已由 Go 端先過濾；還有剩就可用
		if sk.TriggerCount > 0 {
			usable = true
		}

		if !usable {
			continue
		}

		// MP 檢查（Java 的範圍特殊技能不檢查也不消耗 MP）
		if !areaSkill(sk.Type) && sk.MpConsume > 0 && sk.MpConsume > ctx.MP {
			continue
		}

		// Java 在選出一個候選後才套用 trigger_random
		candidates = append(candidates, candidate{buildCommand(sk), sk.TriggerRandom})
	}

	if len(candidates) == 0 {
		return AICommand{}, false
	}
	// 注意：這裡沿用舊 Lua 的判斷「TriggerRandom > 擲骰（1~100）就放棄」。Java（L1MobSkillUse.isSkillUseble）
	// 是「擲骰 > TriggerRandom 才放棄」，兩者機率互補；為了與舊版行為完全一致先照舊，修正與否由設計者決定。
	selected := candidates[rand.Intn(len(candidates))]
	if selected.triggerRandom <= 0 || selected.triggerRandom > rand.Intn(100)+1 {
		return AICommand{}, false
	}
	return selected.command, true
}

// triggerDistanceLikeJava 對應 Java isTriggerDistance：負值 = 距離不超過 |值|；正值 = 距離至少 值。
func triggerDistanceLikeJava(triggerRange, distance int) bool {
	switch {
	case triggerRange < 0:
		return distance <= -triggerRange
	case triggerRange > 0:
		return distance >= triggerRange
	}
	return false
}

// areaCommands 是只帶 act_no／skill_type／act_id／reuse_delay 的範圍技能。
var areaCommands = map[int]string{
	5:  "area_shock_stun",            // 範圍衝暈（areashock_stun）
	6:  "area_cancellation",          // 範圍魔法相消（areacancellation）
	7:  "area_weapon_break",          // weapon_break
	8:  "area_potion_turn_to_damage", // 範圍藥水侵蝕術（potionturntodmg）
	9:  "area_pollute_water_wave",    // 範圍污濁的水流（pollutewaterwave）
	10: "area_heal_turn_to_damage",   // 範圍治癒侵蝕術（healturntodmg）
	11: "area_silence",               // 範圍沉默（areasilence）
	12: "area_decay_potion",          // 範圍藥水霜化（areadecaypotion）
	17: "area_curse_paralyze",        // areams，固定 CURSE_PARALYZE(33)
}

// buildCommand 把技能轉成動作；技能資料不完整（例如召喚沒有 summon_id）時退回一般技能。
func buildCommand(sk MobSkillEntry) AICommand {
	if name, ok := areaCommands[sk.Type]; ok {
		return AICommand{Type: name, ActNo: sk.ActNo, SkillType: sk.Type, ActID: sk.ActID, ReuseDelay: sk.ReuseDelay}
	}

	switch {
	case sk.Type == 13: // 範圍風之枷鎖（areawindshackle）
		return AICommand{Type: "area_wind_shackle", ActNo: sk.ActNo, SkillType: sk.Type, ActID: sk.ActID, GfxID: sk.GfxID, ReuseDelay: sk.ReuseDelay}
	case sk.Type == 14 && sk.SkillID > 0: // areadebuff
		return AICommand{Type: "area_debuff", ActNo: sk.ActNo, SkillType: sk.Type, SkillID: sk.SkillID, ActID: sk.ActID, GfxID: sk.GfxID, Leverage: sk.Leverage, ReuseDelay: sk.ReuseDelay}
	case sk.Type == 15 && sk.SummonID > 0: // area_poison
		return AICommand{Type: "area_poison", ActNo: sk.ActNo, SkillType: sk.Type, ActID: sk.ActID, Leverage: sk.Leverage, SummonID: sk.SummonID, ReuseDelay: sk.ReuseDelay}
	case sk.Type == 16 && sk.SummonID > 0: // SpawnEffect
		return AICommand{Type: "spawn_effect", ActNo: sk.ActNo, SkillType: sk.Type, ActID: sk.ActID, Leverage: sk.Leverage, SummonID: sk.SummonID, ReuseDelay: sk.ReuseDelay}
	case sk.Type == 3 && sk.SummonID > 0: // 召喚
		return AICommand{Type: "summon", ActNo: sk.ActNo, SkillType: sk.Type, SkillID: sk.SkillID, GfxID: sk.GfxID, SummonID: sk.SummonID, SummonMin: sk.SummonMin, SummonMax: sk.SummonMax, ReuseDelay: sk.ReuseDelay}
	case sk.Type == 4 && sk.PolyID > 0: // 群體變形（poly）
		return AICommand{Type: "poly", ActNo: sk.ActNo, SkillType: sk.Type, ActID: sk.ActID, PolyID: sk.PolyID, ReuseDelay: sk.ReuseDelay}
	}

	return AICommand{
		Type: "skill", ActNo: sk.ActNo, SkillType: sk.Type, SkillID: sk.SkillID, ActID: sk.ActID, GfxID: sk.GfxID,
		Leverage: sk.Leverage, ChangeTarget: sk.ChangeTarget, TriggerRange: sk.TriggerRange, ReuseDelay: sk.ReuseDelay,
		Range: sk.Range, AreaWidth: sk.AreaWidth, AreaHeight: sk.AreaHeight, CompanionTargetID: sk.CompanionTargetID,
	}
}

// pickWanderDir 挑閒晃方向：0~7 新方向、-1 繼續目前方向、-2 朝出生點走、8~39 停頓。
func pickWanderDir(ctx AIContext) int {
	if ctx.WanderDist > 0 {
		return -1
	}
	if ctx.SpawnDist > 20 {
		return -2 // Go 端另外算朝出生點的方向
	}
	// Java L1NpcInstance.noTarget()：0~39，0~7 移動、8~39 停頓
	return rand.Intn(40)
}
