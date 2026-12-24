package handler_test

import (
	"testing"

	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/net/packet"
	"github.com/l1jgo/server/internal/world"
)

const (
	windowLocation = byte(0x0b)
	windowEmblem   = byte(0x2e)
	windowTown     = byte(0x30)
)

// 三個村莊的便利傳送：只有人在同一個村莊的安全區、而且能行動時才能用。
func TestTownTeleport(t *testing.T) {
	deps := newServerDeps(t)
	deps.MapData = must[*data.MapDataTable](t)(data.LoadMapData("../../data/yaml/map_list.yaml", "../../map"))
	p, sess := newPlayer(t, deps, 1, "甲")
	partner, _ := newPlayer(t, deps, 2, "乙")

	// use 從指定位置傳送，回報有沒有移動
	use := func(x, y int32, mapID int16, town, point uint16) bool {
		t.Helper()
		deps.World.UpdatePosition(p.SessionID, x, y, mapID, 0)
		drain(sess)
		handler.HandleWindows(sess, request(windowTown, town, point), deps)
		out := drain(sess)
		moved := p.X != x || p.Y != y || p.MapID != mapID
		if done := contains(out, packet.S_OPCODE_EVENT, []byte{packet.S_OPCODE_EVENT, 176, 1}); done != moved {
			t.Fatalf("(%d,%d) → 村莊 %d 地點 %d：移動=%v 通知=%v", x, y, town, point, moved, done)
		}
		if unlocked := contains(out, packet.S_OPCODE_PARALYSIS, []byte{packet.S_OPCODE_PARALYSIS, 7}); !moved && !unlocked {
			t.Fatal("不能傳送時要解除客戶端的鎖定")
		}
		return moved
	}

	const adenX, adenY = int32(34085), int32(33143) // 亞丁北邊，不會落在這裡的測試都從這裡出發
	for _, c := range []struct {
		name           string
		x, y           int32
		town, point    uint16
		x1, y1, x2, y2 int32
	}{
		{"亞丁北邊", 33975, 33250, 1, 0, 34079, 33136, 34090, 33150},
		{"亞丁中心", adenX, adenY, 1, 1, 33970, 33243, 33979, 33256},
		{"亞丁教堂", adenX, adenY, 1, 2, 33925, 33351, 33938, 33359},
		{"古魯丁北邊", 32625, 32795, 2, 0, 32615, 32719, 32625, 32725},
		{"古魯丁南邊", 32620, 32722, 2, 1, 32621, 32788, 32629, 32800},
		{"奇岩北邊", 33445, 32790, 3, 0, 33501, 32765, 33511, 32773},
		{"奇岩南邊", 33505, 32770, 3, 1, 33440, 32784, 33450, 32794},
	} {
		for range 10 {
			if !use(c.x, c.y, 4, c.town, c.point) {
				t.Fatalf("%s：應該可以傳送", c.name)
			}
			if p.X < c.x1 || p.X > c.x2 || p.Y < c.y1 || p.Y > c.y2 || p.MapID != 4 {
				t.Fatalf("%s：落點 (%d,%d) 地圖 %d 不在範圍內", c.name, p.X, p.Y, p.MapID)
			}
		}
	}

	for name, c := range map[string]struct {
		x, y        int32
		mapID       int16
		town, point uint16
	}{
		"沒有這個村莊":    {adenX, adenY, 4, 9, 0},
		"沒有這個地點":    {adenX, adenY, 4, 1, 3},
		"人在別的村莊":    {adenX, adenY, 4, 2, 0},
		"人在野外":      {33700, 33000, 4, 1, 0},
		"座標相同但別張地圖": {adenX, adenY, 0, 1, 0},
	} {
		if use(c.x, c.y, c.mapID, c.town, c.point) {
			t.Errorf("%s：不該傳送", name)
		}
	}
	for name, flag := range map[string]*bool{"死亡": &p.Dead, "麻痺": &p.Paralyzed, "睡眠": &p.Sleeped, "擺攤": &p.PrivateShop} {
		*flag = true
		if use(adenX, adenY, 4, 1, 1) {
			t.Errorf("%s時不該傳送", name)
		}
		*flag = false
	}

	// 交易中傳送會取消交易
	p.TradePartnerID, partner.TradePartnerID = partner.CharID, p.CharID
	if !use(adenX, adenY, 4, 1, 1) || p.TradePartnerID != 0 || partner.TradePartnerID != 0 {
		t.Error("交易中傳送要取消交易")
	}

	// 落點全部被占滿時留在原地
	for x := int32(33970); x <= 33979; x++ {
		for y := int32(33243); y <= 33256; y++ {
			deps.MapData.SetImpassable(4, x, y, true)
		}
	}
	if use(adenX, adenY, 4, 1, 1) {
		t.Error("沒有可站的格子時不該傳送")
	}
}

