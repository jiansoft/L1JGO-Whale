package charcalc

// InitialStats 是建立角色（或用回憶蠟燭重新分配）時選的六項能力，零值代表沒有紀錄。
type InitialStats struct {
	Str, Dex, Con, Wis, Cha, Int int16
}

// InitialStatsFrom 還原 Values 存下的六個數字，數量不對就當作沒有紀錄。
func InitialStatsFrom(values []int16) InitialStats {
	if len(values) != 6 {
		return InitialStats{}
	}
	return InitialStats{Str: values[0], Dex: values[1], Con: values[2], Wis: values[3], Cha: values[4], Int: values[5]}
}

// Values 依力量、敏捷、體質、精神、魅力、智力的順序列出；沒有紀錄時是空的。
func (s InitialStats) Values() []int16 {
	if s == (InitialStats{}) {
		return []int16{}
	}
	return []int16{s.Str, s.Dex, s.Con, s.Wis, s.Cha, s.Int}
}

// InitialBonus 是創角能力帶來的永久加成（l1j-tw L1PcInstance.resetOriginal*）。
type InitialBonus struct {
	LevelHP, LevelMP int // 每升一級多得的血量與魔力
	Weight           int // 每點讓最大負重多 4%
	Hit, Dmg         int
	BowHit, BowDmg   int
	MagicHit         int // 抵銷目標抗魔，有害魔法成功率每點加 2%
	MagicCrit        int // 魔法爆擊率（%）
	MagicDmg         int
	MPSaving         int // 每個技能少用的魔力
	MR               int
	AC               int // 降低的防禦值
	ER               int
	HPR, MPR         int
}

// Bonus 依職業算出創角加成。
func (s InitialStats) Bonus(classType int) InitialBonus {
	str, dex, con, wis, intel := s.Str, s.Dex, s.Con, s.Wis, s.Int
	return InitialBonus{
		LevelHP:   hpupSteps.at(classType, con),
		LevelMP:   mpupSteps.at(classType, wis),
		Weight:    strWeightReductionSteps.at(classType, str) + conWeightReductionSteps.at(classType, con),
		Hit:       hitupSteps.at(classType, str),
		Dmg:       dmgupSteps.at(classType, str),
		BowHit:    bowHitupSteps.at(classType, dex),
		BowDmg:    bowDmgupSteps.at(classType, dex),
		MagicHit:  magicHitSteps.at(classType, intel),
		MagicCrit: magicCriticalSteps.at(classType, intel),
		MagicDmg:  magicDamageSteps.at(classType, intel),
		MPSaving:  magicConsumeReductionSteps.at(classType, intel),
		MR:        mrSteps.at(classType, wis),
		AC:        acSteps.at(classType, dex),
		ER:        erSteps.at(classType, dex),
		HPR:       hprSteps.at(classType, con),
		MPR:       mprSteps.at(classType, wis),
	}
}

// LevelUp 是有創角加成的角色升一級增加的血量與魔力。
func (b InitialBonus) LevelUp(classType, con, wis int) LevelUpResult {
	r := LevelUp(classType, con, wis)
	return LevelUpResult{HP: r.HP + b.LevelHP, MP: r.MP + b.LevelMP}
}

// LevelUpWithin 和 LevelUp 相同，但基礎值不超過職業上限；已經超過的不再增加，也不扣回。
// 先截到上限再算創角加成（l1j-tw CalcStat），所以最多只會比上限多出一級的加成。
func (b InitialBonus) LevelUpWithin(classType, con, wis, baseMaxHP, baseMaxMP int) LevelUpResult {
	limit, ok := maxVitals[classType]
	if !ok {
		return b.LevelUp(classType, con, wis)
	}
	r := LevelUp(classType, con, wis)
	return LevelUpResult{
		HP: max(0, min(r.HP, limit.HP-baseMaxHP)+b.LevelHP),
		MP: max(0, min(r.MP, limit.MP-baseMaxMP)+b.LevelMP),
	}
}

// statStep 是能力值達到 from 時的加成。
type statStep struct {
	from  int16
	bonus int
}

// classSteps 是各職業由低到高的加成階段。l1j-tw 有幾張表在能力超過某個值後會變回 0
// （例如法師敏捷 12、幻術師智力 18），看起來是漏寫，這裡維持最高階的加成。
type classSteps map[int][]statStep

func (c classSteps) at(classType int, stat int16) (bonus int) {
	for _, step := range c[classType] {
		if stat >= step.from {
			bonus = step.bonus
		}
	}
	return bonus
}

var hpupSteps = classSteps{
	0: {{12, 1}, {14, 2}, {16, 3}},
	1: {{15, 1}, {17, 3}},
	2: {{13, 1}, {18, 2}},
	3: {{14, 1}, {16, 2}},
	4: {{10, 1}, {12, 2}},
	5: {{15, 1}, {17, 3}},
	6: {{13, 1}, {15, 2}},
}

