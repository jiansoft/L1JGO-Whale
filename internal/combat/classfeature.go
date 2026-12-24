package combat

// 職業代碼：0=王族 1=騎士 2=精靈 3=法師 4=黑暗精靈 5=龍騎士 6=幻術師。

// ACDefenseMax 是各職業靠防禦減少怪物傷害的上限（l1j-tw L1*ClassFeature.getAcDefenseMax）。
// ac 為已正規化的 max(0, 10 - 目標AC)。
func ACDefenseMax(classType, ac int) int {
	divisors := [...]int{3, 2, 3, 5, 4, 3, 3}
	if ac <= 0 || classType < 0 || classType >= len(divisors) {
		return 0
	}
	return ac / divisors[classType]
}

// ACDefense 擲出要從怪物的物理傷害扣掉的防禦值（l1j-tw L1Attack.calcPcDefense）。
func ACDefense(classType, rawAC int) int {
	return random(0, ACDefenseMax(classType, 10-rawAC))
}

// classHitBonus 是職業隨等級增加的命中，近戰與射擊相同（l1j-tw L1PcInstance.resetBaseHitup）。
func classHitBonus(classType, level int) int {
	switch classType {
	case 1, 4, 5:
		return level / 3
	case 0, 2, 6:
		return level / 5
	}
	return 0
}

// classDmgBonus 是職業隨等級增加的傷害：騎士、黑妖、龍騎士看近戰，妖精看射擊（l1j-tw resetBaseDmgup）。
func classDmgBonus(classType, level int, ranged bool) int {
	switch classType {
	case 1, 4, 5:
		if !ranged {
			return level / 10
		}
	case 2:
		if ranged {
			return level / 10
		}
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
