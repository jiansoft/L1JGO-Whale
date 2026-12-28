package world

import (
	"slices"
	"testing"
)

func TestPlayersAndOccupancy(t *testing.T) {
	s := NewState()
	p := &PlayerInfo{SessionID: 1, CharID: 10, Name: "甲", X: 100, Y: 100, MapID: 4}
	other := &PlayerInfo{SessionID: 2, CharID: 20, Name: "乙", X: 115, Y: 118, MapID: 4}
	s.AddPlayer(p)
	s.AddPlayer(other)

	if s.GetBySession(1) != p || s.GetByCharID(10) != p || s.GetByName("甲") != p || s.PlayerCount() != 2 {
		t.Fatal("玩家索引錯誤")
	}
	seen := 0
	s.AllPlayers(func(*PlayerInfo) { seen++ })
	if s.Kills = 3; s.TakeKills() != 3 || s.TakeKills() != 0 {
		t.Error("打倒的怪物數讀過就要重新算")
	}
	if seen != 2 || len(s.GetNearbyPlayersAt(100, 100, 4)) != 2 || len(s.GetNearbyPlayers(100, 100, 4, 1)) != 1 {
		t.Fatal("鄰近玩家錯誤")
	}
	if got := s.GetNearbyPlayersInShowRange(100, 100, 4, 0, 0, -5); len(got) != 1 {
		t.Fatalf("負半徑視為 0，只剩同格 got=%d", len(got))
	}
	if got := s.GetNearbyPlayersInShowRange(100, 100, 4, 1, 0, 18); len(got) != 1 {
		t.Fatalf("範圍 18 應包含另一人 got=%d", len(got))
	}
	if len(s.GetNearbyPlayersInShowRange(100, 100, 4, 1, 0, 17)) != 0 || len(s.GetNearbyPlayersInShowRange(100, 100, 4, 0, 7, 18)) != 0 {
		t.Fatal("超出範圍或不同 ShowID 不應出現")
	}
	if !s.IsPlayerAt(100, 100, 4, 0) || s.IsPlayerAt(100, 100, 4, 1) || !s.IsOccupied(100, 100, 4, 0) || s.IsOccupied(100, 100, 4, 10) {
		t.Fatal("佔位判斷錯誤")
	}

	s.UpdatePosition(1, 200, 210, 4, 3)
	s.UpdatePosition(99, 0, 0, 0, 0) // 不存在的 session
	if p.X != 200 || p.Heading != 3 || s.OccupantAt(100, 100, 4) != 0 || s.OccupantAt(200, 210, 4) != 10 {
		t.Fatal("移動後索引未更新")
	}
	s.ChangePlayerHeading(p, 5)
	if p.Heading != 5 {
		t.Fatal("面向未更新")
	}
	if s.RemovePlayer(1) != p || s.RemovePlayer(1) != nil || s.GetByName("甲") != nil || s.IsOccupied(200, 210, 4, 0) {
		t.Fatal("移除玩家後仍殘留")
	}
}

func TestArmorClassStaysInRange(t *testing.T) {
	for ac, want := range map[int16]int{10: 10, -128: -128, -129: -128, -200: -128, 130: 127} {
		p := &PlayerInfo{AC: ac}
		if got := p.ArmorClass(); got != want || p.AC != ac {
			t.Errorf("防禦 %d 的有效值是 %d，應該是 %d", ac, got, want)
		}
	}
}

