package handler

import (
	"github.com/l1jgo/server/internal/net"
	"github.com/l1jgo/server/internal/net/packet"
	"github.com/l1jgo/server/internal/world"
)

// ==================== Buff Icon Packets ====================

// sendIconShield sends S_SkillIconShield (opcode 216) — AC buff icon.
// Java: [C opcode=216][H time][C type][D 0]
// Types: 2=Shield, 3=ShadowArmor, 6=EarthSkin, 7=EarthBless, 10=IronSkin
// Send time=0 to cancel.
func sendIconShield(sess *net.Session, durationSec uint16, iconType byte) {
	w := packet.NewWriterWithOpcode(packet.S_OPCODE_SKILLICONSHIELD)
	w.WriteH(durationSec)
	w.WriteC(iconType)
	sess.Send(w.Bytes())
}

// sendIconStrup sends S_Strup (opcode 166) — STR buff icon.
// Java: [C opcode][H time][C currentStr][C weightPercent][C type]
// Types: 2=DressMighty, 3=DressMighty cancel, 5=PhysicalEnchantSTR
// Send time=0 to cancel.
func sendIconStrup(sess *net.Session, durationSec uint16, currentStr byte, iconType byte) {
	w := packet.NewWriterWithOpcode(packet.S_OPCODE_STRUP)
	w.WriteH(durationSec)
	w.WriteC(currentStr)
	w.WriteC(0) // weight percent（佔位）
	w.WriteC(iconType)
	sess.Send(w.Bytes())
}

// sendIconDexup sends S_Dexup (opcode 188) — DEX buff icon.
// Java: [C opcode][H time][C currentDex][C type]
// Types: 2=DressDexterity, 3=DressDexterity cancel, 5=PhysicalEnchantDEX
// Send time=0 to cancel.
func sendIconDexup(sess *net.Session, durationSec uint16, currentDex byte, iconType byte) {
	w := packet.NewWriterWithOpcode(packet.S_OPCODE_DEXUP)
	w.WriteH(durationSec)
	w.WriteC(currentDex)
	w.WriteC(iconType)
	sess.Send(w.Bytes())
}

// sendIconAura sends S_SkillIconAura (opcode 250, sub-opcode 0x16) — aura buff icon.
// Java: [C opcode=250][C 0x16][C iconId][H time]
// iconId uses the Java skill constant (= our skill_id - 1 for aura/elf skills).
// Send time=0 to cancel.
func sendIconAura(sess *net.Session, iconID byte, durationSec uint16) {
	w := packet.NewWriterWithOpcode(packet.S_OPCODE_EVENT)
	w.WriteC(0x16) // sub-opcode: aura icon
	w.WriteC(iconID)
	w.WriteH(durationSec)
	sess.Send(w.Bytes())
}

// sendIconGfx sends S_SkillIconGFX (opcode 250) — general buff icon.
// Java: [C opcode=250][C iconId][H time]
// iconId: 34=green potion, 40=Immune to Harm, etc.
// Send time=0 to cancel.
func sendIconGfx(sess *net.Session, iconID byte, durationSec uint16) {
	w := packet.NewWriterWithOpcode(packet.S_OPCODE_EVENT)
	w.WriteC(iconID)
	w.WriteH(durationSec)
	sess.Send(w.Bytes())
}

// sendWisdomPotionIcon sends S_PacketBoxWisdomPotion (opcode 250) — 慎重藥水 buff icon。
// Java: S_PacketBoxWisdomPotion: [C opcode=250][C 0x39][C 0x2c][H time]
// Send time=0 to cancel icon.
func sendWisdomPotionIcon(sess *net.Session, timeSec uint16) {
	w := packet.NewWriterWithOpcode(packet.S_OPCODE_EVENT)
	w.WriteC(0x39)
	w.WriteC(0x2c)
	w.WriteH(timeSec)
	sess.Send(w.Bytes())
}

// sendBluePotionIcon sends S_SkillIconGFX (opcode 250, icon 34) — blue potion buff icon.
// Java: S_SkillIconGFX(34, time): [C opcode=250][C 34][H time]
// Send time=0 to cancel icon.
func sendBluePotionIcon(sess *net.Session, timeSec uint16) {
	sendIconGfx(sess, 34, timeSec)
}

// SendFoodUpdate 發送食物欄更新。Exported for system package usage.
func SendFoodUpdate(sess *net.Session, food int16) {
	sendFoodUpdate(sess, food)
}

// SendWisdomPotionIcon 發送慎重藥水圖示。Exported for system package usage.
func SendWisdomPotionIcon(sess *net.Session, timeSec uint16) {
	sendWisdomPotionIcon(sess, timeSec)
}

// SendBluePotionIcon 發送藍色藥水圖示。Exported for system package usage.
func SendBluePotionIcon(sess *net.Session, timeSec uint16) {
	sendBluePotionIcon(sess, timeSec)
}

