package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestSharesWhereTrainingIsGood(t *testing.T) {
	b := fighter(t, 13, 200)
	b.crew.cfg.goal = 20
	b.exp, b.promise = 30000, 5
	now := time.Now()
	good, bad := place{4, point{33000, 33400}}, place{4, point{33600, 33200}}
	stay := func(at place, seconds int, each int64) {
		b.mapID, b.at, b.harvestExp, b.harvestAt = at.mapID, at.at, b.exp, now
		for range seconds {
			now = now.Add(time.Second)
			b.exp += each
			b.noteHarvest(now)
		}
	}
	stay(good, 300, 8)
	stay(bad, 300, 1)
	b.exp -= 900 // 倒下扣的
	b.noteHarvest(now.Add(time.Second))

	proven := b.crew.proven(false)
	fresh := place{4, point{32000, 32000}}
	if g, f, w := proven(good, 5), proven(fresh, 5), proven(bad, 5); g <= f || f <= w {
		t.Errorf("好的地方 %.1f、沒去過的 %.1f、差的地方 %.1f，順序不對", g, f, w)
	}
	if f := proven(fresh, 5); f >= 5 {
		t.Errorf("估計一直太樂觀，沒去過的也該打折，卻還是 %.1f", f)
	}

	if top := b.crew.ranking(1); len(top) != 1 || !strings.Contains(top[0], "33000,33400") {
		t.Errorf("最快的地方列成 %v", top)
	}

	deadly := place{4, point{33800, 33800}}
	stay(deadly, 10, 5) // 才剛到就倒下
	b.exp -= 900
	b.noteHarvest(now.Add(time.Second))
	if d, f := b.crew.proven(false)(deadly, 5), b.crew.proven(false)(fresh, 5); d*2 > f {
		t.Errorf("剛倒下的地方還有 %.1f，沒去過的 %.1f，應該差很多", d, f)
	}

	before := b.crew.harvests[fieldOf(good)]
	b.mapID, b.at = good.mapID, good.at
	b.exp += 7825 // 修練場管理員送的
	b.noteHarvest(now.Add(2 * time.Second))
	b.trip = journey{why: whyShop, spot: -1}
	b.noteHarvest(now.Add(3 * time.Second))
	if b.crew.harvests[fieldOf(good)] != before {
		t.Error("別人送的經驗與去買東西的時間不能算進練功效率")
	}
}

func TestRemembersFieldsAcrossRuns(t *testing.T) {
	path := filepath.Join(t.TempDir(), "notes.json")
	old := &crew{}
	if err := old.recall(path, false); err != nil {
		t.Fatalf("第一次執行還沒有檔案，不該出錯：%v", err)
	}
	good, bad := place{22, point{32720, 32720}}, place{4, point{32600, 32760}}
	old.reap(false, fieldOf(good), harvest{exp: 60000, secs: 7200, promised: 90000})
	old.reap(false, fieldOf(bad), harvest{exp: 0, secs: 300, promised: 1500})
	old.jot(path)() // 停止時會存最後一次

	c := &crew{}
	if err := c.recall(path, false); err != nil {
		t.Fatal(err)
	}
	if g, b := c.proven(false)(good, 5), c.proven(false)(bad, 5); g < 4 || b > 2 {
		t.Errorf("讀回來之後，好的地方 %.1f、差的地方 %.1f", g, b)
	}
	if h := c.harvests[fieldOf(good)]; h.secs > noteTrust.Seconds()+1 {
		t.Errorf("舊紀錄占太多份量：%.0f 秒", h.secs)
	}
	if err := os.WriteFile(path, []byte("壞掉"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := c.recall(path, false); err == nil {
		t.Error("格式不對的檔案應該說出來，不能默默蓋掉")
	}
}
