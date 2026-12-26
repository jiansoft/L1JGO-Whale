package handler_test

import (
	"fmt"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/ipban"
	"github.com/l1jgo/server/internal/persist"
)

type fakeShutdown struct {
	after  time.Duration
	active bool
}

func (f *fakeShutdown) Schedule(after time.Duration) { f.after, f.active = after, true }
func (f *fakeShutdown) Cancel() bool                 { was := f.active; f.active = false; return was }

type fakeSessions struct {
	kicked    []string
	connected bool
}

func (f *fakeSessions) BlockIPs(ipban.List) int { return 0 }

func (f *fakeSessions) AccountConnected(string) bool { return f.connected }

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

func TestGMBanIPCommand(t *testing.T) {
	db := newFlowDB(t)
	deps, gm, sess := newGMFlow(t)
	sess.IP = "9.9.9.9:50000"
	deps.AccountRepo, deps.CharRepo, deps.IPBans = persist.NewAccountRepo(db), persist.NewCharacterRepo(db), persist.NewIPBanRepo(db)
	ctx := t.Context()
	for name, ip := range map[string]string{"bad": "1.2.3.4:50001", "never": "", "neighbor": "9.9.9.9:50002"} {
		if _, err := deps.AccountRepo.Create(ctx, name, "pw-123456", ip, ""); err != nil {
			t.Fatal(err)
		}
	}
	if err := deps.CharRepo.Create(ctx, &persist.CharacterRow{AccountName: "bad", Name: "離線角色", Level: 1}); err != nil {
		t.Fatal(err)
	}
	banned := func(want ...string) {
		t.Helper()
		list, err := deps.IPBans.IPs(ctx)
		if err != nil || len(list) != len(want) {
			t.Fatalf("名單 %v %v，應為 %v", list, err, want)
		}
		for _, ip := range want {
			if !list.Contains(ip) {
				t.Fatalf("名單 %v 缺少 %s", list, ip)
			}
		}
	}
	run := func(cmd string) string {
		handler.HandleGMCommand(sess, gm, cmd, deps)
		return string(joinPackets(drain(sess)))
	}

	// 找不到、沒有登入紀錄、範圍太大、GM 自己正在用的 IP
	for _, cmd := range []string{".banip nobody", ".banip never", ".banip 1.*", ".banip 9.9.9.9", ".banip 9.9.*", ".banip neighbor"} {
		run(cmd)
		banned()
	}
	run(".banip 離線角色 bot user")
	run(".banip 5.6.7.*")
	banned("1.2.3.4", "5.6.7.8")
	if out := run(".banip"); !strings.Contains(out, "1.2.3.4") || !strings.Contains(out, "bot user") || !strings.Contains(out, "5.6.7.0/24") {
		t.Fatalf("名單 %q", out)
	}
	for _, cmd := range []string{".unbanip", ".unbanip x", ".unbanip 8.8.8.8", ".unbanip 5.6.7.8"} {
		run(cmd)
		banned("1.2.3.4", "5.6.7.8")
	}
	run(".unbanip 5.6.7.*")
	banned("1.2.3.4")

	for i := range 20 {
		if err := deps.IPBans.Add(ctx, netip.MustParsePrefix(fmt.Sprintf("10.0.0.%d/32", i)), "", ""); err != nil {
			t.Fatal(err)
		}
	}
	if out := run(".banip"); strings.Contains(out, "1.2.3.4") || strings.Count(out, "10.0.0.") != 20 {
		t.Fatalf("只列出最新的 20 筆：%q", out)
	}

	deps.IPBans = persist.NewIPBanRepo(closedDB(t))
	for _, cmd := range []string{".banip", ".banip 1.2.3.5", ".unbanip 1.2.3.4"} {
		if out := run(cmd); out == "" {
			t.Fatalf("%s 資料庫錯誤要告訴 GM", cmd)
		}
	}
	deps.IPBans = persist.NewIPBanRepo(db)
	if list, err := deps.IPBans.IPs(ctx); err != nil || len(list) != 21 {
		t.Fatalf("資料庫錯誤時不可變更：%v %v", list, err)
	}
}
