package system

import (
	"strings"
	"testing"
	"time"

	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/net/packet"
	"github.com/l1jgo/server/internal/world"
)

const (
	itemTimedDagger int32 = 231   // 蒼天匕首：可用 300000 秒
	itemAncientKey  int32 = 40533 // 古代鑰匙（下半部）：不能刪除
)

// 時限裝備只有穿在身上才扣時間，用完就消失；詛咒也擋不住。
func TestTimedEquipmentCountsDownWhileWorn(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")
	resetPlayer(p, 0)
	eq := w.deps.Equip.(*EquipSystem)
	info := w.deps.Items.Get(itemTimedDagger)
	dagger := give(t, w.deps, p, itemTimedDagger, 1)
	dagger.Identified = true
	name := func() string { return handler.BuildViewName(dagger, info) }

	tickTimedEquipment(p, w.deps)
	if dagger.RemainTime != 0 || !strings.HasSuffix(name(), "[83時20分]") {
		t.Fatalf("還沒穿過時不扣時間：剩 %d，名稱 %s", dagger.RemainTime, name())
	}

	sword := give(t, w.deps, p, 35, 1) // 沒有時限的武器
	p.Equip.Set(world.SlotWeapon, sword)
	tickTimedEquipment(p, w.deps)
	if sword.RemainTime != 0 {
		t.Fatal("沒有時限的武器不應計時")
	}

	sword.Equipped = false
	p.Equip.Set(world.SlotWeapon, dagger)
	dagger.Equipped = true
	tickTimedEquipment(p, w.deps)
	if dagger.RemainTime != info.MaxUseTime-1 {
		t.Fatalf("第一次穿上開始計算：剩 %d", dagger.RemainTime)
	}
	dagger.RemainTime, p.Dirty = 61, false
	tickTimedEquipment(p, w.deps)
	if dagger.RemainTime != 60 || !p.Dirty || !strings.HasSuffix(name(), "($9) [0時1分]") {
		t.Fatalf("每分鐘要存檔並更新名稱：剩 %d Dirty=%v 名稱 %s", dagger.RemainTime, p.Dirty, name())
	}

	eq.UnequipSlot(p.Session, p, world.SlotWeapon)
	tickTimedEquipment(p, w.deps)
	if dagger.RemainTime != 60 {
		t.Fatalf("脫下後不扣時間：剩 %d", dagger.RemainTime)
	}

	p.Equip.Set(world.SlotWeapon, dagger)
	dagger.Equipped, dagger.Bless, dagger.RemainTime = true, 2, 1
	w.drain()
	buffs := NewBuffTickSystem(w.deps.World, w.deps)
	for range 5 { // 5 tick = 1 秒
		buffs.Update(200 * time.Millisecond)
	}
	if p.Equip.Weapon() != nil || p.Inv.FindByObjectID(dagger.ObjectID) != nil {
		t.Fatal("時間用完應從身上與背包消失")
	}
	tickTimedEquipment(&world.PlayerInfo{}, w.deps) // 沒有背包時不處理
}

// 時限裝備存進倉庫再領出來，剩餘時間不能重置。
func TestRemainTimeSurvivesWarehouse(t *testing.T) {
	row := warehouseItemFromInvItem("a", "b", 3, &world.InvItem{ObjectID: 5, ItemID: itemTimedDagger, Count: 1, RemainTime: 777}, 1)
	back := &world.InvItem{}
	copyWarehouseCacheState(back, warehouseCacheFromPersistItem(row, nil))
	if row.RemainTime != 777 || back.RemainTime != 777 {
		t.Fatalf("存入 %d、領出 %d", row.RemainTime, back.RemainTime)
	}
}

// 任務道具不能刪除。
func TestCantDeleteItemStays(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")
	key := give(t, w.deps, p, itemAncientKey, 1)
	w.deps.ItemGround.DestroyItem(p.Session, p, key.ObjectID, 1)
	w.drain()
	if total(p, itemAncientKey) != 1 {
		t.Fatal("不能刪除的道具被刪掉了")
	}
}

