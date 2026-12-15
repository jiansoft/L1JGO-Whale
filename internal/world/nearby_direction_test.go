package world

import "testing"

// 範圍查詢不分方向：左、右、上、下、斜角的目標都找得到，太遠的找不到。
func TestNearbyQueriesInEveryDirection(t *testing.T) {
	s := NewState()
	const cx, cy, m = int32(1000), int32(1000), int16(4)
	offsets := [][2]int32{{-8, -2}, {2, -8}, {-3, 7}, {7, 3}, {-1, -1}, {200, 200}, {-200, -200}}
	for i, o := range offsets {
		x, y, id := cx+o[0], cy+o[1], int32(i+1)
		s.AddPlayer(&PlayerInfo{CharID: id, SessionID: uint64(id), Name: string(rune('a' + i)), X: x, Y: y, MapID: m, Known: NewKnownEntities()})
		s.AddNpc(&NpcInfo{ID: 100 + id, X: x, Y: y, MapID: m, HP: 1, MaxHP: 1})
		s.AddSummon(&SummonInfo{ID: 200 + id, OwnerCharID: id, X: x, Y: y, MapID: m})
		s.AddDoll(&DollInfo{ID: 300 + id, OwnerCharID: id, X: x, Y: y, MapID: m})
		s.AddHierarch(&HierarchInfo{ID: 400 + id, OwnerCharID: id, X: x, Y: y, MapID: m})
		s.AddFollower(&FollowerInfo{ID: 500 + id, OwnerCharID: id, X: x, Y: y, MapID: m})
		s.AddPet(&PetInfo{ID: 600 + id, OwnerCharID: id, X: x, Y: y, MapID: m})
		s.AddDoor(&DoorInfo{ID: 700 + id, X: x, Y: y, MapID: m})
		s.AddGroundItem(&GroundItem{ID: 800 + id, X: x, Y: y, MapID: m})
		s.AddGroundEffect(&GroundEffect{ID: 900 + id, X: x, Y: y, MapID: m})
	}
	const near = 5 // offsets 中距離在視野內的數量
	for name, got := range map[string]int{
		"players": len(s.GetNearbyPlayers(cx, cy, m, 0)), "playersShow": len(s.GetNearbyPlayersInShow(cx, cy, m, 0, 0)),
		"playersRange": len(s.GetNearbyPlayersInShowRange(cx, cy, m, 0, 0, 20)), "playersAt": len(s.GetNearbyPlayersAt(cx, cy, m)),
		"npcs": len(s.GetNearbyNpcs(cx, cy, m)), "npcsShow": len(s.GetNearbyNpcsInShow(cx, cy, m, 0)),
		"npcsVis": len(s.GetNearbyNpcsForVis(cx, cy, m)), "npcsVisShow": len(s.GetNearbyNpcsForVisInShow(cx, cy, m, 0)),
		"summons": len(s.GetNearbySummons(cx, cy, m)), "summonsShow": len(s.GetNearbySummonsInShow(cx, cy, m, 0)),
		"dolls": len(s.GetNearbyDolls(cx, cy, m)), "dollsShow": len(s.GetNearbyDollsInShow(cx, cy, m, 0)),
		"hierarchs": len(s.GetNearbyHierarchs(cx, cy, m)), "hierarchsShow": len(s.GetNearbyHierarchsInShow(cx, cy, m, 0)),
		"followers": len(s.GetNearbyFollowers(cx, cy, m)), "followersShow": len(s.GetNearbyFollowersInShow(cx, cy, m, 0)),
		"doors": len(s.GetNearbyDoors(cx, cy, m)), "pets": len(s.GetNearbyPets(cx, cy, m)),
		"petsShow": len(s.GetNearbyPetsInShow(cx, cy, m, 0)), "items": len(s.GetNearbyGroundItems(cx, cy, m)),
		"itemsShow": len(s.GetNearbyGroundItemsInShow(cx, cy, m, 0)), "effects": len(s.GetNearbyGroundEffects(cx, cy, m)),
		"effectsShow": len(s.GetNearbyGroundEffectsInShow(cx, cy, m, 0)),
	} {
		if got != near {
			t.Errorf("%s 找到 %d 個，應為 %d", name, got, near)
		}
	}
	// 其他地圖什麼都沒有
	if len(s.GetNearbyNpcs(cx, cy, 0)) != 0 || len(s.GetNearbySummons(cx, cy, 0)) != 0 || len(s.GetNearbyDolls(cx, cy, 0)) != 0 {
		t.Error("其他地圖不應找到")
	}
	if s.IsPlayerAt(cx-1, cy-1, m, 0) == s.IsPlayerAt(cx+50, cy, m, 0) {
		t.Error("IsPlayerAt 判斷錯誤")
	}
	pet := s.GetPet(601)
	pet.Items = []*PetInvItem{{ItemID: 40, ObjectID: 99, Name: "牙"}}
	owner := s.GetByCharID(1)
	owner.Inv = NewInventory()
	if held := s.InventoryForSave(owner); len(held.Items) != 1 || len(owner.Inv.Items) != 0 {
		t.Error("存檔內容應含寵物身上的道具，且不改動原背包")
	}
	if !owner.Inv.StackFits(40308, 5) || owner.Inv.StackFits(40308, int64(MaxStackCount)+1) {
		t.Error("堆疊上限判斷錯誤")
	}
}