func TestNpcLifecycle(t *testing.T) {
	s := NewState()
	near := &NpcInfo{ID: 1, X: 100, Y: 100, MapID: 4}
	far := &NpcInfo{ID: 2, X: 130, Y: 100, MapID: 4}
	s.AddNpc(near)
	s.AddNpc(far)
	if s.GetNpc(1) != near || s.NpcCount() != 2 || len(s.NpcList()) != 2 || len(s.GetNearbyNpcs(100, 100, 4)) != 1 || !s.IsNpcAt(100, 100, 4) {
		t.Fatal("NPC 索引錯誤")
	}

	s.UpdateNpcPosition(1, 101, 102, 6)
	s.UpdateNpcPosition(99, 0, 0, 0)
	if near.X != 101 || s.IsNpcAt(100, 100, 4) || s.OccupantAt(101, 102, 4) != 1 {
		t.Fatal("NPC 移動錯誤")
	}

	// 死亡：立即解除佔位，屍體在刪除計時歸零前仍可見
	near.Dead, near.DeleteTimer = true, 5
	s.NpcDied(near)
	if s.IsOccupied(101, 102, 4, 0) || len(s.GetNearbyNpcs(100, 100, 4)) != 0 || len(s.GetNearbyNpcsForVis(100, 100, 4)) != 1 || len(s.GetNearbyNpcsForVisInShow(100, 100, 4, 0)) != 1 {
		t.Fatal("屍體階段判斷錯誤")
	}
	near.DeleteTimer = 0
	if len(s.GetNearbyNpcsForVis(100, 100, 4)) != 0 || len(s.GetNearbyNpcsForVisInShow(100, 100, 4, 0)) != 0 || len(s.GetNearbyNpcsForVisInShow(100, 100, 4, 9)) != 0 {
		t.Fatal("清除後不應可見")
	}
	s.NpcCorpseCleanup(near)
	near.Dead = false
	s.NpcRespawn(near)
	if len(s.GetNearbyNpcs(100, 100, 4)) != 1 || !s.IsOccupied(101, 102, 4, 0) {
		t.Fatal("重生後應回到世界")
	}

	if s.RemoveNpc(1) != near || s.RemoveNpc(1) != nil || s.NpcCount() != 1 || len(s.NpcList()) != 1 || s.IsOccupied(101, 102, 4, 0) {
		t.Fatal("移除 NPC 後仍殘留")
	}
}

func TestNpcsAlongLine(t *testing.T) {
	// 斜、陡、反向三種直線都要包含兩端點且逐格相連
	for _, line := range [][4]int32{{0, 0, 6, 2}, {6, 2, 0, 0}, {0, 0, 2, 6}, {2, 6, 0, 0}, {3, 3, 3, 3}} {
		tiles := bresenhamLine(line[0], line[1], line[2], line[3])
		if tiles[0] != [2]int32{line[0], line[1]} || tiles[len(tiles)-1] != [2]int32{line[2], line[3]} {
			t.Fatalf("%v 端點錯誤 %v", line, tiles)
		}
		for i := 1; i < len(tiles); i++ {
			if chebyshevDistance32(tiles[i][0], tiles[i][1], tiles[i-1][0], tiles[i-1][1]) != 1 {
				t.Fatalf("%v 不連續 %v", line, tiles)
			}
		}
	}

	s := NewState()
	s.AddNpc(&NpcInfo{ID: 1, X: 102, Y: 100, MapID: 4})
	s.AddNpc(&NpcInfo{ID: 2, X: 102, Y: 101, MapID: 4})
	s.AddNpc(&NpcInfo{ID: 3, X: 104, Y: 100, MapID: 4, Dead: true})
	got := s.GetNpcsAlongLine(100, 100, 105, 100, 4)
	if len(got) != 1 || got[0].ID != 1 {
		t.Fatalf("直線上應只有 1 號 got=%v", got)
	}
}

// companion 把寵物、召喚、娃娃、祭司、隨從的共同操作抽成一張表，
// 它們的位置索引規則必須一致。
type companion struct {
	name     string
	add      func(s *State, id, owner, x, y int32)
	get      func(s *State, id int32) bool
	remove   func(s *State, id int32) bool
	move     func(s *State, id, x, y int32)
	teleport func(s *State, id, x, y int32, mapID int16)
	nearby   func(s *State, x, y int32) int
	inShow   func(s *State, x, y, show int32) int
	count    func(s *State) int
	each     func(s *State) int
}

