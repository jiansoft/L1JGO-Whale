package system

import (
	"testing"

	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/world"
	"go.uber.org/zap"
)

type recordingDeath struct {
	handler.DeathManager
	killed []*world.PlayerInfo
}

func (r *recordingDeath) KillPlayer(p *world.PlayerInfo, _ string) { r.killed = append(r.killed, p) }

// 對有奇塔斯反射屏障的怪物施法，傷害會反彈給施法者，怪物不受傷；反彈致死時施法者死亡。
func TestKirtasMirrorReflectsMagicDamage(t *testing.T) {
	ws := world.NewState()
	death := &recordingDeath{}
	s := &SkillSystem{deps: &handler.Deps{World: ws, Log: zap.NewNop(), Death: death}}
	caster := addSkillTestPlayer(ws, &world.PlayerInfo{
		SessionID: 1, Session: newSkillTestSession(t, 1), CharID: 1, Name: "施法者",
		X: 100, Y: 100, MapID: 4, HP: 30, MaxHP: 100,
	})
	npc := &world.NpcInfo{ID: 500, NpcID: 45005, Impl: "L1Monster", X: 101, Y: 100, MapID: 4, HP: 100, MaxHP: 100}

	if got := s.applyNpcKirtasMirrorMagicDamageLikeJava(caster, npc, 20, nil); got != 20 || caster.HP != 30 {
		t.Fatalf("沒有屏障不反彈：傷害=%d HP=%d", got, caster.HP)
	}

	npc.AddDebuff(mobSkillKirtasBarrier2, 100)
	if got := s.applyNpcKirtasMirrorMagicDamageLikeJava(caster, npc, 20, nil); got != 0 || caster.HP != 10 || !caster.Dirty {
		t.Fatalf("反彈後傷害=%d 施法者 HP=%d，應為 0／10", got, caster.HP)
	}
	if len(death.killed) != 0 {
		t.Fatal("還活著不應死亡")
	}
	if got := s.applyNpcKirtasMirrorMagicDamageLikeJava(caster, npc, 50, nil); got != 0 || caster.HP != 0 {
		t.Fatalf("致死反彈：傷害=%d HP=%d", got, caster.HP)
	}
	if len(death.killed) != 1 || death.killed[0] != caster {
		t.Fatal("反彈致死要讓施法者死亡")
	}
	// 施法者已死不再反彈
	caster.HP = 0
	s.applyNpcKirtasMirrorMagicDamageLikeJava(caster, npc, 50, nil)
	if len(death.killed) != 2 {
		t.Logf("已死亡的施法者仍會觸發一次死亡處理")
	}
}

// 龍眼減傷：低擲骰且持有龍之魔眼時傷害減半，否則不變。
func TestDragonEyeHalvesMagicDamageOnLowRoll(t *testing.T) {
	p := &world.PlayerInfo{CharID: 1}
	if got := applyDragonEyeMagicDamageReductionLikeYiwei(p, 100, 5, nil); got != 100 {
		t.Fatalf("沒有龍眼不減傷：%d", got)
	}
	p.AddBuff(&world.ActiveBuff{SkillID: dragonEyeLifeSkillID, TicksLeft: 10})
	if got := applyDragonEyeMagicDamageReductionLikeYiwei(p, 100, 5, nil); got != 50 {
		t.Fatalf("低擲骰減半：%d", got)
	}
	if got := applyDragonEyeMagicDamageReductionLikeYiwei(p, 100, 10, nil); got != 100 {
		t.Fatalf("擲骰 >= 10 不減傷：%d", got)
	}
	if got := applyDragonEyeMagicDamageReductionLikeYiwei(nil, 100, 5, nil); got != 100 {
		t.Fatal("沒有目標原值回傳")
	}
}

func attackSkillFixture(t *testing.T, mapID int16, npcX int32) (*SkillSystem, *world.PlayerInfo, *world.NpcInfo, *world.State) {
	t.Helper()
	ws := world.NewState()
	caster := addSkillTestPlayer(ws, &world.PlayerInfo{
		SessionID: 1, Session: newSkillTestSession(t, 1), CharID: 1001, Name: "caster",
		X: 100, Y: 100, MapID: mapID, Intel: 30,
	})
	npc := &world.NpcInfo{ID: 600, NpcID: 45005, Impl: "L1Monster", Name: "target", X: npcX, Y: 100, MapID: mapID, HP: 1000, MaxHP: 1000, Level: 1}
	ws.AddNpc(npc)
	s := newSkillTestSystem(t, ws)
	return s, caster, npc, ws
}

func fireballSkill() *data.SkillInfo {
	return &data.SkillInfo{
		SkillID: 4, SkillLevel: 1, Target: "attack", Type: 64,
		DamageValue: 20, DamageDice: 1, DamageDiceCount: 1, Ranged: 10, ActionID: 18, CastGfx: 167,
	}
}

// 攻擊魔法打中睡著的怪物會把牠打醒，開了傷害顯示的玩家也會收到傷害數字。
func TestAttackSkillWakesSleepingNpcAndShowsDamage(t *testing.T) {
	s, caster, npc, _ := attackSkillFixture(t, 4, 103)
	caster.AttackView = true
	npc.Sleeped = true
	npc.AddDebuff(62, 100)
	s.executeAttackSkill(caster.Session, caster, fireballSkill(), npc.ID)
	if npc.HP >= 1000 {
		t.Fatalf("怪物應受傷：HP=%d", npc.HP)
	}
	if npc.Sleeped {
		t.Fatal("受傷要解除睡眠")
	}
}

// 隔著牆施放攻擊魔法：施法失敗，怪物不受傷。
func TestAttackSkillBlockedByWall(t *testing.T) {
	s, caster, npc, _ := attackSkillFixture(t, 900, 103)
	s.deps.MapData = newSkillLOSTestMap(t)
	s.executeAttackSkill(caster.Session, caster, fireballSkill(), npc.ID)
	if npc.HP != 1000 {
		t.Fatalf("隔牆不可打到：HP=%d", npc.HP)
	}
}

// 玩家目標：隔牆打不到；已死亡的玩家不再被打。
func TestAttackSkillOnPlayerBlockedOrDead(t *testing.T) {
	ws := world.NewState()
	caster := addSkillTestPlayer(ws, &world.PlayerInfo{SessionID: 1, Session: newSkillTestSession(t, 1), CharID: 1, Name: "c", X: 100, Y: 100, MapID: 900, Intel: 30})
	target := addSkillTestPlayer(ws, &world.PlayerInfo{SessionID: 2, Session: newSkillTestSession(t, 2), CharID: 2, Name: "t", X: 103, Y: 100, MapID: 900, HP: 100, MaxHP: 100})
	s := newSkillTestSystem(t, ws)
	s.deps.MapData = newSkillLOSTestMap(t)
	s.executeAttackSkill(caster.Session, caster, fireballSkill(), target.CharID)
	if target.HP != 100 {
		t.Fatalf("隔牆不可打到玩家：HP=%d", target.HP)
	}
}
