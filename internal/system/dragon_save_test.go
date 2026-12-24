package system

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/persist"
)

// fakeDragonStore 把開著的門存在記憶體；err 不是 nil 時所有操作都失敗。
type fakeDragonStore struct {
	portals map[int16]persist.DragonPortal
	err     error
}

func (f *fakeDragonStore) LoadAll(context.Context) ([]persist.DragonPortal, error) {
	var list []persist.DragonPortal
	for _, p := range f.portals {
		list = append(list, p)
	}
	return list, f.err
}

func (f *fakeDragonStore) Save(_ context.Context, p persist.DragonPortal) error {
	if f.err == nil {
		f.portals[p.Slot] = p
	}
	return f.err
}

func (f *fakeDragonStore) Delete(_ context.Context, slot int16) error {
	if f.err == nil {
		delete(f.portals, slot)
	}
	return f.err
}

// restart 模擬伺服器重啟：世界裡的門與龍都消失，換一個新的副本系統從 store 載入。
func (f *dragonField) restart(store dragonStore, later time.Duration) {
	f.Helper()
	for _, npc := range f.deps.World.NpcList() {
		if npc.NpcID == valleyPortalNpc || slices.ContainsFunc(dragonLairs[:], func(l dragonLair) bool {
			return npc.NpcID == l.portalNpc || slices.Contains(l.dragons[:], npc.NpcID)
		}) {
			f.deps.World.RemoveNpc(npc.ID)
		}
	}
	now := f.sys.now().Add(later)
	f.sys = NewDragonSlayerSystem(f.deps)
	f.deps.DragonSlayer = f.sys
	f.sys.now = func() time.Time { return now }
	if err := f.sys.Load(f.Context(), store); err != nil {
		f.Fatal(err)
	}
}

// 打倒第一階段後重啟：門在原地重新出現，再次入場從第二階段開始，打完後不留紀錄。
func TestDragonSlayerResumesAfterRestart(t *testing.T) {
	f := newDragonField(t)
	store := &fakeDragonStore{portals: map[int16]persist.DragonPortal{}}
	f.restart(store, 0)
	lair := &dragonLairs[1]
	run := f.open(1)
	x, y, heading := run.portal.X, run.portal.Y, run.portal.Heading
	want := persist.DragonPortal{Slot: 6, X: x, Y: y, MapID: run.portal.MapID, Heading: heading, ExpiresAt: f.sys.now().Add(2 * time.Hour)}
	if got := store.portals[6]; len(store.portals) != 1 || got != want {
		t.Fatalf("開門時應存檔：%+v", store.portals)
	}

	slay := func(wait int, id int32) {
		t.Helper()
		f.seconds(wait)
		if run.dragon == nil || run.dragon.NpcID != id {
			t.Fatalf("應出現 %d：%+v", id, run.dragon)
		}
		f.deps.World.UpdatePosition(f.p.SessionID, run.dragon.X+1, run.dragon.Y, run.mapID(), 0)
		handleNpcDeath(run.dragon, f.p, nil, f.deps)
		f.seconds(1)
	}
	f.talk(f.p, lair.portalNpc)
	f.gate(f.p, 81303)
	slay(181, lair.dragons[0])
	left := f.sys.now().Add(time.Duration(run.life) * dragonTick)
	if got := store.portals[6]; got.Stage != 1 || got.ExpiresAt.Sub(left).Abs() > time.Second { // 存檔後又過了幾個 tick
		t.Fatalf("打倒一個階段應更新：%+v", got)
	}

	// 停機 30 分鐘後重啟，登入時已回到村莊
	expires := store.portals[6].ExpiresAt
	f.restart(store, 30*time.Minute)
	run = f.sys.runs[6]
	if run == nil || run.stage != 1 || run.sealed || run.begun || run.life != int(expires.Sub(f.sys.now())/dragonTick) {
		t.Fatalf("應從第二階段重新開放：%+v", run)
	}
	if p := run.portal; p.NpcID != lair.portalNpc || p.X != x || p.Y != y || p.Heading != heading || f.sys.FreeGates() != [4]bool{true, true} {
		t.Fatalf("門應在原地：%+v", p)
	}
	f.deps.World.UpdatePosition(f.p.SessionID, x, y+1, run.portal.MapID, 0)
	f.talk(f.p, lair.portalNpc)
	if f.p.MapID != 1011 {
		t.Fatalf("應能再次入場：%d", f.p.MapID)
	}
	f.gate(f.p, 81303)
	slay(62, lair.dragons[1])
	slay(62, lair.dragons[2])
	if _, ok := store.portals[6]; ok {
		t.Fatal("打倒最後的龍後不應再重開")
	}

	// 巨龍谷入口也要保留，時間到才移除
	f.seconds(40)
	if got := store.portals[valleySlot]; len(store.portals) != 1 || got.ExpiresAt != f.sys.now().Add(24*time.Hour) {
		t.Fatalf("應只剩巨龍谷入口：%+v", store.portals)
	}
	f.restart(store, 23*time.Hour)
	if v := f.sys.valley; v == nil || v.X != 33726 || v.Y != 32506 || v.MapID != 4 || f.sys.valleyTicks != 60*60*5 {
		t.Fatalf("巨龍谷入口應剩一小時：%+v %d", v, f.sys.valleyTicks)
	}
	f.seconds(60 * 60)
	if f.sys.valley != nil || len(store.portals) != 0 {
		t.Fatalf("入口關閉後應移除：%+v", store.portals)
	}
}

