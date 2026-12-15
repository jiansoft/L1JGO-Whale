package webui

import (
	"strings"
	"testing"

	"github.com/l1jgo/server/internal/scripting"
)

// 顯示用的小函式：邊界值與未知值都要有合理輸出。
func TestDisplayHelpers(t *testing.T) {
	for _, c := range []struct {
		got, want string
	}{
		{className(-1), "職業 -1"}, {className(99), "職業 99"}, {classCode(-1), "cx"}, {classCode(99), "cx"}, {classCode(0), "c0"},
		{castleName(-5), "城堡 #-5"}, {formatNumber(-1234567), "-1,234,567"}, {formatNumber(999), "999"},
		{formatSeconds(0), "—"}, {formatSeconds(-3), "—"}, {formatSeconds(3725), "1:02:05"},
		{funcs["lawfulClass"].(func(int32) string)(500), "lawful"}, {funcs["lawfulClass"].(func(int32) string)(-500), "chaotic"}, {funcs["lawfulClass"].(func(int32) string)(0), "neutral"},
		{funcs["lawfulLabel"].(func(int32) string)(500), "正義"}, {funcs["lawfulLabel"].(func(int32) string)(-500), "邪惡"}, {funcs["lawfulLabel"].(func(int32) string)(0), "中立"},
		{funcs["signed"].(func(int) string)(0), "—"}, {funcs["signed"].(func(int) string)(-3), "-3"},
	} {
		if c.got != c.want {
			t.Errorf("得到 %q，應為 %q", c.got, c.want)
		}
	}
	for id := range castleNames {
		if strings.HasPrefix(castleName(id), "城堡 #") {
			t.Errorf("城堡 %d 沒有名稱", id)
		}
	}
	notes := itemNotes(2, false, 3, 4, 1, 2)
	for _, want := range []string{"詛咒", "未鑑定", "損壞 3", "次數 4", "屬性 1 / 2 階"} {
		if !strings.Contains(notes, want) {
			t.Errorf("備註 %q 缺少 %q", notes, want)
		}
	}
	if !strings.Contains(itemNotes(0, true, 0, 0, 0, 0), "祝福") || itemNotes(1, true, 0, 0, 0, 0) != "" {
		t.Error("普通且已鑑定的道具沒有備註")
	}
	effects := buffEffects(buffRow{AC: -3, Str: 1, Dex: 1, Con: 1, Wis: 1, Intel: 1, Cha: 1, MaxHP: 5, MaxMP: 5, Hit: 2, Dmg: 2, SP: 1, MR: 4, PolyID: 7})
	for _, want := range []string{"AC-3", "力+1", "HP+5", "命中+2", "SP+1", "MR+4", "變身 7"} {
		if !strings.Contains(effects, want) {
			t.Errorf("效果 %q 缺少 %q", effects, want)
		}
	}
	if buffEffects(buffRow{}) != "" {
		t.Error("沒有任何加成時應為空")
	}
}

func TestDecodeTBTRejectsTruncatedData(t *testing.T) {
	for _, b := range [][]byte{nil, {0, 0, 4}, {0, 0, 2, 1}, {0, 0, 2, 1, 1}, {0, 0, 2, 1, 1, 0, 2, 0}, {0, 0, 1, 1, 1, 0, 3, 0, 0, 0, 0, 0, 0}} {
		if _, err := decodeTBT(b); err == nil {
			t.Errorf("%v 應解碼失敗", b)
		}
	}
	// 一列一段，兩個像素：全黑與滿色
	img, err := decodeTBT([]byte{1, 2, 2, 1, 1, 0, 2, 0x00, 0x00, 0xff, 0x7f})
	if err != nil {
		t.Fatal(err)
	}
	if black := img.NRGBAAt(1, 2); black.A != 0xff || black.R != 0 || black.G != 0 || black.B != 0 {
		t.Fatalf("第一個像素應為黑色：%+v", black)
	}
	if white := img.NRGBAAt(2, 2); white.R != 0xff || white.G != 0xff || white.B != 0xff {
		t.Fatalf("第二個像素應為白色：%+v", white)
	}
}

func TestParseExpTableHandlesMissingBlock(t *testing.T) {
	if got := parseExpTable("沒有經驗表"); len(got) != 0 {
		t.Fatalf("%v", got)
	}
	got := parseExpTable("EXP_TABLE = {\n [1] = 0, [2] = 125,\n [3]=300 }\nOTHER = { [9] = 99 }")
	if len(got) != 3 || got[2] != 125 || got[3] != 300 {
		t.Fatalf("%v", got)
	}
}

func TestConflictGroupLabels(t *testing.T) {
	defs := map[int32]scripting.BuffEffect{
		1: {AC: -1}, 2: {Str: 1}, 3: {Dex: 1}, 4: {DmgMod: 1}, 5: {Cha: 1}, 6: {AC: -2},
	}
	for _, c := range []struct {
		ids  []int32
		want string
	}{
		{[]int32{1, 6}, "同類防禦效果"}, {[]int32{2}, "力量加成"}, {[]int32{3}, "敏捷加成"}, {[]int32{4}, "武器強化效果"}, {[]int32{5, 1}, "同類互斥效果"},
	} {
		if got := conflictGroupLabel(c.ids, defs); got != c.want {
			t.Errorf("%v → %q，應為 %q", c.ids, got, c.want)
		}
	}
}
