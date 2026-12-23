package system

import (
	"github.com/l1jgo/server/internal/handler"
	gonet "github.com/l1jgo/server/internal/net"
	"github.com/l1jgo/server/internal/net/packet"
	"github.com/l1jgo/server/internal/world"
)

// ---------- Packet helpers ----------
// These are local to the system package to avoid circular imports.

// npcArrowSeqNum is a sequential counter for NPC ranged attack packets.
var npcArrowSeqNum int32

// buildNpcMove 建構 NPC 移動封包位元組（不發送）。
// Java S_MoveNpcPacket: [C op][D id][H locX][H locY][C heading][C 0x80]
// 與玩家版不同：NPC 版尾部有 0x80 旗標。
func buildNpcMove(npcID int32, prevX, prevY int32, heading int16) []byte {
	w := packet.NewWriterWithOpcode(packet.S_OPCODE_MOVE_OBJECT)
	w.WriteD(npcID)
	w.WriteH(uint16(prevX))
	w.WriteH(uint16(prevY))
	w.WriteC(byte(heading))
	w.WriteC(0x80) // NPC 移動旗標（Java S_MoveNpcPacket 第 30 行）
	return w.Bytes()
}

// buildNpcAttack 建構 NPC 近戰攻擊封包位元組（不發送）。
func buildNpcAttack(attackerID, targetID, damage int32, heading int16) []byte {
	return handler.BuildAttackPacket(attackerID, targetID, damage, heading)
}

func buildNpcAttackWithAction(attackerID, targetID, damage int32, heading int16, actID int) []byte {
	actionID := byte(1)
	if actID > 1 && actID <= 255 {
		actionID = byte(actID)
	}
	return handler.BuildAttackPacketWithAction(attackerID, targetID, damage, heading, actionID)
}

// buildNpcRangedAttack 建構 NPC 遠程攻擊封包位元組（不發送）。
func buildNpcRangedAttack(attackerID, targetID, damage int32, heading int16, ax, ay, tx, ty int32) []byte {
	npcArrowSeqNum++
	w := packet.NewWriterWithOpcode(packet.S_OPCODE_ATTACK)
	w.WriteC(1)
	w.WriteD(attackerID)
	w.WriteD(targetID)
	w.WriteH(uint16(damage))
	w.WriteC(byte(heading))
	w.WriteD(npcArrowSeqNum)
	w.WriteH(66)
	w.WriteC(0)
	w.WriteH(uint16(ax))
	w.WriteH(uint16(ay))
	w.WriteH(uint16(tx))
	w.WriteH(uint16(ty))
	w.WriteC(0)
	w.WriteC(0)
	w.WriteC(0)
	return w.Bytes()
}

func sendNpcPack(sess *gonet.Session, npc *world.NpcInfo) {
	w := packet.NewWriterWithOpcode(packet.S_OPCODE_PUT_OBJECT)
	w.WriteH(uint16(npc.X))
	w.WriteH(uint16(npc.Y))
	w.WriteD(npc.ID)
	w.WriteH(uint16(npc.GfxID))
	w.WriteC(world.NpcActionStatus(npc))
	w.WriteC(byte(npc.Heading))
	w.WriteC(0)
	w.WriteC(npc.SpeedState())
	w.WriteD(npc.Exp)
	w.WriteH(0)
	w.WriteS(npc.NameID)
	w.WriteS("")
	w.WriteC(0x00)
	w.WriteD(0)
	w.WriteS("")
	w.WriteS("")
	w.WriteC(world.NpcFlyingByte(npc))
	w.WriteC(0xFF)
	w.WriteC(0x00)
	w.WriteC(byte(npc.Level))
	w.WriteC(0xFF)
	w.WriteC(0xFF)
	w.WriteC(0x00)
	sess.Send(w.Bytes())
	handler.SendNpcBrave(sess, npc)
}

// buildNpcUseAttackSkill 建構 NPC 技能攻擊封包位元組（不發送）。
func buildNpcUseAttackSkill(casterID, targetID int32, damage int16, heading int16, gfxID int32, useType byte, cx, cy, tx, ty int32) []byte {
	npcArrowSeqNum++
	w := packet.NewWriterWithOpcode(packet.S_OPCODE_ATTACK)
	w.WriteC(18)
	w.WriteD(casterID)
	w.WriteD(targetID)
	w.WriteH(uint16(damage))
	w.WriteC(byte(heading))
	w.WriteD(npcArrowSeqNum)
	w.WriteH(uint16(gfxID))
	w.WriteC(useType)
	w.WriteH(uint16(cx))
	w.WriteH(uint16(cy))
	w.WriteH(uint16(tx))
	w.WriteH(uint16(ty))
	w.WriteC(0)
	w.WriteC(0)
	w.WriteC(0)
	return w.Bytes()
}

func sendHPUpdate(sess *gonet.Session, hp, maxHP int32) {
	w := packet.NewWriterWithOpcode(packet.S_OPCODE_HIT_POINT)
	w.WriteD(hp)
	w.WriteD(maxHP)
	sess.Send(w.Bytes())
}
