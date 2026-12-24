package system

import (
	"bytes"
	"slices"
	"strconv"
	"testing"

	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/net/packet"
	"github.com/l1jgo/server/internal/world"
)

// 萊思利、巴尼亞、梅琳與兩位初級傳送師：對話頁上的每個按鈕都要能傳送，
// 扣的錢和頁面上寫的一樣，落點要站得了人。
func TestVillageTeleporters(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")
	home := world.KnownPos{X: p.X, Y: p.Y}
	arrive := NewScrollTeleportSystem(w.deps.World, w.deps)
	for _, tt := range []struct {
		npcID   int32
		page    string   // 列出價格的頁面；空白代表沒有價格頁，收費看 price
		buttons []string // 照客戶端對話檔的順序
		price   int32
	}{
		{npcID: 50039, page: "teleportURL", buttons: []string{
			"dwarf-giran", "dwarf-oren", "dwarf-kent", "dwarf-heine", "dwarf-gludin", "dwarf-silver", "dwarf-aden",
			"dwarf-woods", "dwarf-willow", "dwarf-grape", "dwarf-lowful", "dwarf-chaos", "dwarf-island", "dwarf-diad"}},
		{npcID: 50039, page: "teleportURLA", buttons: []string{
			"dwarf-dragon", "dwarf-girdun", "dwarf-mirr", "dwarf-gypsy", "dwarf-train", "dwarf-gludun",
			"dwarf-oasis", "dwarf-eva", "dwarf-under", "dwarf-reed"}},
		{npcID: 50001, buttons: []string{"elvenforest-in"}},
		{npcID: 50004, buttons: []string{"hidden-velley-for-newbie"}},
		{npcID: 50010, buttons: []string{"talking-island-for-newbie"}},
		{npcID: 81287, buttons: []string{"giranD"}, price: 1000},
	} {
		npc := w.npc(t, tt.npcID, home.X, home.Y+1)
		prices := slices.Repeat([]int32{tt.price}, len(tt.buttons))
		if tt.page != "" {
			prices = shownPrices(t, w, p, npc, tt.page)
		}
		if len(prices) < len(tt.buttons) { // 資料多附一個客戶端頁面沒有的妖精森林價格
			t.Fatalf("%s 的 %s 有 %d 個按鈕、%d 個價格", npc.Name, tt.page, len(tt.buttons), len(prices))
		}
		for i, name := range tt.buttons {
			p.Inv = world.NewInventory()
			give(t, w.deps, p, world.AdenaItemID, 10_000)
			handler.HandleNpcAction(p.Session, reqBytes(npc.ID, "teleport "+name), w.deps)
			for range 2 {
				w.drain()
				arrive.Update(0)
			}
			dest := w.deps.Teleports.Get(tt.npcID, "teleport "+name)
			if dest == nil || p.X != dest.X || p.Y != dest.Y || p.MapID != dest.MapID {
				t.Fatalf("%s 的 %s 沒有把人送到目的地：%d,%d 地圖 %d", npc.Name, name, p.X, p.Y, p.MapID)
			}
			if got := 10_000 - countOf(p, world.AdenaItemID); got != prices[i] {
				t.Errorf("%s 的 %s 收了 %d，頁面寫 %d", npc.Name, name, got, prices[i])
			}
			w.deps.MapData.SetImpassable(p.MapID, p.X, p.Y, false) // 自己站著的格子
			if !w.deps.MapData.IsPassablePoint(p.MapID, p.X, p.Y) {
				t.Errorf("%s 的 %s 落點 %d,%d 站不了人", npc.Name, name, p.X, p.Y)
			}
			w.drain()
			w.deps.World.UpdatePosition(p.SessionID, home.X, home.Y, sweepMap, 0)
		}
		w.deps.World.RemoveNpc(npc.ID)
	}
}

// shownPrices 打開傳送師的價格頁，回傳玩家看到的價格。
func shownPrices(t *testing.T, w *fullWorld, p *world.PlayerInfo, npc *world.NpcInfo, page string) (prices []int32) {
	t.Helper()
	w.drain()
	handler.HandleNpcAction(p.Session, reqBytes(npc.ID, page), w.deps)
	for _, pk := range drainSkillTestPackets(p.Session) {
		if pk[0] != packet.S_OPCODE_HYPERTEXT {
			continue
		}
		body := bytes.SplitN(pk[5:], []byte{0}, 2)[1] // 物件編號、頁名之後是旗標與數量
		for _, s := range bytes.SplitN(body[4:], []byte{0}, int(body[2])+1)[:body[2]] {
			n, err := strconv.Atoi(string(s))
			if err != nil {
				t.Fatal(err)
			}
			prices = append(prices, int32(n))
		}
	}
	return prices
}
