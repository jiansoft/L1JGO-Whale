package combat

// BuffEffect 是 buff 的屬性變化、互斥清單與旗標（原 scripts/combat/buffs.lua 的 BUFF_DEFS）。
type BuffEffect struct {
	AC, Str, Dex, Con, Wis, Intel, Cha   int
	MaxHP, MaxMP                         int
	HitMod, DmgMod                       int
	SP, MR                               int
	HPR, MPR                             int
	BowHit, BowDmg                       int
	WeightPct                            int
	Dodge                                int
	FireRes, WaterRes, WindRes, EarthRes int
	RegistSustain, RegistFreeze          int
	RegistStun, RegistStone              int
	RegistBlind, RegistSleep             int
	MagicCritical                        int
	Exclusions                           []int
	MoveSpeed                            int // 1=加速, 2=緩速
	BraveSpeed                           int // 4=勇敢／聖潔之行
	Invisible                            bool
	Paralyzed                            bool
	Sleeped                              bool
}

const (
	skillAdvanceSpirit = 79 // 靈魂昇華：MaxHP/MaxMP + 等級/5（至少 1）
	moveHaste          = 1
	moveSlow           = 2
)

var dragonEyeExclusions = []int{6683, 6684, 6685, 6686, 6687, 6688, 6689}

