package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"
)

// ============================================================
// 吃過虧的人：60 級倒下一次扣 180 萬經驗，在大洞穴要練兩天多才賺得回來，那裡又沒有水可以買，倒下過的人多半會一直倒下。
// 所以倒下過就幾天內不再去，留在大陸練；撐得住的人繼續待著。存成檔案，重新上線才不會又去倒一次。
// ============================================================

const (
	scarFor   = 3 * 24 * time.Hour // 在大洞穴一帶倒下以後，多久不再去
	scarCrowd = 3                  // 一小時內有幾個人倒下，還沒去的人就都先不要去
	everyone  = "*"                // 記大家都不要去時用的名字
)

// deepWilds 是大洞穴一帶的地圖：大洞穴與它的通道、歐姆地監、狄亞得要塞與地監。
var deepWilds = []int16{cavernMap, 401, oumMap, fortressMap, 330}

// scars 記得誰吃過虧，到什麼時候才可以再去。
type scars struct {
	mu    sync.Mutex
	path  string // 空的代表不存檔
	until map[string]time.Time
}

func scarsPath(notes string) string { return filepath.Join(filepath.Dir(notes), "scars.json") }

// open 讀回上次的紀錄，之後有變動就存到 path；檔案還不存在時從頭開始。
func (s *scars) open(path string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	raw, err := os.ReadFile(path)
	if err == nil {
		err = json.Unmarshal(raw, &s.until)
	}
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("讀取誰在大洞穴倒下過 %s: %w", path, err)
	}
	s.path = path
	return nil
}

// add 記下 name 剛吃了虧。
func (s *scars) add(name string, now time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.until == nil {
		s.until = map[string]time.Time{}
	}
	maps.DeleteFunc(s.until, func(_ string, until time.Time) bool { return now.After(until) })
	s.until[name] = now.Add(scarFor)
	fresh := 0
	for who, until := range s.until {
		if who != everyone && until.Sub(now) > scarFor-time.Hour {
			fresh++
		}
	}
	if fresh >= scarCrowd {
		s.until[everyone] = now.Add(scarFor)
	}
	if s.path == "" {
		return
	}
	raw, err := json.Marshal(s.until)
	if err == nil {
		err = swapIn(s.path, raw)
	}
	if err != nil {
		fmt.Println("⚠ 存不了誰在大洞穴倒下過：", err)
	}
}

// has 判斷 name 是不是還記得那次教訓。
func (s *scars) has(name string, now time.Time) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return now.Before(s.until[name])
}

// scarred 在大洞穴一帶倒下時記取教訓，馬上重新挑練功的地方。
func (b *companion) scarred(now time.Time) {
	if b.level < strongFrom || !slices.Contains(deepWilds, b.mapID) {
		return
	}
	b.crew.scars.add(b.charName, now)
	b.nextGauge = time.Time{}
}

// offLimits 是吃過虧以後不再去的基地。大家都說危險時還沒去的人不要去，已經在裡面而且撐得住的不用急著出來：出來的路也很危險。
// 血盟裡沒有王族會呼喚盟友的也不要去：水喝完就出不來了。
func (b *companion) offLimits(now time.Time) []place {
	var bad []place
	inside := slices.Contains(deepWilds, b.mapID)
	if b.crew.scars.has(b.charName, now) || !inside && (b.crew.scars.has(everyone, now) || !b.crew.hails.manned(b.clan, now)) {
		for _, k := range camps {
			if slices.Contains(deepWilds, k.mapID) {
				bad = append(bad, k.place)
			}
		}
	}
	return bad
}
