package system

import (
	"testing"
	"time"

	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/net/packet"
	"github.com/l1jgo/server/internal/world"
)

// statusWorld 是一個必定施法成功的 GM 與身旁的一隻怪物。
func statusWorld(t *testing.T) (*fullWorld, *world.PlayerInfo, *world.NpcInfo) {
	t.Helper()
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")
	w.inField(t, p)
	p.AccessLevel = gmAccessLevel
	mob := w.npc(t, 45008, p.X+1, p.Y)
	mob.EraseImmune = false
	return w, p, mob
}

func (w *fullWorld) castAtNpc(p *world.PlayerInfo, skillID int32, npc *world.NpcInfo) [][]byte {
	w.drain()
	w.skill.executeBuffSkill(p.Session, p, w.deps.Skills.Get(skillID), npc.ID)
	return drainSkillTestPackets(p.Session)
}

func TestNpcStatusChance(t *testing.T) {
	const mr = 10
	caster := func(class, level int16) *world.PlayerInfo {
		return &world.PlayerInfo{ClassType: class, Level: level, Intel: 18}
	}
	lucky := caster(1, 60)
	lucky.OriginalMagicHit = 2
	power := calcPlayerTrueSPLikeJava(caster(1, 60))
	wizardPower := calcPlayerTrueSPLikeJava(caster(classWizard, 60))
	// 骰子只有一面時，擲骰總和就等於骰數
	for _, tt := range []struct {
		name         string
		caster       *world.PlayerInfo
		level, npcMR int16
		skill        data.SkillInfo
		want         int
	}{
		{"精靈技能同等級", caster(2, 60), 60, 200, data.SkillInfo{SkillID: 152, ProbabilityDice: 30, ProbabilityValue: 33}, 33},
		{"精靈技能高 10 級", caster(2, 60), 50, 200, data.SkillInfo{SkillID: 152, ProbabilityDice: 30, ProbabilityValue: 33}, 63},
		{"精靈技能低 10 級", caster(2, 60), 70, 0, data.SkillInfo{SkillID: 152, ProbabilityDice: 30, ProbabilityValue: 33}, 3},
		{"精靈技能上限", caster(2, 60), 1, 0, data.SkillInfo{SkillID: 152, ProbabilityDice: 30, ProbabilityValue: 33}, 90},
		{"原始智力的命中加成", lucky, 60, 0, data.SkillInfo{SkillID: 152, ProbabilityDice: 30, ProbabilityValue: 33}, 37},
		{"龍騎士技能蓋過魔防", caster(5, 60), 60, 5, data.SkillInfo{SkillID: 183, ProbabilityDice: 1}, 90},
		{"龍騎士技能被魔防擋下", caster(5, 60), 60, 200, data.SkillInfo{SkillID: 183, ProbabilityDice: 1}, 0},
		{"法師多一顆骰", caster(classWizard, 60), 60, mr, data.SkillInfo{SkillID: 47, ProbabilityDice: 1}, wizardPower + 1 - mr},
		{"其他職業少一顆骰", caster(1, 60), 60, mr, data.SkillInfo{SkillID: 47, ProbabilityDice: 1}, power - 1 - mr},
		{"至少一顆骰", &world.PlayerInfo{Level: 1, Intel: 3}, 60, 0, data.SkillInfo{SkillID: 47, ProbabilityDice: 1}, 1},
		{"沒有機率骰的下限", caster(1, 1), 99, 200, data.SkillInfo{SkillID: 103}, 5},
		{"沒有機率骰的上限", caster(1, 99), 1, 0, data.SkillInfo{SkillID: 103}, 90},
	} {
		npc := &world.NpcInfo{Level: tt.level, MR: tt.npcMR}
		if got := npcStatusChance(tt.caster, npc, &tt.skill); got != tt.want {
			t.Errorf("%s：%d，應為 %d", tt.name, got, tt.want)
		}
	}
}

