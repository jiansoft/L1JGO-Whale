package handler

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/l1jgo/server/internal/net"
	"github.com/l1jgo/server/internal/world"
	"go.uber.org/zap"
)

// maxShutdownMinutes 是關機倒數的上限（一天）。
const maxShutdownMinutes = 24 * 60

// Announce 對所有在世界中的玩家發公告：聊天視窗留一則，畫面中央也顯示一次。
func Announce(ws *world.State, msg string) {
	ws.AllPlayers(func(p *world.PlayerInfo) {
		gmMsg(p.Session, msg)
		SendGreenMessage(p.Session, msg)
	})
}

// gmAnnounce 全服公告；text 是指令名稱之後的原文，保留其中的空白。
func gmAnnounce(sess *net.Session, player *world.PlayerInfo, text string, deps *Deps) {
	if text == "" {
		gmMsg(sess, "\\f3用法: .announce <內容>")
		return
	}
	Announce(deps.World, "[公告] "+text)
	deps.Log.Info("GM 公告", zap.String("gm", player.Name), zap.String("text", text))
}

// gmShutdown 開始或取消關機倒數。
func gmShutdown(sess *net.Session, player *world.PlayerInfo, args []string, deps *Deps) {
	if deps.Shutdown == nil {
		gmMsg(sess, "\\f3關機功能沒有啟用")
		return
	}
	if len(args) == 1 && strings.EqualFold(args[0], "cancel") {
		if !deps.Shutdown.Cancel() {
			gmMsg(sess, "\\f3目前沒有關機倒數")
			return
		}
		deps.Log.Info("GM 取消關機", zap.String("gm", player.Name))
		return
	}
	minutes := -1
	if len(args) == 1 {
		if n, err := strconv.Atoi(args[0]); err == nil {
			minutes = n
		}
	}
	if minutes < 0 || minutes > maxShutdownMinutes {
		gmMsgf(sess, "\\f3用法: .shutdown <分鐘 0~%d>  或  .shutdown cancel", maxShutdownMinutes)
		return
	}
	deps.Log.Info("GM 開始關機倒數", zap.String("gm", player.Name), zap.Int("minutes", minutes))
	deps.Shutdown.Schedule(time.Duration(minutes) * time.Minute)
}

// gmKick 讓線上玩家斷線（照一般斷線流程存檔）。
func gmKick(sess *net.Session, player *world.PlayerInfo, args []string, deps *Deps) {
	if len(args) != 1 {
		gmMsg(sess, "\\f3用法: .kick <玩家名>")
		return
	}
	target := deps.World.GetByName(args[0])
	switch {
	case target == nil:
		gmMsgf(sess, "\\f3找不到玩家: %s", args[0])
		return
	case target.AccessLevel >= gmAccessLevel:
		gmMsg(sess, "\\f3不能對 GM 使用")
		return
	}
	deps.Log.Info("GM 踢人", zap.String("gm", player.Name), zap.String("player", target.Name), zap.String("account", target.Session.AccountName))
	SendServerMessage(target.Session, msgDisconnected)
	target.Session.CloseAfterFlush()
	gmMsgf(sess, "已讓 %s 斷線", target.Name)
}

// gmBan 封鎖或解除封鎖帳號；name 可以是角色名稱（不必在線上）或帳號。
func gmBan(sess *net.Session, player *world.PlayerInfo, args []string, ban bool, deps *Deps) {
	if len(args) != 1 {
		gmMsg(sess, "\\f3用法: .ban <角色名或帳號>  /  .unban <角色名或帳號>")
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	account, err := banTarget(ctx, args[0], deps)
	if err == nil {
		err = deps.AccountRepo.SetBanned(ctx, account, ban)
	}
	if reason, ok := errors.AsType[banRefused](err); ok {
		gmMsg(sess, "\\f3"+string(reason))
		return
	}
	if err != nil {
		deps.Log.Error("更新帳號封鎖狀態失敗", zap.Error(err))
		gmMsg(sess, "\\f3資料庫錯誤，沒有變更")
		return
	}
	deps.Log.Info("GM 更新封鎖", zap.String("gm", player.Name), zap.String("target", args[0]), zap.String("account", account), zap.Bool("banned", ban))
	if !ban {
		gmMsgf(sess, "已解除封鎖帳號 %s", account)
		return
	}
	if deps.Sessions != nil {
		deps.Sessions.KickAccount(account)
	}
	gmMsgf(sess, "已封鎖帳號 %s", account)
}

// banRefused 是不能封鎖的原因，直接顯示給 GM。
type banRefused string

func (r banRefused) Error() string { return string(r) }

// banTarget 找出要封鎖的帳號：先當角色名稱找，找不到再當帳號。GM 的帳號會被拒絕。
func banTarget(ctx context.Context, name string, deps *Deps) (string, error) {
	account, gm := strings.ToLower(name), false
	char, err := deps.CharRepo.LoadByName(ctx, name)
	if err != nil {
		return "", err
	}
	if char != nil {
		account, gm = char.AccountName, char.AccessLevel >= gmAccessLevel
	}
	row, err := deps.AccountRepo.Load(ctx, account)
	switch {
	case err != nil:
		return "", err
	case row == nil:
		return "", banRefused("找不到角色或帳號: " + name)
	case gm || row.AccessLevel >= gmAccessLevel:
		return "", banRefused("不能對 GM 使用")
	}
	return account, nil
}
