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

// 高手的武器丟掉後自己買最好的。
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
}

// 直接給騎士團的 +10 武器也要丟掉：不拿來換、不賣掉或送人。一般機器人與主人給的不受影響。
func TestEliteDiscardsGrantedWeapons(t *testing.T) {
	now := time.Now()
	b := growingCompanion(t, classKnight, 60)
	b.mentor = true
	b.bag = nil
	b.give(t, 1, doomBladeID, 1, " ($9)")
	b.give(t, 2, 217, 1, "")
	b.bag[1].enchant = 10
	if got := used(b.renounce(now)); got != 1 {
		t.Fatalf("給的武器不能拿來換，應該放下末日刀，卻用了 %d", got)
	}
	b.lose(1)
	if b.wear(now) != nil {
		t.Error("給的武器不能拿來用")
	}
	b.class, b.gains = classRoyal, nil // 王族不能用這把，平常會當成多的
	if len(b.spares()) != 0 || b.excess(b.bag[0]) != 0 {
		t.Error("給的武器不能當成多的賣掉或給人")
	}
	if _, ok := b.heirloom(&post{asks: []int32{217}, class: classKnight, level: 60}); ok {
		t.Error("給的武器不能送人")
	}
	b.class, b.gains = classKnight, nil
	b.bag[0].equipped = true
	if got := used(b.renounce(now.Add(renounceNext))); got != 2 {
		t.Errorf("拿在手上的要先放下來，卻用了 %d", got)
	}
	b.bag[0].equipped = false
	later := now.Add(time.Hour)
	if pkt := b.renounce(later); pkt == nil || pkt.Bytes()[0] != packet.C_OPCODE_DESTROY_ITEM {
		t.Error("放下來之後要丟掉")
	}
	for name, change := range map[string]func(){
		"一般機器人":  func() { b.mentor = false },
		"主人給的":   func() { b.mentor, b.bag[0].gift = true, true },
		"強化沒那麼多": func() { b.bag[0].gift, b.bag[0].enchant = false, 9 },
	} {
		b.mentor, b.bag[0].gift, b.bag[0].enchant = true, false, 10
		if change(); b.banned(b.bag[0]) {
			t.Errorf("%s的不用丟", name)
		}
	}
}

// 直接給的防具由外往內脫，再丟掉；自己買的留著。
func TestEliteDiscardsGivenArmor(t *testing.T) {
	const shirt, armor, cloak, helm = 404189, 600384, 404239, 20011
	now := time.Now()
	b := growingCompanion(t, classKnight, 60)
	b.mentor = true
	b.bag = nil
	for i, id := range []int32{shirt, armor, cloak, helm} {
		b.give(t, int32(i+1), id, 1, " ($117)")
		b.bag[i].equipped = true
	}
	b.give(t, 5, ivoryAxe, 1, "") // 脫防具時不會去換武器
	for i, want := range []int32{3, 2, 1} {
		if b.wear(now.Add(time.Duration(i)*renounceNext)) != nil {
			t.Fatal("丟完之前先不穿別的")
		}
		if got := used(b.renounce(now.Add(time.Duration(i) * renounceNext))); got != want {
			t.Fatalf("第 %d 件應該脫 %d，卻是 %d", i+1, want, got)
		}
		b.bag[want-1].equipped = false
	}
	for i := range 3 {
		pkt := b.renounce(now.Add(time.Duration(i+3) * renounceNext))
		if pkt == nil || pkt.Bytes()[0] != packet.C_OPCODE_DESTROY_ITEM {
			t.Fatal("脫下來的要丟掉")
		}
		b.lose(packet.NewReader(pkt.RawBytes()).ReadD())
	}
	if len(b.bag) != 2 || b.bag[0].info.ItemID != helm || b.renounce(now.Add(time.Hour)) != nil {
		t.Error("自己買的要留著")
	}
	if b.mentor = false; b.banned(bagItem{info: b.crew.book.items.Get(armor)}) {
		t.Error("一般機器人的不用丟")
	}
}

