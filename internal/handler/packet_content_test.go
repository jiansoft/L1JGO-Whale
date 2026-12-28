package handler

import (
	"bytes"
	"encoding/binary"
	"slices"
	"strings"
	"testing"

	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/net/packet"
	"github.com/l1jgo/server/internal/world"
)

// countOpcode 數某種封包有幾個。
func countOpcode(packets [][]byte, op byte) (n int) {
	for _, p := range packets {
		if p[0] == op {
			n++
		}
	}
	return n
}

// anyContains 回報有沒有一個 op 封包帶著 part。
func anyContains(packets [][]byte, op byte, part []byte) bool {
	return slices.ContainsFunc(packets, func(p []byte) bool { return p[0] == op && bytes.Contains(p, part) })
}

// 隊伍中的人，頭上血條要跟著血量走；沒有隊伍時是 0xff。
func TestOwnAndOtherPackShowPartyHP(t *testing.T) {
	deps, p, sess := soloDeps(t)
	viewer := joinWorld(t, deps, 2, "乙")
	pack := func() (own, other []byte) {
		sendOwnCharPackPlayer(sess, p)
		SendPutObject(viewer.Session, p)
		return sent(sess)[0], sent(viewer.Session)[0]
	}
	soloOwn, soloOther := pack()
	p.PartyID = 1
	partyOwn, partyOther := pack()
	if bytes.Equal(soloOwn, partyOwn) || bytes.Equal(soloOther, partyOther) {
		t.Error("組隊前後的外型封包相同，看不到隊友血條")
	}
}

func TestNpcPacksShowIDForDebug(t *testing.T) {
	_, _, sess := soloDeps(t)
	npc := &world.NpcInfo{ID: 9, NpcID: 45000, GfxID: 123, NameID: "$1", Behavior: world.NpcBehavior{Brave: true}}
	SetShowNpcID(true)
	defer SetShowNpcID(false)
	SendNpcPack(sess, npc)
	SendNpcBrave(sess, npc)
	out := append(sent(sess), BuildNpcDeadPack(npc))
	named := 0
	for _, pkt := range out {
		if bytes.Contains(pkt, []byte("$1#45000:123")) {
			named++
		}
	}
	if named != 2 {
		t.Errorf("有 %d 個外型帶著編號，應該活的死的各一個", named)
	}
	if !hasHandlerOpcode(out, packet.S_OPCODE_SKILLBRAVE) {
		t.Error("二段加速的怪物沒有通知客戶端")
	}
}

func TestMeleeAttackPacketCarriesEffect(t *testing.T) {
	plain, claw := BuildMeleeAttackPacket(1, 2, 3, 4, 0), BuildMeleeAttackPacket(1, 2, 3, 4, 2)
	if plain[1] != 1 || !bytes.Equal(plain, BuildAttackPacket(1, 2, 3, 4)) {
		t.Errorf("沒有特效時應該是一般近戰動作：%v", plain)
	}
	if bytes.Equal(plain, claw) {
		t.Error("黑妖武器特效沒有寫進封包")
	}
}

func TestPlayerStatusClampsLevel(t *testing.T) {
	_, p, sess := soloDeps(t)
	p.Level = 200
	sendPlayerStatus(sess, p)
	if pkt := sent(sess)[0]; pkt[5] != 127 {
		t.Errorf("等級寫成 %d，客戶端只收到 127", pkt[5])
	}
}

func TestLightItemEdges(t *testing.T) {
	deps, p, sess := soloDeps(t)
	toggleLightItem(sess, p, &world.InvItem{ItemID: 40010}, nil, deps)
	if len(sent(sess)) != 0 {
		t.Error("不能照明的道具不能點亮")
	}
	lamp := p.Inv.AddItem(40002, 1, "燈籠", 1, 1, false, 1)
	lamp.Lit = true // 舊存檔沒有燃料紀錄
	TickPlayerLightFuel(p, deps)
	if want := DefaultLightFuel(40002) - 1; lamp.LightFuel != want {
		t.Errorf("燃料 = %d，應該從 %d 開始扣", lamp.LightFuel, want+1)
	}
}

