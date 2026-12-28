package handler

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/l1jgo/server/internal/guard"
	"github.com/l1jgo/server/internal/net"
	"github.com/l1jgo/server/internal/persist"
	"github.com/l1jgo/server/internal/world"
	"go.uber.org/zap"
)

const (
	loginWorkers    = 4 // 同時讀角色資料的上限也是這個數； 同時驗證密碼的上限；bcrypt 很吃 CPU，不能讓登入潮佔滿所有核心
	loginDBTimeout  = 5 * time.Second
	loginRateWindow = time.Minute
)

// loginRequest 是一次登入嘗試。
type loginRequest struct {
	sess     *net.Session
	account  string
	password string
	auto     bool // BeanFun 自動登入，失敗時的錯誤碼不同
}

func (r loginRequest) wrongPassCode() byte {
	if r.auto {
		return loginAutoWrongPass
	}
	return loginWrongPass
}

func (r loginRequest) noAccountCode() byte {
	if r.auto {
		return loginAutoNoAccount
	}
	return loginWrongPass
}

// loginResult 是帳密驗證的結果；account 為 nil 代表失敗，原因在 reason。
type loginResult struct {
	req     loginRequest
	account *persist.AccountRow
	created bool // 這次登入自動建立的帳號
	skipped bool // 輪到時已經斷線，沒有比對密碼
	reason  byte
	chars   []persist.CharacterRow // 先讀好的角色清單；nil 代表要由主迴圈自己讀
}

// LoginWorker 在背景驗證帳號密碼。
// bcrypt 一次要數十毫秒，放在遊戲主迴圈會讓所有玩家一起卡住；
// 背景只負責讀帳號與比對密碼，登入的後續步驟由 Poll 在主迴圈完成。
// 除了 verify 之外的方法都只能由主迴圈呼叫。
type LoginWorker struct {
	deps    *Deps
	slots   chan struct{}
	done    chan loginResult
	pending map[uint64]struct{} // 驗證中的連線
	limiter *loginLimiter       // nil = 不限制

	readers chan struct{} // 讀角色資料的名額，不和很慢的密碼比對搶
	entries chan entry    // 讀好資料、等著進入世界的角色
}

// NewLoginWorker 建立登入驗證器；perMinute 是同一 IP 每分鐘可失敗的次數，不大於 0 代表不限制。
func NewLoginWorker(deps *Deps, perMinute int) *LoginWorker {
	w := &LoginWorker{
		deps:    deps,
		slots:   make(chan struct{}, loginWorkers),
		done:    make(chan loginResult, 64),
		pending: make(map[uint64]struct{}),
		readers: make(chan struct{}, loginWorkers),
		entries: make(chan entry, loginWorkers),
	}
	if perMinute > 0 {
		w.limiter = &loginLimiter{max: perMinute, byIP: make(map[string]*loginWindow)}
	}
	return w
}

func (w *LoginWorker) submit(req loginRequest) {
	if _, busy := w.pending[req.sess.ID]; busy || req.sess.IsClosed() {
		return // 上一次還在驗證時忽略重送；已斷線的不必處理
	}
	w.pending[req.sess.ID] = struct{}{}
	if w.limiter == nil {
		go w.verify(req)
		return
	}
	win := w.limiter.window(req.sess.RemoteIP(), time.Now())
	win.waiting = append(win.waiting, req)
	w.startWaiting(win)
}

// startWaiting 依序處理這個 IP 排隊中的登入。驗證中的都當成可能失敗，額度不夠時先等前面的結果，
// 這樣同一個 IP 很多人同時登入時，密碼正確的不會被誤擋，猜密碼的也不能靠同時送出超過次數。
func (w *LoginWorker) startWaiting(win *loginWindow) {
	for len(win.waiting) > 0 {
		blocked := win.failed >= w.limiter.max
		if !blocked && win.failed+win.running >= w.limiter.max {
			return
		}
		req := win.waiting[0]
		win.waiting = win.waiting[1:]
		switch {
		case req.sess.IsClosed():
			delete(w.pending, req.sess.ID)
		case blocked:
			delete(w.pending, req.sess.ID)
			w.refuse(win, req)
		default:
			win.running++
			go w.verify(req)
		}
	}
}

// refuse 拒絕失敗太多次的 IP 並斷線。
func (w *LoginWorker) refuse(win *loginWindow, req loginRequest) {
	if !win.warned { // 每個時段只記一次，避免被洗版
		win.warned = true
		w.deps.Log.Warn("登入嘗試過於頻繁，暫時拒絕", zap.String("ip", req.sess.RemoteIP()), zap.Int("每分鐘上限", w.limiter.max))
	}
	sendLoginResult(req.sess, req.wrongPassCode())
	req.sess.CloseAfterFlush()
}

func (w *LoginWorker) verify(req loginRequest) {
	w.slots <- struct{}{}
	// 驗證發生異常時當成登入失敗；名額與結果一定要交還，否則這條連線再也不能登入
	res := loginResult{req: req, reason: req.wrongPassCode()}
	if req.sess.IsClosed() { // 排隊時就斷線的不必再算
		res.skipped = true
	} else {
		guard.Run(w.deps.Log, "登入驗證", func() { res = verifyLogin(w.deps, req) })
	}
	<-w.slots
	w.done <- res
}

