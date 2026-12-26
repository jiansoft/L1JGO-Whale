package main

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/l1jgo/server/internal/net/packet"
)

// spoken 取出排好要說的話，不分頻道。
func (b *companion) spoken() []string {
	b.tasksMu.Lock()
	defer b.tasksMu.Unlock()
	var lines []string
	for _, t := range b.tasks {
		raw := t.pkt.RawBytes()
		r := packet.NewReader(raw)
		switch raw[0] {
		case packet.C_OPCODE_CHAT:
			_ = r.ReadC()
			lines = append(lines, r.ReadS())
		case packet.C_OPCODE_TELL:
			_ = r.ReadS()
			lines = append(lines, r.ReadS())
		}
	}
	return lines
}

// squad 建立一隊機器人，主人站在第一個旁邊，其他的站在 gaps 格外。
func squad(t *testing.T, names []string, gaps ...int32) []*companion {
	t.Helper()
	var team []*companion
	for i, name := range names {
		var crew *crew
		if i > 0 {
			crew = team[0].crew
		}
		b := testCompanion(t, name, crew)
		if i > 0 {
			b.at.x += gaps[i-1]
		}
		team = append(team, b)
	}
	team[0].observe(objectPacket(objectSpec{id: ownerID, at: point{101, 100}, name: "主人"}))
	for _, b := range team {
		b.tasks = nil
		b.report(time.Now())
	}
	return team
}

func TestCallsByName(t *testing.T) {
	team := squad(t, []string{"小麥茶", "阿橘", "夜貓子", "不想上班"}, 1, 2, 3)
	for text, want := range map[string]struct {
		names []string
		rest  string
	}{
		"小麥茶過來":       {[]string{"小麥茶"}, "過來"},
		"小麥 補我":       {[]string{"小麥茶"}, "補我"},
		"阿橘跟夜貓子去打狼人":  {[]string{"夜貓子", "阿橘"}, "去打狼人"},
		"除了阿橘以外都跟我":   {[]string{"不想上班", "夜貓子", "小麥茶"}, "跟我"},
		"我不想去":        {nil, "我不想去"},
		"大家過來":        {nil, "大家過來"},
		"不想上班 你在幹嘛":   {[]string{"不想上班"}, "你在幹嘛"},
		"夜貓在哪":        {[]string{"夜貓子"}, "在哪"},
		"阿橘、小麥茶 停手":   {[]string{"小麥茶", "阿橘"}, "停手"},
		"除了小麥茶以外自由活動": {[]string{"不想上班", "夜貓子", "阿橘"}, "自由活動"},
	} {
		names, rest := team[0].crew.called(text)
		slices.Sort(names)
		if !slices.Equal(names, want.names) || strings.TrimSpace(rest) != want.rest {
			t.Errorf("%q 叫了 %v，剩下 %q；應該是 %v，剩下 %q", text, names, rest, want.names, want.rest)
		}
	}
}

// 記住的結果在有人上線、離線後要重新找。
func TestCalledNoticesNewcomers(t *testing.T) {
	c := &crew{members: map[string]*companion{}}
	late := &companion{TestClient: &TestClient{charName: "小麥茶"}}
	if names, _ := c.called("小麥茶過來"); len(names) != 0 {
		t.Errorf("還沒上線，卻叫到 %v", names)
	}
	c.join(late)
	for range 2 { // 第二次用記住的
		names, rest := c.called("小麥茶過來")
		if !slices.Equal(names, []string{"小麥茶"}) || rest != "過來" {
			t.Errorf("叫到 %v，剩下 %q", names, rest)
		}
		names[0] = "改掉" // 呼叫的人改了自己拿到的，不影響下一次
	}
	c.leave(late)
	if names, _ := c.called("小麥茶過來"); len(names) != 0 {
		t.Errorf("離線了，卻叫到 %v", names)
	}
	for i := range mostCalls + 1 {
		c.called(fmt.Sprint(i))
	}
	if n := len(c.calls.heard); n > mostCalls {
		t.Errorf("記住了 %d 句，太多了", n)
	}
}

