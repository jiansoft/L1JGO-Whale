package world

import (
	"slices"
	"testing"
)

func doorIDs(ds []*DoorInfo) []int32 {
	ids := make([]int32, 0, len(ds))
	for _, d := range ds {
		ids = append(ids, d.ID)
	}
	slices.Sort(ids)
	return ids
}

// 門改用空間格網查詢：結果與「掃全部門再算距離」一致，移除、同 ID 重新加入都會更新格網。
func TestNearbyDoorsUseGrid(t *testing.T) {
	s := NewState()
	if s.GetNearbyDoors(100, 100, 4) != nil {
		t.Fatal("沒有門時直接回傳 nil")
	}
	s.AddDoor(&DoorInfo{ID: 1, X: 100, Y: 100, MapID: 4})
	s.AddDoor(&DoorInfo{ID: 2, X: 120, Y: 80, MapID: 4})  // 距離 20，看得到
	s.AddDoor(&DoorInfo{ID: 3, X: 121, Y: 100, MapID: 4}) // 距離 21，看不到
	s.AddDoor(&DoorInfo{ID: 4, X: 100, Y: 100, MapID: 5}) // 別張地圖
	s.AddDoor(&DoorInfo{ID: 5, X: -5, Y: -5, MapID: 4})
	if got := doorIDs(s.GetNearbyDoors(100, 100, 4)); !slices.Equal(got, []int32{1, 2}) {
		t.Fatalf("附近的門=%v", got)
	}
	if got := doorIDs(s.GetNearbyDoors(5, 5, 4)); !slices.Equal(got, []int32{5}) {
		t.Fatalf("負座標附近的門=%v", got)
	}

	s.RemoveDoor(2)
	s.RemoveDoor(99)
	s.AddDoor(&DoorInfo{ID: 1, X: 300, Y: 300, MapID: 4}) // 同 ID 重新加入到別處
	if got := doorIDs(s.GetNearbyDoors(100, 100, 4)); len(got) != 0 {
		t.Fatalf("移除、搬走後仍查得到：%v", got)
	}
	if got := doorIDs(s.GetNearbyDoors(300, 300, 4)); !slices.Equal(got, []int32{1}) || s.DoorCount() != 4 || len(s.GetDoorsByMap(4)) != 3 {
		t.Fatalf("重新加入的門=%v 總數=%d", got, s.DoorCount())
	}
}

// 沒有寵物、召喚物時直接回傳，有的時候照常查詢。
func TestNearbyPetsAndSummonsShortCircuit(t *testing.T) {
	s := NewState()
	if s.GetNearbyPets(0, 0, 4) != nil || s.GetNearbyPetsInShow(0, 0, 4, 0) != nil ||
		s.GetNearbySummons(0, 0, 4) != nil || s.GetNearbySummonsInShow(0, 0, 4, 0) != nil {
		t.Fatal("空集合應回傳 nil")
	}
	s.AddPet(&PetInfo{ID: 10, X: 1, Y: 1, MapID: 4})
	s.AddSummon(&SummonInfo{ID: 11, X: 1, Y: 1, MapID: 4})
	if len(s.GetNearbyPets(0, 0, 4)) != 1 || len(s.GetNearbyPetsInShow(0, 0, 4, 0)) != 1 ||
		len(s.GetNearbySummons(0, 0, 4)) != 1 || len(s.GetNearbySummonsInShow(0, 0, 4, 0)) != 1 {
		t.Fatal("有寵物、召喚物時要查得到")
	}
}
