package handler

import (
	"encoding/binary"
	"testing"

	l1net "github.com/l1jgo/server/internal/net"
	"github.com/l1jgo/server/internal/net/packet"
	"github.com/l1jgo/server/internal/world"
	"go.uber.org/zap"
)

// MISS-P1-009 求婚（C_Propose mode=0）對齊 Java 測試。
// 涵蓋四個 Java 行為差異：
//  1) 亡靈/死亡狀態靜默 return
//  2) 同性不可結婚 → S_ServerMessage(661)
//  3) 雙方等級總和 < 50 → S_SystemMessage 字串（非 661）
//  4) 教堂檢查置於最後，雙方任一不在教堂 → S_SystemMessage 字串

// newMarriageTestSetup 建立一對面對面、教堂內、互有戒指的玩家。
func newMarriageTestSetup(t *testing.T) (*Deps, *world.PlayerInfo, *world.PlayerInfo) {
	t.Helper()
	ws := world.NewState()

	a := &world.PlayerInfo{
		SessionID: 1,
		Session:   newHandlerTestSession(t, 1),
		CharID:    100,
		Name:      "alice",
		Sex:       1, // female
		Level:     30,
		MapID:     4,
		X:         33975,
		Y:         33363,
		Heading:   0, // yiwei FaceToFace: heading 0 → 對象在 (33975, 33362)
		Inv:       world.NewInventory(),
	}
	a.Inv.AddItem(40901, 1, "ring", 0, 0, false, 0)
	ws.AddPlayer(a)

	b := &world.PlayerInfo{
		SessionID: 2,
		Session:   newHandlerTestSession(t, 2),
		CharID:    200,
		Name:      "bob",
		Sex:       0, // male
		Level:     30,
		MapID:     4,
		X:         33975,
		Y:         33362, // 在 alice 朝向方向
		Heading:   4,
		Inv:       world.NewInventory(),
	}
	b.Inv.AddItem(40902, 1, "ring", 0, 0, false, 0)
	ws.AddPlayer(b)

	deps := &Deps{World: ws, Log: zap.NewNop()}
	return deps, a, b
}

// 將 C_Propose 模式包成 packet.Reader。
func buildProposePacket(mode byte) *packet.Reader {
	body := []byte{mode}
	return packet.NewReader(append([]byte{0x00}, body...))
}

// MISS-P1-009: 成功路徑 → 目標收到 S_Message_YN(654)。
func TestHandleMarriageProposeSendsYesNoToTarget(t *testing.T) {
	deps, a, b := newMarriageTestSetup(t)

	HandleMarriage(a.Session, buildProposePacket(0), deps)

	if b.PendingYesNoType != 654 {
		t.Fatalf("目標應收到 PendingYesNoType=654，實際=%d", b.PendingYesNoType)
	}
	if b.PendingYesNoData != a.CharID {
		t.Fatalf("PendingYesNoData 應為求婚者 CharID=%d，實際=%d", a.CharID, b.PendingYesNoData)
	}
	if hasServerMessageInSession(a.Session, 661) {
		t.Fatalf("成功流程不應送 661 給求婚者")
	}
}

func TestHandleMarriageProposeUsesYiweiFaceToFaceDirectionLikeJava(t *testing.T) {
	deps, a, b := newMarriageTestSetup(t)

	HandleMarriage(a.Session, buildProposePacket(0), deps)

	if b.PendingYesNoType != 654 || b.PendingYesNoData != a.CharID {
		t.Fatalf("yiwei heading 0 面前的玩家應收到求婚 Y/N，Pending=(%d,%d)",
			b.PendingYesNoType, b.PendingYesNoData)
	}
}

// MISS-P1-009: 同性求婚 → S_ServerMessage(661)，不送 Y/N 給對象。
func TestHandleMarriageProposeRejectsSameSex(t *testing.T) {
	deps, a, b := newMarriageTestSetup(t)
	b.Sex = a.Sex

	HandleMarriage(a.Session, buildProposePacket(0), deps)

	if !hasServerMessageInSession(a.Session, 661) {
		t.Fatalf("同性求婚應送 S_ServerMessage(661)")
	}
	if b.PendingYesNoType != 0 {
		t.Fatalf("同性求婚目標不應收到 Y/N，實際 PendingYesNoType=%d", b.PendingYesNoType)
	}
}

