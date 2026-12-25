package main

import (
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/l1jgo/server/internal/data"
)

// ============================================================
// 聽懂主人的話：把一句口語變成一個命令。
// 只看文字與遊戲資料，不需要連線，方便測試。
// ============================================================

type order int

const (
	orderFollow  order = iota // 跟著主人
	orderStay                 // 留在原地
	orderFree                 // 自由活動
	orderCease                // 不要打
	orderAttack               // 打主人正在打的，或主人面前的怪物
	orderClear                // 把附近的怪物清掉
	orderRetreat              // 先撤
	orderHeal                 // 補主人
	orderBuff                 // 替主人上輔助魔法
	orderRevive               // 救主人
	orderSupply               // 去補給
	orderHome                 // 用卷軸回村
	orderReport               // 報告狀況
	orderEmote                // 做動作
	orderParty                // 組隊
	orderLeave                // 離開隊伍
	orderCancel               // 取消剛才交代的事
	orderSpread               // 站開一點
	orderHelp                 // 說明聽得懂什麼
	orderPick                 // 撿地上的東西
	orderYield                // 主人要自己打，不要搶
	orderCure                 // 替主人解毒
	orderTrain                // 帶主人去適合的地方練功
	orderEarn                 // 帶主人去賺錢
	orderHush                 // 不要一直說話
	lastPhrase                // 以上都是固定的說法，以下要有對象

	orderGive  // 給主人東西
	orderBuy   // 幫主人買東西
	orderHunt  // 去打某種怪物
	orderAvoid // 不要打某種怪物
	orderGo    // 去某個地方
	orderJoin  // 到主人說的地方找他
	orderCast  // 放某個魔法
)

// request 是聽懂的一個命令。
type request struct {
	order order
	name  string         // 怪物、道具、魔法或地方的名稱，回答時用
	foes  map[int32]bool // 要打或不要打的怪物
	item  int32          // 道具編號
	count int32          // 要幾個，0 代表沒說
	skill int32
	place place
	stay  bool   // 到了之後在那裡等；叫人等的時候代表就在這裡等
	who   intent // 誰要去
	said  string // 主人用的說法，只有固定的命令才有
}

// intent 是一句話裡這件事由誰來做。
type intent int

const (
	byBot    intent = iota // 叫機器人去做
	leading                // 要機器人帶著他一起去
	joining                // 要機器人跟著他去
	byOwner                // 主人說自己的打算
	recounts               // 只是說正在做或發生過的事
)