// 每一種只留標記的技能都要真的改變怪物的戰鬥數值，到期後恢復。
func TestStatusSkillsWeakenMonsterUntilExpiry(t *testing.T) {
	w, p, mob := statusWorld(t)
	mob.AC, mob.MR, mob.STR, mob.DEX, mob.HitBonus, mob.DmgBonus = -20, 40, 30, 20, 5, 10
	target := &world.PlayerInfo{}
	type values struct{ ac, mr, str, dex, hit, dmg int }
	current := func() values {
		ctx := npcAttackContext(mob, target)
		return values{mob.CurrentAC(), mob.CurrentMR(), ctx.AttackerSTR, ctx.AttackerDEX, ctx.AttackerHitMod, ctx.AttackerDmgMod}
	}
	before := current()
	for skillID, want := range map[int32]values{
		47:  {-20, 40, 30, 20, 4, 5},
		56:  {-8, 40, 30, 20, 5, 4},
		153: {-20, 10, 30, 20, 5, 10},
		183: {-5, 40, 30, 20, 5, 10},
		188: {-15, 40, 30, 20, 5, 10},
		193: {-20, 40, 25, 20, 5, 10},
		217: {-20, 40, 29, 19, 5, 10},
	} {
		skill := w.deps.Skills.Get(skillID)
		packets := w.castAtNpc(p, skillID, mob)
		if got := current(); got != want {
			t.Errorf("%s：%+v，應為 %+v", skill.Name, got, want)
		}
		if !hasSkillEffectPacket(packets, mob.ID, skill.CastGfx) {
			t.Errorf("%s 沒有播放特效", skill.Name)
		}
		if left := mob.ActiveDebuffs[skillID]; left != skill.BuffDuration*5 {
			t.Errorf("%s 剩 %d ticks，應為 %d", skill.Name, left, skill.BuffDuration*5)
		}
		mob.ActiveDebuffs[skillID] = 1
		if tickNpcDebuffs(mob, w.deps.World, w.deps); current() != before {
			t.Errorf("%s 到期後應恢復 %+v", skill.Name, current())
		}
	}
}

func TestSilencedMonsterLosesNextCast(t *testing.T) {
	w, p, mob := statusWorld(t)
	w.castAtNpc(p, 64, mob)
	if !consumeNpcSilenceForMobSkillLikeJava(mob) || consumeNpcSilenceForMobSkillLikeJava(mob) {
		t.Error("魔法封印應該只讓怪物下一次施法失敗")
	}
}

func TestAreaStatusSkillsReachNearbyMonsters(t *testing.T) {
	w, p, mob := statusWorld(t)
	near := w.npc(t, 45008, p.X+3, p.Y)
	far := w.npc(t, 45008, p.X+6, p.Y)
	immune := w.npc(t, 45008, p.X+2, p.Y+1)
	shop := w.npc(t, 50081, p.X+2, p.Y)
	buried := w.npc(t, 45008, p.X, p.Y+1)
	near.EraseImmune, far.EraseImmune, immune.EraseImmune = false, false, true
	buried.HiddenStatus = world.NpcHiddenSink

	w.castAtNpc(p, 76, mob)
	for name, tt := range map[string]struct {
		npc  *world.NpcInfo
		want bool
	}{"目標": {mob, true}, "三格內": {near, true}, "太遠": {far, false}, "免疫": {immune, false}, "商人": {shop, false}, "潛在地下": {buried, false}} {
		if got := tt.npc.SpeedState() == world.NpcSpeedSlow; got != tt.want {
			t.Errorf("集體緩速術 %s：緩速=%v", name, got)
		}
	}
	w.castAtNpc(p, 66, immune) // 沉睡之霧不受魔法消除免疫影響
	if !immune.Sleeped || !mob.Sleeped || !near.Sleeped || shop.Sleeped || buried.Sleeped {
		t.Error("沉睡之霧應該讓周圍的怪物都睡著")
	}
}

