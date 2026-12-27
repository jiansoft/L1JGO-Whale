package system

import (
	"testing"

	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/world"
)

// deathField 有兇手與死者兩人，死者每次都帶著一瓶藥水與足夠扣的經驗。
type deathField struct {
	*fullWorld
	killer, victim *world.PlayerInfo
	exp            int32
}

func newDeathField(t *testing.T) *deathField {
	t.Helper()
	w := newFullWorld(t)
	f := &deathField{fullWorld: w, killer: w.player(t, 1, "兇手"), victim: w.player(t, 2, "死者")}
	w.inField(t, f.killer)
	w.deps.World.UpdatePosition(f.victim.SessionID, f.killer.X+1, f.killer.Y, f.killer.MapID, 0)
	f.exp = int32(w.deps.Scripting.ExpForLevel(int(f.victim.Level))) + 1000
	return f
}

type deathResult struct {
	pk, drop, exp bool // 兇手被記 PK、死者掉過道具、死者扣了經驗
}

// die 讓死者死 60 次；正義值最低時一次約五成機率掉落，只有第一次以藍名計算 PK。
func (f *deathField) die(kill func()) deathResult {
	var r deathResult
	for i := range 60 {
		f.killer.PKCount, f.killer.Lawful, f.killer.HellTime, f.killer.HellBound, f.killer.PinkName = 0, 0, 0, false, false
		f.victim.Dead, f.victim.HP, f.victim.Exp, f.victim.Lawful, f.victim.PinkName = false, 1, f.exp, 0, false
		if i > 0 {
			f.victim.Lawful = -32768
		}
		f.victim.Inv = world.NewInventory()
		f.victim.Inv.AddItem(40010, 1, "治癒藥水", 0, 0, false, 1)
		kill()
		f.drain()
		r.pk = r.pk || f.killer.PKCount > 0 && f.killer.Lawful < 0
		r.drop = r.drop || len(f.victim.Inv.Items) == 0
		r.exp = r.exp || f.victim.Exp < f.exp
	}
	return r
}

// 沒有死亡懲罰的地圖不扣經驗、不算 PK、不掉落（Java: L1PcInstance.Death.run）。
func TestMapDeathPenalty(t *testing.T) {
	f := newDeathField(t)
	for _, tt := range []struct {
		name  string
		mapID int16
		want  deathResult
	}{
		{"安塔瑞斯棲息地", 1005, deathResult{true, true, true}},
		{"死亡競賽", 5153, deathResult{}},
	} {
		for _, p := range []*world.PlayerInfo{f.killer, f.victim} {
			f.deps.World.UpdatePosition(p.SessionID, p.X, p.Y, tt.mapID, 0)
		}
		if got := f.die(func() { f.deps.Death.KillPlayerBy(f.victim, f.killer) }); got != tt.want {
			t.Errorf("%s：%+v，應為 %+v", tt.name, got, tt.want)
		}
	}
}

