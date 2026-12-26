package handler_test

// 背景登入驗證：不卡主迴圈、失敗次數限制、驗證期間斷線、同帳號同時登入。

import (
	"encoding/binary"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/l1jgo/server/internal/handler"
	l1net "github.com/l1jgo/server/internal/net"
	"github.com/l1jgo/server/internal/net/packet"
	"github.com/l1jgo/server/internal/persist"
)

// loginReason 取出登入結果封包的原因碼；沒有登入結果時回傳 -1。
func loginReason(sess *l1net.Session) int {
	for _, p := range drain(sess) {
		if p[0] == packet.S_OPCODE_LOGIN_CHECK {
			return int(binary.LittleEndian.Uint16(p[1:]))
		}
	}
	return -1
}

// waitLogin 輪詢到 cond 成立。
func waitLogin(t *testing.T, w *handler.LoginWorker, cond func() bool) {
	t.Helper()
	for deadline := time.Now().Add(10 * time.Second); !cond(); time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("等待背景登入逾時")
		}
		w.Poll()
	}
}

func workerDeps(t *testing.T, perMinute int, accounts ...string) *handler.Deps {
	t.Helper()
	deps := accountDeps(t)
	for _, name := range accounts {
		if _, err := deps.AccountRepo.Create(t.Context(), name, "pw-123456", "", ""); err != nil {
			t.Fatal(err)
		}
	}
	deps.Logins = handler.NewLoginWorker(deps, perMinute)
	return deps
}

func TestLoginWorkerLimitsFailures(t *testing.T) {
	deps := workerDeps(t, 2, "hero")
	try := func(id uint64, account, password string) (*l1net.Session, int) {
		t.Helper()
		sess, reason := login(t, deps, id, account, password), -1
		waitLogin(t, deps.Logins, func() bool {
			if sess.IsClosed() {
				return true
			}
			reason = loginReason(sess)
			return reason >= 0
		})
		return sess, reason
	}

	// 密碼正確不佔額度，之後仍可失敗 2 次
	ok, reason := try(1, "hero", "pw-123456")
	if ok.AccountName != "hero" || reason != 0 {
		t.Fatalf("登入 %q 原因 %d", ok.AccountName, reason)
	}
	if again, reason := try(2, "hero", "pw-123456"); again.AccountName != "" || reason != 7 {
		t.Fatalf("已在線上：%q 原因 %d", again.AccountName, reason)
	}
	for id := range uint64(2) {
		if sess, reason := try(3+id, "hero", "wrong"); sess.IsClosed() || reason != 8 {
			t.Fatalf("額度內的失敗只回錯誤：原因 %d", reason)
		}
	}
	for id := range uint64(2) {
		if sess, _ := try(5+id, "hero", "pw-123456"); !sess.IsClosed() || sess.AccountName != "" {
			t.Fatal("超過次數要斷線，密碼正確也不受理")
		}
	}
}

// 同一個 IP 很多人同時登入：密碼都正確就要全部放行，不可因為前面的還沒驗證完就當成失敗。
// 同時送出很多次猜密碼，也不能超過每分鐘的次數。
func TestLoginWorkerManyAtOnce(t *testing.T) {
	const people, limit = 12, 3
	var names []string
	for i := range people {
		names = append(names, fmt.Sprintf("user%d", i))
	}
	deps := workerDeps(t, limit, names...)
	var sessions []*l1net.Session
	for i, name := range names {
		sessions = append(sessions, login(t, deps, uint64(i+1), name, "pw-123456"))
	}
	left := login(t, deps, 50, "user0", "wrong") // 排隊時離開的不佔次數
	left.Close()
	waitLogin(t, deps.Logins, func() bool {
		return !slices.ContainsFunc(sessions, func(s *l1net.Session) bool { return s.AccountName == "" && !s.IsClosed() })
	})
	for i, s := range sessions {
		if s.AccountName != names[i] {
			t.Fatalf("第 %d 個人密碼正確卻不能登入", i+1)
		}
	}

	var guesses []*l1net.Session
	for i := range uint64(people) {
		guesses = append(guesses, login(t, deps, 100+i, "user0", "wrong"))
	}
	wrong, refused := 0, 0
	waitLogin(t, deps.Logins, func() bool {
		wrong, refused = 0, 0
		for _, s := range guesses {
			if s.IsClosed() {
				refused++
			}
		}
		return refused == people-limit
	})
	for _, s := range guesses {
		if !s.IsClosed() && loginReason(s) == 8 {
			wrong++
		}
	}
	if wrong != limit {
		t.Fatalf("只能猜 %d 次，實際比對了 %d 次", limit, wrong)
	}
}

// 帳號標記為在線時：舊連線還在就讓它下線，再登入一次就能進去；沒有連線在用的是殘留的標記，直接放行。
func TestLoginTakesOverStuckAccount(t *testing.T) {
	db := newFlowDB(t)
	deps := accountDeps(t)
	deps.AccountRepo = persist.NewAccountRepo(db)
	if _, err := deps.AccountRepo.Create(t.Context(), "hero", "pw-123456", "", ""); err != nil {
		t.Fatal(err)
	}
	if err := deps.AccountRepo.SetOnline(t.Context(), "hero", true); err != nil {
		t.Fatal(err)
	}
	sessions := &fakeSessions{connected: true}
	deps.Sessions = sessions

	if s := login(t, deps, 1, "hero", "wrong"); loginReason(s) != 8 || len(sessions.kicked) != 0 {
		t.Fatal("密碼錯誤不可影響線上的人")
	}
	if s := login(t, deps, 2, "hero", "pw-123456"); s.AccountName != "" || loginReason(s) != 7 || len(sessions.kicked) != 1 {
		t.Fatalf("應讓舊連線下線，踢了 %v", sessions.kicked)
	}
	sessions.connected = false
	restore := failOn(t, db, "accounts", "UPDATE")
	if s := login(t, deps, 3, "hero", "pw-123456"); s.AccountName != "" || loginReason(s) != 7 {
		t.Fatal("殘留的標記清不掉時不可放行")
	}
	restore()
	if s := login(t, deps, 4, "hero", "pw-123456"); s.AccountName != "hero" || loginReason(s) != 0 || len(sessions.kicked) != 1 {
		t.Fatal("沒有連線在用的帳號應能登入")
	}
}