// MISS-P1-009: 等級總和 < 50 → S_SystemMessage 文字，而非 661。
func TestHandleMarriageProposeLevelSumUsesSystemMessage(t *testing.T) {
	deps, a, b := newMarriageTestSetup(t)
	a.Level = 10
	b.Level = 10

	HandleMarriage(a.Session, buildProposePacket(0), deps)

	pkts := drainHandlerTestPackets(a.Session)
	if !hasSystemMessage(pkts) {
		t.Fatalf("等級總和不足應送 S_SystemMessage（type=9），實際 packets=%d", len(pkts))
	}
	for _, p := range pkts {
		if isServerMessage(p, 661) {
			t.Fatalf("等級總和不足應送 S_SystemMessage 而非 S_ServerMessage 661")
		}
	}
}

// MISS-P1-009: 教堂外求婚 → S_SystemMessage 文字「必須在教堂中才能進行」。
// 玩家從一開始就放在教堂外（避免 AOI 索引與位置不同步）。
func TestHandleMarriageProposeOutOfChurchUsesSystemMessage(t *testing.T) {
	ws := world.NewState()
	a := &world.PlayerInfo{
		SessionID: 1, Session: newHandlerTestSession(t, 1),
		CharID: 100, Name: "alice", Sex: 1, Level: 30,
		MapID: 4, X: 32000, Y: 32000, Heading: 0,
		Inv: world.NewInventory(),
	}
	a.Inv.AddItem(40901, 1, "ring", 0, 0, false, 0)
	ws.AddPlayer(a)
	b := &world.PlayerInfo{
		SessionID: 2, Session: newHandlerTestSession(t, 2),
		CharID: 200, Name: "bob", Sex: 0, Level: 30,
		MapID: 4, X: 32000, Y: 31999, Heading: 4,
		Inv: world.NewInventory(),
	}
	b.Inv.AddItem(40902, 1, "ring", 0, 0, false, 0)
	ws.AddPlayer(b)
	deps := &Deps{World: ws, Log: zap.NewNop()}

	HandleMarriage(a.Session, buildProposePacket(0), deps)

	pkts := drainHandlerTestPackets(a.Session)
	if !hasSystemMessage(pkts) {
		t.Fatalf("教堂外求婚應送 S_SystemMessage（type=9）")
	}
	for _, p := range pkts {
		if isServerMessage(p, 661) {
			t.Fatalf("教堂外應送 S_SystemMessage，不應送 S_ServerMessage 661")
		}
	}
}

// MISS-P1-009: 死亡時求婚應靜默 return（無 Y/N、無錯誤訊息）。
func TestHandleMarriageProposeWhenDeadSilent(t *testing.T) {
	deps, a, b := newMarriageTestSetup(t)
	a.Dead = true

	HandleMarriage(a.Session, buildProposePacket(0), deps)

	if b.PendingYesNoType != 0 {
		t.Fatalf("死亡狀態求婚不應觸發 Y/N")
	}
	pkts := drainHandlerTestPackets(a.Session)
	for _, p := range pkts {
		if isServerMessage(p, 661) || isServerMessage(p, 658) || isServerMessage(p, 659) || isServerMessage(p, 660) {
			t.Fatalf("死亡狀態求婚不應送出任何 S_ServerMessage")
		}
	}
}

// --- 封包工具 ---

// isServerMessage 檢測 S_ServerMessage 封包（opcode S_OPCODE_MESSAGE_CODE + writeH(msgID)）。
func isServerMessage(pkt []byte, msgID uint16) bool {
	if len(pkt) < 3 || pkt[0] != packet.S_OPCODE_MESSAGE_CODE {
		return false
	}
	return binary.LittleEndian.Uint16(pkt[1:3]) == msgID
}

