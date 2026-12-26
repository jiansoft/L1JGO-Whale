package main

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/l1jgo/server/internal/expcalc"
)

// 哪裡練得快，光看資料表估不準：有的怪會放很痛的魔法，有的地方要繞很遠。
// 自己練功時把每一帶實際得到的經驗記下來給全隊參考，倒下扣掉的也算進去。

const (
	fieldSize  = 2 * blockSize    // 把幾格見方當成同一帶
	fieldTrust = 2 * time.Minute  // 在一帶練了這麼久，實測與估計各信一半
	fieldFade  = 30 * time.Minute // 舊的紀錄每過這麼久剩三分之一左右，等級高了效率會變
	fieldWarm  = 5 * time.Minute  // 全隊合計練了這麼久，才用來校正沒去過的地方
	fieldGap   = 5 * time.Second  // 兩次記錄隔太久的不算，可能剛斷線
	windfall   = 4                // 一次得到升級所需的幾分之一以上，是別人送的，不是打來的
	leastTrust = 0.1              // 估計再怎麼不準，最多打一折
)

// harvest 是在某一帶練功的紀錄。
type harvest struct {
	exp, secs float64
	promised  float64 // 照估計該得到多少
}

func fieldOf(p place) place {
	return place{p.mapID, point{p.at.x / fieldSize * fieldSize, p.at.y / fieldSize * fieldSize}}
}

// noteHarvest 記下從上次到現在，在這一帶花的時間與得到的經驗。去買東西或趕路的時間不算，倒下扣的經驗要算。
func (b *companion) noteHarvest(now time.Time) {
	gained, spent := float64(b.exp-b.harvestExp), now.Sub(b.harvestAt)
	b.harvestExp, b.harvestAt = b.exp, now
	if !b.growing() || b.level < leaveLevel || spent > fieldGap || b.at == (point{}) || b.guided { // 有人帶時練得快，自己來就不是了
		return
	}
	need := expcalc.ForLevel(int(b.level)+1) - expcalc.ForLevel(int(b.level))
	if gained > float64(need)/windfall {
		return
	}
	hunting := b.target != 0 || !b.trip.far && (b.trip.why == "" || b.trip.why == whyHunt)
	if !hunting && gained == 0 {
		return
	}
	secs, promised := spent.Seconds(), b.promise*spent.Seconds()
	if gained < 0 { // 在這裡倒下了：下次還是可能倒下，當成已經練了好一陣子，不要再被估計騙過去
		secs += 2 * fieldTrust.Seconds()
	}
	b.crew.reap(b.mentor, fieldOf(place{b.mapID, b.at}), harvest{gained, secs, promised})
}

// fields 是練功紀錄；帶隊的人練得快很多，另外記一份。呼叫端要持有 mu。
func (c *crew) fields(mentor bool) map[place]harvest {
	fields := &c.harvests
	if mentor {
		fields = &c.feats
	}
	if *fields == nil {
		*fields = map[place]harvest{}
	}
	return *fields
}

// reap 把 h 加進 at 的紀錄，舊的慢慢淡掉。
func (c *crew) reap(mentor bool, at place, h harvest) {
	c.mu.Lock()
	defer c.mu.Unlock()
	fields := c.fields(mentor)
	old, keep := fields[at], math.Exp(-h.secs/fieldFade.Seconds())
	fields[at] = harvest{old.exp*keep + h.exp, old.secs*keep + h.secs, old.promised*keep + h.promised}
}

// ranking 列出目前實測練得最快的 n 個地方，練不到一分鐘的不算。
func (c *crew) ranking(n int) []string {
	c.mu.Lock()
	fields := maps.Clone(c.harvests)
	c.mu.Unlock()
	maps.DeleteFunc(fields, func(_ place, h harvest) bool { return h.secs < 60 })
	perMinute := func(at place) float64 { return fields[at].exp / fields[at].secs * 60 }
	best := slices.SortedFunc(maps.Keys(fields), func(a, b place) int { return cmp.Compare(perMinute(b), perMinute(a)) })
	var lines []string
	for i, at := range best[:min(n, len(best))] {
		middle := place{at.mapID, point{at.at.x + fieldSize/2, at.at.y + fieldSize/2}}
		lines = append(lines, fmt.Sprintf("◎ %d. %s(%d,%d,%d) 每分 %.0f 練了 %.0f 分鐘",
			i+1, c.book.placeName(middle), middle.at.x, middle.at.y, at.mapID, perMinute(at), fields[at].secs/60))
	}
	return lines
}

