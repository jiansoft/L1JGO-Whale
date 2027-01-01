package system

// 魔法的細節：牆、距離、魔法屏障、變身與異常狀態。

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/net/packet"
	"github.com/l1jgo/server/internal/world"
)

// noisy 是成功時會多送一則系統訊息的魔法。
func noisy(skill *data.SkillInfo) *data.SkillInfo {
	loud := *skill
	loud.SysMsgHappen = 280
	return &loud
}

func TestSkillsAnnounceSuccess(t *testing.T) {
	d := newDuel(t)
	fixStatusRoll(t, 0)
	d.refresh(t)
	near := []*world.PlayerInfo{d.caster, d.target}
	silence := noisy(d.deps.Skills.Get(skillAreaOfSilence))
	for name, tc := range map[string]struct {
		who  *world.PlayerInfo
		cast func()
	}{
		"王族光環": {d.caster, func() { d.skill.applyRoyalAuraSkill(d.caster, noisy(d.deps.Skills.Get(114)), near) }},
		"血之渴望": {d.caster, func() { d.skill.executeSelfSkill(d.caster.Session, d.caster, noisy(d.deps.Skills.Get(186))) }},
		"封印禁地": {d.target, func() { d.skill.applyAreaOfSilence(d.caster, silence, near) }},
	} {
		d.drain()
		tc.cast()
		if !hasServerMessage(drainSkillTestPackets(tc.who.Session), 280) {
			t.Errorf("%s成功時要有訊息", name)
		}
	}
	if d.skill.applyAreaOfSilence(d.caster, silence, near); !d.target.Silenced { // 已經沉默的人重新計時
		t.Error("還是沉默")
	}
	d.drain()
}

func TestSelfAreaAttackSkipsUnreachable(t *testing.T) {
	s := newSiege(t)
	s.info.IsWar = true
	s.declare()
	foes := []*world.PlayerInfo{s.keeper, s.player(t, 3, "丙"), s.player(t, 4, "丁")}
	for _, p := range foes {
		p.ClanID, p.ClanName, p.HP, p.MaxHP = s.blue.ClanID, s.blue.ClanName, 5000, 5000
	}
	caster := s.attacker
	caster.ClanName = s.red.ClanName
	x, y := wallInWarArea(t, s)
	s.place(caster, x, y)
	s.place(foes[0], x+2, y) // 牆後面
	s.place(foes[1], x-10, y)
	s.place(foes[2], x-1, y)
	foes[2].AddBuff(&world.ActiveBuff{SkillID: 31, TicksLeft: 100}) // 魔法屏障
	blast := *s.deps.Skills.Get(53)                                 // 龍捲風
	blast.Area, blast.Through, blast.Type = 3, false, 64
	s.skill.executeSelfAreaAttackSkill(caster.Session, caster, &blast, foes)
	s.drain()
	for i, why := range []string{"牆後面", "範圍外", "有魔法屏障"} {
		if foes[i].HP != 5000 {
			t.Errorf("%s的人不該受傷 %d", why, foes[i].HP)
		}
	}
	if foes[2].HasBuff(31) {
		t.Error("魔法屏障擋一次就消失")
	}
}

// wallInWarArea 在肯特城的攻城範圍裡找一個位置：右邊兩格被牆擋住，左邊一格看得到。
func wallInWarArea(t *testing.T, s *siege) (x, y int32) {
	t.Helper()
	m := s.deps.MapData
	open := func(x, y int32) bool {
		return s.castle.CheckInWarArea(1, x, y, sweepMap) && !m.IsSafetyZone(sweepMap, x, y)
	}
	for y := int32(32600); y < 32900; y++ {
		for x := int32(33000); x < 33300; x++ {
			if open(x, y) && open(x+2, y) && open(x-1, y) && open(x-10, y) &&
				!m.HasLineOfSight(sweepMap, x, y, x+2, y) && m.HasLineOfSight(sweepMap, x, y, x-1, y) {
				return x, y
			}
		}
	}
	t.Fatal("找不到牆")
	return 0, 0
}

