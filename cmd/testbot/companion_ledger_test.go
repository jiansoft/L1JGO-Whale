package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/l1jgo/server/internal/net/packet"
	"github.com/l1jgo/server/internal/world"
)

// 關掉再上線：身上的稅金要存回倉庫，還沒領錢的那幾趟重新找人送，送過的血盟不再送。
func TestLedgerSurvivesRestart(t *testing.T) {
	path := ledgerPath(filepath.Join(t.TempDir(), "notes.json"), "buddy")
	zeus, god, _, _, now := temple(t)
	f := &god.crew.fund
	if err := f.open(path); err != nil {
		t.Fatal(err)
	}
	god.standing = world.ClanRankGuardian
	tell(now, god)
	f.see(templeName, 900)
	three := map[string]int32{wolfName: 20, "另一個血盟": 30, "還有一個": 40}
	f.begin(templeName, three, now)
	zeus.holds(t, 5000)
	zeus.levy = 2000
	god.holds(t, 700)
	god.takeJob(now)
	f.drew(god.charName, 300)
	god.parcel.gold = 300
	for _, b := range []*companion{zeus, god} {
		b.recalled = true
		b.tally()
	}
	f.jobs["另一個護衛"] = parcel{to: "某人", clan: "某盟"} // 接了還沒領錢
	f.Left -= f.Share
	f.settle("沒有接工作的人", now)
	f.see(wolfName, 77)

	// 重新上線
	again, courier, _, _, now := temple(t)
	g := &again.crew.fund
	if err := g.open(path); err != nil {
		t.Fatal(err)
	}
	if g.Left != 600 || g.Share != 300 || g.pot(wolfName) != 77 || g.pot(templeName) != 900 {
		t.Fatalf("帳不對：%+v", g.ledger)
	}
	again.tally()
	if again.recalled {
		t.Fatal("背包還沒收到，先不要查帳")
	}
	for b, want := range map[*companion]int32{again: 2000, courier: 300} {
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

	// 還沒送完又收到稅金，先送完這一輪；太久了才重新分
	g.see(templeName, 9000)
	if g.begin(templeName, three, now.Add(time.Minute)); g.Share != 300 {
		t.Errorf("這一輪還沒送完，每個還是 300，不是 %d", g.Share)
	}
	if g.begin(templeName, three, now.Add(roundMost+time.Minute)); g.Share != 3000 {
		t.Errorf("太久了，要重新分，每個 3000，不是 %d", g.Share)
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
		zeus.steward = steward{keep: sharedKeep, auditBy: now.Add(time.Minute), chore: len(chores)}
		zeus.give(t, 811, homeScrollID, 1, "")
		pkt, _, ok := zeus.audit(now)
		if !ok || pkt == nil || pkt.RawBytes()[0] != packet.C_OPCODE_USE_ITEM || packet.NewReader(pkt.RawBytes()).ReadD() != 811 {
			t.Errorf("基地在 %v 時沒有用卷軸離開：%v", k.place, pkt)
		}
	}
}
