package handler

import (
	"context"
	"fmt"
	"strings"

	"github.com/l1jgo/server/internal/net"
	"github.com/l1jgo/server/internal/net/packet"
	"go.uber.org/zap"
)

const (
	loginActionLogin  = 0x06
	loginActionChange = 0x0b
	loginActionLogout = 0x1c
)

const (
	loginOK            byte = 0x00
	loginAlreadyExists byte = 0x07
	loginWrongPass     byte = 0x08 // REASON_ACCESS_FAILED — 一般登入失敗
	loginAccountInUse  byte = 0x16
	loginAutoNoAccount byte = 155 // EVENT_ERROR_USER — BeanFun 自動登入帳號不存在
	loginAutoWrongPass byte = 149 // EVENT_ERROR_PASS — BeanFun 自動登入密碼錯誤
)

// HandleAuthBeanFun processes C_BeanFunLogin (opcode 210).
// Format: [opcode][action byte][account\0][password\0]
func HandleAuthBeanFun(sess *net.Session, r *packet.Reader, deps *Deps) {
	action := r.ReadC()

	switch action {
	case loginActionLogin:
		handleLogin(sess, r, deps, true)
	case loginActionChange:
		if sess.AccountName != "" {
			sendCharacterList(sess, deps)
		}
	case loginActionLogout:
		sess.Close()
	}
}

// HandleAuthDirect processes C_LoginPacket (opcode 119).
// Format: [opcode][account\0][password\0] — no action byte.
func HandleAuthDirect(sess *net.Session, r *packet.Reader, deps *Deps) {
	handleLogin(sess, r, deps, false)
}

func handleLogin(sess *net.Session, r *packet.Reader, deps *Deps, auto bool) {
	account := strings.ToLower(r.ReadS())
	req := loginRequest{sess: sess, account: account, password: r.ReadS(), auto: auto}
	if deps.Logins == nil { // 沒有背景驗證器時直接在這裡完成
		finishLogin(deps, verifyLogin(deps, req))
		return
	}
	deps.Logins.submit(req)
}

// finishLogin 依驗證結果完成登入：檢查封鎖與重複登入、標記上線並送出角色清單。
func finishLogin(deps *Deps, res loginResult) {
	sess := res.req.sess
	if sess.IsClosed() {
		return // 驗證期間已斷線，不可標記上線，否則帳號會卡在「使用中」
	}
	if res.account == nil {
		sendLoginResult(sess, res.reason)
		return
	}
	accountName := res.req.account

	// Check banned
	if res.account.Banned {
		deps.Log.Info(fmt.Sprintf("被封鎖帳號嘗試登入  帳號=%s", accountName))
		sendLoginResult(sess, loginWrongPass)
		return
	}

	// Success — mark online（同一帳號同時登入時只有一條連線會成功）
	ctx, cancel := context.WithTimeout(context.Background(), loginDBTimeout)
	defer cancel()
	marked, err := deps.AccountRepo.MarkOnline(ctx, accountName, sess.IP)
	if err != nil { // 寫入失敗時仍讓玩家登入，改以讀帳號時的狀態判斷是否重複登入
		deps.Log.Error("設定上線狀態資料庫錯誤", zap.Error(err))
		marked = !res.account.Online
	}
	if !marked && deps.Sessions != nil {
		if deps.Sessions.AccountConnected(accountName) {
			// 舊連線還在（斷網、電腦睡眠）：讓它下線，再登入一次就能進去（l1j-tw LoginController.login）
			deps.Sessions.KickAccount(accountName)
			deps.Log.Info(fmt.Sprintf("帳號已在線上，讓舊連線下線  帳號=%s  ip=%s", accountName, sess.IP))
		} else {
			// 沒有任何連線在用，是上次離線沒寫進資料庫；不清掉的話要重開伺服器才能登入
			marked = clearStaleOnline(ctx, deps, accountName, sess.IP)
		}
	}
	if !marked {
		sendLoginResult(sess, loginAlreadyExists)
		return
	}

	sess.AccountName = accountName
	sendLoginResult(sess, loginOK)

	// Transition to Authenticated
	sess.SetState(packet.StateAuthenticated)

	// Send character list
	if res.chars != nil {
		showCharacters(sess, deps, res.account, res.chars)
	} else {
		sendCharacterList(sess, deps)
	}

	deps.Log.Info(fmt.Sprintf("登入成功  帳號=%s  ip=%s", accountName, sess.IP))
}

// clearStaleOnline 清掉殘留的上線標記後重新標記；帳號剛好被封鎖時仍會回傳 false。
func clearStaleOnline(ctx context.Context, deps *Deps, account, ip string) bool {
	err := deps.AccountRepo.SetOnline(ctx, account, false)
	marked := false
	if err == nil {
		marked, err = deps.AccountRepo.MarkOnline(ctx, account, ip)
	}
	if err != nil {
		deps.Log.Error("清除殘留的上線狀態資料庫錯誤", zap.String("account", account), zap.Error(err))
	}
	return marked
}

// sendLoginResult 發送 S_LoginResult。
// Java 格式: [C opcode][H reason][D 0][D 0][D 0]
func sendLoginResult(sess *net.Session, reason byte) {
	w := packet.NewWriterWithOpcode(packet.S_OPCODE_LOGIN_CHECK)
	w.WriteH(uint16(reason)) // Java: writeH(reason) — 2 bytes
	w.WriteD(0)              // padding
	w.WriteD(0)
	w.WriteD(0)
	sess.Send(w.Bytes())
}
