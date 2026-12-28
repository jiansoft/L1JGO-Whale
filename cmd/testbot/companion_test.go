package main

import (
	"context"
	"slices"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/l1jgo/server/internal/charcalc"
	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/net/packet"
	"golang.org/x/text/encoding/traditionalchinese"
)

const (
	ownerID = 7
	mobID   = firstNpcID + 1
)

// testVoid 是沒有任何地形的地圖資料，大部分的測試用不到地形。這個目錄裡沒有地圖檔，讀出來是空的，所有測試共用一份。
var testVoid = sync.OnceValues(func() (*data.MapDataTable, error) {
	return data.LoadMapData("../../data/yaml/map_list.yaml", ".")
})

// testCompanion 是站在 (100,100)、已經進入世界的機器人；地圖 0 是一片空地。
func testCompanion(t *testing.T, name string, team *crew) *companion {
	t.Helper()
	if team == nil {
		maps, err := testVoid()
		if err != nil {
			t.Fatal(err)
		}
		team = &crew{cfg: companionConfig{owner: "主人"}, maps: maps, members: map[string]*companion{}, claims: map[string]claim{}}
	}
	b := newCompanion(&TestClient{charName: name}, team, 1)
	b.observe(objectPacket(objectSpec{id: 1, at: point{100, 100}, name: name}))
	b.level, b.hp, b.maxHP, b.weapon = 5, 100, 100, 4
	team.join(b)
	return b
}

type objectSpec struct {
	id      int32
	at      point
	heading byte
	status  byte
	exp     int32
	name    string
	master  string
	level   byte
}

func objectPacket(o objectSpec) []byte {
	w := packet.NewWriterWithOpcode(packet.S_OPCODE_PUT_OBJECT)
	w.WriteH(uint16(o.at.x))
	w.WriteH(uint16(o.at.y))
	w.WriteD(o.id)
	w.WriteH(61)
	for _, v := range []byte{o.status, o.heading, 0, 0} {
		w.WriteC(v)
	}
	w.WriteD(o.exp)
	w.WriteH(0)
	w.WriteS(o.name)
	w.WriteS("")
	w.WriteC(4)
	w.WriteD(0)
	w.WriteS("")
	w.WriteS(o.master)
	for _, v := range []byte{0, 0xff, 0, o.level} {
		w.WriteC(v)
	}
	return w.Bytes()
}

func chatFrom(channel byte, msg string) []byte {
	w := packet.NewWriterWithOpcode(packet.S_OPCODE_SAY)
	w.WriteC(channel)
	w.WriteD(ownerID)
	w.WriteS(msg)
	return w.Bytes()
}

func attackPacket(attacker, target int32) []byte {
	w := packet.NewWriterWithOpcode(packet.S_OPCODE_ATTACK)
	w.WriteC(1)
	w.WriteD(attacker)
	w.WriteD(target)
	return w.Bytes()
}

// opcodes 列出排隊中的封包。
func opcodes(b *companion) []byte {
	var out []byte
	for _, t := range b.tasks {
		out = append(out, t.pkt.RawBytes()[0])
	}
	return out
}

func TestCompanionConfigValidate(t *testing.T) {
	good := companionConfig{owner: "主人", password: "x", bots: 3}
	tests := []struct {
		name   string
		change func(*companionConfig)
		addr   bool
		ok     bool
	}{
		{"正確", func(*companionConfig) {}, true, true},
		{"沒有指定伺服器", func(*companionConfig) {}, false, false},
		{"沒有主人", func(c *companionConfig) { c.owner = "" }, true, false},
		{"沒有密碼", func(c *companionConfig) { c.password = "" }, true, false},
		{"人太多", func(c *companionConfig) { c.bots = maxCompanions + 1 }, true, false},
		{"前面兩個不上線", func(c *companionConfig) { c.skip = 2 }, true, true},
		{"全部都不上線", func(c *companionConfig) { c.skip = 3 }, true, false},
		{"建立帳號的間隔是負的", func(c *companionConfig) { c.settle = -1 }, true, false},
		{"跳過的人數是負的", func(c *companionConfig) { c.skip = -1 }, true, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := good
			tt.change(&cfg)
			if err := cfg.validate(tt.addr); (err == nil) != tt.ok {
				t.Errorf("validate() = %v", err)
			}
		})
	}
}

func TestCompanionStatsAreAccepted(t *testing.T) {
	for _, class := range companionClasses {
		sum := 0
		d := charcalc.CreateData(class)
		base := []int{d.BaseSTR, d.BaseDEX, d.BaseCON, d.BaseWIS, d.BaseCHA, d.BaseINT}
		for i, v := range companionStats(class) {
			sum += int(v)
			if int(v) < base[i] || int(v) > base[i]+d.BonusAmount {
				t.Errorf("職業 %d 第 %d 項能力 %d 超出範圍", class, i, v)
			}
		}
		if sum != 75 {
			t.Errorf("職業 %d 總和 %d，伺服器要求 75", class, sum)
		}
	}
}

