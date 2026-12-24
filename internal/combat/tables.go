package combat

// 力量與敏捷的加成表（l1j-tw L1Attack），索引就是能力值，超出範圍取兩端。
const maxIndex = 127

var (
	strHit = expand([]int{
		-2, -2, -2, -2, -2, -2, -2, -2, -1, -1, 0, 0, 1, 1, 2, 2, 3, 3, 4, 4, 5, 5, 5, 6, 6, 6,
		7, 7, 7, 8, 8, 8, 9, 9, 9, 10, 10, 10, 11, 11, 11, 12, 12, 12,
		13, 13, 13, 14, 14, 14, 15, 15, 15, 16, 16, 16, 17, 17, 17,
	})
	dexHit = expand([]int{
		-2, -2, -2, -2, -2, -2, -1, -1, 0, 0, 1, 1, 2, 2, 3, 3, 4, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16,
		17, 18, 19, 19, 19, 20, 20, 20, 21, 21, 21, 22, 22, 22, 23,
		23, 23, 24, 24, 24, 25, 25, 25, 26, 26, 26, 27, 27, 27, 28,
	})
	strDmg = accumulate(-6, func(str int) bool {
		switch {
		case str <= 22, str >= 29 && str <= 32:
			return str%2 == 1
		case str <= 28:
			return str%3 == 2
		case str <= 34:
			return true
		}
		return str%4 == 1
	})
	dexDmg = accumulate(0, func(dex int) bool {
		switch {
		case dex <= 14:
			return false
		case dex <= 18, dex == 21:
			return true
		case dex <= 23:
			return false
		case dex <= 35:
			return dex%3 == 1
		}
		return dex%4 == 1
	})
	// intMagicHit 從智力 23 起每 3 點加 1。
	intMagicHit = accumulate(0, func(intel int) bool { return intel >= 23 && intel%3 == 2 })
)

// expand 把從能力值 1 開始列的表展開成完整的表，超過就沿用最後一格。
func expand(from1 []int) (tbl [maxIndex + 1]int) {
	for i := range tbl {
		tbl[i] = from1[min(max(i-1, 0), len(from1)-1)]
	}
	return tbl
}

// accumulate 從 start 開始，能力值每遇到 up 成立就加 1。
func accumulate(start int, up func(stat int) bool) (tbl [maxIndex + 1]int) {
	for i := range tbl {
		if up(i) {
			start++
		}
		tbl[i] = start
	}
	return tbl
}

// lookup 查表，索引夾在 [0, maxIndex]。
func lookup(tbl *[maxIndex + 1]int, index int) int {
	return tbl[min(max(index, 0), maxIndex)]
}

// pureStatBonus 等同 Lua 的 pure_stat_bonus：原始屬性 25~44 每 10 點 +1，45 以上 +5。
func pureStatBonus(stat int) int {
	if stat >= 25 && stat <= 44 {
		return (stat - 15) / 10
	}
	if stat >= 45 {
		return 5
	}
	return 0
}
