package main

import (
	"testing"
	"time"

	"github.com/l1jgo/server/internal/net/packet"
)

const (
	spartoiID = 45161 // 史巴托 16 級
	griffonID = 45445 // 格利芬
)

// appear 讓怪物以 status 的動作、flying 的飛行旗標出現，和伺服器送的外觀封包一樣。
func (b *companion) appear(t *testing.T, id, npcID int32, at point, status, flying byte) {
	t.Helper()
	foe := b.template(t, npcID)
	w := packet.NewWriterWithOpcode(packet.S_OPCODE_PUT_OBJECT)
	w.WriteH(uint16(at.x))
	w.WriteH(uint16(at.y))
	w.WriteD(id)
	w.WriteH(uint16(foe.GfxID))
	for _, v := range []byte{status, 0, 0, 0} {
		w.WriteC(v)
	}
	w.WriteD(foe.Exp)
	w.WriteH(0)
	w.WriteS(foe.NameID)
	w.WriteS("")
	w.WriteC(0)
	w.WriteD(0)
	w.WriteS("")
	w.WriteS("")
	for _, v := range []byte{flying, 0xff, 0, byte(foe.Level)} {
		w.WriteC(v)
	}
	b.observe(w.Bytes())
}

// 打到一半鑽進地下的打不到，馬上換別的；牠還佔著那一格，出來了再打。
func TestLeavesBuriedMonster(t *testing.T) {
	now := time.Now()
	b := fighter(t, 26, 300)
	at := b.at.step(2)
	b.appear(t, mobID, spartoiID, at, 0, 0)
	b.engage(mobID, true)
	hurt := b.actors[mobID]
	hurt.hp = 30
	b.actors[mobID] = hurt
	b.appear(t, mobID, spartoiID, at, statusBuried, 0)
	if _, ok := b.prey(now); ok || b.target != 0 {
		t.Error("鑽進地下的打不到，不要再打")
	}
	if !b.occupied()[at] {
		t.Error("牠還佔著那一格，走路要繞開")
	}
	b.appear(t, mobID, spartoiID, at, 0, 0)
	if id, _ := b.prey(now); id != mobID {
		t.Error("出來了就可以打")
	}
}

// 沒受傷的走近就會出來，所以等一下；一直不出來就放棄，一陣子內不再找牠。
func TestWaitsForHiddenMonster(t *testing.T) {
	now := time.Now()
	for _, tt := range []struct {
		npc            int32
		status, flying byte
	}{{spartoiID, statusBuried, 0}, {griffonID, 4, flyingHigh}} {
		b := fighter(t, 50, 900)
		at := b.at.step(2)
		b.appear(t, mobID, tt.npc, at, tt.status, tt.flying)
		b.engage(mobID, true)
		if pkt, _, ok := b.fight(now); !ok || pkt != nil {
			t.Errorf("%d：應該站在旁邊等，不是對著牠打", tt.npc)
		}
		b.targetBy, b.chaseBy = now.Add(time.Minute), now.Add(time.Minute)
		if _, _, ok := b.fight(now.Add(lureFor + time.Second)); ok || b.target != 0 {
			t.Errorf("%d：等太久了應該放棄", tt.npc)
		}
		if b.appear(t, mobID, tt.npc, at, tt.status, tt.flying); b.actors[mobID].monster {
			t.Errorf("%d：剛放棄的不要馬上又去等", tt.npc)
		}
	}
}

// 會無所遁形術的把受傷鑽進地下的叫出來；附近沒有、魔力不夠、打不贏時不放。
func TestRevealsBuriedMonsters(t *testing.T) {
	now := time.Now()
	setup := func(level byte, hp int32, far int32) *companion {
		b := fighter(t, level, hp)
		b.teach(detectionID)
		b.mp, b.maxMP = 60, 60
		at := point{b.at.x + far, b.at.y}
		b.appear(t, mobID, spartoiID, at, 0, 0)
		a := b.actors[mobID]
		a.hp = 30
		b.actors[mobID] = a
		b.appear(t, mobID, spartoiID, at, statusBuried, 0)
		return b
	}
	b := setup(26, 300, 3)
	if b.reveal(now) == nil {
		t.Fatal("應該把牠叫出來")
	}
	if b.reveal(now.Add(time.Second)) != nil {
		t.Error("剛放過，不要一直放")
	}
	dud := setup(26, 300, 3)
	if dud.crew.duds.mark(spartoiID, now.Add(time.Minute)); dud.reveal(now) != nil {
		t.Error("怎麼打都沒有傷害的，不要叫出來")
	}
	if setup(26, 300, revealNear+3).reveal(now) != nil {
		t.Error("太遠了，不用叫")
	}
	if setup(5, 40, 3).reveal(now) != nil {
		t.Error("打不贏，不要叫出來")
	}
	if b = setup(26, 300, 3); b.crew.book != nil {
		if b.mp = 10; b.reveal(now) != nil {
			t.Error("魔力不夠")
		}
	}
	if !useful(b.crew.book.skills.Get(detectionID)) {
		t.Error("這個魔法有用，該學")
	}
}
