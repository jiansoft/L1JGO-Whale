package world

import "github.com/l1jgo/server/internal/data"

// NpcBehavior 是怪物的行為設定，全部來自模板。
type NpcBehavior struct {
	Karma         int32   // 陣營：負數是炎魔、正數是火焰之影，不會主動攻擊同陣營的玩家
	AttacksPoly   bool    // 主動攻擊變身中的玩家；只有 NpcInfo.Agro 的怪物不理會變身的玩家
	SeesInvisible bool    // 看得到隱身的玩家
	AttacksGfx    []int32 // 主動攻擊的職業（0～4）或外型編號，變身與否都算
	TransformID   int32   // 被打倒後變成這種怪物繼續戰鬥，0=直接死亡
	TransformGfx  int32   // 變身時的特效
	DigestTicks   int     // 撿走的道具經過這麼久就消化掉，0=一直留著
	PicksUpItems  bool
	Teleports     bool // 會瞬移到目標身邊
	Mimics        bool // 變形怪：鎖定玩家後變成對方的樣子
	Brave         bool // 二段加速
}

func newNpcBehavior(tmpl *data.NpcTemplate) NpcBehavior {
	return NpcBehavior{
		Karma:         tmpl.Karma,
		AttacksPoly:   tmpl.AgroPoly,
		SeesInvisible: tmpl.AgroInvis,
		AttacksGfx:    tmpl.AgroGfx,
		TransformID:   tmpl.TransformID,
		TransformGfx:  tmpl.TransformGfx,
		PicksUpItems:  tmpl.PickupItem,
		DigestTicks:   tmpl.DigestItem * 1000 / TickMillis,
		Teleports:     tmpl.Teleport,
		Mimics:        tmpl.Doppel,
		Brave:         tmpl.BraveSpeed,
	}
}

// HeldItem 是怪物從地上撿走的道具，打倒牠會掉回地上。
type HeldItem struct {
	Item   *GroundItem
	Digest int // 剩餘多少 tick 會消化掉，0=不會
}

// TickDigest 推進消化時間，回傳這個 tick 消化掉的道具。
func (n *NpcInfo) TickDigest() (gone []*GroundItem) {
	kept := n.Held[:0]
	for _, h := range n.Held {
		if h.Digest == 1 {
			gone = append(gone, h.Item)
			continue
		}
		if h.Digest > 0 {
			h.Digest--
		}
		kept = append(kept, h)
	}
	n.Held = kept
	return gone
}

// Pacify 讓怪物不主動攻擊任何人、不幫同族，被打倒也不會變身（門衛、放生的寵物與召喚獸）。
func (n *NpcInfo) Pacify() {
	n.Docile, n.Agro = true, false
	n.Family, n.AgroFamily = "", 0
	n.Behavior.TransformID = 0
}

// Mimic 讓變形怪換成玩家的名字與外型。NpcInfo.Name 不變，掉寶紀錄才看得出是哪種怪物。
func (n *NpcInfo) Mimic(name string, gfx int32, weapon byte, sprTable *data.SprTable) {
	n.Mimicking, n.NameID, n.GfxID, n.WeaponStatus = true, name, gfx, weapon
	if sprTable == nil {
		return
	}
	if v := sprTable.GetMoveSpeed(int(gfx), int(weapon)); v > 0 {
		n.MoveSpeed = int16(v)
	}
	if v := sprTable.GetAttackSpeed(int(gfx), int(weapon)+1); v > 0 {
		n.AtkSpeed = int16(v)
	}
}

// RestoreLook 把名字、外型與速度換回模板的樣子。
func (n *NpcInfo) RestoreLook(tmpl *data.NpcTemplate, sprTable *data.SprTable) {
	n.Mimicking, n.NameID, n.GfxID, n.WeaponStatus = false, tmpl.NameID, tmpl.GfxID, 0
	n.AtkSpeed, n.MoveSpeed = npcSpeeds(tmpl, sprTable)
}
