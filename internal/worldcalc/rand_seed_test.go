//go:debug randseednop=0

// Go 1.24 起 rand.Seed 預設不作用；parity 測試要在 Lua 與 Go 各跑一次前重設同一個種子，
// 這裡僅對測試執行檔恢復舊行為（正式執行檔不受影響）。

package worldcalc
