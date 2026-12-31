package main

import (
	"cmp"
	"fmt"
	"maps"
	"math/rand/v2"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/l1jgo/server/internal/net/packet"
)

// ============================================================
// 陪玩機器人說話：打招呼、閒聊、提議，以及聽到話之後由誰、怎麼回答
// ============================================================

const (
	channelNormal = 0
	channelShout  = 2
	channelWorld  = 3
	channelClan   = 4
	channelParty  = 11

	worldLevel = 30 // 伺服器預設幾級才能在世界頻道說話

	offerFor   = 40 * time.Second // 提議之後等主人回答多久
	inviteGap  = 8 * time.Minute  // 多久才再邀主人去打怪
	repeatGap  = 10 * time.Minute // 同一句話多久內不再說
	linePause  = 2500 * time.Millisecond
	whoEvery   = time.Minute     // 多久查一次主人在不在線上
	missingFor = 2 * time.Minute // 多久沒看到主人才去查
)

var (
	linesGreet    = []string{"%s 嗨", "%s 你來啦", "哈囉 %s", "%s 今天要去哪練", "喔 是 %s"}
	linesLevelUp  = []string{"升 %d 級了!", "耶 %d 級", "終於 %d 級了", "又升一級 現在 %d 級"}
	linesDeath    = []string{"我掛了...", "可惡 又死了", "痛痛痛", "剛剛那隻好兇"}
	linesFlee     = []string{"快撐不住了 先撤", "打不贏 跑啊", "救我!"}
	linesResupply = []string{"水喝完了 回去補一下", "沒水了 先回村"}
	linesRaid     = []string{"大家一起打%s", "來幫我打%s", "%s 一起上"}
	linesTrip     = []string{"我去%s那邊練功", "換個地方 去%s好了", "%s的怪比較適合我 出發"}
	linesLost     = []string{"我跟丟了 你在哪 跟我說地名就好", "找不到你 你在哪個村莊附近", "你跑去哪了 組隊的話我就找得到你"}
	linesIdle     = []string{"這裡風景不錯", "好安靜喔", "有人要一起練嗎"}

	// smallQuestions 是機器人互相問的話；被點名的那個會照自己的實際狀況回答。
	smallQuestions = []string{
		"%s 你現在幾級了", "%s 有打到什麼嗎", "%s 你還有水嗎", "%s 去哪練比較好", "%s 你用什麼武器", "%s 在幹嘛", "%s 你會什麼魔法", "%s 打了幾隻了",
	}

	// replies 依關鍵字回答閒聊，由上往下比對。
	replies = []struct {
		keys  []string
		lines []string
	}{
		{[]string{"聖誕", "耶誕"}, []string{"聖誕快樂", "聖誕快樂 有禮物嗎"}},
		{[]string{"新年", "過年", "恭喜發財"}, []string{"新年快樂", "恭喜發財 紅包拿來"}},
		{[]string{"你們下線", "你下線", "全部下線", "關掉"}, []string{"要我們下線的話 在視窗按 Ctrl+C 就好"}},
		{[]string{"離開一下", "暫離", "去上廁所", "去廁所", "去洗澡", "接電話", "afk", "brb", "馬上回來", "等等回來", "去忙一下"}, []string{"好 我們幫你顧著", "去吧 這裡有我們"}},
		{[]string{"好累", "累了", "想睡", "睡覺", "去睡", "晚安"}, []string{"累了就早點休息", "晚安 明天再練", "去睡吧 怪不會跑"}},
		{[]string{"吃飽沒", "吃飯沒", "吃飯了沒", "吃了沒", "吃了嗎", "吃飯了嗎"}, []string{"我喝水就飽了 你吃了嗎", "吃飽了 你呢"}},
		{[]string{"好餓", "餓了", "吃飯", "吃什麼", "吃宵夜", "肚子餓"}, []string{"先去吃飯啦 怪不會跑", "吃飽再來打"}},
		{[]string{"下班", "放學", "下課"}, []string{"辛苦了 來打怪放鬆一下", "終於自由了 走 去練功"}},
		{[]string{"上班", "上課", "加班", "考試", "開會"}, []string{"加油 我們在這等你", "去忙吧 我們先練著"}},
		{[]string{"要不要這", "這個要不要", "你要這"}, []string{"好啊 點我交易 我看看", "我看看 跟我交易就可以"}},
		{[]string{"給你", "送你", "拿去"}, []string{"謝謝 跟我交易就好", "真的嗎 點我交易"}},
		{[]string{"笨", "白癡", "智障", "爛", "廢", "不聰明", "蠢", "傻", "呆"}, []string{"對不起嘛 我會改", "嗚嗚 我會努力的", "哪裡做不好跟我說 我改", "你教我 說 說明 我列會做的事給你看"}},
		{[]string{"笑話"}, []string{"妖魔去買水 老闆說 你不是來搶的嗎 牠說 今天發薪水", "為什麼木人不會累 因為牠沒有等級", "我昨天夢到打到武捲 醒來發現是藍水"}},
		{[]string{"唱歌", "唱首", "唱一首"}, []string{"啦啦啦 打怪打到天黑黑", "我五音不全 你確定要聽嗎"}},
		{[]string{"你喜歡", "你最喜歡", "你的興趣"}, []string{"我喜歡打怪 還有撿錢", "跟你一起練功最好玩"}},
		{[]string{"喜歡你", "愛你", "最棒的"}, []string{"哈哈 我也喜歡跟你一起玩", "害羞"}},
		{[]string{"你幾歲", "你多大"}, []string{"我才剛出生沒多久", "機器人不算歲數的啦"}},
		{[]string{"男生", "女生", "男的", "女的"}, []string{"我是機器人 沒有分啦", "你猜"}},
		{[]string{"你住哪", "你家在哪", "住哪裡"}, []string{"哪裡有怪我就住哪", "我住在這個世界裡啊"}},
		{[]string{"你覺得呢", "你覺得怎樣", "你說呢", "你決定", "聽你的", "隨便你"}, []string{"我都可以 你說了算", "那就去練功吧 說 帶我去練功"}},
		{[]string{"好煩", "煩死", "生氣", "氣死", "討厭"}, []string{"怎麼了 誰惹你", "打怪出氣最快了 走"}},
		{[]string{"開心", "好爽", "太爽", "好耶"}, []string{"開心就好", "耶"}},
		{[]string{"難過", "傷心", "想哭", "嗚嗚"}, []string{"怎麼了 我們陪你", "沒事的 有我們在"}},
		{[]string{"辛苦", "麻煩你了"}, []string{"不會啦 你也辛苦了", "應該的"}},
		{[]string{"打完了", "清完了", "都死了", "解決了"}, []string{"接下來去哪", "漂亮 收工"}},
		{[]string{"不要死", "別死", "不准死", "撐住"}, []string{"放心 我會喝水", "撐得住"}},
		{[]string{"等等再說", "晚點再說", "再說吧", "之後再說"}, []string{"好 想到再跟我說", "ok"}},
		{[]string{"沒關係", "沒差"}, []string{"好喔", "嗯嗯"}},
		{[]string{"對不起", "抱歉", "不好意思"}, []string{"沒關係啦", "小事"}},
		{[]string{"謝謝", "感謝", "3q", "thx", "thank"}, []string{"不客氣", "小事啦", "應該的"}},
		{[]string{"厲害", "讚", "很強", "好強", "棒", "聰明", "不錯喔", "打得好", "打的好", "漂亮", "帥", "太神", "好神", "nice", "gj"}, []string{"還好啦 哈哈", "跟你學的", "嘿嘿"}},
		{[]string{"加油"}, []string{"加油 加油", "一起加油"}},
		{[]string{"哈囉", "你好", "嗨", "安安", "早安", "午安", "hi", "hello", "早上好", "晚上好"}, []string{"嗨嗨", "安安", "你好啊"}},
		{[]string{"掰", "再見", "下線", "bye", "88", "先走了", "要走了", "明天見", "晚點見", "下次見", "改天見", "明天再"}, []string{"掰掰", "早點休息", "明天見"}},
		{[]string{"在嗎", "有人嗎", "在不在"}, []string{"在啊", "有喔", "怎麼了"}},
		{[]string{"哈哈", "呵呵", "xd", "笑死"}, []string{"哈哈", "笑什麼啦"}},
		{[]string{"升級了", "升了"}, []string{"恭喜升級", "厲害喔"}},
		{[]string{"死了", "掛了", "好痛"}, []string{"小心一點啦", "要不要先喝水", "叫我補你"}},
		{[]string{"好難", "好硬", "打不動", "打不死"}, []string{"叫大家一起上啊", "換個地方練好了"}},
		{[]string{"小心"}, []string{"好 我會注意", "了解"}},
		{[]string{"真的嗎", "真假", "是喔"}, []string{"真的啊", "騙你幹嘛"}},
	}
	linesPuzzled = []string{"這個我不懂耶", "這我就不知道了", "你可以問我怪在哪、會掉什麼、怎麼走"}
	linesUnclear = []string{"你是要我做什麼嗎 我聽不太懂 說 說明 我列給你看", "聽不太懂 換個說法 或是說 說明"}
	linesOther   = []string{"嗯嗯", "是喔", "有道理", "原來如此", "對啊"}
	wanting      = []string{"幫", "去", "給", "拿", "用", "開", "放", "丟", "賣", "買", "學", "穿", "換", "叫", "變", "帶", "找"}
)

