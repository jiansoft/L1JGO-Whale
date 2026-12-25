package main

import (
	"testing"
)

// TestUnderstandsFixedOrders 列出玩家平常的說法，以及不該被當成命令的聊天。
func TestUnderstandsFixedOrders(t *testing.T) {
	const chatting = order(-1)
	book, err := testBook()
	if err != nil {
		t.Fatal(err)
	}
	for text, want := range map[string]order{
		"跟我":        orderFollow,
		"大家跟我走":     orderFollow,
		"走吧":        orderFollow,
		"走走走":       orderFollow,
		"過來一下":      orderFollow,
		"你們快過來":     orderFollow,
		"可以跟我來嗎？":   orderFollow,
		"集合！":       orderFollow,
		"保護我":       orderFollow,
		"不要跟我":      orderStay,
		"別跟了":       orderStay,
		"在這邊等我一下":   orderStay,
		"停":         orderStay,
		"等等":        orderStay,
		"去練功吧":      orderFree,
		"你們自由活動":    orderFree,
		"解散":        orderFree,
		"先不要打":      orderCease,
		"停手！！":      orderCease,
		"不要再打了":     orderCease,
		"打這隻":       orderAttack,
		"上啊":        orderAttack,
		"幫我打":       orderAttack,
		"可以幫我打嗎":    orderAttack,
		"快來幫忙":      orderAttack,
		"清怪":        orderClear,
		"把附近的怪清掉":   orderClear,
		"在這裡練":      orderClear,
		"快跑啊":       orderRetreat,
		"撤退":        orderRetreat,
		"補血":        orderHeal,
		"幫我補一下血":    orderHeal,
		"過來補血":      orderHeal,
		"可以補我嗎":     orderHeal,
		"我快死了":      orderHeal,
		"幫我上個狀態":    orderBuff,
		"上buff":     orderBuff,
		"救我":        orderRevive,
		"快來救我":      orderRevive,
		"去補給":       orderSupply,
		"去買水":       orderSupply,
		"回村":        orderHome,
		"你們先回去":     orderHome,
		"報告狀況":      orderReport,
		"跳個舞":       orderEmote,
		"組個隊吧":      orderParty,
		"要不要組隊":     orderParty,
		"退組":        orderLeave,
		"算了":        orderCancel,
		"不要擠":       orderSpread,
		"站開一點":      orderSpread,
		"你會做什麼":     orderHelp,
		"說明":        orderHelp,
		"把東西撿起來":    orderPick,
		"不要跟我說話":    chatting,
		"我跟我朋友說":    chatting,
		"你昨天跟我說的那個": chatting,
		"我要走了":      chatting,
		"打得贏嗎":      chatting,
		"可以打嗎":      chatting,
		"今天天氣真好":    chatting,
		"等級好低":      chatting,
		"你上次補的那隻":   chatting,
		"好":         chatting,
		"不要":        chatting,
		"怎麼打":       chatting,
		"誰會補血":      chatting,
		"你等級多少":     chatting,
	} {
		req, ok := book.understand(text)
		if !ok {
			req.order = chatting
		}
		if req.order != want {
			t.Errorf("%q 聽成 %d，應該是 %d", text, req.order, want)
		}
	}
}

func TestUnderstandsRequestsWithTargets(t *testing.T) {
	book, err := testBook()
	if err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		text  string
		order order
		name  string
		count int32
		who   intent
		stay  bool
	}{
		{text: "給我十瓶水", order: orderGive, name: "治癒藥水", count: 10},
		{text: "水給我 5 瓶", order: orderGive, name: "治癒藥水", count: 5},
		{text: "可以分我一點水嗎", order: orderGive, name: "治癒藥水"},
		{text: "誰有回捲給我一張", order: orderGive, name: "傳送回家的卷軸", count: 1},
		{text: "借我一萬五", order: orderGive, name: "金幣", count: 15000},
		{text: "先借我 500 好嗎", order: orderGive, name: "金幣", count: 500},
		{text: "給我 5", order: orderGive, name: ""},
		{text: "借我錢一萬五", order: orderGive, name: "金幣", count: 15000},
		{text: "錢全部給我", order: orderGive, name: "金幣", count: maxCount},
		{text: "幫我買 100 支箭", order: orderBuy, name: "箭", count: 100},
		{text: "幫我買水", order: orderBuy, name: "治癒藥水"},
		{text: "去打狼人", order: orderHunt, name: "狼人"},
		{text: "你去打狼人好不好", order: orderHunt, name: "狼人"},
		{text: "帶我去打狼人", order: orderHunt, name: "狼人", who: leading},
		{text: "我們去打狼人吧", order: orderHunt, name: "狼人", who: leading},
		{text: "跟我去打狼人", order: orderHunt, name: "狼人", who: joining},
		{text: "不要打狼人", order: orderAvoid, name: "狼人"},
		{text: "別打那隻狼人", order: orderAvoid, name: "狼人"},
		{text: "去奇岩", order: orderGo, name: "奇岩村莊"},
		{text: "我們去奇岩", order: orderGo, name: "奇岩村莊", who: leading},
		{text: "帶我去龍谷三樓", order: orderGo, name: "龍之谷地監 3 樓", who: leading},
		{text: "跟我去歐瑞", order: orderGo, name: "歐瑞村莊", who: joining},
		{text: "去肯特等我", order: orderGo, name: "肯特村莊", stay: true},
		{text: "奇岩集合", order: orderGo, name: "奇岩村莊", stay: true},
		{text: "回說話之島", order: orderGo, name: "說話之島"},
		{text: "我在奇岩", order: orderJoin, name: "奇岩村莊"},
		{text: "來奇岩找我", order: orderJoin, name: "奇岩村莊"},
		{text: "放火球", order: orderCast, name: "燃燒的火球"},
	} {
		req, ok := book.understand(tt.text)
		if tt.name == "" { // 沒說要什麼，不能亂猜
			if ok {
				t.Errorf("%q 聽成 %d %s", tt.text, req.order, req.name)
			}
			continue
		}
		if !ok || req.order != tt.order || req.name != tt.name || req.count != tt.count || req.who != tt.who || req.stay != tt.stay {
			t.Errorf("%q 聽成 %v %d %q %d 個 誰 %d 等 %v", tt.text, ok, req.order, req.name, req.count, req.who, req.stay)
		}
	}
}