func TestOnlyWildMonstersAreTargets(t *testing.T) {
	b := testCompanion(t, "甲", nil)
	at := point{102, 100}
	for name, o := range map[string]objectSpec{
		"商人":    {id: mobID, at: at, name: "商人"},
		"別人的寵物": {id: mobID, at: at, exp: 9, name: "狗", master: "主人"},
		"屍體":    {id: mobID, at: at, exp: 9, status: actionDie},
		"太強的怪":  {id: mobID, at: at, exp: 9, level: 60},
		"玩家":    {id: ownerID, at: at, exp: 1, name: "路人"},
		"地上道具":  {id: 700_000_001, at: at, exp: 5, name: "金幣"},
	} {
		clear(b.actors)
		b.observe(objectPacket(o))
		if id, ok := b.prey(time.Now()); ok {
			t.Errorf("%s 不該被當成獵物（%d）", name, id)
		}
	}
	b.observe(objectPacket(objectSpec{id: mobID, at: at, exp: 9, level: 5}))
	if _, ok := b.prey(time.Now()); !ok {
		t.Error("一般怪物應該可以打")
	}
}

func TestOwnerOrders(t *testing.T) {
	b := testCompanion(t, "甲", nil)
	mate := testCompanion(t, "乙", b.crew)
	b.crew.dismissed = true
	say := func(msg string) {
		b.observe(chatFrom(channelNormal, msg))
		mate.observe(chatFrom(channelNormal, msg))
	}
	b.observe(objectPacket(objectSpec{id: ownerID, at: point{101, 100}, name: "主人"}))

	say("路人: 跟我")
	if b.mode != modeFree {
		t.Error("聽了別人的命令")
	}
	say("主人: 跟我！")
	if b.mode != modeFollow || mate.mode != modeFollow {
		t.Error("沒有跟上")
	}
	say("主人: 乙 等我")
	if b.mode != modeFollow || mate.mode != modeStay {
		t.Errorf("點名乙：甲 %d、乙 %d", b.mode, mate.mode)
	}
	say("主人: 你昨天跟我說的那個")
	if mate.mode != modeStay {
		t.Error("聊天被當成命令")
	}
	b.observe(chatFrom(channelNormal, "主人: 解散"))
	if b.mode != modeFree {
		t.Error("沒有解散")
	}
}

func TestAnswersOnlyOwner(t *testing.T) {
	ask := func(question uint16, from string) (yes bool, m mode) {
		b := testCompanion(t, "甲", nil)
		w := packet.NewWriterWithOpcode(packet.S_OPCODE_YES_NO)
		w.WriteH(0)
		w.WriteD(0)
		w.WriteH(question)
		w.WriteS(from)
		b.observe(w.Bytes())
		i := slices.Index(opcodes(b), packet.C_OPCODE_ATTR)
		if i < 0 {
			t.Fatalf("詢問 %d 沒有回答", question)
		}
		r := packet.NewReader(b.tasks[i].pkt.RawBytes())
		if got := r.ReadH(); got != question {
			t.Errorf("回答了 %d，問的是 %d", got, question)
		}
		return r.ReadC() == 1, b.mode
	}
	if yes, m := ask(askParty, "主人"); !yes || m != modeFollow {
		t.Error("沒有接受主人的組隊並跟上")
	}
	for _, q := range []uint16{askParty, askTrade, 630} {
		if yes, _ := ask(q, "路人"); yes {
			t.Errorf("答應了路人的詢問 %d", q)
		}
	}
	if yes, _ := ask(630, "主人"); yes {
		t.Error("不該答應決鬥")
	}
}

func TestAssistsOwner(t *testing.T) {
	b := testCompanion(t, "甲", nil)
	b.crew.dismissed = true
	b.observe(objectPacket(objectSpec{id: ownerID, at: point{102, 100}, name: "主人"}))
	b.observe(objectPacket(objectSpec{id: mobID, at: point{101, 100}, exp: 9, level: 60}))
	b.observe(attackPacket(ownerID, mobID))
	if b.target != 0 {
		t.Error("自由活動時不該搶主人的怪")
	}
	b.mode = modeFollow
	b.observe(attackPacket(ownerID, mobID))
	pkt, _ := b.decide(time.Now())
	if pkt == nil || pkt.RawBytes()[0] != packet.C_OPCODE_ATTACK {
		t.Fatal("沒有幫忙打主人的目標")
	}
	w := packet.NewWriterWithOpcode(packet.S_OPCODE_ACTION)
	w.WriteD(mobID)
	w.WriteC(actionDie)
	b.observe(w.Bytes())
	b.decide(time.Now())
	if b.target != 0 {
		t.Error("怪物死了還在打")
	}
}