// 過期或資料不對的門不重開並清掉；門扉時間到時也會清掉。
func TestDragonPortalRestoreSkipsInvalid(t *testing.T) {
	f := newDragonField(t)
	at := func(d time.Duration) time.Time { return f.sys.now().Add(d) }
	good := persist.DragonPortal{Slot: 11, Stage: 2, X: sweepX, Y: sweepY, MapID: sweepMap, ExpiresAt: at(time.Second)}
	store := &fakeDragonStore{portals: map[int16]persist.DragonPortal{
		0:  {Slot: 0, X: sweepX, Y: sweepY, MapID: sweepMap, ExpiresAt: at(-time.Minute)},
		1:  {Slot: 1, Stage: 3, X: sweepX, Y: sweepY, MapID: sweepMap, ExpiresAt: at(time.Hour)},
		2:  {Slot: 2, Stage: -1, X: sweepX, Y: sweepY, MapID: sweepMap, ExpiresAt: at(time.Hour)},
		-1: {Slot: -1, ExpiresAt: at(time.Hour)},
		13: {Slot: 13, ExpiresAt: at(time.Hour)},
		11: good,
	}}
	f.restart(store, 0)
	if len(store.portals) != 1 || store.portals[11] != good {
		t.Fatalf("只應留下有效的門：%+v", store.portals)
	}
	for slot, run := range f.sys.runs {
		if (run != nil) != (slot == 11) {
			t.Errorf("副本 %d：%+v", slot, run)
		}
	}
	f.seconds(7)
	if len(store.portals) != 0 {
		t.Fatalf("時間到應移除：%+v", store.portals)
	}

	// 沒有門的模板時放棄
	f.deps.Npcs = &data.NpcTable{}
	if f.sys.restore(good, 10) {
		t.Error("放不出門應回報失敗")
	}
}

// 開門後鑰匙立刻存檔，當機重啟也不會回到背包；存檔失敗仍照常開門。
func TestDragonKeySavedOnOpen(t *testing.T) {
	db := newFlowDB(t)
	seedFlowChars(t, db, 1)
	f := newDragonField(t)
	f.deps.ItemRepo = persist.NewItemRepo(db)
	if f.open(0) == nil {
		t.Fatal("應開啟龍門")
	}
	rows, err := f.deps.ItemRepo.LoadByCharID(t.Context(), f.p.CharID)
	if err != nil || len(rows) != 1 || rows[0].ItemID != dragonKeyItem || rows[0].Count != 19 {
		t.Fatalf("資料庫應剩 19 把鑰匙：%+v %v", rows, err)
	}
	f.deps.ItemRepo = persist.NewItemRepo(closedDB(t))
	if f.open(0) == nil || f.keys() != 18 {
		t.Fatalf("存檔失敗仍應開門：剩 %d 把", f.keys())
	}
}

// 資料庫出錯時遊戲照常進行；啟動時讀不到則回報錯誤。
func TestDragonStoreFailure(t *testing.T) {
	f := newDragonField(t)
	broken := &fakeDragonStore{err: errors.New("斷線")}
	if err := f.sys.Load(t.Context(), broken); err == nil {
		t.Fatal("載入失敗應回報")
	}
	f.sys.store = broken
	run := f.open(0)
	if run == nil {
		t.Fatal("存檔失敗仍應開門")
	}
	f.sys.closeLair(run)
	if run.portal != nil || f.p.MapID == run.mapID() {
		t.Fatal("清除失敗仍應關門")
	}
}
