package system

import (
	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/world"
)

// 武器追擊：底比斯、庫庫爾坎、艾爾摩與隱藏的魔族武器命中時有機率連續追擊三次（Java: L1Chaser）。
const (
	chaserChance   = 4 // 百分比
	chaserHits     = 3
	chaserInterval = 5 // ticks，每秒一次
)

type chaserWeapon struct {
	attr int
	gfx  int32
}

var chaserWeapons = map[int32]chaserWeapon{
	265: {attrEarth, 7025}, // 底比斯歐西里斯雙刀
	266: {attrEarth, 7025}, // 底比斯歐西里斯雙手劍
	267: {attrEarth, 7025}, // 底比斯歐西里斯弓
	268: {attrEarth, 7025}, // 底比斯歐西里斯魔杖
	276: {attrWater, 7224}, // 提卡爾庫庫爾坎之矛
	277: {attrWater, 7224}, // 提卡爾庫庫爾坎鐵手甲
	// Java 會觸發艾爾摩武器的追擊，卻漏了傷害判斷而永遠是 0；這裡補上。
	280: {attrEarth, 7025}, // 艾爾摩鎖鏈劍
	281: {attrEarth, 7025}, // 艾爾摩魔杖
	304: {attrWater, 8150}, // 隱藏的魔族之劍
	305: {attrWater, 8152}, // 隱藏的魔族弓箭
	306: {attrWater, 8152}, // 隱藏的魔族魔杖
	307: {attrWater, 8150}, // 隱藏的魔族鋼爪
	308: {attrWater, 8150}, // 隱藏的魔族鎖鏈劍
	309: {attrWater, 8152}, // 隱藏的魔族奇古獸
}

// equippedChaser 回傳手上武器的追擊效果。
func equippedChaser(player *world.PlayerInfo) (chaserWeapon, bool) {
	wpn := player.Equip.Weapon()
	if wpn == nil {
		return chaserWeapon{}, false
	}
	c, ok := chaserWeapons[wpn.ItemID]
	return c, ok
}

// rollChaser 在物理攻擊命中後判定是否觸發追擊。
func rollChaser(player *world.PlayerInfo, targetID int32) {
	if _, ok := equippedChaser(player); ok && world.RandInt(100) < chaserChance {
		player.Chasers = append(player.Chasers, world.Chaser{TargetID: targetID, HitsLeft: chaserHits})
	}
}

// tickChasers 每 tick 推進玩家觸發的追擊。
func tickChasers(player *world.PlayerInfo, deps *handler.Deps) {
	left := player.Chasers[:0]
	for _, c := range player.Chasers {
		if c.Wait > 0 {
			c.Wait--
			left = append(left, c)
			continue
		}
		if !chaserHit(player, c.TargetID, deps) {
			continue
		}
		if c.HitsLeft--; c.HitsLeft > 0 {
			c.Wait = chaserInterval - 1
			left = append(left, c)
		}
	}
	player.Chasers = left
}

// chaserHit 追擊一次；目標已死亡或離開時回傳 false。途中換成其他武器的那一次沒有效果。
func chaserHit(player *world.PlayerInfo, targetID int32, deps *handler.Deps) bool {
	npc := deps.World.GetNpc(targetID)
	target := deps.World.GetByCharID(targetID)
	if npc != nil && npc.Dead || target != nil && target.Dead || npc == nil && target == nil {
		return false
	}
	chaser, ok := equippedChaser(player)
	if !ok {
		return true
	}
	if npc != nil {
		dmg := calcWeaponSkillDmgReduction(player, npc, chaserDamage(player), chaser.attr)
		nearby := deps.World.GetNearbyPlayersInShow(npc.X, npc.Y, npc.MapID, 0, npc.ShowID)
		handler.BroadcastToPlayers(nearby, buildEffectLocation(npc.X, npc.Y, chaser.gfx))
		handler.BroadcastToPlayers(nearby, handler.BuildActionGfx(npc.ID, 2))
		if hurt := min(playerDamageToNpc(player, npc, int32(dmg)), npc.HP-1); hurt > 0 {
			npc.HP -= hurt
			AddPlayerHateLikeJava(deps.World, npc, player, hurt)
			handler.BroadcastToPlayers(nearby, handler.BuildHpMeter(npc.ID, int16(npc.HP*100/max(npc.MaxHP, 1))))
		}
		return true
	}

	resist := target.EarthRes
	if chaser.attr == attrWater {
		resist = target.WaterRes
	}
	dmg := applyImmuneToHarmDamage(target, int32(weaponMagicReduction(player, int(handler.TotalMR(target)), int(resist), chaserDamage(player))))
	if playerDamageBlockedBySkm0LikeJava(target) {
		dmg = 0
	}
	nearby := deps.World.GetNearbyPlayersInShow(target.X, target.Y, target.MapID, 0, target.ShowID)
	handler.BroadcastToPlayers(nearby, buildEffectLocation(target.X, target.Y, chaser.gfx))
	handler.BroadcastToPlayers(nearby, handler.BuildActionGfx(target.CharID, 2))
	if hurt := min(dmg, target.HP-1); hurt > 0 {
		hurtPlayerBy(deps, target, hurt, hitter{player: player})
		target.HP = max(1, target.HP) // 拿著狂戰士斧的人多受的傷也不會致命
		handler.SendHpUpdate(target.Session, target)
	}
	return true
}

// chaserDamage 依智力與魔攻計算減免前的追擊傷害（Java: L1Chaser.getDamage）。
func chaserDamage(player *world.PlayerInfo) float64 {
	intel := float64(player.Intel)
	spByItem := float64(int(player.SP) - calcPlayerTrueSPLikeJava(player))
	a := max(1, 1+3.0/32*(intel+spByItem-12))
	b := 12 * 0.065
	switch {
	case intel > 18:
		b = (intel + 2) / intel
	case intel > 12:
		b = intel * 0.065
	}
	return float64(world.RandInt(6)+8) * a * b / 10.5 * max(intel, 12) * 2
}
