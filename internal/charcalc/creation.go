package charcalc

import "slices"

// CharCreateData 是職業建立角色時的初始資料。
type CharCreateData struct {
	BaseSTR, BaseDEX, BaseCON, BaseWIS, BaseCHA, BaseINT int
	BonusAmount                                          int
	BaseHP, BaseMP                                       int
	MaleGFX, FemaleGFX                                   int
	InitialSpells                                        []int
}

var classData = map[int]CharCreateData{
	0: {BaseSTR: 13, BaseDEX: 10, BaseCON: 10, BaseWIS: 11, BaseCHA: 13, BaseINT: 10, BonusAmount: 8, BaseHP: 14, BaseMP: 4, MaleGFX: 0, FemaleGFX: 1},
	1: {BaseSTR: 16, BaseDEX: 12, BaseCON: 14, BaseWIS: 9, BaseCHA: 12, BaseINT: 8, BonusAmount: 4, BaseHP: 16, BaseMP: 2, MaleGFX: 61, FemaleGFX: 48},
	2: {BaseSTR: 11, BaseDEX: 12, BaseCON: 12, BaseWIS: 12, BaseCHA: 9, BaseINT: 12, BonusAmount: 7, BaseHP: 15, BaseMP: 6, MaleGFX: 138, FemaleGFX: 37},
	3: {BaseSTR: 8, BaseDEX: 7, BaseCON: 12, BaseWIS: 12, BaseCHA: 8, BaseINT: 12, BonusAmount: 16, BaseHP: 12, BaseMP: 10, MaleGFX: 734, FemaleGFX: 1186},
	4: {BaseSTR: 12, BaseDEX: 15, BaseCON: 8, BaseWIS: 10, BaseCHA: 9, BaseINT: 11, BonusAmount: 10, BaseHP: 12, BaseMP: 6, MaleGFX: 2786, FemaleGFX: 2796},
	5: {BaseSTR: 13, BaseDEX: 11, BaseCON: 14, BaseWIS: 12, BaseCHA: 8, BaseINT: 11, BonusAmount: 6, BaseHP: 16, BaseMP: 4, MaleGFX: 6658, FemaleGFX: 6661},
	6: {BaseSTR: 11, BaseDEX: 10, BaseCON: 12, BaseWIS: 12, BaseCHA: 8, BaseINT: 12, BonusAmount: 10, BaseHP: 14, BaseMP: 8, MaleGFX: 6671, FemaleGFX: 6650},
}

// 初始魔法：只有法師（3）會有：初級治癒術、日光術、魔法箭。
var classSpells = map[int][]int{3: {1, 2, 4}}

// CreateData 回傳職業的建立資料副本；沒有這個職業回傳 nil。
func CreateData(classType int) *CharCreateData {
	d, ok := classData[classType]
	if !ok {
		return nil
	}
	d.InitialSpells = slices.Clone(classSpells[classType]) // 沒有初始魔法時為 nil
	return &d
}

// InitHP 是建立角色的初始 HP（CON 加成）；未知職業 14。
func InitHP(classType, con int) int {
	d, ok := classData[classType]
	if !ok {
		return 14
	}
	switch {
	case con >= 16:
		return d.BaseHP + 3
	case con >= 14:
		return d.BaseHP + 2
	case con >= 12:
		return d.BaseHP + 1
	}
	return d.BaseHP
}

// InitMP 是建立角色的初始 MP（WIS 加成）；未知職業 4。
func InitMP(classType, wis int) int {
	d, ok := classData[classType]
	if !ok {
		return 4
	}
	switch {
	case wis >= 16:
		return d.BaseMP + 3
	case wis >= 14:
		return d.BaseMP + 2
	case wis >= 12:
		return d.BaseMP + 1
	}
	return d.BaseMP
}
