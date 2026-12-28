package system

// 魔法效果的細節：特定魔法消失時客戶端要收到對應的通知，數值不會算成負的。

import (
	"testing"

	"github.com/l1jgo/server/internal/net/packet"
	"github.com/l1jgo/server/internal/world"
)

func TestAdvanceSpiritIgnoresDollBonus(t *testing.T) {
	d := newDuel(t)
	p := d.caster
	p.MaxHP, p.MaxMP = 1100, 550
	d.deps.World.AddDoll(&world.DollInfo{ID: 1, OwnerCharID: p.CharID, X: p.X, Y: p.Y, MapID: p.MapID, BonusHP: 100, BonusMP: 50})
	if hp, mp := d.skill.calcAdvanceSpiritDeltas(p); hp != 200 || mp != 100 {
		t.Errorf("娃娃加的不算在內 %d %d", hp, mp)
	}
	p.MaxHP, p.MaxMP = 10, 10
	if hp, mp := d.skill.calcAdvanceSpiritDeltas(p); hp != 0 || mp != 0 {
		t.Errorf("不可以是負的 %d %d", hp, mp)
	}
}

func TestEndingBuffsTellsTheClient(t *testing.T) {
	d := newDuel(t)
	p := d.caster
	for _, skillID := range []int32{2, 167, 174} { // 日光術、風之枷鎖、精準射擊
		p.AddBuff(&world.ActiveBuff{SkillID: skillID, TicksLeft: 100})
		p.LightSize = 14 // 日光術照亮的範圍
		d.drain()
		d.skill.removeBuffAndRevert(p, skillID)
		if p.HasBuff(skillID) || len(drainSkillTestPackets(p.Session)) == 0 {
			t.Errorf("%d 消失時要通知客戶端", skillID)
		}
	}
	d.drain()
	d.skill.sendBuffIcon(p, 1014, 60) // 炎魔的烙印
	if len(drainSkillTestPackets(p.Session)) != 1 {
		t.Error("烙印要有圖示")
	}
	// 負重強化會改變負重，要一起更新
	for name, buff := range map[string]func() bool{
		"沒有指定時間": func() bool { return d.skill.ApplyGMBuff(p, 14) },
		"指定時間":   func() bool { return d.skill.ApplyGMBuffWithDuration(p, 14, 30) },
	} {
		d.drain()
		if !buff() || !p.HasBuff(14) || !hasOpcodePacket(drainSkillTestPackets(p.Session), packet.S_OPCODE_EVENT) {
			t.Errorf("%s：要更新負重", name)
		}
	}
}

// 魔法相消術解開各種不能動的狀態，每一種都有自己的解除封包。
func TestCancellationFreesEveryKindOfParalysis(t *testing.T) {
	d := newDuel(t)
	p := d.caster
	for _, skillID := range []int32{157, 192, statusFetter, cubeStatusQuakeEnemy} { // 大地屏障、奪命之雷、束縛、立方：地裂
		p.ActiveBuffs = nil
		p.AddBuff(&world.ActiveBuff{SkillID: skillID, TicksLeft: 100, SetParalyzed: true})
		p.Paralyzed = true
		d.drain()
		d.skill.cancelAllBuffs(p)
		if p.Paralyzed || !hasOpcodePacket(drainSkillTestPackets(p.Session), packet.S_OPCODE_PARALYSIS) {
			t.Errorf("%d 解除後要能動", skillID)
		}
	}
}
