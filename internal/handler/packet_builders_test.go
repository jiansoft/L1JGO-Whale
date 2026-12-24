package handler

// 封包建構函式的格式：開頭 opcode 與關鍵欄位。這些函式多半只由 system 套件呼叫。

import (
	"bytes"
	"encoding/binary"
	stdnet "net"
	"testing"
	"time"

	"github.com/l1jgo/server/internal/data"
	gonet "github.com/l1jgo/server/internal/net"
	"github.com/l1jgo/server/internal/net/packet"
	"github.com/l1jgo/server/internal/world"
	"go.uber.org/zap"
)

func builderSession(t *testing.T, id uint64) *gonet.Session {
	t.Helper()
	server, client := stdnet.Pipe()
	t.Cleanup(func() { _ = server.Close(); _ = client.Close() })
	return gonet.NewSession(server, id, 16, 256, 0, zap.NewNop())
}

func sent(sess *gonet.Session) (out [][]byte) {
	sess.FlushOutput()
	for {
		select {
		case p := <-sess.OutQueue:
			out = append(out, p)
		default:
			return out
		}
	}
}

func d32(v int32) []byte { return binary.LittleEndian.AppendUint32(nil, uint32(v)) }

func TestPacketBuilders(t *testing.T) {
	sess := builderSession(t, 1)
	p := &world.PlayerInfo{CharID: 7001, Name: "甲", Session: sess, SessionID: 1, Level: 52, ClassType: 1,
		Str: 18, Dex: 12, Con: 16, Wis: 9, Intel: 8, Cha: 10, HP: 300, MaxHP: 400, MP: 50, MaxMP: 60,
		Known: world.NewKnownEntities(), Inv: world.NewInventory(), MapID: 4}
	pet := &world.PetInfo{ID: 7002, Name: "小白", HP: 40, MaxHP: 50, AC: -5,
		Items: []*world.PetInvItem{{ObjectID: 7003, Name: "牙", GfxID: 10, Count: 1, Equipped: true}, {ObjectID: 7004, Name: "甲", Count: 1}}}
	amulet := p.Inv.AddItem(40314, 1, "項圈", 1, 0, false, 1)

	cases := []struct {
		name   string
		opcode byte
		field  []byte // 必須出現在封包中的內容，nil 表示不檢查
		send   func()
	}{
		{"傷害數字", 0, d32(9001), func() { SendDamageNumbers(sess, 9001, 123) }},
		{"技能攻擊", packet.S_OPCODE_ATTACK, d32(9002), func() { SendUseAttackSkill(sess, p.CharID, 9002, 50, 2, 1810, 6, 1, 2, 3, 4) }},
		{"箭矢攻擊", packet.S_OPCODE_ATTACK, d32(9003), func() { SendArrowAttackPacket(sess, p.CharID, 9003, 20, 2, 1, 2, 3, 4) }},
		{"自身角色", 0, d32(p.CharID), func() { SendOwnCharPackFromPlayer(sess, p) }},
		{"重置等級", 0, nil, func() { SendCharResetLevel(sess, p) }},
		{"重置初始", 0, nil, func() { SendCharResetInit(sess, 300, 50, 90) }},
		{"重置凍結", 0, nil, func() { SendResetFreeze(sess, 1, true); SendResetFreeze(sess, 1, false) }},
		{"寵物背包", packet.S_OPCODE_RETRIEVE_LIST, d32(7003), func() { sendPetInventory(sess, pet) }},
		{"寵物選單", 0, nil, func() { sendPetCtrlMenu(sess, pet, true); sendPetCtrlMenu(sess, pet, false) }},
		{"寵物血量", 0, d32(pet.ID), func() { sendPetHpMeter(sess, pet.ID, 40, 50); sendPetHpMeter(sess, pet.ID, 1, 0) }},
		{"召喚獸血量", 0, d32(7005), func() { sendSummonHpMeter(sess, 7005, 40, 50); sendSummonHpMeter(sess, 7005, 1, 0) }},
		{"寵物裝備", 0, nil, func() { sendPetEquipUpdate(sess, pet, 1, 1) }},
		{"領取寵物", packet.S_OPCODE_RETRIEVE_LIST, d32(amulet.ObjectID), func() { SendPetList(sess, 7003, []PetListEntry{{amulet, "項圈"}}) }},
		{"選擇目標", 54, d32(pet.ID), func() { sendSelectTarget(sess, pet.ID) }},
		{"同伴移動", 0, d32(pet.ID), func() { sendCompanionMove(sess, pet.ID, 1, 2, 3) }},
		{"攻城時間", 0, nil, func() { SendWarTime(sess, time.Date(2026, 12, 20, 20, 0, 0, 0, time.Local)) }},
		{"無時限圖示", 0, nil, func() { SendNoneTimeIcon(sess, true, 3); SendNoneTimeIcon(sess, false, 3) }},
		{"武器附魔圖示", 0, nil, func() { SendWeaponEnchantIcon(sess, 1, 300, true); SendWeaponEnchantIcon(sess, 1, 0, false) }},
		{"風之枷鎖", 0, d32(p.CharID), func() { SendWindShackle(sess, p.CharID, 16) }},
		{"新手圖示", 0, nil, func() { SendNoviceIcon(sess, true); SendNoviceIcon(sess, false) }},
		{"召喚清單", 0, d32(p.CharID), func() { SendShowSummonList(sess, p.CharID) }},
		{"變身清單", 0, d32(p.CharID), func() { sendShowPolyList(sess, p.CharID) }},
		{"NPC 聊天", 0, d32(9004), func() { SendNpcChatPacket(sess, 9004, "你好") }},
		{"GM 訊息", 0, nil, func() { SendGmMessage(sess, "注意") }},
		{"信件", 0, d32(9005), func() {
			SendMailContent(sess, 9005, 0, []byte("內容"))
			SendMailResult(sess, 0, true)
			SendMailResult(sess, 0, false)
			SendMailAck(sess, 9005, 1)
			SendMailNotify(sess, "乙", 9005, false, []byte("主旨"))
			SendMailNotify(sess, "乙", 9005, true, nil)
		}},
		{"龍門", 0, d32(9006), func() { sendDragonGate(sess, 9006, [4]bool{true, false, true}) }},
		{"光環圖示", 0, nil, func() { sendIconAura(sess, 1, 60) }},
		{"附帶參數訊息", packet.S_OPCODE_MESSAGE_CODE, nil, func() { sendServerMessageS(sess, 79, "甲", "乙") }},
		{"交易物品", 0, nil, func() { sendTradeAddItem(sess, 10, "劍", 1, 0) }},
		{"數量輸入", 0, d32(9007), func() { sendInputAmount(sess, 9007, 10, "craft0") }},
	}
	for _, c := range cases {
		sent(sess)
		c.send()
		pk := sent(sess)
		if len(pk) == 0 {
			t.Errorf("%s：沒有送出封包", c.name)
			continue
		}
		if c.opcode != 0 && pk[0][0] != c.opcode {
			t.Errorf("%s：opcode=%d，預期 %d", c.name, pk[0][0], c.opcode)
		}
		if c.field != nil && !bytes.Contains(bytes.Join(pk, nil), c.field) {
			t.Errorf("%s：封包中沒有 % x", c.name, c.field)
		}
	}

	// 只建構不送出的封包
	for name, b := range map[string][]byte{
		"含動作的攻擊":   BuildAttackPacketWithAction(1, 2, 3, 4, 5),
		"NPC 場景台詞": BuildSceneLineFromNpc(9008, "$1", "台詞"),
		"玩家場景台詞":   BuildSceneLineFromPlayer(p.CharID, p.Name, "台詞"),
		"精準目標":     BuildTrueTarget(1, 2, "標記"),
		"綠字訊息":     BuildGreenMessage("訊息"),
		"釣魚動作":     BuildFishingAction(p, 1, 2),
	} {
		if len(b) < 2 {
			t.Errorf("%s：封包長度 %d", name, len(b))
		}
	}
}

