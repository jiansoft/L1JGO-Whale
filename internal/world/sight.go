package world

// gmLevel 是 GM 的最低權限（docs/SETUP.md）。
const gmLevel int16 = 200

// IsGM 回報玩家是不是 GM。
func (p *PlayerInfo) IsGM() bool { return p.AccessLevel >= gmLevel }

// SeesInvisible 回報 p 看不看得到隱身的 other：用 .findinvis 的 GM 看得到，但 GM 自己隱身時誰都看不到。
func (p *PlayerInfo) SeesInvisible(other *PlayerInfo) bool { return p.FindInvis && !other.IsGM() }

// CanSee 回報 p 的畫面上該不該有 other（Java: L1PcInstance.onPerceive）。
func (p *PlayerInfo) CanSee(other *PlayerInfo) bool {
	return !other.Invisible || p.SeesInvisible(other)
}

// InView 判斷 other 是不是在自己的畫面內：同一張地圖、同一個副本，而且夠近。
func (p *PlayerInfo) InView(other *PlayerInfo) bool {
	return p.MapID == other.MapID && p.ShowID == other.ShowID && inView(p.X, p.Y, other.X, other.Y)
}
