package webui

import (
	"io"
	"log/slog"
	"strings"
	"testing"
)

func TestParseExpTableOnlyReadsExpBlock(t *testing.T) {
	got := parseExpTable("X = { [1] = 9 }\nEXP_TABLE = {\n  [1] = 0,\n  [2] = 125, -- c\n}\nY = { [3] = 7 }")
	if len(got) != 2 || got[2] != 125 {
		t.Fatalf("got=%v", got)
	}
}

func TestLoopbackDetection(t *testing.T) {
	for addr, want := range map[string]bool{
		"127.0.0.1:8080": true, "localhost:8080": true, "[::1]:8080": true,
		"0.0.0.0:8080": false, ":8080": false, "192.168.1.2:8080": false, "evil.example:80": false,
	} {
		if got := isLoopback(addr); got != want {
			t.Errorf("isLoopback(%q)=%v want=%v", addr, got, want)
		}
	}
}

// 樣板欄位打錯只會在執行期才爆，這裡用假資料把角色頁跑一遍。
func TestCharacterTemplateRendersAndSumsStats(t *testing.T) {
	gd := &gameData{items: map[int32]itemTemplate{
		1: {Name: "長劍", Category: "weapon", AddStr: 2},
		2: {Name: "皮盔甲", Category: "armor", Type: "armor", AC: -2},
	}}
	page := buildCharacterPage(gd, character{Name: "<b>x</b>", Str: 16, KnownSpells: []byte("[1]")},
		[]itemRow{
			{ItemID: 1, Count: 1, Enchant: 7, Bless: 1, Equipped: true, Identified: true, Slot: 11},
			{ItemID: 2, Count: 1, Enchant: 3, Bless: 0, Equipped: true, Identified: true, Slot: 2},
		}, nil, []buffRow{{SkillID: 1, Str: 5, Remaining: 3661}}, []questRow{{QuestID: 1}}, []petRow{{}})

	if total := page.Stats[0].Total(); total != 23 {
		t.Fatalf("力量合計=%d want=23", total)
	}
	if ac := page.Extra[0].Equip; ac != -5 {
		t.Fatalf("裝備 AC=%d want=-5", ac)
	}
	if page.Equipped[1].Name != "+3 皮盔甲" || page.Equipped[0].Name != "" || len(page.Equipped) != 14 || page.EquippedCount != 2 || page.Buffs[0].Remaining != "1:01:01" {
		t.Fatalf("equipped=%v buffs=%v", page.Equipped, page.Buffs)
	}
	a, err := newApp(slog.New(slog.DiscardHandler), config{}, "test", nil, gd)
	if err != nil {
		t.Fatal(err)
	}
	if err := a.pages["character"].Execute(io.Discard, view{Data: page}); err != nil {
		t.Fatal(err)
	}
	sampleChars := []charView{{charSummary: charSummary{ID: 1, Name: "亞丁騎士", Account: "acc", ClassType: 1, Level: 52, Exp: 12345, ClanName: "王族血盟", Online: true}, MapName: "說話之島"}}
	if err := a.pages["overview"].Execute(io.Discard, view{Nav: "overview", Data: overviewPage{
		GameUp: true, GameAddr: "127.0.0.1:2000",
		Stats:   serverStats{Accounts: 10, OnlineAccounts: 2, Characters: 15, Adena: 50000, WarehouseAdena: 30000, DBSize: "12 MB"},
		Classes: []bar{{Label: "騎士", Count: 5, Percent: 100}},
		Levels:  []bar{{Label: "Lv 50–59", Count: 5, Percent: 100}},
		Top:     sampleChars,
	}}); err != nil {
		t.Fatal(err)
	}
	if err := a.pages["characters"].Execute(io.Discard, view{Nav: "characters", Data: charactersPage{
		Q: "亞丁", Rows: sampleChars, Truncated: true, Limit: 200,
	}}); err != nil {
		t.Fatal(err)
	}
	if err := a.pages["clans"].Execute(io.Discard, view{Nav: "clans", Data: []clanRow{
		{ID: 1, Name: "王族血盟", Leader: "君主", Castle: 4, House: 262145, Members: 28},
	}}); err != nil {
		t.Fatal(err)
	}
}

// 武器顯示傷害、防具 AC 要計入衝裝、飾品不計。
func TestBuildTooltip(t *testing.T) {
	armor := buildTooltip(itemTemplate{Name: "皮盔甲", Category: "armor", Type: "armor", AC: -2, AddStr: 1}, 3, 0, "祝福")
	if armor.Base[0].Value != "-5" || armor.Quality != "blessed" || armor.Bonus[0] != "力量 +1" || armor.Classes != "全職業" {
		t.Fatalf("armor=%+v", armor)
	}
	ring := buildTooltip(itemTemplate{Category: "armor", Type: "ring", AC: -1, Weight: 2500}, 3, 1, "")
	if ring.Base[0].Value != "-1" || ring.Base[2].Value != "2.5" {
		t.Fatalf("ring=%+v", ring)
	}
}

func TestSlotOpen(t *testing.T) {
	done := map[int32]bool{79: true}
	for slot, want := range map[int16]bool{1: true, 14: true, 15: true, 16: false, 17: false, 20: false} {
		if got := slotOpen(slot, done); got != want {
			t.Errorf("slotOpen(%d)=%v want=%v", slot, got, want)
		}
	}
}

// 裝備視窗要照遊戲排成 3×5 格：頭盔在第一列中間、武器在最後一列中間，
// 戒指 3/4 任務沒做完是鎖定格，盾牌與褲子放在底下那一排。
func TestBuildDoll(t *testing.T) {
	worn := []itemView{
		{Slot: "頭盔", Name: "H", slotID: 1},
		{Slot: "武器", Name: "W", slotID: 11},
		{Slot: "耳環 2", Name: "E2", slotID: 19},
	}
	grid, strip := buildDoll(worn, map[int32]bool{79: true})
	if grid[1].Item == nil || grid[1].Item.Name != "H" || grid[13].Item == nil || grid[13].Item.Name != "W" {
		t.Fatalf("頭盔／武器位置不對 %+v", grid)
	}
	if grid[12].Locked || !grid[14].Locked {
		t.Fatalf("戒指 3 已完成任務不該鎖，戒指 4 該鎖：%v %v", grid[12].Locked, grid[14].Locked)
	}
	if grid[0].Slot != "耳環" || grid[0].Item != nil {
		t.Fatalf("第一格要是沒裝備的耳環：%+v", grid[0])
	}
	names := make([]string, 0, len(strip))
	for _, c := range strip {
		names = append(names, c.Slot)
	}
	if want := "符石,符石 2,盾牌,褲子,耳環 2"; strings.Join(names, ",") != want {
		t.Fatalf("底部一排=%v want=%s", names, want)
	}
	for _, c := range strip[:4] {
		if c.Locked {
			t.Fatalf("底部固定格不該鎖定：%+v", c)
		}
	}
}