func TestSpellsStopAtWallsForMonsters(t *testing.T) {
	d := newDuel(t)
	d.refresh(t)
	fixStatusRoll(t, 0)
	d.place(d.caster, wallX, wallY)
	behind := d.npc(t, 45008, wallX+2, wallY)
	front := d.npc(t, 45008, wallX-1, wallY)
	behind.HP, front.HP = 100000, 100000
	d.castAtNpc(d.caster, 29, behind) // 緩速術
	if behind.HasDebuff(29) {
		t.Error("隔牆不能施放")
	}
	area := *d.deps.Skills.Get(25) // 燃燒的火球
	area.Area, area.Through = 5, false
	d.skill.executeAttackSkill(d.caster.Session, d.caster, &area, front.ID)
	d.drain()
	if behind.HP != 100000 {
		t.Error("爆炸炸不到牆後面")
	}
}

func TestTurnUndeadOnSleeper(t *testing.T) {
	d := newDuel(t)
	d.refresh(t)
	fixStatusRoll(t, 0)
	mob := d.npc(t, 45008, duelX+1, duelY+1)
	mob.UndeadType, mob.TurnUndeadableSet, mob.TurnUndeadable = 1, true, true
	mob.Sleeped = true
	mob.AddDebuff(66, 100)
	d.skill.executeTurnUndead(d.caster.Session, d.caster, d.deps.Skills.Get(18), mob)
	d.drain()
	if !mob.Dead || mob.Sleeped {
		t.Errorf("要醒來並倒下 dead=%v sleep=%v", mob.Dead, mob.Sleeped)
	}
}

func TestResurrectionWithoutTarget(t *testing.T) {
	d := newDuel(t)
	d.refresh(t)
	pet := &world.PetInfo{ID: world.NextNpcID(), OwnerCharID: d.caster.CharID, NpcID: highWolf, MaxHP: 100, Dead: true, X: duelX + 50, Y: duelY, MapID: sweepMap}
	d.deps.World.AddPet(pet)
	for _, skillID := range []int32{61, 165} {
		for _, target := range []int32{987654, pet.ID} { // 不存在的目標、太遠的寵物
			d.drain()
			d.skill.executeResurrection(d.caster.Session, d.caster, d.deps.Skills.Get(skillID), target)
			if !hasServerMessage(drainSkillTestPackets(d.caster.Session), 280) || !pet.Dead {
				t.Errorf("%d 對 %d 要施法失敗", skillID, target)
			}
		}
	}
}

func TestShapeChangeCanFail(t *testing.T) {
	d := newDuel(t)
	d.refresh(t)
	d.caster.Level, d.target.Level = 1, 99
	d.drain()
	d.skill.executeShapeChangePlayer(d.caster.Session, d.caster, d.target, d.deps.Skills.Get(67))
	if d.target.PolyID != 0 || !hasServerMessage(drainSkillTestPackets(d.caster.Session), 280) {
		t.Error("等級差太多變不成")
	}
	mob := d.npc(t, 45008, duelX+1, duelY+1)
	applyShapeChangeToNpc(mob, 3889, 0)
	if mob.GfxID != 3889 || !mob.HasDebuff(handler.SkillShapeChange) {
		t.Error("沒寫時間就用兩小時")
	}
}

func TestCastingBlockedByState(t *testing.T) {
	d := newDuel(t)
	d.refresh(t)
	p := d.caster
	// 被束縛時不能回母樹，也不扣魔力
	p.AddBuff(&world.ActiveBuff{SkillID: 4000, TicksLeft: 100})
	x, mp := p.X, p.MP
	d.cast(p, 131, p.CharID)
	if p.X != x || p.MP != mp {
		t.Errorf("不能傳送 x=%d mp=%d", p.X, p.MP)
	}
	p.ActiveBuffs = nil

	// 已經有別的覺醒
	p.AddBuff(&world.ActiveBuff{SkillID: awakenAntharas, TicksLeft: 100})
	d.skill.castAwaken(p.Session, p, d.deps.Skills.Get(awakenValakas))
	if awakeSkillID(p) != awakenAntharas {
		t.Error("要先解除原本的覺醒")
	}

	// 變成不能施法的樣子時，魔法卷軸沒有用
	p.PolyID, p.SkillDelayUntil = 52, time.Time{} // 人形殭屍
	d.drain()
	d.skill.castMagicScrollSkill(p.Session, p, d.deps.Skills.Get(1), p.CharID, p.X, p.Y, time.Now())
	if !hasServerMessage(drainSkillTestPackets(p.Session), 285) || !p.SkillDelayUntil.IsZero() {
		t.Error("要說不能使用")
	}
	p.PolyID = 0
}

