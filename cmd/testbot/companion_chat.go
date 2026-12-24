package main

import (
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/l1jgo/server/internal/net/packet"
)

const (
	channelNormal = 0
	channelShout  = 2
	channelWorld  = 3
	channelClan   = 4
	channelParty  = 11

	worldLevel = 30 // 伺服器預設幾級才能在世界頻道說話
)

var (
	linesGreet   = []string{"%s 嗨", "%s 你來啦", "哈囉 %s", "%s 今天要去哪練", "喔 是 %s"}
	linesLevelUp = []string{"升級了!", "耶 升級", "終於升了", "又升一級了 哈哈"}
	linesDeath   = []string{"我掛了...", "可惡 又死了", "痛痛痛", "剛剛那隻好兇"}
	linesIdle    = []string{
		"好想掉寶喔", "今天怪好多", "有人要一起練嗎", "肚子有點餓", "等等去買個水", "這裡風景不錯",
		"我的武器該強化了", "上次衝裝爆了 心痛", "再練一下就去睡", "好安靜喔", "剛剛差點死掉",
	}
	// skits 是兩個機器人的對話：一個說前句，看得到他的另一個接後句。
	skits = [][2]string{
		{"你現在幾級了", "還很低啦 慢慢練"},
		{"要不要去打妖魔", "先等我補個水"},
		{"剛剛有掉東西嗎", "只有掉錢 哈哈"},
		{"你那把武器哪來的", "新手村拿的啊"},
		{"晚點要不要組隊", "好啊 找大家一起"},
		{"我想存錢買盔甲", "那要打很久耶"},
		{"你覺得哪個職業好玩", "當然是我這個"},
		{"借我一點金幣", "我比你還窮"},
	}
	// replies 依關鍵字回答主人的話，由上往下比對。
	replies = []struct {
		keys  []string
		lines []string
	}{
		{[]string{"無聊"}, []string{"那我們去打怪", "我陪你啊", "說 跟我 我就跟你走"}},
		{[]string{"幾級", "等級"}, []string{"我 %d 級"}},
		{[]string{"哈囉", "你好", "嗨", "安安", "早安", "晚安"}, []string{"嗨嗨", "安安", "你好啊"}},
		{[]string{"謝謝", "感謝", "3q"}, []string{"不客氣", "小事啦"}},
		{[]string{"厲害", "讚", "強"}, []string{"還好啦 哈哈", "跟你學的"}},
		{[]string{"掰", "再見", "下線", "睡覺"}, []string{"掰掰", "早點休息", "明天見"}},
		{[]string{"在嗎", "有人嗎"}, []string{"在啊", "有喔", "怎麼了"}},
		{[]string{"哈哈", "呵呵", "xd"}, []string{"哈哈", "笑什麼啦"}},
		{[]string{"?", "？", "嗎", "什麼", "怎麼"}, []string{"我也不知道耶", "應該吧", "你覺得呢", "好問題"}},
	}
	linesOther = []string{"嗯嗯", "真的喔", "是喔", "有道理", "原來如此"}
)

func pick(lines []string) string { return lines[rand.IntN(len(lines))] }

func chatPacket(channel byte, text string) *packet.Writer {
	w := packet.NewWriterWithOpcode(packet.C_OPCODE_CHAT)
	w.WriteC(channel)
	w.WriteS(text)
	return w
}

// say 在一般頻道說話。
func (b *companion) say(after time.Duration, text string) {
	b.later(after, chatPacket(channelNormal, text))
}

// greet 第一次看到主人時打招呼，同一個機器人十分鐘內不重複。
func (b *companion) greet() {
	now := time.Now()
	if now.Sub(b.greeted) < 10*time.Minute || !b.crew.claim("greet", 2, now) {
		return
	}
	b.greeted = now
	b.later(jitter(2*time.Second), emote(emotes[0]))
	b.say(jitter(3*time.Second), fmt.Sprintf(pick(linesGreet), b.crew.cfg.owner))
}

// chat 偶爾說話；附近有別的機器人時演一段對話。
func (b *companion) chat(now time.Time) {
	first := b.nextTalk.IsZero()
	if !first && now.Before(b.nextTalk) {
		return
	}
	b.nextTalk = now.Add(45*time.Second + rand.N(90*time.Second))
	if first || !b.crew.claim("chat", 1, now) {
		return
	}
	for _, a := range b.actors {
		if !a.player || b.at.distance(a.at) > 10 {
			continue
		}
		if mate := b.crew.member(a.name); mate != nil {
			skit := skits[rand.IntN(len(skits))]
			b.say(0, skit[0])
			mate.later(jitter(4*time.Second), chatPacket(channelNormal, skit[1]))
			return
		}
	}
	b.say(0, pick(linesIdle))
}

// splitSpeaker 把伺服器組好的「名字＋內容」拆開；格式依頻道不同。
func splitSpeaker(channel byte, msg string) (name, text string, ok bool) {
	brackets := map[byte][2]string{
		channelNormal: {"", ": "}, channelShout: {"<", "> "}, channelWorld: {"[", "] "},
		channelClan: {"{", "} "}, channelParty: {"((", ")) "},
	}
	pair, known := brackets[channel]
	if !known || !strings.HasPrefix(msg, pair[0]) {
		return "", "", false
	}
	return strings.Cut(msg[len(pair[0]):], pair[1])
}

