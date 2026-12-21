package itemcalc

// PotionEffect 是藥水的種類與參數（原 scripts/item/potions.lua 的 POTIONS）。
// 數值對照 l1j_java Potion.java 與 C_ItemUSe.java（Taiwan 3.80C）。
// 腐敗術（技能 71）會擋下所有可飲用的藥水，由處理器檢查。
type PotionEffect struct {
	Type          string // "heal", "mana", "haste", "brave", "wisdom", "blue_potion", "cure_poison", "eva_breath", "third_speed", "blind"
	Amount        int    // 治療／魔力的基本量
	Range         int    // 魔力藥水：大於 0 時實際量 = Amount + rand(Range)
	Duration      int    // buff 持續秒數
	BraveType     int    // 勇敢類型（1=勇敢, 3=精靈餅乾, 5=生命之樹果實）
	GfxID         int    // 視覺特效
	SP            int    // 慎重藥水增加的魔攻
	ClassRestrict string // 勇敢藥水的職業限制："knight"、"elf"、"crown"、"notDKIL"、"DKIL"、""
}

// potions 的內容與舊 Lua 表逐筆相同（見 parity 測試）。
var potions = map[int]PotionEffect{

	// Heal potions
	40010:  {Type: "heal", Amount: 15, GfxID: 189},  // 治癒藥水
	140010: {Type: "heal", Amount: 25, GfxID: 189},  // 受祝福的治癒藥水
	240010: {Type: "heal", Amount: 10, GfxID: 189},  // 受咀咒的治癒藥水
	40011:  {Type: "heal", Amount: 45, GfxID: 194},  // 強力治癒藥水
	140011: {Type: "heal", Amount: 55, GfxID: 194},  // 受祝福的強力治癒藥水
	40012:  {Type: "heal", Amount: 75, GfxID: 197},  // 終極治癒藥水
	140012: {Type: "heal", Amount: 85, GfxID: 197},  // 受祝福的終極治癒藥水
	40029:  {Type: "heal", Amount: 15, GfxID: 189},  // 象牙塔治癒藥水
	40019:  {Type: "heal", Amount: 15, GfxID: 189},  // 濃縮體力恢復劑
	40020:  {Type: "heal", Amount: 45, GfxID: 194},  // 濃縮強力體力恢復劑
	40021:  {Type: "heal", Amount: 75, GfxID: 197},  // 濃縮終極體力恢復劑
	40022:  {Type: "heal", Amount: 20, GfxID: 189},  // 古代體力恢復劑
	40023:  {Type: "heal", Amount: 30, GfxID: 194},  // 古代強力體力恢復劑
	40024:  {Type: "heal", Amount: 55, GfxID: 197},  // 古代終極體力恢復劑
	40026:  {Type: "heal", Amount: 25, GfxID: 189},  // 香蕉汁
	40027:  {Type: "heal", Amount: 25, GfxID: 189},  // 橘子汁
	40028:  {Type: "heal", Amount: 25, GfxID: 189},  // 蘋果汁
	40058:  {Type: "heal", Amount: 30, GfxID: 189},  // 煙燻的麵包屑
	40071:  {Type: "heal", Amount: 70, GfxID: 197},  // 烤焦的麵包屑
	40506:  {Type: "heal", Amount: 70, GfxID: 197},  // 安特的水果
	140506: {Type: "heal", Amount: 80, GfxID: 197},  // 受祝福的安特的水果
	40734:  {Type: "heal", Amount: 50, GfxID: 189},  // 信賴貨幣
	40043:  {Type: "heal", Amount: 600, GfxID: 189}, // 兔子的肝
	41403:  {Type: "heal", Amount: 300, GfxID: 189}, // 庫傑的糧食
	41337:  {Type: "heal", Amount: 85, GfxID: 197},  // 受祝福的五穀麵包
	49268:  {Type: "heal", Amount: 30, GfxID: 189},  // 愛瑪伊的畫像
	49269:  {Type: "heal", Amount: 30, GfxID: 189},  // 伊森之畫像
	41298:  {Type: "heal", Amount: 4, GfxID: 189},   // 鱈魚
	41299:  {Type: "heal", Amount: 15, GfxID: 194},  // 虎斑帶魚
	41300:  {Type: "heal", Amount: 35, GfxID: 197},  // 鮪魚
	41411:  {Type: "heal", Amount: 10, GfxID: 189},  // 銀のチョンズ
	47114:  {Type: "heal", Amount: 75, GfxID: 197},  // 凝聚的化合物
	49137:  {Type: "heal", Amount: 75, GfxID: 197},  // 鮮奶油蛋糕
	41141:  {Type: "heal", Amount: 75, GfxID: 197},  // 神秘的體力藥水
	41417:  {Type: "heal", Amount: 90, GfxID: 197},  // 刨冰1
	41418:  {Type: "heal", Amount: 90, GfxID: 197},  // 刨冰2
	41419:  {Type: "heal", Amount: 90, GfxID: 197},  // 刨冰3
	41420:  {Type: "heal", Amount: 90, GfxID: 197},  // 刨冰4
	41421:  {Type: "heal", Amount: 90, GfxID: 197},  // 刨冰5

	// Mana potions
	40042: {Type: "mana", Amount: 50, Range: 0},  // 精神藥水 (fixed 50)
	41142: {Type: "mana", Amount: 50, Range: 0},  // 神秘的魔力藥水 (fixed 50)
	40735: {Type: "mana", Amount: 60, Range: 0},  // 勇氣貨幣 (fixed 60)
	41404: {Type: "mana", Amount: 80, Range: 21}, // 庫傑的靈藥 (80 + rand(21))
	40066: {Type: "mana", Amount: 7, Range: 6},   // 年糕 (7 + rand(6))
	41413: {Type: "mana", Amount: 7, Range: 6},   // 月餅 (7 + rand(6))
	40067: {Type: "mana", Amount: 15, Range: 16}, // 艾草年糕 (15 + rand(16))
	41414: {Type: "mana", Amount: 15, Range: 16}, // 福月餅 (15 + rand(16))
	41412: {Type: "mana", Amount: 5, Range: 16},  // 金粽子 (5 + rand(16))

	// Blue potions (MP regen buff) — gfx 190
	40015:  {Type: "blue_potion", Duration: 600, GfxID: 190},  // 藍色藥水 (10 min)
	140015: {Type: "blue_potion", Duration: 700, GfxID: 190},  // 受祝福的藍色藥水
	40736:  {Type: "blue_potion", Duration: 600, GfxID: 190},  // 智慧貨幣
	49306:  {Type: "blue_potion", Duration: 2400, GfxID: 190}, // 福利藍色藥水 (40 min)

	// Haste (speed) potions — gfx 191
	40013:  {Type: "haste", Duration: 300, GfxID: 191},  // 自我加速藥水 (5 min)
	140013: {Type: "haste", Duration: 350, GfxID: 191},  // 受祝福的自我加速藥水
	40018:  {Type: "haste", Duration: 1800, GfxID: 191}, // 強化自我加速藥水 (30 min)
	140018: {Type: "haste", Duration: 2100, GfxID: 191}, // 受祝福的強化自我加速藥水
	40030:  {Type: "haste", Duration: 300, GfxID: 191},  // 象牙塔加速藥水
	40039:  {Type: "haste", Duration: 600, GfxID: 191},  // 紅酒 (10 min)
	40040:  {Type: "haste", Duration: 900, GfxID: 191},  // 威士忌 (15 min)
	49302:  {Type: "haste", Duration: 1200, GfxID: 191}, // 福利加速藥水 (20 min)
	41338:  {Type: "haste", Duration: 1800, GfxID: 191}, // 受祝福的葡萄酒 (30 min)
	41342:  {Type: "haste", Duration: 1800, GfxID: 191}, // 梅杜莎之血 (30 min)
	49140:  {Type: "haste", Duration: 1800, GfxID: 191}, // 綠茶蛋糕卷 (30 min)
	41261:  {Type: "haste", Duration: 30, GfxID: 191},   // 飯團
	41262:  {Type: "haste", Duration: 30, GfxID: 191},   // 雞肉串燒
	41268:  {Type: "haste", Duration: 30, GfxID: 191},   // 小比薩
	41269:  {Type: "haste", Duration: 30, GfxID: 191},   // 烤玉米
	41271:  {Type: "haste", Duration: 30, GfxID: 191},   // 爆米花
	41272:  {Type: "haste", Duration: 30, GfxID: 191},   // 甜不辣
	41273:  {Type: "haste", Duration: 30, GfxID: 191},   // 鬆餅

	// Brave potions — gfx 751
	40014:  {Type: "brave", Duration: 300, BraveType: 1, GfxID: 751, ClassRestrict: "knight"},  // 勇敢藥水 (5 min)
	140014: {Type: "brave", Duration: 350, BraveType: 1, GfxID: 751, ClassRestrict: "knight"},  // 受祝福的勇敢藥水
	41415:  {Type: "brave", Duration: 1800, BraveType: 1, GfxID: 751, ClassRestrict: "knight"}, // 強化勇氣的藥水 (30 min)
	49305:  {Type: "brave", Duration: 1200, BraveType: 1, GfxID: 751, ClassRestrict: "knight"}, // 福利勇敢藥水 (20 min)
	40031:  {Type: "brave", Duration: 600, BraveType: 1, GfxID: 751, ClassRestrict: "crown"},   // 惡魔之血 (10 min)
	40733:  {Type: "brave", Duration: 600, BraveType: 1, GfxID: 751, ClassRestrict: "notDKIL"}, // 名譽貨幣 (10 min)
	40068:  {Type: "brave", Duration: 480, BraveType: 3, GfxID: 751, ClassRestrict: "elf"},     // 精靈餅乾 (8 min)
	140068: {Type: "brave", Duration: 700, BraveType: 3, GfxID: 751, ClassRestrict: "elf"},     // 受祝福的精靈餅乾
	49304:  {Type: "brave", Duration: 1920, BraveType: 3, GfxID: 751, ClassRestrict: "elf"},    // 福利森林藥水 (32 min)
	49158:  {Type: "brave", Duration: 480, BraveType: 5, GfxID: 751, ClassRestrict: "DKIL"},    // 生命之樹果實 (8 min)

	// Wisdom potions (SP+2) — gfx 750
	40016:  {Type: "wisdom", Duration: 300, GfxID: 750, SP: 2},  // 慎重藥水 (5 min)
	140016: {Type: "wisdom", Duration: 360, GfxID: 750, SP: 2},  // 受祝福的慎重藥水
	49307:  {Type: "wisdom", Duration: 1000, GfxID: 750, SP: 2}, // 福利慎重藥水 (~16.7 min)

	// Eva breath potions (underwater)
	40032: {Type: "eva_breath", Duration: 1800, GfxID: 190}, // 伊娃的祝福 (30 min)
	40041: {Type: "eva_breath", Duration: 300, GfxID: 190},  // 人魚之鱗 (5 min)
	41344: {Type: "eva_breath", Duration: 2100, GfxID: 190}, // 水中的水 (35 min)
	49303: {Type: "eva_breath", Duration: 7200, GfxID: 190}, // 福利呼吸藥水 (2 hr max)

	// Third speed potion (3段加速)
	49138: {Type: "third_speed", Duration: 600, GfxID: 7976}, // 巧克力蛋糕 (10 min)

	// Blind potion (curse)
	40025: {Type: "blind", Duration: 16}, // 黑色藥水

	// Antidote (cure poison)
	40017: {Type: "cure_poison", GfxID: 192}, // 翡翠藥水
	40507: {Type: "cure_poison", GfxID: 192}, // 解毒藥水 (variant)
}

// PotionFor 回傳藥水的效果副本；不是藥水回傳 nil。
func PotionFor(itemID int) *PotionEffect {
	p, ok := potions[itemID]
	if !ok {
		return nil
	}
	return &p
}