func TestConfusionKeepsLongerSilence(t *testing.T) {
	d := newDuel(t)
	p := d.target
	p.AddBuff(&world.ActiveBuff{SkillID: skillSilence, TicksLeft: 999, SetSilenced: true})
	d.skill.applyConfusionSilence(p, d.deps.Skills.Get(skillSilence))
	if !p.Silenced || p.GetBuff(skillSilence).TicksLeft != 999 {
		t.Error("已經沉默的人不會變短")
	}
}

func TestBraveAvatarNeedsSameMap(t *testing.T) {
	d := newDuel(t)
	d.refresh(t)
	d.caster.ClassType = 0
	d.deps.World.Parties.CreateParty(d.caster.CharID, d.target.CharID, 0)
	if !d.skill.shouldHaveBraveAvatar(d.target) {
		t.Fatal("王族隊長在旁邊時要有")
	}
	d.deps.World.UpdatePosition(d.caster.SessionID, duelX, duelY, 0, 0)
	if d.skill.shouldHaveBraveAvatar(d.target) {
		t.Error("隊長在別的地圖就沒有")
	}
	d.target.MapID = 32000 // 地圖表沒有的地圖
	if !d.skill.isEscapableForRunClan(d.target) {
		t.Error("沒有資料的地圖當作可以離開")
	}
}

func TestTeleportEdges(t *testing.T) {
	d := newDuel(t)
	d.refresh(t)
	p := d.caster
	var locked int16
	for id := int16(1); id < 9999 && locked == 0; id++ {
		if mi := d.deps.MapData.GetInfo(id); mi != nil && !mi.Escapable && !isTowerFloor(id) {
			locked = id
		}
	}
	p.MapID = locked
	d.drain()
	d.skill.executeTeleportSpell(p.Session, p, d.deps.Skills.Get(5), 1)
	if !hasServerMessage(drainSkillTestPackets(p.Session), 647) || p.MapID != locked {
		t.Error("不能離開的地圖用書籤也走不了")
	}
	p.MapID = sweepMap
	p.X = -5000 // 位置在地圖外面，周圍沒有可以落腳的地方
	if x, y := randomTeleportPoint(d.deps, p); x != p.X || y != p.Y {
		t.Errorf("要留在原地 (%d,%d)", x, y)
	}
	p.MapID, p.X, p.Y = 900, 102, 100
	deps := *d.deps
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "900.txt"), []byte(strings.Repeat("0,0,0,0,0,0\n", 6)), 0o600); err != nil {
		t.Fatal(err)
	}
	var err error
	deps.MapData, err = data.LoadMapData(yamlFile(t, "maps:\n  - { map_id: 900, name: walls, start_x: 100, end_x: 105, start_y: 100, end_y: 105 }\n"), dir)
	if err != nil {
		t.Fatal(err)
	}
	if x, y := randomTeleportPoint(&deps, p); x != p.X || y != p.Y {
		t.Errorf("整張圖都是牆就留在原地 (%d,%d)", x, y)
	}
}

func TestDollSkillLimits(t *testing.T) {
	d := newDuel(t)
	mob := d.npc(t, 45008, duelX+1, duelY+1)
	doll := &world.DollInfo{ID: 1, OwnerCharID: d.caster.CharID, X: duelX, Y: duelY, MapID: sweepMap}
	d.deps.World.AddDoll(doll)
	proc := func(skillID int32, chance int) int32 {
		doll.SkillID, doll.SkillChance = skillID, chance
		defer d.drain()
		return processDollSkillProc(d.caster, mob, []*world.PlayerInfo{d.caster}, d.deps)
	}
	if proc(0, 100) != 0 || proc(4, -1) != 0 || proc(999999, 100) != 0 {
		t.Error("沒有技能、沒抽中、技能表沒有都不會多傷害")
	}
	if dmg := proc(4, 100); dmg < 1 || dmg > 200 {
		t.Errorf("一次最多 200，實際 %d", dmg)
	}
}

