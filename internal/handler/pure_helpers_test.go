package handler

import (
	"testing"

	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/world"
)

func TestChebyshevDistAllQuadrants(t *testing.T) {
	for _, c := range []struct{ x1, y1, x2, y2, want int32 }{
		{0, 0, 3, 1, 3}, {3, 1, 0, 0, 3}, {0, 0, 1, 4, 4}, {1, 4, 0, 0, 4}, {5, 5, 5, 5, 0}, {0, 7, 2, 0, 7},
	} {
		if got := ChebyshevDist(c.x1, c.y1, c.x2, c.y2); got != c.want {
			t.Errorf("(%d,%d)-(%d,%d)=%d，要 %d", c.x1, c.y1, c.x2, c.y2, got, c.want)
		}
	}
}

func TestSceneLinesWithoutPrefixAndPoisonTypes(t *testing.T) {
	if with, without := BuildSceneLineFromNpc(1, "守衛", "你好"), BuildSceneLineFromNpc(1, "", "你好"); len(without) >= len(with) {
		t.Error("沒有前綴的台詞應較短")
	}
	if with, without := BuildSceneLineFromPlayer(1, "玩家", "你好"), BuildSceneLineFromPlayer(1, "", "你好"); len(without) >= len(with) {
		t.Error("沒有名字的台詞應較短")
	}
	for _, kind := range []byte{0, 1, 2} {
		if len(BuildPoison(1, kind)) == 0 {
			t.Errorf("毒類型 %d 要有封包內容", kind)
		}
	}
	if lightItemRange(1) != 0 || lightItemRange(40005) != 8 {
		t.Error("照明道具範圍錯誤")
	}
	SetShowNpcID(true)
	SetShowNpcID(false)
}

// 飾品強化累積的 HP／MP 要出現在道具狀態封包，客戶端才看得到。
func TestStatusBytesIncludeAccessoryBonus(t *testing.T) {
	info := &data.ItemInfo{Category: data.CategoryArmor, Type: "amulet"}
	plain := buildStatusBytes(&world.InvItem{Identified: true, Count: 1}, info)
	boosted := buildStatusBytes(&world.InvItem{Identified: true, Count: 1, Acc: world.AccessoryBonus{HP: 4, MP: 1, SP: 1, MDef: 2, HPR: 1, MPR: 1}}, info)
	if len(boosted) <= len(plain) {
		t.Fatalf("有加成時封包要更長：%d vs %d", len(boosted), len(plain))
	}
}
