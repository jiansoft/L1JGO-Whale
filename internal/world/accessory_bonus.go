package world

// AccessoryBonus 是飾品強化卷軸累積在單一道具上的加成（Java 存在 character_items 的
// earth_mr/fire_mr/water_mr/wind_mr/hpr/mpr/add_hp/add_mp/m_def/add_sp 欄位）。
// 不同等級的飾品只會累積其中幾項。
type AccessoryBonus struct {
	EarthMR, FireMR, WaterMR, WindMR int16
	HPR, MPR                         int16
	HP, MP                           int16
	MDef, SP                         int16
}

const accessoryBonusFields = 10

// IsZero 回報是否沒有任何加成。
func (b AccessoryBonus) IsZero() bool { return b == AccessoryBonus{} }

// Slice 轉成資料庫用的陣列；沒有加成時回傳 nil（對應空陣列）。
func (b AccessoryBonus) Slice() []int16 {
	if b.IsZero() {
		return nil
	}
	return []int16{b.EarthMR, b.FireMR, b.WaterMR, b.WindMR, b.HPR, b.MPR, b.HP, b.MP, b.MDef, b.SP}
}

// AccessoryBonusFrom 由資料庫陣列還原；長度不足視為沒有加成（資料損毀時不猜測）。
func AccessoryBonusFrom(s []int16) AccessoryBonus {
	if len(s) != accessoryBonusFields {
		return AccessoryBonus{}
	}
	return AccessoryBonus{s[0], s[1], s[2], s[3], s[4], s[5], s[6], s[7], s[8], s[9]}
}
