package system

import (
	"testing"

	"github.com/l1jgo/server/internal/world"
)

// 身上的輔助魔法剩得比較久時，別人再補一次不會變短；剩得比較短才重新計時（Java: L1Character.setSkillEffect）。
func TestRecastKeepsTheLongerBuff(t *testing.T) {
	const might = int32(42) // 體魄強健術：力量加 5，1200 秒
	d := newDuel(t)
	fresh := d.deps.Skills.Get(might).BuffDuration * 5
	for _, tt := range []struct {
		name       string
		left, want int
	}{
		{"剩一萬秒", 50_000, 50_000},
		{"沒有時限", 0, 0},
		{"剩十秒", 50, fresh},
	} {
		d.refresh(t)
		str := d.target.Str
		d.cast(d.caster, might, d.target.CharID)
		buff := d.target.GetBuff(might)
		if buff == nil || buff.TicksLeft != fresh || d.target.Str != str+5 {
			t.Fatalf("%s：第一次施放沒有效果：%+v", tt.name, buff)
		}
		buff.TicksLeft = tt.left
		d.cast(d.caster, might, d.target.CharID)
		if got := d.target.GetBuff(might).TicksLeft; got != tt.want {
			t.Errorf("%s：再補一次後剩 %d，應該是 %d", tt.name, got, tt.want)
		}
		if d.target.Str != str+5 {
			t.Errorf("%s：力量 %d，應該是 %d", tt.name, d.target.Str, str+5)
		}
	}
}

// 暴風疾走自己計時，規則一樣。
func TestStormWalkKeepsTheLongerTime(t *testing.T) {
	const stormWalk = int32(172)
	d := newDuel(t)
	d.refresh(t)
	for _, tt := range []struct{ left, want int }{{50_000, 50_000}, {50, 300 * 5}} {
		d.caster.AddBuff(&world.ActiveBuff{SkillID: stormWalk, TicksLeft: tt.left, SetBraveSpeed: 4})
		d.cast(d.caster, stormWalk, d.caster.CharID)
		if got := d.caster.GetBuff(stormWalk); got == nil || got.TicksLeft != tt.want {
			t.Errorf("原本剩 %d，再施放後是 %+v，應該是 %d", tt.left, got, tt.want)
		}
	}
}

// 用 GM 指令補魔法時，圖示的時間要和實際剩下的一樣。
func TestIconSeconds(t *testing.T) {
	d := newDuel(t)
	might := d.deps.Skills.Get(42)
	for _, tt := range []struct {
		name  string
		left  int
		has   bool
		lasts int
		want  uint16
	}{
		{"身上沒有", 0, false, 1200, 1200},
		{"身上的比較久", 50_000, true, 1200, 10_000},
		{"身上的比較短", 50, true, 1200, 1200},
		{"沒有寫時間", 0, false, 0, 300},
		{"超過封包放得下的", 3_000_000, true, 1200, 65535},
	} {
		d.target.ActiveBuffs = nil
		if tt.has {
			d.target.AddBuff(&world.ActiveBuff{SkillID: 42, TicksLeft: tt.left})
		}
		skill := *might
		skill.BuffDuration = tt.lasts
		if got := iconSeconds(d.target, &skill); got != tt.want {
			t.Errorf("%s：%d 秒，應該是 %d", tt.name, got, tt.want)
		}
	}
}