// phrases 是每個命令的說法。整句最長的那個說法算數，所以「不要跟我」不會變成「跟我」。
var phrases = map[order][]string{
	orderFollow: {"跟我走", "跟我來", "跟著我", "跟著", "跟上", "跟緊", "跟過來", "跟我", "跟", "過來", "來", "來我這", "來找我", "來這", "來這裡", "來這邊", "來我旁邊", "來我身邊",
		"集合", "走", "走走", "出發", "上路", "回來", "靠過來", "靠近", "靠近我", "歸隊", "跟隊", "不要亂跑", "別亂跑", "保護我", "護送我", "罩我", "顧我", "陪我", "陪我玩", "跟好", "站過來", "跟我去練功", "跟我去打怪",
		"不要離我太遠", "別離我太遠", "不要離太遠", "別離太遠", "不要跑太遠", "別跑太遠", "不要離開我", "別離開我", "follow", "come"},
	orderStay: {"等我", "等", "等等", "等一下", "先等", "別動", "不要動", "停", "停下", "停下來", "站住", "站著", "不要跟", "別跟", "不用跟", "不要跟我", "不要跟著我", "別跟著我", "不要跟著",
		"在這等", "在這裡等", "在這邊等", "在原地等", "原地等", "留在這", "留在這裡", "待在這", "待在這裡", "待在原地", "原地待命", "待命", "守在這", "守在這裡", "不要走", "別走", "別過來", "不要過來",
		"stay", "wait"},
	orderFree: {"自由活動", "自由", "解散", "去玩", "去練功", "練功", "自己練", "自己去", "自己玩", "自己打", "各自", "去打怪", "去練等", "練等", "不用管我", "別管我", "去忙", "散會", "走開", "閃開", "別煩我",
		"不要煩我", "自己去練功", "自己去打怪", "自己行動", "自由行動", "自己找怪打", "去逛逛", "去晃晃"},
	orderCease: {"停手", "住手", "收手", "停火", "不要打", "別打", "先別打", "先不要打", "不要再打", "別再打", "不要攻擊", "別攻擊", "停止攻擊", "不要開怪", "別開怪", "不要拉怪", "別拉怪", "不要引怪", "別引怪",
		"不要動手", "別動手", "不要亂打", "別亂打", "不要打了", "先停手", "停止", "冷靜"},
	orderAttack: {"打他", "打牠", "打它", "打這隻", "打那隻", "先打這隻", "先打那隻", "攻擊", "攻擊牠", "攻擊他", "開打", "開怪", "開殺", "上", "殺", "打", "衝", "集火", "一起打", "打死牠", "打死他",
		"殺了牠", "殺了他", "殺牠", "殺他", "幫我打", "幫我殺", "幫忙打", "可以打", "不要停", "別停", "繼續", "給牠死", "幹掉牠", "幹掉他", "動手", "幫我", "幫忙", "過來幫忙", "來幫忙", "來幫我",
		"再打", "再打一次", "再來", "再來一次", "再一次", "打前面這隻", "打前面那隻", "打我前面這隻", "打面前這隻", "打我面前這隻", "打眼前這隻", "殺這隻", "殺那隻", "打我這隻", "打我的這隻",
		"有怪", "怪來了", "有怪來了", "有怪過來", "怪過來了", "後面有怪", "前面有怪", "旁邊有怪", "有怪在打我", "怪在打我", "我被打", "我被圍", "被圍攻", "attack"},
	orderClear: {"清怪", "打怪", "清掉", "清光", "清場", "把怪清掉", "把附近的怪清掉", "附近的怪打掉", "打光", "全部打掉", "殺光", "把怪殺光", "在這練", "在這裡練", "在這練功", "在這裡練功", "在這邊練",
		"在這打怪", "在這裡打怪", "就在這練", "這裡練", "繼續打", "繼續打怪", "繼續清", "繼續練", "繼續殺", "可以打了", "可以開打", "可以動手"},
	orderRetreat: {"撤退", "撤", "快跑", "快逃", "逃", "跑", "閃人", "閃", "先撤", "後退", "退後", "退", "離開這裡", "快閃", "快走", "先閃", "跑啊", "落跑"},
	orderHeal: {"補我", "補血", "幫我補", "幫我補血", "加血", "幫我加血", "治療我", "治療", "奶我", "奶一口", "補一口", "補", "給我補", "快死", "沒血", "快掛", "要死", "要掛", "我快死", "我沒血", "血快沒",
		"快補我", "缺血", "幫我回血", "快不行了", "撐不住", "heal"},
	orderBuff: {"上狀態", "加狀態", "給我狀態", "補狀態", "幫我上狀態", "幫我加狀態", "上輔助", "加輔助", "幫我加輔助", "加持", "幫我加持", "上buff", "加buff", "給我buff", "幫我上buff", "幫我加buff", "buff",
		"加防", "上防", "加攻", "上攻", "幫我加防", "幫我加攻", "加防禦", "加攻擊"},
	orderRevive: {"復活我", "救我", "拉我", "幫我復活", "把我復活", "復活", "救命", "快來救我", "過來救我"},
	orderSupply: {"補給", "去補給", "買水", "去買水", "去補水", "補貨", "去買東西", "買東西", "補水", "去賣東西", "賣東西", "去賣裝備", "賣裝備", "去補貨", "去買裝備", "買裝備", "去換裝備", "換裝備"},
	orderHome:   {"回村", "回城", "回家", "回村莊", "回村子", "飛回去", "先回村", "回去", "先回去"},
	orderReport: {"報告", "狀態", "狀況", "回報", "報數", "報告狀況", "回報狀況", "report"},
	orderEmote:  {"敬禮", "跳舞", "歡呼", "鞠躬", "打招呼", "揮手"},
	orderParty: {"組隊", "組我", "組起來", "組一組", "揪隊", "揪團", "開隊", "加我隊伍", "邀我", "拉我進隊", "進隊", "來組隊", "一起組隊",
		"我們組隊", "組團"},
	orderLeave:  {"離隊", "退隊", "退組", "解散隊伍", "離開隊伍", "退出隊伍"},
	orderCancel: {"算了", "不用", "取消", "不買", "別買", "不打", "別去", "不要去", "不去", "當我沒說", "沒事", "不要買", "不用買"},
	orderSpread: {"散開", "站開", "站遠", "不要擠", "別擠", "不要黏", "離遠", "站後面", "不要擋路", "別擋路", "不要擋", "擋到我"},
	orderHelp:   {"說明", "指令", "命令", "help", "會做什麼", "能做什麼", "可以做什麼", "會幹嘛", "能幹嘛", "怎麼叫你", "聽得懂什麼", "有什麼功能", "有哪些指令", "怎麼用"},
	orderPick: {"撿", "撿東西", "撿起來", "去撿", "撿一撿", "東西撿起來", "把東西撿起來", "地上的撿起來", "撿裝備", "幫我撿", "幫忙撿", "撿錢", "錢撿起來", "撿地上的東西", "地上的東西撿起來", "把地上的東西撿起來",
		"東西撿一撿", "地上的東西撿一撿", "去撿東西", "幫我撿東西"},
	orderYield: {"讓給我", "這隻讓給我", "這隻給我", "這隻我來", "這隻我打", "這隻我自己來", "我自己來", "我自己打", "我來打", "我來就好", "讓我打", "讓我來", "不要搶我的怪", "別搶我的怪", "不要搶怪", "別搶怪", "不要搶", "別搶",
		"不要打我的怪", "別打我的怪"},
	orderCure: {"解毒", "幫我解毒", "中毒", "我中毒", "幫我解", "解一下毒"},
	orderTrain: {"帶我練", "帶我練功", "帶我去練功", "帶我練等", "帶我去練等", "帶我去練", "帶我升級", "帶我去升級", "帶我衝等", "帶我去衝等", "帶我打怪", "帶我去打怪", "帶我去好練的地方", "帶我去練功的地方", "帶路去練功",
		"我們去練功", "我們去練等", "我們去打怪", "我們練功", "一起練功", "一起去練功", "一起練等", "一起去練等", "一起打怪", "一起去打怪", "陪我練功", "陪我練等", "陪我打怪", "陪我去練功", "陪我去打怪",
		"走去練功", "走去打怪", "走吧去練功", "走吧去打怪", "找地方練功", "找個地方練功", "找地方打怪", "幫我練等", "幫我升級"},
	orderEarn: {"帶我賺錢", "帶我去賺錢", "帶我打錢", "帶我去打錢", "我們去賺錢", "我們去打錢", "一起賺錢", "一起去賺錢", "一起打錢", "一起去打錢", "找地方賺錢", "找地方打錢", "陪我打錢", "陪我賺錢"},
	orderHush: {"安靜", "閉嘴", "不要吵", "別吵", "吵死", "好吵", "不要講話", "別講話", "不要說話", "別說話", "少說話", "不要一直講話", "不要一直說話", "話太多", "話好多"},
}