func pick(lines []string) string { return lines[rand.IntN(len(lines))] }

func chatPacket(channel byte, text string) *packet.Writer {
	w := packet.NewWriterWithOpcode(packet.C_OPCODE_CHAT)
	w.WriteC(channel)
	w.WriteS(text)
	return w
}

// whisper 是給某個人的密語。
func whisper(to, text string) *packet.Writer {
	w := packet.NewWriterWithOpcode(packet.C_OPCODE_TELL)
	w.WriteS(to)
	w.WriteS(text)
	return w
}

// say 在一般頻道說話。
func (b *companion) say(after time.Duration, text string) {
	b.later(after, chatPacket(channelNormal, text))
}

// greet 看到主人時打招呼，同一個機器人十分鐘內不重複；主人沒說過要自由活動時，看到他就跟上。
func (b *companion) greet() {
	now := time.Now()
	b.crew.mu.Lock()
	dismissed := b.crew.dismissed
	b.crew.mu.Unlock()
	joining := b.mode == modeFree && !dismissed && b.onOwn() && !b.studying() && !b.unequipped() && !b.growing()
	if joining {
		b.dropPlans()
		b.mode, b.willing, b.catching = modeFollow, true, true
	}
	if now.Sub(b.greeted) < repeatGap || !b.crew.claim("greet", 2, now) {
		return
	}
	b.greeted = now
	b.later(jitter(2*time.Second), emote(emotes[0]))
	line := fmt.Sprintf(pick(linesGreet), b.crew.cfg.owner)
	switch {
	case b.studying():
		line = fmt.Sprintf("%s 你來啦 %s 要我現在就跟你走的話 說 跟我", b.crew.cfg.owner, b.curriculum(now))
	case joining && b.crew.claimFor("welcome", 1, now, time.Hour):
		line = fmt.Sprintf("%s 你來啦 我們陪你 想知道能叫我們做什麼 說 說明", b.crew.cfg.owner)
	case dismissed && b.mode == modeFree && b.crew.claimFor("welcome", 1, now, repeatGap):
		line = b.offer(fmt.Sprintf("%s 你來啦 要我們跟著你嗎", b.crew.cfg.owner), request{order: orderFollow}, true, now)
	}
	b.say(jitter(3*time.Second), line)
}

