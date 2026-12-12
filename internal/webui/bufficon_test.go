package webui

import "testing"

func TestBuffIcon(t *testing.T) {
	gd := &gameData{
		skills: map[int32]string{1: "初級治癒術", 88: "增幅防禦"},
		itemIconByName: fallbackItemIcons(map[int32]itemTemplate{
			10: {Name: "技術書(增幅防禦)", InvGfx: 500},
			20: {Name: "勇敢藥水", InvGfx: 600},
		}),
	}
	spells := parseSpellIcons([]byte{0x7f, 0x01}) // skill 1 → 383

	tests := []struct {
		name    string
		skillID int32
		want    int32
	}{
		{"法術表", 1, 383},
		{"技能書遞補", 88, 500},
		{"藥水狀態遞補", 1000, 600},
		{"找不到", 999, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := gd.buffIcon(tt.skillID, spells); got != tt.want {
				t.Fatalf("buffIcon(%d)=%d want=%d", tt.skillID, got, tt.want)
			}
		})
	}
}