func TestDoorBroadcasts(t *testing.T) {
	deps, _, sess := soloDeps(t)
	gate := &world.DoorInfo{ID: 70, GfxID: 1, X: 33000, Y: 33000, MapID: 4, MaxHP: 100, HP: 100, LeftEdge: 32999, RightEdge: 33001, OpenStatus: world.DoorActionClose}
	for name, tt := range map[string]struct {
		run    func()
		tiles  int
		action byte
	}{
		"打開":      {func() { gate.Open(); BroadcastDoorOpen(gate, deps) }, 3, world.DoorActionOpen},
		"關上":      {func() { gate.Close(); BroadcastDoorClose(gate, deps) }, 3, world.DoorActionClose},
		"裂開":      {func() { gate.DmgStatus = 32; BroadcastDoorDamage(gate, deps) }, 0, 32},
		"倒下":      {func() { gate.Dead, gate.DmgStatus = true, 37; BroadcastDoorDamage(gate, deps); gate.Dead = false }, 3, 37},
		"修好":      {func() { gate.HP = 1; RepairGate(gate, deps) }, 3, world.DoorActionClose},
		"另一個方向的門": {func() { gate.Direction = 1; gate.Close(); BroadcastDoorClose(gate, deps); gate.Direction = 0 }, 3, world.DoorActionClose},
	} {
		tt.run()
		out := sent(sess)
		if n := countOpcode(out, packet.S_OPCODE_CHANGE_ATTR); n != tt.tiles {
			t.Errorf("%s：通知了 %d 格能不能走，應該 %d 格", name, n, tt.tiles)
		}
		if !hasHandlerActionGfxPacket(out, gate.ID, tt.action) {
			t.Errorf("%s：沒有動作 %d", name, tt.action)
		}
	}
	RepairGate(&world.DoorInfo{ID: 71, MaxHP: 1, X: 33000, Y: 33000, MapID: 4}, deps)
	if len(sent(sess)) != 0 {
		t.Error("打不壞的門不用修")
	}
}

func TestCrystalDoorOf(t *testing.T) {
	if got := CrystalDoorOf(46143); got != crystalDoorFirst {
		t.Errorf("第一個看門的開 %d，應該是 %d", got, crystalDoorFirst)
	}
	if got := CrystalDoorOf(45000); got != 0 {
		t.Errorf("一般怪物開了 %d", got)
	}
}

func TestPetMenuStatusAndFood(t *testing.T) {
	_, _, sess := soloDeps(t)
	for status, text := range map[world.PetStatus]string{
		world.PetStatusAggressive: "$469", world.PetStatusDefensive: "$470", world.PetStatusAlert: "$472", world.PetStatusRest: "$471",
	} {
		sendPetMenu(sess, &world.PetInfo{ID: 5, Status: status, Food: 50}, 0)
		if out := sent(sess); !anyContains(out, packet.S_OPCODE_HYPERTEXT, []byte(text)) || !anyContains(out, packet.S_OPCODE_HYPERTEXT, []byte("$610")) {
			t.Errorf("狀態 %v 沒有顯示 %s 與飽食度", status, text)
		}
	}
	for food, want := range map[int16]string{100: "$612", 80: "$611", 60: "$610", 30: "$609", 10: "$608"} {
		if got := petFoodLabel(food); got != want {
			t.Errorf("飽食度 %d 顯示 %s，應該是 %s", food, got, want)
		}
	}
}

func TestExportedPacketSenders(t *testing.T) {
	deps, p, sess := soloDeps(t)
	gold := p.Inv.AddItem(world.AdenaItemID, 500, "金幣", 1, 0, true, 1)
	info := deps.Items.Get(1)
	for name, tt := range map[string]struct {
		run func()
		op  byte
	}{
		"擺攤外型":   {func() { SendShopShape(sess, 6697) }, packet.S_OPCODE_EVENT},
		"道具顏色":   {func() { SendItemColor(sess, 5, 0) }, packet.S_OPCODE_ITEMCOLOR},
		"鑑定內容":   {func() { SendIdentifyDesc(sess, &world.InvItem{ItemID: 1, Name: "劍"}, info) }, packet.S_OPCODE_IDENTIFYDESC},
		"交易視窗道具": {func() { SendTradeAddItem(sess, 1, "劍", 1, 0) }, packet.S_OPCODE_TRADEADDITEM},
		"變形選單":   {func() { SendShowPolyList(sess, 1) }, packet.S_OPCODE_HYPERTEXT},
		"一般對話":   {func() { SendNormalChat(sess, 1, "你好") }, packet.S_OPCODE_SAY},
		"金幣":     {func() { SendAdenaUpdate(sess, p) }, packet.S_OPCODE_CHANGE_ITEM_USE},
	} {
		tt.run()
		if out := sent(sess); countOpcode(out, tt.op) != 1 {
			t.Errorf("%s：沒有送出 opcode %d（實際 %v）", name, tt.op, opcodes(out))
		}
	}
	if gold.Count != 500 {
		t.Error("通知金幣數量不能改到數量")
	}
}

