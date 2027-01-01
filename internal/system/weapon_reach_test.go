package system

// 武器的加成與距離：強化值算在哪裡、近戰構得到多遠；迷魅術與造屍術要看得到怪物。

import (
	"fmt"
	"testing"
	"time"

	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/net/packet"
	"github.com/l1jgo/server/internal/world"
)

// 弓與鐵手甲的強化、命中與暫時加成算在射擊上，其他武器算在近戰上；武器強化不會增加防禦。
func TestWeaponBonusesGoToTheRightAttack(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")
	equip := NewEquipSystem(w.deps)
	type bonus struct{ hit, dmg, bowHit, bowDmg, ac int16 }
	wear := func(itemID int32, enchant int8, byMagic int16) bonus {
		resetPlayer(p, 1)
		if itemID != 0 {
			item := give(t, w.deps, p, itemID, 1)
			item.Equipped, item.EnchantLvl = true, enchant
			item.HitByMagic, item.DmgByMagic, item.DmgMagicExpiry = byMagic, byMagic, 1000
			p.Equip.Set(world.SlotWeapon, item)
		}
		equip.InitEquipStats(p)
		return bonus{p.HitMod, p.DmgMod, p.BowHitMod, p.BowDmgMod, p.AC}
	}
	unarmed := wear(0, 0, 0)
	for _, tt := range []struct {
		name   string
		itemID int32
		bow    bool
	}{{"單手劍", 35, false}, {"雙手劍", testTwoHandSword, false}, {"弓", testBow, true}, {"鐵手甲", 193, true}} {
		plain := wear(tt.itemID, 0, 0)
		if plain.ac != unarmed.ac {
			t.Errorf("%s：防禦 %d，應和空手的 %d 相同", tt.name, plain.ac, unarmed.ac)
		}
		want := plain
		if tt.bow {
			want.bowHit, want.bowDmg = plain.bowHit+4+2, plain.bowDmg+8+2
		} else {
			want.hit, want.dmg = plain.hit+4+2, plain.dmg+8+2
		}
		if got := wear(tt.itemID, 8, 2); got != want {
			t.Errorf("+8 %s：%+v，應為 %+v", tt.name, got, want)
		}
	}
}

// strike 送出客戶端的近戰或射擊封包。
func (w *fullWorld) strike(p *world.PlayerInfo, targetID, x, y int32, shoot bool) {
	p.AttackGate = world.ActionGate{} // 不受攻擊頻率上限影響
	b := packet.NewWriterWithOpcode(0)
	b.WriteD(targetID)
	b.WriteH(uint16(x))
	b.WriteH(uint16(y))
	attack := handler.HandleAttack
	if shoot {
		attack = handler.HandleFarAttack
	}
	attack(p.Session, packet.NewReader(b.RawBytes()), w.deps)
	w.combat.Update(200 * time.Millisecond)
	w.drain()
}

// 別張地圖的目標打不到；揮空也會解除絕對屏障與隱身。
func TestSwingEdges(t *testing.T) {
	d := newDuel(t)
	p := d.caster
	if d.combat.canPhysicalAttackReachTarget(nil, p.MapID, p.X, p.Y) || d.combat.canPhysicalAttackReachTarget(p, p.MapID+1, p.X, p.Y) {
		t.Error("不在同一張地圖還打得到")
	}
	p.AbsoluteBarrier, p.Invisible = true, true
	p.AddBuff(&world.ActiveBuff{SkillID: 78, TicksLeft: 1000, SetAbsoluteBarrier: true})
	p.AddBuff(&world.ActiveBuff{SkillID: 60, TicksLeft: 1000, SetInvisible: true})
	swing := handler.AttackRequest{AttackerSessionID: p.SessionID, TargetID: 987654, TargetX: p.X + 1, TargetY: p.Y, IsMelee: true, FromClient: true}
	if !d.combat.swingAtEmptyTarget(swing) { // 直接送封包時隱身中不能攻擊；這是排隊後才隱身
		t.Error("沒有目標要揮空")
	}
	d.drain()
	if p.AbsoluteBarrier || p.Invisible {
		t.Errorf("揮空後 絕對屏障=%v 隱身=%v", p.AbsoluteBarrier, p.Invisible)
	}
}