var (
	// openers 與 closers 是去掉也不影響意思的話。
	openers = []string{"請", "麻煩", "拜託", "可不可以", "可以", "能不能", "能", "大家", "全部", "全員", "各位", "所有人", "你們", "你", "那", "欸", "誒", "喂", "嘿", "好啦", "好了", "先",
		"快點", "趕快", "趕緊", "快", "我們", "我要你", "通通", "都", "現在", "ㄟ", "等等", "幫忙", "繼續", "還是"}
	closers = []string{"吧", "啦", "喔", "哦", "噢", "耶", "呀", "啊", "阿", "嘛", "囉", "嘍", "了", "欸", "誒", "齁", "哈", "好嗎", "好不好", "可以嗎", "可不可以", "行嗎", "一下", "謝謝", "感謝", "拜託",
		"快點", "趕快", "快", "一起", "好了", "先", "哩", "咧", "吼", "啊啊", "拉", "喇", "ㄅ", "八", "一點", "一點點", "點"}
	denials = []string{"不要", "別", "不用", "不必", "不可以", "不准", "不", "沒", "少", "不想", "不要去", "別去", "不要再", "別再", "先不要", "先別"}

	// fillers 是夾在中間也不影響意思的字：「幫我上個狀態」就是「幫我上狀態」。
	fillers = strings.NewReplacer("一下下", "", "一下", "", "一個", "", "個", "", "一點", "")

	// asides 接在「跟我」後面時，說的不是要人跟著走。
	asides = []string{"說", "講", "聊", "比", "去練功", "去打怪", "借", "要", "換", "玩", "分", "搶", "道", "一樣", "無關", "有什麼", "無", "朋友"}

	// alone 是單獨說才算的說法：「幫我」是要人幫忙打，「幫我變身」就不是。
	alone = []string{"幫我", "幫忙", "來幫我"}

	// putOff 接在「等等」後面時，說的是晚一點的事，不是叫人站著等。
	putOff = []string{"再", "我們", "要", "會", "級", "於", "去"}

	variants = strings.NewReplacer("痴", "癡", "妳", "你", "您", "你", "着", "著", "裏", "裡", "这", "這", "们", "們", "来", "來", "给", "給", "卷", "捲", "臺", "台", "吗", "嗎", "么", "麼")
)

