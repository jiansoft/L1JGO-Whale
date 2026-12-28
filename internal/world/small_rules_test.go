package world

// 小規則各自該有的答案。多半在別的套件的流程測試裡也走過，這裡讓規則改壞時先在自己的套件失敗。

import (
	"slices"
	"testing"

	"github.com/l1jgo/server/internal/charcalc"
	"github.com/l1jgo/server/internal/data"
)

func TestAccessoryBonusRoundTrip(t *testing.T) {
	b := AccessoryBonus{1, 2, 3, 4, 5, 6, 7, 8, 9, 10}
	if got := AccessoryBonusFrom(b.Slice()); got != b || got.IsZero() {
		t.Errorf("存進資料庫再讀回來變成 %+v", got)
	}
	if (AccessoryBonus{}).Slice() != nil || !AccessoryBonusFrom([]int16{1}).IsZero() {
		t.Error("沒有加成存成空的；長度不對的當成沒有")
	}
}

func TestEverySlotHasItsOwnPlace(t *testing.T) {
	taken := map[byte]EquipSlot{}
	for slot := SlotNone + 1; slot < SlotMax; slot++ {
		i := EquipClientIndex(slot)
		other, dup := taken[i]
		if i == 0 || dup && !(i == 7 && (slot == SlotGuarder || other == SlotGuarder)) { // 臂甲和盾牌共用一格
			t.Errorf("第 %d 個部位顯示在第 %d 格，和第 %d 個部位重複或沒有位置", slot, i, other)
		}
		taken[i] = slot
	}
}

func TestDoorClosesByItself(t *testing.T) {
	s := NewState()
	door, still := &DoorInfo{ID: 1, MapID: 4, OpenStatus: DoorActionOpen}, &DoorInfo{ID: 2, MapID: 4, OpenStatus: DoorActionOpen}
	s.AddDoor(door)
	s.AddDoor(still)
	door.CloseAfter(2)
	if closed := s.TickDoors(); len(closed) != 0 {
		t.Error("時間還沒到")
	}
	if closed := s.TickDoors(); !slices.Equal(closed, []*DoorInfo{door}) || door.IsPassable() || !still.IsPassable() {
		t.Error("時間到了，只有設定過的那扇門要關上")
	}
	if len(s.TickDoors()) != 0 {
		t.Error("關過就不再倒數")
	}

	if near := s.GetNearbyDoors(0, 0, 4); len(near) != 2 {
		t.Errorf("附近有 %d 扇門", len(near))
	}
	door.MapID = 9
	if near := s.GetNearbyDoors(0, 0, 4); !slices.Equal(near, []*DoorInfo{still}) {
		t.Error("在別張地圖的門不算")
	}
}

func TestNearbyIgnoresOtherMapsAndEmptyCells(t *testing.T) {
	s := NewState()
	p := &PlayerInfo{SessionID: 1, CharID: 1, Name: "甲", X: 100, Y: 100, MapID: 4, ShowID: 3, Known: NewKnownEntities()}
	p.Known.LastPlayers = []*PlayerInfo{p}
	if !s.NobodyAround(100, 100, 4) || s.GetNearbyPlayers(100, 100, 4, 0) != nil || s.GetNearbyPlayersInShowRange(100, 100, 4, 0, 3, 5) != nil {
		t.Error("還沒有人")
	}
	s.AddPlayer(p)
	seen := 0
	s.EachNearbyInShow(120, 120, 4, 0, 3, func(*PlayerInfo) { seen++ }) // 站在邊邊，有些相鄰的格子還沒有人去過
	if s.NobodyAround(120, 120, 4) || seen != 1 || len(s.GetNearbyPlayers(120, 120, 4, 0)) != 1 || len(s.GetNearbyPlayers(120, 120, 4, 1)) != 0 {
		t.Errorf("畫面內有一個人，卻看到 %d 個", seen)
	}

	other := &PlayerInfo{X: 110, Y: 110, MapID: 4, ShowID: 3}
	for _, change := range []func(){func() { other.MapID = 9 }, func() { other.MapID, other.ShowID = 4, 0 }, func() { other.ShowID, other.X = 3, 121 }} {
		if !p.InView(other) {
			t.Error("同一張地圖、同一個副本、20 格內應該看得到")
		}
		change()
		if p.InView(other) {
			t.Errorf("看到了不該看到的：%+v", other)
		}
		other.X, other.MapID, other.ShowID = 110, 4, 3
	}

	n := Nearby{Players: []*PlayerInfo{p, other}}
	list := n.Players
	n.Players = n.Players[:0]
	if n.Forget(); list[0] != nil || list[1] != nil {
		t.Error("還記著已經離線的人")
	}
	if s.RemovePlayer(1); p.Known.LastPlayers != nil {
		t.Error("離線後還留著看過的人")
	}

	fire := &GroundEffect{ID: 5, X: 100, Y: 100, MapID: 4}
	s.AddGroundEffect(fire)
	if near := s.GetNearbyGroundEffects(100, 100, 4); len(near) != 1 {
		t.Errorf("附近有 %d 個地面效果", len(near))
	}
	fire.MapID = 9
	if near := s.GetNearbyGroundEffects(100, 100, 4); len(near) != 0 {
		t.Error("別張地圖的地面效果不算")
	}
}

