package system

import (
	"maps"
	"slices"
	"testing"

	"github.com/l1jgo/server/internal/net/packet"
	"github.com/l1jgo/server/internal/world"
)

// stepGaps 跑 AI，回傳每走一格隔了幾個 tick。
func (w *fullWorld) stepGaps(pos func() (x, y int32), steps int) (gaps []int) {
	x, y := pos()
	since := 0
	for range 200 {
		w.companionTick(1)
		since++
		if nx, ny := pos(); nx != x || ny != y {
			x, y = nx, ny
			gaps, since = append(gaps, since), 0
			if len(gaps) == steps {
				break
			}
		}
	}
	return gaps
}

// 寵物與召喚獸照自己的速度走路，加速時快四分之一。
func TestCompanionsWalkAtOwnSpeed(t *testing.T) {
	for _, tt := range []struct {
		name   string
		millis int16
		status map[int32]int
		want   int // 走一格的 tick 數
	}{
		{"慢的", 1200, nil, 6},
		{"快的", 480, nil, 2},
		{"喝了加速藥水", 1200, map[int32]int{world.StatusHastePotion: 9999}, 4},
		{"加速術", 1200, map[int32]int{skillHaste: 9999}, 4},
	} {
		w := newFullWorld(t)
		p := w.player(t, 1, "甲")
		w.place(p, duelX, duelY)
		sum := &world.SummonInfo{ID: world.NextNpcID(), OwnerCharID: p.CharID, NpcID: 45005, HP: 500, MaxHP: 500,
			Status: world.SummonDefensive, MoveSpd: tt.millis, Statuses: maps.Clone(tt.status), X: duelX + 5, Y: duelY, MapID: p.MapID}
		w.deps.World.AddSummon(sum)
		pet := &world.PetInfo{ID: world.NextNpcID(), OwnerCharID: p.CharID, NpcID: highWolf, HP: 500, MaxHP: 500,
			Status: world.PetStatusDefensive, MoveSpd: tt.millis, Statuses: maps.Clone(tt.status), X: duelX - 5, Y: duelY, MapID: p.MapID}
		w.deps.World.AddPet(pet)
		w.drain()
		if gaps := w.stepGaps(func() (int32, int32) { return sum.X, sum.Y }, 1); !slices.Equal(gaps, []int{1}) {
			t.Fatalf("%s：召喚獸第一步 %v", tt.name, gaps)
		}
		if gaps := w.stepGaps(func() (int32, int32) { return sum.X, sum.Y }, 1); !slices.Equal(gaps, []int{tt.want}) {
			t.Errorf("%s：召喚獸走一格 %v tick，應為 %d", tt.name, gaps, tt.want)
		}
		if gaps := w.stepGaps(func() (int32, int32) { return pet.X, pet.Y }, 1); !slices.Equal(gaps, []int{tt.want}) {
			t.Errorf("%s：寵物走一格 %v tick，應為 %d", tt.name, gaps, tt.want)
		}
	}
}

// 主人可以對自己的寵物施加速術，時間到恢復普通速度，兩次都通知旁人。
func TestHasteOnOwnPet(t *testing.T) {
	f := newPetFight(t)
	f.arm(t, f.owner)
	speeds := func(packets [][]byte) (states []byte) {
		for _, b := range packets {
			if b[0] == packet.S_OPCODE_SPEED {
				states = append(states, b[5])
			}
		}
		return states
	}
	f.fullWorld.cast(f.owner, skillHaste, f.pet.ID)
	if f.pet.SpeedState() != world.NpcSpeedHaste {
		t.Fatal("加速術應對自己的寵物有效")
	}
	if got := speeds(drainSkillTestPackets(f.rival.Session)); !slices.Equal(got, []byte{world.NpcSpeedHaste}) {
		t.Errorf("旁人收到的速度 %v", got)
	}
	f.pet.Statuses[skillHaste] = 1
	f.compAI.Update(0)
	if f.pet.SpeedState() != world.NpcSpeedNormal {
		t.Error("時間到應恢復普通速度")
	}
	if got := speeds(drainSkillTestPackets(f.rival.Session)); !slices.Equal(got, []byte{world.NpcSpeedNormal}) {
		t.Errorf("恢復時旁人收到 %v", got)
	}

	f.fullWorld.cast(f.owner, skillHaste, f.rivalPet.ID)
	if f.rivalPet.SpeedState() != world.NpcSpeedNormal {
		t.Error("對別人的寵物無效")
	}
}