func TestMonsterSpeedSkills(t *testing.T) {
	w, p, mob := statusWorld(t)
	mob.MoveSpeed, mob.AtkSpeed, mob.AtkMagicSpeed, mob.SubMagicSpeed = 1600, 1600, 1600, 1600
	intervals := func() (got [4]int) {
		got[0] = calcNpcMoveTicks(mob)
		for i, set := range []func(*world.NpcInfo){setNpcAtkCooldown, setNpcAtkMagicCooldown, setNpcSubMagicCooldown} {
			set(mob)
			got[i+1] = mob.AttackTimer
		}
		return got
	}
	normal, slow, haste := [4]int{8, 8, 8, 8}, [4]int{16, 16, 16, 16}, [4]int{6, 6, 6, 6}
	for _, step := range []struct {
		name  string
		skill int32
		want  [4]int
	}{
		{"緩速", 29, slow}, {"再緩速一次", 76, slow}, {"加速抵銷緩速", 43, normal},
		{"加速", 43, haste}, {"緩速抵銷加速", 152, normal}, {"加速", 43, haste}, {"相消術", 44, normal},
	} {
		if packets := w.castAtNpc(p, step.skill, mob); !hasOpcodePacket(packets, packet.S_OPCODE_SPEED) {
			t.Errorf("%s 沒有通知客戶端", step.name)
		}
		if got := intervals(); got != step.want {
			t.Errorf("%s：間隔 %v，應為 %v", step.name, got, step.want)
		}
	}
	if hasOpcodePacket(w.castAtNpc(p, 44, mob), packet.S_OPCODE_SPEED) {
		t.Error("速度沒變時不必通知")
	}

	w.castAtNpc(p, 29, mob)
	mob.ActiveDebuffs[29] = 1
	if tickNpcDebuffs(mob, w.deps.World, w.deps); !hasOpcodePacket(drainSkillTestPackets(p.Session), packet.S_OPCODE_SPEED) {
		t.Error("緩速到期要通知客戶端恢復")
	}

	mob.Behavior.Brave = true // 攻擊、移動的二段加速已經算在模板的速度裡
	if got := intervals(); got != [4]int{8, 8, 6, 6} {
		t.Errorf("二段加速的怪物施法應快四分之一：%v", got)
	}

	shop := w.npc(t, 50081, p.X, p.Y+1)
	if w.castAtNpc(p, 43, shop); len(shop.ActiveDebuffs) != 0 {
		t.Error("商人沒有狀態計時，不應記下加速")
	}
}

func TestMonsterHastesItself(t *testing.T) {
	w, p, mob := statusWorld(t)
	w.drain()
	if !w.npcAI.executeNpcSelfSkill(mob, 43, 0, 0) || mob.SpeedState() != world.NpcSpeedHaste {
		t.Fatal("怪物應該能對自己施放加速術")
	}
	if !hasOpcodePacket(drainSkillTestPackets(p.Session), packet.S_OPCODE_SPEED) {
		t.Error("沒有通知客戶端")
	}
	if !w.npcAI.executeNpcSelfSkill(mob, 68, 0, 0) || !mob.HasDebuff(68) {
		t.Error("聖結界應該留下標記")
	}
}

