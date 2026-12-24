package world

import "github.com/l1jgo/server/internal/data"

// CompanionHate 是寵物或召喚獸造成的仇恨。主人另外記下來，召喚獸消失後掉寶仍算得到主人。
type CompanionHate struct {
	Owner int32 // 主人的 CharID
	Hate  int32
}

// UseTemplate 套用寵物模板的外型、戰鬥數值與自動回復。名字、等級、血魔、經驗與裝備加成不變，
// 所以進化時也用這個；身上的裝備要先脫下，否則防禦加成會被蓋掉。
func (p *PetInfo) UseTemplate(tmpl *data.NpcTemplate, sprTable *data.SprTable) {
	p.NpcID, p.GfxID, p.NameID = tmpl.NpcID, tmpl.GfxID, tmpl.NameID
	p.AC, p.STR, p.DEX, p.MR = tmpl.AC, tmpl.STR, tmpl.DEX, tmpl.MR
	p.BaseLevel, p.Ranged, p.DamageReduction = tmpl.Level, tmpl.Ranged, tmpl.DamageReduction
	p.AtkSpeed, p.MoveSpd = npcSpeeds(tmpl, sprTable)
	p.HPRegen = newNpcRegen(tmpl.HPR, tmpl.HPRInterval)
	p.MPRegen = newNpcRegen(tmpl.MPR, tmpl.MPRInterval)
}

// TickRegen 讓活著的寵物自動回血回魔，回傳血量有沒有改變。
func (p *PetInfo) TickRegen() bool {
	if p.Dead || p.HP <= 0 {
		return false
	}
	before := p.HP
	p.HP = p.HPRegen.tick(p.HP, p.MaxHP)
	p.MP = p.MPRegen.tick(p.MP, p.MaxMP)
	return p.HP != before
}

// SpeedState 是寵物目前的一段加速狀態。
func (p *PetInfo) SpeedState() byte { return (&NpcInfo{ActiveDebuffs: p.Statuses}).SpeedState() }

// SpeedState 是召喚獸目前的一段加速狀態。
func (s *SummonInfo) SpeedState() byte { return (&NpcInfo{ActiveDebuffs: s.Statuses}).SpeedState() }

// UseTemplate 套用召喚獸模板的外型、戰鬥數值與自動回復，並補滿血魔。
func (s *SummonInfo) UseTemplate(tmpl *data.NpcTemplate, sprTable *data.SprTable) {
	s.NpcID, s.GfxID, s.NameID, s.Name = tmpl.NpcID, tmpl.GfxID, tmpl.NameID, tmpl.Name
	s.Level, s.HP, s.MaxHP, s.MP, s.MaxMP = tmpl.Level, tmpl.HP, tmpl.HP, tmpl.MP, tmpl.MP
	s.AC, s.STR, s.DEX, s.MR = tmpl.AC, tmpl.STR, tmpl.DEX, tmpl.MR
	s.AtkDmg = int32(tmpl.Level) + int32(tmpl.STR)/3
	s.Ranged, s.DamageReduction, s.Lawful, s.Size = tmpl.Ranged, tmpl.DamageReduction, tmpl.Lawful, tmpl.Size
	s.AtkSpeed, s.MoveSpd = npcSpeeds(tmpl, sprTable)
	s.StrongerAtNight = strongerAtNight(tmpl.UndeadType)
	s.HPRegen = newNpcRegen(tmpl.HPR, tmpl.HPRInterval)
	s.MPRegen = newNpcRegen(tmpl.MPR, tmpl.MPRInterval)
}

// TickRegen 讓活著的召喚獸自動回血回魔，回傳血量有沒有改變。
func (s *SummonInfo) TickRegen() bool {
	if s.Dead || s.HP <= 0 {
		return false
	}
	before := s.HP
	s.HP = s.HPRegen.tick(s.HP, s.MaxHP)
	s.MP = s.MPRegen.tick(s.MP, s.MaxMP)
	return s.HP != before
}

// SummonDied 讓死掉的召喚獸不再占住格子，屍體仍留在世界裡。
func (s *State) SummonDied(sum *SummonInfo) {
	s.entity.Vacate(sum.MapID, sum.X, sum.Y, sum.ID)
}