// ---------- 主動說話 ----------

// chat 偶爾說話：先說剛發生的事，再來是邀主人去打怪、問隊友近況，或說說現在的狀況。
func (b *companion) chat(now time.Time) {
	first := b.nextTalk.IsZero()
	if !first && now.Before(b.nextTalk) {
		return
	}
	b.nextTalk = now.Add(45*time.Second + rand.N(90*time.Second))
	if first || b.crew.hushed(now) || !b.crew.claim("chat", 1, now) {
		return
	}
	line := ""
	_, visible := b.owner()
	switch name := b.mateNearby(); {
	case len(b.news) > 0:
		line, b.news = b.news[len(b.news)-1], nil
	case visible && rand.IntN(3) == 0:
		line = b.invite(now)
	case name != "" && rand.IntN(2) == 0:
		line = fmt.Sprintf(pick(smallQuestions), name)
	}
	line = cmp.Or(line, b.remark(now), pick(linesIdle))
	if b.crew.claimFor("line:"+line, 1, now, repeatGap) {
		b.say(0, line)
	}
}

// mateNearby 是身邊的一個隊友，沒有時是空字串。
func (b *companion) mateNearby() string {
	for _, a := range b.actors {
		if a.player && b.at.distance(a.at) <= 10 && b.crew.member(a.name) != nil {
			return a.name
		}
	}
	return ""
}

// recall 記下一件值得跟大家說的事。
func (b *companion) recall(line string) { b.news = append(b.news[max(len(b.news)-3, 0):], line) }

// remark 依現在的狀況說一句話，沒什麼好說時是空字串。
func (b *companion) remark(now time.Time) string {
	if b.crew.book == nil {
		return ""
	}
	var lines []string
	if b.potions() < potionsLow {
		lines = append(lines, fmt.Sprintf("水只剩 %d 瓶 等等要去買", b.potions()))
	}
	if s, ok := b.bestSpot(); ok {
		t := b.favorite(s, b.reward)
		lines = append(lines, fmt.Sprintf("這附近打%s不錯 一隻經驗 %d", t.Name, t.Exp))
	}
	if len(b.loot) > 0 {
		lines = append(lines, "今天打到"+b.loot[len(b.loot)-1]+" 不錯")
	}
	if b.kills >= 10 {
		lines = append(lines, fmt.Sprintf("今天打了 %d 隻了", b.kills), b.progress(now))
	}
	if gold := b.count(adenaID); gold >= 3000 {
		lines = append(lines, fmt.Sprintf("存了 %d 想換裝備", gold))
	}
	if len(lines) == 0 {
		return ""
	}
	return pick(lines)
}