// 不論死因都會掉落與扣經驗，但只有玩家造成的才算 PK。
func TestDeathPenaltyByCause(t *testing.T) {
	f := newDeathField(t)
	killer, victim, death := f.killer, f.victim, f.deps.Death
	skills := f.deps.Skill.(*SkillSystem)
	bolt := &data.SkillInfo{SkillID: 4, ActionID: 18}
	pvp := f.deps.PvP.(*PvPSystem)
	killer.Equip.Set(world.SlotWeapon, give(t, f.deps, killer, testTwoHandSword, 1)) // 反擊屏障拿雙手劍才會彈回去
	all, natural := deathResult{true, true, true}, deathResult{false, true, true}
	for _, tt := range []struct {
		name string
		kill func()
		want deathResult
	}{
		{"怪物或環境", func() { death.KillPlayer(victim, "測試") }, natural},
		{"自殺", func() { death.KillPlayerBy(victim, victim) }, natural},
		{"攻擊魔法", func() { skills.applySkillDamageToPlayer(killer.Session, killer, victim, bolt, 50, nil) }, all},
		{"自身範圍魔法", func() {
			skills.hurtPlayerWithSkill(killer.Session, killer, victim, 50)
		}, all},
		{"屠宰者", func() { skills.applyFoeSlayerPlayerDamage(killer.Session, killer, victim, 50) }, all},
		{"中毒", func() {
			applyDamagePoisonToPlayer(victim, killer.SessionID, 50, f.deps)
			for range 20 {
				TickPlayerPoison(victim, f.deps)
			}
		}, all},
		{"鏡反射", func() {
			killer.Wis = 127
			killer.AddBuff(&world.ActiveBuff{SkillID: skillCounterMirror, TicksLeft: 100})
			skills.applyCounterMirrorMagicDamage(victim, killer, 50, 0, nil)
		}, all},
		{"反擊屏障（先動手的是粉紅名）", func() {
			killer.AddBuff(&world.ActiveBuff{SkillID: 91, TicksLeft: 100})
			for range 200 {
				if killer.HP = killer.MaxHP; victim.Dead {
					return
				}
				pvp.HandlePvPAttack(victim, killer)
				f.drain()
			}
		}, natural},
		{"地面效果", func() { death.KillPlayerByEffect(victim, killer) }, natural},
	} {
		if got := f.die(tt.kill); got != tt.want {
			t.Errorf("%s：%+v，應為 %+v", tt.name, got, tt.want)
		}
	}
}

// 決鬥中只有死在對手手上才免罰。
func TestDuelDeathNeedsRival(t *testing.T) {
	f := newDeathField(t)
	duel := func(kill func()) func() {
		return func() {
			f.killer.FightId, f.victim.FightId = f.victim.CharID, f.killer.CharID
			kill()
		}
	}
	if got := f.die(duel(func() { f.deps.Death.KillPlayerBy(f.victim, f.killer) })); got != (deathResult{}) {
		t.Errorf("決鬥落敗 %+v", got)
	}
	if got := f.die(duel(func() { f.deps.Death.KillPlayer(f.victim, "測試") })); got != (deathResult{false, true, true}) {
		t.Errorf("決鬥中被怪物打死 %+v", got)
	}
}

// 正義值滿的人死亡不掉落。
func TestFullLawfulNeverDrops(t *testing.T) {
	f := newDeathField(t)
	f.victim.Lawful = 32767
	give(t, f.deps, f.victim, 40010, 1)
	for range 300 {
		f.victim.Dead = false
		f.deps.Death.KillPlayer(f.victim, "測試")
		f.drain()
	}
	if total(f.victim, 40010) != 1 {
		t.Error("正義值滿仍掉落道具")
	}
}

// 攻城戰範圍內照樣掉落，但不扣經驗也不算 PK（Java: castleWarResult）。
func TestCastleWarDeathOnlyDrops(t *testing.T) {
	f := newDeathField(t)
	f.deps.MapData = newExemptMapData(t)
	for _, p := range []*world.PlayerInfo{f.killer, f.victim} {
		f.deps.World.UpdatePosition(p.SessionID, exemptNormalX, exemptY, 4, 0)
	}
	for _, tt := range []struct {
		castle int32
		want   deathResult
	}{
		{1, deathResult{false, true, false}},
		{0, deathResult{true, true, true}},
	} {
		f.deps.Castle = fakeWarCastle{war: map[int32]bool{tt.castle: true}}
		if got := f.die(func() { f.deps.Death.KillPlayerBy(f.victim, f.killer) }); got != tt.want {
			t.Errorf("攻城中的城 %d：%+v，應為 %+v", tt.castle, got, tt.want)
		}
	}
}

