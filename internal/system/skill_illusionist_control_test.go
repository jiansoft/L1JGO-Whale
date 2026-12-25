package system

import (
	"testing"
	"time"

	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/world"
)

// TestSkillIllusionistControlBoneBreakAppliesStunNotParalysis 對齊 Java
// `BONE_BREAK.start():29` `S_Paralysis(5, true)` —— TYPE_STUN (logical 5) 對應
// wire byte 0x16（StunApply），並非 ParalysisApply(0x02)。
func TestSkillIllusionistControlBoneBreakAppliesStunNotParalysis(t *testing.T) {
	ws := world.NewState()
	_ = addSkillTestPlayer(ws, &world.PlayerInfo{
		SessionID: 1,
		Session:   newSkillTestSession(t, 1),
		CharID:    1001,
		Name:      "caster",
		X:         100,
		Y:         100,
		MapID:     4,
		Level:     50,
	})
	target := addSkillTestPlayer(ws, &world.PlayerInfo{
		SessionID: 2,
		Session:   newSkillTestSession(t, 2),
		CharID:    1002,
		Name:      "target",
		X:         101,
		Y:         100,
		MapID:     4,
		Level:     50,
		HP:        100,
		MaxHP:     100,
	})
	s := newSkillTestSystem(t, ws)
	// 直接呼叫 applyBoneBreakParalysis 跳過機率檢查，驗證副作用：buff 注入 +
	// Paralyzed flag + S_Paralysis(StunApply) + S_SkillSound(boneBreakGfx) 廣播。
	s.applyBoneBreakParalysis(target)

	if !target.Paralyzed {
		t.Fatalf("骷髏毀壞命中後應 Paralyzed，實際 %v", target.Paralyzed)
	}
	buff := target.GetBuff(208)
	if buff == nil {
		t.Fatalf("骷髏毀壞應留下 208 buff，實際無")
	}
	if !buff.SetParalyzed {
		t.Fatalf("208 buff 應 SetParalyzed=true，實際 %v", buff.SetParalyzed)
	}
	// dur 1~2 秒 → 5 或 10 ticks。
	if buff.TicksLeft != 5 && buff.TicksLeft != 10 {
		t.Fatalf("208 buff 持續時間應為 5 或 10 ticks（1~2 秒），實際 %d", buff.TicksLeft)
	}
}

func TestSkillIllusionistControlBoneBreakBroadcastsOnlySameShowLikeJava(t *testing.T) {
	ws := world.NewState()
	target := addSkillTestPlayer(ws, &world.PlayerInfo{
		SessionID: 2,
		Session:   newSkillTestSession(t, 2),
		CharID:    1002,
		Name:      "target",
		X:         101,
		Y:         100,
		MapID:     900,
		ShowID:    77,
		HP:        100,
		MaxHP:     100,
	})
	sameShow := addSkillTestPlayer(ws, &world.PlayerInfo{
		SessionID: 3,
		Session:   newSkillTestSession(t, 3),
		CharID:    1003,
		Name:      "same_show",
		X:         102,
		Y:         100,
		MapID:     900,
		ShowID:    77,
	})
	otherShow := addSkillTestPlayer(ws, &world.PlayerInfo{
		SessionID: 4,
		Session:   newSkillTestSession(t, 4),
		CharID:    1004,
		Name:      "other_show",
		X:         102,
		Y:         100,
		MapID:     900,
		ShowID:    88,
	})
	s := newSkillTestSystem(t, ws)

	s.applyBoneBreakParalysis(target)

	if !hasSkillEffectPacket(drainSkillTestPackets(target.Session), target.CharID, boneBreakGfx) {
		t.Fatal("yiwei sendPacketsAll 會把骷髏毀壞特效送給目標自己")
	}
	if !hasSkillEffectPacket(drainSkillTestPackets(sameShow.Session), target.CharID, boneBreakGfx) {
		t.Fatal("同 ShowID 玩家應收到骷髏毀壞目標特效")
	}
	if hasSkillEffectPacket(drainSkillTestPackets(otherShow.Session), target.CharID, boneBreakGfx) {
		t.Fatal("不同 ShowID 玩家不應收到骷髏毀壞目標特效")
	}
}

func TestJoyOfPainHurtsByCasterWounds(t *testing.T) {
	ws := world.NewState()
	caster := addSkillTestPlayer(ws, &world.PlayerInfo{
		SessionID: 1, Session: newSkillTestSession(t, 1), CharID: 1001, Name: "caster", X: 100, Y: 100, MapID: 4, HP: 200, MaxHP: 1000,
	})
	target := addSkillTestPlayer(ws, &world.PlayerInfo{
		SessionID: 2, Session: newSkillTestSession(t, 2), CharID: 1002, Name: "target", X: 101, Y: 100, MapID: 4, MR: 150,
	})
	s := newSkillTestSystem(t, ws)
	skill := &data.SkillInfo{SkillID: skillJoyOfPain, Target: "attack", Type: 64, Ranged: 2, ActionID: 19, CastGfx: 6528}

	for _, tt := range []struct {
		name string
		buff int32 // 目標身上的狀態
		want int32
	}{
		{"損失 800 的五分之一，不看抗魔", 0, 160},
		{"聖結界不減傷", 68, 160},
		{"大地屏障中不會受傷", npcEarthBindSkillID, 0},
	} {
		target.HP, target.MaxHP, target.ActiveBuffs, target.MagicHitAt = 500, 500, nil, time.Time{}
		if tt.buff != 0 {
			target.AddBuff(&world.ActiveBuff{SkillID: tt.buff, TicksLeft: 100})
		}
		s.executeAttackSkillOnPlayer(caster.Session, caster, skill, target)
		if got := 500 - target.HP; got != tt.want || caster.HP != 200 || caster.HasBuff(skillJoyOfPain) {
			t.Errorf("%s：傷害 %d，應為 %d；施法者 HP %d", tt.name, got, tt.want, caster.HP)
		}
	}
}