func TestManaDrain(t *testing.T) {
	w, p, mob := statusWorld(t)
	const skillID = 39
	mob.MP, mob.MaxMP = 1000, 1000
	p.MP, p.MaxMP, p.Intel = 0, 1000, 18

	w.castAtNpc(p, skillID, mob)
	drained := 1000 - mob.MP
	if drained < 14 || drained > 23 || p.MP != drained { // 5～14 + 18/2
		t.Fatalf("怪物少 %d、玩家多 %d", drained, p.MP)
	}
	if mob.HateList[p.SessionID] < drained {
		t.Errorf("怪物應該記仇：%d", mob.HateList[p.SessionID])
	}
	for range 5 {
		w.castAtNpc(p, skillID, mob)
	}
	if p.MP != 40 || mob.MP > 1000-6*14 {
		t.Errorf("一隻怪物最多給 40 點，但怪物照扣：玩家 %d、怪物 %d", p.MP, mob.MP)
	}
	p.DrainDiceMP, p.DrainSuckingMP = 100, 10
	before := mob.MP
	if applyWeaponDrain(p, mob); p.MP != 40 || mob.MP != before-10 {
		t.Errorf("武器吸魔共用上限：玩家 %d、怪物 %d→%d", p.MP, before, mob.MP)
	}
	mob.ManaDrained = 0
	if applyWeaponDrain(p, mob); p.MP != 50 {
		t.Errorf("武器吸魔應得到 10 點，現在 %d", p.MP)
	}

	mob.ManaDrained, mob.MP, p.MP, mob.EraseImmune = 0, 100, 0, true
	if w.castAtNpc(p, skillID, mob); mob.MP != 100 || p.MP != 0 {
		t.Error("免疫魔法消除的怪物吸不到魔力")
	}
	guard := w.npc(t, 45008, p.X, p.Y+1)
	guard.Impl, guard.MP, guard.EraseImmune = "L1Guard", 100, false
	if w.castAtNpc(p, skillID, guard); guard.MP != 100 {
		t.Error("只有怪物能被吸取魔力")
	}
}

func TestHealingSkillsOnMonsters(t *testing.T) {
	w, p, mob := statusWorld(t)
	for _, tt := range []struct {
		name     string
		undead   int16
		impl     string
		debuff   int32
		min, max int32 // 血量變化
	}{
		{"一般怪物補血", 0, "L1Monster", 0, 1, 5000},
		{"不死系受傷", 1, "L1Monster", 0, -5000, -1},
		{"免疫的不死系", 3, "L1Monster", 0, 0, 0},
		{"守衛不受影響", 0, "L1Guard", 0, 0, 0},
		{"治癒變傷害", 0, "L1Monster", mobSkillHealTurnToDamage, -5000, -1},
	} {
		mob.HP, mob.MaxHP, mob.Impl, mob.ActiveDebuffs = 10000, 20000, tt.impl, nil
		mob.UndeadType = tt.undead
		if tt.debuff != 0 {
			mob.AddDebuff(tt.debuff, 100)
		}
		w.castAtNpc(p, 57, mob)
		if diff := mob.HP - 10000; diff < tt.min || diff > tt.max {
			t.Errorf("%s：血量變化 %d", tt.name, diff)
		}
	}
	mob.UndeadType, mob.ActiveDebuffs, mob.Impl = 0, nil, "L1Monster"
	mob.HP, mob.MaxHP = 99, 100
	if w.castAtNpc(p, 57, mob); mob.HP != 100 {
		t.Errorf("不可超過最大血量：%d", mob.HP)
	}
}

func TestCureSkillsOnMonsters(t *testing.T) {
	w, p, mob := statusWorld(t)
	poison := func() {
		mob.ActiveDebuffs, mob.PoisonDmgAmt, mob.Paralyzed = nil, 0, false
		w.castAtNpc(p, 11, mob)
		w.castAtNpc(p, 33, mob)
		if !mob.HasDebuff(11) || !mob.HasDebuff(33) || mob.PoisonDmgAmt != 5 {
			t.Fatalf("應該中毒並變灰 %v", mob.ActiveDebuffs)
		}
	}
	poison()
	if w.castAtNpc(p, 9, mob); mob.HasDebuff(11) || mob.PoisonDmgAmt != 0 || !mob.HasDebuff(33) {
		t.Error("解毒術只解毒")
	}
	poison()
	if w.castAtNpc(p, 37, mob); len(mob.ActiveDebuffs) != 0 || mob.Paralyzed {
		t.Errorf("聖潔之光應該解掉還沒發作的詛咒 %v", mob.ActiveDebuffs)
	}
	poison()
	mob.ActiveDebuffs[33] = 1
	tickNpcDebuffs(mob, w.deps.World, w.deps)
	if !mob.Paralyzed || !mob.HasDebuff(4001) {
		t.Fatal("詛咒應該發作")
	}
	if w.castAtNpc(p, 33, mob); mob.HasDebuff(33) {
		t.Error("麻痺中不會再中一次詛咒")
	}
	if w.castAtNpc(p, 37, mob); mob.Paralyzed || mob.HasDebuff(4001) {
		t.Error("聖潔之光應該解除麻痺")
	}
}

