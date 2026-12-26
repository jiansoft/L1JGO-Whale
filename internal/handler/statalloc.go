package handler

import (
	"github.com/l1jgo/server/internal/net"
	"github.com/l1jgo/server/internal/net/packet"
	"github.com/l1jgo/server/internal/world"
)

const (
	statAllocAttrCode uint16 = 479 // Java C_Attr case 479 — stat allocation
	bonusStatMinLevel int16  = 51  // minimum level to earn bonus stat points
	maxTotalStats     int16  = 210 // 六屬性總和上限（enterworld.go 也使用）
)

// handleStatAlloc 處理 C_PLATE（opcode 10）的升級配點（51 級以上），
// 由 HandleBoardOrPlate 在 opcode 10 不是佈告欄請求時呼叫。
// Handler 只做解析 + 驗證 + 委派給 StatAllocSystem。
func handleStatAlloc(sess *net.Session, attrCode uint16, confirm byte, r *packet.Reader, deps *Deps) {
	if attrCode != statAllocAttrCode {
		return
	}
	if confirm != 1 {
		return
	}

	statName := r.ReadS()

	player := deps.World.GetBySession(sess.ID)
	if player == nil || player.Dead {
		return
	}
	if player.Level < bonusStatMinLevel {
		return
	}

	if deps.StatAlloc != nil {
		deps.StatAlloc.AllocStat(sess, player, statName)
	}
}

// sendAbilityScores sends S_ABILITY_SCORES (opcode 174) — AC + elemental resistances.
// Matches Java S_OwnCharAttrDef.
func sendAbilityScores(sess *net.Session, p *world.PlayerInfo) {
	w := packet.NewWriterWithOpcode(packet.S_OPCODE_ABILITY_SCORES)
	w.WriteC(byte(p.ArmorClass()))
	w.WriteH(uint16(p.FireRes))
	w.WriteH(uint16(p.WaterRes))
	w.WriteH(uint16(p.WindRes))
	w.WriteH(uint16(p.EarthRes))
	sess.Send(w.Bytes())
}

// SendAbilityScores 匯出 sendAbilityScores — 供 system 套件發送 AC + 屬性抗性。
func SendAbilityScores(sess *net.Session, p *world.PlayerInfo) {
	sendAbilityScores(sess, p)
}

// SendRaiseAttrDialog 匯出 sendRaiseAttrDialog — 供 system 套件觸發屬性對話框。
func SendRaiseAttrDialog(sess *net.Session, charID int32) {
	sendRaiseAttrDialog(sess, charID)
}

// CanAllocStat 回報角色是否還有可分配的能力點。
// 總和上限看基礎值（Java: getBaseStr 等），裝備與 buff 加成不佔額度。
func CanAllocStat(p *world.PlayerInfo) bool {
	if p.Level < bonusStatMinLevel || p.Level-50 <= p.BonusStats {
		return false
	}
	b := BaseStats(p)
	return b.Str+b.Dex+b.Con+b.Wis+b.Intel+b.Cha < maxTotalStats
}

// sendRaiseAttrDialog sends the "RaiseAttr" HTML dialog for bonus stat allocation.
// 格式對齊 S_NPCTalkReturn（Java）：3.80C 客戶端的 opcode 39 handler 一律讀取
// htmlID 之後的 writeH(flag) + writeH(count) 欄位。若缺少會讀到 padding 或
// 下一封包的 bytes，造成客戶端串流解析錯亂。
func sendRaiseAttrDialog(sess *net.Session, charID int32) {
	w := packet.NewWriterWithOpcode(packet.S_OPCODE_HYPERTEXT)
	w.WriteD(charID)
	w.WriteS("RaiseAttr")
	w.WriteH(0) // data flag: 0 = 無額外資料（對齊 S_NPCTalkReturn 格式）
	w.WriteH(0) // data count: 0
	sess.Send(w.Bytes())
}
