package system

import (
	"testing"

	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/world"
)

// 大地的祝福、烈炎氣息與暴風之眼給畫面內的整個隊伍，不限武器，也不影響隊伍以外的人。
func TestPartyBuffsReachWholeParty(t *testing.T) {
	d := newDuel(t)
	stranger := d.player(t, 3, "丙")
	d.place(stranger, duelX, duelY+1)
	resetPlayer(stranger, 1)
	d.deps.World.Parties.CreateParty(d.caster.CharID, d.target.CharID, world.PartyTypeNormal)
	type sheet struct{ ac, dmg, bowHit, bowDmg int16 }
	of := func(p *world.PlayerInfo) sheet { return sheet{p.AC, p.DmgMod, p.BowHitMod, p.BowDmgMod} }
	for _, tt := range []struct {
		skillID int32
		want    sheet
	}{
		{159, sheet{ac: -7}},
		{155, sheet{dmg: 4}},
		{156, sheet{bowHit: 2, bowDmg: 3}},
	} {
		d.refresh(t)
		people := []*world.PlayerInfo{d.caster, d.target, stranger}
		before := []sheet{of(d.caster), of(d.target), of(stranger)}
		d.cast(d.caster, tt.skillID, 0)
		for i, p := range people {
			want := tt.want
			if p == stranger {
				want = sheet{}
			}
			now := of(p)
			got := sheet{now.ac - before[i].ac, now.dmg - before[i].dmg, now.bowHit - before[i].bowHit, now.bowDmg - before[i].bowDmg}
			if got != want {
				t.Errorf("技能 %d 對%s：%+v，應為 %+v", tt.skillID, p.Name, got, want)
			}
		}
	}
}

// 激勵士氣與閃亮之盾互相取代。
func TestGlowingAuraReplacesShiningShield(t *testing.T) {
	d := newDuel(t)
	d.refresh(t)
	d.cast(d.caster, 115, 0)
	d.cast(d.caster, 114, 0)
	if d.caster.HasBuff(115) || !d.caster.HasBuff(114) {
		t.Error("激勵士氣應取代閃亮之盾")
	}
	d.cast(d.caster, 115, 0)
	if d.caster.HasBuff(114) || !d.caster.HasBuff(115) {
		t.Error("閃亮之盾應取代激勵士氣")
	}
}

// 神聖武器對不死系再多 1 點傷害；幻覺：化身讓自己多受 5% 的傷害。
func TestHolyWeaponAndAvatar(t *testing.T) {
	d := newDuel(t)
	d.refresh(t)
	bonus := func(undead int16) int {
		s, _ := meleeOnNpc(d.caster, &world.NpcInfo{UndeadType: undead}, d.deps.Items)
		return s.WeaponBonus
	}
	d.caster.Equip.Weapon().Bless = 1
	before := bonus(data.UndeadNone)
	d.caster.AddBuff(activeBuff(skillHolyWeapon, 100))
	if got := bonus(data.UndeadNone); got != before {
		t.Errorf("對一般怪物多 %d", got-before)
	}
	for _, undead := range []int16{data.UndeadNormal, data.UndeadBoss} {
		low := 100
		for range 200 { // 材質與祝福的加傷是擲骰的，取最小值
			low = min(low, bonus(undead))
		}
		d.caster.RemoveBuff(skillHolyWeapon)
		plain := 100
		for range 200 {
			plain = min(plain, bonus(undead))
		}
		d.caster.AddBuff(activeBuff(skillHolyWeapon, 100))
		if low != plain+1 {
			t.Errorf("不死系 %v：%d，沒有神聖武器時 %d", undead, low, plain)
		}
	}

	resetPlayer(d.target, 1)
	plain := guardPlayer(d.target, 200)
	d.target.AddBuff(activeBuff(skillIllusionAvatar, 100))
	if got := guardPlayer(d.target, 200); got != plain*105/100 {
		t.Errorf("幻覺：化身受傷 %d，應為 %d", got, plain*105/100)
	}
}