func TestFlyingMonsterStatus(t *testing.T) {
	for _, tt := range []struct {
		gfx    int32
		hidden int
		want   byte
	}{{1024, NpcHiddenFly, 2}, {1024, NpcHiddenNone, 1}, {1, NpcHiddenFly, 0}} {
		if got := NpcFlyingByte(&NpcInfo{GfxID: tt.gfx, HiddenStatus: tt.hidden}); got != tt.want {
			t.Errorf("外型 %d 狀態 %d：%d，應該是 %d", tt.gfx, tt.hidden, got, tt.want)
		}
	}
}

func TestPetItemsAreSavedWithOwner(t *testing.T) {
	s := NewState()
	p := &PlayerInfo{SessionID: 1, CharID: 1, Inv: NewInventory()}
	if s.InventoryForSave(p) != p.Inv {
		t.Error("沒有寄放東西時就是原本的背包")
	}
	fang := &InvItem{ObjectID: 7, EnchantLvl: 5}
	s.AddPet(&PetInfo{ID: 1, OwnerCharID: 1, Items: []*PetInvItem{{Origin: fang}, {ObjectID: 8, ItemID: 9, Count: 1}}})
	saved := s.InventoryForSave(p).Items
	if len(saved) != 2 || saved[0] != fang || saved[1].ObjectID != 8 || !saved[1].Identified {
		t.Errorf("寵物身上的道具要一起存：%+v", saved)
	}
}

func TestSmallHelpers(t *testing.T) {
	orig := &NpcInfo{}
	(&FollowerInfo{Orig: orig}).ReleaseOrig(9)
	(&FollowerInfo{}).ReleaseOrig(9)
	if orig.RespawnTimer != 9 {
		t.Error("跟隨者離隊，原本的 NPC 要倒數回來")
	}
	if day := (GameTime{seconds: 86400 * 2}).Day(); day != 3 {
		t.Errorf("過了兩天是 %d 號", day)
	}

	inv := NewInventory()
	inv.AddItem(1, 100, "箭", 0, 0, true, 1)
	if !inv.HasRoom(2, false) || !inv.StackFits(1, int64(MaxStackCount)-100) || inv.StackFits(1, int64(MaxStackCount)-99) || !inv.StackFits(2, 5) {
		t.Error("還放得下的判斷錯了")
	}
	for id := int32(10); !inv.IsFull(); id++ {
		inv.AddItem(id, 1, "石頭", 0, 0, false, 1)
	}
	if !inv.HasRoom(1, true) || inv.HasRoom(1, false) || inv.HasRoom(2, true) {
		t.Error("背包滿了，只有能疊上去的放得下")
	}

	p := &PlayerInfo{ClassType: 1}
	base := charcalc.InitialStats{Str: 18, Dex: 12, Con: 18, Int: 8, Wis: 9, Cha: 12}
	if p.SetInitial(base); p.Initial != base || p.InitBonus != base.Bonus(1) {
		t.Error("創角時的能力沒有記下來")
	}

	s := NewState()
	s.AddFurnitureNpc(100, 200)
	if s.FurnitureItem(200) != 100 || s.FurnitureItem(201) != 0 {
		t.Error("家具對應的道具查錯了")
	}
	s.OccupyEntity(4, 5, 5, 77)
	if s.OccupantAt(5, 5, 4) != 77 {
		t.Error("站上去的人沒有登記")
	}
	if s.VacateEntity(4, 5, 5, 77); s.OccupantAt(5, 5, 4) != 0 {
		t.Error("離開後還佔著")
	}
}

// shore 是只有一半在地圖內、其中一半能走的地圖。
type shore struct{}

func (shore) IsInMap(_ int16, x, _ int32) bool         { return x >= 100 }
func (shore) IsPassablePoint(_ int16, x, _ int32) bool { return x >= 102 }

func TestTrapsLandOnWalkableGround(t *testing.T) {
	mgr := NewTrapManager(&data.TrapData{
		Templates: map[int32]*data.TrapTemplate{1: {TrapID: 1}},
		Spawns:    []data.TrapSpawn{{TrapID: 1, MapID: 4, X: 100, Y: 100, RndX: 5, RndY: 5, Count: 40}},
	}, shore{})
	traps := mgr.GetTrapsInScreen(100, 100, 4)
	if len(traps) != 40 {
		t.Fatalf("畫面內有 %d 個陷阱", len(traps))
	}
	for _, trap := range traps {
		if trap.X < 102 && (trap.X != 100 || trap.Y != 100) {
			t.Errorf("陷阱在走不到的 %d,%d", trap.X, trap.Y)
		}
	}
	traps[0].Alive = false
	if len(mgr.GetTrapsInScreen(100, 100, 4)) != 39 {
		t.Error("觸發過的陷阱不算")
	}
}