// plain 去掉標點、空白與大小寫的差別，全形改成半形。
func plain(text string) string {
	return variants.Replace(strings.Map(func(r rune) rune {
		if r >= '！' && r <= '～' {
			r -= '！' - '!'
		}
		if unicode.IsSpace(r) || unicode.IsPunct(r) || unicode.IsSymbol(r) {
			return -1
		}
		return unicode.ToLower(r)
	}, text))
}

// trim 反覆去掉前後的客套與語助詞，不會去到什麼都不剩。
func trim(s string, front, back []string) string {
	for {
		before := s
		for _, w := range front {
			if rest, ok := strings.CutPrefix(s, w); ok && rest != "" {
				s = rest
			}
		}
		for _, w := range back {
			if rest, ok := strings.CutSuffix(s, w); ok && rest != "" {
				s = rest
			}
		}
		if s == before {
			return s
		}
	}
}

// core 是一句話去掉客套與語助詞之後的意思。
func core(text string) string { return trim(plain(text), openers, closers) }

// asking 判斷是不是問句。客氣的請求（可以補血嗎）由 parseOrder 另外處理。
func asking(text string) bool {
	if strings.ContainsAny(text, "?？") {
		return true
	}
	return hasAny(plain(text), "嗎", "什麼", "啥", "哪", "誰", "幾", "多少", "怎麼", "怎樣", "為何", "是不是", "有沒有", "會不會", "要不要", "能不能", "多久", "多遠", "呢")
}

func hasAny(text string, words ...string) bool {
	return slices.ContainsFunc(words, func(w string) bool { return strings.Contains(text, w) })
}

// denied 判斷前面是不是「不要、別」之類的話。
func denied(before string) bool {
	return !strings.HasSuffix(before, "要不要") && slices.ContainsFunc(denials, func(w string) bool { return strings.HasSuffix(before, w) })
}

// parseOrder 認出沒有指定對象的命令。整句幾乎就是命令才算，聊天提到同樣的字不會誤觸。
// 一樣長的說法出現兩個時，後面的才是要做的事：「過來補血」是要補血。
func parseOrder(text string) (o order, said string, ok bool) {
	const slack = 3 // 命令以外最多幾個字
	question := asking(text)
	best, phrase, bestLen, bestAt := order(0), "", 0, 0
	for _, s := range []string{plain(text), core(text), core(fillers.Replace(plain(text)))} {
		s = squeeze(s)
		for o := range lastPhrase {
			for _, w := range phrases[o] {
				before, after, found := strings.Cut(s, w)
				length, at, rest := utf8.RuneCountInString(w), len(before), before+after
				switch {
				case !found || length < bestLen || length == bestLen && at <= bestAt && bestLen > 0 || denied(before):
				case rest != "" && (length == 1 || utf8.RuneCountInString(rest) > slack || slices.Contains(alone, w)):
				case hasAny(w, "跟", "陪") && startsWith(strings.TrimPrefix(after, "我"), asides):
				case hasAny(w, "等等", "等一下") && startsWith(after, putOff):
				case o == orderFollow && (hasAny(before, "怪", "有人", "他們") || strings.HasSuffix(before, "牠")): // 說的是別人過來了
				case (ownPlan(o) || o == orderFollow && !strings.Contains(w, "我")) && strings.Contains(before, "我") && !hasAny(before, "幫我", "我們", "替我"): // 主人說自己要去
				case question && o != orderHelp && (!polite(o, w) || hasAny(rest, "會", "在", "有", "是", "誰", "哪", "幾", "怎", "什", "啥", "多", "你")):
				default:
					best, phrase, bestLen, bestAt = o, w, length, at
				}
			}
		}
	}
	return best, phrase, bestLen > 0
}

func startsWith(s string, words []string) bool {
	return slices.ContainsFunc(words, func(w string) bool { return strings.HasPrefix(s, w) })
}

// ownPlan 是主人也會拿來說自己打算的事：「我要回村」不是叫機器人回村。
func ownPlan(o order) bool { return o == orderSupply || o == orderHome || o == orderFree }