// 中了黑闇之影的怪物追不到兩格以外的目標，貼身時照打。
func TestDarknessStopsChase(t *testing.T) {
	w, p, _ := statusWorld(t)
	target := &world.PlayerInfo{SessionID: p.SessionID, X: 105, Y: 100}
	for _, tt := range []struct {
		name   string
		debuff bool
		x      int32
		lost   bool
	}{{"沒有中咒", false, 105, false}, {"貼身", true, 101, false}, {"兩格外", true, 102, true}} {
		npc := &world.NpcInfo{X: 100, Y: 100, AggroTarget: p.SessionID, HateList: map[uint64]int32{p.SessionID: 9}}
		if tt.debuff {
			npc.AddDebuff(skillDarkness, 10)
		}
		target.X = tt.x
		if got := darknessBlocksChase(npc, target); got != tt.lost || (npc.AggroTarget == 0) != tt.lost || (len(npc.HateList) == 0) != tt.lost {
			t.Errorf("%s：放棄=%v 目標=%d 仇恨=%v", tt.name, got, npc.AggroTarget, npc.HateList)
		}
	}

	for _, impl := range []int32{45008, 70549} { // 怪物、守衛
		mob := w.npc(t, impl, p.X+6, p.Y)
		mob.Agro, mob.Ranged, mob.Behavior = false, 1, world.NpcBehavior{}
		chase := func() bool {
			w.deps.World.UpdateNpcPosition(mob.ID, p.X+6, p.Y, 0)
			mob.MoveTimer, mob.AttackTimer, mob.AggroTarget = 0, 0, p.SessionID
			mob.HateList = map[uint64]int32{p.SessionID: 100}
			x, y := mob.X, mob.Y
			w.npcAI.Update(200 * time.Millisecond)
			return chebyshev32(mob.X, mob.Y, p.X, p.Y) < chebyshev32(x, y, p.X, p.Y)
		}
		if !chase() {
			t.Fatalf("%s 平常應該會追", mob.Impl)
		}
		mob.AddDebuff(skillDarkness, 100)
		if chase() || mob.AggroTarget != 0 {
			t.Errorf("%s 中了黑闇之影還在追", mob.Impl)
		}
		w.deps.World.RemoveNpc(mob.ID)
	}
}

func TestDetectionRevealsBuriedMonsters(t *testing.T) {
	w, p, mob := statusWorld(t)
	for _, skillID := range []int32{13, 72} {
		hp := mob.HP
		setNpcHidden(mob, world.NpcHiddenSink, 0)
		if w.skill.executeSelfSkill(p.Session, p, w.deps.Skills.Get(skillID)); mob.HiddenStatus != world.NpcHiddenNone || mob.HP != hp {
			t.Errorf("技能 %d：狀態 %d、血量 %d→%d", skillID, mob.HiddenStatus, hp, mob.HP)
		}
		w.drain()
	}
}

func TestDetectingWeaknessNeedsOne(t *testing.T) {
	w, p, mob := statusWorld(t)
	for _, tt := range []struct {
		impl string
		weak int16
		none bool
	}{{"L1Monster", 0, true}, {"L1Guard", weakElementalFire, true}, {"L1Monster", weakElementalFire, false}} {
		mob.Impl, mob.WeakAttr = tt.impl, tt.weak
		packets := w.castAtNpc(p, 23, mob)
		if got := hasServerMessage(packets, 79); got != tt.none {
			t.Errorf("%s 弱點 %d：沒有反應的訊息=%v", tt.impl, tt.weak, got)
		}
	}
}