// 攻擊魔法也會讓施法者變粉紅名，反擊打死他不算 PK；戰鬥區與攻城戰範圍內不會（Java: L1PinkName.onAction）。
func TestMagicAttackTurnsPink(t *testing.T) {
	f := newDeathField(t)
	f.deps.MapData = newExemptMapData(t)
	mage, target := f.killer, f.victim
	bolt := &data.SkillInfo{SkillID: 4, ActionID: 18}
	for _, tt := range []struct {
		name            string
		mageX, targetX  int32
		warCastle, dmg  int32
		lawful, victimL int32
		want            bool
	}{
		{"一般區", exemptNormalX, exemptNormalX, 0, 10, 0, 0, true},
		{"沒有傷害", exemptNormalX, exemptNormalX, 0, 0, 0, 0, false},
		{"目標是紅名", exemptNormalX, exemptNormalX, 0, 10, 0, -1, false},
		{"自己是紅名", exemptNormalX, exemptNormalX, 0, 10, -1, 0, false},
		{"目標在戰鬥區", exemptNormalX, exemptCombatX, 0, 10, 0, 0, false},
		{"自己在戰鬥區", exemptCombatX, exemptNormalX, 0, 10, 0, 0, false},
		{"攻城戰範圍", exemptNormalX, exemptNormalX, 1, 10, 0, 0, false},
	} {
		f.deps.Castle = fakeWarCastle{war: map[int32]bool{tt.warCastle: true}}
		f.deps.World.UpdatePosition(mage.SessionID, tt.mageX, exemptY, 4, 0)
		f.deps.World.UpdatePosition(target.SessionID, tt.targetX, exemptY, 4, 0)
		mage.PinkName, mage.Lawful, target.Lawful, target.HP = false, tt.lawful, tt.victimL, 500
		f.deps.Skill.(*SkillSystem).applySkillDamageToPlayer(mage.Session, mage, target, bolt, tt.dmg, nil)
		f.drain()
		if mage.PinkName != tt.want {
			t.Errorf("%s：粉紅名=%v，應為 %v", tt.name, mage.PinkName, tt.want)
		}
	}

	mage.PinkName, mage.Lawful, target.PKCount = true, 0, 0
	f.deps.Death.KillPlayerBy(mage, target)
	if !mage.Dead || target.PKCount != 0 {
		t.Errorf("反擊打死粉紅名不應算 PK：%d", target.PKCount)
	}
}

// 判刑後不會立刻傳走，下一秒才進地獄，讓範圍魔法先處理完。
func TestHellWaitsForNextSecond(t *testing.T) {
	f := newDeathField(t)
	f.killer.PKCount = 9
	f.deps.Death.KillPlayerBy(f.victim, f.killer)
	if f.killer.HellTime != 300 || f.killer.MapID == handler.HellMapID {
		t.Fatalf("刑期 %d 地圖 %d", f.killer.HellTime, f.killer.MapID)
	}
	tickHell(f.deps, f.killer)
	if f.killer.HellTime != 300 || f.killer.MapID != handler.HellMapID {
		t.Fatalf("一秒後刑期 %d 地圖 %d", f.killer.HellTime, f.killer.MapID)
	}
	tickHell(f.deps, f.killer)
	if f.killer.HellTime != 299 {
		t.Fatalf("進地獄後才倒數：%d", f.killer.HellTime)
	}
}

// 戰鬥區內被對方的反擊屏障彈死，與被對方打死一樣不受罰。
func TestReflectedDeathInCombatZone(t *testing.T) {
	f := newDeathField(t)
	f.deps.MapData = newExemptMapData(t)
	for _, p := range []*world.PlayerInfo{f.killer, f.victim} {
		f.deps.World.UpdatePosition(p.SessionID, exemptCombatX, exemptY, 4, 0)
	}
	f.killer.Equip.Set(world.SlotWeapon, give(t, f.deps, f.killer, testTwoHandSword, 1)) // 拿雙手劍才會彈回去
	got := f.die(func() {
		f.killer.AddBuff(&world.ActiveBuff{SkillID: 91, TicksLeft: 100})
		for range 200 {
			if f.killer.HP = f.killer.MaxHP; f.victim.Dead {
				return
			}
			f.deps.PvP.HandlePvPAttack(f.victim, f.killer)
			f.drain()
		}
	})
	if got != (deathResult{}) || !f.victim.Dead {
		t.Errorf("%+v 死亡=%v", got, f.victim.Dead)
	}
}