// polite 是會用問句來拜託的命令，例如「可以補血嗎」；「可以打嗎」則是真的在問。
func polite(o order, phrase string) bool {
	switch o {
	case orderFollow, orderHeal, orderBuff, orderRevive, orderParty, orderCure, orderTrain, orderEarn, orderPick:
		return true
	case orderAttack:
		return strings.HasPrefix(phrase, "幫") || strings.Contains(phrase, "來幫")
	}
	return false
}

// squeeze 把重複的字併成一個：「走走走」就是「走」。兩個字的疊字留著，免得把「等等」之類的詞弄壞。
func squeeze(s string) string {
	runes := []rune(s)
	if len(runes) > 2 && !slices.ContainsFunc(runes, func(r rune) bool { return r != runes[0] }) {
		return string(runes[0])
	}
	return s
}

// ---------- 回答提議 ----------

var (
	yesWords = []string{"好", "好的", "好好", "要", "可以", "ok", "okay", "行", "沒問題", "嗯", "嗯嗯", "恩", "恩恩", "是", "對", "當然", "yes", "y", "走", "去", "來", "衝", "出發", "帶路", "帶我去", "一起去", "我要",
		"想", "想去", "都可以", "都好", "隨便", "麻煩你", "麻煩", "讚", "同意", "給我", "買", "組", "打", "上", "幫我", "拜託", "謝謝", "1"}
	noWords = []string{"不要", "不用", "不", "不好", "不行", "先不要", "先不用", "沒興趣", "no", "n", "算了", "下次", "改天", "等等", "等一下", "晚點", "沒空", "不想", "不去", "免", "不必", "還不用", "2"}
)

// consent 認出主人在答應或拒絕；ok 是 false 代表這句話不是在回答。
func consent(text string) (yes, ok bool) {
	s := plain(text)
	for _, t := range []string{s, trim(s, nil, closers), trim(s, []string{"那", "先", "就"}, closers)} {
		t = squeeze(t)
		if slices.Contains(yesWords, t) {
			return true, true
		}
		if slices.Contains(noWords, t) {
			return false, true
		}
	}
	for _, w := range []string{"好啊", "好喔", "好的", "好", "可以啊", "可以", "ok", "嗯"} { // 「好 帶路」
		if rest, found := strings.CutPrefix(s, w); found && rest != "" {
			yes, ok = consent(rest)
			return yes, yes && ok
		}
	}
	return false, false
}

// ---------- 有指定對象的命令 ----------

// itemNicks 是玩家對常用道具的叫法。
var itemNicks = map[string]int32{
	"錢": adenaID, "金幣": adenaID, "天幣": adenaID,
	"水": healPotionID, "藥水": healPotionID, "紅水": healPotionID, "紅藥水": healPotionID, "小紅": healPotionID, "補血藥水": healPotionID, "治癒藥水": healPotionID,
	"橙水": strongPotionID, "橘水": strongPotionID, "強紅": strongPotionID, "強力藥水": strongPotionID, "大紅": strongPotionID, "強力治癒藥水": strongPotionID,
	"白水": 40012, "終水": 40012, "終極藥水": 40012,
	"綠水": hastePotionID, "加速水": hastePotionID, "加速藥水": hastePotionID, "強綠": 40018, "強力綠水": 40018,
	"勇水": bravePotionID, "藍水": 40015, "魔水": 40015, "慎水": 40016, "慎重藥水": 40016,
	"武捲": weaponScrollID, "武器捲": weaponScrollID, "武器捲軸": weaponScrollID, "對武": weaponScrollID,
	"防捲": armorScrollID, "防具捲": armorScrollID, "盔甲捲": armorScrollID, "防具捲軸": armorScrollID, "對盔": armorScrollID,
	"回捲": homeScrollID, "回家捲": homeScrollID, "回家捲軸": homeScrollID, "回村捲": homeScrollID, "回村捲軸": homeScrollID,
	"瞬捲": teleportScrollID, "瞬移捲": teleportScrollID, "瞬移捲軸": teleportScrollID, "飛捲": teleportScrollID,
	"變捲": 40088, "變身捲": 40088, "變身捲軸": 40088, "變形捲": 40088, "復捲": reviveScrollID, "復活捲": reviveScrollID, "復活捲軸": reviveScrollID, "鑑捲": 40126, "鑑定捲": 40126, "鑑定捲軸": 40126, "箭": arrowID,
}

const reviveScrollID = 40089