func TestReadBagAndArm(t *testing.T) {
	w := packet.NewWriterWithOpcode(packet.S_OPCODE_ADD_INVENTORY_BATCH)
	items := []bagItem{{id: 11, name: "象牙塔斧頭", use: 1}, {id: 12, name: "象牙塔單手劍", use: 1}, {id: 13, name: "皮盔甲 ($117)", use: 2}}
	w.WriteC(byte(len(items)))
	for _, it := range items {
		w.WriteD(it.id)
		w.WriteH(0)
		w.WriteC(it.use)
		w.WriteC(0)
		w.WriteH(0)
		w.WriteC(1)
		w.WriteD(1)
		w.WriteC(0)
		w.WriteS(it.name)
		w.WriteC(3)
		w.WriteBytes(make([]byte, 3+11))
	}
	b := testCompanion(t, "甲", nil)
	b.observe(w.Bytes())
	if len(b.bag) != 3 || !b.bag[2].equipped || b.bag[1].equipped {
		t.Fatalf("背包讀錯: %+v", b.bag)
	}
	if got := b.pickWeapon(); got != 12 {
		t.Errorf("挑了 %d，騎士應該用單手劍", got)
	}
}

func TestWearsGiftsFromTrade(t *testing.T) {
	gift := func() []byte {
		w := packet.NewWriterWithOpcode(packet.S_OPCODE_ADD_ITEM)
		w.WriteD(500_000_001)
		w.WriteH(0)
		w.WriteC(22) // 頭盔
		w.WriteC(0)
		w.WriteH(0)
		w.WriteC(1)
		w.WriteD(1)
		w.WriteC(0)
		w.WriteS("皮頭盔")
		return w.Bytes()
	}
	b := testCompanion(t, "甲", nil)
	b.observe(gift())
	if len(b.tasks) != 0 {
		t.Error("打怪掉的裝備不該自動穿上")
	}
	b.observe(packet.NewWriterWithOpcode(packet.S_OPCODE_TRADE).Bytes())
	b.observe(gift())
	if !slices.Contains(opcodes(b), packet.C_OPCODE_USE_ITEM) {
		t.Error("主人給的裝備沒有穿上")
	}
}

func TestFollowsThroughPortal(t *testing.T) {
	b := testCompanion(t, "甲", nil)
	b.mode = modeFollow
	b.observe(objectPacket(objectSpec{id: ownerID, at: point{103, 100}, heading: 2, name: "主人"}))
	w := packet.NewWriterWithOpcode(packet.S_OPCODE_REMOVE_OBJECT)
	w.WriteD(ownerID)
	b.observe(w.Bytes())
	if !b.chasing || b.lostAt != (point{104, 100}) {
		t.Errorf("追到 %v，應該是主人前面一格 (104,100)", b.lostAt)
	}
}

func TestRepliesDoNotFlood(t *testing.T) {
	first := testCompanion(t, "甲", nil)
	team := []*companion{first}
	for _, name := range []string{"乙", "丙", "丁", "戊"} {
		team = append(team, testCompanion(t, name, first.crew))
	}
	talking := 0
	for _, b := range team {
		b.observe(chatFrom(channelNormal, "主人: 好無聊喔"))
		talking += len(b.tasks)
	}
	if talking < 1 || talking > 2 {
		t.Errorf("%d 個人同時回答，應該是 1 或 2 個", talking)
	}
}

// 名字要夠一人一個，而且不能重複、太長或用到 Big5 沒有的字，不然角色會建不起來或變成亂碼。
func TestDefaultNamesAreUnique(t *testing.T) {
	seen := map[string]bool{}
	for i := range maxCompanions {
		name := companionConfig{}.name(i)
		if seen[name] || len([]rune(name)) > 4 {
			t.Errorf("第 %d 個名字 %q 重複或太長", i, name)
		}
		if _, err := traditionalchinese.Big5.NewEncoder().String(name); err != nil {
			t.Errorf("第 %d 個名字 %q 沒辦法用 Big5 表示：%v", i, name, err)
		}
		seen[name] = true
	}
}

// 剛建立新帳號時下一個要多等一會，已經有帳號的可以很快接著上線。
func TestQueueSlowsDownForNewAccounts(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c := &crew{cfg: companionConfig{join: joinEvery, settle: 5 * time.Second}}
		start := time.Now()
		if !c.queue(t.Context()) || time.Since(start) != joinEvery {
			t.Errorf("舊帳號之間等了 %v", time.Since(start))
		}
		start = time.Now()
		c.founded.Store(&start)
		if !c.queue(t.Context()) || time.Since(start) != 5*time.Second {
			t.Errorf("建立新帳號以後等了 %v", time.Since(start))
		}
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		if c.queue(ctx) {
			t.Error("要結束了還讓人上線")
		}
	})
}

// 選角畫面的角色資料：名稱、血盟、職業；等待刪除的角色職業代號多 32。
func TestReadCharInfo(t *testing.T) {
	for _, tt := range []struct {
		sent byte
		want int
	}{{classRoyal, classRoyal}, {classWizard, classWizard}, {classIllusionist, classIllusionist}, {32 + classElf, classElf}} {
		w := packet.NewWriterWithOpcode(packet.S_OPCODE_CHARACTER_INFO)
		w.WriteS("甲")
		w.WriteS("甲盟")
		w.WriteC(tt.sent)
		w.WriteC(1) // 性別
		if name, class := readCharInfo((&ReceivedPacket{Raw: w.RawBytes()}).NewReader()); name != "甲" || class != tt.want {
			t.Errorf("職業代號 %d 讀成「%s」職業 %d，要是 %d", tt.sent, name, class, tt.want)
		}
	}
}
