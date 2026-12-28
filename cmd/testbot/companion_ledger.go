package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
)

// ============================================================
// 血盟倉庫的帳存成檔案：關掉再上線時，身上帶著的稅金還是要存回血盟倉庫。
// ============================================================

// ledger 是要存檔的帳。
type ledger struct {
	Pots   map[string]int32 `json:"pots"`   // 血盟 → 倉庫裡有多少金幣，上次有人打開時看到的
	Purses map[string]int32 `json:"purses"` // 機器人 → 身上帶著多少要存進倉庫的錢
	Doled  int64            `json:"doled"`  // 盟員從血盟倉庫領走多少
	Stored int64            `json:"stored"` // 盟員放進血盟倉庫多少個材料
	Traded int64            `json:"traded"` // 拿材料找工匠換了幾份東西

	Given   int64 `json:"given"`   // 有錢的盟員存進血盟倉庫多少
	Left    int64 `json:"left"`    // 留了幾件裝備與技能書給盟友
	Claimed int64 `json:"claimed"` // 盟友領走幾件
}

// ledgerPath 是帳存在哪裡，放在練功紀錄旁邊；每一批機器人有自己的一份。
func ledgerPath(notes, prefix string) string {
	return filepath.Join(filepath.Dir(notes), "dividend-"+prefix+".json")
}

// open 讀回上次的帳，之後有變動就存到 path；檔案還不存在時從頭開始。
func (f *fund) open(path string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	raw, err := os.ReadFile(path)
	if err == nil {
		err = json.Unmarshal(raw, &f.ledger)
	}
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("讀取血盟倉庫的帳 %s: %w", path, err)
	}
	f.path = path
	return nil
}

// keep 存檔；呼叫的人已經鎖住帳本。
func (f *fund) keep() {
	if f.path == "" {
		return
	}
	raw, err := json.Marshal(f.ledger)
	if err == nil {
		err = swapIn(f.path, raw)
	}
	if err != nil {
		fmt.Println("⚠ 存不了血盟倉庫的帳：", err)
	}
}

// swapIn 先寫到旁邊再換上去，中途關掉也不會壞掉。
func swapIn(path string, raw []byte) error {
	if err := os.WriteFile(path+".tmp", raw, 0o644); err != nil {
		return err
	}
	return os.Rename(path+".tmp", path)
}

// carry 記下 name 身上帶著多少要存的錢。
func (f *fund) carry(name string, gold int32) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.Purses[name] == gold {
		return
	}
	if f.Purses == nil {
		f.Purses = map[string]int32{}
	}
	f.Purses[name] = gold
	maps.DeleteFunc(f.Purses, func(_ string, gold int32) bool { return gold == 0 })
	f.keep()
}

// purse 是 name 上次下線時身上帶著多少要存的錢。
func (f *fund) purse(name string) int32 {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.Purses[name]
}

// tally 記帳：剛上線時想起身上的錢有多少是血盟的，之後有變動就記下來。
func (b *companion) tally() {
	f := &b.crew.fund
	if !b.recalled {
		if b.count(adenaID) == 0 { // 背包還沒收到
			return
		}
		b.recalled = true
		b.levy += f.purse(b.charName)
		b.carried = -1
	}
	if gold := b.levy; gold != b.carried {
		b.carried = gold
		f.carry(b.charName, gold)
	}
}