func TestPoisonEdges(t *testing.T) {
	d := newDuel(t)
	p := d.target
	p.CurseType = 2
	if !shouldStayParalyzed(p, false, false) || shouldStayParalyzed(p, false, true) {
		t.Error("詛咒麻痺中不能動")
	}
	p.CurseType, p.PoisonType = 0, 4
	if !shouldStayParalyzed(p, false, false) || shouldStayParalyzed(p, true, false) {
		t.Error("毒發麻痺中不能動")
	}
	p.PoisonType = 0
	if poisonTicksFromMillis(0, 7) != 7 || poisonTicksFromMillis(1, 7) != 1 {
		t.Error("沒寫時間用預設，太短至少一圈")
	}
	if !GMApplyPoison(p, 2, d.deps) || !p.Silenced || p.PoisonType != 2 {
		t.Error("GM 可以下沉默毒")
	}
	if !GMApplyPoison(d.caster, 4, d.deps) || d.caster.PoisonType != 3 {
		t.Errorf("GM 可以下麻痺毒，實際 %d", d.caster.PoisonType)
	}
	d.drain()
}

func TestHealTurnedToDamageKills(t *testing.T) {
	d := newDuel(t)
	d.target.HP = 5
	if !applyPlayerHealDeltaLikeJava(d.deps, d.target, -10) || !d.target.Dead {
		t.Error("治癒變成傷害也會打死人")
	}
	d.drain()
}

func TestPvPSideEffects(t *testing.T) {
	d := newDuel(t)
	d.refresh(t)
	p, v := d.caster, d.target
	guard := d.npc(t, 45008, duelX+3, duelY)
	guard.Impl = "L1Guard"
	p.Lawful, v.Lawful = 100, 100
	p.HitMod, p.DmgMod = 120, 100
	p.AddBuff(&world.ActiveBuff{SkillID: 182, TicksLeft: 1000}) // 燃燒擊砍
	pvp := d.deps.PvP.(*PvPSystem)
	for range 200 {
		pvp.HandlePvPAttack(p, v)
		v.HP = 5000
		d.drain()
		if !p.HasBuff(182) {
			break
		}
	}
	if p.HasBuff(182) {
		t.Error("打中一次就用掉")
	}
	if !p.PinkName || guard.AggroTarget != p.SessionID {
		t.Errorf("先動手的人會變色並被附近的警衛追 %v %d", p.PinkName, guard.AggroTarget)
	}

	lawful := p.Lawful
	d.deps.Config.Rates.LawfulRate = 0 // 沒設定當作一倍
	pvp.AddLawfulFromNpc(p, -10)
	if p.Lawful != lawful+10 {
		t.Errorf("要加 10，實際 %d", p.Lawful-lawful)
	}
	d.deps.Config.Rates.LawfulRate = 0.01
	pvp.AddLawfulFromNpc(p, -10)
	if p.Lawful != lawful+10 {
		t.Error("不到一點就不加")
	}
	d.drain()
}

func TestWeakElementShown(t *testing.T) {
	d := newDuel(t)
	mob := d.npc(t, 45008, duelX+1, duelY+1)
	mob.WeakAttr = weakElementalWind
	d.drain()
	broadcastWeakElementalEffects(mob, []*world.PlayerInfo{d.caster})
	if !hasSkillEffectPacket(drainSkillTestPackets(d.caster.Session), mob.ID, 2168) {
		t.Error("要看到風的弱點")
	}
}

