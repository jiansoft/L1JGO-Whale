package system

// 玩家之間的攻擊魔法與有害狀態：安全區、攻城戰、距離、隔牆與成功率。施法一律送客戶端的封包。

import (
	"fmt"
	"maps"
	"slices"
	"testing"
	"time"

	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/net/packet"
	"github.com/l1jgo/server/internal/world"
)

// duel 是城外空地上的施法者與目標，附近 22 格都沒有牆。
type duel struct {
	*fullWorld
	caster, target *world.PlayerInfo
}

const (
	duelX int32 = 33100
	duelY int32 = 32700
)

func newDuel(t *testing.T) *duel {
	t.Helper()
	w := newFullWorld(t)
	d := &duel{fullWorld: w, caster: w.player(t, 1, "甲"), target: w.player(t, 2, "乙")}
	d.place(d.caster, duelX, duelY)
	d.place(d.target, duelX+1, duelY)
	return d
}

func (w *fullWorld) place(p *world.PlayerInfo, x, y int32) {
	w.deps.World.UpdatePosition(p.SessionID, x, y, sweepMap, 0)
}

// refresh 把兩個人恢復原狀：施法者會所有的魔法、材料充足、拿雙手劍，目標拿單手劍。
func (d *duel) refresh(t *testing.T) {
	t.Helper()
	d.arm(t, d.caster)
	resetPlayer(d.target, 1)
	d.target.HP, d.target.MaxHP = 5000, 5000
	wield(t, d.deps, d.target, 35)
}

// arm 讓玩家會所有的魔法，並給他施法材料與雙手劍。
func (w *fullWorld) arm(t *testing.T, p *world.PlayerInfo) {
	t.Helper()
	resetPlayer(p, classWizard)
	p.Level, p.Intel, p.SP, p.HitMod, p.ElfAttr, p.CurrentWeapon = 90, 45, 40, 40, 1, 50
	p.HP, p.MaxHP = 900, 1000
	for skillID := range int32(239) {
		p.KnownSpells = append(p.KnownSpells, skillID+1)
	}
	for _, itemID := range []int32{40318, 40319, 40320, 40321} {
		give(t, w.deps, p, itemID, 10)
	}
	wield(t, w.deps, p, testTwoHandSword)
}

// cast 送出客戶端的施法封包，回傳施法者收到的封包。
func (w *fullWorld) cast(p *world.PlayerInfo, skillID, targetID int32) [][]byte {
	w.drain()
	p.SkillDelayUntil = time.Time{}
	b := packet.NewWriterWithOpcode(0)
	b.WriteC(byte((skillID - 1) / 8))
	b.WriteC(byte((skillID - 1) % 8))
	b.WriteD(targetID)
	b.WriteH(0)
	b.WriteH(0)
	handler.HandleUseSpell(p.Session, packet.NewReader(b.RawBytes()), w.deps)
	w.skill.Update(200 * time.Millisecond)
	return drainSkillTestPackets(p.Session)
}

// condition 是攻擊魔法與詛咒會改變的狀態。
func condition(p *world.PlayerInfo) string {
	durability := int8(0)
	if weapon := p.Equip.Weapon(); weapon != nil {
		durability = weapon.Durability
	}
	return fmt.Sprint(p.HP, p.MP, slices.Sorted(maps.Keys(p.ActiveBuffs)), p.Paralyzed, p.Sleeped, p.Silenced,
		p.MoveSpeed, p.PoisonType, p.CurseType, durability)
}

// hostileReach 是每一個會傷害玩家的技能打得到的距離：技能資料的距離多 2 格，18 代表整個畫面。
var hostileReach = map[int32]int32{
	4: 12, 6: 12, 7: 12, 10: 5, 11: 5, 15: 12, 16: 12, 17: 8, 20: 5, 22: 8, 25: 8, 27: 6, 28: 6, 29: 18, 30: 10, 33: 3,
	34: 8, 38: 8, 39: 6, 40: 5, 44: 18, 45: 10, 46: 5, 47: 5, 50: 8, 56: 5, 64: 5, 65: 12, 66: 12, 71: 5, 74: 12, 76: 18, 77: 12,
	87: 1, 103: 5, 108: 3, 133: 18, 152: 12, 153: 18, 157: 18, 167: 10, 173: 5, 174: 18, 183: 5, 184: 12, 187: 4, 188: 5,
	192: 10, 193: 7, 194: 12, 202: 6, 203: 12, 207: 5, 208: 3, 212: 5, 213: 5, 217: 7, 218: 4,
}

