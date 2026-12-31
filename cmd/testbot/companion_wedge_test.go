package main

import (
	"slices"
	"testing"
	"time"

	"github.com/l1jgo/server/internal/net/packet"
)

// 旁邊站著 NPC 時，伺服器不讓人走過去，要繞開；正式伺服器上有兩隻一直往 NPC 身上走，出不來。
func TestLeavesTheWallAroundNPC(t *testing.T) {
	now := time.Now()
	for at, npc := range map[point]point{{33122, 33384}: {33123, 33385}, {33050, 33387}: {33050, 33386}} {
		b := fighter(t, 8, 120)
		b.onTerrain(t)
		b.mode, b.mapID, b.at = modeFree, 4, at
		b.actors[9001] = actor{at: npc}
		for range wedgeReach {
			if _, _, ok := b.unwedge(now); !ok {
				break
			}
			if b.at == npc {
				t.Errorf("%v：走到 NPC 站的 %v", at, npc)
			}
		}
		if len(b.wayOut) > 0 || !b.crew.lands.joined(b.crew.maps, b.mapID, b.at, b.nearestTown().at) {
			t.Errorf("%v：繞過 NPC 走到 %v，還是走不到村莊", at, b.at)
		}
	}
}

// 陷在牆裡：有卷軸就回村，沒有就走回旁邊能走的地方；正式伺服器上真的有人站在這些格子裡。
func TestLeavesTheWall(t *testing.T) {
	now := time.Now()
	for _, at := range []place{
		{400, point{32560, 32714}}, {4, point{33178, 33183}}, {4, point{32601, 32767}}, {4, point{32632, 32800}}, {4, point{32745, 32464}},
		{4, point{32643, 32543}}, {4, point{32748, 32457}}, {4, point{32629, 32758}}, {4, point{32745, 32662}}, {4, point{33077, 33370}},
		{4, point{32748, 32429}}, {4, point{32740, 32418}}, {4, point{33047, 33398}}, {4, point{33050, 33387}}, {4, point{33122, 33384}}, {4, point{33123, 33383}},
	} {
		b := fighter(t, 10, 200)
		b.onTerrain(t)
		b.mode, b.mapID, b.at = modeFree, at.mapID, at.at
		if first, _ := b.roam(now); first == nil || first.RawBytes()[0] != packet.C_OPCODE_MOVE || b.wayAt != (place{b.mapID, b.at}) {
			t.Errorf("%v：最優先的事是離開牆裡", at)
		}
		b.at, b.wayOut = at.at, nil
		steps := 0
		for ; (b.boxed(b.at) || len(b.wayOut) > 0) && steps <= wedgeReach; steps++ {
			from := b.at
			pkt, _, _ := b.unwedge(now)
			if pkt == nil || pkt.RawBytes()[0] != packet.C_OPCODE_MOVE || b.at.distance(from) != 1 {
				t.Errorf("%v：應該走一步", at)
				break
			}
		}
		if town := b.nearestTown(); b.boxed(b.at) || town.mapID == b.mapID && !b.crew.lands.joined(b.crew.maps, b.mapID, b.at, town.at) {
			t.Errorf("%v：走了 %d 步到 %v，還是走不到村莊", at, steps, b.at)
		}
		if _, _, ok := b.unwedge(now); ok {
			t.Errorf("%v：已經出來了", at)
		}
		b.at = at.at
		b.give(t, 77, homeScrollID, 1, "")
		if pkt, _, _ := b.unwedge(now); used(pkt) != 77 {
			t.Errorf("%v：有卷軸就用卷軸", at)
		}
		if pkt, _, _ := b.unwedge(now); pkt == nil || pkt.RawBytes()[0] != packet.C_OPCODE_MOVE {
			t.Errorf("%v：卷軸剛用過，先用走的", at)
		}
	}
}

// track 在奇岩的賽狗跑道裡，四面都是牆。
var track = place{4, point{33500, 32865}}

