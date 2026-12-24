package handler

import (
	"context"
	"errors"
	"net/netip"
	"strconv"
	"strings"
	"time"

	"github.com/l1jgo/server/internal/ipban"
	"github.com/l1jgo/server/internal/net"
	"github.com/l1jgo/server/internal/persist"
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
	row, err := banTarget(ctx, args[0], deps)
	if err == nil {
		err = deps.AccountRepo.SetBanned(ctx, row.Name, ban)
	}
	if banFailed(sess, err, deps) {
		return
	}
	account := row.Name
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

// maxListedIPBans 是 .banip 一次列出的筆數，再多聊天視窗會放不下。
const maxListedIPBans = 20

// gmBanIP 封鎖 IP；沒有參數時列出名單。目標可以是 IP，也可以是角色名稱或帳號（用最後登入的 IP，不必在線上）。
// 只寫資料庫，由 system.BanWatchSystem 在幾秒內套用。
func gmBanIP(sess *net.Session, player *world.PlayerInfo, args []string, deps *Deps) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if len(args) == 0 {
		gmListIPBans(ctx, sess, deps)
		return
	}
	ip, err := banIPTarget(ctx, args[0], deps)
	if err == nil {
		err = deps.IPBans.Add(ctx, ip, strings.Join(args[1:], " "), player.Name)
	}
	if banFailed(sess, err, deps) {
		return
	}
	deps.Log.Info("GM 封鎖 IP", zap.String("gm", player.Name), zap.String("target", args[0]), zap.Stringer("ip", ip))
	gmMsgf(sess, "已封鎖 IP %s，幾秒內生效", ipban.Text(ip))
}

func gmUnbanIP(sess *net.Session, player *world.PlayerInfo, args []string, deps *Deps) {
	if len(args) != 1 {
		gmMsg(sess, "\\f3用法: .unbanip <IP>")
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	ip, err := ipban.Parse(args[0])
	if err != nil {
		gmMsg(sess, "\\f3"+err.Error())
		return
	}
	removed, err := deps.IPBans.Remove(ctx, ip)
	if err == nil && !removed {
		err = gmRefused("這個 IP 沒有被封鎖，輸入 .banip 可以看名單")
	}
	if banFailed(sess, err, deps) {
		return
	}
	deps.Log.Info("GM 解除封鎖 IP", zap.String("gm", player.Name), zap.Stringer("ip", ip))
	gmMsgf(sess, "已解除封鎖 IP %s，幾秒內生效", ipban.Text(ip))
}

func gmListIPBans(ctx context.Context, sess *net.Session, deps *Deps) {
	bans, err := deps.IPBans.List(ctx)
	if banFailed(sess, err, deps) {
		return
	}
	gmMsgf(sess, "封鎖的 IP 共 %d 筆。用法: .banip <IP|角色名|帳號> [原因]  /  .unbanip <IP>", len(bans))
	for _, b := range bans[:min(len(bans), maxListedIPBans)] {
		gmMsgf(sess, "%s  %s  %s  %s", ipban.Text(b.IP), b.CreatedAt.Format("01/02 15:04"), b.BannedBy, b.Reason)
	}
	if len(bans) > maxListedIPBans {
		gmMsgf(sess, "只列出最新的 %d 筆", maxListedIPBans)
	}
}

// banIPTarget 找出要封鎖的 IP。線上的 GM 也在範圍內時拒絕，避免把自己鎖在外面
// （例如伺服器在 Docker 裡，所有人的來源 IP 都相同）。
func banIPTarget(ctx context.Context, target string, deps *Deps) (netip.Prefix, error) {
	ip, err := ipban.Parse(target)
	if errors.Is(err, ipban.ErrTooBroad) {
		return ip, gmRefused(err.Error())
	}
	if err != nil {
		row, err := banTarget(ctx, target, deps)
		if err != nil {
			return ip, err
		}
		var ok bool
		if ip, ok = ipban.FromAddr(row.IP); !ok {
			return ip, gmRefused("這個帳號沒有登入紀錄，找不到 IP")
		}
	}
	var gm string
	deps.World.AllPlayers(func(p *world.PlayerInfo) {
		if p.AccessLevel >= gmAccessLevel && (ipban.List{ip}).Contains(p.Session.IP) {
			gm = p.Name
		}
	})
	if gm != "" {
		return ip, gmRefused("線上的 GM " + gm + " 也使用這個 IP，不能封鎖")
	}
	return ip, nil
}

// banFailed 把沒有成功封鎖或解除的原因告訴 GM；沒有錯誤時回傳 false。
func banFailed(sess *net.Session, err error, deps *Deps) bool {
	return gmFailed(sess, err, "更新封鎖名單失敗", deps)
}

// gmFailed 把指令沒有成功的原因告訴 GM；沒有錯誤時回傳 false。logMsg 是資料庫錯誤時的日誌訊息。
func gmFailed(sess *net.Session, err error, logMsg string, deps *Deps) bool {
	if err == nil {
		return false
	}
	if reason, ok := errors.AsType[gmRefused](err); ok {
		gmMsg(sess, "\\f3"+string(reason))
		return true
	}
	deps.Log.Error(logMsg, zap.Error(err))
	gmMsg(sess, "\\f3資料庫錯誤，沒有變更")
	return true
}

// gmRefused 是指令不能執行的原因，直接顯示給 GM。
type gmRefused string

func (r gmRefused) Error() string { return string(r) }

// banTarget 找出要封鎖的帳號。GM 的帳號會被拒絕。
func banTarget(ctx context.Context, name string, deps *Deps) (*persist.AccountRow, error) {
	row, gm, err := findAccount(ctx, name, deps)
	if err != nil {
		return nil, err
	}
	if gm || row.AccessLevel >= gmAccessLevel {
		return nil, gmRefused("不能對 GM 使用")
	}
	return row, nil
}

// findAccount 找出帳號：先當角色名稱找，找不到再當帳號；gm 表示指定的角色是 GM。
func findAccount(ctx context.Context, name string, deps *Deps) (row *persist.AccountRow, gm bool, err error) {
	account := strings.ToLower(name)
	char, err := deps.CharRepo.LoadByName(ctx, name)
	if err != nil {
		return nil, false, err
	}
	if char != nil {
		account, gm = char.AccountName, char.AccessLevel >= gmAccessLevel
	}
	row, err = deps.AccountRepo.Load(ctx, account)
	if err == nil && row == nil {
		err = gmRefused("找不到角色或帳號: " + name)
	}
	return row, gm, err
}
