package handler_test

import (
	"testing"

	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/world"
)

// 後來才看到寵物、召喚獸的人，也要看得出牠加速或中毒。
func TestCompanionPackShowsSpeedAndPoison(t *testing.T) {
	_, sess := newPlayer(t, newFlowDeps(t), 1, "甲")
	const speedAt, poisonAt = 14, 23 // 名字與稱號都空白時的位置
	for _, tt := range []struct {
		name          string
		statuses      map[int32]int
		speed, poison byte
	}{
		{"沒有狀態", nil, 0, 0},
		{"喝了加速藥水", map[int32]int{world.StatusHastePotion: 10}, 1, 0},
		{"中了毒咒", map[int32]int{11: 10}, 0, 1},
	} {
		drain(sess)
		handler.SendPetPack(sess, &world.PetInfo{Statuses: tt.statuses}, false, "")
		handler.SendSummonPack(sess, &world.SummonInfo{Statuses: tt.statuses}, false, "")
		for i, b := range drain(sess) {
			kind := []string{"寵物", "召喚獸"}[i]
			if b[speedAt] != tt.speed || b[poisonAt] != tt.poison {
				t.Errorf("%s（%s）：速度 %d、中毒 %d", tt.name, kind, b[speedAt], b[poisonAt])
			}
		}
	}
}