func TestHostileSpellsReachAndSafetyZone(t *testing.T) {
	d := newDuel(t)
	fixStatusRoll(t, 0)
	for _, skill := range d.deps.Skills.All() {
		if _, ok := hostileReach[skill.SkillID]; !ok && skill.SkillID < 240 && skill.Target == "attack" &&
			!slices.Contains([]int32{skillTurnUndead, 58, 132}, skill.SkillID) { // 起死回生術對玩家無效，火牢指定地面，三重矢要拿弓
			t.Errorf("攻擊魔法 %d %s 沒有測到", skill.SkillID, skill.Name)
		}
	}

	// affects 回報施法幾次之內有沒有改變目標；會心一擊之類的物理技能會落空，打五次
	affects := func(skillID int32) bool {
		t.Helper()
		for range 5 {
			d.refresh(t)
			d.target.AddBuff(&world.ActiveBuff{SkillID: 26, TicksLeft: 1000}) // 魔法相消術要有東西可以解除
			before := condition(d.target)
			if d.cast(d.caster, skillID, d.target.CharID); condition(d.target) != before {
				return true
			}
		}
		return false
	}
	for _, skillID := range slices.Sorted(maps.Keys(hostileReach)) {
		reach, name := hostileReach[skillID], d.deps.Skills.Get(skillID).Name
		d.place(d.caster, duelX, duelY)
		if d.place(d.target, duelX+reach, duelY); !affects(skillID) {
			t.Errorf("%d %s：%d 格應打得到", skillID, name, reach)
		}
		if d.place(d.target, duelX+reach+1, duelY); affects(skillID) {
			t.Errorf("%d %s：%d 格不應打得到", skillID, name, reach+1)
		}
		if d.place(d.target, duelX+1, duelY); d.target.PinkName {
			t.Fatal("測試前提：目標沒有動手，不應是粉名")
		}

		edge := safetyEdge(t, d.deps.MapData)
		for where, spots := range map[string][2][2]int32{
			"雙方都在安全區": {{sweepX, sweepY}, {sweepX + 1, sweepY}},
			"施法者在安全區": {edge[0], edge[1]},
			"目標在安全區":  {edge[1], edge[0]},
		} {
			d.place(d.caster, spots[0][0], spots[0][1])
			d.place(d.target, spots[1][0], spots[1][1])
			if affects(skillID) {
				t.Errorf("%d %s：%s仍有效", skillID, name, where)
			}
			if d.caster.PinkName {
				t.Errorf("%d %s：%s不應變粉名", skillID, name, where)
			}
		}
	}
}

// safetyEdge 找出安全區邊界上相鄰的兩格：第一格在安全區內，第二格在外面。
func safetyEdge(t *testing.T, maps *data.MapDataTable) [2][2]int32 {
	t.Helper()
	for y := sweepY; y < sweepY+300; y++ {
		if maps.IsSafetyZone(sweepMap, sweepX, y) && !maps.IsSafetyZone(sweepMap, sweepX, y+1) &&
			maps.HasLineOfSight(sweepMap, sweepX, y, sweepX, y+1) {
			return [2][2]int32{{sweepX, y}, {sweepX, y + 1}}
		}
	}
	t.Fatal("找不到安全區邊界")
	return [2][2]int32{}
}

