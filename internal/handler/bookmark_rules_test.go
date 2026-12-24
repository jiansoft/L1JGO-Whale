package handler_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/net/packet"
)

// 只有允許的地圖能記憶座標，攻城區與血盟小屋也不行；GM 不受限。
func TestBookmarkOnlyWhereAllowed(t *testing.T) {
	deps := newServerDeps(t)
	tiles := t.TempDir()
	for _, name := range []string{"4.txt", "53.txt"} { // 只需要地圖設定，不需要地形
		if err := os.WriteFile(filepath.Join(tiles, name), []byte("0\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	deps.MapData = must[*data.MapDataTable](t)(data.LoadMapData("../../data/yaml/map_list.yaml", tiles))
	deps.Castles = must[*data.CastleTable](t)(data.LoadCastleTable("../../data/yaml/castles.yaml"))
	p, sess := newPlayer(t, deps, 1, "甲")
	house := deps.Houses.Get(262145)

	for _, tt := range []struct {
		name  string
		mapID int16
		x, y  int32
		gm    bool
		ok    bool
	}{
		{"亞丁大陸", 4, 33001, 32300, false, true},
		{"奇岩地監", 53, 32700, 32800, false, false},
		{"肯特城攻城區", 4, 33100, 32730, false, false},
		{"血盟小屋", house.MapID, house.X1, house.Y1, false, false},
		{"GM 在攻城區", 4, 33100, 32730, true, true},
		{"GM 在地監", 53, 32700, 32800, true, true},
	} {
		p.Bookmarks, p.AccessLevel = nil, 0
		if tt.gm {
			p.AccessLevel = 200
		}
		p.MapID, p.X, p.Y = tt.mapID, tt.x, tt.y
		drain(sess)
		handler.HandleBookmark(sess, request("點"), deps)
		if got := len(p.Bookmarks) == 1; got != tt.ok {
			t.Errorf("%s：記憶成功=%v，應為 %v", tt.name, got, tt.ok)
		}
		if pkts := drain(sess); !tt.ok && (len(pkts) != 1 || !contains(pkts, packet.S_OPCODE_MESSAGE_CODE, []byte{214, 0})) {
			t.Errorf("%s：應提示不能標記：%v", tt.name, pkts)
		}
	}
}
