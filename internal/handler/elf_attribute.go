package handler

import (
	"context"
	"slices"
	"time"

	"github.com/l1jgo/server/internal/net"
	"github.com/l1jgo/server/internal/net/packet"
	"github.com/l1jgo/server/internal/world"
	"go.uber.org/zap"
)

// 妖精屬性選擇（Java C_NPCAction "fire" / "water" / "air" / "earth" / "init"）。
// ElfAttr：0=無、1=地、2=火、4=水、8=風。

const (
	msgElfSubKey          byte   = 15  // S_PacketBox.MSG_ELF：忽然全身充滿了 %s 的靈力
	msgElfAttrRemoved     uint16 = 678 // 精靈力已去除
	elementalProtectionID int32  = 147
	elfSpellMinID         int32  = 129
	elfSpellMaxID         int32  = 176
)

// elfAttrActions NPC 動作 → 屬性值與 MSG_ELF 訊息編號。
var elfAttrActions = map[string][2]int16{
	"fire":  {2, 1},
	"water": {4, 2},
	"air":   {8, 3},
	"earth": {1, 4},
}

// handleElfAttrAction 處理妖精屬性的 NPC 動作。回傳 true 表示是這類動作（不論是否成功）。
func handleElfAttrAction(sess *net.Session, player *world.PlayerInfo, objID int32, action string, deps *Deps) bool {
	attr, choose := elfAttrActions[action]
	if !choose && action != "init" {
		return false
	}
	if player.ClassType != 2 { // 只有妖精
		return true
	}
	if choose {
		if player.ElfAttr != 0 {
			return true
		}
		player.ElfAttr = attr[0]
		saveElfAttr(player, deps)
		w := packet.NewWriterWithOpcode(packet.S_OPCODE_EVENT)
		w.WriteC(msgElfSubKey)
		w.WriteC(byte(attr[1]))
		sess.Send(w.Bytes())
		sendHypertext(sess, objID, "")
		return true
	}

	// init：去除精靈力，忘記所有有屬性的妖精魔法
	if player.ElfAttr == 0 {
		return true
	}
	player.KnownSpells = slices.DeleteFunc(player.KnownSpells, func(id int32) bool {
		if id < elfSpellMinID || id > elfSpellMaxID || deps.Skills == nil {
			return false
		}
		sk := deps.Skills.Get(id)
		return sk != nil && sk.Attr != 0
	})
	if player.HasBuff(elementalProtectionID) && deps.Skill != nil {
		deps.Skill.RemoveBuffAndRevert(player, elementalProtectionID)
	}
	sendDelElfSpells(sess)
	player.ElfAttr = 0
	saveElfAttr(player, deps)
	if deps.CharRepo != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := deps.CharRepo.SaveKnownSpells(ctx, player.Name, player.KnownSpells); err != nil {
			deps.Log.Error("妖精屬性：儲存魔法書失敗", zap.String("name", player.Name), zap.Error(err))
		}
	}
	SendServerMessage(sess, msgElfAttrRemoved)
	sendHypertext(sess, objID, "")
	return true
}

// saveElfAttr 立即把角色存檔（Java pc.save()），屬性選擇不必等到自動存檔。
func saveElfAttr(player *world.PlayerInfo, deps *Deps) {
	player.Dirty = true
	if deps.CharRepo == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := deps.CharRepo.SaveCharacter(ctx, CharacterSaveRow(player)); err != nil {
		deps.Log.Error("妖精屬性：存檔失敗", zap.String("name", player.Name), zap.Error(err))
	}
}

// sendDelElfSpells 從魔法視窗移除有屬性的妖精魔法（Java S_DelSkill，第 19～22 級 248、252、252、255）。
func sendDelElfSpells(sess *net.Session) {
	var slots [28]byte
	slots[18], slots[19], slots[20], slots[21] = 248, 252, 252, 255
	w := packet.NewWriterWithOpcode(packet.S_OPCODE_DEL_SPELL)
	w.WriteC(32) // 第 5～10 級欄位都是 0（Java i6、j6 皆為 0）
	for _, b := range slots {
		w.WriteC(b)
	}
	w.WriteD(0)
	w.WriteD(0)
	sess.Send(w.Bytes())
}
