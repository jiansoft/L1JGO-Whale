package handler

import "github.com/l1jgo/server/internal/world"

// 基礎 AC 與抗魔（Java L1PcInstance.resetBaseAc／resetBaseMr、CalcStat.calcAc／calcStatMr）。

// baseACAdjust 等級與基礎敏捷降低的 AC（Java calcAc 的 10 - 結果）。
func baseACAdjust(level, baseDex int16) int16 {
	var div int16
	switch {
	case baseDex <= 9:
		div = 8
	case baseDex <= 12:
		div = 7
	case baseDex <= 15:
		div = 6
	case baseDex <= 17:
		div = 5
	default:
		div = 4
	}
	return -(level / div)
}

// classBaseMR 職業基礎抗魔：王族 10、騎士 0、妖精 25、法師 15、黑妖 10、龍騎士 18、幻術師 20。
var classBaseMR = [...]int16{10, 0, 25, 15, 10, 18, 20}

// statMR 精神帶來的抗魔（Java calcStatMr）。
func statMR(wis int16) int16 {
	switch {
	case wis <= 14:
		return 0
	case wis <= 16:
		return 3
	case wis <= 23:
		return [...]int16{6, 10, 15, 21, 28, 37, 47}[wis-17]
	case wis <= 29:
		return 50
	case wis <= 34:
		return 52
	case wis <= 39:
		return 55
	case wis <= 43:
		return 59
	case wis <= 46:
		return 62
	case wis <= 49:
		return 64
	default:
		return 65
	}
}

// BaseMR 計算職業、精神（含裝備）、創角精神與等級的基礎抗魔。
func BaseMR(p *world.PlayerInfo) int16 {
	mr := statMR(p.Wis) + p.Level/2 + int16(p.InitBonus.MR)
	if int(p.ClassType) >= 0 && int(p.ClassType) < len(classBaseMR) {
		mr += classBaseMR[p.ClassType]
	}
	return mr
}

func baseACMR(p *world.PlayerInfo) (adj, mr int16) {
	return baseACAdjust(p.Level, BaseStats(p).Dex) - int16(p.InitBonus.AC), BaseMR(p)
}

// BaseACMRSettled 判斷基礎 AC 與抗魔是不是已經照目前的等級與能力值算好，只讀不改。
func BaseACMRSettled(p *world.PlayerInfo) bool {
	adj, mr := baseACMR(p)
	return adj == p.BaseACAdj && mr == p.BaseMR
}

// SyncBaseACMR 依目前等級與能力值重算基礎 AC 與抗魔，回傳是否有變動。
// 等級、加點、萬能藥、裝備與 buff 改到敏捷或精神之後都要呼叫。
func SyncBaseACMR(p *world.PlayerInfo) bool {
	if BaseACMRSettled(p) {
		return false
	}
	adj, mr := baseACMR(p)
	p.AC += adj - p.BaseACAdj
	p.BaseACAdj, p.BaseMR = adj, mr
	return true
}

const skillEraseMagic int32 = 153

// TotalMR 判定用的抗魔：加成加上基礎；中了魔法消除時只剩四分之一。
func TotalMR(p *world.PlayerInfo) int16 {
	mr := p.MR + p.BaseMR
	if p.HasBuff(skillEraseMagic) {
		mr /= 4
	}
	return mr
}
