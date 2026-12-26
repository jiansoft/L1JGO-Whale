package world

import (
	"testing"
)

// LookForUnits、LookForObjects 要和一種一種分開找的結果一樣，也不會留下上一次的東西。
func TestLookFindsWhatIsOnScreen(t *testing.T) {
	s := NewState()
	id := NextNpcID
	place := func(x int32, showID int32, dead bool) {
		s.AddNpc(&NpcInfo{ID: id(), X: x, Y: 100, MapID: 4, ShowID: showID, Dead: dead})
		s.AddSummon(&SummonInfo{ID: id(), X: x, Y: 100, MapID: 4, ShowID: showID, Dead: dead})
		s.AddDoll(&DollInfo{ID: id(), X: x, Y: 100, MapID: 4, ShowID: showID})
		s.AddHierarch(&HierarchInfo{ID: id(), X: x, Y: 100, MapID: 4, ShowID: showID})
		s.AddFollower(&FollowerInfo{ID: id(), X: x, Y: 100, MapID: 4, ShowID: showID, Dead: dead})
		s.AddPet(&PetInfo{ID: id(), X: x, Y: 100, MapID: 4, ShowID: showID, Dead: dead})
		s.AddGroundItem(&GroundItem{ID: NextGroundItemID(), X: x, Y: 100, MapID: 4, ShowID: showID})
		s.AddGroundEffect(&GroundEffect{ID: id(), X: x, Y: 100, MapID: 4, ShowID: showID})
		s.AddDoor(&DoorInfo{ID: NextDoorID(), X: x, Y: 100, MapID: 4})
	}
	place(100, 0, false)
	place(120, 0, false) // 剛好在畫面邊緣
	place(121, 0, false) // 差一格
	place(101, 7, false) // 別的副本
	place(102, 0, true)  // 屍體
	s.AddNpc(&NpcInfo{ID: id(), X: 103, Y: 100, MapID: 4, Dead: true, DeleteTimer: 5})
	for i, x := range []int32{100, 119, 121, 100} {
		p := &PlayerInfo{SessionID: uint64(i + 1), CharID: int32(i + 1), X: x, Y: 100, MapID: 4}
		if i == 3 {
			p.ShowID = 7
		}
		s.AddPlayer(p)
	}

	count := func(n *Nearby) []int {
		return []int{len(n.Players), len(n.Npcs), len(n.Summons), len(n.Dolls), len(n.Hierarchs), len(n.Followers), len(n.Pets), len(n.GroundItems), len(n.GroundEffects), len(n.Doors)}
	}
	var n Nearby
	look := func(x, y int32, mapID int16, showID int32) []int {
		s.LookForUnits(&n, x, y, mapID, 1, showID)
		s.LookForObjects(&n, x, y, mapID, showID)
		return count(&n)
	}
	for _, showID := range []int32{0, 7} {
		got := look(100, 100, 4, showID)
		want := []int{
			len(s.GetNearbyPlayersInShow(100, 100, 4, 1, showID)), len(s.GetNearbyNpcsForVisInShow(100, 100, 4, showID)),
			len(s.GetNearbySummonsInShow(100, 100, 4, showID)), len(s.GetNearbyDollsInShow(100, 100, 4, showID)),
			len(s.GetNearbyHierarchsInShow(100, 100, 4, showID)), len(s.GetNearbyFollowersInShow(100, 100, 4, showID)),
			len(s.GetNearbyPetsInShow(100, 100, 4, showID)), len(s.GetNearbyGroundItemsInShow(100, 100, 4, showID)),
			len(s.GetNearbyGroundEffectsInShow(100, 100, 4, showID)), len(s.GetNearbyDoors(100, 100, 4)),
		}
		for i := range want {
			if got[i] != want[i] || got[i] == 0 {
				t.Errorf("副本 %d 第 %d 種：一次找到 %d 個，分開找是 %d 個", showID, i, got[i], want[i])
			}
		}
	}
	if len(n.Npcs) != 1 {
		t.Errorf("副本 7 有 %d 個 NPC", len(n.Npcs))
	}
	for i, v := range look(100, 100, 5, 0) {
		if v != 0 {
			t.Errorf("別的地圖上不該有東西，第 %d 種有 %d 個", i, v)
		}
	}
}

// 地上的東西被撿走、過期、清掉以後，附近就找不到了。
func TestGroundItemsLeaveTheGrid(t *testing.T) {
	s := NewState()
	add := func(ttl int) *GroundItem {
		item := &GroundItem{ID: NextGroundItemID(), X: 100, Y: 100, MapID: 4, TTL: ttl}
		s.AddGroundItem(item)
		return item
	}
	left := func(want int, how string) {
		t.Helper()
		if got := len(s.GetNearbyGroundItems(100, 100, 4)); got != want {
			t.Errorf("%s後附近有 %d 個，應該是 %d 個", how, got, want)
		}
	}
	picked := add(0)
	add(1)
	swept := add(0)
	add(0)
	left(4, "放下")
	s.RemoveGroundItem(picked.ID)
	left(3, "撿走")
	s.TickGroundItems()
	left(2, "過期")
	s.SweepGroundItems(func(item *GroundItem) bool { return item == swept })
	left(1, "掃掉")
	s.ClearGroundItems(4)
	left(0, "清掉整張地圖")
}

// 同一條連線換了角色，舊的角色不能留在畫面上。
func TestReplacedPlayerLeavesTheGrid(t *testing.T) {
	s := NewState()
	s.AddPlayer(&PlayerInfo{SessionID: 1, CharID: 1, Name: "舊", X: 100, Y: 100, MapID: 4})
	s.AddPlayer(&PlayerInfo{SessionID: 1, CharID: 2, Name: "新", X: 100, Y: 100, MapID: 4})
	if near := s.GetNearbyPlayersAt(100, 100, 4); len(near) != 1 || near[0].Name != "新" {
		t.Errorf("附近有 %d 個人，應該只有新的角色", len(near))
	}
}

// 換地圖後佔的是新地圖的格子，原本的地圖不能留下看不見的人擋路。
func TestChangingMapMovesTheOccupiedTile(t *testing.T) {
	s := NewState()
	s.AddPlayer(&PlayerInfo{SessionID: 1, CharID: 1, X: 100, Y: 100, MapID: 4})
	s.UpdatePosition(1, 200, 200, 5, 0)
	if s.OccupantAt(200, 200, 5) != 1 {
		t.Error("新地圖的格子沒有被佔住")
	}
	if s.OccupantAt(200, 200, 4) != 0 || s.OccupantAt(100, 100, 4) != 0 {
		t.Error("原本的地圖上還有看不見的人")
	}
}
