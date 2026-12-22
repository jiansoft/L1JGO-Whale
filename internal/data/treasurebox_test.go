package data

import (
	"os"
	"path/filepath"
	"testing"
)

func TestTreasureBoxPick(t *testing.T) {
	table, err := NewTreasureBoxTable([]TreasureBox{
		{BoxID: 1, Random: true, Items: []TreasureItem{{ItemID: 10, Chance: 30}, {ItemID: 20, Chance: 0}, {ItemID: 30, Chance: 70}}},
		{BoxID: 2, Items: []TreasureItem{{ItemID: 40}, {ItemID: 50}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	box := table.Get(1)
	for roll, want := range map[int32]int32{0: 10, 29: 10, 30: 30, 99: 30} {
		if got := box.pick(roll).ItemID; got != want {
			t.Errorf("pick(%d) = %d，預期 %d", roll, got, want)
		}
	}
	for range 50 {
		if got := box.Open(); len(got) != 1 || got[0].ItemID == 20 {
			t.Fatalf("隨機寶箱應開出一項且不含機率 0 的道具: %+v", got)
		}
	}
	if got := table.Get(2).Open(); len(got) != 2 {
		t.Fatalf("固定寶箱應全部給予: %+v", got)
	}
	if got := (&TreasureBox{Random: true}).Open(); got != nil {
		t.Fatalf("空的隨機寶箱不應開出東西: %+v", got)
	}
	var none *TreasureBoxTable
	if none.Get(1) != nil || none.Count() != 0 || table.Get(9) != nil || table.Count() != 2 {
		t.Fatal("nil 表應視為空表")
	}
}

func TestTreasureBoxRejectsBadData(t *testing.T) {
	path := filepath.Join(t.TempDir(), "box.yaml")
	if _, err := LoadTreasureBoxTable(path); err == nil {
		t.Error("檔案不存在應回傳錯誤")
	}
	for _, body := range []string{"boxes: {", "boxes: [{box_id: 1}]", "boxes: [{box_id: 1, random: true, items: [{item_id: 2}]}]"} {
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := LoadTreasureBoxTable(path); err == nil {
			t.Errorf("%s：應回傳錯誤", body)
		}
	}
}

func TestTreasureBoxRealData(t *testing.T) {
	table, err := LoadTreasureBoxTable(realData + "treasure_box.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if table.Count() != 116 {
		t.Fatalf("寶箱 %d 種，預期 116", table.Count())
	}
	items := loadRealItems(t)
	for id, box := range table.All() {
		if items.Get(id) == nil {
			t.Errorf("寶箱 %d 不在道具表", id)
		}
		for _, it := range box.Items {
			if items.Get(it.ItemID) == nil || it.Count <= 0 {
				t.Errorf("寶箱 %d 的內容無效: %+v", id, it)
			}
		}
	}
	// 每日或每小時可再開的寶箱必須有冷卻時間，否則會變成開一次就消失
	for _, id := range []int32{40330, 40414, 40416, 41312, 46000, 49313} {
		if items.Get(id).DelayEffect <= 0 {
			t.Errorf("寶箱 %d 沒有冷卻時間", id)
		}
	}
}
