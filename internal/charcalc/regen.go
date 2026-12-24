package charcalc

// hpRegenIntervals 是 HP 回復間隔（秒），索引 1=1 級 … 10=10 級以上；越小回復越快（Java lvlTable）。
var hpRegenIntervals = [10]int{30, 25, 20, 16, 14, 12, 11, 10, 9, 3}

const classKnight = 1

// HPRegenInterval 回傳 HP 回復事件的間隔秒數；30 級以上的騎士最快（2 秒）。
func HPRegenInterval(level, classType int) int {
	if level >= 30 && classType == classKnight {
		return 2
	}
	return hpRegenIntervals[min(max(level, 1), 10)-1]
}

// HPRegenContext 是 HP 回復量計算所需資料。
type HPRegenContext struct {
	Level             int
	Con               int
	HPR               int
	InitialHPR        int // 創角體質的加成
	Food              int
	WeightPct         int
	HasExoticVitalize bool
	HasAdditionalFire bool
	Berserk           bool // 狂暴術期間不自然回復
	Bonus             int  // 地點給的加成（盟屋、旅館、世界樹、生命之泉），被擋下時不算
}

// MPRegenContext 是 MP 回復量計算所需資料。
type MPRegenContext struct {
	Wis               int
	MPR               int
	InitialMPR        int // 創角精神的加成
	Food              int
	WeightPct         int
	HasExoticVitalize bool
	HasAdditionalFire bool
	HasBluePotion     bool
	Bonus             int // 地點給的加成，被擋下時不算
}

// regenBlocked 判斷回復是否被擋下（Java isRegenHp / isRegenMp）：
// 負重達 120 以上時，體能激發（169）或能量激發（176）可繞過；沒負重才檢查飽食度 < 3。
func regenBlocked(weightPct, food int, exotic, additionalFire bool) bool {
	if weightPct >= 120 {
		return !exotic && !additionalFire
	}
	return food < 3
}

// HPRegenAmount 是一次 HP 回復量（Java HprExecutor.regenHp）。
// 被擋下時基本回復為 0，裝備的正 HPR 也不算（負的詛咒裝備仍扣）。
// CON 加成：12 級以上且 CON >= 14 時擲 1~min(CON-12, 14)。
func HPRegenAmount(ctx HPRegenContext) int {
	equip := ctx.HPR
	if ctx.Berserk || regenBlocked(ctx.WeightPct, ctx.Food, ctx.HasExoticVitalize, ctx.HasAdditionalFire) {
		return min(equip, 0)
	}
	maxBonus := 1
	if ctx.Level > 11 && ctx.Con >= 14 {
		maxBonus = min(ctx.Con-12, 14)
	}
	return random(1, maxBonus) + ctx.InitialHPR + equip + ctx.Bonus
}

// MPRegenAmount 是一次 MP 回復量（Java MprExecutor.regenMp）。
// WIS 15~16 回 2、17 以上回 3、其餘 1；藍色藥水（1002）再加 max(WIS, 11) - 10。
func MPRegenAmount(ctx MPRegenContext) int {
	equip := ctx.MPR
	if regenBlocked(ctx.WeightPct, ctx.Food, ctx.HasExoticVitalize, ctx.HasAdditionalFire) {
		return min(equip, 0)
	}
	base := 1
	switch {
	case ctx.Wis >= 17:
		base = 3
	case ctx.Wis >= 15:
		base = 2
	}
	if ctx.HasBluePotion {
		base += max(ctx.Wis, 11) - 10
	}
	return base + ctx.InitialMPR + equip + ctx.Bonus
}
