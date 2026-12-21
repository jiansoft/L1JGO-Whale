package system

import (
	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/net"
	"github.com/l1jgo/server/internal/net/packet"
	"github.com/l1jgo/server/internal/world"
)

// ---------- 領域專用封包 ----------

func sendHpUpdate(sess *net.Session, player *world.PlayerInfo) {
	w := packet.NewWriterWithOpcode(packet.S_OPCODE_HIT_POINT)
	w.WriteD(player.HP)
	w.WriteD(player.MaxHP)
	sess.Send(w.Bytes())
}

func sendMpUpdate(sess *net.Session, player *world.PlayerInfo) {
	w := packet.NewWriterWithOpcode(packet.S_OPCODE_MANA_POINT)
	w.WriteD(player.MP)
	w.WriteD(player.MaxMP)
	sess.Send(w.Bytes())
}

func sendEffectOnPlayer(sess *net.Session, charID int32, gfxID int32) {
	w := packet.NewWriterWithOpcode(packet.S_OPCODE_EFFECT)
	w.WriteD(charID)
	w.WriteH(uint16(gfxID))
	sess.Send(w.Bytes())
}

// sendSpeedPacket sends S_SkillHaste (opcode 255) — 一段加速。
func sendSpeedPacket(sess *net.Session, charID int32, speedType byte, duration uint16) {
	w := packet.NewWriterWithOpcode(packet.S_OPCODE_SPEED)
	w.WriteD(charID)
	w.WriteC(speedType)
	w.WriteH(duration)
	sess.Send(w.Bytes())
}

// sendBravePacket sends S_SkillBrave (opcode 67) — 二段加速。
func sendBravePacket(sess *net.Session, charID int32, braveType byte, duration uint16) {
	w := packet.NewWriterWithOpcode(packet.S_OPCODE_SKILLBRAVE)
	w.WriteD(charID)
	w.WriteC(braveType)
	w.WriteH(duration)
	w.WriteH(0) // padding — Java S_SkillBrave 固定尾碼
	sess.Send(w.Bytes())
}

// sendEvaBreathIcon 發送水中呼吸圖示（原版專用封包，opcode 126）。
func sendEvaBreathIcon(sess *net.Session, charID int32, timeSec uint16) {
	handler.SendEvaBreathIcon(sess, charID, timeSec)
}

// sendLiquorPacket sends S_DRUNKEN (opcode 103) — 角色大小變化。
func sendLiquorPacket(sess *net.Session, liquorType byte) {
	w := packet.NewWriterWithOpcode(packet.S_OPCODE_DRUNKEN)
	w.WriteC(liquorType)
	sess.Send(w.Bytes())
}