// buffDefs 照搬 BUFF_DEFS；空結構代表只有計時器的旗標型 buff。
var buffDefs = map[int]BuffEffect{
	// ==================== 法師（1-80） ====================
	3:  {AC: -2, Exclusions: []int{24, 21, 159}}, // 保護罩
	21: {AC: -3, Exclusions: []int{3, 24}},       // 鎧甲護持
	24: {AC: -3, Exclusions: []int{3, 21}},       // 暗影之盾

	8:  {DmgMod: 1, HitMod: 1, Exclusions: []int{12, 48}}, // 神聖武器：對不死系另外加傷，見 system.meleeOnNpc
	12: {DmgMod: 2, Exclusions: []int{8, 48}},             // 擬似魔法武器
	48: {DmgMod: 2, HitMod: 2, Exclusions: []int{8, 12}},  // 祝福魔法武器

	14: {}, // 負重強化
	20: {}, // 闇盲咒術

	26: {Dex: 5, Exclusions: []int{110}}, // 通暢氣脈術（Java REPEATEDSKILLS[4]={26,110}）

	29: {MoveSpeed: moveSlow, Exclusions: []int{43, 54}}, // 緩速術

	31: {},       // 魔法屏障
	32: {MPR: 5}, // 冥想術
	33: {},       // 木乃伊的詛咒
	36: {},       // 迷魅術
	40: {},       // 黑闇之影

	42: {Str: 5, Exclusions: []int{109}}, // 體魄強健術（Java REPEATEDSKILLS[5]={42,109}）

	43: {MoveSpeed: moveHaste, Exclusions: []int{29, 76, 54}}, // 加速術

	47: {DmgMod: -5, HitMod: -1}, // 弱化術

	50: {Paralyzed: true},                                     // 冰矛圍籬
	52: {BraveSpeed: 4, Exclusions: []int{101, 150, 186}},     // 神聖疾走
	54: {MoveSpeed: moveHaste, Exclusions: []int{43, 29, 76}}, // 強力加速術

	55: {HitMod: 2, DmgMod: 5, AC: 10}, // 狂暴術
	56: {DmgMod: -6, AC: 12},           // 疾病術

	60: {Invisible: true}, // 隱身術

	63: {HPR: 3},        // 能量感測
	64: {},              // 魔法封印
	66: {Sleeped: true}, // 沉睡之霧
	67: {},              // 變形術
	68: {},              // 起死回生術
	71: {},              // 藥水霜化術

	76: {MoveSpeed: moveSlow, Exclusions: []int{43, 54}}, // 集體緩速術

	78: {}, // 絕對屏障

	skillAdvanceSpirit: {}, // 靈魂昇華：依等級動態計算

	// ==================== 黑暗精靈（97-108） ====================
	97: {Invisible: true}, // 暗隱術
	98: {},                // 附加劇毒
	99: {MR: 5},           // 影之防護

	101: {BraveSpeed: 4, Exclusions: []int{52, 150, 186, 1000, 1016}}, // 行走加速
	102: {},                                                           // 燃燒鬥志
	103: {},                                                           // 暗黑盲咒
	104: {},                                                           // 毒性抵抗
	105: {},                                                           // 雙重破壞
	106: {Dodge: 5},                                                   // 暗影閃避：畫面顯示迴避 +50%
	107: {DmgMod: 5},                                                  // 暗影之牙
	112: {},                                                           // 破壞盔甲

	// ==================== 騎士／王族（87-91, 109-118） ====================
	87: {Paralyzed: true}, // 衝擊之暈
	88: {},                // 增幅防禦（flat 減傷在戰鬥路徑處理）
	89: {HitMod: 6},       // 尖刺盔甲
	90: {},                // 堅固防護：只提高遠距離迴避，見 system.playerER
	91: {},                // 反擊屏障

	109: {Str: 3, Exclusions: []int{42}}, // 力量提升
	110: {Dex: 3, Exclusions: []int{26}}, // 敏捷提升
	111: {},                              // 閃避提升：同上
	113: {},                              // 精準目標

	114: {HitMod: 5, BowHit: 5, MR: 20, Exclusions: []int{115}}, // 激勵士氣
	115: {AC: -8, Exclusions: []int{114}},                       // 閃亮之盾
	117: {},                                                     // 衝擊士氣
	118: {},                                                     // 援護盟友

	// ==================== 精靈（129-176） ====================
	129: {MR: 10},                                               // 魔法防禦
	133: {},                                                     // 弱化屬性
	134: {},                                                     // 鏡反射
	137: {Wis: 3},                                               // 淨化精神
	138: {FireRes: 10, WaterRes: 10, WindRes: 10, EarthRes: 10}, // 屬性防禦
	147: {},                                                     // 單屬性防禦

	148: {DmgMod: 4, Exclusions: []int{149, 155, 156, 163, 166}},      // 火焰武器
	149: {BowHit: 6, Exclusions: []int{148, 155, 156, 163, 166}},      // 風之神射
	150: {BraveSpeed: 4, Exclusions: []int{52, 101, 186, 1000, 1016}}, // 風之疾走

	151: {AC: -6, Exclusions: []int{159, 168}},            // 大地防護
	152: {MoveSpeed: moveSlow, Exclusions: []int{43, 54}}, // 地面障礙

	155: {DmgMod: 4, Exclusions: []int{148, 149, 156, 163, 166}},            // 烈炎氣息
	156: {BowHit: 2, BowDmg: 3, Exclusions: []int{148, 149, 155, 163, 166}}, // 暴風之眼
	157: {Paralyzed: true},                                                  // 大地屏障
	158: {HPR: 15},                                                          // 生命之泉

	159: {AC: -7, Exclusions: []int{3, 151, 168}}, // 大地的祝福
	160: {},                                       // 水之防護：只提高遠距離迴避，見 system.playerER
	161: {},                                       // 封印禁地

	163: {DmgMod: 6, HitMod: 3, Exclusions: []int{148, 149, 155, 156, 166}},  // 烈炎武器
	166: {BowDmg: 5, BowHit: -1, Exclusions: []int{148, 149, 155, 156, 163}}, // 暴風神射
	167: {},                                                                  // 風之枷鎖

	168: {AC: -10, Exclusions: []int{151, 159}}, // 鋼鐵防護
	169: {},                                     // 體能激發
	170: {},                                     // 水之生命
	171: {},                                     // 屬性之火
	173: {},                                     // 污濁之水
	174: {},                                     // 暴風一擊
	175: {},                                     // 烈焰之魂
	176: {},                                     // 能量激發

	// ==================== 龍騎士（181-195） ====================
	181: {AC: -5}, // 龍之護鎧
	182: {},       // 燃燒擊砍
	183: {AC: 10}, // 護衛毀滅

	185: {MaxHP: 127, AC: -12, Exclusions: []int{190, 195}},                                          // 安塔瑞斯覺醒
	186: {BraveSpeed: 1, Exclusions: []int{52, 101, 150, 1000, 1016}},                                // 血之渴望
	188: {Dodge: -5},                                                                                 // 恐懼無助
	190: {MR: 30, FireRes: 30, WaterRes: 30, WindRes: 30, EarthRes: 30, Exclusions: []int{185, 195}}, // 法利昂覺醒
	191: {},                                                                                          // 致命身軀
	193: {Str: -3, Intel: -3},                                                                        // 驚悚死神
	195: {Str: 5, Con: 5, Dex: 5, Cha: 5, Intel: 5, Wis: 5, Exclusions: []int{185, 190}},             // 瓦拉卡斯覺醒

	// ==================== 幻術師（201-220） ====================
	201: {Dodge: 5},                                      // 鏡像
	204: {DmgMod: 4, HitMod: 4, BowDmg: 4, BowHit: 4},    // 幻覺：歐吉
	206: {MPR: 2},                                        // 專注
	209: {SP: 2},                                         // 幻覺：巫妖
	211: {},                                              // 耐力：受到的傷害 −2，見 system.applyReductionArmorDamage
	212: {Sleeped: true},                                 // 幻想
	214: {AC: -20},                                       // 幻覺：鑽石高崙
	216: {Str: 1, Con: 1, Dex: 1, Wis: 1, Intel: 1},      // 洞察
	217: {Str: -1, Con: -1, Dex: -1, Wis: -1, Intel: -1}, // 恐慌
	219: {DmgMod: 10, BowDmg: 10},                        // 幻覺：化身，受到的傷害也多 5%，見 system.guardPlayer

	// ==================== 龍副本祝福 ====================
	4009: {HPR: 3, MPR: 3, MaxHP: 100, MaxMP: 50, EarthRes: 30, DmgMod: 1, BowDmg: 1, HitMod: 5, BowHit: 5, WeightPct: 4}, // 卡瑞的祝福
	4010: {HPR: 8, MPR: 1, MaxHP: 80, MaxMP: 10, BowHit: 6, BowDmg: 3, WaterRes: 30, AC: -8},                              // 莎爾的祝福
	4018: {Dex: 5, BowHit: 7, BowDmg: 5, HPR: 10, MPR: 3, MaxHP: 100, MaxMP: 40, WindRes: 30, MR: 15},                     // 甘特的祝福

	// ==================== 龍之眼 ====================
	6683: {DmgMod: 2, RegistStun: 3, Exclusions: dragonEyeExclusions},                     // 火龍之眼
	6684: {RegistStone: 3, Dodge: 1, Exclusions: dragonEyeExclusions},                     // 地龍之眼
	6685: {RegistFreeze: 3, Exclusions: dragonEyeExclusions},                              // 水龍之眼
	6686: {RegistSleep: 3, MagicCritical: 2, Exclusions: dragonEyeExclusions},             // 風龍之眼
	6687: {DmgMod: 2, Dodge: 1, MagicCritical: 2, Exclusions: dragonEyeExclusions},        // 生命之眼
	6688: {RegistBlind: 3, Dodge: 1, Exclusions: dragonEyeExclusions},                     // 誕生之眼
	6689: {RegistSustain: 3, MagicCritical: 2, Dodge: 1, Exclusions: dragonEyeExclusions}, // 形象之眼
}