// hasSystemMessage 檢測是否含 S_SystemMessage 封包（S_OPCODE_MESSAGE，第二 byte = type 9）。
// 字串本身已轉成客戶端編碼（Big5），無法用 UTF-8 needle 比對，僅檢查封包型別。
func hasSystemMessage(pkts [][]byte) bool {
	for _, p := range pkts {
		if len(p) >= 2 && p[0] == packet.S_OPCODE_MESSAGE && p[1] == 9 {
			return true
		}
	}
	return false
}

func hasServerMessageInSession(sess *l1net.Session, msgID uint16) bool {
	for _, p := range drainHandlerTestPackets(sess) {
		if isServerMessage(p, msgID) {
			return true
		}
	}
	return false
}

// 求婚被拒的各種理由都送出提示，且不向對方發出詢問。
func TestMarriageRefusalsAndDivorce(t *testing.T) {
	cases := map[string]func(deps *Deps, a, b *world.PlayerInfo){
		"自己已婚":   func(_ *Deps, a, _ *world.PlayerInfo) { a.PartnerID = 9 },
		"對方已婚":   func(_ *Deps, _, b *world.PlayerInfo) { b.PartnerID = 9 },
		"面前沒人":   func(_ *Deps, a, _ *world.PlayerInfo) { a.Heading = 4 },
		"自己沒戒指":  func(_ *Deps, a, _ *world.PlayerInfo) { a.Inv = world.NewInventory() },
		"對方沒戒指":  func(_ *Deps, _, b *world.PlayerInfo) { b.Inv = nil },
		"等級總和不足": func(_ *Deps, a, b *world.PlayerInfo) { a.Level, b.Level = 1, 1 },
	}
	for name, setup := range cases {
		t.Run(name, func(t *testing.T) {
			deps, a, b := newMarriageTestSetup(t)
			setup(deps, a, b)
			HandleMarriage(a.Session, buildProposePacket(0), deps)
			if b.PendingYesNoType != 0 {
				t.Fatal("不應向對方發出求婚詢問")
			}
			if len(sent(a.Session)) == 0 {
				t.Fatal("應告知被拒原因")
			}
		})
	}

	deps, a, b := newMarriageTestSetup(t)
	HandleMarriage(a.Session, buildProposePacket(1), deps)
	if a.PendingYesNoType != 0 {
		t.Fatal("未婚不可詢問離婚")
	}
	a.PartnerID = b.CharID
	HandleMarriage(a.Session, buildProposePacket(1), deps)
	if a.PendingYesNoType != 653 {
		t.Fatalf("離婚詢問=%d", a.PendingYesNoType)
	}
	if FindRingID(a) != 40901 || IsMarriageRing(40900) || !IsMarriageRing(40908) {
		t.Fatal("戒指判定錯誤")
	}

	// 沒有結婚系統時，回應一律忽略
	HandleMarriageAccept(a.Session, a, b.CharID, true, deps)
	HandleDivorceConfirm(a.Session, a, true, deps)
	if a.PartnerID != b.CharID {
		t.Fatal("婚姻狀態不應改變")
	}

	// 傳送：配偶離線、對方配偶不是自己時都留在原地
	ring := a.Inv.FindByItemID(40901)
	startX, startY := a.X, a.Y
	for _, partner := range []int32{0, 999, b.CharID} {
		a.PartnerID = partner
		sent(a.Session)
		HandleRingTeleport(a.Session, a, ring, deps)
		if a.X != startX || a.Y != startY || len(sent(a.Session)) == 0 {
			t.Fatalf("配偶=%d 不應傳送", partner)
		}
	}
	b.PartnerID, b.X, b.Y = a.CharID, 32800, 32800
	b.MapID = 15 // 不在 0、4、304 的地圖去不了
	sent(a.Session)
	HandleRingTeleport(a.Session, a, ring, deps)
	if a.X != startX || a.Y != startY || len(sent(a.Session)) == 0 {
		t.Fatal("配偶在別的地圖不該傳送")
	}
	b.MapID = a.MapID
	HandleRingTeleport(a.Session, a, ring, deps)
	if a.X == startX && a.Y == startY {
		t.Fatal("配偶在線應傳送到身邊")
	}
}