// placeNicks 是玩家對地方的叫法。
var placeNicks = map[string]string{
	"說島": "說話之島", "古魯丁": "古魯丁村莊", "古魯": "古魯丁村莊", "銀騎士": "銀騎士村莊", "銀騎": "銀騎士村莊", "騎村": "銀騎士村莊", "燃柳": "燃柳村莊", "風木": "風木村莊", "肯特": "肯特村莊",
	"奇岩": "奇岩村莊", "海音": "海音村莊", "威頓": "威頓村莊", "歐瑞": "歐瑞村莊", "新手村": "隱藏之谷", "螞蟻洞": "巨蟻洞穴", "蟻洞": "巨蟻洞穴",
	"龍谷": "龍之谷地監", "龍之谷": "龍之谷地監", "龍谷地監": "龍之谷地監", "古地": "古魯丁地監", "奇地": "奇岩地監", "海地": "海音地監", "伊娃地監": "海音地監", "說島地監": "說話之島地監", "妖森地監": "妖精森林地監",
	"銀騎地監": "銀騎士地監", "騎士地監": "銀騎士地監", "傲塔": "傲慢之塔",
}

// longest 找出 text 裡最長的那個名稱；一樣長時取先出現的，「水多少錢」問的是水。
func longest[V any](text string, names map[string]V) (name string, value V, ok bool) {
	first := 0
	for n, v := range names {
		i := strings.Index(text, n)
		if i < 0 || n == "" || len(n) < len(name) || len(n) == len(name) && i >= first {
			continue
		}
		name, value, ok, first = n, v, true, i
	}
	return name, value, ok
}

// plan 把一句話拆成要依序做的事：「先去買水再去打狼人」是兩件。
// 整句聽不懂時，再照空白與標點一段一段聽：「在這等我 我去買東西」是要人等。
func (h *handbook) plan(text string) []request {
	joints := strings.NewReplacer("然後", "\n", "接著", "\n", "之後", "\n", "完再", "\n", "後再", "\n", "再去", "\n去", "再回", "\n回", "再打", "\n打", "再幫", "\n幫", "再給", "\n給", "再跟", "\n跟")
	if steps, all := h.each(strings.Split(joints.Replace(plain(text)), "\n")); all && len(steps) > 1 {
		return condense(steps)
	}
	if req, ok := h.understand(text); ok {
		return []request{req}
	}
	steps, _ := h.each(strings.FieldsFunc(text, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsPunct(r) }))
	return condense(steps)
}

// each 一段一段聽；all 代表每一段都聽得懂。
func (h *handbook) each(parts []string) (steps []request, all bool) {
	all = true
	for _, part := range parts {
		if plain(part) == "" {
			continue
		}
		req, ok := h.understand(part)
		if ok {
			steps = append(steps, req)
		}
		all = all && ok
	}
	return steps, all
}

// condense 去掉馬上會被下一件事蓋過的命令：「不用跟我 自己去玩」只要自己去玩。
func condense(steps []request) []request {
	var kept []request
	for i, s := range steps {
		if i+1 < len(steps) && stance(s.order) && (stance(steps[i+1].order) || sendsOff(steps[i+1].order)) {
			continue
		}
		kept = append(kept, s)
	}
	return kept
}

// stance 是決定機器人接下來怎麼行動的命令，新的會蓋過舊的。
func stance(o order) bool {
	switch o {
	case orderFollow, orderStay, orderFree, orderCease, orderAttack, orderClear, orderRetreat, orderYield:
		return true
	}
	return false
}

// sendsOff 是要出發去別的地方的命令。
func sendsOff(o order) bool {
	switch o {
	case orderTrain, orderEarn, orderHunt, orderGo, orderJoin, orderSupply, orderHome:
		return true
	}
	return false
}

// understand 把主人的一句話變成命令；ok 是 false 代表不是命令。
func (h *handbook) understand(text string) (request, bool) {
	s := plain(text)
	if h != nil {
		if req, ok := h.parseGive(s); ok {
			return req, true
		}
		if !asking(strings.TrimSuffix(s, "嗎")) {
			for _, parse := range []func(string) (request, bool){h.parseCast, h.parseHunt, h.parseGo} {
				if req, ok := parse(s); ok {
					return req, req.who != recounts && req.who != byOwner
				}
			}
		}
	}
	o, said, ok := parseOrder(text)
	return request{order: o, said: said, stay: o == orderStay && hasAny(s, "這", "原", "動", "站", "待")}, ok
}