// hear 聽到頻道上的話；主人的話會照做或回答，其他玩家點名才回答。
func (b *companion) hear(channel byte, msg string) {
	name, text, ok := splitSpeaker(channel, msg)
	if !ok || name == b.charName || b.crew.member(name) != nil {
		return
	}
	called := b.crew.addressed(text)
	if called != "" && called != b.charName {
		return
	}
	if name != b.crew.cfg.owner {
		if called != "" && channel == channelNormal {
			b.say(jitter(2*time.Second), b.reply(text))
		}
		return
	}
	switch {
	case channel == channelNormal, channel == channelParty:
	case channel == channelWorld && b.level >= worldLevel:
	default:
		channel = channelNormal
		if _, visible := b.owner(); !visible {
			return // 說了他也聽不到
		}
	}
	b.listen(strings.ReplaceAll(text, called, ""), called != "", func(answer string) {
		b.later(jitter(1500*time.Millisecond), chatPacket(channel, answer))
	})
}

// hearWhisper 收到密語。只有主人的命令有效，別人的密語簡單回答。
func (b *companion) hearWhisper(name, text string) {
	answer := func(line string) {
		w := packet.NewWriterWithOpcode(packet.C_OPCODE_TELL)
		w.WriteS(name)
		w.WriteS(line)
		b.later(jitter(2*time.Second), w)
	}
	if b.crew.member(name) != nil {
		return
	}
	if name != b.crew.cfg.owner {
		answer(b.reply(text))
		return
	}
	b.listen(text, true, answer)
}

// listen 處理主人的話：命令每個人都照做，但只有一兩個出聲；閒聊只有一兩個回答。
func (b *companion) listen(text string, personal bool, answer func(string)) {
	now := time.Now()
	line, limit := "", 2
	if next, ok := parseOrder(text); ok {
		line = b.obey(next)
	} else {
		line, limit = b.reply(text), 1
		if rand.IntN(3) == 0 {
			limit = 2
		}
	}
	if line != "" && (personal || b.crew.claim("say:"+text, limit, now)) {
		answer(line)
	}
}

type order int

const (
	orderFollow order = iota
	orderStay
	orderFree
	orderReport
	orderEmote
)

var orderWords = []struct {
	order order
	words []string
}{
	{orderStay, []string{"等我", "別動", "停", "停下", "不要跟", "在這等", "留在這"}},
	{orderFollow, []string{"跟我", "跟我走", "跟上", "過來", "走吧", "集合"}},
	{orderFree, []string{"自由活動", "自由", "解散", "去玩吧", "去練功"}},
	{orderReport, []string{"報告", "狀態", "回報"}},
	{orderEmote, []string{"敬禮", "跳舞", "歡呼"}},
}

// parseOrder 判斷是不是命令。整句就是命令才算，聊天提到同樣的字不會誤觸。
func parseOrder(text string) (order, bool) {
	text = strings.Trim(text, " ,，!！.。~、")
	for _, o := range orderWords {
		if slices.Contains(o.words, text) {
			return o.order, true
		}
	}
	return 0, false
}

// obey 執行命令，回傳要說的話。
func (b *companion) obey(o order) string {
	switch o {
	case orderFollow:
		b.mode, b.target, b.chasing = modeFollow, 0, false
		return pick([]string{"好 跟你走", "來了", "走走走"})
	case orderStay:
		b.mode, b.target, b.chasing = modeStay, 0, false
		return pick([]string{"好 我在這等", "收到 不動"})
	case orderFree:
		b.mode, b.chasing, b.activeTill = modeFree, false, time.Time{}
		return pick([]string{"好 我自己晃晃", "那我去打怪囉"})
	case orderReport:
		return fmt.Sprintf("%d 級 血 %d/%d 魔 %d/%d 水 %d 瓶 錢 %d", b.level, b.hp, b.maxHP, b.mp, b.maxMP, b.count(healPotionID), b.count(adenaID))
	default:
		b.later(rand.N(time.Second), emote(emotes[rand.IntN(2)]))
		return ""
	}
}

// reply 依關鍵字回答閒聊。
func (b *companion) reply(text string) string {
	text = strings.ToLower(text)
	for _, r := range replies {
		if slices.ContainsFunc(r.keys, func(k string) bool { return strings.Contains(text, k) }) {
			line := pick(r.lines)
			if strings.Contains(line, "%d") {
				line = fmt.Sprintf(line, b.level)
			}
			return line
		}
	}
	if utf8.RuneCountInString(text) == 0 {
		return "怎麼了"
	}
	return pick(linesOther)
}

const (
	askTrade      = 252
	askRevive     = 321
	askRevivePlus = 322
	askChatParty  = 951
	askParty      = 953
	askAutoParty  = 954
)

// answer 回答詢問視窗：主人的組隊與交易、任何人的復活都答應，其他一律拒絕。
func (b *companion) answer(question uint16, from string) {
	fromOwner := from == b.crew.cfg.owner
	yes := false
	switch question {
	case askRevive, askRevivePlus:
		yes = true
	case askTrade, askChatParty:
		yes = fromOwner
	case askParty, askAutoParty:
		yes = fromOwner
		if yes {
			b.mode = modeFollow
			b.later(3*time.Second, chatPacket(channelParty, pick([]string{"出發吧", "請多指教", "要去哪"})))
		}
	}
	w := packet.NewWriterWithOpcode(packet.C_OPCODE_ATTR)
	w.WriteH(question)
	if yes {
		w.WriteC(1)
	} else {
		w.WriteC(0)
	}
	b.later(jitter(1200*time.Millisecond), w)
}
