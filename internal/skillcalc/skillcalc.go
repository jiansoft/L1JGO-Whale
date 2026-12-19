// Package skillcalc 是技能相關的資料表：復活術效果、各職業魔法商店的等級分段
// （原 scripts/skill/*.lua）。
package skillcalc

// ResurrectResult 是復活術的效果。
type ResurrectResult struct {
	HPRatio float64 // 回復 MaxHP 的比例（0.0~1.0）
	MPRatio float64
	FixedHP int // 固定回復量（目前沒有技能使用）
}

// 注意：技能 18（起死回生術）是 TURN_UNDEAD（對不死族即死），不是復活技能。
var resurrectEffects = map[int]ResurrectResult{
	61:  {HPRatio: 0.5},               // 返生術：50% HP（Java RESURRECTION）
	75:  {HPRatio: 1.0, MPRatio: 1.0}, // 終極返生術：全恢復（Java GREATER_RESURRECTION）
	131: {HPRatio: 0.5, MPRatio: 0.5}, // 世界樹的呼喚：50%
	165: {HPRatio: 1.0, MPRatio: 1.0}, // 生命呼喚：全恢復
}

// ResurrectEffect 回傳復活術的效果副本；不是復活技能回傳 nil。
func ResurrectEffect(skillID int) *ResurrectResult {
	r, ok := resurrectEffects[skillID]
	if !ok {
		return nil
	}
	return &r
}

// SpellTier 是魔法商店的一個分段：技能等級範圍、需要的角色等級與價格（金幣）。
type SpellTier struct {
	MinSkillLevel int
	MaxSkillLevel int
	MinCharLevel  int
	Cost          int
}

// 職業代碼：0=王族 1=騎士 2=精靈 3=法師 4=黑暗精靈 5=龍騎士 6=幻術師。
var spellTiers = map[int][]SpellTier{
	0: {{15, 15, 10, 100}, {16, 16, 20, 400}},
	1: {{11, 11, 50, 100}},
	2: {{17, 18, 8, 100}, {19, 20, 16, 400}, {21, 22, 24, 900}},
	3: {{1, 1, 4, 100}, {2, 2, 8, 400}, {3, 3, 12, 900}},
	4: {{13, 13, 12, 100}, {14, 14, 24, 400}},
	5: {{23, 23, 15, 100}, {24, 24, 30, 400}},
	6: {{25, 25, 15, 100}, {26, 26, 30, 400}},
}

// SpellTiers 回傳職業的魔法商店分段副本；沒有這個職業回傳 nil。
func SpellTiers(classType int) []SpellTier {
	tiers, ok := spellTiers[classType]
	if !ok {
		return nil
	}
	return append([]SpellTier(nil), tiers...)
}