// intentOf 由動詞前面的話判斷是誰要做：「去打狼人」是叫機器人去，「我想打狼人」是主人自己的打算。
func intentOf(before string) intent {
	switch {
	case hasAny(before, "正在", "還在", "我在", "們在", "都在", "剛", "昨天", "之前", "以前", "已經", "他", "她", "牠", "有人", "別人", "如果"):
		return recounts
	case hasAny(before, "跟我", "跟著我", "陪我"):
		return joining
	case hasAny(before, "帶我", "帶路", "帶大家", "帶隊", "我們", "一起"):
		return leading
	case !strings.Contains(before, "我") || hasAny(before, "幫我", "替我", "給我"):
		return byBot
	case hasAny(before, "想", "要", "先", "準備", "打算") || strings.HasSuffix(before, "我"):
		return byOwner
	}
	return recounts
}

// parseGive 認出「給我十瓶水」「幫我買箭」。
func (h *handbook) parseGive(s string) (request, bool) {
	req := request{order: orderGive}
	if hasAny(s, "為什麼", "怎麼", "不給", "沒給", "誰給", "不要給", "別給", "給我看", "我要去", "我要買", "我去", "我先去", "我想買", "我想去") || strings.HasPrefix(s, "我買") {
		return request{}, false
	}
	nick, id := h.itemOf(s)
	if id == 0 {
		req.item, req.name, req.count = adenaID, h.itemName(adenaID), loan(s)
		return req, req.count > 0
	}
	req.count = number(strings.Replace(s, nick, "", 1))
	switch {
	case hasAny(s, "幫我買", "買給我", "替我買", "幫我帶", "幫買", "幫忙買") || strings.Contains(s, "買") && req.count > 0:
		req.order = orderBuy
	case !hasAny(s, "給我", "借我", "分我", "我要", "我想要", "我需要", "來點", "來一點", "跟你要", "給點", "賞我", "借點", "借一點", "借些"):
		return request{}, false
	}
	req.item, req.name = id, h.itemName(id)
	if hasAny(s, "全部", "所有", "通通", "都給我", "全給我") {
		req.count = maxCount
	}
	return req, true
}

const maxCount = 1 << 30

// loan 認出「借我 500」：只說數目沒說東西，指的就是錢；不是在借錢時是 0。
func loan(s string) int32 {
	const least = 100 // 比這個少的，可能是在說幾瓶水
	s = trim(s, openers, append([]string{"元", "塊", "塊錢"}, closers...))
	for _, w := range []string{"借我", "給我", "分我"} {
		amount, ok := strings.CutPrefix(s, w)
		if !ok || strings.ContainsFunc(amount, func(r rune) bool { return numerals[r] == 0 && scales[r] == 0 && r != '零' && (r < '0' || r > '9') }) {
			continue
		}
		if n := number(amount); n >= least {
			return n
		}
	}
	return 0
}

// parseCast 認出「放火球術」「對我用保護罩」。
func (h *handbook) parseCast(s string) (request, bool) {
	name, skill, ok := longest(s, h.spells)
	if !ok {
		return request{}, false
	}
	before, after, _ := strings.Cut(s, name)
	if denied(before) || !hasAny(before, "放", "用", "施", "丟", "開", "上", "給我", "幫我", "加") && s != name || utf8.RuneCountInString(before+after) > 7 {
		return request{}, false
	}
	return request{order: orderCast, name: skill.Name, skill: skill.SkillID, who: intentOf(before)}, true
}

// parseHunt 認出「去打狼人」「不要打妖魔」「帶我去打武捲」。
func (h *handbook) parseHunt(s string) (request, bool) {
	verb := -1
	for _, w := range []string{"打", "殺", "練", "刷", "獵", "清", "找", "解決", "消滅", "farm"} {
		if i := strings.Index(s, w); i >= 0 && (verb < 0 || i < verb) {
			verb = i
		}
	}
	if verb < 0 {
		return request{}, false
	}
	before, after := s[:verb], s[verb:]
	req := request{order: orderHunt, foes: map[int32]bool{}, who: intentOf(before)}
	name, foes, ok := longest(after, h.foeNames)
	if ok {
		for _, t := range foes {
			req.foes[t.NpcID] = true
		}
	} else if nick, item := h.itemOf(after); item != 0 && item != adenaID {
		name = nick
		for _, d := range h.droppers(item) {
			req.foes[d.NpcID] = true
		}
	}
	if len(req.foes) == 0 || utf8.RuneCountInString(strings.Replace(s, name, "", 1)) > 8 || hasAny(s, "得贏", "的贏", "得過", "的過", "得動", "得了", "能打", "敢打") {
		return request{}, false
	}
	req.name = name
	if ok {
		req.name = foes[0].Name
	}
	if denied(before) {
		req.order, req.who = orderAvoid, byBot
	}
	return req, true
}