// 兩段攻擊的武器配上破壞強化。
func TestDoubleBreakOnDualWield(t *testing.T) {
	d := newDuel(t)
	wield(t, d.deps, d.caster, 69) // 雙刀
	if s, _ := newPlayerStrike(d.caster, d.deps.Items, false); s.DoubleBreakChance != 0 {
		t.Error("沒有魔法就沒有")
	}
	d.caster.AddBuff(&world.ActiveBuff{SkillID: 105, TicksLeft: 100})
	if s, _ := newPlayerStrike(d.caster, d.deps.Items, false); s.DoubleBreakChance != doubleBreakChance {
		t.Error("要有加倍的機會")
	}
}

// 穿著的武器魔法強化到期：立刻重算身上的能力。
func TestWornEnchantFades(t *testing.T) {
	d := newDuel(t)
	d.refresh(t)
	wpn := d.caster.Equip.Weapon()
	wpn.Equipped, wpn.DmgByMagic, wpn.DmgMagicExpiry = true, 5, 1
	d.deps.Equip.RecalcEquipStats(d.caster.Session, d.caster)
	d.drain()
	tickItemMagicEnchants(d.caster, 1, d.deps)
	packets := drainSkillTestPackets(d.caster.Session)
	if wpn.DmgByMagic != 0 || !hasOpcodePacket(packets, packet.S_OPCODE_STATUS) {
		t.Error("到期要更新能力")
	}
}

// 已經有同樣的效果時重新計時，數值不會疊加。
func TestRecastReplacesEffect(t *testing.T) {
	d := newDuel(t)
	d.refresh(t)
	fixStatusRoll(t, 0)
	fire := d.target.EarthRes
	for range 2 {
		d.skill.applyElementalFallDownToPlayer(d.caster, d.target, d.deps.Skills.Get(skillElementalFallDown))
	}
	if d.target.EarthRes != fire+elementalFallDownDelta {
		t.Errorf("只降一次 %d → %d", fire, d.target.EarthRes)
	}
	for range 2 {
		d.skill.executeBuffSkill(d.caster.Session, d.caster, d.deps.Skills.Get(112), d.target.CharID)
		d.drain()
	}
	if !d.target.HasBuff(112) {
		t.Error("破壞盔甲要還在")
	}
	d.target.ActiveBuffs, d.target.Paralyzed = nil, true
	d.skill.applyBoneBreakParalysis(d.target)
	if d.target.HasBuff(skillBoneBreak) {
		t.Error("已經不能動的人不再昏迷")
	}

	// 魔法反射沒抽中：照樣受傷
	d.target.Wis = 10
	d.target.AddBuff(&world.ActiveBuff{SkillID: skillCounterMirror, TicksLeft: 100})
	if got := d.skill.applyCounterMirrorMagicDamage(d.caster, d.target, 50, 99, nil); got != 50 || !d.target.HasBuff(skillCounterMirror) {
		t.Errorf("傷害 %d", got)
	}
	d.drain()
}

func TestMonsterControlChances(t *testing.T) {
	d := newDuel(t)
	mob := d.npc(t, 45008, duelX+2, duelY)
	for _, kind := range []byte{1, 2, 4} { // 傷害、沉默、麻痺
		d.target.PoisonType, mob.PoisonAtk = 0, kind
		ApplyNpcPoisonAttackWithRoll(mob, d.target, d.deps, 0)
		if d.target.PoisonType == 0 {
			t.Errorf("要中毒 %d", kind)
		}
		d.drain()
	}
	mob.Level = 50
	for level, want := range map[int16]int{40: 70, 50: 50, 60: 30} {
		d.target.Level = level
		if got := shockStunNpcCasterProbability(mob, d.target, 0); got != want {
			t.Errorf("目標 %d 級 %d%%", level, got)
		}
	}
}

func TestFireWallStopsAtWall(t *testing.T) {
	d := newDuel(t)
	d.refresh(t)
	d.place(d.caster, wallX, wallY)
	d.skill.spawnFireWallEffects(d.caster, d.deps.Skills.Get(58), wallX+2, wallY)
	if n := d.skill.countOwnerFireWalls(d.caster); n != 0 {
		t.Errorf("火牢穿不過牆 %d", n)
	}
	d.drain()
}