// 挨了狀態技能會醒來並解除魔法消除，不論有沒有成功。
func TestStatusSkillWakesMonster(t *testing.T) {
	w, p, mob := statusWorld(t)
	p.AccessLevel, p.Level, mob.Level, mob.MR = 0, 1, 99, 200
	roll := func(skillID int32) bool {
		mob.ActiveDebuffs = nil
		mob.Sleeped = true
		mob.AddDebuff(66, 100)
		mob.AddDebuff(153, 100)
		return w.skill.rollNpcStatus(p, mob, w.deps.Skills.Get(skillID))
	}
	if roll(47) || mob.Sleeped || mob.HasDebuff(66) || mob.HasDebuff(153) {
		t.Errorf("弱化術失敗也要叫醒怪物 %v", mob.ActiveDebuffs)
	}
	if roll(66) || !mob.Sleeped || mob.HasDebuff(153) {
		t.Error("沉睡之霧不會叫醒怪物")
	}
	if roll(153) || mob.Sleeped || !mob.HasDebuff(153) {
		t.Error("魔法消除不會解除自己")
	}

	p.AccessLevel = gmAccessLevel
	mob.ActiveDebuffs = nil
	mob.AddDebuff(npcEarthBindSkillID, 100)
	if roll := w.skill.rollNpcStatus(p, mob, w.deps.Skills.Get(47)); roll {
		t.Error("大地屏障中的怪物不受影響")
	}
	mob.ActiveDebuffs = nil
	mob.AddDebuff(153, 100)
	mob.HP, mob.MaxHP = 99999, 99999
	if w.skill.executeAttackSkill(p.Session, p, w.deps.Skills.Get(4), mob.ID); mob.HasDebuff(153) {
		t.Error("攻擊魔法應該解除魔法消除")
	}
}

func TestCancellationChangesSpecialNpcs(t *testing.T) {
	w, p, _ := statusWorld(t)
	unicorn := w.npc(t, npcUnicorn, p.X, p.Y+1)
	born := unicorn.GfxID
	loot := func() (items int) {
		for range 300 {
			w.deps.ItemUse.GiveDrops(p, unicorn)
			items += len(p.Inv.Items)
			p.Inv = world.NewInventory()
			w.drain()
		}
		return items
	}
	if loot() != 0 {
		t.Error("還沒中魔法相消術的獨角獸不應掉寶")
	}
	unicorn.HP = 1
	packets := w.castAtNpc(p, 44, unicorn)
	if unicorn.GfxID != gfxDarkUnicorn || unicorn.NameID != nameDarkUnicorn || unicorn.HP != unicorn.MaxHP {
		t.Fatalf("獨角獸應該變身並補滿血 %+v", unicorn)
	}
	if !hasOpcodePacket(packets, packet.S_OPCODE_POLY) || !hasOpcodePacket(packets, packet.S_OPCODE_CHANGENAME) {
		t.Error("沒有通知客戶端換外型")
	}
	if loot() == 0 {
		t.Error("變身後的獨角獸應該掉寶")
	}
	if w.castAtNpc(p, 44, unicorn); unicorn.GfxID != born || unicorn.NameID != "$2488" {
		t.Errorf("再施放一次應該變回來：%d %s", unicorn.GfxID, unicorn.NameID)
	}

	// 變身的樣子不會帶到下一次重生
	w.castAtNpc(p, 44, unicorn)
	unicorn.HP, unicorn.Dead = 0, true
	w.deps.World.NpcDied(unicorn)
	unicorn.DeleteTimer, unicorn.RespawnTimer = 0, 1
	NewNpcRespawnSystem(w.deps.World, w.deps.MapData, w.deps).Update(200 * time.Millisecond)
	if unicorn.Dead || unicorn.GfxID != born || unicorn.NameID != w.deps.Npcs.Get(npcUnicorn).NameID {
		t.Errorf("重生要恢復原本的樣子：%d %s", unicorn.GfxID, unicorn.NameID)
	}

	for npcID, want := range map[int32]npcLook{71092: {gfx: 1314}, 81209: {gfx: 4310}, 81352: {gfx: 148, name: "$6068"}} {
		npc := w.npc(t, npcID, p.X-1, p.Y)
		if want.name == "" {
			want.name = npc.NameID
		}
		for range 2 { // 變不回來
			w.castAtNpc(p, 44, npc)
			if npc.GfxID != want.gfx || npc.NameID != want.name {
				t.Errorf("NPC %d：%d %s", npcID, npc.GfxID, npc.NameID)
			}
		}
		w.deps.World.RemoveNpc(npc.ID)
	}

	// 中了變形術的獨角獸先解除變形
	applyShapeChangeToNpc(unicorn, 95, 60)
	if w.castAtNpc(p, 44, unicorn); unicorn.GfxID != born || unicorn.PolyOriginalGfxID != 0 {
		t.Errorf("應該先解除變形術：%d", unicorn.GfxID)
	}
	unicorn.NpcID = 1 // 模板裡沒有的 NPC
	cancelledLooks[1] = cancelledLooks[npcUnicorn]
	t.Cleanup(func() { delete(cancelledLooks, 1) })
	if !w.skill.changeCancelledLook(unicorn, nil) || unicorn.GfxID != born {
		t.Error("沒有模板就不換外型")
	}
}