// 脫掉加魔力的裝備後，魔力不可以超過新的上限。
func TestUnequipCapsMP(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")
	p.EquipBonuses.AddMP, p.EquipBonuses.AddHP = 30, 40
	p.MaxHP, p.MaxMP = 140, 130
	p.HP, p.MP = 140, 130
	applyEquipStats(p, w.deps.Items, w.deps.ArmorSets, w.deps.ItemPowers)
	if p.HP != 100 || p.MP != 100 {
		t.Errorf("HP=%d MP=%d，都應降到 100", p.HP, p.MP)
	}
}

// 強化過的弓每一箭都更痛。
func TestEnchantedBowShootsHarder(t *testing.T) {
	d := newDuel(t)
	mob := d.npc(t, 45008, duelX+3, duelY)
	mob.AC = 10
	best := func(enchant int8) (most int32) {
		resetPlayer(d.caster, 1)
		bow := give(t, d.deps, d.caster, testBow, 1)
		bow.Equipped, bow.EnchantLvl = true, enchant
		d.caster.Equip.Set(world.SlotWeapon, bow)
		d.caster.CurrentWeapon = 20
		give(t, d.deps, d.caster, testArrow, 500)
		NewEquipSystem(d.deps).InitEquipStats(d.caster)
		for range 300 {
			mob.HP, mob.MaxHP = 5000, 5000
			d.strike(d.caster, mob.ID, mob.X, mob.Y, true)
			most = max(most, 5000-mob.HP)
		}
		return most
	}
	if plain, enchanted := best(0), best(9); enchanted != plain+9 {
		t.Errorf("一箭最高傷害：+0 是 %d，+9 是 %d，應多 9", plain, enchanted)
	}
}

// 近戰只打得到武器射程多一格以內的目標；怪物、玩家與別人的寵物都一樣。
func TestMeleeReachFollowsWeaponRange(t *testing.T) {
	d := newDuel(t)
	pet := &world.PetInfo{ID: world.NextNpcID(), OwnerCharID: d.target.CharID, NpcID: highWolf, Level: 1, AC: 10, MapID: sweepMap}
	d.deps.World.AddPet(pet)
	mob := d.npc(t, 45008, duelX+1, duelY)
	for _, tt := range []struct {
		name  string
		item  int32
		reach int32
	}{{"空手", 0, 2}, {"單手劍", 35, 2}, {"長矛", 90, 3}} {
		resetPlayer(d.caster, 1)
		d.caster.HitMod, d.caster.DmgMod, d.caster.Level = 100, 100, 90
		if tt.item != 0 {
			wield(t, d.deps, d.caster, tt.item)
		}
		fist := tt.item == 0 // 空手一下只有 1～2 點，打寵物除以 8 之後是 0
		for _, dist := range []int32{1, tt.reach, tt.reach + 1, 8} {
			x := duelX + dist
			d.place(d.target, x, duelY)
			d.deps.World.UpdatePetPosition(pet.ID, x, duelY, 0)
			d.deps.World.UpdateNpcPosition(mob.ID, x, duelY, 0)
			d.target.HP, d.target.MaxHP, pet.HP, pet.MaxHP, mob.HP, mob.MaxHP = 30000, 30000, 30000, 30000, 30000, 30000
			for range 40 {
				d.strike(d.caster, d.target.CharID, x, duelY, false)
				d.strike(d.caster, pet.ID, x, duelY, false)
				d.strike(d.caster, mob.ID, x, duelY, false)
			}
			want := fmt.Sprint(dist <= tt.reach, dist <= tt.reach && !fist, dist <= tt.reach)
			if got := fmt.Sprint(d.target.HP < 30000, pet.HP < 30000, mob.HP < 30000); got != want {
				t.Errorf("%s %d 格：打中玩家、寵物、怪物=%s，應為 %s", tt.name, dist, got, want)
			}
		}
	}
}

