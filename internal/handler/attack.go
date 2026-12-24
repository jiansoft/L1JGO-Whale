package handler

import (
	"time"

	"github.com/l1jgo/server/internal/net"
	"github.com/l1jgo/server/internal/net/packet"
	"github.com/l1jgo/server/internal/world"
)

// CalcHeading 計算兩點間的朝向（handler 內部及 system 使用）。
func CalcHeading(sx, sy, tx, ty int32) int16 {
	ddx := tx - sx
	ddy := ty - sy
	if ddx > 0 {
		ddx = 1
	} else if ddx < 0 {
		ddx = -1
	}
	if ddy > 0 {
		ddy = 1
	} else if ddy < 0 {
		ddy = -1
	}
	for i := int16(0); i < 8; i++ {
		if headingDX[i] == ddx && headingDY[i] == ddy {
			return i
		}
	}
	return 0
}

// FindArrow 找出射擊要用的彈藥：弓用箭、鐵手甲用飛刀，優先用玩家選擇的那一種。
func FindArrow(player *world.PlayerInfo, deps *Deps) *world.InvItem {
	kind := "arrow"
	if w := player.Equip.Weapon(); w != nil {
		if info := deps.Items.Get(w.ItemID); info != nil && info.Type == "gauntlet" {
			kind = "sting"
		}
	}
	var first *world.InvItem
	for _, item := range player.Inv.Items {
		info := deps.Items.Get(item.ItemID)
		if info == nil || info.ItemType != kind || item.Count <= 0 {
			continue
		}
		if item.ItemID == player.AmmoItemID {
			return item
		}
		if first == nil {
			first = item
		}
	}
	return first
}

// HandleAttack processes C_ATTACK (opcode 229).
// Thin handler: parse packet → queue to CombatSystem (Phase 2).
// Format: [D targetID][H x][H y]
func HandleAttack(sess *net.Session, r *packet.Reader, deps *Deps) {
	queueClientAttack(sess, r, deps, true)
}

// HandleFarAttack processes C_FAR_ATTACK (opcode 123) — bow/ranged attacks.
// Thin handler: parse packet → queue to CombatSystem (Phase 2).
// Format: [D targetID][H x][H y]
func HandleFarAttack(sess *net.Session, r *packet.Reader, deps *Deps) {
	queueClientAttack(sess, r, deps, false)
}

// queueClientAttack 解析 [D 目標][H x][H y] 並排入戰鬥系統。
// 目標座標要保留：Java C_Attack 在目標不存在或已死亡時，會朝封包座標播放空揮動作。
func queueClientAttack(sess *net.Session, r *packet.Reader, deps *Deps, melee bool) {
	// 截短的封包會讀成 target=0，不可當成一次攻擊。
	if r.Remaining() < 8 {
		return
	}
	player := deps.World.GetBySession(sess.ID)
	if player == nil || player.Dead || player.Paralyzed || player.Sleeped {
		return
	}
	// 隱身術、暗隱術生效時不能攻擊（Java C_Attack：isInvisble() 直接中止，不解除隱身）。
	if isSkillInvisible(player) {
		return
	}
	// 負重過重無法戰鬥（Java C_Attack：getWeight242() >= 197 回 110 後中止）。
	if isOverweightForCombat(player) {
		sendServerMessage(sess, msgTooHeavyToFight)
		return
	}

	targetID := r.ReadD()
	x := int32(r.ReadH())
	y := int32(r.ReadH())

	if deps.Combat == nil || !allowAttack(player, deps, time.Now()) {
		return
	}
	player.SlowRegen(world.RegenAttacking)
	deps.Combat.QueueAttack(AttackRequest{
		AttackerSessionID: sess.ID,
		TargetID:          targetID,
		IsMelee:           melee,
		TargetX:           x,
		TargetY:           y,
		FromClient:        true,
	})
}

// msgTooHeavyToFight 是「道具太重，無法戰鬥」。
const msgTooHeavyToFight uint16 = 110

// overweightCombatLimit 是 Java C_Attack 的負重條門檻（Weight242 >= 197 不能攻擊）。
const overweightCombatLimit byte = 197

// isOverweightForCombat 回報玩家負重是否過重而不能攻擊。
func isOverweightForCombat(p *world.PlayerInfo) bool {
	return p != nil && p.Inv != nil && p.Inv.Weight242(world.PlayerMaxWeight(p)) >= overweightCombatLimit
}

// IsOverweightForCombat 匯出 isOverweightForCombat，供戰鬥系統在處理排隊的攻擊時重新檢查。
func IsOverweightForCombat(p *world.PlayerInfo) bool {
	return isOverweightForCombat(p)
}

// skillInvisibility、skillBlindHiding 是隱身術與暗隱術（Java INVISIBILITY、BLIND_HIDING）。
const (
	skillInvisibility int32 = 60
	skillBlindHiding  int32 = 97
)

// isSkillInvisible 回報玩家是否處於技能隱身（Java L1Character.isInvisble）。GM 隱身不算。
func isSkillInvisible(p *world.PlayerInfo) bool {
	return p != nil && (p.HasBuff(skillInvisibility) || p.HasBuff(skillBlindHiding))
}

// IsSkillInvisible 匯出 isSkillInvisible，供 system 套件使用。
func IsSkillInvisible(p *world.PlayerInfo) bool {
	return isSkillInvisible(p)
}