func opcodes(packets [][]byte) (ops []byte) {
	for _, p := range packets {
		ops = append(ops, p[0])
	}
	return ops
}

func TestBuffIconKinds(t *testing.T) {
	deps, p, sess := soloDeps(t)
	var err error
	deps.BuffIcons, err = data.LoadBuffIconTable(writeHandlerTestYAML(t, t.TempDir(), "icons.yaml",
		"buff_icons:\n  - {skill_id: 1, type: aura, param: 119}\n  - {skill_id: 2, type: blue_potion}\n  - {skill_id: 3, type: eva_breath}\n"))
	if err != nil {
		t.Fatal(err)
	}
	for skill := range int32(3) {
		sendBuffIcon(p, skill+1, 60, deps)
		if len(sent(sess)) != 1 {
			t.Errorf("效果 %d 沒有圖示", skill+1)
		}
	}
}

// 料理圖示：普通與特別的共用，象牙塔妙藥自己一種。
func TestCookingIconRanges(t *testing.T) {
	for skill, want := range map[int32]int{SkillWonderDrug: 54, SkillCookingFirst: 0, SkillCookingFirst + 17: 17, SkillCookingFirst + 33: 38, SkillCookingFirst + 48: 157} {
		if got, ok := cookingIconType(skill); !ok || got != want {
			t.Errorf("%d → %d %v，應該是 %d", skill, got, ok, want)
		}
	}
}

func TestSkillListIgnoresOutOfRangeLevels(t *testing.T) {
	_, _, sess := soloDeps(t)
	sendSkillList(sess, []*data.SkillInfo{{SkillLevel: 40, IDBitmask: 1}, {SkillLevel: 1, IDBitmask: 4}})
	pkt := sent(sess)[0]
	if pkt[2] != 4 || slices.ContainsFunc(pkt[3:34], func(b byte) bool { return b != 0 }) {
		t.Errorf("魔法書 = %v", pkt)
	}
}

func TestBookmarkListIsCapped(t *testing.T) {
	_, _, sess := soloDeps(t)
	SendAllBookmarks(sess, make([]world.Bookmark, maxBookmarks))
	full := len(sent(sess)[0])
	SendAllBookmarks(sess, make([]world.Bookmark, maxBookmarks+5))
	if got := len(sent(sess)[0]); got != full {
		t.Errorf("超過上限的封包 %d 位元組，應該跟滿的一樣是 %d", got, full)
	}
}

func TestCastleMoneyShownUpToClientLimit(t *testing.T) {
	_, _, sess := soloDeps(t)
	SendDrawalUI(sess, 1, 3_000_000_000)
	if !anyContains(sent(sess), packet.S_OPCODE_DRAWAL, binary.LittleEndian.AppendUint32(nil, 2_000_000_000)) {
		t.Error("寶庫金額應該最多顯示 20 億")
	}
	if Itoa(-12) != "-12" {
		t.Error(Itoa(-12))
	}
}

func TestYesNoTradeUsesCounter(t *testing.T) {
	_, _, sess := soloDeps(t)
	sendYesNoDialog(sess, 252, "乙")
	sendYesNoDialog(sess, 252, "乙")
	out := sent(sess)
	if len(out) != 2 || bytes.Equal(out[0], out[1]) {
		t.Error("兩次交易詢問要有不同的序號")
	}
}

func TestDynamicHypertextArgs(t *testing.T) {
	_, _, sess := soloDeps(t)
	SendDynamicHypertext(sess, 1, "%0", "ARG7")
	if !anyContains(sent(sess), packet.S_OPCODE_HYPERTEXT, []byte("ARG7")) {
		t.Error("參數沒有寫進對話")
	}
}

func TestPrivateShopItemNames(t *testing.T) {
	if got := buildShopItemName(&world.InvItem{Name: "長劍", EnchantLvl: 7}, 3); got != "+7 長劍 (3)" {
		t.Error(got)
	}
	if a, b := BuildShopAction(1, nil), BuildShopAction(1, []byte("賣劍")); len(b) <= len(a) {
		t.Error("招牌沒有寫進封包")
	}
}

func TestGMRefusedText(t *testing.T) {
	if got := gmRefused("沒有權限").Error(); !strings.Contains(got, "沒有權限") {
		t.Error(got)
	}
}
