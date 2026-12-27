package worldcalc

import "testing"

// 每一條都要有目的地，指到的城鎮要存在，地圖範圍不能互相蓋到。
func TestGetbackTable(t *testing.T) {
	whole := map[int]bool{}
	for _, g := range getbacks {
		if g.first > g.last {
			t.Errorf("%d～%d 順序相反", g.first, g.last)
		}
		if g.town == 0 && len(g.spots) == 0 {
			t.Errorf("%d～%d 沒有目的地", g.first, g.last)
		}
		for _, id := range []int{g.town, g.elf} {
			if id != 0 && len(towns[id].spots) == 0 {
				t.Errorf("%d～%d 指向不存在的城鎮 %d", g.first, g.last, id)
			}
		}
		if g.area != [4]int{} {
			if whole[g.first] {
				t.Errorf("地圖 %d 的一塊要排在整張之前", g.first)
			}
			continue
		}
		for m := g.first; m <= g.last; m++ {
			if whole[m] {
				t.Errorf("地圖 %d 重複", m)
			}
			whole[m] = true
		}
	}
}

func TestGetback(t *testing.T) {
	for _, c := range []struct {
		name      string
		m, x, y   int
		elf       bool
		town      string
		mapID     int
		scattered int // 有幾個落點
	}{
		{"說話之島地監", 1, 0, 0, false, "說話之島", 0, 4},
		{"古魯丁地監一樓", 7, 0, 0, false, "古魯丁", 4, 4},
		{"古魯丁地監七樓", 13, 0, 0, false, "古魯丁", 4, 4},
		{"龍之谷地監", 30, 0, 0, false, "奇岩", 4, 4},
		{"傲慢之塔一百樓", 200, 0, 0, false, "亞丁", 4, 4},
		{"眠龍洞穴，人類", 19, 0, 0, false, "獸人森林", 4, 4},
		{"眠龍洞穴，妖精", 19, 0, 0, true, "妖森", 4, 4},
		{"奇岩，妖精也一樣", 4, 33429, 32814, true, "奇岩", 4, 4},
		{"火龍窟外面", 4, 33700, 32300, false, "威頓", 4, 4},
		{"龍之谷，妖精", 4, 33300, 32300, true, "妖森", 4, 4},
		{"歐瑞的雪地", 4, 34100, 32300, false, "歐瑞", 4, 4},
		{"海賊島地監", 441, 0, 0, false, "海賊島", 440, 2},
	} {
		want := map[Location]bool{}
		for _, tw := range towns {
			if tw.name == c.town {
				for _, p := range tw.spots {
					want[Location{p[0], p[1], c.mapID}] = true
				}
			}
		}
		seen := map[Location]bool{}
		for range 500 {
			at := Getback(c.m, c.x, c.y, c.elf)
			if !want[at] {
				t.Fatalf("%s 應該回%s，卻到 %+v", c.name, c.town, at)
			}
			seen[at] = true
		}
		if len(seen) != c.scattered {
			t.Errorf("%s 應該有 %d 個落點，實際 %d", c.name, c.scattered, len(seen))
		}
	}
	for _, c := range []struct {
		m, x, y int
		want    Location
	}{
		{70, 1, 1, Location{32828, 32848, 70}},           // 遺忘之島
		{400, 32600, 32700, Location{32563, 32680, 400}}, // 大洞穴反抗軍村莊那一邊
		{400, 32600, 32900, Location{32600, 32922, 400}}, // 隱遁者村莊那一邊
		{400, 1, 1, defaultRespawn},                      // 哪一塊都不是
		{307, 1, 1, defaultRespawn},                      // 表裡沒有
	} {
		if at := Getback(c.m, c.x, c.y, false); at != c.want {
			t.Errorf("圖 %d (%d,%d) 應該到 %+v，卻是 %+v", c.m, c.x, c.y, c.want, at)
		}
	}
}
