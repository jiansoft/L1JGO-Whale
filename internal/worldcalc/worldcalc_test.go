package worldcalc

import (
	"math/rand"
	"testing"
)

func TestRespawnLocation(t *testing.T) {
	if got := RespawnLocation(350); got != (Location{33435, 32803, 4}) {
		t.Errorf("奇岩市場重生到奇岩：%+v", got)
	}
	if got := RespawnLocation(2005); got.Map != 2005 {
		t.Errorf("新手區留在原地圖：%+v", got)
	}
	if got := RespawnLocation(99999); got != (Location{33084, 33391, 4}) {
		t.Errorf("未知地圖回銀騎士村莊：%+v", got)
	}
}

func TestTownTablesConsistent(t *testing.T) {
	names := map[string]bool{}
	for _, tw := range towns {
		if names[tw.name] || len(tw.spots) != 4 {
			t.Errorf("城鎮 %s 重複或落點數不是 4", tw.name)
		}
		names[tw.name] = true
	}
	for m, name := range homeScrollTown {
		if !names[name] {
			t.Errorf("地圖 %d 指向不存在的城鎮 %q", m, name)
		}
	}
}

func TestHomeScrollLocation(t *testing.T) {
	rand.Seed(7)
	inTown := func(name string, x, y, m int) bool {
		tw, _ := townByName(name)
		for _, p := range tw.spots {
			if p[0] == x && p[1] == y && tw.mapID == m {
				return true
			}
		}
		return false
	}
	// 主大陸：依座標找最近城鎮；亞丁附近 → 亞丁
	for range 50 {
		if l := HomeScrollLocation(4, 34010, 33150); !inTown("亞丁", l.X, l.Y, l.Map) {
			t.Fatalf("亞丁附近應回亞丁：%+v", l)
		}
	}
	// 落點會隨機分散，四處都要出現
	seen := map[Location]bool{}
	for range 500 {
		seen[HomeScrollLocation(4, 33429, 32814)] = true
	}
	if len(seen) != 4 {
		t.Errorf("奇岩應有 4 個落點，實際 %d", len(seen))
	}
	// 非主大陸：查表
	if l := HomeScrollLocation(13, 0, 0); !inTown("古魯丁", l.X, l.Y, l.Map) {
		t.Errorf("古魯丁地下城回古魯丁：%+v", l)
	}
	if l := HomeScrollLocation(0, 32640, 32950); !inTown("說話之島", l.X, l.Y, l.Map) {
		t.Errorf("在說話之島應該回島上的村莊：%+v", l)
	}
	if l := HomeScrollLocation(70, 1, 1); l != (Location{32828, 32848, 70}) {
		t.Errorf("遺忘之島固定座標：%+v", l)
	}
	if l := HomeScrollLocation(31337, 1, 1); l != (Location{33084, 33391, 4}) {
		t.Errorf("未知地圖回銀騎士村莊：%+v", l)
	}
	// 對照表指向缺少的城鎮時退回預設（防禦用分支）
	homeScrollTown[31338] = "不存在"
	defer delete(homeScrollTown, 31338)
	if l := HomeScrollLocation(31338, 0, 0); l != defaultRespawn {
		t.Errorf("城鎮不存在退回預設：%+v", l)
	}
}