// 賽狗跑道以前牆角有一格斜著走得進去，將近五百個人困在裡面：找路不能往裡面走，已經在裡面的用卷軸離開。
func TestLeavesTheRaceTrack(t *testing.T) {
	now := time.Now()
	rich, poor := squadOf(t)
	rich.at = point{33540, 32830}
	for range 60 {
		if _, _, ok := rich.walk(track.at, 2); !ok {
			break
		}
	}
	if rich.crew.lands.joined(rich.crew.maps, 4, rich.at, track.at) {
		t.Errorf("走到 %v，不該走進跑道", rich.at)
	}
	rich.at, poor.at = track.at, point{track.at.x + 2, track.at.y}
	both := []*companion{rich, poor}
	for _, b := range both {
		if _, _, ok := b.unwedge(now); ok || !b.trapped {
			t.Errorf("%s 沒有卷軸，現在沒有辦法", b.charName)
		}
	}
	for _, b := range both {
		if b.report(now); rich.crew.posts[b.charName].squad {
			t.Errorf("%s 出不去，不能編隊，不然別人會跟著走進來", b.charName)
		}
	}
	rich.give(t, 920, teleportScrollID, 1, "")
	if pkt, _, _ := rich.unwedge(now); used(pkt) != 920 {
		t.Error("只有一張瞬間移動卷軸，就自己用")
	}
	if _, _, ok := rich.unwedge(now); ok {
		t.Error("剛用過，等伺服器傳送")
	}
	rich.give(t, 921, homeScrollID, 1, "")
	if pkt, _, _ := rich.unwedge(now); pkt == nil || pkt.RawBytes()[0] != packet.C_OPCODE_DROP {
		t.Error("有兩張，先分一張給旁邊沒有卷軸的人")
	}
	poor.give(t, 930, ivoryHomeID, 1, "")
	poor.report(now)
	rich.crew.received(poor.charName)
	if rich.lendScroll(now) != nil {
		t.Error("他自己有卷軸，不用給")
	}
	poor.lose(930)
	poor.trapped = false
	poor.report(now)
	if rich.lendScroll(now) != nil {
		t.Error("他在牆外面，撿不到")
	}
	poor.trapped = true
	poor.report(now)
	rich.lendScroll(now)
	const pile = firstGroundID + 1
	for _, b := range both {
		b.litter = map[int32]leftover{pile: {at: rich.at}}
	}
	if pkt, _, _ := poor.unwedge(now); pkt == nil || pkt.RawBytes()[0] != packet.C_OPCODE_GET {
		t.Error("應該去撿留給自己的卷軸")
	}
	if pkt, _, _ := rich.unwedge(now.Add(20 * time.Second)); used(pkt) != 921 {
		t.Error("已經給過了，換自己回村")
	}
	rich.at = rally.at
	if _, _, ok := rich.unwedge(now.Add(time.Minute)); ok || rich.trapped {
		t.Error("在村莊裡，不用離開")
	}
}

// 村莊、城堡和洞口旁邊都走得出去，不能當成困住了。
func TestKnowsItCanLeave(t *testing.T) {
	b := army(t, "甲盟", 45, 1)[0]
	for _, w := range b.crew.book.towns {
		for _, at := range w.Back {
			if b.mapID, b.at = w.MapID, (point{at[0], at[1]}); b.cutOff() {
				t.Errorf("%s %v 走得出去", w.Name, b.at)
			}
		}
	}
	for _, hold := range b.crew.book.holds {
		for _, at := range append(slices.Concat(hold.posts...), hold.muster, hold.tower) {
			if b.mapID, b.at = hold.mapID, at; b.cutOff() {
				t.Errorf("%s %v 走得出去", hold.name, b.at)
			}
		}
	}
	for _, c := range []struct {
		why string
		at  place
		cut bool
	}{
		{"走洞口回得到大洞穴的村莊", place{cavernMap, point{32794, 32833}}, false},
		{"旁邊有洞口，但那幾塊只通往彼此", place{cavernMap, point{32715, 32669}}, true},
		{"大洞穴的通道分成三塊，這一塊通到外面", place{cavernPass, point{32768, 32791}}, false},
		{"大洞穴的通道分成三塊，這一塊不通", place{cavernPass, point{32808, 32794}}, true},
		{"整張地圖本來就要用卷軸才離得開", place{valleyCave, b.crew.valleyMouth(t)}, false},
	} {
		if b.mapID, b.at = c.at.mapID, c.at.at; b.crew.lands.of(b.crew.maps, b.mapID).at(b.at) == 0 || b.cutOff() != c.cut {
			t.Errorf("%s：%v 走不出去 %v", c.why, c.at, b.cutOff())
		}
	}
}