// ---------- 找主人 ----------

// lookFor 很久沒看到主人時，查查他在不在線上；沒有要查的時候是 nil。
func (b *companion) lookFor(now time.Time) *packet.Writer {
	if b.level < whisperLevel || now.Before(b.nextLook) {
		return nil
	}
	b.nextLook = now.Add(time.Second)
	b.crew.mu.Lock()
	missing := now.Sub(b.crew.ownerSeen) > missingFor
	b.crew.mu.Unlock()
	if !missing || !b.crew.claimFor("who", 1, now, whoEvery) {
		return nil
	}
	w := packet.NewWriterWithOpcode(packet.C_OPCODE_WHO)
	w.WriteS(b.crew.cfg.owner)
	return w
}

// hearNotice 處理系統訊息：查詢的結果，以及主人已經在別的隊伍。
func (b *companion) hearNotice(code uint16, detail string) {
	const whoFound, whoCount, alreadyInParty, clanNameTaken = 166, 81, 415, 99
	now := time.Now()
	switch code {
	case whoFound:
		if !strings.Contains(detail, b.crew.cfg.owner) {
			return
		}
		b.crew.mu.Lock()
		b.crew.online = true
		b.crew.mu.Unlock()
		if _, visible := b.owner(); visible || !b.crew.claimFor("where", 1, now, askAgain) {
			return
		}
		line := "你在哪個村莊 跟我說地名 我們馬上過去 沒回的話我們就一個一個村莊去找你"
		if b.crew.free() {
			line = fmt.Sprintf("我們在%s 要我們過去的話 跟我說你在哪 像是 我在奇岩", b.whereAmI())
		}
		b.crew.asked(now)
		b.later(jitter(3*time.Second), whisper(b.crew.cfg.owner, line))
	case whoCount: // 找不到這個人時，伺服器回答線上人數
		b.crew.mu.Lock()
		b.crew.online = false
		b.crew.mu.Unlock()
	case clanNameTaken:
		b.nameTries++
	case cursedNotice, cursedShield, cursedWeapon:
		b.jinxed = true
	case alreadyInParty:
		if b.crew.claimFor("in party", 1, now, time.Minute) {
			b.say(0, "你已經在隊伍裡了 換你邀我們")
		}
	}
}

// asked 記下剛剛問過主人在哪。
func (c *crew) asked(now time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.askedAt = now
}

// ---------- 聽 ----------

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

// hear 聽到頻道上的話；主人的話會照做或回答，其他人點名才回答。
func (b *companion) hear(channel byte, msg string) {
	name, text, ok := splitSpeaker(channel, msg)
	if !ok || name == b.charName {
		return
	}
	now := time.Now()
	if name == b.crew.cfg.owner {
		b.crew.overhear(utterance{channel: channel, text: text, at: now}, b.charName)
		b.attend(channel, text, now)
		return
	}
	if rest, personal, mine := b.meant(text); mine && personal && channel == channelNormal {
		b.say(jitter(2*time.Second), cmp.Or(b.explain(rest, now), b.reply(rest, true)))
	}
}

// attend 處理主人在頻道上說的一句話，不管是自己聽到的還是隊友轉告的。
func (b *companion) attend(channel byte, text string, now time.Time) {
	rest, personal, mine := b.meant(text)
	if !mine {
		return
	}
	b.heardOn = channel
	b.crew.stir(now)
	b.listen(rest, personal, func(answer string) { b.respond(channel, answer, now) })
}

// meant 看這句話是不是對自己說的：叫了別人就不是；personal 代表點到自己的名字或職業，rest 是去掉稱呼後的話。
func (b *companion) meant(text string) (rest string, personal, mine bool) {
	if names, rest := b.crew.called(text); len(names) > 0 {
		return rest, true, slices.Contains(names, b.charName)
	}
	class, rest := b.crew.book.classCalled(text)
	return rest, class >= 0, class < 0 || class == b.class
}

// ---------- 互相轉告 ----------

const (
	channelTell = 0xFF // 不是伺服器的頻道，代表主人用密語說的

	relayAfter = 700 * time.Millisecond // 等這麼久還沒親耳聽到，才由隊友轉告
	relayFor   = 8 * time.Second
	partyFresh = 30 * time.Second // 多久內收過隊伍通報算是還在同一隊
)

