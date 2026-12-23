package data

import "testing"

// 變身的對象都要存在、有血量，而且一路變下去會停；否則怪物打不死。
func TestNpcTransformChainsEnd(t *testing.T) {
	npcs, err := LoadNpcTable(realData + "npc_list.yaml")
	if err != nil {
		t.Fatal(err)
	}
	for id, tmpl := range npcs.templates {
		seen := map[int32]bool{id: true}
		for next := tmpl.TransformID; next != 0; {
			to := npcs.Get(next)
			if to == nil || to.HP <= 0 || seen[next] {
				t.Errorf("%d %s 變身到 %d 有問題", id, tmpl.Name, next)
				break
			}
			seen[next] = true
			next = to.TransformID
		}
		if tmpl.DigestItem > 0 && !tmpl.PickupItem {
			t.Errorf("%d %s 會消化道具卻不撿道具", id, tmpl.Name)
		}
	}
}

// 補上的重生點範圍內要有站得住的格子，怪物才生得出來。
func TestSpawnSupplementHasRoom(t *testing.T) {
	maps, err := LoadMapData(realData+"map_list.yaml", "../../map")
	if err != nil {
		t.Fatal(err)
	}
	spawns, err := LoadSpawnList(realData + "spawn_supplement.yaml")
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range spawns {
		x1, y1, x2, y2 := s.LocX1, s.LocY1, s.LocX2, s.LocY2
		if x1 == 0 {
			x1, y1, x2, y2 = s.X-s.RandomX, s.Y-s.RandomY, s.X+s.RandomX+1, s.Y+s.RandomY+1
		}
		if !hasRoom(maps, s.MapID, x1, y1, x2, y2) {
			t.Errorf("怪物 %d 在地圖 %d（%d,%d）附近沒有地方可以站", s.NpcID, s.MapID, s.X, s.Y)
		}
	}
}

func hasRoom(maps *MapDataTable, mapID int16, x1, y1, x2, y2 int32) bool {
	for x := x1; x < x2; x++ {
		for y := y1; y < y2; y++ {
			if maps.IsPassablePoint(mapID, x, y) {
				return true
			}
		}
	}
	return false
}
