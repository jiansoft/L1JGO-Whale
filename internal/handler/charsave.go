package handler

import (
	"github.com/l1jgo/server/internal/persist"
	"github.com/l1jgo/server/internal/world"
)

// ExternalStatBonus 回傳裝備與 buff 目前加在能力值與 HP/MP 上限上的總和。
func ExternalStatBonus(p *world.PlayerInfo) world.StatBlock {
	eq := p.EquipBonuses
	bonus := world.StatBlock{
		Str: int16(eq.AddStr), Dex: int16(eq.AddDex), Con: int16(eq.AddCon),
		Wis: int16(eq.AddWis), Intel: int16(eq.AddInt), Cha: int16(eq.AddCha),
		MaxHP: int32(eq.AddHP), MaxMP: int32(eq.AddMP),
	}
	vip := p.VIPBonus
	bonus.Str += vip.Str
	bonus.Dex += vip.Dex
	bonus.Con += vip.Con
	bonus.Wis += vip.Wis
	bonus.Intel += vip.Intel
	bonus.Cha += vip.Cha
	bonus.MaxHP += vip.MaxHP
	bonus.MaxMP += vip.MaxMP
	for _, b := range p.ActiveBuffs {
		bonus.Str += b.DeltaStr
		bonus.Dex += b.DeltaDex
		bonus.Con += b.DeltaCon
		bonus.Wis += b.DeltaWis
		bonus.Intel += b.DeltaIntel
		bonus.Cha += b.DeltaCha
		bonus.MaxHP += b.DeltaMaxHP
		bonus.MaxMP += b.DeltaMaxMP
	}
	return bonus
}

// BaseStats 回傳扣掉裝備與 buff 加成後的基礎值。
func BaseStats(p *world.PlayerInfo) world.StatBlock {
	bonus := ExternalStatBonus(p)
	return world.StatBlock{
		Str: p.Str - bonus.Str, Dex: p.Dex - bonus.Dex, Con: p.Con - bonus.Con,
		Wis: p.Wis - bonus.Wis, Intel: p.Intel - bonus.Intel, Cha: p.Cha - bonus.Cha,
		MaxHP: p.MaxHP - bonus.MaxHP, MaxMP: p.MaxMP - bonus.MaxMP,
	}
}

// CharacterSaveRow 建立存檔用的角色資料。
// 能力值與 HP/MP 上限扣掉裝備與 buff 加成，只存基礎值；
// 否則重新登入時 InitEquipStats / loadAndRestoreBuffs 會重複疊加。
func CharacterSaveRow(p *world.PlayerInfo) *persist.CharacterRow {
	// 重置尚未完成就存檔（自動存檔、斷線）時，保留重置前的角色
	level, hp, mp, base := p.Level, p.HP, p.MP, BaseStats(p)
	if p.InCharReset {
		orig := p.ResetOriginal
		level, hp, mp, base = orig.Level, orig.HP, orig.MP, orig.StatBlock
	}
	return &persist.CharacterRow{
		Name:         p.Name,
		PartnerID:    p.PartnerID,
		Level:        level,
		HighLevel:    max(p.HighLevel, level),
		Exp:          int64(p.Exp),
		ExpRes:       p.ExpRes,
		ElfAttr:      p.ElfAttr,
		HP:           hp,
		MP:           mp,
		MaxHP:        base.MaxHP,
		MaxMP:        base.MaxMP,
		X:            p.X,
		Y:            p.Y,
		MapID:        p.MapID,
		Heading:      p.Heading,
		Lawful:       p.Lawful,
		Str:          base.Str,
		Dex:          base.Dex,
		Con:          base.Con,
		Wis:          base.Wis,
		Cha:          base.Cha,
		Intel:        base.Intel,
		BonusStats:   p.BonusStats,
		ElixirStats:  p.ElixirStats,
		InitialStats: p.Initial.Values(),
		ClanID:       p.ClanID,
		ClanName:     p.ClanName,
		ClanRank:     p.ClanRank,
		Title:        p.Title,
		Karma:        p.Karma,
		PKCount:      p.PKCount,
		LastPK:       p.LastPK,
		LastElfPK:    p.LastElfPK,
		HellTime:     p.HellTime,
		HomeTownID:   p.HomeTownID,
		Contribution: p.Contribution,
		TownPay:      p.TownPay,
		Food:         p.Food,
	}
}
