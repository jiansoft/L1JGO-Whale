package handler

import (
	"context"
	"strconv"
	"time"

	"github.com/l1jgo/server/internal/net"
	"github.com/l1jgo/server/internal/persist"
	"github.com/l1jgo/server/internal/world"
	"go.uber.org/zap"
)

// personalWarehouse 是個人倉庫的種類編號。
const personalWarehouse int16 = 3

// gmPresent 把道具放進指定帳號或所有帳號的個人倉庫，不必在線上（Java: L1Present）。
func gmPresent(sess *net.Session, player *world.PlayerInfo, args []string, deps *Deps) {
	if len(args) < 2 {
		gmMsg(sess, "\\f3用法: .present <角色名|帳號|*> <道具> [+強化] [數量]（* 等於所有帳號）")
		return
	}
	gift, ok := gmItemArg(sess, args[1:], deps)
	if !ok {
		return
	}
	target := args[0]
	gmSendPresent(sess, player, gift, target, func(ctx context.Context) ([]string, error) {
		if target == "*" {
			return deps.AccountRepo.Names(ctx)
		}
		row, _, err := findAccount(ctx, target, deps)
		if err != nil {
			return nil, err
		}
		return []string{row.Name}, nil
	}, deps)
}

// gmLevelPresent 把道具放進有指定等級角色的帳號的個人倉庫（Java: L1LevelPresent）。
func gmLevelPresent(sess *net.Session, player *world.PlayerInfo, args []string, deps *Deps) {
	const usage = "\\f3用法: .lvpresent <最低等級> <最高等級> <道具> [+強化] [數量]"
	if len(args) < 3 {
		gmMsg(sess, usage)
		return
	}
	low, err := strconv.ParseInt(args[0], 10, 16)
	high, err2 := strconv.ParseInt(args[1], 10, 16)
	if err != nil || err2 != nil || low > high {
		gmMsg(sess, usage)
		return
	}
	gift, ok := gmItemArg(sess, args[2:], deps)
	if !ok {
		return
	}
	gmSendPresent(sess, player, gift, "Lv"+args[0]+"～"+args[1], func(ctx context.Context) ([]string, error) {
		return deps.AccountRepo.NamesByCharLevel(ctx, int16(low), int16(high))
	}, deps)
}

// gmSendPresent 把道具寄給 find 找到的帳號，全部成功或全部不寫入。
func gmSendPresent(sess *net.Session, player *world.PlayerInfo, gift gmItemSpec, target string,
	find func(context.Context) ([]string, error), deps *Deps) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	accounts, err := find(ctx)
	if err == nil && len(accounts) == 0 {
		err = gmRefused("沒有符合條件的帳號")
	}
	if err == nil {
		err = deps.WarehouseRepo.Present(ctx, accounts, persist.WarehouseItem{
			WhType:      personalWarehouse,
			ItemID:      gift.info.ItemID,
			Count:       gift.count,
			EnchantLvl:  int16(gift.enchant),
			Bless:       int16(gift.info.Bless),
			Identified:  true,
			ChargeCount: int16(gift.info.MaxChargeCount),
		}, gift.stackable())
	}
	if gmFailed(sess, err, "GM 寄送道具失敗", deps) {
		return
	}
	deps.Log.Info("GM 寄送道具", zap.String("gm", player.Name), zap.String("target", target), zap.Int("accounts", len(accounts)),
		zap.Int32("itemID", gift.info.ItemID), zap.String("item", gift.info.Name), zap.Int8("enchant", gift.enchant), zap.Int32("count", gift.count))
	gmMsgf(sess, "已把 %s x%d 放進 %d 個帳號的個人倉庫", gift.name(), gift.count, len(accounts))
}
