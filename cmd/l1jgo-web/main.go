// l1jgo-web 是 L1JGO-Whale 唯讀狀態網頁的啟動入口，與遊戲伺服器分開執行。
package main

import (
	"errors"
	"flag"
	"log/slog"
	"os"

	"github.com/l1jgo/server/internal/webui"
)

func main() {
	if err := webui.Run(os.Args[1:]); err != nil && !errors.Is(err, flag.ErrHelp) {
		slog.Error("啟動失敗", "err", err)
		os.Exit(1)
	}
}
