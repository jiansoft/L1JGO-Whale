package handler

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/l1jgo/server/internal/net"
	"github.com/l1jgo/server/internal/net/packet"
	"github.com/l1jgo/server/internal/persist"
	"go.uber.org/zap"
)

// HandleDeleteChar processes C_DeleteChar (opcode 162).
func HandleDeleteChar(sess *net.Session, r *packet.Reader, deps *Deps) {
	charName := r.ReadS()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	// 只在自己帳號的角色裡找；等待刪除的也要找得到，才能取消
	chars, err := deps.CharRepo.LoadByAccount(ctx, sess.AccountName)
	i := slices.IndexFunc(chars, func(c persist.CharacterRow) bool { return c.Name == charName })
	if err != nil || i < 0 {
		deps.Log.Warn("刪除角色: 帳號裡沒有這個角色",
			zap.String("char", charName),
			zap.String("account", sess.AccountName),
			zap.Error(err),
		)
		return
	}
	ch := &chars[i]

	// Clan leader cannot delete character — must dissolve or transfer first
	if ch.ClanID > 0 {
		clan := deps.World.Clans.GetClan(ch.ClanID)
		if clan != nil && clan.LeaderID == ch.ID {
			sendServerMessage(sess, 518) // "血盟君主才可使用此命令" (reuse; means "you are leader, handle clan first")
			return
		}
	}

	cfg := deps.Config.Character

	// Determine immediate vs 7-day delayed deletion
	if cfg.Delete7Days && ch.Level >= int16(cfg.Delete7DaysMinLevel) {
		// 等待 7 天；已經在等待時再按一次就是取消（l1j-tw C_DeleteChar，兩種情況的回應相同）
		pending := ch.DeletedAt == nil
		if err := deps.CharRepo.ScheduleDeletion(ctx, ch.ID, pending); err != nil {
			deps.Log.Error("角色延後刪除失敗", zap.Error(err))
			return
		}
		sendDeleteCharResult(sess, 0x51) // delayed
		deps.Log.Info(fmt.Sprintf("角色延後刪除 (7天)  角色=%s  等級=%d  等待中=%t", charName, ch.Level, pending))
	} else {
		// Hard delete (immediate)
		gone, err := deps.CharRepo.Delete(ctx, ch.ID)
		if err != nil || len(gone) == 0 {
			deps.Log.Error("角色硬刪除失敗", zap.String("char", charName), zap.Error(err))
			return
		}
		forgetClanMembers(deps, gone)
		sendDeleteCharResult(sess, 0x05) // immediate
		deps.Log.Info(fmt.Sprintf("角色已立即刪除  角色=%s", charName))
	}
}

// forgetClanMembers 把刪掉的角色從血盟名單移除；資料庫的名單已經和角色一起刪了。
func forgetClanMembers(deps *Deps, charIDs []int32) {
	for _, id := range charIDs {
		deps.World.Clans.RemoveMember(deps.World.Clans.GetPlayerClanID(id), id)
	}
}

func sendDeleteCharResult(sess *net.Session, result byte) {
	// S_DeleteCharOK (opcode 6)
	w := packet.NewWriterWithOpcode(packet.S_OPCODE_DELETE_CHAR_OK)
	w.WriteC(result) // 0x05=immediate, 0x51=7-day
	sess.Send(w.Bytes())
}