func TestLoginWorkerCountsCreatedAccounts(t *testing.T) {
	deps := workerDeps(t, 1)
	deps.Config.Character.AutoCreateAccounts = true
	first := login(t, deps, 1, "new1", "pw")
	waitLogin(t, deps.Logins, func() bool { return first.AccountName == "new1" })
	if second := login(t, deps, 2, "new2", "pw"); !second.IsClosed() {
		t.Fatal("大量自動建帳號要受限制")
	}
}

func TestLoginWorkerIgnoresRepeatsAndDisconnects(t *testing.T) {
	deps := workerDeps(t, 1, "hero", "gone")

	// 驗證中重送會忽略，不佔次數也不斷線
	sess := login(t, deps, 1, "hero", "pw-123456")
	for range 5 {
		handler.HandleAuthDirect(sess, request("hero", "wrong"), deps)
	}
	if sess.AccountName != "" || sess.IsClosed() {
		t.Fatal("主迴圈不可等待驗證")
	}
	waitLogin(t, deps.Logins, func() bool { return sess.AccountName == "hero" })

	// 驗證期間斷線：不可標記上線
	deps.Logins = handler.NewLoginWorker(deps, 0)
	left := login(t, deps, 2, "gone", "pw-123456")
	left.Close()
	handler.HandleAuthDirect(left, request("gone", "pw-123456"), deps)
	after := login(t, deps, 3, "hero", "wrong") // 排在後面，完成時前一個也處理完了
	waitLogin(t, deps.Logins, func() bool { return loginReason(after) >= 0 })
	time.Sleep(200 * time.Millisecond)
	deps.Logins.Poll()
	row := must[*persist.AccountRow](t)(deps.AccountRepo.Load(t.Context(), "gone"))
	if row.Online || left.AccountName != "" {
		t.Fatal("斷線的登入不可佔住帳號")
	}
}

// 驗證發生異常時當成登入失敗，同一條連線之後仍可登入，驗證名額也不會被佔住。
func TestLoginWorkerSurvivesPanic(t *testing.T) {
	deps := workerDeps(t, 0, "hero")
	repo := deps.AccountRepo
	deps.AccountRepo = persist.NewAccountRepo(nil) // 沒有資料庫，查詢會 panic
	var sess *l1net.Session
	for id := range uint64(6) { // 比同時驗證的上限多
		sess = login(t, deps, id+1, "hero", "pw-123456")
		waitLogin(t, deps.Logins, func() bool { return loginReason(sess) == 8 })
	}
	deps.AccountRepo = repo
	handler.HandleAuthDirect(sess, request("hero", "pw-123456"), deps)
	waitLogin(t, deps.Logins, func() bool { return sess.AccountName == "hero" })
}

// 兩條連線同時登入同一帳號，只有一條會成功。
func TestLoginWorkerSameAccountRace(t *testing.T) {
	deps := workerDeps(t, 0, "hero")
	a, b := login(t, deps, 1, "hero", "pw-123456"), login(t, deps, 2, "hero", "pw-123456")
	ra, rb := -1, -1
	waitLogin(t, deps.Logins, func() bool {
		if ra < 0 {
			ra = loginReason(a)
		}
		if rb < 0 {
			rb = loginReason(b)
		}
		return ra >= 0 && rb >= 0
	})
	if min(ra, rb) != 0 || max(ra, rb) != 7 {
		t.Fatalf("登入結果 %d %d", ra, rb)
	}
}

// 密碼正確仍要拒絕：封鎖的帳號，以及標記上線失敗但帳號已在線上。
func TestLoginRefusedAfterPasswordAccepted(t *testing.T) {
	db := newFlowDB(t)
	deps := accountDeps(t)
	deps.AccountRepo = persist.NewAccountRepo(db)
	for _, name := range []string{"banned", "hero"} {
		if _, err := deps.AccountRepo.Create(t.Context(), name, "pw-123456", "", ""); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.Pool.Exec(t.Context(), `UPDATE accounts SET banned = TRUE WHERE name = 'banned'`); err != nil {
		t.Fatal(err)
	}
	if s := login(t, deps, 1, "banned", "pw-123456"); s.AccountName != "" || loginReason(s) != 8 {
		t.Fatal("封鎖的帳號不可登入")
	}
	if err := deps.AccountRepo.SetOnline(t.Context(), "hero", true); err != nil {
		t.Fatal(err)
	}
	restore := failOn(t, db, "accounts", "UPDATE")
	s := login(t, deps, 2, "hero", "pw-123456")
	restore()
	if s.AccountName != "" || loginReason(s) != 7 {
		t.Fatal("資料庫寫入失敗時仍不可重複登入")
	}
}
