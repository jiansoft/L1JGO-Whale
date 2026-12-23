package handler_test

import (
	"strings"
	"testing"
	"time"

	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/persist"
)

type fakeShutdown struct {
	after  time.Duration
	active bool
}

func (f *fakeShutdown) Schedule(after time.Duration) { f.after, f.active = after, true }
func (f *fakeShutdown) Cancel() bool                 { was := f.active; f.active = false; return was }

type fakeSessions struct{ kicked []string }

func (f *fakeSessions) KickAccount(account string) int {
	f.kicked = append(f.kicked, account)
	return 1
}

func TestGMAnnounceReachesEveryone(t *testing.T) {
	deps, gm, sess := newGMFlow(t)
	_, other := newPlayer(t, deps, 2, "乙")
	handler.HandleGMCommand(sess, gm, ".announce", deps)
	if n := len(drain(other)); n != 0 {
		t.Fatalf("沒有內容不可公告，收到 %d 個封包", n)
	}
	drain(sess)
	handler.HandleGMCommand(sess, gm, ".announce  maintenance   at 10", deps)
	for _, s := range []string{string(joinPackets(drain(sess))), string(joinPackets(drain(other)))} {
		if strings.Count(s, "maintenance   at 10") != 2 {
			t.Fatalf("公告應保留原文並顯示在聊天與畫面中央：%q", s)
		}
	}
}

func joinPackets(packets [][]byte) (all []byte) {
	for _, p := range packets {
		all = append(all, p...)
	}
	return all
}

func TestGMShutdownCommand(t *testing.T) {
	deps, gm, sess := newGMFlow(t)
	run := func(cmd string) { handler.HandleGMCommand(sess, gm, cmd, deps); drain(sess) }
	run(".shutdown 5") // 沒有接上關機系統
	f := &fakeShutdown{}
	deps.Shutdown = f
	for _, bad := range []string{".shutdown", ".shutdown x", ".shutdown -1", ".shutdown 1441", ".shutdown 5 6", ".shutdown cancel"} {
		if run(bad); f.active {
			t.Fatalf("%q 不可開始倒數", bad)
		}
	}
	if run(".shutdown 5"); !f.active || f.after != 5*time.Minute {
		t.Fatalf("倒數 %v", f.after)
	}
	if run(".shutdown CANCEL"); f.active {
		t.Fatal("應取消倒數")
	}
}

func TestGMKickCommand(t *testing.T) {
	deps, gm, sess := newGMFlow(t)
	target, targetSess := newPlayer(t, deps, 2, "乙")
	boss, bossSess := newPlayer(t, deps, 3, "丙")
	boss.AccessLevel = 200
	run := func(cmd string) { handler.HandleGMCommand(sess, gm, cmd, deps); drain(sess) }
	for _, cmd := range []string{".kick", ".kick 沒這個人", ".kick 丙", ".kick 甲"} {
		run(cmd)
	}
	if targetSess.IsClosed() || bossSess.IsClosed() || sess.IsClosed() {
		t.Fatal("不該斷線的人被斷線")
	}
	if run(".kick " + target.Name); !targetSess.IsClosed() {
		t.Fatal("應讓玩家斷線")
	}
}

func TestGMBanCommand(t *testing.T) {
	db := newFlowDB(t)
	deps, gm, sess := newGMFlow(t)
	kicks := &fakeSessions{}
	deps.AccountRepo, deps.CharRepo, deps.Sessions = persist.NewAccountRepo(db), persist.NewCharacterRepo(db), kicks
	ctx := t.Context()
	for _, name := range []string{"bad", "boss", "gmchar"} {
		if _, err := deps.AccountRepo.Create(ctx, name, "pw-123456", "", ""); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.Pool.Exec(ctx, `UPDATE accounts SET access_level = 200 WHERE name = 'boss'`); err != nil {
		t.Fatal(err)
	}
	for name, account := range map[string]string{"離線角色": "bad", "管理角色": "gmchar"} {
		if err := deps.CharRepo.Create(ctx, &persist.CharacterRow{AccountName: account, Name: name, Level: 1}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.Pool.Exec(ctx, `UPDATE characters SET access_level = 200 WHERE name = '管理角色'`); err != nil {
		t.Fatal(err)
	}
	banned := func(account string) bool {
		t.Helper()
		row, err := deps.AccountRepo.Load(ctx, account)
		if err != nil || row == nil {
			t.Fatal(account, err)
		}
		return row.Banned
	}
	run := func(cmd string) { handler.HandleGMCommand(sess, gm, cmd, deps); drain(sess) }

	for _, cmd := range []string{".ban", ".ban nobody", ".ban boss", ".ban 管理角色"} {
		run(cmd)
	}
	if banned("bad") || banned("boss") || banned("gmchar") || len(kicks.kicked) != 0 {
		t.Fatalf("不該封鎖的帳號被封鎖，斷線 %v", kicks.kicked)
	}
	if run(".ban 離線角色"); !banned("bad") || len(kicks.kicked) != 1 || kicks.kicked[0] != "bad" {
		t.Fatalf("用角色名稱封鎖 banned=%v 斷線=%v", banned("bad"), kicks.kicked)
	}
	// 已封鎖的帳號不能標記上線，正在驗證密碼時被封鎖也進不來
	if marked, err := deps.AccountRepo.MarkOnline(ctx, "bad", ""); err != nil || marked {
		t.Fatalf("封鎖的帳號不可上線 marked=%v err=%v", marked, err)
	}
	if run(".unban BAD"); banned("bad") {
		t.Fatal("用帳號解除封鎖（不分大小寫）")
	}
	if marked, err := deps.AccountRepo.MarkOnline(ctx, "bad", ""); err != nil || !marked {
		t.Fatalf("解除後可以上線 marked=%v err=%v", marked, err)
	}
	if names, err := deps.AccountRepo.BannedOnline(ctx); err != nil || len(names) != 0 {
		t.Fatalf("名單 %v %v", names, err)
	}
	deps.Sessions = nil
	run(".ban bad")
	if names, err := deps.AccountRepo.BannedOnline(ctx); err != nil || len(names) != 1 || names[0] != "bad" {
		t.Fatalf("封鎖但仍在線上的帳號 %v %v", names, err)
	}

	broken := closedDB(t)
	deps.CharRepo = persist.NewCharacterRepo(broken)
	run(".unban bad")
	deps.CharRepo, deps.AccountRepo = persist.NewCharacterRepo(db), persist.NewAccountRepo(broken)
	run(".unban bad")
	deps.AccountRepo = persist.NewAccountRepo(db)
	if !banned("bad") {
		t.Fatal("資料庫錯誤時不可變更")
	}
}