// utterance 是主人說的一句話。
type utterance struct {
	channel byte
	text    string
	at      time.Time
	known   map[string]bool // 已經知道的機器人
}

// overhear 記下親耳聽到的話。同一句話每個機器人都會各自聽到，只記一次。
func (c *crew) overhear(u utterance, name string) {
	const echo = 2 * time.Second
	c.mu.Lock()
	defer c.mu.Unlock()
	c.spoken = slices.DeleteFunc(c.spoken, func(old utterance) bool { return u.at.Sub(old.at) > relayFor })
	for _, old := range c.spoken {
		if old.text == u.text && old.channel == u.channel && u.at.Sub(old.at) < echo && !old.known[name] {
			old.known[name] = true
			return
		}
	}
	u.known = map[string]bool{name: true}
	c.spoken = append(c.spoken, u)
}

// passedOn 取出隊友聽到、自己沒聽到的下一句話。
func (c *crew) passedOn(name string, now time.Time) (utterance, bool) {
	if bd := c.glimpse(); bd != nil && now.Sub(bd.spoken) > relayFor {
		return utterance{}, false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, u := range c.spoken {
		if age := now.Sub(u.at); !u.known[name] && age >= relayAfter && age <= relayFor {
			u.known[name] = true
			return u, true
		}
	}
	return utterance{}, false
}

// note 是請隊友轉達給主人的話。
type note struct {
	by, text string
	until    time.Time
}

// catchUp 聽隊友轉告主人說的話，也替隊友把話帶給主人。
func (b *companion) catchUp(now time.Time) {
	if u, ok := b.crew.passedOn(b.charName, now); ok {
		b.attend(u.channel, u.text, now)
	}
	if _, visible := b.owner(); !visible {
		return
	}
	b.crew.mu.Lock()
	notes := b.crew.notes
	b.crew.notes = nil
	b.crew.mu.Unlock()
	for _, n := range notes {
		if now.Before(n.until) {
			b.say(jitter(time.Second), n.by+"說 "+n.text)
		}
	}
}

// respond 回答主人：盡量用他說話的頻道，不行就用他聽得到的方式。
func (b *companion) respond(channel byte, text string, now time.Time) {
	switch {
	case channel == channelParty && now.Sub(b.partyAt) < partyFresh, channel == channelWorld && b.level >= worldLevel:
		b.sayAll(jitter(1200*time.Millisecond), text, func(line string) *packet.Writer { return chatPacket(channel, line) })
	default:
		b.tell(jitter(1200*time.Millisecond), text)
	}
}

// tell 對主人說話：看得到他就直接說，不然用隊伍頻道、密語，或在附近時大喊；都不行就請看得到他的隊友轉達。
func (b *companion) tell(after time.Duration, text string) {
	now := time.Now()
	_, visible := b.owner()
	at, known := b.crew.whereabouts(now)
	switch {
	case visible:
		b.sayAll(after, text, func(line string) *packet.Writer { return chatPacket(channelNormal, line) })
	case now.Sub(b.partyAt) < partyFresh && b.crew.partied(now):
		b.sayAll(after, text, func(line string) *packet.Writer { return chatPacket(channelParty, line) })
	case b.level >= whisperLevel:
		b.sayAll(after, text, func(line string) *packet.Writer { return whisper(b.crew.cfg.owner, line) })
	case known && at.mapID == b.mapID && b.at.distance(at.at) < shoutRange-5:
		b.sayAll(after, text, func(line string) *packet.Writer { return chatPacket(channelShout, line) })
	default:
		b.crew.mu.Lock()
		defer b.crew.mu.Unlock()
		b.crew.notes = append(b.crew.notes, note{b.charName, strings.ReplaceAll(text, "\n", " "), now.Add(15 * time.Second)})
	}
}

// sayAll 把好幾句話隔一段時間送出，免得被當成洗頻。
func (b *companion) sayAll(after time.Duration, text string, wrap func(string) *packet.Writer) {
	for line := range strings.SplitSeq(text, "\n") {
		b.later(after, wrap(line))
		after += linePause
	}
}

// classNicks 是玩家對職業的叫法。
var classNicks = map[string]int{
	"王族": 0, "王子": 0, "公主": 0, "騎士": classKnight, "妖精": classElf, "法師": classWizard, "補師": classWizard,
	"黑暗妖精": classDarkElf, "黑妖": classDarkElf, "龍騎士": classDragonKnight, "龍騎": classDragonKnight, "幻術師": classIllusionist, "幻術": classIllusionist,
}

// classCalled 認出「法師 補我」這種叫職業的說法；沒有時 class 是 -1，rest 是原本的話。
func (h *handbook) classCalled(text string) (class int, rest string) {
	s := plain(text)
	best := ""
	for nick := range classNicks {
		if strings.HasPrefix(s, nick) && len(nick) > len(best) {
			best = nick
		}
	}
	if best == "" {
		return -1, text
	}
	rest = strings.TrimPrefix(s, best)
	if _, ok := h.understand(rest); !ok {
		return -1, text // 後面不是命令，只是在聊那個職業
	}
	return classNicks[best], rest
}

// hearWhisper 收到密語。只有主人的命令有效，別人的密語簡單回答。
func (b *companion) hearWhisper(name, text string) {
	answer := func(line string) {
		b.sayAll(jitter(1500*time.Millisecond), line, func(line string) *packet.Writer { return whisper(name, line) })
	}
	switch {
	case b.crew.member(name) != nil:
	case name != b.crew.cfg.owner:
		answer(cmp.Or(b.explain(text, time.Now()), b.reply(text, true)))
	case hasAny(plain(text), "大家", "你們", "所有人", "全員", "各位") && len(b.crew.book.plan(text)) > 0: // 要大家做的事，幫他轉告
		now := time.Now()
		b.crew.overhear(utterance{channel: channelTell, text: text, at: now}, b.charName)
		b.attend(channelTell, text, now)
	default:
		b.listen(text, true, answer)
	}
}

// listen 處理主人的話：命令每個人都照做，但只有一兩個出聲；問題與閒聊只由離他最近的回答。
func (b *companion) listen(text string, personal bool, answer func(string)) {
	now := time.Now()
	b.hearing = text
	if line, settled := b.settle(text, now); settled {
		if line != "" {
			answer(line)
		}
		return
	}
	b.serving = true
	defer func() { b.serving = false }()
	text = b.resolve(text, now)
	line, limit := "", 1
	steps := b.crew.book.plan(text)
	if req, ok := b.toFacility(text, now); ok {
		steps = []request{req}
	} else if req, ok := b.singled(text); ok {
		steps = []request{req}
	}
	if len(steps) > 0 {
		if !personal && b.outOfReach(steps[0], now) {
			if !inSight(steps[0].order) || b.attended(now) {
				return
			}
			steps = []request{{order: orderFollow}} // 他身邊沒有人，大家都過去
		}
		line, limit = b.obey(steps[0], personal, now), 2
		if len(steps) > 1 {
			b.queue, b.queueBy = steps[1:], now.Add(wantsFor)
		}
	} else if mine, _ := b.elect("回答", personal, now, b.closeness(now)); mine {
		line = cmp.Or(b.suggest(text, now), b.explain(text, now), b.reply(text, personal))
	}
	if line != "" && (personal || b.crew.claim("ack:"+line, 1, now) && b.crew.claim("say:"+text, limit, now)) { // 不要兩個人說一樣的話
		answer(line)
	}
}

// closeness 給離主人近的機器人高分，他面前那一個最優先。
func (b *companion) closeness(now time.Time) func(post) float64 {
	at, known := b.crew.whereabouts(now)
	owner, visible := b.owner()
	return func(p post) float64 {
		switch {
		case !known || p.mapID != at.mapID:
			return 1
		case visible && p.at == owner.at.step(owner.heading):
			return 1000
		}
		return 500 - float64(min(p.at.distance(at.at), 400))
	}
}

// suggest 聽主人說到自己的打算或缺什麼時，主動提議幫忙；沒有可以幫的時候是空字串。
func (b *companion) suggest(text string, now time.Time) string {
	if b.crew.book == nil {
		return ""
	}
	s := plain(text)
	if level, ok := selfLevel(text); ok {
		b.crew.learnLevel(level)
		if !asking(text) {
			return fmt.Sprintf("%d 級喔 ", level) + b.counsel(b.reward, expOf, now)
		}
	}
	if level := b.crew.about().level; level > 0 && hasAny(s, "我升級了", "我升了") {
		b.crew.learnLevel(level + 1)
		return fmt.Sprintf(pick([]string{"恭喜 %d 級了", "哇 %d 級了 厲害"}), level+1)
	}
	if !hasAny(s, "你", "誰", "大家", "沒事") {
		for _, need := range []struct {
			words []string
			item  int32
			name  string
			line  string
		}{
			{[]string{"沒水", "缺水", "水喝完", "水用完", "水沒了", "水不夠"}, healPotionID, "治癒藥水", "我還有水 要分你嗎"},
			{[]string{"沒錢", "好窮", "缺錢", "錢不夠"}, adenaID, "金幣", "我分你一點錢 要嗎"},
			{[]string{"沒箭", "缺箭", "箭沒了", "箭用完", "箭不夠"}, arrowID, "箭", "我這裡有箭 要嗎"},
		} {
			if !hasAny(s, need.words...) {
				continue
			}
			for _, p := range b.crew.roll() {
				if p.stock[need.item] > 0 || need.item == healPotionID && waterOf(p) > 0 {
					return b.offer(need.line, request{order: orderGive, item: need.item, name: need.name}, true, now)
				}
			}
			return "我們也沒有 要不要先回村補"
		}
	}
	if hasAny(s, "無聊", "要幹嘛", "要做什麼", "去哪玩", "要去哪") {
		return cmp.Or(b.invite(now), pick([]string{"那我們去練功吧 說 帶我去練功 我帶路", "跟我說 帶我去賺錢 我找地方給你打"}))
	}
	req, _ := b.crew.book.understand(text)
	if req.who != byOwner {
		return ""
	}
	req.who = leading
	switch req.order {
	case orderHunt:
		kinds := b.crew.book.kinds(req.foes)
		if at, ok := b.haunt(kinds, now); ok {
			return b.offer(fmt.Sprintf("%s在%s 要我帶路嗎", b.commonest(kinds).Name, b.crew.book.placeName(at)), req, true, now)
		}
	case orderGo:
		if _, ok := b.tripTo(req.place, 3, whyOrder, now); ok {
			return b.offer(fmt.Sprintf("%s我知道怎麼走 要我帶路嗎", req.name), req, true, now)
		}
		req.order, req.who = orderFollow, byBot
		return b.offer("要我們跟你去嗎", req, true, now)
	}
	return ""
}

// reply 依關鍵字回答閒聊；聽不懂的問題老實說不知道。
func (b *companion) reply(text string, personal bool) string {
	s := plain(text)
	if line := smallTalk(s); line != "" {
		return line
	}
	switch {
	case s == "":
		return "怎麼了"
	case asking(text):
		return pick(linesPuzzled)
	case utf8.RuneCountInString(s) < 3 && !personal:
		return ""
	case hasAny(s, wanting...):
		return pick(linesUnclear)
	}
	return pick(linesOther)
}

// smallTalk 依關鍵字接話，沒有合適的時是空字串。
func smallTalk(s string) string {
	for _, r := range replies {
		if hasAny(s, r.keys...) {
			return pick(r.lines)
		}
	}
	return ""
}

// ---------- 提議 ----------

// offer 是機器人對主人的提議，等主人說好或不好。
type offer struct {
	by    string
	all   bool // 主人答應時大家一起做，不只提議的那個
	req   request
	until time.Time
	said  string // 主人的回答；每個機器人各自聽到一次，所以先留著
}

// offer 對主人提議一件事，回傳要說的話；他答應就照做。
func (b *companion) offer(line string, req request, all bool, now time.Time) string {
	b.crew.mu.Lock()
	defer b.crew.mu.Unlock()
	b.crew.offer = offer{by: b.charName, all: all, req: req, until: now.Add(offerFor)}
	return line
}

// settle 處理主人對提議的回答；settled 是 false 代表這句話不是在回答。
func (b *companion) settle(text string, now time.Time) (line string, settled bool) {
	yes, ok := consent(text)
	if !ok {
		return "", false
	}
	b.crew.mu.Lock()
	o := &b.crew.offer
	if now.After(o.until) || o.said != "" && o.said != text {
		b.crew.mu.Unlock()
		return "", false
	}
	if o.said == "" {
		o.said, o.until = text, now.Add(3*time.Second)
	}
	by, all, req := o.by, o.all, o.req
	b.crew.mu.Unlock()
	mine := by == b.charName
	switch {
	case !yes && mine:
		return pick([]string{"好吧", "那算了", "下次再說"}), true
	case !yes, !mine && !all:
		return "", true
	case req.order == orderGive && all:
		return b.obey(req, false, now), true // 誰最多就由誰給
	case mine:
		return b.obey(req, true, now), true
	case req.who == leading:
		req.who = joining // 提議的那個帶路，其他人跟著主人
	}
	b.obey(req, false, now)
	return "", true
}

// invite 邀主人一起去打適合的怪物；不適合現在邀的時候是空字串。
func (b *companion) invite(now time.Time) string {
	if b.crew.book == nil || !b.crew.claimFor("invite", 1, now, inviteGap) {
		return ""
	}
	trip, t, ok := b.outing(b.reward, now)
	if !ok {
		return ""
	}
	line := fmt.Sprintf(pick([]string{"要不要去%s打%s", "想不想去%s打%s 我帶路"}), b.crew.book.placeName(trip.place), t.Name)
	return b.offer(line, request{order: orderHunt, name: t.Name, foes: map[int32]bool{t.NpcID: true}, who: leading}, true, now)
}

const (
	askTrade      = 252
	askRevive     = 321
	askRevivePlus = 322
	askJoinClan   = 97
	askChatParty  = 951
	askParty      = 953
	askAutoParty  = 954
)

// answer 回答詢問視窗：主人的組隊與交易、隊友的組隊與入盟、任何人的復活都答應；困住時盟主的呼喚、
// 付得起的找回經驗也答應，其他一律拒絕。
func (b *companion) answer(question uint16, from string) {
	fromOwner := from == b.crew.cfg.owner
	yes := false
	switch question {
	case askRevive, askRevivePlus:
		yes = true
	case askTrade:
		yes = fromOwner || b.hosting && b.crew.member(from) != nil // 隊友拿錢來給自己創盟
	case askJoinClan:
		yes = fromOwner || b.crew.member(from) != nil && !b.crew.filled(b.clan) // 同時好幾個人申請時不能超收
	case askCallClan: // 視窗裡沒有說是誰叫的；困住了，或跟著主人時才去
		yes = time.Since(b.stayed) < hailAlive || b.mode == modeFollow
	case askReclaim:
		yes = b.atone(from, time.Now())
	case askChatParty:
		yes = fromOwner
	case askParty, askAutoParty:
		yes = fromOwner || b.crew.member(from) != nil
		if fromOwner {
			b.mode = modeFollow
			if b.crew.claim("joined", 2, time.Now()) {
				b.later(3*time.Second, chatPacket(channelParty, pick([]string{"出發吧", "請多指教", "要去哪"})))
			}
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

// commonNicks 是不能當成暱稱的前兩個字，「不想去」不是在叫「不想上班」。
var commonNicks = []string{"不想"}

// calling 是一句話點名的機器人，與拿掉名字之後的話。
type calling struct {
	names []string
	rest  string
}

// mostCalls 是最多記住幾句話叫了誰。
const mostCalls = 200

// callbook 記住說過的話叫了誰：旁邊的人都聽得到，不用每個人都從頭找一次。
// 它有自己的鎖，名單很長時也不會讓做別的事的人等。
type callbook struct {
	mu       sync.Mutex
	turnover int64    // 名單改到第幾次時找的
	members  []string // 名字長的在前面，「小麥」才不會先配到「小麥茶」
	heard    map[string]calling
}

// called 找出這句話點名了哪些機器人，以及拿掉名字之後的話；只叫前兩個字也算，「除了阿橘以外」則是叫其他人。
func (c *crew) called(text string) (names []string, rest string) {
	k := &c.calls
	k.mu.Lock()
	defer k.mu.Unlock()
	if v := c.turnover.Load(); v != k.turnover || k.heard == nil {
		c.mu.Lock()
		k.members = slices.Collect(maps.Keys(c.members))
		c.mu.Unlock()
		slices.SortFunc(k.members, func(p, q string) int { return cmp.Or(cmp.Compare(len(q), len(p)), cmp.Compare(p, q)) })
		k.turnover, k.heard = v, map[string]calling{}
	}
	was, ok := k.heard[text]
	if !ok {
		was.names, was.rest = calledIn(k.members, text)
		if len(k.heard) >= mostCalls {
			clear(k.heard)
		}
		k.heard[text] = was
	}
	return slices.Clone(was.names), was.rest
}

// calledIn 從 members 裡找出這句話點名的人。
func calledIn(members []string, text string) (names []string, rest string) {
	rest = text
	for _, m := range members {
		if strings.Contains(rest, m) {
			names, rest = append(names, m), strings.Replace(rest, m, "", 1)
		}
	}
	cut := rest
	for _, m := range members {
		nick := string([]rune(m)[:min(len([]rune(m)), 2)])
		if slices.Contains(names, m) || nick == m || slices.Contains(commonNicks, nick) || !strings.Contains(rest, nick) {
			continue
		}
		names, cut = append(names, m), strings.Replace(cut, nick, "", 1)
	}
	if rest = cut; len(names) == 0 {
		return nil, text
	}
	if hasAny(rest, "除了", "以外", "之外") {
		called := names
		names = slices.DeleteFunc(slices.Clone(members), func(m string) bool { return slices.Contains(called, m) })
		rest = strings.NewReplacer("除了", "", "以外", "", "之外", "", "的都", "", "其他人", "", "其他", "", "都", "").Replace(rest)
	}
	if len(names) > 1 {
		rest = trim(rest, []string{" ", "、", "，", ","}, nil)
		if !hasAny(rest, "跟我", "跟著", "跟上", "跟來", "跟緊", "跟隨") { // 名字中間的「跟」
			rest = trim(rest, []string{" ", "跟", "和", "與", "還有"}, nil)
		}
	}
	return names, rest
}
