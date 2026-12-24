package combat

// 職業代碼：0=王族 1=騎士 2=精靈 3=法師 4=黑暗精靈 5=龍騎士 6=幻術師。

// ACDefenseMax 是各職業的 AC 防禦上限（Java: L1*ClassFeature.getAcDefenseMax）。
// ac 為已正規化的 max(0, 10 - 目標AC)。
func ACDefenseMax(classType, ac int) int {
	if ac <= 0 {
		return 0
	}
	switch classType {
	case 0, 3:
		return ac / 5
	case 1:
		return ac / 2
	case 2, 4, 5:
		return ac / 3
	case 6:
		return ac / 4
	}
	return 0
}

// MagicLevel 是各職業隨等級的魔法等級（l1j-tw L1*ClassFeature.getMagicLevel）。
func MagicLevel(classType, level int) int {
	if level <= 0 {
		return 0
	}
	switch classType {
	case 0:
		return min(2, level/10)
	case 1:
		return level / 50
	case 2:
		return min(6, level/8)
	case 3:
		return min(10, level/4)
	case 4:
		return min(2, level/12)
	case 5:
		return min(4, level/9)
	case 6:
		return min(6, level/8)
	}
	return 0
}

// ACDefense 回傳要從傷害扣掉的隨機防禦值（Java: L1AttackMode）。
func ACDefense(classType, rawAC int) int {
	ac := max(0, 10-rawAC)
	acDefMax := ACDefenseMax(classType, ac)
	if acDefMax <= 0 {
		return 0
	}
	srcacd := max(1, acDefMax/8)
	return random(0, acDefMax-1) + srcacd
}