func companions() []companion {
	return []companion{
		{
			name: "pet",
			add: func(s *State, id, owner, x, y int32) {
				s.AddPet(&PetInfo{ID: id, OwnerCharID: owner, ItemObjID: id + 1000, X: x, Y: y, MapID: 4})
			},
			get:      func(s *State, id int32) bool { return s.GetPet(id) != nil },
			remove:   func(s *State, id int32) bool { return s.RemovePet(id) != nil },
			move:     func(s *State, id, x, y int32) { s.UpdatePetPosition(id, x, y, 1) },
			teleport: func(s *State, id, x, y int32, m int16) { s.TeleportPet(id, x, y, m, 1) },
			nearby:   func(s *State, x, y int32) int { return len(s.GetNearbyPets(x, y, 4)) },
			inShow:   func(s *State, x, y, show int32) int { return len(s.GetNearbyPetsInShow(x, y, 4, show)) },
			count:    (*State).PetCount,
			each:     func(s *State) (n int) { s.AllPets(func(*PetInfo) { n++ }); return },
		},
		{
			name: "summon",
			add: func(s *State, id, owner, x, y int32) {
				s.AddSummon(&SummonInfo{ID: id, OwnerCharID: owner, X: x, Y: y, MapID: 4})
			},
			get:      func(s *State, id int32) bool { return s.GetSummon(id) != nil },
			remove:   func(s *State, id int32) bool { return s.RemoveSummon(id) != nil },
			move:     func(s *State, id, x, y int32) { s.UpdateSummonPosition(id, x, y, 1) },
			teleport: func(s *State, id, x, y int32, m int16) { s.TeleportSummon(id, x, y, m, 1) },
			nearby:   func(s *State, x, y int32) int { return len(s.GetNearbySummons(x, y, 4)) },
			inShow:   func(s *State, x, y, show int32) int { return len(s.GetNearbySummonsInShow(x, y, 4, show)) },
			count:    (*State).SummonCount,
			each:     func(s *State) (n int) { s.AllSummons(func(*SummonInfo) { n++ }); return },
		},
		{
			name: "doll",
			add: func(s *State, id, owner, x, y int32) {
				s.AddDoll(&DollInfo{ID: id, OwnerCharID: owner, X: x, Y: y, MapID: 4})
			},
			get:      func(s *State, id int32) bool { return s.GetDoll(id) != nil },
			remove:   func(s *State, id int32) bool { return s.RemoveDoll(id) != nil },
			move:     func(s *State, id, x, y int32) { s.UpdateDollPosition(id, x, y, 1) },
			teleport: func(s *State, id, x, y int32, m int16) { s.TeleportDoll(id, x, y, m, 1) },
			nearby:   func(s *State, x, y int32) int { return len(s.GetNearbyDolls(x, y, 4)) },
			inShow:   func(s *State, x, y, show int32) int { return len(s.GetNearbyDollsInShow(x, y, 4, show)) },
			count:    (*State).DollCount,
			each:     func(s *State) (n int) { s.AllDolls(func(*DollInfo) { n++ }); return },
		},
		{
			name: "follower",
			add: func(s *State, id, owner, x, y int32) {
				s.AddFollower(&FollowerInfo{ID: id, OwnerCharID: owner, X: x, Y: y, MapID: 4})
			},
			get:      func(s *State, id int32) bool { return s.GetFollower(id) != nil },
			remove:   func(s *State, id int32) bool { return s.RemoveFollower(id) != nil },
			move:     func(s *State, id, x, y int32) { s.UpdateFollowerPosition(id, x, y, 1) },
			teleport: func(s *State, id, x, y int32, m int16) { s.TeleportFollower(id, x, y, m, 1) },
			nearby:   func(s *State, x, y int32) int { return len(s.GetNearbyFollowers(x, y, 4)) },
			inShow:   func(s *State, x, y, show int32) int { return len(s.GetNearbyFollowersInShow(x, y, 4, show)) },
			count:    (*State).FollowerCount,
			each:     func(s *State) (n int) { s.AllFollowers(func(*FollowerInfo) { n++ }); return },
		},
		{
			name: "hierarch",
			add: func(s *State, id, owner, x, y int32) {
				s.AddHierarch(&HierarchInfo{ID: id, OwnerCharID: owner, X: x, Y: y, MapID: 4})
			},
			get:      func(s *State, id int32) bool { return s.GetHierarch(id) != nil },
			remove:   func(s *State, id int32) bool { return s.RemoveHierarch(id) != nil },
			move:     func(s *State, id, x, y int32) { s.UpdateHierarchPosition(id, x, y, 1) },
			teleport: func(s *State, id, x, y int32, m int16) { s.TeleportHierarch(id, x, y, m, 1) },
			nearby:   func(s *State, x, y int32) int { return len(s.GetNearbyHierarchs(x, y, 4)) },
			inShow:   func(s *State, x, y, show int32) int { return len(s.GetNearbyHierarchsInShow(x, y, 4, show)) },
			count:    (*State).HierarchCount,
			each:     func(s *State) (n int) { s.AllHierarchs(func(*HierarchInfo) { n++ }); return },
		},
	}
}

