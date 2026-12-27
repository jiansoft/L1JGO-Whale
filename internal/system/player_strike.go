package system

import (
	"math"
	"time"

	"github.com/l1jgo/server/internal/combat"
	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/world"
)

const (
	doubleBreakChance   = 33 // 雙重破壞讓武器傷害加倍的機率（%）
	burningChance       = 33 // 燃燒鬥志、屬性之火讓傷害變 1.5 倍的機率（%）
	weaknessBonus       = 3  // 鎖鏈劍的弱點曝光每一階多 3 點傷害
	kiringkuOfIllusion  = 270
	kiringkuDiceSides   = 5
	illusionAvatarBonus = 10
	illusionAvatarHurt  = 5 // 幻覺：化身讓自己多受的傷害（%）

	skillHolyWeapon     int32 = 8
	skillIllusionAvatar int32 = 219
)

func isKiringku(weaponType string) bool {
	return weaponType == "kiringku" || weaponType == "tohandkiringku"
}

// isTrialSword 回報是不是試煉之劍 B、C、D：任務道具，拿來攻擊一定打不中（l1j-tw L1Attack.calcHit）。
func isTrialSword(itemID int32) bool { return itemID >= 247 && itemID <= 249 }

// loadHitPenalty 是負重減少的命中（l1j-tw L1Attack.calcPcNpcHit）。
func loadHitPenalty(player *world.PlayerInfo) int {
	if player.Inv == nil {
		return 0
	}
	switch load := player.Inv.Weight242(world.PlayerMaxWeight(player)); {
	case load > 200, load <= 80:
		return 0
	case load <= 121:
		return 1
	case load <= 160:
		return 3
	}
	return 5
}

// newPlayerStrike 是玩家用手上武器打一下的數值，還沒填目標；同時回傳武器種類，空手是空字串。
// 玩家的命中與傷害欄位已經含有武器與強化，這裡再扣掉耐久損傷，並把武器本身的傷害分出來給雙擊加倍。
func newPlayerStrike(player *world.PlayerInfo, items *data.ItemTable, large bool) (s combat.PlayerStrike, weaponType string) {
	s = combat.PlayerStrike{
		Class: int(player.ClassType), Level: int(player.Level), STR: int(player.Str), DEX: int(player.Dex),
		Hit: int(player.HitMod) + player.InitBonus.Hit - loadHitPenalty(player), DmgMod: int(player.DmgMod) + player.InitBonus.Dmg,
	}
	wpn := player.Equip.Weapon()
	if wpn == nil || items == nil {
		s.Fist = true
		return s, ""
	}
	info := items.Get(wpn.ItemID)
	if info == nil || isRangedWeaponType(info.Type) { // 拿弓揮打和空手一樣
		s.Fist = true
		return s, ""
	}

	s.WeaponDice = info.DmgSmall
	if large && info.DmgLarge > 0 {
		s.WeaponDice = info.DmgLarge
	}
	enchant, worn := int(wpn.EnchantLvl), int(wpn.EnchantLvl)-int(wpn.Durability)
	bonus := itemDmgMod(info, wpn)
	s.Hit += worn/2 - enchant/2
	s.DmgMod -= bonus + enchant
	s.WeaponBonus = bonus + worn
	s.MaxDice = player.HasBuff(skillSoulOfFlame)
	s.Sure = isKiringku(info.Type)

	claw := info.Type == "claw" && player.ClassType == 4 // 鋼爪只對黑妖有效，雙刀不限職業
	switch {
	case claw:
		s.MaxHitChance = info.DoubleDmgChance
	case info.Type == "edoryu":
		s.DoubleHitChance = info.DoubleDmgChance
	}
	if (claw || info.Type == "edoryu") && player.HasBuff(105) {
		s.DoubleBreakChance = doubleBreakChance
	}
	return s, info.Type
}

// newPlayerShot 是玩家射一箭的數值，ammo 是箭矢傷害骰的面數。
func newPlayerShot(player *world.PlayerInfo, ammo int) combat.PlayerStrike {
	return combat.PlayerStrike{
		Class: int(player.ClassType), Level: int(player.Level), STR: int(player.Str), DEX: int(player.Dex), Ranged: true,
		Hit: int(player.BowHitMod) + player.InitBonus.BowHit - loadHitPenalty(player), DmgMod: int(player.BowDmgMod) + player.InitBonus.BowDmg, AmmoDice: ammo,
	}
}

func aimAtPlayer(s *combat.PlayerStrike, target *world.PlayerInfo) {
	s.TargetIsPlayer, s.TargetAC, s.TargetDodge = true, target.ArmorClass(), int(target.Dodge)
}