// 外面穿著自己的斗篷時，要先脫掉才脫得下裡面的盔甲與內衣。
func TestTakesOffCoveringCloak(t *testing.T) {
	const cloak, armor, shirt = 20073, 600384, 404189
	now := time.Now()
	b := growingCompanion(t, classKnight, 60)
	b.mentor = true
	b.bag = nil
	for i, id := range []int32{cloak, armor, shirt} {
		b.give(t, int32(i+1), id, 1, " ($117)")
		b.bag[i].equipped = true
	}
	for i := range int32(3) {
		if got := used(b.renounce(now.Add(time.Duration(i) * renounceNext))); got != i+1 {
			t.Fatalf("應該先脫 %d，卻是 %d", i+1, got)
		}
		b.bag[i].equipped = false
	}
	b.bag[1].info = b.crew.book.items.Get(20126) // 自己的盔甲蓋在給的內衣外面
	b.bag[1].equipped, b.bag[2].equipped = true, true
	if got := used(b.renounce(now.Add(time.Hour))); got != 2 {
		t.Errorf("內衣外面的盔甲要先脫，卻用了 %d", got)
	}
}

// 空手時不會又拿起要丟的武器；買不到武器時過幾分鐘就再試。
func TestBareHandedRecovers(t *testing.T) {
	now := time.Now()
	b := growingCompanion(t, classKnight, 60)
	b.mentor = true
	b.bag = nil
	b.give(t, 1, 217, 1, "")
	b.bag[0].enchant, b.bag[0].use = 10, 1
	if got := b.pickWeapon(); got != 0 {
		t.Errorf("要丟的武器不能再拿起來，卻拿了 %d", got)
	}
	b.lose(1)
	b.giveUp(148, now)
	if left := b.shunned[148].Sub(now); left != shunBare {
		t.Errorf("空手時應該等 %v，卻是 %v", shunBare, left)
	}
	b.give(t, 2, ivoryAxe, 1, " ($9)")
	b.bag[0].equipped = true
	b.giveUp(148, now)
	if left := b.shunned[148].Sub(now); left != shunFor {
		t.Errorf("有武器時應該等 %v，卻是 %v", shunFor, left)
	}
}

// 直接給的手套和一般的同名、同圖示，認成一般的那一種；+10 的一樣要丟，自己強化的留著。
func TestEliteDiscardsLookalikeGloves(t *testing.T) {
	b := growingCompanion(t, classWizard, 60)
	b.mentor = true
	items := b.crew.book.items
	for _, id := range []int32{220170, 220185} {
		given := items.Get(id)
		seen := b.crew.book.identify("+10 "+given.Name+" ($117)", uint16(given.InvGfx), 1)
		if seen == nil {
			t.Fatalf("認不出%s", given.Name)
		}
		if !b.banned(bagItem{info: seen, enchant: 10, equipped: true}) {
			t.Errorf("直接給的 +10 %s要丟掉", given.Name)
		}
		if b.banned(bagItem{info: items.Get(id - 200000), enchant: 6}) {
			t.Errorf("自己強化的 +6 %s不用丟", given.Name)
		}
	}
}

// 直接給的裝備，照客戶端收到的名稱都要認得出來，不然會一直穿著。
func TestRecognizesEveryGivenArmor(t *testing.T) {
	b := growingCompanion(t, classElf, 60)
	for id := range givenArmor {
		info := b.crew.book.items.Get(id)
		if info == nil {
			t.Errorf("沒有編號 %d 的道具", id)
			continue
		}
		w := packet.NewWriterWithOpcode(packet.S_OPCODE_EVENT)
		w.WriteS(info.Name)
		if got := packet.NewReader(w.RawBytes()).ReadS(); got != info.Name || b.crew.book.identify(got, uint16(info.InvGfx), byte(info.Bless)) == nil {
			t.Errorf("%d 的名稱 %s 送到客戶端變成 %s", id, info.Name, got)
		}
	}
}
