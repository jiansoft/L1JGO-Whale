package combat

// 屬性加成表（原 scripts/core/tables.lua），索引 0..maxIndex。
// 表的產生方式與舊 Lua 迴圈逐行對應。
const maxIndex = 127

var (
	strHit  [maxIndex + 1]int
	strDmg  [maxIndex + 1]int
	strCrit [maxIndex + 1]int
	dexHit  [maxIndex + 1]int
	dexDmg  [maxIndex + 1]int
	dexCrit [maxIndex + 1]int
)

func init() {
	// STR_HIT
	for i := 0; i <= 7; i++ {
		strHit[i] = 4
	}
	v := 4
	for i := 8; i <= maxIndex; i++ {
		if i%3 == 0 || i%3 == 2 {
			v++
		}
		strHit[i] = v
	}

	// STR_DMG
	for i := 0; i <= 9; i++ {
		strDmg[i] = 2
	}
	v = 2
	for i := 10; i <= maxIndex; i++ {
		if i%2 == 0 {
			v++
		}
		strDmg[i] = v
	}

	// STR_CRIT / DEX_CRIT（40 以上：floor((x-30)/10)）
	for i := 40; i <= maxIndex; i++ {
		strCrit[i] = (i - 30) / 10
		dexCrit[i] = (i - 30) / 10
	}

	// DEX_HIT
	for i := 0; i <= 7; i++ {
		dexHit[i] = -3
	}
	v = -3
	for i := 8; i <= maxIndex; i++ {
		v++
		dexHit[i] = v
	}

	// DEX_DMG
	for i := 0; i <= 8; i++ {
		dexDmg[i] = 2
	}
	v = 2
	for i := 9; i <= maxIndex; i++ {
		if i%3 == 0 {
			v++
		}
		dexDmg[i] = v
	}
}

// lookup 等同 Lua 的 table_lookup：索引夾在 [0, maxIndex]。
func lookup(tbl *[maxIndex + 1]int, index int) int {
	if index < 0 {
		index = 0
	}
	if index > maxIndex {
		index = maxIndex
	}
	return tbl[index]
}

// pureStatBonus 等同 Lua 的 pure_stat_bonus：原始屬性 25~44 每 10 點 +1，45 以上 +5。
func pureStatBonus(stat int) int {
	if stat >= 25 && stat <= 44 {
		return (stat - 15) / 10 // stat >= 25，無負數，等同 math.floor
	}
	if stat >= 45 {
		return 5
	}
	return 0
}

// applyEREvasion 等同 Lua 的 apply_er_evasion：命中後再以 ER 閃避判定一次。
func applyEREvasion(isHit bool, dodge int) bool {
	if !isHit {
		return false
	}
	if dodge <= 0 {
		return true
	}
	return random(1, 3000) > dodge
}

var (
	intCrit     [maxIndex + 1]int
	intMagicHit [maxIndex + 1]int
)

func init() {
	// INT_CRIT：35 以上 floor((x-30)/5)
	for i := 35; i <= maxIndex; i++ {
		intCrit[i] = (i - 30) / 5
	}
	// INT_MAGIC_HIT：23 起每逢 x%3==2 +1
	v := 0
	for i := 23; i <= maxIndex; i++ {
		if i%3 == 2 {
			v++
		}
		intMagicHit[i] = v
	}
}