func TestCompanions(t *testing.T) {
	for _, c := range companions() {
		t.Run(c.name, func(t *testing.T) {
			s := &State{npcAoi: NewAOIGrid[int32](), entity: newEntityGrid()} // map 未建立時也要能用
			if c.get(s, 1) || c.remove(s, 1) {
				t.Fatal("空世界不應查到")
			}
			c.add(s, 1, 10, 100, 100)
			c.add(s, 2, 20, 160, 100)
			if !c.get(s, 1) || c.count(s) != 2 || c.each(s) != 2 || c.nearby(s, 100, 100) != 1 {
				t.Fatal("新增後查詢錯誤")
			}
			if c.inShow(s, 100, 100, 0) != 1 || c.inShow(s, 100, 100, 5) != 0 {
				t.Fatal("ShowID 隔離錯誤")
			}
			c.move(s, 1, 101, 100)
			c.move(s, 99, 0, 0)
			if s.IsOccupied(100, 100, 4, 0) || s.OccupantAt(101, 100, 4) != 1 {
				t.Fatal("移動後佔位錯誤")
			}
			c.teleport(s, 1, 500, 500, 4)
			c.teleport(s, 99, 0, 0, 0)
			if c.nearby(s, 100, 100) != 0 || c.nearby(s, 500, 500) != 1 || s.OccupantAt(500, 500, 4) != 1 {
				t.Fatal("傳送後索引錯誤")
			}
			if !c.remove(s, 1) || c.remove(s, 1) || c.count(s) != 1 || s.IsOccupied(500, 500, 4, 0) {
				t.Fatal("移除後仍殘留")
			}
			if c.remove(s, 99) || c.get(s, 99) {
				t.Fatal("不存在的 ID")
			}
		})
	}
}

func TestCompanionOwnersAndPetDeath(t *testing.T) {
	s := NewState()
	pet := &PetInfo{ID: 1, OwnerCharID: 10, ItemObjID: 77, X: 1, Y: 1, MapID: 4}
	s.AddPet(pet)
	s.AddSummon(&SummonInfo{ID: 2, OwnerCharID: 10, MapID: 4})
	s.AddDoll(&DollInfo{ID: 3, OwnerCharID: 10, MapID: 4})
	s.AddFollower(&FollowerInfo{ID: 4, OwnerCharID: 10, MapID: 4})
	s.AddHierarch(&HierarchInfo{ID: 5, OwnerCharID: 10, MapID: 4})
	if len(s.GetPetsByOwner(10)) != 1 || len(s.GetSummonsByOwner(10)) != 1 || len(s.GetDollsByOwner(10)) != 1 ||
		s.GetFollowerByOwner(10) == nil || s.GetHierarchByOwner(10) == nil || s.GetPetByItemObjID(77) != pet {
		t.Fatal("依主人查詢錯誤")
	}
	if s.GetFollowerByOwner(99) != nil || s.GetHierarchByOwner(99) != nil || s.GetPetByItemObjID(99) != nil {
		t.Fatal("不存在的主人應查不到")
	}
	s.PetDied(pet)
	pet.Dead = true
	if s.IsOccupied(1, 1, 4, 0) || len(s.GetNearbyPets(1, 1, 4)) != 0 {
		t.Fatal("死亡寵物不佔位也不列出")
	}
	s.PetRevive(pet)
	if !s.IsOccupied(1, 1, 4, 0) {
		t.Fatal("復活後應佔位")
	}
}

