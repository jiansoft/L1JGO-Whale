package world

import "testing"

// 怪物重生看的是客戶端的畫面：斜的，橫差加直差 18 格以內；剛好 19 格時只有左右兩邊看得到。
func TestWatchedFollowsTheScreen(t *testing.T) {
	tests := []struct {
		dx, dy int32 // 玩家站在旁邊幾格
		want   bool
	}{
		{0, 0, true},
		{18, 0, true},
		{0, -18, true},
		{9, 9, true},
		{-9, -9, true},
		{10, 10, false}, // 前後左右都在 20 格內，但是在畫面外
		{-15, 15, false},
		{20, 0, false},
		{10, -9, true}, // 以下都剛好 19 格
		{-10, 9, true},
		{-19, 0, true},
		{0, -19, true},
		{17, -2, true},
		{-2, 17, true},
		{18, -1, false},
		{-1, 18, false},
		{19, 0, false},
		{0, 19, false},
		{10, 9, false},
		{-10, -9, false},
	}
	for _, tt := range tests {
		ws := NewState()
		ws.AddPlayer(&PlayerInfo{SessionID: 1, CharID: 1, Name: "甲", X: 500 + tt.dx, Y: 600 + tt.dy, MapID: 4})
		if got := ws.Watched(500, 600, 4); got != tt.want {
			t.Errorf("玩家在 (%+d,%+d)：看得到 %v，應該是 %v", tt.dx, tt.dy, got, tt.want)
		}
		if ws.Watched(500, 600, 5) {
			t.Error("別張地圖的人看不到")
		}
	}
}
