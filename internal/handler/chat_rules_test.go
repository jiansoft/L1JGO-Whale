package handler_test

import (
	"testing"

	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/net/packet"
)

// 世界與交易頻道都要飽食度 6 以上，每次扣 5；沉默中連 GM 都不能說；GM 不看飽食度。
func TestGlobalChatCostsFood(t *testing.T) {
	deps := newFlowDeps(t)
	deps.Config.Gameplay.WorldChatMinFood, deps.Config.Gameplay.WorldChatFoodCost = 6, 5
	p, sess := newPlayer(t, deps, 1, "甲")
	_, other := newPlayer(t, deps, 2, "乙")
	for _, tt := range []struct {
		name     string
		silenced bool
		access   int16
		food     int16
		heard    bool
		left     int16
		hungry   bool // 收到太餓的訊息
	}{
		{"剛好夠", false, 0, 6, true, 1, false},
		{"太餓", false, 0, 5, false, 5, true},
		{"沉默中", true, 0, 100, false, 100, false},
		{"GM", false, 200, 0, true, 0, false},
		{"沉默中的 GM", true, 200, 100, false, 100, false},
	} {
		for _, kind := range []byte{handler.ChatWorld, handler.ChatTrade} {
			p.Silenced, p.AccessLevel, p.Food = tt.silenced, tt.access, tt.food
			p.ChatLines = 0 // 不要被當成洗頻
			drain(sess)
			drain(other)
			handler.HandleChat(sess, request(kind, "賣劍"), deps)
			heard := contains(drain(other), packet.S_OPCODE_MESSAGE, []byte{kind})
			hungry := contains(drain(sess), packet.S_OPCODE_MESSAGE_CODE, []byte{0xce, 1}) // 462
			if heard != tt.heard || p.Food != tt.left || hungry != tt.hungry {
				t.Errorf("%s（頻道 %d）：聽到=%v 飽食度=%d 太餓=%v", tt.name, kind, heard, p.Food, hungry)
			}
		}
	}
}

// 一般頻道打 $ 開頭會改到交易頻道，$ 不顯示；只打 $ 不送出。
func TestDollarPrefixSpeaksOnTradeChannel(t *testing.T) {
	deps := newFlowDeps(t)
	p, sess := newPlayer(t, deps, 1, "甲")
	_, other := newPlayer(t, deps, 2, "乙")
	p.Food = 100
	say := func(kind byte, text string) [][]byte {
		drain(other)
		handler.HandleChat(sess, request(kind, text), deps)
		return drain(other)
	}
	got := say(handler.ChatNormal, "$sell")
	if !contains(got, packet.S_OPCODE_MESSAGE, []byte("] sell\x00")) || got[0][1] != handler.ChatTrade {
		t.Errorf("應該在交易頻道說話：% x", got)
	}
	if got := say(handler.ChatWorld, "$sell"); !contains(got, packet.S_OPCODE_MESSAGE, []byte("] $sell\x00")) || got[0][1] != handler.ChatWorld {
		t.Errorf("世界頻道照原文送出：% x", got)
	}
	if got := say(handler.ChatNormal, "$"); len(got) != 0 {
		t.Errorf("只有 $ 不送出：% x", got)
	}
}

// 變成玩家樣子的變形怪會跟著說同一句話，沒有變身或模仿別人的不會。
func TestDoppelgangerRepeatsSpeech(t *testing.T) {
	deps := newFlowDeps(t)
	p, sess := newPlayer(t, deps, 1, "Amy")
	_, other := newPlayer(t, deps, 2, "Bob")
	mob := npcAt(deps, 7001, 45189, "L1Monster", p)
	repeats := func(kind byte) [][]byte {
		drain(other)
		handler.HandleChat(sess, request(kind, "hi"), deps)
		var lines [][]byte
		for _, b := range drain(other) {
			if b[0] == packet.S_OPCODE_NPCSHOUT {
				lines = append(lines, b)
			}
		}
		return lines
	}
	if got := repeats(handler.ChatNormal); len(got) != 0 {
		t.Errorf("還沒變身：% x", got)
	}
	mob.Mimicking, mob.NameID = true, "Cat"
	if got := repeats(handler.ChatNormal); len(got) != 0 {
		t.Errorf("模仿的是別人：% x", got)
	}
	mob.NameID = p.Name
	for kind, line := range map[byte]string{handler.ChatNormal: "Amy: hi", handler.ChatShout: "<Amy> hi"} {
		got := repeats(kind)
		if len(got) != 1 || got[0][1] != kind || !contains(got, packet.S_OPCODE_NPCSHOUT, []byte(line)) {
			t.Errorf("頻道 %d：% x", kind, got)
		}
	}
}