func TestDoorsGroundItemsAndEffects(t *testing.T) {
	s := NewState()
	s.AddDoor(&DoorInfo{ID: 1, X: 100, Y: 100, MapID: 4})
	s.AddDoor(&DoorInfo{ID: 2, X: 200, Y: 200, MapID: 4})
	s.AddDoor(&DoorInfo{ID: 3, X: 100, Y: 100, MapID: 5})
	if s.GetDoor(1) == nil || s.DoorCount() != 3 || len(s.GetNearbyDoors(100, 100, 4)) != 1 || len(s.GetDoorsByMap(4)) != 2 {
		t.Fatal("門查詢錯誤")
	}
	s.RemoveDoor(1)
	s.RemoveDoor(1)
	if s.DoorCount() != 2 || len(s.GetDoorsByMap(4)) != 1 {
		t.Fatal("移除門錯誤")
	}

	s.AddGroundItem(&GroundItem{ID: 1, X: 100, Y: 100, MapID: 4, TTL: 2})
	s.AddGroundItem(&GroundItem{ID: 2, X: 100, Y: 100, MapID: 4, TTL: 1, NoExpire: true})
	s.AddGroundItem(&GroundItem{ID: 3, X: 300, Y: 300, MapID: 4})
	if len(s.GetNearbyGroundItems(100, 100, 4)) != 2 || len(s.GetNearbyGroundItems(100, 100, 5)) != 0 {
		t.Fatal("地面物品查詢錯誤")
	}
	if len(s.TickGroundItems()) != 0 {
		t.Fatal("尚未到期")
	}
	if expired := s.TickGroundItems(); len(expired) != 1 || expired[0].ID != 1 {
		t.Fatalf("到期清單錯誤 %v", expired)
	}
	if s.GetGroundItem(2) == nil || s.RemoveGroundItem(3) == nil || s.RemoveGroundItem(3) != nil {
		t.Fatal("移除地面物品錯誤")
	}

	s.AddGroundEffect(&GroundEffect{ID: 1, NpcID: 7, X: 10, Y: 10, MapID: 4, TicksLeft: 1})
	s.AddGroundEffect(&GroundEffect{ID: 2, NpcID: 7, X: 11, Y: 10, MapID: 4})
	if len(s.GroundEffectList()) != 2 || s.GetGroundEffect(1) == nil || !s.HasGroundEffectAt(10, 10, 4, 7) || s.HasGroundEffectAt(10, 10, 4, 8) {
		t.Fatal("地面效果查詢錯誤")
	}
	if expired := s.TickGroundEffects(); len(expired) != 1 || s.GetGroundEffect(1) != nil || s.GetGroundEffect(2) == nil {
		t.Fatal("只有限時效果會到期")
	}
	if s.RemoveGroundEffect(99) != nil {
		t.Fatal("不存在的效果")
	}

	s.AddFurnitureNpc(5, 6)
	if s.GetFurnitureNpc(5) != 6 {
		t.Fatal("家具查詢錯誤")
	}
	s.RemoveFurnitureNpc(5)
	if s.GetFurnitureNpc(5) != 0 {
		t.Fatal("家具未移除")
	}

	allowed := []byte{0, 1, 2, 3, 17, 18, 19}
	for range 200 {
		s.RandomizeWeather()
		if !slices.Contains(allowed, s.Weather) {
			t.Fatalf("天氣=%d", s.Weather)
		}
	}
}

