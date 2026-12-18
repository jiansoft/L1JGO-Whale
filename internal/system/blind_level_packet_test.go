package system

import (
	"bytes"
	"testing"

	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/net/packet"
	"github.com/l1jgo/server/internal/world"
)

// 黑色藥水送專用的 S_CurseBlind（opcode 47），有漂浮之眼時是 2；並照 Java 解除黑闇之影。
func TestBlindPotionSendsCurseBlindLikeJava(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "瞎")
	w.inField(t, p)
	p.AddBuff(&world.ActiveBuff{SkillID: skillDarkness, TicksLeft: 100})
	use := func() [][]byte {
		potion := give(t, w.deps, p, 40025, 1)
		drainSkillTestPackets(p.Session)
		handler.HandleUseItem(p.Session, reqBytes(potion.ObjectID), w.deps)
		return drainSkillTestPackets(p.Session)
	}

	pk := use()
	if !hasPacket(pk, []byte{packet.S_OPCODE_CURSEBLIND, 1, 0}) {
		t.Fatalf("要送 S_CurseBlind(1)：% x", pk)
	}
	if p.HasBuff(skillDarkness) || !p.HasBuff(handler.SkillCurseBlind) {
		t.Fatal("要解除黑闇之影並套用闇盲咒術")
	}
	p.AddBuff(&world.ActiveBuff{SkillID: skillStatusFloatingEye, TicksLeft: 100})
	if pk := use(); !hasPacket(pk, []byte{packet.S_OPCODE_CURSEBLIND, 2, 0}) {
		t.Fatalf("有漂浮之眼要送 S_CurseBlind(2)：% x", pk)
	}
}

// 超過等級上限時回 S_PacketBox(MSG_LEVEL_OVER, 上限)，不是「等級不足」的 318。
func TestLevelOverUsesPacketBoxLikeJava(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "高等")
	drainSkillTestPackets(p.Session)
	if checkLevelRestriction(p.Session, 30, &data.ItemInfo{MaxLevel: 20}) {
		t.Fatal("超過上限不可使用")
	}
	if pk := drainSkillTestPackets(p.Session); !hasPacket(pk, []byte{packet.S_OPCODE_EVENT, 12, 0, 20}) {
		t.Fatalf("要送 MSG_LEVEL_OVER：% x", pk)
	}
}

func hasPacket(packets [][]byte, prefix []byte) bool {
	for _, pk := range packets {
		if bytes.HasPrefix(pk, prefix) {
			return true
		}
	}
	return false
}
