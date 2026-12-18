package webui

import "testing"

// 只選分類（沒有關鍵字）時依編號排序，略過沒有名稱或不同分類的道具，有圖示才帶圖示編號。
func TestBrowseItemsByGroupOnly(t *testing.T) {
	items := map[int32]itemTemplate{
		3: {ItemID: 3, Name: "長劍", Category: "weapon", InvGfx: 30},
		1: {ItemID: 1, Name: "短劍", Category: "weapon", InvGfx: 10},
		2: {ItemID: 2, Name: "", Category: "weapon"},
		4: {ItemID: 4, Name: "皮甲", Category: "armor", Type: "none"},
	}
	hits := browseItems(items, "  ", "weapon", func(id int32) bool { return id == 30 })
	if len(hits) != 2 || hits[0].ID != 1 || hits[1].ID != 3 {
		t.Fatalf("依編號排序且略過不符者：%+v", hits)
	}
	if hits[0].Icon != 0 || hits[1].Icon != 30 {
		t.Fatalf("只有有圖示的才帶圖示：%+v", hits)
	}
	if all := browseItems(items, "", "", func(int32) bool { return false }); len(all) != 3 {
		t.Fatalf("不分類時要列出所有有名稱的道具：%d", len(all))
	}
}
