package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"time"
)

// ============================================================
// 分紅的帳存成檔案：關掉再上線時，身上帶著的稅金還是要存回血盟倉庫，沒送完的血盟接著送。
// ============================================================

// roundMost 是一輪最多送多久；還沒送完就又收到稅金時，過了這麼久才重新分。
const roundMost = 2 * time.Hour

// ledger 是要存檔的帳。
type ledger struct {
	Clan   string               `json:"clan"`   // 出錢的血盟
	Clans  int                  `json:"clans"`  // 這一輪要分給幾個血盟
	Share  int32                `json:"share"`  // 這一輪每個血盟分多少
	Left   int32                `json:"left"`   // 還沒有人領走的
	Begun  time.Time            `json:"begun"`  // 這一輪什麼時候開始
	Levels map[string]int32     `json:"levels"` // 這一輪要分的血盟，以及盟員的平均等級；等級低的先送
	Paid   map[string]time.Time `json:"paid"`   // 這一輪已經送過的血盟
	Pots   map[string]int32     `json:"pots"`   // 血盟 → 倉庫裡有多少金幣，上次有人打開時看到的
	Purses map[string]int32     `json:"purses"` // 機器人 → 身上帶著多少要存進倉庫或送出去的錢
	Given  int64                `json:"given"`  // 一共送出去多少
	Doled  int64                `json:"doled"`  // 盟員從血盟倉庫領走多少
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
		return fmt.Errorf("讀取分紅的帳 %s: %w", path, err)
	}
	f.path = path
	return nil
}

// keep 存檔；呼叫的人已經鎖住帳本。還沒領錢的那幾趟，下次上線時要重新找人送。
func (f *fund) keep() {
	if f.path == "" {
		return
	}
	l := f.ledger
	for _, j := range f.jobs {
		if j.gold == 0 {
			l.Left += l.Share
		}
	}
	raw, err := json.Marshal(l)
	if err == nil {
		err = swapIn(f.path, raw)
	}
	if err != nil {
		fmt.Println("⚠ 存不了分紅的帳：", err)
	}
}

// swapIn 先寫到旁邊再換上去，中途關掉也不會壞掉。
func swapIn(path string, raw []byte) error {
	if err := os.WriteFile(path+".tmp", raw, 0o644); err != nil {
		return err
	}
	return os.Rename(path+".tmp", path)
}

// carry 記下 name 身上帶著多少要分的錢。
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

// purse 是 name 上次下線時身上帶著多少要分的錢。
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
		f.drop(b.charName) // 斷線前接的那一趟不算
		b.levy += f.purse(b.charName)
		b.carried = -1
	}
	if gold := b.levy + b.parcel.gold; gold != b.carried {
		b.carried = gold
		f.carry(b.charName, gold)
	}
}
