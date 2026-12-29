package main

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

// 在大洞穴倒下過的人幾天內不再去，搬去大陸；時間到了、或在大陸倒下的不受影響。重新上線也記得。
func TestLearnsToAvoidCavern(t *testing.T) {
	now := time.Now()
	cavern, fortress := camps[10].place, camps[11].place
	hero := func() *companion {
		b := fighter(t, 60, 1500)
		b.veteran, b.mode, b.con, b.ac, b.bag, b.charName = true, modeFree, 18, -90, nil, "勇者" // 傷害是擲骰估的，離門檻要夠遠，不然偶爾會剛好不到
		b.mapID, b.at = cavern.mapID, cavern.at
		b.give(t, 1, 66, 1, " ($9)")
		b.bag[0].enchant = 8
		return b
	}
	path := filepath.Join(t.TempDir(), "scars.json")
	b := hero()
	if err := b.crew.scars.open(path); err != nil {
		t.Fatal("還沒有檔案時從頭開始：", err)
	}
	if weak := b.weakCamps(now); slices.Contains(weak, cavern) {
		t.Fatal("裝備夠好，還沒倒下過，可以去大洞穴")
	}
	b.mapID = rally.mapID
	b.learnDeath(now)
	if b.crew.scars.has(b.charName, now) {
		t.Error("在大陸倒下的不算")
	}
	b.mapID = 401
	b.learnDeath(now)
	if weak := b.weakCamps(now); !slices.Contains(weak, cavern) || !slices.Contains(weak, fortress) || slices.Contains(weak, camps[24].place) || slices.Contains(weak, rally) {
		t.Errorf("倒下過就不去大洞穴與要塞，大陸照樣可以：%v", weak)
	}

	again := hero() // 重新上線
	if err := again.crew.scars.open(path); err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(again.weakCamps(now.Add(time.Hour)), cavern) {
		t.Error("重新上線要記得")
	}
	if later := now.Add(scarFor + time.Minute); slices.Contains(again.weakCamps(later), cavern) {
		t.Error("過了幾天可以再試")
	}
	if err := os.WriteFile(path, []byte("壞掉"), 0o600); err != nil {
		t.Fatal(err)
	}
	if hero().crew.scars.open(path) == nil {
		t.Error("檔案壞掉要說")
	}
}

// 基地在大陸的不走進大洞穴找隊長；基地在那裡的才進去，已經在裡面的要出得來。
func TestDoesNotFollowIntoCavern(t *testing.T) {
	b := fighter(t, 60, 1500)
	b.veteran, b.mode, b.mapID, b.at = true, modeFree, rally.mapID, rally.at
	in, out := gate{mapID: rally.mapID, toMap: cavernMap}, gate{mapID: 401, toMap: cavernMap}
	for camp, want := range map[int]bool{10: true, 11: true, 24: false, 26: false} {
		b.camp = camp
		if b.suitable(in) != want {
			t.Errorf("第 %d 個基地的人能不能進大洞穴應該是 %v", camp, want)
		}
		if !b.suitable(out) {
			t.Errorf("第 %d 個基地的人在通道裡，要走得出來", camp)
		}
	}
}
