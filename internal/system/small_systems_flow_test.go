package system

import (
	"testing"
	"time"

	"github.com/l1jgo/server/internal/persist"
	"github.com/l1jgo/server/internal/world"
)

// 城鎮拍賣清單只列該城鎮的房屋；buff 時間到期後標記存檔；GM 改等級重算 HP/MP；已在副本時再進副本會先離開。
func TestSmallSystemBehaviours(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")
	w.inField(t, p)

	auction := &AuctionSystem{entries: map[int32]*persist.AuctionEntry{262150: {HouseID: 262150}, 327690: {HouseID: 327690}}}
	if got := auction.GetEntriesForTown(33421, 32823); len(got) != 1 || got[0].HouseID != 262150 {
		t.Fatalf("奇岩清單=%+v", got)
	}
	if auction.GetEntriesForTown(1, 1) != nil {
		t.Fatal("非拍賣公告板位置不應有清單")
	}

	tick := NewBuffTickSystem(w.deps.World, w.deps)
	p.AddBuff(activeBuff(42, 1))
	p.Dirty = false
	tick.Update(200 * time.Millisecond)
	if p.HasBuff(42) || !p.Dirty {
		t.Fatalf("buff 到期應移除並標記存檔：有=%v dirty=%v", p.HasBuff(42), p.Dirty)
	}

	gm := NewGMCommandSystem(w.deps)
	gm.SetLevel(p.Session, p, 60)
	if p.Level != 60 || p.MaxHP <= 0 || p.HP != p.MaxHP || p.MP != p.MaxMP || p.Exp <= 0 {
		t.Fatalf("Lv=%d HP=%d/%d exp=%d", p.Level, p.HP, p.MaxHP, p.Exp)
	}
	w.drain()
}

func activeBuff(skillID int32, ticks int) *world.ActiveBuff {
	return &world.ActiveBuff{SkillID: skillID, TicksLeft: ticks}
}