func TestIgnoresTalkAboutThings(t *testing.T) {
	book, err := testBook()
	if err != nil {
		t.Fatal(err)
	}
	for _, text := range []string{
		"我剛剛打死一隻狼人", "我在打狼人", "狼人好難打", "狼人掉什麼", "狼人在哪", "你打得贏狼人嗎", "我想打狼人", "我要去買水", "我去買水", "奇岩怎麼去", "我要去奇岩", "去過奇岩嗎", "你有水嗎", "水好貴",
		"為什麼不給我水", "奇岩好多人", "昨天去奇岩打到一把長劍", "不想去奇岩",
	} {
		if req, ok := book.understand(text); ok {
			t.Errorf("%q 被當成命令 %d %s", text, req.order, req.name)
		}
	}
	if req, _ := book.understand("我想打狼人"); req.who != byOwner || req.order != orderHunt {
		t.Error("沒聽出主人想打狼人")
	}
	if req, _ := book.understand("我要去奇岩"); req.who != byOwner || req.order != orderGo {
		t.Error("沒聽出主人要去奇岩")
	}
}

func TestPlansSeveralSteps(t *testing.T) {
	book, err := testBook()
	if err != nil {
		t.Fatal(err)
	}
	for text, want := range map[string][]order{
		"先去買水再去打狼人":  {orderSupply, orderHunt},
		"給我水然後跟我走":   {orderGive, orderFollow},
		"再打一次":       {orderAttack},
		"去奇岩之後自由活動":  {orderGo, orderFree},
		"然後呢":        nil,
		"我昨天去打王再回來的": nil,
	} {
		steps := book.plan(text)
		got := make([]order, len(steps))
		for i, s := range steps {
			got[i] = s.order
		}
		if len(got) != len(want) {
			t.Errorf("%q 聽成 %v，應該是 %v", text, got, want)
			continue
		}
		for i := range got {
			if got[i] != want[i] {
				t.Errorf("%q 聽成 %v，應該是 %v", text, got, want)
			}
		}
	}
}

func TestNumbers(t *testing.T) {
	for text, want := range map[string]int32{
		"10瓶": 10, "十瓶": 10, "十五": 15, "二十": 20, "兩百五": 250, "一百零五": 105, "一百五十": 150, "三千": 3000, "一萬五": 15000, "一萬五千": 15000, "10萬": 100000, "5k": 5000, "１２": 12,
		"一些": 0, "一點": 0, "幾瓶": 0, "兩": 2, "3萬2千": 32000,
	} {
		if got := number(plain(text)); got != want {
			t.Errorf("%q 讀成 %d，應該是 %d", text, got, want)
		}
	}
}

func TestConsent(t *testing.T) {
	for text, want := range map[string][2]bool{
		"好": {true, true}, "好啊！": {true, true}, "可以啊": {true, true}, "OK": {true, true}, "要": {true, true}, "走吧": {true, true}, "那好吧": {true, true}, "好好好": {true, true},
		"不要": {false, true}, "先不用": {false, true}, "算了": {false, true}, "不用了": {false, true}, "下次吧": {false, true},
		"好貴": {false, false}, "今天天氣好": {false, false},
	} {
		if yes, ok := consent(text); yes != want[0] || ok != want[1] {
			t.Errorf("%q 聽成 %v %v", text, yes, ok)
		}
	}
}