// proven 回傳用實測修正估計的函式：練過的地方看實際的效率，沒去過的照全隊平常的落差打折。
func (c *crew) proven(mentor bool) func(at place, estimate float64) float64 {
	if bd := c.glimpse(); bd != nil && mentor {
		return bd.mentorOnly()
	} else if bd != nil {
		return bd.common()
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return trusting(maps.Clone(c.fields(mentor)))
}

// trusting 是只看 known 這些紀錄的 proven；known 之後不能再改。
func trusting(known map[place]harvest) func(at place, estimate float64) float64 {
	sum := harvest{}
	for _, h := range known {
		sum.exp, sum.secs, sum.promised = sum.exp+h.exp, sum.secs+h.secs, sum.promised+h.promised
	}
	discount := 1.0
	if sum.promised > 0 && sum.secs > fieldWarm.Seconds() {
		discount = min(max(sum.exp/sum.promised, leastTrust), 1)
	}
	return func(at place, estimate float64) float64 {
		estimate *= discount
		h := known[fieldOf(at)]
		if h.secs <= 0 {
			return estimate
		}
		trust := h.secs / (h.secs + fieldTrust.Seconds())
		return estimate*(1-trust) + max(h.exp/h.secs, 0)*trust
	}
}

// ---------- 存檔 ----------

const (
	noteEvery = time.Minute
	noteTrust = 10 * time.Minute // 讀回來的舊紀錄最多當成練了這麼久，才跟得上等級與裝備的變化
)

// fieldNote 是存在檔案裡的一筆練功紀錄。
type fieldNote struct {
	Map      int16   `json:"map"`
	X        int32   `json:"x"`
	Y        int32   `json:"y"`
	Exp      float64 `json:"exp"`
	Seconds  float64 `json:"seconds"`
	Promised float64 `json:"promised"`
}

// featsPath 是帶隊的人的練功紀錄存在哪裡，例如 notes.json 旁邊的 notes-mentors.json。
func featsPath(path string) string {
	ext := filepath.Ext(path)
	return strings.TrimSuffix(path, ext) + "-mentors" + ext
}

// recallAll 讀回所有的練功紀錄；沒有人帶隊時不讀他們的。
func (c *crew) recallAll(path string) error {
	if err := c.recall(path, false); err != nil || c.cfg.mentors == 0 {
		return err
	}
	return c.recall(featsPath(path), true)
}

// recall 讀回上次的練功紀錄；檔案還不存在時當作沒有紀錄。
func (c *crew) recall(path string, mentor bool) error {
	raw, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("讀取練功紀錄: %w", err)
	}
	var notes []fieldNote
	if err := json.Unmarshal(raw, &notes); err != nil {
		return fmt.Errorf("練功紀錄 %s 的格式不對: %w", path, err)
	}
	for _, n := range notes {
		if n.Seconds <= 0 {
			continue
		}
		part := min(1, noteTrust.Seconds()/n.Seconds)
		c.reap(mentor, place{n.Map, point{n.X, n.Y}}, harvest{n.Exp * part, n.Seconds * part, n.Promised * part})
	}
	return nil
}

// remember 把練功紀錄寫進檔案；先寫到旁邊再換上去，中途關掉也不會壞掉。
func (c *crew) remember(path string, mentor bool) error {
	c.mu.Lock()
	fields := c.fields(mentor)
	notes := make([]fieldNote, 0, len(fields))
	for at, h := range fields {
		notes = append(notes, fieldNote{at.mapID, at.at.x, at.at.y, h.exp, h.secs, h.promised})
	}
	c.mu.Unlock()
	slices.SortFunc(notes, func(a, b fieldNote) int {
		return cmp.Or(cmp.Compare(a.Map, b.Map), cmp.Compare(a.X, b.X), cmp.Compare(a.Y, b.Y))
	})
	raw, err := json.MarshalIndent(notes, "", " ")
	if err != nil {
		return err
	}
	if err := os.WriteFile(path+".tmp", raw, 0o644); err != nil {
		return err
	}
	return os.Rename(path+".tmp", path)
}

// jot 定時存檔，回傳的函式會停止並存最後一次。
func (c *crew) jot(path string) (stop func()) {
	save := func() {
		err := c.remember(path, false)
		if c.cfg.mentors > 0 {
			err = errors.Join(err, c.remember(featsPath(path), true))
		}
		if err != nil {
			fmt.Println("⚠ 存不了練功紀錄：", err)
		}
	}
	done, finished := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(finished)
		tick := time.NewTicker(noteEvery)
		defer tick.Stop()
		for {
			select {
			case <-done:
				save()
				return
			case <-tick.C:
				save()
			}
		}
	}()
	return func() { close(done); <-finished }
}