var mpupSteps = classSteps{
	0: {{16, 1}},
	2: {{14, 1}, {17, 2}},
	3: {{13, 1}, {17, 2}},
	4: {{12, 1}},
	5: {{13, 1}, {16, 2}},
	6: {{13, 1}, {16, 2}},
}

var strWeightReductionSteps = classSteps{
	0: {{14, 1}, {17, 2}, {20, 3}},
	2: {{16, 2}},
	3: {{9, 1}},
	4: {{13, 2}, {16, 3}},
	5: {{16, 1}},
	6: {{18, 1}},
}

var dmgupSteps = classSteps{
	0: {{15, 1}, {18, 2}},
	1: {{18, 2}, {20, 4}},
	2: {{12, 1}, {14, 2}},
	3: {{10, 1}, {12, 2}},
	4: {{14, 1}, {18, 2}},
	5: {{15, 1}, {18, 3}},
	6: {{13, 1}, {15, 2}},
}

var conWeightReductionSteps = classSteps{
	0: {{11, 1}},
	1: {{15, 1}},
	2: {{15, 2}},
	3: {{13, 1}, {15, 2}},
	4: {{9, 1}},
	6: {{17, 1}, {18, 2}},
}

var bowDmgupSteps = classSteps{
	0: {{13, 1}},
	2: {{14, 2}, {17, 3}},
	4: {{18, 2}},
}

var hitupSteps = classSteps{
	0: {{16, 1}, {19, 2}},
	1: {{17, 2}, {19, 4}},
	2: {{13, 1}, {15, 2}},
	3: {{11, 1}, {13, 2}},
	4: {{15, 1}, {18, 2}},
	5: {{14, 1}, {17, 3}},
	6: {{12, 1}, {14, 2}, {16, 3}, {17, 4}},
}

var bowHitupSteps = classSteps{
	2: {{13, 2}, {16, 3}},
	4: {{17, 1}, {18, 2}},
}

var mrSteps = classSteps{
	0: {{12, 1}, {14, 2}},
	1: {{10, 1}, {12, 2}},
	2: {{13, 1}, {16, 2}},
	3: {{15, 1}},
	4: {{11, 1}, {14, 2}, {15, 3}, {16, 4}},
	5: {{14, 2}},
	6: {{15, 2}, {18, 4}},
}

var magicHitSteps = classSteps{
	0: {{12, 1}, {14, 2}},
	1: {{10, 1}, {12, 2}},
	2: {{13, 1}, {15, 2}},
	3: {{14, 1}},
	4: {{12, 1}, {14, 2}},
	5: {{12, 2}, {14, 3}, {16, 4}},
	6: {{13, 1}},
}

var magicCriticalSteps = classSteps{
	2: {{14, 2}, {16, 4}},
	3: {{15, 2}, {16, 4}, {17, 6}, {18, 8}},
}

var magicConsumeReductionSteps = classSteps{
	0: {{11, 1}, {13, 2}},
	1: {{9, 1}, {11, 2}},
	4: {{13, 1}, {15, 2}},
	6: {{14, 1}, {15, 2}},
}

var magicDamageSteps = classSteps{
	3: {{13, 1}},
	5: {{13, 1}, {15, 2}, {17, 3}},
	6: {{16, 1}, {17, 2}},
}

var acSteps = classSteps{
	0: {{12, 1}, {15, 2}, {17, 3}},
	1: {{13, 1}, {15, 3}},
	2: {{15, 1}, {18, 2}},
	3: {{8, 1}, {10, 2}},
	4: {{17, 1}},
	5: {{12, 1}, {14, 2}},
	6: {{11, 1}, {13, 2}},
}

var erSteps = classSteps{
	0: {{14, 1}, {16, 2}, {18, 3}},
	1: {{14, 1}, {16, 3}},
	3: {{9, 1}, {11, 2}},
	4: {{16, 2}},
	5: {{13, 1}, {15, 2}},
	6: {{12, 1}, {14, 2}},
}

var hprSteps = classSteps{
	0: {{13, 1}, {15, 2}, {17, 3}, {18, 4}},
	1: {{16, 2}, {18, 4}},
	2: {{14, 1}, {16, 2}, {17, 3}},
	3: {{17, 1}, {18, 2}},
	4: {{11, 1}, {13, 2}},
	5: {{16, 1}, {18, 3}},
	6: {{14, 1}, {16, 2}},
}

var mprSteps = classSteps{
	0: {{13, 1}, {15, 2}},
	1: {{11, 1}, {13, 2}},
	2: {{15, 1}, {18, 2}},
	3: {{14, 1}, {16, 2}, {18, 3}},
	4: {{13, 1}},
	5: {{15, 1}, {17, 2}},
	6: {{14, 1}, {17, 2}},
}