// 弱化屬性降低的抗性，不論怎麼結束都只能還原一次。
func TestElementalFallDownRestoresOnce(t *testing.T) {
	w, p, mob := statusWorld(t)
	p.ElfAttr = 2
	tmpl := w.deps.Npcs.Get(mob.NpcID)
	respawns := NewNpcRespawnSystem(w.deps.World, w.deps.MapData, w.deps)
	for name, finish := range map[string]func(){
		"到期": func() {
			mob.ActiveDebuffs[skillElementalFallDown] = 1
			tickNpcDebuffs(mob, w.deps.World, w.deps)
		},
		"相消術": func() { w.castAtNpc(p, 44, mob) },
		"復活": func() {
			mob.Dead = true
			w.skill.resurrectNpcWithHP(mob, 10)
		},
		"重生": func() {
			mob.WeaponBroken, mob.ManaDrained = true, 40
			mob.HP, mob.Dead = 0, true
			w.deps.World.NpcDied(mob)
			mob.DeleteTimer, mob.RespawnTimer = 0, 1
			respawns.Update(200 * time.Millisecond)
			if mob.WeaponBroken || mob.ManaDrained != 0 {
				t.Error("重生後不應留著壞物術與吸魔紀錄")
			}
		},
		"變身成別的怪物": func() {
			mob.Behavior.TransformID = mob.NpcID
			transformNpc(mob, nil, w.deps)
			mob.AddDebuff(skillElementalFallDown, 1)
			tickNpcDebuffs(mob, w.deps.World, w.deps)
		},
	} {
		w.deps.World.UpdateNpcPosition(mob.ID, p.X+1, p.Y, 0)
		if w.castAtNpc(p, skillElementalFallDown, mob); mob.FireRes == tmpl.FireRes {
			t.Fatalf("%s：火屬性抗性應該降低", name)
		}
		if finish(); mob.FireRes != tmpl.FireRes || mob.ElementalFallDownAttr != 0 || mob.HasDebuff(skillElementalFallDown) {
			t.Errorf("%s：火屬性抗性 %d，應為 %d", name, mob.FireRes, tmpl.FireRes)
		}
	}
	p.ElfAttr = 0
	if w.castAtNpc(p, skillElementalFallDown, mob); mob.HasDebuff(skillElementalFallDown) {
		t.Error("沒有屬性的精靈不能施放")
	}
}

// 對已經死亡的怪物施放詛咒，不能落到施法者自己身上。
func TestCurseOnMissingTargetSparesCaster(t *testing.T) {
	w, p, mob := statusWorld(t)
	mob.Dead = true
	for _, skill := range w.deps.Skills.All() {
		if skill.Target != "buff" || skill.Type&(skillTypeProbability|skillTypeCurse) == 0 {
			continue
		}
		p.AddBuff(&world.ActiveBuff{SkillID: 26, TicksLeft: 100})
		w.castAtNpc(p, skill.SkillID, mob)
		if len(p.ActiveBuffs) != 1 || !p.HasBuff(26) || p.Sleeped || p.Paralyzed {
			t.Errorf("%d %s 落到施法者身上", skill.SkillID, skill.Name)
			resetPlayer(p, 1)
		}
	}
}

