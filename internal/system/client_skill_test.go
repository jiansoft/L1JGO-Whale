package system

import (
	"testing"

	"github.com/l1jgo/server/internal/world"
)

// 照客戶端說明改掉的消耗與時間，挑幾個代表。
func TestSkillCostsMatchClient(t *testing.T) {
	skills := newFullWorld(t).deps.Skills
	for _, tt := range []struct {
		id          int32
		name        string
		mp, hp, sec int
		item, count int
	}{
		{88, "增幅防禦", 7, 50, 192, 0, 0},
		{112, "破壞盔甲", 40, 30, 8, 40321, 2},
		{115, "閃亮之盾", 25, 0, 640, 0, 0},
		{186, "血之渴望", 0, 30, 300, 49157, 1},
		{189, "岩漿之箭", 5, 0, 0, 0, 0},
		{194, "暴龍之眼", 10, 10, 0, 0, 0},
		{203, "粉碎能量", 5, 0, 0, 0, 0},
		{213, "隱身破壞者", 10, 0, 0, 0, 0},
	} {
		got := skills.Get(tt.id)
		if got.Name != tt.name || got.MpConsume != tt.mp || got.HpConsume != tt.hp || got.BuffDuration != tt.sec ||
			int(got.ItemConsumeID) != tt.item || int(got.ItemConsumeCount) != tt.count {
			t.Errorf("%d %s：%d 魔 %d 血 %d 秒 材料 %d×%d", tt.id, got.Name, got.MpConsume, got.HpConsume, got.BuffDuration, got.ItemConsumeID, got.ItemConsumeCount)
		}
	}
}

// 暴龍之眼與隱身破壞者找出 15 格內隱身的人與潛在地下的怪物；暴龍之眼要在覺醒狀態下才能用。
func TestSightSkillsRevealWithinFifteenCells(t *testing.T) {
	d := newDuel(t)
	d.refresh(t)
	hide := func(p *world.PlayerInfo) {
		p.Invisible = true
		p.AddBuff(&world.ActiveBuff{SkillID: 60, TicksLeft: 1000, SetInvisible: true})
	}
	golem := d.npc(t, 45126, duelX, duelY+5)
	try := func(skillID int32, dist int32) (player, buried bool) {
		d.place(d.target, duelX+dist, duelY)
		hide(d.target)
		golem.HiddenStatus = world.NpcHiddenSink
		d.cast(d.caster, skillID, 0)
		return !d.target.Invisible, golem.HiddenStatus == world.NpcHiddenNone
	}
	if player, buried := try(tyrantEyeSkill, 5); player || buried {
		t.Error("沒有覺醒時不能用暴龍之眼")
	}
	d.caster.AddBuff(activeBuff(awakenFafurion, 1000))
	if player, buried := try(tyrantEyeSkill, 15); !player || !buried {
		t.Errorf("暴龍之眼：找到人=%v 怪物=%v", player, buried)
	}
	d.caster.RemoveBuff(awakenFafurion)
	if player, buried := try(skillSeeHidden, 15); !player || !buried {
		t.Errorf("隱身破壞者：找到人=%v 怪物=%v", player, buried)
	}
	if player, _ := try(skillSeeHidden, 16); player {
		t.Error("隱身破壞者找不到 16 格外的人")
	}
	if player, _ := try(13, 16); !player {
		t.Error("無所遁形術找得到整個畫面內的人")
	}
	hp := d.target.HP
	if try(skillSeeHidden, 3); d.target.HP != hp || d.target.Paralyzed {
		t.Error("隱身破壞者不應造成傷害")
	}
}

// 閃亮之盾只加在自己身上；激勵士氣仍然給全隊與血盟。
func TestShiningShieldOnlyProtectsCaster(t *testing.T) {
	d := newDuel(t)
	d.refresh(t)
	d.caster.ClanID, d.target.ClanID = 7, 7
	ac := d.caster.AC
	d.cast(d.caster, 115, 0)
	if d.caster.AC != ac-8 || !d.caster.HasBuff(115) || d.target.HasBuff(115) {
		t.Errorf("施法者防禦 %d→%d，血盟成員有閃亮之盾=%v", ac, d.caster.AC, d.target.HasBuff(115))
	}
	if d.cast(d.caster, 114, 0); !d.target.HasBuff(114) {
		t.Error("激勵士氣應給血盟成員")
	}
}

// 破壞盔甲要消耗黑魔石，打在怪物身上近戰傷害多 58%。
func TestArmorBreakCostsAndWorks(t *testing.T) {
	fixStatusRoll(t, 0)
	d := newDuel(t)
	d.refresh(t)
	mob := d.npc(t, 45008, duelX, duelY+1)
	stones := total(d.caster, 40321)
	hp := d.caster.HP
	for range 40 { // 破壞盔甲自己擲骰
		d.caster.HP, d.caster.MP = hp, d.caster.MaxMP
		if d.cast(d.caster, skillArmorBreak, mob.ID); mob.HasDebuff(skillArmorBreak) {
			break
		}
		give(t, d.deps, d.caster, 40321, 2)
	}
	if !mob.HasDebuff(skillArmorBreak) || total(d.caster, 40321) != stones-2 || d.caster.HP != hp-30 {
		t.Errorf("狀態=%v 黑魔石 %d→%d 體力 %d→%d", mob.HasDebuff(skillArmorBreak), stones, total(d.caster, 40321), hp, d.caster.HP)
	}
}
