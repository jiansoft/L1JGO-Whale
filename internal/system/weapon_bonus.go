package system

import (
	"github.com/l1jgo/server/internal/combat"
	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/scripting"
	"github.com/l1jgo/server/internal/world"
)

// slayerWeaponBonus 是銀製、祝福等武器對不死系與惡魔的額外傷害（Java: calcMaterialBlessDmg）。
// info 是實際打到目標的東西：近戰為武器，射箭為箭矢。
func slayerWeaponBonus(info *data.ItemInfo, npc *world.NpcInfo) int {
	if info == nil || npc.UndeadType == data.UndeadNone {
		return 0
	}
	const silver, mithril, oriharukon = 14, 17, 22
	material := data.MaterialToID(info.Material)
	blessed := info.Bless == 0
	bonus := 0
	switch npc.UndeadType {
	case data.UndeadNormal, data.UndeadBoss, data.UndeadSilverOnly:
		if material == silver || material == mithril || material == oriharukon {
			bonus += world.RandInt(20) + 1
		}
		blessed = blessed && npc.UndeadType != data.UndeadSilverOnly
	case data.UndeadDemon:
		if material == mithril || material == oriharukon {
			bonus += world.RandInt(3) + 1
		}
	default:
		return 0
	}
	if blessed {
		bonus += world.RandInt(4) + 1
	}
	return bonus
}

// weakAttrResist 是怪物害怕的屬性換算成的抗性（Java 固定為 -50）。
const weakAttrResist = -50

// attrWeaponBonusToNpc 是武器屬性強化對怪物的額外傷害，打到害怕的屬性時更痛（Java: calcAttrEnchantDmg）。
func attrWeaponBonusToNpc(wpn *world.InvItem, npc *world.NpcInfo) int {
	resist := 0
	if npc.WeakAttr&int16(wpn.AttrEnchantKind) != 0 {
		resist = weakAttrResist
	}
	return combat.AttrEnchantDamage(int(wpn.AttrEnchantLevel), resist)
}

// attrWeaponBonusToPlayer 是武器屬性強化對玩家的額外傷害，會被該屬性的防禦抵銷。
func attrWeaponBonusToPlayer(attacker, target *world.PlayerInfo) int {
	wpn := attacker.Equip.Weapon()
	if wpn == nil {
		return 0
	}
	var resist int16
	switch wpn.AttrEnchantKind {
	case 1:
		resist = target.EarthRes
	case 2:
		resist = target.FireRes
	case 4:
		resist = target.WaterRes
	case 8:
		resist = target.WindRes
	}
	return combat.AttrEnchantDamage(int(wpn.AttrEnchantLevel), int(resist))
}

// applyWeaponBonusToNpc 把武器對這隻怪物的額外傷害加進近戰計算。
// 雙刀雙擊會連材質與祝福的部分一起加倍，屬性強化則不會（同 Java）。
func applyWeaponBonusToNpc(ctx *scripting.CombatContext, player *world.PlayerInfo, npc *world.NpcInfo, items *data.ItemTable) {
	wpn := player.Equip.Weapon()
	if wpn == nil {
		return
	}
	slayer := slayerWeaponBonus(items.Get(wpn.ItemID), npc)
	ctx.WeaponDmgMod += slayer
	ctx.AttackerDmgMod += slayer + attrWeaponBonusToNpc(wpn, npc)
}

// rangedWeaponBonusToNpc 是射箭的額外傷害：材質與祝福看箭矢，屬性強化看弓。沒有箭矢時（沙哈之弓）都看弓。
func rangedWeaponBonusToNpc(player *world.PlayerInfo, arrow *world.InvItem, npc *world.NpcInfo, items *data.ItemTable) int {
	wpn := player.Equip.Weapon()
	if wpn == nil {
		return 0
	}
	hitter := wpn
	if arrow != nil {
		hitter = arrow
	}
	return slayerWeaponBonus(items.Get(hitter.ItemID), npc) + attrWeaponBonusToNpc(wpn, npc)
}

// reduceNpcPhysicalDamage 扣掉怪物的物理傷害減免，最低為 0；魔法傷害不受影響（Java: calcNpcDamageReduction）。
func reduceNpcPhysicalDamage(npc *world.NpcInfo, damage int32) int32 {
	return max(0, damage-npc.DamageReduction)
}

// npcAttackContext 是怪物普攻玩家的計算資料。
func npcAttackContext(npc *world.NpcInfo, target *world.PlayerInfo) scripting.CombatContext {
	return scripting.CombatContext{
		AttackerLevel:  int(npc.Level),
		AttackerSTR:    npc.CurrentSTR(),
		AttackerDEX:    npc.CurrentDEX(),
		AttackerWeapon: int(npc.AtkDmg),
		AttackerHitMod: npc.CurrentHitBonus(),
		AttackerDmgMod: npc.CurrentDmgBonus(),
		TargetAC:       int(target.AC),
		TargetLevel:    int(target.Level),
	}
}

// npcNightDamage 讓不死系在夜晚的物理傷害提高一成（Java: isUndeadDamage）。
func npcNightDamage(npc *world.NpcInfo, damage int32, night bool) int32 {
	if night && damage > 0 && npc.StrongerAtNight() {
		return damage * 11 / 10
	}
	return damage
}