// Poll 完成已驗證好的登入，並讓讀好資料的角色進入世界。由 InputSystem 每次輪詢時呼叫。
func (w *LoginWorker) Poll() {
	for {
		select {
		case e := <-w.entries:
			w.arrive(e)
		case res := <-w.done:
			delete(w.pending, res.req.sess.ID)
			finishLogin(w.deps, res)
			if w.limiter != nil {
				win := w.limiter.window(res.req.sess.RemoteIP(), time.Now())
				win.running--
				if !res.skipped && (res.account == nil || res.created) { // 自動建立帳號也算一次，避免大量註冊
					win.failed++
				}
				w.startWaiting(win)
			}
		default:
			return
		}
	}
}

// verifyLogin 讀取帳號並比對密碼，必要時自動建立帳號。
// 可能在背景執行，只能使用 AccountRepo、Log 與啟動後不變的設定。
func verifyLogin(deps *Deps, req loginRequest) loginResult {
	ctx, cancel := context.WithTimeout(context.Background(), loginDBTimeout)
	defer cancel()

	res := loginResult{req: req, reason: req.wrongPassCode()}
	account, err := deps.AccountRepo.Load(ctx, req.account)
	if err != nil {
		deps.Log.Error("載入帳號資料庫錯誤", zap.Error(err))
		return res
	}

	if account == nil {
		if !deps.Config.Character.AutoCreateAccounts {
			res.reason = req.noAccountCode()
			return res
		}
		account, err = deps.AccountRepo.Create(ctx, req.account, req.password, req.sess.IP, req.sess.IP)
		if err != nil {
			deps.Log.Error("建立帳號資料庫錯誤", zap.Error(err))
			return res
		}
		deps.Log.Info(fmt.Sprintf("自動建立帳號  帳號=%s", req.account))
		res.account, res.created = account, true
		return res
	}

	if !deps.AccountRepo.ValidatePassword(account.PasswordHash, req.password) {
		return res
	}
	res.account = account
	if !account.Online { // 還在線上的，角色要等下線存檔後才是最新的
		if chars, err := deps.CharRepo.LoadByAccount(ctx, req.account); err == nil && !slices.ContainsFunc(chars, expired) {
			res.chars = chars
		}
	}
	return res
}

// expired 判斷角色是不是等到期限、該刪除了；刪除會動到血盟名單，要由主迴圈處理。
func expired(c persist.CharacterRow) bool {
	return c.DeletedAt != nil && !c.DeletedAt.After(time.Now())
}

// entry 是一次進入世界的要求，加上在背景讀好的角色資料。
type entry struct {
	sess    *net.Session
	account string
	name    string
	edits   uint64 // 開始讀的時候，角色資料被直接改過幾次

	ch     *persist.CharacterRow
	player *world.PlayerInfo // nil 代表資料讀不到或不能進入
	buffs  []persist.BuffRow
	config []byte // 快捷鍵與視窗位置
}

// enter 在背景讀角色資料；讀好之前，這條連線送來的封包先不處理。
func (w *LoginWorker) enter(e entry) {
	e.sess.Held = true
	e.edits = w.deps.CharRepo.OfflineEdits()
	go func() {
		w.readers <- struct{}{}
		loaded := e // 發生異常時沒有角色資料，會中斷這條連線
		guard.Run(w.deps.Log, "讀取角色資料", func() { loaded = loadEntry(w.deps, e) })
		<-w.readers
		w.entries <- loaded
	}()
}

// arrive 讓讀好資料的角色進入世界。
func (w *LoginWorker) arrive(e entry) {
	switch {
	case e.sess.IsClosed():
		if e.player != nil && w.deps.World.GetByCharID(e.player.CharID) == nil {
			markCharacterOnline(w.deps, e.player, false)
		}
	case e.player != nil && e.edits != w.deps.CharRepo.OfflineEdits(): // 例如剛才被踢出血盟，讀到的可能是舊的
		w.enter(entry{sess: e.sess, account: e.account, name: e.name})
	default:
		e.sess.Held = false
		guard.Run(w.deps.Log, "進入世界", func() { finishEntry(w.deps, e) })
		e.sess.FlushOutput()
	}
}

// loginWindow 是單一 IP 目前時段的登入狀況。
type loginWindow struct {
	start   time.Time
	failed  int            // 這個時段失敗的次數
	warned  bool           // 這個時段記過警告
	running int            // 驗證中的登入
	waiting []loginRequest // 排隊中的登入；只在 running 大於 0 時才會有
}

// loginLimiter 限制同一 IP 每分鐘的登入失敗次數。
type loginLimiter struct {
	max   int
	byIP  map[string]*loginWindow
	sweep time.Time // 下次清除過期紀錄的時間
}

// window 取得這個 IP 目前時段的紀錄，過期時重新計算失敗次數。
func (l *loginLimiter) window(ip string, now time.Time) *loginWindow {
	if !now.Before(l.sweep) {
		for k, v := range l.byIP {
			if v.running == 0 && now.Sub(v.start) >= loginRateWindow {
				delete(l.byIP, k)
			}
		}
		l.sweep = now.Add(loginRateWindow)
	}
	win := l.byIP[ip]
	if win == nil {
		win = &loginWindow{start: now}
		l.byIP[ip] = win
	}
	if now.Sub(win.start) >= loginRateWindow {
		win.start, win.failed, win.warned = now, 0, false
	}
	return win
}
