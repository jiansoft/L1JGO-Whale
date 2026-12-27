package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/l1jgo/server/internal/net/packet"
)

// 關掉再上線：身上的稅金要存回倉庫。舊的帳裡還有送到一半的分紅，也一樣存回去。
func TestLedgerSurvivesRestart(t *testing.T) {
	path := ledgerPath(filepath.Join(t.TempDir(), "notes.json"), "buddy")
	old := `{"clan":"諸神殿堂","share":300,"left":600,"pots":{"諸神殿堂":900},"purses":{"護衛":300},"given":5}`
	if err := os.WriteFile(path, []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}
	zeus, _, _, _, _ := temple(t)
	f := &zeus.crew.fund
	if err := f.open(path); err != nil {
		t.Fatal(err)
	}
	zeus.holds(t, 5000)
	zeus.levy, zeus.recalled = 2000, true
	zeus.tally()
	f.see(wolfName, 77)

	// 重新上線
	again, god, _, _, _ := temple(t)
	g := &again.crew.fund
	if err := g.open(path); err != nil {
		t.Fatal(err)
	}
	if g.pot(wolfName) != 77 || g.pot(templeName) != 900 {
		t.Fatalf("帳不對：%+v", g.ledger)
	}
	again.tally()
	if again.recalled {
		t.Fatal("背包還沒收到，先不要查帳")
	}
	for b, want := range map[*companion]int32{again: 2000, god: 300} {
		b.holds(t, 5000)
		b.tally()
		b.tally()
		if b.levy != want || g.purse(b.charName) != want {
			t.Errorf("%s 身上有 %d 要存回去，帳上是 %d，應該是 %d", b.charName, b.levy, g.purse(b.charName), want)
		}
	}
	again.levy = 0
	if again.tally(); g.purse(again.charName) != 0 || len(g.Purses) != 1 {
		t.Errorf("存好了就不用再記：%v", g.Purses)
	}
}

// 檔案壞掉時要說，不要默默從頭開始；沒有設定檔案時不存。
func TestLedgerRefusesBrokenFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "dividend.json")
	if err := os.WriteFile(path, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	var f fund
	if f.open(path) == nil {
		t.Error("檔案壞了，應該回報")
	}
	f.carry("某人", 5)
	if raw, _ := os.ReadFile(path); string(raw) != "{" {
		t.Error("讀不懂的檔案不要蓋掉")
	}
}

// 城主辦完事，不管基地在哪裡，都用回家的卷軸離開；從狄亞得走出來要經過五層地監。
func TestLordLeavesByScrollFromAnyCamp(t *testing.T) {
	for camp, k := range camps {
		zeus, _, _, _, now := temple(t)
		zeus.camp, zeus.mapID, zeus.at = camp, 330, point{32735, 32985}
		zeus.steward = steward{keep: diad, auditBy: now.Add(time.Minute), chore: len(chores)}
		zeus.give(t, 811, homeScrollID, 1, "")
		pkt, _, ok := zeus.audit(now)
		if !ok || pkt == nil || pkt.RawBytes()[0] != packet.C_OPCODE_USE_ITEM || packet.NewReader(pkt.RawBytes()).ReadD() != 811 {
			t.Errorf("基地在 %v 時沒有用卷軸離開：%v", k.place, pkt)
		}
	}
}
