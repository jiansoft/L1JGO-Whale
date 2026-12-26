package system

import (
	"testing"

	"github.com/l1jgo/server/internal/net/packet"
	"github.com/l1jgo/server/internal/world"
)

// 隨機傳送不可以落在城堡範圍或盟屋裡：城牆中間有出不來的小空間，盟屋是別人的家。
func TestRandomTeleportAvoidsCastlesAndHouses(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")
	if w.deps.Castles == nil || w.deps.Houses == nil {
		t.Fatal("測試環境沒有城堡與盟屋資料")
	}
	for _, from := range [][2]int32{{33174, 32741}, {33430, 32800}} { // 肯特城牆裡、奇岩村莊（旁邊都是盟屋）
		moved := 0
		for range 2000 {
			p.X, p.Y, p.MapID = from[0], from[1], 4
			x, y := randomTeleportPoint(w.deps, p)
			if x == p.X && y == p.Y {
				continue // 找不到時留在原地
			}
			moved++
			if id := w.deps.Castles.GetCastleIDByArea(x, y, 4); id != 0 {
				t.Fatalf("從 %v 傳到第 %d 座城的範圍 (%d,%d)", from, id, x, y)
			}
			if h := w.deps.Houses.FindHouseAt(x, y, 4); h != nil {
				t.Fatalf("從 %v 傳進盟屋 %d (%d,%d)", from, h.HouseID, x, y)
			}
		}
		if moved < 1900 {
			t.Errorf("從 %v 出發 2000 次只有 %d 次傳得出去", from, moved)
		}
	}
}

// 瞬移卷軸：有書籤就到書籤，沒有就在附近隨機傳送，每次消耗一張。
func TestTeleportScrollBookmarkAndRandom(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")
	w.inField(t, p)
	sys := NewItemUseSystem(w.deps)
	p.Bookmarks = []world.Bookmark{{ID: 7, Name: "村", X: 33442, Y: 32800, MapID: 4}}
	scroll := give(t, w.deps, p, 40100, 3)
	use := func(bookmarkID int32) {
		pkt := packet.NewWriterWithOpcode(packet.C_OPCODE_USE_ITEM)
		pkt.WriteH(uint16(p.MapID))
		pkt.WriteD(bookmarkID)
		sys.UseTeleportScroll(p.Session, packet.NewReader(pkt.Bytes()), p, scroll)
		w.drain()
	}

	p.Dead = true
	use(7)
	p.Dead = false
	if total(p, 40100) != 3 {
		t.Fatal("死亡時不可消耗卷軸")
	}
	use(7)
	if p.X != 33442 || p.Y != 32800 || total(p, 40100) != 2 {
		t.Fatalf("書籤傳送：(%d,%d) 剩 %d", p.X, p.Y, total(p, 40100))
	}
	x, y := p.X, p.Y
	use(0)
	if total(p, 40100) != 1 || chebyshev32(x, y, p.X, p.Y) > 200 {
		t.Fatalf("隨機傳送：(%d,%d) 剩 %d", p.X, p.Y, total(p, 40100))
	}
	use(999) // 找不到的書籤視為隨機傳送，用掉最後一張
	if total(p, 40100) != 0 {
		t.Fatal("最後一張應消耗掉")
	}
}

// 馴服條件：不可馴服的怪、同時控制太多寵物、背包滿時，都不能動到野怪。
func TestTameRefusalsKeepTheMonster(t *testing.T) {
	f := newPetFlow(t)
	wild := func(npcID int32) *world.NpcInfo {
		n := f.npc(t, npcID, f.owner.X+1, f.owner.Y)
		n.HP = 1
		return n
	}
	try := func(n *world.NpcInfo, why string) {
		t.Helper()
		f.pets.TameNpc(f.owner.Session, f.owner, n)
		f.drain()
		if n.Dead || total(f.owner, petCollarNormal) != 0 {
			t.Errorf("%s 不應馴服成功", why)
		}
	}

	f.owner.ClassType, f.owner.Cha = 1, 60
	unknown := wild(wildDog)
	unknown.NpcID = 1
	try(unknown, "沒有模板的怪")
	try(wild(45005), "不可馴服的怪")

	f.owner.Cha = 5 // 每隻寵物都要 6 點魅力
	for range 40 {
		try(wild(45313), "魅力不足的虎男")
	}

	f.owner.Cha = 60
	for f.owner.Inv.Size() < 180 {
		f.owner.Inv.AddItem(99999998, 1, "佔位", 0, 0, false, 1)
	}
	try(wild(wildDog), "背包已滿")
}
