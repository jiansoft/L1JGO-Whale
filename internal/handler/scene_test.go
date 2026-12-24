package handler_test

import (
	"testing"
	"time"

	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/net/packet"
	"github.com/l1jgo/server/internal/persist"
	"github.com/l1jgo/server/internal/world"
)

// 旅館房間共用同一張地圖：拿同一把鑰匙的人看得到、聽得到彼此，別的房間的人不行；離開旅館後恢復正常。
func TestInnRoomsArePrivate(t *testing.T) {
	deps := newServerDeps(t)
	const innNpc = int32(70012)
	deps.InnRooms[innNpc] = map[int32]*persist.InnRoom{
		0: {NpcID: innNpc, KeyID: 9001}, 1: {NpcID: innNpc, RoomNumber: 1, KeyID: 9002},
	}
	deps.World.AddNpc(&world.NpcInfo{ID: 800, NpcID: innNpc, Name: "旅館主人", X: 32600, Y: 32930})
	var guests []*world.PlayerInfo
	for i, keyID := range []int32{9001, 9001, 9002} {
		p, sess := newPlayer(t, deps, int32(i+1), string(rune('甲'+i)))
		key := give(t, deps, p, 40312, 1)
		key.InnNpcID, key.InnKeyID, key.InnDueTime = innNpc, keyID, time.Now().Add(time.Hour).Unix()
		deps.World.UpdatePosition(p.SessionID, 32600, 32931, 0, 0)
		handler.HandleNpcAction(sess, request(int32(800), "enter"), deps)
		if p.MapID != 16384 || p.ShowID != -keyID {
			t.Fatalf("進房後 map=%d show=%d", p.MapID, p.ShowID)
		}
		guests = append(guests, p)
	}
	host, mate, stranger := guests[0], guests[1], guests[2]
	drain(mate.Session)
	drain(stranger.Session)
	handler.HandleChat(host.Session, request(byte(handler.ChatNormal), "hi"), deps)
	if !hasOpcode(drain(mate.Session), packet.S_OPCODE_SAY) || hasOpcode(drain(stranger.Session), packet.S_OPCODE_SAY) {
		t.Error("只有同房的人聽得到")
	}

	// GM 傳送到房客身邊會進到同一間，離開後看得到一般世界的人
	gm, gmSess := newPlayer(t, deps, 9, "管理員")
	gm.AccessLevel = 200
	handler.HandleGMCommand(gmSess, gm, ".goto "+stranger.Name, deps)
	if gm.ShowID != stranger.ShowID || gm.MapID != stranger.MapID {
		t.Errorf("GM 要進到同一間：show=%d map=%d", gm.ShowID, gm.MapID)
	}
	handler.TeleportPlayer(gmSess, gm, 33442, 32797, 4, 0, deps)
	if gm.ShowID != 0 {
		t.Error("離開旅館要清掉房間")
	}
	// 沒有鑰匙的人留在公共的房間
	stranger.Inv.Items[0].InnDueTime = 1
	if got := handler.SceneOn(stranger, 16384, deps); got != 0 {
		t.Errorf("鑰匙過期：%d", got)
	}
}

// 聊天組隊頻道：隊員都收得到，封鎖說話者的人與外人收不到；沒有聊天隊伍時不送出。
func TestChatPartyChannel(t *testing.T) {
	deps := newFlowDeps(t)
	a, _ := newPlayer(t, deps, 1, "甲")
	b, _ := newPlayer(t, deps, 2, "乙")
	c, _ := newPlayer(t, deps, 3, "丙")
	heard := func() (got [3]bool) {
		for _, p := range []*world.PlayerInfo{a, b, c} {
			drain(p.Session)
		}
		a.ChatLines = 0
		handler.HandleChat(a.Session, request(byte(handler.ChatBuddy), "hello"), deps)
		for i, p := range []*world.PlayerInfo{a, b, c} {
			for _, pkt := range drain(p.Session) {
				got[i] = got[i] || pkt[0] == packet.S_OPCODE_SAY && pkt[1] == 14
			}
		}
		return got
	}
	if got := heard(); got != [3]bool{} {
		t.Errorf("沒有隊伍：%v", got)
	}
	deps.World.ChatParties.CreateParty(a.CharID, b.CharID)
	if got := heard(); got != [3]bool{true, true, false} {
		t.Errorf("隊員聽得到：%v", got)
	}
	a.Silenced = true
	if got := heard(); got != [3]bool{} {
		t.Errorf("沉默中不能說話：%v", got)
	}
}

// 射出去的東西：一般是箭，沙哈之弓沒帶箭時是魔法箭，某些變身用自己的。
func TestArrowGfx(t *testing.T) {
	p := &world.PlayerInfo{}
	arrow := &world.InvItem{}
	if got := handler.ArrowGfx(p, arrow); got != 66 {
		t.Errorf("一般的箭：%d", got)
	}
	p.Equip.Set(world.SlotWeapon, &world.InvItem{ItemID: 190})
	if a, b := handler.ArrowGfx(p, arrow), handler.ArrowGfx(p, nil); a != 66 || b != 2349 {
		t.Errorf("沙哈之弓 有箭=%d 沒箭=%d", a, b)
	}
	for poly, want := range map[int32]int32{8719: 8721, 8900: 8904, 8913: 8916} {
		if p.TempCharGfx = poly; handler.ArrowGfx(p, nil) != want {
			t.Errorf("外型 %d：%d", poly, handler.ArrowGfx(p, nil))
		}
	}
}