func TestIdentifyDescriptionByCategory(t *testing.T) {
	sess := builderSession(t, 1)
	for _, c := range []struct {
		info *data.ItemInfo
		item *world.InvItem
	}{
		{&data.ItemInfo{Name: "劍", Category: data.CategoryWeapon, DmgSmall: 8, DmgLarge: 12, ItemDescID: 1}, &world.InvItem{Bless: 0, EnchantLvl: 3}},
		{&data.ItemInfo{Name: "盔甲", Category: data.CategoryArmor, AC: -4, ItemDescID: 2}, &world.InvItem{Bless: 2, EnchantLvl: -1}},
		{&data.ItemInfo{Name: "藥水", Category: data.CategoryEtcItem, ItemDescID: 3, Weight: 5}, &world.InvItem{Bless: 1, Count: 3}},
	} {
		sendIdentifyDesc(sess, c.item, c.info)
		sendItemStatusUpdate(sess, c.item, c.info)
		pk := sent(sess)
		if len(pk) != 2 || pk[0][0] != packet.S_OPCODE_IDENTIFYDESC {
			t.Errorf("%s：送出 %d 個封包", c.info.Name, len(pk))
		}
	}
}

func TestSmallHelpers(t *testing.T) {
	for _, c := range []struct {
		sx, sy, tx, ty int32
		want           int16
	}{{0, 0, 0, -1, 0}, {0, 0, 1, -1, 1}, {0, 0, 1, 0, 2}, {0, 0, 1, 1, 3}, {0, 0, 0, 1, 4}, {0, 0, -1, 1, 5}, {0, 0, -1, 0, 6}, {0, 0, -1, -1, 7}, {5, 5, 5, 5, 0}} {
		if got := CalcHeading(c.sx, c.sy, c.tx, c.ty); got != c.want {
			t.Errorf("CalcHeading(%d,%d→%d,%d)=%d，預期 %d", c.sx, c.sy, c.tx, c.ty, got, c.want)
		}
		if c.sx != c.tx || c.sy != c.ty {
			if dx, dy := HeadingOffset(c.want); dx != c.tx || dy != c.ty {
				t.Errorf("HeadingOffset(%d)=(%d,%d)", c.want, dx, dy)
			}
		}
	}
	if dx, dy := HeadingOffset(99); dx != 0 || dy != -1 {
		t.Errorf("非法朝向應視為 0：(%d,%d)", dx, dy)
	}
	if ChebyshevDist(0, 0, 3, -7) != 7 || chebyshevDist(5, 5, 2, 4) != 3 {
		t.Error("距離計算錯誤")
	}
	if parseInt32(" 42 ") != 42 || parseInt32("x") != 0 {
		t.Error("parseInt32")
	}
	if classIDToName(2) != "騎士" || classIDToName(8) == "" || classIDToName(99) != "" {
		t.Error("classIDToName")
	}
	if PolyScrollDuration(ItemBlessedPolyScroll) != 2100 || PolyScrollDuration(ItemPolyScroll) != 1800 || PolyScrollDuration(1) != 1800 {
		t.Error("變身卷軸時間")
	}
	if GetMapTimerGroup(30) == nil || GetMapTimerGroup(4) != nil {
		t.Error("限時地圖群組")
	}
	_ = isShipScheduleOpen(shipGroupA) || isShipScheduleOpen(shipGroupB)

	knightOnly := &data.ItemInfo{UseKnight: true}
	everyone := &data.ItemInfo{}
	for class := int16(0); class <= 7; class++ {
		if !canClassUse(class, everyone) {
			t.Errorf("職業 %d 應能使用不限職業的道具", class)
		}
		if got := canClassUse(class, knightOnly); got != (class == 1) {
			t.Errorf("職業 %d 使用騎士道具=%v", class, got)
		}
	}
}

