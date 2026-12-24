package combat

import "math"

// PKLawfulResult 是 PK 後的新正義值。
type PKLawfulResult struct {
	NewLawful int32
}

// PKTimers 是 PK 相關計時（tick，200ms 一個）。
type PKTimers struct {
	PinkNameTicks int
	WantedTicks   int
}

// PKThresholds 是 PK 次數門檻。
type PKThresholds struct {
	Warning int32 // 開始紅字警告
	Punish  int32 // 警告訊息中提到的處罰上限
}

// PKTimersValue 回傳 PK 計時：粉紅名 180 秒、通緝 1 小時（Java 3600000ms）。
func PKTimersValue() PKTimers { return PKTimers{PinkNameTicks: 900, WantedTicks: 18000} }

// PKThresholdsValue 回傳 PK 次數門檻。
func PKThresholdsValue() PKThresholds { return PKThresholds{Warning: 5, Punish: 10} }

// PKLawfulPenalty 是殺人者的新正義值（Java L1PcInstance）：
// 50 級以下 -(Lv²×4)，50 級以上 -(Lv³×0.08)；若比目前再扣 1000 還高則改用目前 -1000；夾在 int16 範圍。
func PKLawfulPenalty(killerLevel int, killerLawful int32) PKLawfulResult {
	lv := float64(killerLevel)
	var newLawful float64
	if killerLevel < 50 {
		newLawful = -1 * math.Floor(lv*lv*4)
	} else {
		newLawful = -1 * math.Floor(lv*lv*lv*0.08)
	}
	if cur := float64(killerLawful) - 1000; cur < newLawful {
		newLawful = cur
	}
	newLawful = min(max(newLawful, -32768), 32767)
	return PKLawfulResult{NewLawful: int32(newLawful)}
}

// deathDropRate 是死亡掉落道具的千分率（Java L1PcInstance.Death.run）：
// 正義值約 32000 以上不掉，越低越容易掉，負值再加倍（最高 520）。
func deathDropRate(lawful int32) int {
	rate := -int(((float64(lawful)+32768)/1000 - 65) * 4)
	if lawful < 0 {
		rate *= 2
	}
	return max(0, rate)
}

// DeathItemDrop 決定這次死亡掉落幾件道具（0～4）。
func DeathItemDrop(lawful int32) int {
	if random(1, 1000) > deathDropRate(lawful) {
		return 0
	}
	switch {
	case lawful <= -30000:
		return random(1, 4)
	case lawful <= -20000:
		return random(1, 3)
	case lawful <= -10000:
		return random(1, 2)
	default:
		return 1
	}
}
