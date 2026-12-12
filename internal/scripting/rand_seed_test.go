//go:debug randseednop=0

// Go 1.24 起 rand.Seed 預設不作用；本套件的測試靠固定 seed 重現機率結果，
// 這裡僅對測試執行檔恢復舊行為（正式執行檔不受影響）。
// 若未來 Go 移除 randseednop，需改為由被測程式注入亂數來源。

package scripting