// 中間有牆時打不到人，除了會穿牆的魔法。
func TestHostileSpellsBlockedByWalls(t *testing.T) {
	d := newDuel(t)
	fixStatusRoll(t, 0)
	const x, y int32 = 33159, 32700 // 右邊一格是牆
	if maps := d.deps.MapData; maps.HasLineOfSight(sweepMap, x, y, x+2, y) || !maps.IsNormalZone(sweepMap, x, y) || !maps.IsNormalZone(sweepMap, x+2, y) {
		t.Fatal("測試前提：兩人都在一般區域，中間有牆")
	}
	d.place(d.caster, x, y)
	d.place(d.target, x+2, y)
	for _, skillID := range slices.Sorted(maps.Keys(hostileReach)) {
		skill := d.deps.Skills.Get(skillID)
		if hostileReach[skillID] < 2 {
			continue // 衝擊之暈只能打旁邊的人
		}
		d.refresh(t)
		d.target.AddBuff(&world.ActiveBuff{SkillID: 26, TicksLeft: 1000})
		before := condition(d.target)
		packets := d.cast(d.caster, skillID, d.target.CharID)
		if hit := condition(d.target) != before; hit != skill.Through {
			t.Errorf("%d %s：隔牆打中=%v，穿牆=%v", skillID, skill.Name, hit, skill.Through)
		} else if !hit && !hasServerMessage(packets, skillMsgCastFail) {
			t.Errorf("%d %s：隔牆應告訴施法者失敗", skillID, skill.Name)
		}
	}
}

// 對玩家的平均成功率（%）：52 級、智力 18 的人對 52 級的人施放。
func TestPlayerStatusChance(t *testing.T) {
	skills := newFullWorld(t).deps.Skills
	average := func(caster, target *world.PlayerInfo, skillID int32) float64 {
		const n = 20000
		sum := 0
		for range n {
			sum += max(0, playerStatusChance(caster, target, skills.Get(skillID)))
		}
		return float64(sum) / n
	}
	const (
		knight, elf, dragonKnight, illusionist int16 = 1, 2, 5, 6
	)
	for _, tt := range []struct {
		class      int16
		skillID    int32
		mr10, mr60 float64
	}{
		{classWizard, 29, 79, 31}, {classWizard, 47, 79, 31}, {classWizard, 39, 79, 31}, {classWizard, 20, 74, 24}, {classWizard, 44, 74, 24},
		{classWizard, 56, 67, 17}, {classWizard, 64, 67, 17}, {classWizard, 66, 53, 5}, {classWizard, 50, 60, 11},
		{elf, 152, 33, 33}, {elf, 153, 33, 33}, {elf, 157, 33, 33}, {elf, 161, 33, 33}, {elf, 167, 33, 33}, {elf, 173, 33, 33}, {elf, 174, 33, 33},
		{dragonKnight, 183, 90, 87}, {dragonKnight, 188, 90, 87}, {dragonKnight, 193, 90, 87}, {dragonKnight, 192, 67, 19},
		{illusionist, 212, 88, 62}, {illusionist, 217, 88, 62}, {knight, 87, 50, 50},
	} {
		caster := &world.PlayerInfo{ClassType: tt.class, Level: 52, Intel: 18}
		for mr, want := range map[int16]float64{10: tt.mr10, 60: tt.mr60} {
			if got := average(caster, &world.PlayerInfo{Level: 52, MR: mr}, tt.skillID); got < want-1.5 || got > want+1.5 {
				t.Errorf("%s 對抗魔 %d：成功率 %.1f%%，應約 %.0f%%", skills.Get(tt.skillID).Name, mr, got, want)
			}
		}
	}
}