// parseGo 認出「去奇岩」「帶我去龍之谷地監二樓」「去肯特等我」「我在奇岩」。
func (h *handbook) parseGo(s string) (request, bool) {
	name, at, ok := h.placeNamed(s)
	if !ok {
		return request{}, false
	}
	before, after, _ := strings.Cut(s, name)
	rest := before + after
	if denied(before) || hasAny(before, "不想", "不要", "別", "不用", "不必") || hasAny(rest, "不去", "去過", "回過", "來過") || utf8.RuneCountInString(rest) > 7 {
		return request{}, false
	}
	req := request{order: orderGo, name: h.placeName(at), place: at, who: intentOf(before)}
	switch {
	case hasAny(before, "我在", "我人在", "我到") && !strings.Contains(before, "你") || hasAny(rest, "找我", "來") && !strings.Contains(before, "去"):
		req.order, req.who = orderJoin, byBot
	case hasAny(rest, "等我", "等著", "集合", "會合", "見", "等"):
		req.stay = true
		if req.who == recounts {
			return request{}, false
		}
	case !hasAny(rest, "去", "回", "到", "飛", "前往", "帶路", "出發", "走"):
		return request{}, false
	}
	return req, true
}

// spellNicks 是玩家對魔法的叫法。
var spellNicks = map[string]int32{
	"初治": 1, "中治": 19, "高治": 35, "大補": 35, "火球": 25, "火球術": 25, "極道": 34, "落雷": 34, "冰矛": 50, "光裂": 77, "光裂術": 77, "流星": 74, "吸血": 28, "起死回生": 18, "昇華": 79,
	"加速": 43, "體魄": 42, "通暢": 26, "擬武": 12, "祝武": 48, "鎧護": 21,
}

// spellNames 是會用到的魔法，名稱去掉標點方便比對。
func spellNames(skills []*data.SkillInfo) map[string]*data.SkillInfo {
	names, byID := map[string]*data.SkillInfo{}, map[int32]*data.SkillInfo{}
	for _, s := range skills {
		byID[s.SkillID] = s
		if name := plain(s.Name); utf8.RuneCountInString(name) > 1 {
			names[name] = s
		}
	}
	for nick, id := range spellNicks {
		if s := byID[id]; s != nil {
			names[nick] = s
		}
	}
	return names
}

// ---------- 數字 ----------

var numerals = map[rune]int64{'零': 0, '一': 1, '二': 2, '兩': 2, '三': 3, '四': 4, '五': 5, '六': 6, '七': 7, '八': 8, '九': 9}

var scales = map[rune]int64{'十': 10, '百': 100, '千': 1000, 'k': 1000, '萬': 10000, 'w': 10000}

// number 讀出一句話裡的第一個數目，國字與阿拉伯數字都可以；「一些」「一起」不算，沒有時是 0。
func number(s string) int32 {
	for _, w := range []string{"一些", "一點", "一下", "一起", "一直", "一樣"} {
		s = strings.ReplaceAll(s, w, "")
	}
	total, section, digit := int64(0), int64(0), int64(0)
	scale := int64(1)                           // 最後讀到的單位
	started, typed, tail := false, false, false // tail 代表單位後面有接數字
	for _, r := range s {
		n, isNumeral := numerals[r]
		unit, isScale := scales[r]
		switch {
		case r >= '0' && r <= '9':
			if !typed {
				digit = 0
			}
			digit = min(digit*10+int64(r-'0'), maxCount)
			started, typed, tail = true, true, true
			continue
		case isNumeral:
			if n == 0 {
				scale = 1 // 「一百零五」的五就是五
			}
			digit, started, tail = n, true, n != 0
		case isScale && (started || r != 'k' && r != 'w'):
			if digit == 0 && !tail {
				digit = 1 // 「十瓶」就是一十瓶
			}
			if unit == 10000 {
				total, section = (total+section+digit)*unit, 0
			} else {
				section += digit * unit
			}
			digit, scale, started, tail = 0, unit, true, false
		case started:
			return amount(total+section, digit, scale)
		}
		typed = false
	}
	return amount(total+section, digit, scale)
}

// amount 加上最後的零頭。「一萬五」的五是五千，「兩百五」的五是五十。
func amount(total, digit, scale int64) int32 {
	if scale >= 100 && digit < 10 {
		digit *= scale / 10
	}
	return int32(min(total+digit, maxCount))
}