// valleyMouth 是走進隱藏之谷地監以後的落點。
func (c *crew) valleyMouth(t *testing.T) point {
	t.Helper()
	i := slices.IndexFunc(c.book.gates, func(g gate) bool { return g.toMap == valleyCave })
	if i < 0 {
		t.Fatal("找不到隱藏之谷地監的入口")
	}
	return c.book.gates[i].to
}

// 旁邊三格都是牆、又沒有回家的卷軸，就用瞬間移動；旁邊的人一張都沒有時，先分給他。
func TestBlinksOutOfTheWall(t *testing.T) {
	now := time.Now()
	b, poor := squadOf(t)
	for _, m := range []*companion{b, poor} {
		m.mode, m.mapID, m.at = modeFree, 4, point{32880, 33525}
		if _, _, ok := m.unwedge(now); ok || !m.boxed(m.at) || !m.trapped {
			t.Error("沒有卷軸，也沒有路")
		}
		m.report(now)
	}
	b.give(t, 922, teleportScrollID, 2, " (2)")
	if pkt, _, _ := b.unwedge(now); pkt == nil || pkt.RawBytes()[0] != packet.C_OPCODE_DROP {
		t.Error("先分一張給旁邊沒有卷軸的人")
	}
	if pkt, _, _ := b.unwedge(now); used(pkt) != 922 {
		t.Error("應該用瞬間移動卷軸")
	}
}

// 不能瞬間移動的地圖，瞬間移動卷軸沒有用，不能當成離得開，也不用分給別人。
func TestSharesOnlyScrollsThatWork(t *testing.T) {
	now := time.Now()
	b, poor := squadOf(t)
	for _, m := range []*companion{b, poor} {
		m.mode, m.mapID, m.at = modeFree, cavernPass, point{32808, 32794}
		m.give(t, 922, teleportScrollID, 5, " (5)")
		if pkt, _, ok := m.unwedge(now); ok || !m.trapped {
			t.Errorf("這裡不能瞬間移動，卻送出 %v", pkt)
		}
		m.report(now)
	}
	b.give(t, 923, homeScrollID, 2, " (2)")
	if pkt, _, _ := b.unwedge(now); pkt == nil || pkt.RawBytes()[0] != packet.C_OPCODE_DROP {
		t.Error("分一張回家卷軸給他")
	}
}

// 困在出不去的空地、身上只有隱藏之谷的卷軸：12 級以下的用它離開；超過的等同血盟的王族叫。
func TestLeavesPocketWithoutHomeScroll(t *testing.T) {
	now := time.Now()
	for _, c := range []struct {
		level  byte
		leaves bool
	}{{10, true}, {27, false}} {
		b := growingCompanion(t, classWizard, c.level)
		b.onTerrain(t)
		b.mode, b.mapID, b.at, b.clan = modeFree, 4, point{32613, 33507}, "冰霜之翼"
		b.give(t, 922, valleyScrollID, 4, " (4)")
		b.crew.hails.attend(b.clan, now)
		pkt, _, _ := b.unwedge(now)
		if !b.trapped {
			t.Fatalf("%d 級：這塊空地走不出去", c.level)
		}
		if (used(pkt) == 922) != c.leaves {
			t.Errorf("%d 級：用卷軸 %v，應該是 %v", c.level, used(pkt) == 922, c.leaves)
		}
		if b.stayed.Equal(now) == c.leaves {
			t.Errorf("%d 級：等人叫 %v", c.level, b.stayed.Equal(now))
		}
	}
}