// 商人、傳送師的血量本來就是 0，攻擊魔法掃到不能當成打倒。
func TestAttackSkillsDoNotKillTownNpcs(t *testing.T) {
	w, p, mob := statusWorld(t)
	shop := w.npc(t, 50081, p.X, p.Y+1)
	if shop.HP != 0 {
		t.Fatal("測試需要血量為 0 的商人")
	}
	other := w.player(t, 2, "乙")
	other.MapID, other.ShowID = p.MapID, p.ShowID
	w.deps.World.UpdatePosition(other.SessionID, p.X, p.Y+2, p.MapID, 0)
	mob.MaxHP = 1 << 30
	for _, skill := range w.deps.Skills.All() {
		if skill.Type != 64 || skill.SkillID > 220 {
			continue
		}
		mob.HP, p.HP, p.MP, other.HP = mob.MaxHP, p.MaxHP, p.MaxMP, 1000
		if skill.Target != "attack" {
			w.skill.executeSelfSkill(p.Session, p, skill)
		} else {
			w.skill.executeAttackSkill(p.Session, p, skill, mob.ID)
			w.skill.executeAttackSkill(p.Session, p, skill, other.CharID)
			w.drain()
			for range 30 { // 屠宰者等技能有機率留下暈眩
				w.skill.executeAttackSkill(p.Session, p, skill, shop.ID)
				w.drain()
			}
		}
		if w.drain(); shop.Dead || shop.Paralyzed || len(shop.ActiveDebuffs) != 0 {
			t.Errorf("%d %s：商人死亡=%v 狀態=%v", skill.SkillID, skill.Name, shop.Dead, shop.ActiveDebuffs)
			shop.Dead, shop.Paralyzed, shop.ActiveDebuffs = false, false, nil
		}
	}
	processWeaponSkillAoEFrom(p, p.X, p.Y, p.MapID, mob, 100, 5, 0, nil, w.deps)
	if shop.Dead {
		t.Error("武器的範圍效果不應打死商人")
	}
	wand := &world.InvItem{ChargeCount: 5}
	NewItemUseSystem(w.deps).useLightningWand(p.Session, p, wand, shop.ID, int16(shop.X), int16(shop.Y))
	if shop.Dead {
		t.Error("烏木魔杖不應打死商人")
	}
	ground := NewGroundEffectSystem(w.deps.World, w.deps)
	for _, kind := range []world.GroundEffectType{world.GroundEffectFireWall, world.GroundEffectCubeIgnition, world.GroundEffectCubeBalance, world.GroundEffectCubeQuake} {
		w.deps.World.AddGroundEffect(&world.GroundEffect{
			ID: world.NextNpcID(), Type: kind, X: shop.X, Y: shop.Y, MapID: shop.MapID,
			OwnerCharID: p.CharID, OwnerSession: p.SessionID, OwnerIntel: 50, TicksLeft: 200,
		})
	}
	mob.HP, mob.ActiveDebuffs = mob.MaxHP, nil // 前面的冰系技能會讓怪物凍結無敵
	for range 60 {
		ground.Update(200 * time.Millisecond)
		w.drain()
	}
	if shop.Dead || shop.Paralyzed || mob.HP == mob.MaxHP {
		t.Errorf("火牢與立方只該傷害怪物：商人死亡=%v 怪物少了 %d", shop.Dead, mob.MaxHP-mob.HP)
	}
	for _, impl := range []string{"L1Monster", "L1Guard", "L1Guardian", "L1Scarecrow", "L1Tower", "L1Door", "L1Catapult"} {
		if npcNeverHurt(&world.NpcInfo{Impl: impl}) {
			t.Errorf("%s 應該會受傷", impl)
		}
	}
}
