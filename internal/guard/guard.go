// Package guard 讓背景工作的 panic 只影響那一項工作。
//
// Go 程式只要有一個 goroutine panic 而沒有攔下，整個伺服器就會立刻結束，來不及替玩家存檔。
// 遊戲主迴圈不使用這裡：它持有所有玩家狀態，出錯後要存檔並停止，見 cmd/l1jgo 的 gameLoop。
package guard

import (
	"runtime/debug"

	"go.uber.org/zap"
)

// Run 執行 fn，發生 panic 時記錄下來並正常返回，回報 fn 是否順利執行完。
func Run(log *zap.Logger, task string, fn func()) (ok bool) {
	defer func() {
		if value := recover(); value != nil {
			log.Error("背景工作發生異常", zap.String("task", task), zap.Any("panic", value), zap.ByteString("stack", debug.Stack()))
		}
	}()
	fn()
	return true
}
