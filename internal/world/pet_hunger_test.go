package world

import "testing"

// 飽食度：領出來 1 秒後開始餓，之後每 200 秒少 2；到 0 之後每次都要提醒（l1j-tw L1PetFood）。
func TestPetHunger(t *testing.T) {
	p := &PetInfo{Food: 3}
	for range 5000 {
		if p.TickHunger() || p.Food != 3 {
			t.Fatal("還沒開始計時不會餓")
		}
	}
	p.StartHunger()
	var hungry []int
	for tick := 1; tick <= 5+1000*2; tick++ {
		if p.TickHunger() {
			hungry = append(hungry, tick)
		}
		if want := map[bool]int16{true: 1}[tick >= 5 && tick < 1005]; tick < 5 && p.Food != 3 || tick >= 5 && p.Food != want {
			t.Fatalf("第 %d 個 tick 飽食度 %d", tick, p.Food)
		}
	}
	if len(hungry) != 2 || hungry[0] != 1005 || hungry[1] != 2005 {
		t.Errorf("餓到不聽話的時間 %v", hungry)
	}
}

func TestPetEats(t *testing.T) {
	for _, tt := range []struct {
		name             string
		food, nutrition  int16
		count            int32
		wantFood         int16
		wantEaten        int32
		wantDirtyIfEaten bool
	}{
		{"全部吃掉", 10, 5, 3, 25, 3, true},
		{"吃飽就停", 90, 6, 5, 100, 2, true},
		{"已經很飽", 100, 5, 3, 100, 0, false},
		{"沒有營養", 50, 0, 3, 50, 0, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			p := &PetInfo{Food: tt.food}
			if eaten := p.Eat(tt.nutrition, tt.count); eaten != tt.wantEaten || p.Food != tt.wantFood || p.Dirty != tt.wantDirtyIfEaten {
				t.Errorf("吃了 %d 個，飽食度 %d，要存檔 %v", eaten, p.Food, p.Dirty)
			}
		})
	}
}
