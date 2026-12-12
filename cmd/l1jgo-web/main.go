// l1jgo-web 是 L1JGO-Whale 唯讀狀態網頁的啟動入口，與遊戲伺服器分開執行。
package main

import (
	"context"
	"errors"
	"flag"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"github.com/l1jgo/server/internal/webui"
)

func main() {
	logger := slog.New(slog.NewTextHandler(os.Stderr, nil))
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	err := webui.Run(ctx, logger, os.Args[1:])
	stop()
	if err != nil && !errors.Is(err, flag.ErrHelp) {
		logger.Error("啟動失敗", "err", err)
		os.Exit(1)
	}
}
