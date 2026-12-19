package expcalc

// expTable 是各等級的累積經驗值（原 scripts/core/tables.lua 的 EXP_TABLE，索引為等級 1..100）。
// 51 級以上對齊 Java ExpTable._expTable（每級 +36,065,092），100 為 MAX_EXP。
var expTable = [MaxLevel + 2]int{
	1:   0,
	2:   125,
	3:   300,
	4:   500,
	5:   750,
	6:   1296,
	7:   2401,
	8:   4096,
	9:   6581,
	10:  10000,
	11:  14661,
	12:  20756,
	13:  28581,
	14:  38436,
	15:  50645,
	16:  65556,
	17:  83541,
	18:  104996,
	19:  130341,
	20:  160020,
	21:  194501,
	22:  234276,
	23:  279861,
	24:  331792,
	25:  390641,
	26:  456992,
	27:  531457,
	28:  614672,
	29:  707297,
	30:  810016,
	31:  923537,
	32:  1048592,
	33:  1185937,
	34:  1336352,
	35:  1500641,
	36:  1679632,
	37:  1874177,
	38:  2085152,
	39:  2313457,
	40:  2560016,
	41:  2825777,
	42:  3111713,
	43:  3418818,
	44:  3748113,
	45:  4100642,
	46:  4830002,
	47:  6338418,
	48:  9833681,
	49:  19745870,
	50:  55810962,
	51:  91876054,
	52:  127941146,
	53:  164006238,
	54:  200071330,
	55:  236136422,
	56:  272201514,
	57:  308266606,
	58:  344331698,
	59:  380396790,
	60:  416461882,
	61:  452526974,
	62:  488592066,
	63:  524657158,
	64:  560722250,
	65:  596787342,
	66:  632852434,
	67:  668917526,
	68:  704982618,
	69:  741047710,
	70:  777112802,
	71:  813177894,
	72:  849242986,
	73:  885308078,
	74:  921373170,
	75:  957438262,
	76:  993503354,
	77:  1029568446,
	78:  1065633538,
	79:  1101698630,
	80:  1137763722,
	81:  1173828814,
	82:  1209893906,
	83:  1245958998,
	84:  1282024090,
	85:  1318089182,
	86:  1354154274,
	87:  1390219366,
	88:  1426284458,
	89:  1462349550,
	90:  1498414642,
	91:  1534479734,
	92:  1570544826,
	93:  1606609918,
	94:  1642675010,
	95:  1678740102,
	96:  1714805194,
	97:  1750870286,
	98:  1786935378,
	99:  1823000470,
	100: 1859065562,
}

const (
	// MaxLevel 是等級上限（Java ExpTable.MAX_LEVEL）。
	MaxLevel = 99
	// MaxExp 是經驗值上限（Java ExpTable.MAX_EXP，0x6ecf16da）。
	MaxExp = 1859065562
)

// ForLevel 回傳升到指定等級所需的累積經驗（Java ExpTable.getExpByLevel）。
// 1 級以下為 0；超過 MaxLevel+1 的視為 MaxLevel+1。
func ForLevel(level int) int {
	if level <= 1 {
		return 0
	}
	return expTable[min(level, MaxLevel+1)]
}

// LevelFromExp 由累積經驗反查等級，最高 MaxLevel（Java ExpTable.getLevelByExp）。
func LevelFromExp(exp int) int {
	for lv := MaxLevel; lv >= 2; lv-- {
		if exp >= expTable[lv] {
			return lv
		}
	}
	return 1
}

// needNext 是升到下一級所需的經驗（Java ExpTable.getNeedExpNextLevel）。
func needNext(level int) int { return ForLevel(level+1) - ForLevel(level) }

// DeathPenalty 是死亡扣除的經驗（Java L1PcInstance.deathPenalty）。
// 下一級所需經驗的比例：1-10 級 0；11-44 級 10%；45 級 9%、46 級 8%、47 級 7%、48 級 6%；49 級以上 5%。
// 不會超過目前經驗。
func DeathPenalty(level, exp int) int {
	if level < 11 {
		return 0
	}
	permille := 50
	switch {
	case level < 45:
		permille = 100
	case level == 45:
		permille = 90
	case level == 46:
		permille = 80
	case level == 47:
		permille = 70
	case level == 48:
		permille = 60
	}
	return max(0, min(needNext(level)*permille/1000, exp))
}

// ResExp 是找回死亡損失時加回的經驗（Java L1PcInstance.resExp）。
// 下一級所需經驗的比例：1-44 級 5%；45 級 4.5%、46 級 4%、47 級 3.5%、48 級 3%；49 級以上 2.5%。
func ResExp(level int) int {
	if level >= MaxLevel {
		return 0
	}
	permille := 25
	switch {
	case level < 45:
		permille = 50
	case level == 45:
		permille = 45
	case level == 46:
		permille = 40
	case level == 47:
		permille = 35
	case level == 48:
		permille = 30
	}
	return needNext(level) * permille / 1000
}

// ResExpCost 是向 NPC 找回經驗的金幣費用（Java C_NPCAction "exp"）：
// 45 級以下 等級²×100，以上 等級²×200；正義值 ≥ 0 時半價。
func ResExpCost(level, lawful int) int {
	cost := level * level * 100
	if level >= 45 {
		cost = level * level * 200
	}
	if lawful >= 0 {
		cost /= 2
	}
	return cost
}
