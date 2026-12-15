package handler_test

// 好友名單與 /who：新增、重複、查無此人、資料庫故障與上線狀態。

import (
	"testing"

	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/persist"
	"github.com/l1jgo/server/internal/world"
)

func TestBuddyListFlow(t *testing.T) {
	deps := newServerDeps(t)
	db := newFlowDB(t)
	deps.CharRepo, deps.BuddyRepo = persist.NewCharacterRepo(db), persist.NewBuddyRepo(db)
	deps.AccountRepo = persist.NewAccountRepo(db)
	if _, err := deps.AccountRepo.Create(t.Context(), "acc", "pw-123456", "", ""); err != nil {
		t.Fatal(err)
	}
	ids := map[string]int32{}
	for _, name := range []string{"我方", "朋友"} {
		row := &persist.CharacterRow{AccountName: "acc", Name: name, Level: 1, HP: 1, MaxHP: 1, MapID: 4}
		if err := deps.CharRepo.Create(t.Context(), row); err != nil {
			t.Fatal(err)
		}
		ids[name] = row.ID
	}
	me, sess := newPlayer(t, deps, ids["我方"], "我方")

	add := func(name string, want int) {
		t.Helper()
		handler.HandleAddBuddy(sess, request(name), deps)
		if len(me.Buddies) != want {
			t.Fatalf("新增 %q 後名單 %d 筆，應為 %d", name, len(me.Buddies), want)
		}
	}
	add("", 0)
	add("我方", 0)
	add("不存在", 0)
	add("朋友", 1)
	add("朋友", 1)

	drain(sess)
	handler.HandleQueryBuddy(sess, request(), deps)
	offline := drain(sess)
	newPlayer(t, deps, ids["朋友"], "朋友")
	handler.HandleQueryBuddy(sess, request(), deps)
	online := drain(sess)
	if len(offline) != 1 || len(online) != 1 || len(online[0]) <= len(offline[0]) {
		t.Fatalf("上線好友應出現在名單封包：%d → %d", len(offline), len(online))
	}

	handler.HandleRemoveBuddy(sess, request(""), deps)
	handler.HandleRemoveBuddy(sess, request("沒這人"), deps)
	handler.HandleRemoveBuddy(sess, request("朋友"), deps)
	if len(me.Buddies) != 0 {
		t.Fatalf("刪除後名單 %d 筆", len(me.Buddies))
	}
	rows, err := deps.BuddyRepo.LoadByCharID(t.Context(), me.CharID)
	if err != nil || len(rows) != 0 {
		t.Fatalf("資料庫仍有好友：%v %v", rows, err)
	}

	// 資料庫故障時記憶體名單不可多出資料庫沒有的好友
	healthy := deps.BuddyRepo
	deps.BuddyRepo = persist.NewBuddyRepo(closedDB(t))
	add("朋友", 0)
	me.Buddies = []world.BuddyEntry{{CharID: ids["朋友"], Name: "朋友"}}
	handler.HandleRemoveBuddy(sess, request("朋友"), deps)
	deps.BuddyRepo = healthy
	deps.CharRepo = persist.NewCharacterRepo(closedDB(t))
	add("朋友", 0)

	// 不在世界中的連線一律忽略
	ghost := newSession(t, 999)
	handler.HandleQueryBuddy(ghost, request(), deps)
	handler.HandleAddBuddy(ghost, request("朋友"), deps)
	handler.HandleRemoveBuddy(ghost, request("朋友"), deps)
	handler.HandleWho(ghost, request("朋友"), deps)
	if n := len(drain(ghost)); n != 0 {
		t.Fatalf("幽靈連線收到 %d 個封包", n)
	}
}

func TestWhoCommand(t *testing.T) {
	deps := newServerDeps(t)
	_, sess := newPlayer(t, deps, 1, "甲")
	target, _ := newPlayer(t, deps, 2, "乙")
	seen := map[string]bool{}
	for _, c := range []struct {
		title, clan string
		lawful      int32
	}{{"", "", 0}, {"稱號", "血盟", 32767}, {"", "血盟", -500}} {
		target.Title, target.ClanName, target.Lawful = c.title, c.clan, c.lawful
		drain(sess)
		handler.HandleWho(sess, request("乙"), deps)
		got := drain(sess)
		if len(got) != 1 {
			t.Fatalf("查詢線上角色應回一個封包：%d", len(got))
		}
		seen[string(got[0])] = true
	}
	if len(seen) != 3 {
		t.Fatalf("陣營、稱號與血盟應反映在回應：%d 種", len(seen))
	}
	for _, name := range []string{"", "不在線上"} {
		handler.HandleWho(sess, request(name), deps)
		if len(drain(sess)) != 1 {
			t.Fatalf("查不到 %q 時應回線上人數", name)
		}
	}
}