// 詛咒失敗時目標沒事，施法者仍有動作並看到失敗；魔法相消術對同盟與隊友不用擲骰，在城裡也有效。
func TestStatusFailureAndFriendlyCancel(t *testing.T) {
	d := newDuel(t)
	fixStatusRoll(t, 99)
	d.refresh(t)
	before := condition(d.target)
	packets := d.cast(d.caster, 29, d.target.CharID)
	if condition(d.target) != before || !hasServerMessage(packets, skillMsgCastFail) || !hasActionGfxPacket(packets, d.caster.CharID, 19) {
		t.Error("沒有成功的緩速術：目標不受影響，施法者有動作並收到失敗訊息")
	}
	if d.cast(d.caster, skillFogOfSleep, d.target.CharID); d.target.Sleeped {
		t.Error("沒有成功的沉睡之霧不應睡著")
	}

	d.place(d.caster, sweepX, sweepY)
	d.place(d.target, sweepX+1, sweepY)
	for _, tt := range []struct {
		name     string
		befriend func()
		want     bool
	}{
		{"陌生人", func() {}, false},
		{"同血盟", func() { d.caster.ClanID, d.target.ClanID = 7, 7 }, true},
		{"隊友", func() { d.deps.World.Parties.CreateParty(d.caster.CharID, d.target.CharID, world.PartyTypeNormal) }, true},
	} {
		d.refresh(t)
		d.caster.ClanID, d.target.ClanID = 0, 0
		tt.befriend()
		d.target.AddBuff(&world.ActiveBuff{SkillID: 26, TicksLeft: 1000})
		d.cast(d.caster, skillCancelMagic, d.target.CharID)
		if cleared := !d.target.HasBuff(26); cleared != tt.want || d.caster.PinkName {
			t.Errorf("在城裡相消%s的狀態：解除=%v 粉名=%v", tt.name, cleared, d.caster.PinkName)
		}
	}
}

// 被凍住或包在大地屏障裡的人不能動，也打不到；絕對屏障只擋一部分的詛咒。
func TestEncasedAndBarrieredPlayers(t *testing.T) {
	d := newDuel(t)
	fixStatusRoll(t, 0)
	for _, skillID := range []int32{npcIceLanceSkillID, npcFreezingBlizzardID, skillFreezingBreath, npcEarthBindSkillID} {
		d.refresh(t)
		d.target.AddBuff(&world.ActiveBuff{SkillID: skillID, TicksLeft: 100})
		hp, mp := d.target.HP, d.target.MP
		for _, spell := range []int32{4, 187, skillMindBreak, skillJoyOfPain, npcIceLanceSkillID} {
			d.cast(d.caster, spell, d.target.CharID)
		}
		for range 20 {
			d.deps.PvP.HandlePvPAttack(d.caster, d.target)
			d.drain()
		}
		if d.target.HP != hp || d.target.MP != mp {
			t.Errorf("狀態 %d 中不應受傷：HP %d MP %d", skillID, d.target.HP, d.target.MP)
		}
	}

	for skillID, works := range map[int32]bool{29: true, 47: true, 20: true, 33: false, skillShockStun: false, 212: false, 183: false, 4: false} {
		d.refresh(t)
		d.target.AbsoluteBarrier = true
		before := condition(d.target)
		d.cast(d.caster, skillID, d.target.CharID)
		if got := condition(d.target) != before; got != works {
			t.Errorf("絕對屏障中的人中 %d：%v，應為 %v", skillID, got, works)
		}
	}

	// GM 隱身時不是目標
	d.refresh(t)
	d.target.AccessLevel, d.target.Invisible = gmAccessLevel, true
	before := condition(d.target)
	for _, skillID := range []int32{4, 29} {
		if d.cast(d.caster, skillID, d.target.CharID); condition(d.target) != before {
			t.Errorf("隱身的 GM 不應中 %d", skillID)
		}
	}
}

// 冰矛圍籬把人凍住：秒數照技能資料，時間到才能動，期間不會再被凍一次。
func TestIceLanceFreezesPlayer(t *testing.T) {
	d := newDuel(t)
	fixStatusRoll(t, 0)
	d.refresh(t)
	d.cast(d.caster, npcIceLanceSkillID, d.target.CharID)
	buff := d.target.GetBuff(npcIceLanceSkillID)
	if want := d.deps.Skills.Get(npcIceLanceSkillID).BuffDuration * statusTicksPerSec; buff == nil || buff.TicksLeft != want || !d.target.Paralyzed {
		t.Fatalf("冰矛圍籬應凍住目標 %d ticks：%+v", want, buff)
	}
	buff.TicksLeft = 1
	d.skill.tickPlayerBuffs(d.target)
	if d.target.Paralyzed || d.target.HasBuff(npcIceLanceSkillID) {
		t.Error("時間到應恢復行動")
	}

	fixStatusRoll(t, 99)
	if d.cast(d.caster, npcIceLanceSkillID, d.target.CharID); d.target.Paralyzed {
		t.Error("沒有擲中就不會凍住")
	}
}