func TestAOIGrids(t *testing.T) {
	g := NewAOIGrid[int32]()
	near := func(x, y int32, mapID int16) []int32 { return g.AppendNear(nil, x, y, mapID, ViewRange) }
	g.Put(1, -1, -1, 4)
	g.Put(2, 1, 1, 4)
	if got := near(0, 0, 4); len(got) != 2 {
		t.Fatalf("跨零點的格子也要相鄰 got=%v", got)
	}
	g.Put(3, 2, 2, 4)   // 和 2 同一格
	g.Put(1, -2, -2, 4) // 還在同一格
	g.Put(1, 500, 500, 5)
	g.Remove(99) // 不在裡面
	g.Remove(2)  // 同一格的其他人要留著
	if got := near(0, 0, 4); len(got) != 1 || got[0] != 3 {
		t.Fatalf("只剩 3 在原來的地方 got=%v", got)
	}
	if len(near(500, 500, 5)) != 1 || len(g.AppendNear(nil, 500, 500, 5, -1)) != 1 || len(near(0, 0, 5)) != 0 {
		t.Fatal("移動後格子錯誤")
	}
	g.Remove(1)
	g.Remove(3)
	for _, c := range g.cells {
		if len(c.items) != 0 || c.near != 0 || c.items != nil && c.items[:1][0] != 0 {
			t.Fatalf("全部移除後格子裡不該留下東西：%+v", c)
		}
	}
	if len(g.home) != 0 {
		t.Fatal("全部移除後不該記得東西在哪裡")
	}

	for x := int32(-25); x <= 25; x++ { // 不管落在格子的哪裡，畫面內的都要找得到
		g.Put(7, x, -x, 4)
		for _, d := range []int32{-ViewRange, 0, ViewRange} {
			if len(near(x+d, -x-d, 4)) != 1 || len(near(x+d, -x, 4)) != 1 {
				t.Fatalf("在 (%d, %d) 的東西，從 %d 格外看不到", x, -x, d)
			}
		}
		if len(near(x+3*ViewRange, -x, 4)) != 0 || len(g.AppendNear(nil, x+3*ViewRange, -x, 4, 3*ViewRange)) != 1 {
			t.Fatal("三個畫面外看不到，但找得更遠時要找得到")
		}
	}

	e := newEntityGrid()
	e.Occupy(4, 1, 1, 5)
	e.Occupy(4, 1, 1, 6)
	e.Move(4, 1, 1, 1, 1, 5)
	e.Vacate(4, 1, 1, 5)
	e.Vacate(4, 9, 9, 5)
	if e.OccupantAt(4, 1, 1) != 6 || e.IsOccupied(4, 1, 1, 6) || e.OccupantAt(4, 2, 2) != 0 {
		t.Fatal("佔位格錯誤")
	}
	for range 2 { // 同一個人站兩次只算一次
		e.Occupy(4, 1, 1, 7)
		e.Occupy(4, 1, 1, 8)
	}
	e.Vacate(4, 1, 1, 7)
	if e.OccupantAt(4, 1, 1) != 6 || !e.IsOccupied(4, 1, 1, 6) {
		t.Fatal("後來站上去的離開，其他人要留著")
	}
	e.Vacate(4, 1, 1, 6)
	if e.OccupantAt(4, 1, 1) != 8 || e.IsOccupied(4, 1, 1, 8) {
		t.Fatal("最先站上去的離開，要換成下一個")
	}
	if e.Vacate(4, 1, 1, 8); len(e.tiles) != 0 || len(e.more) != 0 {
		t.Fatalf("都離開後不該留下東西：%v %v", e.tiles, e.more)
	}

	known := NewKnownEntities()
	known.Players[1], known.Npcs[1], known.Doors[1] = KnownPos{}, KnownPos{}, KnownPos{}
	known.Reset()
	if len(known.Players)+len(known.Npcs)+len(known.Doors) != 0 {
		t.Fatal("Reset 應清空")
	}
}
