package handler_test

import (
	"testing"

	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/net/packet"
)

// 升級規則：滿等送復活藥水；新手村與被遺棄者之地到等級要送出去；降級太多斷線。
func TestLevelRulesMovePlayers(t *testing.T) {
	deps := newServerDeps(t)
	p, sess := newPlayer(t, deps, 1, "甲")
	deps.Config.Gameplay.RevivalPotion = true
	p.Level = 99
	handler.ApplyLevelRules(p, true, deps)
	if deps.Items.Get(43000) != nil && total(p, 43000) != 1 {
		t.Fatal("升到滿等應拿到復活藥水")
	}

	for _, c := range []struct {
		mapID int16
		level int16
		quest bool
	}{{2005, 13, true}, {86, 13, true}, {777, 52, false}, {778, 52, false}, {779, 52, false}} {
		p.MapID, p.Level, p.X, p.Y = c.mapID, c.level, 32700, 32800
		handler.ApplyLevelRules(p, true, deps)
		drain(sess)
		if p.MapID != 4 {
			t.Errorf("地圖 %d 等級 %d 應被送到本島，現在在 %d", c.mapID, c.level, p.MapID)
		}
		if c.quest && p.QuestStep(300) == 0 {
			t.Errorf("地圖 %d：離開新手村應完成新手任務", c.mapID)
		}
	}
	p.MapID, p.Level = 2005, 12
	handler.ApplyLevelRules(p, true, deps)
	if p.MapID != 2005 {
		t.Fatal("未達等級不應離開新手村")
	}

	deps.Config.Gameplay.LevelDownRange = 5
	p.HighLevel, p.Level = 60, 50
	drain(sess)
	handler.ApplyLevelRules(p, false, deps)
	if !sess.IsClosed() || !contains(drain(sess), packet.S_OPCODE_MESSAGE_CODE, []byte{64, 0}) {
		t.Fatal("等級降太多要先告知原因再斷線")
	}
}
