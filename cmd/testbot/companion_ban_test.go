package main

import (
	"testing"
	"time"

	"github.com/l1jgo/server/internal/net/packet"
	"github.com/l1jgo/server/internal/world"
)

// 有別把時先換武器再丟；沒有時先放下來再丟。
func TestRenouncesForbiddenBlade(t *testing.T) {
	const spare = 217 // 吉爾塔斯之劍
	for name, armed := range map[string]bool{"有別把": true, "只有這把": false} {
		t.Run(name, func(t *testing.T) {
			now := time.Now()
			b := growingCompanion(t, classKnight, 60)
			b.bag = nil
			b.give(t, 1, doomBladeID, 1, " ($9)")
			want := int32(1)
			if armed {
				b.give(t, 2, ivoryAxe, 1, "")
				b.give(t, 3, spare, 1, "")
				want = 3
			}
			if got := used(b.renounce(now)); got != want {
				t.Fatalf("應該用 %d，卻用了 %d", want, got)
			}
			if b.renounce(now) != nil {
				t.Error("剛換過，等一下再看")
			}
			b.bag[0].equipped = false
			pkt := b.renounce(now.Add(renounceNext))
			if pkt == nil || pkt.Bytes()[0] != packet.C_OPCODE_DESTROY_ITEM || packet.NewReader(pkt.RawBytes()).ReadD() != 1 {
				t.Fatal("沒拿在手上了，應該丟掉")
			}
			b.lose(1)
			if b.renounce(now.Add(time.Hour)) != nil {
				t.Error("沒有了就不用再丟")
			}
		})
	}
}

// 不會再穿上、撿起來，也不跟人要。
func TestNeverTakesForbiddenBlade(t *testing.T) {
	b := growingCompanion(t, classRoyal, 60)
	b.bag = nil
	blade := b.crew.book.items.Get(doomBladeID)
	if b.gain(blade, 10) != 0 || b.bears(leftover{info: blade, name: blade.Name}) {
		t.Error("不准拿末日刀")
	}
	b.give(t, 1, doomBladeID, 1, "")
	if b.wear(time.Now()) != nil {
		t.Error("不該再拿起末日刀")
	}
}

// 高手的武器丟掉後自己買最好的；手上已經有很好的就不用買。
func TestDisarmedEliteBuysWeapon(t *testing.T) {
	now := time.Now()
	b, _ := squadOf(t)
	b.class, b.level, b.mentor, b.warden = classRoyal, 60, true, true
	b.str, b.dex, b.con = 45, 30, 25
	b.bag = nil
	b.give(t, 1, adenaID, 1_000_000, " (1000000)")
	if b.aspire(now); b.desire.item == 0 {
		t.Fatal("空手又有錢，應該想買武器")
	}
	info := b.crew.book.items.Get(b.desire.item)
	if slotOf(info) != world.SlotWeapon || !b.ready() {
		t.Errorf("應該先買武器，卻想買%s", info.Name)
	}
	b.give(t, 2, 12, 1, " ($9)")
	b.bag[len(b.bag)-1].enchant = 10
	if b.aspire(now); b.desire.item != 0 {
		t.Error("已經有很好的武器，不用再買")
	}
}