func TestMatesPassOnOrders(t *testing.T) {
	team := squad(t, []string{"甲", "乙"}, 60)
	near, far := team[0], team[1]
	order := func(text string) {
		now := time.Now()
		near.observe(chatFrom(channelNormal, "主人: "+text))
		far.mu.Lock()
		far.report(now)
		far.catchUp(now.Add(relayAfter + time.Millisecond))
		far.mu.Unlock()
	}
	order("跟我")
	if far.mode != modeFollow {
		t.Error("走遠的隊友不知道主人叫大家跟上")
	}
	order("在這裡等我")
	if near.mode != modeStay || far.mode != modeFollow {
		t.Errorf("只有主人身邊的要等，甲 %d、乙 %d", near.mode, far.mode)
	}
	order("乙 你在哪")
	if len(far.crew.notes)+len(far.spoken()) == 0 {
		t.Error("被點名的隊友沒有回答")
	}
	far.catchUp(time.Now().Add(relayAfter + 2*time.Millisecond))
	if far.mode != modeFollow {
		t.Error("同一句話聽了兩次")
	}
}

// 機器人都在走動，彼此看到的近況不一樣；不管誰先聽到，都要剛好一個人回答。
func TestExactlyOneAnswers(t *testing.T) {
	team := squad(t, []string{"甲", "乙", "丙"}, 2, 4)
	for i, text := range []string{"你幾級", "你在哪", "今天天氣真好", "你有水嗎"} {
		for k, b := range team {
			b.tasks = nil
			b.at.x += int32((i+k)%3) - 1 // 自己動了，但隊友還不知道
		}
		answers := 0
		for _, b := range team {
			b.observe(chatFrom(channelNormal, "主人: "+text))
			answers += len(b.spoken())
		}
		if answers != 1 {
			t.Errorf("%q 有 %d 個人回答", text, answers)
		}
	}
}

func TestStaysWithOwner(t *testing.T) {
	team := squad(t, []string{"甲", "乙", "丙"}, 1, 2)
	if team[0].mode != modeFollow {
		t.Fatal("看到主人沒有跟上")
	}
	free := 0
	for _, b := range team {
		b.observe(chatFrom(channelNormal, "主人: 自由活動"))
		if b.mode == modeFree {
			free++
		}
	}
	if free != 2 {
		t.Errorf("自由活動時 %d 個離開，應該留一個在主人身邊", free)
	}
	loner := squad(t, []string{"獨行俠"})[0]
	loner.observe(chatFrom(channelNormal, "主人: 自由活動"))
	if loner.mode != modeFree {
		t.Error("只有一個機器人時不用留人")
	}
}

func TestExcusedWhenOwnerIdles(t *testing.T) {
	now := time.Now()
	team := squad(t, []string{"甲", "乙", "丙"}, 1, 2)
	idle := func() (away int) {
		for _, b := range team {
			b.mode = modeFollow
			b.report(now)
		}
		for _, b := range team {
			if b.excused(now) {
				away++
			}
		}
		return away
	}
	team[0].crew.stir(now)
	if n := idle(); n != 0 {
		t.Errorf("主人才剛動過，就有 %d 個離開", n)
	}
	team[0].crew.stir(now.Add(-2 * excuseAfter))
	if n := idle(); n != 2 {
		t.Errorf("主人停很久，%d 個去練功，應該留一個陪他", n)
	}
	team[0].crew.stir(now)
	if n := idle(); n != 0 {
		t.Errorf("主人動了，還有 %d 個沒回來", n)
	}
}

func TestLinesFitTheSituation(t *testing.T) {
	b := squad(t, []string{"甲"})[0]
	b.crew.book, _ = testBook()
	ask := func(text string) string {
		b.tasks = nil
		clear(b.crew.claims)
		b.observe(chatFrom(channelNormal, "主人: "+text))
		return strings.Join(b.spoken(), "\n")
	}
	for _, tt := range []struct{ text, want string }{
		{"狼人掉什麼", "狼人會掉"},
		{"幾級", "9 級"}, // 接著上一句，問的是狼人
		{"你幾級", "我 5 級"},
		{"武捲誰會掉", "會掉"},
		{"水多少錢", "治癒藥水"},
		{"現在幾點", "現在"},
		{"說明", "跟我"},
		{"大家報數", "甲5級"},
		{"你是機器人嗎", "機器人"},
	} {
		if got := ask(tt.text); !strings.Contains(got, tt.want) {
			t.Errorf("問 %q 答 %q，應該提到 %q", tt.text, got, tt.want)
		}
	}
	if got := ask("你最喜歡哪一部電影"); got == "" {
		t.Error("聽不懂也要回一句")
	}
}