// 近戰或射擊看手上的武器，不看客戶端送哪一種攻擊封包。
func TestWeaponDecidesAttackKind(t *testing.T) {
	d := newDuel(t)
	mob := d.npc(t, 45008, duelX+6, duelY)
	for _, tt := range []struct {
		name  string
		item  int32
		shoot bool
		hurt  bool
	}{{"拿劍送射擊封包", 35, true, false}, {"拿弓送近戰封包", testBow, false, true}, {"拿弓送射擊封包", testBow, true, true}} {
		resetPlayer(d.caster, 1)
		d.caster.HitMod, d.caster.BowHitMod = 100, 100
		wield(t, d.deps, d.caster, tt.item)
		give(t, d.deps, d.caster, testArrow, 100)
		mob.HP, mob.MaxHP = 30000, 30000
		for range 10 {
			d.strike(d.caster, mob.ID, mob.X, mob.Y, tt.shoot)
		}
		if (mob.HP < mob.MaxHP) != tt.hurt {
			t.Errorf("%s：6 格外的怪物剩 %d，應受傷=%v", tt.name, mob.HP, tt.hurt)
		}
	}
}

// 迷魅術與造屍術只對畫面內的怪物有效，太遠、別張地圖、別的副本都不行，也不會扣魔力。
func TestTamingAndZombieNeedMonsterInSight(t *testing.T) {
	const taming, zombie = 36, 41
	d := newDuel(t)
	ws := d.deps.World
	for _, tt := range []struct {
		name           string
		x, y, dist     int32
		showID         int32
		tamed, revived bool
	}{
		{"旁邊", duelX, duelY, 1, 0, true, true},
		{"畫面邊緣", duelX, duelY, 18, 0, true, true},
		{"畫面外", duelX, duelY, 20, 0, false, false},
		{"別的副本", duelX, duelY, 1, 5, false, false},
		{"牆後", 33159, 32700, 2, 0, false, true}, // 復活類的魔法不受牆阻擋
	} {
		for skillID, want := range map[int32]bool{taming: tt.tamed, zombie: tt.revived} {
			fixStatusRoll(t, 0)
			d.refresh(t)
			d.place(d.caster, tt.x, tt.y)
			mob := d.npc(t, 45008, tt.x+tt.dist, tt.y)
			mob.MR, mob.ShowID = 0, tt.showID
			if skillID == zombie {
				mob.Dead, mob.DeleteTimer = true, 50
			}
			mp := d.caster.MP
			d.cast(d.caster, skillID, mob.ID)
			mine := ws.GetSummonsByOwner(d.caster.CharID)
			if (len(mine) == 1) != want || (d.caster.MP < mp) != want {
				t.Errorf("%s施放 %d：隨從 %d 隻，扣魔力 %d", tt.name, skillID, len(mine), mp-d.caster.MP)
			}
			for _, sum := range mine {
				ws.RemoveSummon(sum.ID)
			}
			ws.RemoveNpc(mob.ID)
		}
	}
}

// 迷魅術會失敗，失敗會激怒怪物；一具屍體只能造一次，消失的屍體不能用。
func TestTamingFailureAndCorpseUse(t *testing.T) {
	d := newDuel(t)
	ws := d.deps.World
	minions := func() int { return len(ws.GetSummonsByOwner(d.caster.CharID)) }
	fixStatusRoll(t, 99)
	d.refresh(t)
	mob := d.npc(t, 45008, duelX+2, duelY)
	packets := d.cast(d.caster, 36, mob.ID)
	if minions() != 0 || mob.Dead || !hasServerMessage(packets, skillMsgCastFail) || mob.HateList[d.caster.SessionID] == 0 {
		t.Errorf("迷魅失敗：隨從 %d 仇恨 %v", minions(), mob.HateList)
	}

	respawn := NewNpcRespawnSystem(ws, d.deps.MapData, d.deps)
	d.caster.Cha = 60
	mob.Dead, mob.DeleteTimer = true, 50
	if d.cast(d.caster, 41, mob.ID); minions() != 1 {
		t.Fatal("應造出一隻殭屍")
	}
	respawn.Update(200 * time.Millisecond)
	if d.cast(d.caster, 41, mob.ID); minions() != 1 || corpsePending(mob) {
		t.Errorf("用過的屍體應消失，不能再用：殭屍 %d 隻", minions())
	}
}

