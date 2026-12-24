package system

import (
	"slices"

	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/world"
)

// 隱身術與暗隱術（Java: INVISIBILITY、BLIND_HIDING）。隱身斗篷的效果與隱身術相同。
const (
	skillInvisibility int32 = 60
	skillBlindHiding  int32 = 97
)

// invisCloaks 是穿上就會隱身的斗篷（Java: L1EquipmentSlot.setArmor）。
var invisCloaks = []int32{20062, 20077, 120077}

// applyInvisCloak 處理隱身斗篷的隱身與現身。穿上等於中了沒有時限的隱身術：隱身中不能攻擊，
// 受傷、被照出來或點一下斗篷就現身，要重穿才會再隱身。
func (s *EquipSystem) applyInvisCloak(player *world.PlayerInfo, on bool) {
	if !on {
		if s.deps.Skill != nil {
			s.deps.Skill.CancelInvisibility(player)
		}
		return
	}
	wearInvisCloak(player)
	handler.SendInvisible(player.Session, player.CharID, true)
	handler.HideFromOthers(s.deps.World, player)
}

// restoreInvisCloak 讓穿著隱身斗篷登入的角色保持隱身；畫面由進入世界的流程處理。
func restoreInvisCloak(player *world.PlayerInfo) {
	if cloak := player.Equip.Get(world.SlotCloak); cloak != nil && slices.Contains(invisCloaks, cloak.ItemID) {
		wearInvisCloak(player)
	}
}

func wearInvisCloak(player *world.PlayerInfo) {
	player.RemoveBuff(skillBlindHiding)                                               // 不然它到期時會通知客戶端已經現身
	player.AddBuff(&world.ActiveBuff{SkillID: skillInvisibility, SetInvisible: true}) // 沒有時限
	player.Invisible = true
}

// 狂戰士斧與牛人斧頭：拿著的人受到的傷害多一半。
const (
	itemBerserkerAxe int32 = 145
	itemMinotaurAxe  int32 = 149
)

// axeWound 是玩家實際承受的傷害。
func axeWound(p *world.PlayerInfo, damage int32) int32 {
	if wpn := p.Equip.Weapon(); wpn != nil && (wpn.ItemID == itemBerserkerAxe || wpn.ItemID == itemMinotaurAxe) {
		return damage * 3 / 2
	}
	return damage
}

// hurtPlayer 扣玩家的血並解除隱身（Java: L1PcInstance.receiveDamage）；血量歸零後的死亡由呼叫端處理。
func hurtPlayer(deps *handler.Deps, p *world.PlayerInfo, damage int32) {
	if damage <= 0 {
		return
	}
	p.HP = max(0, p.HP-axeWound(p, damage))
	p.Dirty = true
	if deps != nil && deps.Skill != nil {
		deps.Skill.CancelInvisibility(p)
	}
}
