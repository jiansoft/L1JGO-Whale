package handler

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/net/packet"
	"github.com/l1jgo/server/internal/world"
)

type warSpy struct{ castleSpy }

func (warSpy) IsWarNow(castleID int32) bool { return castleID != 0 }

// 盟員要在可以傳送的地圖才過得去；盟主要在大陸這類地圖，城堡範圍裡只有攻城時叫得到人，面前還要有空位。
func TestCallClanOnlyWhereAllowed(t *testing.T) {
	dir := t.TempDir()
	open := strings.Repeat("3,3,3,3,3,3,3,3,3,3\n", 10)
	for name, tiles := range map[string]string{"4.txt": open, "7.txt": open, "53.txt": open, "400.txt": open, "304.txt": strings.ReplaceAll(open, "3", "0")} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(tiles), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	list := "maps:\n"
	for _, id := range []string{"4", "7", "304", "400"} {
		list += "  - {map_id: " + id + ", name: 圖, start_x: 100, end_x: 109, start_y: 100, end_y: 109, escapable: true}\n"
	}
	list += "  - {map_id: 53, name: 出不去, start_x: 100, end_x: 109, start_y: 100, end_y: 109, escapable: false}\n"
	listPath := writeHandlerTestYAML(t, dir, "map_list.yaml", list)
	castles := loadYAML(t, data.LoadCastleTable, "castles:\n  - {id: 1, war_area: {x1: 107, x2: 109, y1: 100, y2: 109, map: 4}}\n"+
		"  - {id: 6, war_area: {x1: 107, x2: 109, y1: 100, y2: 109, map: 7}}\n")

	for _, tt := range []struct {
		name     string
		from, to int16 // 盟員與盟主在哪張地圖
		x        int32 // 盟主站在哪裡
		war, gm  bool
		crowded  bool // 盟主面前站了人
		msg      byte // 0 是傳送過去
	}{
		{name: "從大洞穴叫回大陸", from: 400, to: 4, x: 103},
		{name: "盟員在不能傳送的地圖", from: 53, to: 4, x: 103, msg: 647 & 0xff},
		{name: "GM 不受限", from: 53, to: 4, x: 103, gm: true},
		{name: "盟主在地監裡", from: 400, to: 7, x: 103, msg: 79},
		{name: "盟主在城堡範圍裡", from: 400, to: 4, x: 108, msg: 79},
		{name: "攻城時可以叫進城堡範圍", from: 400, to: 4, x: 108, war: true},
		{name: "城堡在別的地圖，攻城時也不行", from: 400, to: 7, x: 108, war: true, msg: 79},
		{name: "盟主面前站了人", from: 400, to: 4, x: 103, crowded: true, msg: 627 & 0xff},
		{name: "盟主面前是牆", from: 400, to: 304, x: 103, msg: 627 & 0xff},
	} {
		maps, err := data.LoadMapData(listPath, dir) // 站過的格子會記在地圖上，每次都重新讀
		if err != nil {
			t.Fatal(err)
		}
		deps, member, sess := soloDeps(t)
		deps.MapData, deps.Castles = maps, castles
		if tt.war {
			deps.Castle = warSpy{}
		}
		caller := joinWorld(t, deps, 2, "盟主")
		member.ClanID, caller.ClanID = 5, 5
		if tt.gm {
			member.AccessLevel = 200
		}
		deps.World.UpdatePosition(member.SessionID, 105, 105, tt.from, 0)
		deps.World.UpdatePosition(caller.SessionID, tt.x, 105, tt.to, 4) // 面向南邊
		if tt.crowded {
			deps.World.UpdatePosition(joinWorld(t, deps, 3, "路人").SessionID, tt.x, 106, tt.to, 0)
		}
		sent(sess)
		handleCallClanYesNo(sess, member, caller.CharID, true, deps)
		if moved := member.MapID == tt.to && member.X == tt.x && member.Y == 106; moved != (tt.msg == 0) {
			t.Errorf("%s：盟員在 (%d,%d,%d)", tt.name, member.X, member.Y, member.MapID)
		}
		if tt.msg != 0 && !anyContains(sent(sess), packet.S_OPCODE_MESSAGE_CODE, []byte{tt.msg}) {
			t.Errorf("%s：沒有告訴盟員為什麼過不去", tt.name)
		}
	}
}

// 盟主不在了，或已經不是同一個血盟，答應了也不會動。
func TestCallClanFromStranger(t *testing.T) {
	deps, member, sess := soloDeps(t)
	other := joinWorld(t, deps, 2, "別人")
	member.ClanID, other.ClanID = 5, 6
	at := world.PlayerInfo{X: member.X, Y: member.Y}
	for _, caller := range []int32{other.CharID, 99} {
		if handleCallClanYesNo(sess, member, caller, true, deps); member.X != at.X || member.Y != at.Y || len(sent(sess)) != 0 {
			t.Errorf("呼喚的人是 %d，盟員卻到了 (%d,%d)", caller, member.X, member.Y)
		}
	}
}
