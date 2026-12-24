package handler_test

import (
	"testing"

	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/net/packet"
	"github.com/l1jgo/server/internal/world"
)

// 關掉的頻道收不到別人的話，自己說的還是看得到；GM 說的話關不掉。
func TestChatChannelSwitch(t *testing.T) {
	deps, leader, member, _ := clanFixture(t)
	deps.World.Parties.CreateParty(leader.CharID, member.CharID, world.PartyType(0))
	leader.Food = 200
	turn := func(channel, value byte) {
		handler.HandleChatSwitch(member.Session, request(channel, value), deps)
	}
	// hear 讓 speaker 說一句話，回報盟員收不收得到
	hear := func(speaker *world.PlayerInfo, kind byte) bool {
		drain(member.Session)
		speaker.ChatLines = 0 // 這裡不測洗頻禁言
		handler.HandleChat(speaker.Session, request(kind, "大家好"), deps)
		return contains(drain(member.Session), packet.S_OPCODE_MESSAGE, packet.EncodeString("大家好"))
	}

	for _, c := range []struct {
		name             string
		channel, off, on byte
		kind             byte
	}{
		{"全體", 0, 0, 1, handler.ChatWorld},
		{"交易", 6, 0, 1, handler.ChatTrade},
		{"血盟", 9, 1, 0, handler.ChatClan},
		{"隊伍", 10, 0, 1, handler.ChatParty},
	} {
		if !hear(leader, c.kind) {
			t.Fatalf("%s：預設要收得到", c.name)
		}
		turn(c.channel, c.off)
		if hear(leader, c.kind) {
			t.Errorf("%s：關掉後不該收到", c.name)
		}
		if member.Food = 200; !hear(member, c.kind) {
			t.Errorf("%s：關掉後還是要看得到自己說的話", c.name)
		}
		leader.AccessLevel = 200
		if !hear(leader, c.kind) {
			t.Errorf("%s：GM 說的話不受影響", c.name)
		}
		leader.AccessLevel = 0
		turn(c.channel, c.on)
		if !hear(leader, c.kind) {
			t.Errorf("%s：重新打開後要收得到", c.name)
		}
	}

	// 密語關閉時通知發話者
	whisper := func() (sent, refused bool) {
		drain(leader.Session)
		drain(member.Session)
		handler.HandleWhisper(leader.Session, request(member.Name, "悄悄話"), deps)
		return contains(drain(member.Session), packet.S_OPCODE_TELL, nil),
			contains(drain(leader.Session), packet.S_OPCODE_MESSAGE_CODE, []byte{205, 0})
	}
	if turn(2, 0); member.ChannelsOff != (world.ChannelsOff{Whisper: true}) {
		t.Fatalf("關閉密語後的設定 %+v", member.ChannelsOff)
	}
	if sent, refused := whisper(); sent || !refused {
		t.Errorf("對方關閉密語：送出=%v 通知=%v", sent, refused)
	}
	turn(2, 1)
	if sent, refused := whisper(); !sent || refused {
		t.Errorf("對方開啟密語：送出=%v 通知=%v", sent, refused)
	}

	// 登入時客戶端把全體與密語一起送來
	for _, c := range []struct {
		value byte
		want  world.ChannelsOff
	}{
		{90, world.ChannelsOff{World: true, Whisper: true}},
		{91, world.ChannelsOff{Whisper: true}},
		{94, world.ChannelsOff{World: true}},
		{95, world.ChannelsOff{}},
		{122, world.ChannelsOff{World: true, Whisper: true}},
		{0, world.ChannelsOff{World: true, Whisper: true}}, // 不認得的值，維持原樣
		{127, world.ChannelsOff{}},
	} {
		if turn(255, c.value); member.ChannelsOff != c.want {
			t.Errorf("一起設定為 %d：%+v，預期 %+v", c.value, member.ChannelsOff, c.want)
		}
	}
	handler.HandleChatSwitch(newSession(t, 999), request(byte(0), byte(0)), deps) // 還沒進入世界
}

// 等級不足不能用世界、交易頻道與密語，訊息會帶上需要的等級；GM 不受限制。
func TestChatMinLevel(t *testing.T) {
	deps, leader, member, _ := clanFixture(t)
	deps.Config.Gameplay.WorldChatMinLevel, deps.Config.Gameplay.WhisperMinLevel = 30, 5
	speak := func(kind byte) (heard bool, reply [][]byte) {
		drain(leader.Session)
		drain(member.Session)
		member.Food, member.ChatLines = 200, 0 // 這裡不測洗頻禁言
		if kind == handler.ChatNormal {
			handler.HandleWhisper(member.Session, request(leader.Name, "悄悄話"), deps)
		} else {
			handler.HandleChat(member.Session, request(kind, "大家好"), deps)
		}
		return len(drain(leader.Session)) > 0, drain(member.Session)
	}
	for _, c := range []struct {
		name string
		kind byte // ChatNormal 代表密語
		min  int16
		msg  byte
		text string
	}{
		{"世界", handler.ChatWorld, 30, 195, "30"},
		{"交易", handler.ChatTrade, 30, 195, "30"},
		{"密語", handler.ChatNormal, 5, 148, "5"}, // 404 的低位元組
	} {
		member.Level = c.min - 1
		if heard, reply := speak(c.kind); heard || !contains(reply, packet.S_OPCODE_MESSAGE_CODE, append([]byte(c.text), 0)) || reply[0][1] != c.msg {
			t.Errorf("%s：%d 級應該被拒絕，收到=%v 回覆=% x", c.name, member.Level, heard, reply)
		}
		member.AccessLevel = 200
		if heard, _ := speak(c.kind); !heard {
			t.Errorf("%s：GM 不受等級限制", c.name)
		}
		member.AccessLevel, member.Level = 0, c.min
		if heard, _ := speak(c.kind); !heard {
			t.Errorf("%s：%d 級應該可以使用", c.name, c.min)
		}
	}
}