// meleeOnNpc 是玩家近戰怪物的數值，含武器對這隻怪物的額外傷害。
func meleeOnNpc(player *world.PlayerInfo, npc *world.NpcInfo, items *data.ItemTable) (combat.PlayerStrike, string) {
	s, weaponType := newPlayerStrike(player, items, npc.Size == "large")
	s.TargetAC = npc.CurrentAC() // 恐懼無助降低的迴避已經換算在怪物的防禦裡
	if weaponType != "" {
		wpn := player.Equip.Weapon()
		s.WeaponBonus += slayerWeaponBonus(items.Get(wpn.ItemID), npc)
		s.AttrBonus = attrWeaponBonusToNpc(wpn, npc)
		if player.HasBuff(skillHolyWeapon) && (npc.UndeadType == data.UndeadNormal || npc.UndeadType == data.UndeadBoss) {
			s.WeaponBonus++
		}
	}
	return s, weaponType
}

// meleeOnPlayer 是玩家近戰玩家的數值。
func meleeOnPlayer(player, target *world.PlayerInfo, items *data.ItemTable) (combat.PlayerStrike, string) {
	s, weaponType := newPlayerStrike(player, items, false)
	aimAtPlayer(&s, target)
	if weaponType != "" {
		s.AttrBonus = attrWeaponBonusToPlayer(player, target)
	}
	return s, weaponType
}

// shotAtNpc 是玩家用弓箭射怪物的數值，arrow 為 nil 代表沙哈之弓的魔法箭。
func shotAtNpc(deps *handler.Deps, player *world.PlayerInfo, npc *world.NpcInfo, arrow *world.InvItem) combat.PlayerStrike {
	var weaponID int32
	if wpn := player.Equip.Weapon(); wpn != nil {
		weaponID = wpn.ItemID
	}
	s := newPlayerShot(player, arrowDamageLikeJava(deps, arrow, weaponID, npc))
	s.DmgMod += rangedWeaponBonusToNpc(player, arrow, npc, deps.Items)
	s.TargetAC = npc.CurrentAC() // 恐懼無助降低的迴避已經換算在怪物的防禦裡
	return s
}

// shotAtPlayer 是玩家用弓箭射玩家的數值；鐵手甲的飛刀不看遠距離迴避。
func shotAtPlayer(deps *handler.Deps, player, target *world.PlayerInfo, arrow *world.InvItem) combat.PlayerStrike {
	var weaponID int32
	gauntlet := false
	if wpn := player.Equip.Weapon(); wpn != nil {
		weaponID = wpn.ItemID
		if info := deps.Items.Get(weaponID); info != nil {
			gauntlet = info.Type == "gauntlet"
		}
	}
	s := newPlayerShot(player, arrowDamageLikeJava(deps, arrow, weaponID, nil))
	s.AttrBonus = attrWeaponBonusToPlayer(player, target)
	aimAtPlayer(&s, target)
	if !gauntlet {
		s.TargetER = playerER(target)
	}
	return s
}

// swing 讓玩家近戰一下，算進奇古獸與近戰魔法的加成，還沒扣目標的減傷。
func swing(player *world.PlayerInfo, s combat.PlayerStrike, weaponType string, targetID int32, targetMR int, nearby []*world.PlayerInfo) (damage int32, effect byte) {
	if wpn := player.Equip.Weapon(); wpn != nil && isTrialSword(wpn.ItemID) {
		return 0, 0
	}
	result := s.Attack()
	if isKiringku(weaponType) { // 傷害全部由智力決定，力量與其他近戰加成都不算
		return kiringkuDamage(player, targetMR, nearby), 0
	}
	if !result.IsHit {
		return 0, 0
	}
	return meleeBuffDamage(player, int32(result.Damage), weaponType, targetID), result.Effect
}

// meleeBuffDamage 套用燃燒鬥志、屬性之火與鎖鏈劍的弱點曝光（l1j-tw L1Attack.calcBuffDamage）。
// 火屬性武器魔法與狂暴術加的傷害不會跟著變 1.5 倍。
func meleeBuffDamage(player *world.PlayerInfo, damage int32, weaponType string, targetID int32) int32 {
	if damage <= 0 || weaponType == "" {
		return damage
	}
	if (player.HasBuff(102) || player.HasBuff(skillElementalFire)) && world.RandInt(100) < burningChance {
		var flat int32
		switch {
		case player.HasBuff(148):
			flat = 4
		case player.HasBuff(155):
			flat = 5
		case player.HasBuff(163):
			flat = 6
		}
		if player.HasBuff(55) {
			flat += 5
		}
		damage = max(damage, (damage-flat)*3/2+flat)
	}
	if weaponType == chainSwordType && player.WeaknessTargetID == targetID {
		damage += int32(player.WeaknessLevel) * weaknessBonus
	}
	return damage
}

// kiringkuDamage 是奇古獸的傷害，看智力與魔攻、受目標抗魔影響（l1j-tw L1WeaponSkill.getKiringkuDamage）。
func kiringkuDamage(player *world.PlayerInfo, targetMR int, nearby []*world.PlayerInfo) int32 {
	wpn := player.Equip.Weapon()
	base, gfx := 14, int32(7049)
	if wpn.ItemID == kiringkuOfIllusion {
		base, gfx = 16, 6983
	}
	base += world.RandInt(kiringkuDiceSides) + world.RandInt(kiringkuDiceSides) + 2
	power := max(1, int(player.Intel)+int(player.SP)-12)
	damage := math.Floor(float64(base)*(1+float64(power)*3/32)) + float64(int(wpn.EnchantLvl)+flatMagicDamage(player))
	handler.BroadcastToPlayers(nearby, handler.BuildSkillEffect(player.CharID, gfx))
	return max(0, int32(weaponMagicReduction(player, targetMR, 0, damage)))
}