// 攻城戰時，以自己為中心的範圍魔法會波及敵對血盟的人與寵物；其他人、其他地方都不會。
func TestSelfAreaSpellsHitWarFoesInSiegeArea(t *testing.T) {
	const blizzard = 80
	s := newSiege(t)
	fixStatusRoll(t, 99)
	bystander, mate := s.player(t, 3, "路人"), s.player(t, 4, "盟友")
	s.arm(t, s.attacker)
	s.attacker.ClassType, s.attacker.ClanRank = 0, world.ClanRankPrince
	s.attacker.ClanID, s.attacker.ClanName, s.keeper.ClanName = s.red.ClanID, s.red.ClanName, s.blue.ClanName
	mate.ClanID, mate.ClanName = s.red.ClanID, s.red.ClanName
	pet := &world.PetInfo{ID: world.NextNpcID(), OwnerCharID: s.keeper.CharID, NpcID: highWolf, Level: 30, HP: 3000, MaxHP: 3000, MapID: sweepMap}
	s.deps.World.AddPet(pet)

	// hurt 回報施放一次之後哪些人受傷
	hurt := func(skillID, x, y int32) map[string]bool {
		people := map[string]*world.PlayerInfo{"敵盟": s.keeper, "路人": bystander, "盟友": mate}
		s.place(s.attacker, x, y)
		for i, name := range []string{"敵盟", "路人", "盟友"} {
			s.place(people[name], x+int32(i)-1, y+1)
			people[name].HP, people[name].MaxHP = 3000, 3000
		}
		s.deps.World.UpdatePetPosition(pet.ID, x+1, y-1, 0)
		pet.HP = pet.MaxHP
		s.attacker.MP = s.attacker.MaxMP
		for _, id := range []int32{40318, 40319, 40320, 40321} {
			give(t, s.deps, s.attacker, id, 5)
		}
		s.cast(s.attacker, skillID, 0)
		got := map[string]bool{"寵物": pet.HP < pet.MaxHP}
		for name, p := range people {
			got[name] = p.HP < p.MaxHP
		}
		return got
	}
	siegeX, siegeY := int32(33100), int32(32760) // 肯特城外、攻城戰的範圍內
	if s.deps.Castles.GetCastleIDByArea(siegeX, siegeY, sweepMap) != 1 || s.deps.MapData.IsSafetyZone(sweepMap, siegeX, siegeY) {
		t.Fatal("測試前提：地點要在攻城戰範圍，而且不是安全區")
	}
	nobody := map[string]bool{"敵盟": false, "路人": false, "盟友": false, "寵物": false}
	for _, skillID := range []int32{blizzard, skillCounterDetection} {
		if got := hurt(skillID, siegeX, siegeY); !maps.Equal(got, nobody) {
			t.Errorf("沒有宣戰時 %d 傷到人：%v", skillID, got)
		}
	}
	s.info.IsWar = true
	s.war.DeclareWar(s.attacker.Session, s.attacker, s.blue.ClanName)
	if !s.war.IsWar(s.red.ClanName, s.blue.ClanName) {
		t.Fatal("測試前提：應已交戰")
	}
	if got, want := hurt(blizzard, siegeX, siegeY), map[string]bool{"敵盟": true, "路人": false, "盟友": false, "寵物": true}; !maps.Equal(got, want) {
		t.Errorf("攻城戰中的冰雪颶風：%v，應為 %v", got, want)
	}
	if got, want := hurt(skillCounterDetection, siegeX, siegeY), map[string]bool{"敵盟": true, "路人": false, "盟友": false, "寵物": false}; !maps.Equal(got, want) {
		t.Errorf("攻城戰中的強力無所遁形術：%v，應為 %v", got, want)
	}
	if got := hurt(blizzard, duelX, duelY); s.deps.Castles.GetCastleIDByArea(duelX, duelY, sweepMap) != 0 || !maps.Equal(got, nobody) {
		t.Errorf("攻城戰範圍外不應波及：%v", got)
	}
	if got := hurt(blizzard, sweepX, sweepY); !maps.Equal(got, nobody) {
		t.Errorf("安全區內不應波及：%v", got)
	}
}

