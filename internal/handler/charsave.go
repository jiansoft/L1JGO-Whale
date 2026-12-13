package handler

import (
	"github.com/l1jgo/server/internal/persist"
	"github.com/l1jgo/server/internal/world"
)

// CharacterSaveRow 建立存檔用的角色資料。
// 能力值與 HP/MP 上限扣掉裝備與 buff 加成，只存基礎值；
// 否則重新登入時 InitEquipStats / loadAndRestoreBuffs 會重複疊加。
func CharacterSaveRow(p *world.PlayerInfo) *persist.CharacterRow {
	eq := p.EquipBonuses
	var bStr, bDex, bCon, bWis, bIntel, bCha int16
	var bMaxHP, bMaxMP int32
	for _, b := range p.ActiveBuffs {
		bStr += b.DeltaStr
		bDex += b.DeltaDex
		bCon += b.DeltaCon
		bWis += b.DeltaWis
		bIntel += b.DeltaIntel
		bCha += b.DeltaCha
		bMaxHP += b.DeltaMaxHP
		bMaxMP += b.DeltaMaxMP
	}
	return &persist.CharacterRow{
		Name:        p.Name,
		Level:       p.Level,
		HighLevel:   max(p.HighLevel, p.Level),
		Exp:         int64(p.Exp),
		ExpRes:      p.ExpRes,
		HP:          p.HP,
		MP:          p.MP,
		MaxHP:       p.MaxHP - int32(eq.AddHP) - bMaxHP,
		MaxMP:       p.MaxMP - int32(eq.AddMP) - bMaxMP,
		X:           p.X,
		Y:           p.Y,
		MapID:       p.MapID,
		Heading:     p.Heading,
		Lawful:      p.Lawful,
		Str:         p.Str - int16(eq.AddStr) - bStr,
		Dex:         p.Dex - int16(eq.AddDex) - bDex,
		Con:         p.Con - int16(eq.AddCon) - bCon,
		Wis:         p.Wis - int16(eq.AddWis) - bWis,
		Cha:         p.Cha - int16(eq.AddCha) - bCha,
		Intel:       p.Intel - int16(eq.AddInt) - bIntel,
		BonusStats:  p.BonusStats,
		ElixirStats: p.ElixirStats,
		ClanID:      p.ClanID,
		ClanName:    p.ClanName,
		ClanRank:    p.ClanRank,
		Title:       p.Title,
		Karma:       p.Karma,
		PKCount:     p.PKCount,
		Food:        p.Food,
	}
}