// playerER 是玩家的遠距離迴避率（%），只對弓箭與遠程怪物有效（l1j-tw L1PcInstance.getEr）。
func playerER(player *world.PlayerInfo) int {
	if player == nil || player.HasBuff(skillStrikerGale) { // 精準射擊：ER 為 0
		return 0
	}
	divisors := [...]int{8, 4, 8, 10, 6, 7, 9}
	er := (int(player.Dex)-8)/2 + player.InitBonus.ER
	if c := int(player.ClassType); c >= 0 && c < len(divisors) {
		er += int(player.Level) / divisors[c]
	}
	for skillID, bonus := range erBuffs {
		if player.HasBuff(skillID) {
			er += bonus
		}
	}
	return max(0, er)
}

// erBuffs 是提高遠距離迴避率的狀態：堅固防護、閃避提升、水之防護（最後一項照客戶端說明的 5 點）。
var erBuffs = map[int32]int{90: 15, 111: 12, 160: 5}

// guardPlayer 扣掉玩家的減傷：先扣固定的點數，聖結界再把剩下的減半；幻覺：化身會多受一點傷。
func guardPlayer(target *world.PlayerInfo, damage int32) int32 {
	damage = applyImmuneToHarmDamage(target, applyReductionArmorDamage(target, damage))
	if target.HasBuff(skillIllusionAvatar) {
		damage += damage * illusionAvatarHurt / 100
	}
	return damage
}

// magicFadeWindow 是連續中魔法會互相影響的時間。
const magicFadeWindow = 2 * time.Second

// fadeMagic 讓玩家 2 秒內連續中的魔法傷害遞減：間隔越短減越多，最多減三分之二
// （Java: L1PcInstance.receiveDamage）。
func fadeMagic(target *world.PlayerInfo, damage int32) int32 {
	if damage <= 0 {
		return damage
	}
	now := time.Now()
	left := magicFadeWindow - now.Sub(target.MagicHitAt)
	target.MagicHitAt = now
	if left <= 0 {
		return damage
	}
	return int32(float64(damage) * (1 - float64(left)/float64(magicFadeWindow)*2/3))
}

// landsOn 擲骰決定怪物、寵物或召喚獸的物理攻擊有沒有打中玩家（l1j-tw L1Attack.calcNpcPcHit）。
func (a npcStrike) landsOn(body *world.NpcInfo, target *world.PlayerInfo) bool {
	return !playerDamageBlockedBySkm0LikeJava(target) && a.hits(target.ArmorClass(), int(target.Dodge)) &&
		(!shotFromAfar(body, target) || world.RandInt(100) >= playerER(target))
}

// shotFromAfar 回報 body 是不是在遠處射 target。
func shotFromAfar(body *world.NpcInfo, target *world.PlayerInfo) bool {
	return body.Ranged >= rangedCompanionReach && chebyshev32(body.X, body.Y, target.X, target.Y) >= 2
}

// meleePlayer 是怪物、寵物或召喚獸打玩家一下的傷害，countered 代表被反擊屏障擋下。
func (a npcStrike) meleePlayer(body *world.NpcInfo, target *world.PlayerInfo) (damage int32, countered bool) {
	switch {
	case !a.landsOn(body, target):
		return 0, false
	case !shotFromAfar(body, target) && counterBarrierBlocks(target, int(body.Level)):
		return 0, true
	}
	return a.damagePlayer(body, target, 0), false
}

// strikePlayer 是不會被反擊的物理攻擊（遠程與技能）打玩家一下的傷害，0 代表沒打中或被完全擋下。
func (a npcStrike) strikePlayer(body *world.NpcInfo, target *world.PlayerInfo, leverage int) int32 {
	if !a.landsOn(body, target) {
		return 0
	}
	return a.damagePlayer(body, target, leverage)
}

// damagePlayer 是打中玩家的傷害（l1j-tw L1Attack.calcNpcPcDamage）。寵物與召喚獸最後的八分之一由呼叫端處理。
func (a npcStrike) damagePlayer(body *world.NpcInfo, target *world.PlayerInfo, leverage int) int32 {
	a.dice, a.bonus = int(body.Level), body.CurrentDmgBonus()
	if body.Level < lowLevelStrikeBelow {
		a.bonus += lowLevelStrikeBonus
	}
	damage := a.damage(leverage) - int32(combat.ACDefense(int(target.ClassType), target.ArmorClass()))
	return max(0, guardPlayer(target, applyNpcWeaponBreakDamage(body, damage)))
}