// SendEvaBreathIcon 發送水中呼吸（伊娃的祝福）圖示，timeSec=0 取消圖示。
// Java: S_SkillIconBlessOfEva — [C opcode=126][D objectId][H time]，是專用封包，不是 S_PacketBox。
func SendEvaBreathIcon(sess *net.Session, charID int32, timeSec uint16) {
	w := packet.NewWriterWithOpcode(packet.S_OPCODE_BLESSOFEVA)
	w.WriteD(charID)
	w.WriteH(timeSec)
	sess.Send(w.Bytes())
}

// sendWeightUpdate sends S_PacketBox(WEIGHT) (opcode 250, subcode 10) — lightweight weight bar update.
// Java: S_PacketBox.WEIGHT = 10; format: [C opcode=250][C 10][C weight242]
// Sent after every inventory add/remove/count change.
func sendWeightUpdate(sess *net.Session, p *world.PlayerInfo) {
	maxW := world.PlayerMaxWeight(p)
	w := packet.NewWriterWithOpcode(packet.S_OPCODE_EVENT)
	w.WriteC(10) // subcode: WEIGHT
	w.WriteC(p.Inv.Weight242(maxW))
	sess.Send(w.Bytes())
}

// sendFoodUpdate sends S_PacketBox(FOOD) (opcode 250, subcode 11) — lightweight food bar update.
// Java: S_PacketBox.FOOD = 11; format: [C opcode=250][C 11][C food]
func sendFoodUpdate(sess *net.Session, food int16) {
	w := packet.NewWriterWithOpcode(packet.S_OPCODE_EVENT)
	w.WriteC(11) // subcode: FOOD
	w.WriteC(byte(food))
	sess.Send(w.Bytes())
}

// sendInvisible sends S_Invis (opcode 171) — invisibility state.
// Java: [C opcode=171][D objectId][C type]
// type: 0=visible, 1=invisible
func sendInvisible(sess *net.Session, objectID int32, invisible bool) {
	w := packet.NewWriterWithOpcode(packet.S_OPCODE_INVISIBLE)
	w.WriteD(objectID)
	if invisible {
		w.WriteC(1)
	} else {
		w.WriteC(0)
	}
	sess.Send(w.Bytes())
}

// ==================== 狀態異常封包 ====================

// S_Paralysis 子類型常數（Java: S_Paralysis.java）
const (
	ParalysisApply     byte = 0x02 // 麻痺施加
	ParalysisRemove    byte = 0x03 // 麻痺解除
	ParalysisMobApply  byte = 0x04 // 怪物麻痺毒施加
	ParalysisMobRemove byte = 0x05 // 怪物麻痺毒解除
	TeleportLock       byte = 0x06 // 傳送鎖定
	TeleportUnlock     byte = 0x07 // 傳送解鎖（已用於 sendTeleportUnlock）
	SleepApply         byte = 0x0A // 睡眠施加
	SleepRemove        byte = 0x0B // 睡眠解除
	FreezeApply        byte = 0x0C // 凍結施加
	FreezeRemove       byte = 0x0D // 凍結解除
	StunApply          byte = 0x16 // 暈眩施加
	StunRemove         byte = 0x17 // 暈眩解除
	BindApply          byte = 0x18 // 束縛施加
	BindRemove         byte = 0x19 // 束縛解除
)

// sendParalysis 發送 S_Paralysis (opcode 202) 到目標玩家。
// Java 格式：[C opcode=202][C subtype]
// 用於暈眩/凍結/睡眠/麻痺/束縛的施加與解除。
func sendParalysis(sess *net.Session, subtype byte) {
	w := packet.NewWriterWithOpcode(packet.S_OPCODE_PARALYSIS)
	w.WriteC(subtype)
	sess.Send(w.Bytes())
}

// sendPoison 發送 S_Poison (opcode 165) — 中毒/凍結色調視覺效果。
// Java 格式：[C opcode=165][D objectId][C byte1][C byte2]
// poisonType: 0=治癒（清除色調）, 1=綠色（傷害毒）, 2=灰色（麻痺/凍結）
func sendPoison(viewer *net.Session, objectID int32, poisonType byte) {
	viewer.Send(BuildPoison(objectID, poisonType))
}

// BuildPoison 建構中毒色調封包位元組（不發送）。
// 用於廣播場景：序列化一次、發送多次。
func BuildPoison(objectID int32, poisonType byte) []byte {
	w := packet.NewWriterWithOpcode(packet.S_OPCODE_POISON)
	w.WriteD(objectID)
	switch poisonType {
	case 1:
		w.WriteC(0x01)
		w.WriteC(0x00)
	case 2:
		w.WriteC(0x00)
		w.WriteC(0x01)
	default:
		w.WriteC(0x00)
		w.WriteC(0x00)
	}
	return w.Bytes()
}

// SendPoison 匯出 sendPoison — 供 system 套件發送中毒色調封包。
func SendPoison(viewer *net.Session, objectID int32, poisonType byte) {
	sendPoison(viewer, objectID, poisonType)
}

// SendWeightUpdate 匯出 sendWeightUpdate — 供 system 套件發送負重更新。
func SendWeightUpdate(sess *net.Session, p *world.PlayerInfo) {
	sendWeightUpdate(sess, p)
}