// 強力無所遁形術會燒傷躲起來的人並讓他現形；無所遁形術只現形；安全區內不受傷。
func TestCounterDetectionBurnsHiddenPlayers(t *testing.T) {
	d := newDuel(t)
	for _, tt := range []struct {
		name        string
		skillID     int32
		hidden      bool
		town, burns bool
	}{
		{"躲在旁邊的人", skillCounterDetection, true, false, true},
		{"沒有隱身的人", skillCounterDetection, false, false, false},
		{"安全區裡躲著的人", skillCounterDetection, true, true, false},
		{"無所遁形術", 13, true, false, false},
	} {
		d.refresh(t)
		x, y := duelX, duelY
		if tt.town {
			x, y = sweepX, sweepY
		}
		d.place(d.caster, x, y)
		d.place(d.target, x+2, y)
		if tt.hidden {
			d.target.Invisible = true
			d.target.AddBuff(&world.ActiveBuff{SkillID: 60, TicksLeft: 1000, SetInvisible: true})
		}
		d.cast(d.caster, tt.skillID, 0)
		if got := d.target.HP < d.target.MaxHP; got != tt.burns || d.target.Invisible || d.target.HasBuff(60) {
			t.Errorf("%s：受傷=%v 仍隱身=%v", tt.name, got, d.target.Invisible)
		}
	}
}

// 體力回復術補同血盟的人與自己的寵物、召喚獸，不補自己；全部治癒術補自己與隊友。
func TestAreaHeals(t *testing.T) {
	d := newDuel(t)
	mate, pal := d.player(t, 3, "盟友"), d.player(t, 4, "隊友")
	own := &world.PetInfo{ID: world.NextNpcID(), OwnerCharID: d.caster.CharID, NpcID: highWolf, Level: 30, MaxHP: 3000, X: duelX, Y: duelY + 1, MapID: sweepMap}
	other := &world.PetInfo{ID: world.NextNpcID(), OwnerCharID: mate.CharID, NpcID: highWolf, Level: 30, MaxHP: 3000, X: duelX, Y: duelY + 2, MapID: sweepMap}
	d.deps.World.AddPet(own)
	d.deps.World.AddPet(other)
	for skillID, want := range map[int32]string{
		skillHealAll: "自己=false 盟友=true 隊友=false 陌生人=false 寵物=true 別人的寵物=false",
		164:          "自己=true 盟友=false 隊友=true 陌生人=false 寵物=false 別人的寵物=false",
	} {
		d.refresh(t)
		d.caster.ClanID, mate.ClanID = 7, 7
		if d.deps.World.Parties.GetParty(d.caster.CharID) == nil {
			d.deps.World.Parties.CreateParty(d.caster.CharID, pal.CharID, world.PartyTypeNormal)
		}
		d.place(mate, duelX+1, duelY+1)
		d.place(pal, duelX-1, duelY)
		for _, p := range []*world.PlayerInfo{d.caster, mate, pal, d.target} {
			p.HP, p.MaxHP = 500, 5000
		}
		own.HP, other.HP = 500, 500
		d.cast(d.caster, skillID, 0)
		got := fmt.Sprintf("自己=%v 盟友=%v 隊友=%v 陌生人=%v 寵物=%v 別人的寵物=%v",
			d.caster.HP > 500, mate.HP > 500, pal.HP > 500, d.target.HP > 500, own.HP > 500, other.HP > 500)
		if got != want {
			t.Errorf("%s：%s，應為 %s", d.deps.Skills.Get(skillID).Name, got, want)
		}
	}
}