func TestBroadcastToGMs(t *testing.T) {
	ws := world.NewState()
	gm, player := builderSession(t, 1), builderSession(t, 2)
	ws.AddPlayer(&world.PlayerInfo{SessionID: 1, Session: gm, CharID: 1, Name: "管理員", AccessLevel: 200, Known: world.NewKnownEntities(), Inv: world.NewInventory()})
	ws.AddPlayer(&world.PlayerInfo{SessionID: 2, Session: player, CharID: 2, Name: "玩家", Known: world.NewKnownEntities(), Inv: world.NewInventory()})
	BroadcastToGMs(ws, "異常")
	if len(sent(gm)) == 0 || len(sent(player)) != 0 {
		t.Error("只有 GM 應收到通知")
	}
}

// S_SelectTarget 對齊 Java：opcode 54，D(objId) 後接三個 0。
func TestSendSelectTargetLayout(t *testing.T) {
	sess := builderSession(t, 1)
	sent(sess)
	sendSelectTarget(sess, 0x01020304)
	pk := sent(sess)
	if len(pk) != 1 {
		t.Fatalf("封包數=%d，預期 1", len(pk))
	}
	want := []byte{54, 0x04, 0x03, 0x02, 0x01, 0, 0, 0}
	if !bytes.Equal(pk[0], want) {
		t.Errorf("封包=% x，預期 % x", pk[0], want)
	}
}
