package combat

import "math"

// PKLawfulResult 是 PK 後的新正義值。
type PKLawfulResult struct {
	NewLawful int32
}

// PKItemDropResult 是被 PK 死亡時是否掉寶與件數。
type PKItemDropResult struct {
	ShouldDrop bool
	Count      int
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

// PKItemDrop 決定被 PK 死亡是否掉寶：紅名才會掉，掉落率依正義值，件數依正義值區間 1~4。
func PKItemDrop(victimLawful int32) PKItemDropResult {
	lawful := int(victimLawful)
	if lawful >= 0 {
		return PKItemDropResult{}
	}
	// 掉落率 = -floor(((正義值+32768)/1000 - 65) × 4) × 2（紅名加倍）。正義值 < 0 時括號內必為負，
	// 舊 Lua 的「>= 0 不掉」分支永遠走不到，這裡省略。
	lostRate := -int(math.Floor((float64(lawful+32768)/1000-65)*4)) * 2
	if random(1, 1000) > lostRate {
		return PKItemDropResult{}
	}
	count := 1
	switch {
	case lawful <= -30000:
		count = random(1, 4)
	case lawful <= -20000:
		count = random(1, 3)
	case lawful <= -10000:
		count = random(1, 2)
	}
	return PKItemDropResult{ShouldDrop: true, Count: count}
}