// 把座標傳給其他玩家：對方收到座標，傳送的人收到結果。
func TestShareLocation(t *testing.T) {
	deps := newServerDeps(t)
	deps.MapData = must[*data.MapDataTable](t)(data.LoadMapData("../../data/yaml/map_list.yaml", "../../map"))
	p, sess := newPlayer(t, deps, 1, "Alice")
	target, targetSess := newPlayer(t, deps, 2, "Bob")

	share := func(name string, mapID, x, y uint16) (own, other [][]byte) {
		drain(sess)
		drain(targetSess)
		handler.HandleWindows(sess, request(windowLocation, name, mapID, x, y, byte(5)), deps)
		return drain(sess), drain(targetSess)
	}
	replied := func(out [][]byte, msg uint16) bool {
		return contains(out, packet.S_OPCODE_MESSAGE_CODE, []byte{packet.S_OPCODE_MESSAGE_CODE, byte(msg), byte(msg >> 8)})
	}

	own, other := share("Bob", 4, 33440, 32800)
	want := append([]byte{packet.S_OPCODE_EVENT, 0x6f}, "Alice\x00"...)
	want = append(want, 4, 0, 0xa0, 0x82, 0x20, 0x80, 5)
	if !contains(other, packet.S_OPCODE_EVENT, want) || !replied(own, 1783) {
		t.Fatalf("對方收到 % x，自己收到 % x", other, own)
	}
	for name, c := range map[string]struct {
		to          string
		mapID, x, y uint16
	}{
		"沒有名字":  {"", 4, 33440, 32800},
		"地圖不存在": {"Bob", 29999, 33440, 32800},
		"超出地圖":  {"Bob", 4, 1, 1},
	} {
		if own, other := share(c.to, c.mapID, c.x, c.y); len(own)+len(other) != 0 {
			t.Errorf("%s：應該忽略，收到 % x／% x", name, own, other)
		}
	}
	if own, _ := share("Nobody", 4, 33440, 32800); !replied(own, 73) {
		t.Error("對方不在線上要有提示")
	}
	target.ExcludeList = []string{p.Name}
	if own, other := share("Bob", 4, 33440, 32800); !replied(own, 117) || len(other) != 0 {
		t.Error("被對方封鎖時不可送出")
	}
}

// 盟主開關盟徽顯示，盟員同步收到；盟員不能操作。
func TestEmblemSwitch(t *testing.T) {
	deps, leader, member, _ := clanFixture(t)
	clan := deps.World.Clans.GetClan(leader.ClanID)
	clan.EmblemStatus = 1
	set := func(p *world.PlayerInfo, on byte) [][]byte {
		drain(member.Session)
		handler.HandleWindows(p.Session, request(windowEmblem, on), deps)
		return drain(member.Session)
	}

	if out := set(member, 0); clan.EmblemStatus != 1 || len(out) != 0 {
		t.Fatal("盟員不可關閉盟徽")
	}
	for _, on := range []byte{0, 1} {
		out := set(leader, on)
		if clan.EmblemStatus != int16(on) || !contains(out, packet.S_OPCODE_EVENT, []byte{packet.S_OPCODE_EVENT, 173, 1, on}) {
			t.Fatalf("設為 %d：狀態=%d 盟員收到 % x", on, clan.EmblemStatus, out)
		}
	}
	defer failOn(t, connectFlowDB(t), "clans", "UPDATE")()
	if out := set(leader, 0); clan.EmblemStatus != 1 || len(out) != 0 {
		t.Fatal("寫入失敗時狀態不可改變")
	}
}