// 起死回生術與迷魅術的平均成功率（%）。
func TestMonsterOnlySpellChance(t *testing.T) {
	skills := newFullWorld(t).deps.Skills
	for _, tt := range []struct {
		skillID      int32
		level, intel int16
		mr           int16
		hp           int32 // 剩下的血量（%）
		want         float64
	}{
		{skillTurnUndead, 50, 18, 0, 100, 56}, {skillTurnUndead, 50, 18, 30, 100, 26}, {skillTurnUndead, 50, 18, 50, 100, 7}, {skillTurnUndead, 50, 18, 70, 100, 0},
		{skillTurnUndead, 60, 25, 0, 100, 83}, {skillTurnUndead, 60, 25, 30, 100, 54}, {skillTurnUndead, 60, 25, 50, 100, 34}, {skillTurnUndead, 60, 25, 70, 100, 14},
		{skillTamingMonster, 52, 18, 10, 100, 39}, {skillTamingMonster, 52, 18, 10, 60, 42.5}, {skillTamingMonster, 52, 18, 10, 20, 50}, {skillTamingMonster, 52, 18, 60, 100, 0},
	} {
		caster := &world.PlayerInfo{ClassType: classWizard, Level: tt.level, Intel: tt.intel}
		npc := &world.NpcInfo{Level: tt.level, MR: tt.mr, HP: tt.hp, MaxHP: 100}
		const n = 20000
		sum := 0
		for range n {
			sum += max(0, npcStatusChance(caster, npc, skills.Get(tt.skillID)))
		}
		if got := float64(sum) / n; got < tt.want-1.5 || got > tt.want+1.5 {
			t.Errorf("%s（%d 級、智力 %d）對抗魔 %d、剩 %d%% 血：%.1f%%，應約 %.0f%%", skills.Get(tt.skillID).Name, tt.level, tt.intel, tt.mr, tt.hp, got, tt.want)
		}
	}
}

// 弓打得到同一個畫面內的怪物與玩家，畫面外打不到。
func TestBowReachesWholeScreen(t *testing.T) {
	d := newDuel(t)
	d.refresh(t)
	bow := give(t, d.deps, d.caster, testBow, 1)
	bow.Equipped = true
	d.caster.Equip.Set(world.SlotWeapon, bow)
	give(t, d.deps, d.caster, testArrow, 5000)
	d.caster.BowHitMod = 100
	mob := d.npc(t, 45008, duelX, duelY)
	for _, tt := range []struct {
		dx, dy int32
		want   bool
	}{{10, 0, true}, {14, 0, true}, {9, 9, true}, {20, 0, false}, {11, 11, false}} {
		x, y := duelX+tt.dx, duelY+tt.dy
		d.deps.World.UpdateNpcPosition(mob.ID, x, y, 0)
		d.place(d.target, x, y)
		mob.MaxHP, mob.HP, d.target.MaxHP, d.target.HP = 9000, 9000, 9000, 9000
		for range 30 {
			d.strike(d.caster, mob.ID, x, y, true)
			d.strike(d.caster, d.target.CharID, x, y, true)
		}
		if got := mob.HP < 9000; got != tt.want {
			t.Errorf("怪物在 (%d,%d) 格外：打得到=%v", tt.dx, tt.dy, got)
		}
		if got := d.target.HP < 9000; got != tt.want {
			t.Errorf("玩家在 (%d,%d) 格外：打得到=%v", tt.dx, tt.dy, got)
		}
	}
}

// 試煉之劍 B、C、D 是任務道具，揮了也打不中。
func TestTrialSwordsNeverHit(t *testing.T) {
	d := newDuel(t)
	mob := d.npc(t, 45008, duelX, duelY+1)
	for _, itemID := range []int32{246, 247, 248, 249} {
		d.refresh(t)
		wield(t, d.deps, d.caster, itemID)
		d.caster.HitMod, mob.HP, mob.MaxHP = 200, 9000, 9000
		for range 30 {
			d.strike(d.caster, mob.ID, mob.X, mob.Y, false)
		}
		if hurt := mob.HP < 9000; hurt != (itemID == 246) {
			t.Errorf("武器 %d 造成傷害=%v", itemID, hurt)
		}
	}
}