// 傳送卷軸要遵守地圖限制：書籤看能不能離開，隨機看能不能瞬移；被擋時不消耗。
func TestTeleportScrollObeysMapRules(t *testing.T) {
	const (
		kentDungeon int16 = 240 // 可以離開，不能瞬移
		fishingPool int16 = 5300
		tower       int16 = 3301 // 要有通行證
	)
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")
	sys := NewItemUseSystem(w.deps)
	p.Bookmarks = []world.Bookmark{{ID: 7, Name: "村", X: 33442, Y: 32800, MapID: 4}}
	scroll := give(t, w.deps, p, 40100, 100)
	for _, tt := range []struct {
		name     string
		mapID    int16
		bookmark int32
		gm       bool
		permit   bool
		want     bool
	}{
		{"肯特城地監隨機", kentDungeon, 0, false, false, false},
		{"肯特城地監書籤", kentDungeon, 7, false, false, true},
		{"釣魚池書籤", fishingPool, 7, false, false, false},
		{"釣魚池隨機", fishingPool, 0, false, false, false},
		{"GM 不受限制", fishingPool, 7, true, false, true},
		{"傲慢之塔沒有通行證", tower, 7, false, false, false},
		{"傲慢之塔有通行證", tower, 7, false, true, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			mi := w.deps.MapData.GetInfo(tt.mapID)
			w.deps.World.UpdatePosition(p.SessionID, mi.StartX+40, mi.StartY+40, tt.mapID, 0)
			p.AccessLevel = 0
			if tt.gm {
				p.AccessLevel = 200
			}
			if tt.permit {
				p.Inv.AddItem(84071, 1, "傲慢之塔傳送符", 0, 0, true, 1)
			}
			before := scroll.Count
			pkt := packet.NewWriterWithOpcode(packet.C_OPCODE_USE_ITEM)
			pkt.WriteH(uint16(p.MapID))
			pkt.WriteD(tt.bookmark)
			sys.UseTeleportScroll(p.Session, packet.NewReader(pkt.Bytes()), p, scroll)
			w.drain()
			if moved := p.MapID == 4; moved != tt.want || (before-scroll.Count == 1) != tt.want {
				t.Errorf("傳走=%v 消耗=%d，應為 %v", moved, before-scroll.Count, tt.want)
			}
		})
	}
}

// 全體傳送術的卷軸連同 3 格內的血盟成員一起傳送。
func TestMassTeleportScrollBringsClan(t *testing.T) {
	w := newFullWorld(t)
	p, mate, asked := w.player(t, 1, "甲"), w.player(t, 2, "乙"), w.player(t, 3, "丙")
	for _, m := range []*world.PlayerInfo{p, mate, asked} {
		m.ClanID = 7
		w.deps.World.UpdatePosition(m.SessionID, sweepX, sweepY, sweepMap, 0)
	}
	mate.NoAskMassTeleport = true
	p.Bookmarks = []world.Bookmark{{ID: 7, Name: "村", X: sweepX + 6, Y: sweepY, MapID: sweepMap}}
	pkt := packet.NewWriterWithOpcode(packet.C_OPCODE_USE_ITEM)
	pkt.WriteH(uint16(p.MapID))
	pkt.WriteD(7)
	NewItemUseSystem(w.deps).UseTeleportScroll(p.Session, packet.NewReader(pkt.Bytes()), p, give(t, w.deps, p, itemMassTeleportScroll, 1))
	w.drain()
	if p.X != sweepX+6 || mate.X != sweepX+6 || asked.X != sweepX || asked.PendingYesNoType != 748 {
		t.Fatalf("甲 %d、乙 %d、丙 %d（詢問 %d）", p.X, mate.X, asked.X, asked.PendingYesNoType)
	}
}