// BuffEffectFor 回傳技能的 buff 效果副本；沒有定義回傳 nil（呼叫端建立一般計時 buff）。
func BuffEffectFor(skillID, targetLevel int) *BuffEffect {
	def, ok := buffDefs[skillID]
	if !ok {
		return nil
	}
	eff := def
	if def.Exclusions != nil {
		eff.Exclusions = append([]int(nil), def.Exclusions...)
	}
	if skillID == skillAdvanceSpirit {
		bonus := max(1, floorDiv(targetLevel, 5))
		eff.MaxHP, eff.MaxMP = bonus, bonus
	}
	return &eff
}

// nonCancellable 是相消術解除不了的技能（原 NON_CANCELLABLE）。
var nonCancellable = map[int]bool{
	12: true, 21: true, 79: true, // 法師：武器強化、鎧甲護持、靈魂昇華
	87: true, 88: true, 89: true, 90: true, 91: true, // 騎士
	99: true, 106: true, 107: true, // 黑暗精靈
	109: true, 110: true, 111: true, // 王族
	112: true, 208: true, // 破壞盔甲、骷髏毀壞
	185: true, 190: true, 195: true, // 龍騎士覺醒
	204: true, 209: true, 214: true, 219: true, // 幻術師幻覺
	3052:  true,              // 象牙塔妙藥
	97008: true, 97046: true, // 龍之血痕
	1005: true, // 禁言
}

// IsNonCancellable 回報技能效果是否不可被相消術解除。
func IsNonCancellable(skillID int) bool { return nonCancellable[skillID] }
