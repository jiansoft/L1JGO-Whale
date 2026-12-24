package system

import (
	"testing"
	"time"

	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/scripting"
	"github.com/l1jgo/server/internal/world"
)

func TestSlayerWeaponBonus(t *testing.T) {
	for _, tt := range []struct {
		name     string
		material string
		bless    int
		undead   int16
		low, top int
	}{
		{"銀製打不死系", "silver", 1, data.UndeadNormal, 1, 20},
		{"祝福銀製打不死系首領", "silver", 0, data.UndeadBoss, 2, 24},
		{"鐵製打不死系", "iron", 1, data.UndeadNormal, 0, 0},
		{"祝福鐵製打惡魔", "iron", 0, data.UndeadDemon, 1, 4},
		{"銀製打惡魔", "silver", 1, data.UndeadDemon, 0, 0},
		{"米索莉打惡魔", "mithril", 1, data.UndeadDemon, 1, 3},
		{"祝福奧里哈魯根打怕銀的怪", "oriharukon", 0, data.UndeadSilverOnly, 1, 20},
		{"祝福銀製打沒有弱點的不死系", "silver", 0, data.UndeadNoWeakness, 0, 0},
		{"祝福銀製打一般怪物", "silver", 0, data.UndeadNone, 0, 0},
	} {
		info := &data.ItemInfo{Material: tt.material, Bless: tt.bless}
		low, top := 1000, 0
		for range 3000 {
			got := slayerWeaponBonus(info, &world.NpcInfo{UndeadType: tt.undead})
			low, top = min(low, got), max(top, got)
		}
		if low != tt.low || top != tt.top {
			t.Errorf("%s：%d～%d，應為 %d～%d", tt.name, low, top, tt.low, tt.top)
		}
	}
	if slayerWeaponBonus(nil, &world.NpcInfo{UndeadType: data.UndeadNormal}) != 0 {
		t.Error("沒有武器資料不應有加成")
	}
}

func TestWeaponBonusSources(t *testing.T) {
	w := newFullWorld(t)
	p, target := w.player(t, 1, "甲"), w.player(t, 2, "乙")
	items := w.deps.Items
	fireMob := &world.NpcInfo{WeakAttr: 2}
	var ctx scripting.CombatContext

	p.Equip.Set(world.SlotWeapon, nil)
	applyWeaponBonusToNpc(&ctx, p, fireMob, items)
	if ctx.AttackerDmgMod != 0 || attrWeaponBonusToPlayer(p, target) != 0 || rangedWeaponBonusToNpc(p, nil, fireMob, items) != 0 {
		t.Error("空手不應有加成")
	}

	const ironSword, silverArrow = 4, 40744
	wpn := &world.InvItem{ItemID: ironSword, AttrEnchantKind: 2, AttrEnchantLevel: 3}
	p.Equip.Set(world.SlotWeapon, wpn)
	if applyWeaponBonusToNpc(&ctx, p, fireMob, items); ctx.AttackerDmgMod != 7 || ctx.WeaponDmgMod != 0 {
		t.Errorf("三階火屬性打怕火的怪應多 7，得到 %d（雙擊加倍 %d）", ctx.AttackerDmgMod, ctx.WeaponDmgMod)
	}
	if got := attrWeaponBonusToNpc(wpn, &world.NpcInfo{WeakAttr: 4}); got != 5 {
		t.Errorf("打不怕火的怪應多 5，得到 %d", got)
	}
	// 射箭的材質看箭矢
	undead, best := &world.NpcInfo{UndeadType: data.UndeadNormal}, 0
	for range 500 {
		best = max(best, rangedWeaponBonusToNpc(p, &world.InvItem{ItemID: silverArrow}, undead, items))
	}
	if best <= 5 {
		t.Errorf("銀箭打不死系應有額外傷害，最多 %d", best)
	}

	target.EarthRes, target.FireRes, target.WaterRes, target.WindRes = 100, 50, 0, -50
	for kind, want := range map[int8]int{0: 5, 1: 0, 2: 2, 4: 5, 8: 7} {
		wpn.AttrEnchantKind = kind
		if got := attrWeaponBonusToPlayer(p, target); got != want {
			t.Errorf("屬性 %d 對玩家多 %d，應為 %d", kind, got, want)
		}
	}
}

// 物理傷害減免擋得住玩家與寵物的普攻。
func TestMonsterDamageReduction(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")
	w.inField(t, p)
	p.HitMod = 100
	p.Equip.Set(world.SlotWeapon, &world.InvItem{ItemID: 4, Count: 1, Equipped: true})
	mob := world.NewNpc(w.deps.Npcs.Get(45008), p.X, p.Y+1, p.MapID, 0, w.deps.SprTable)
	w.deps.World.AddNpc(mob)
	lost := func(reduction int32) (sum int32) {
		mob.DamageReduction = reduction
		for range 100 {
			mob.HP, mob.MaxHP = 30000, 30000
			w.combat.processMeleeAttack(p.SessionID, mob.ID)
			w.drain()
			sum += 30000 - mob.HP
		}
		return sum
	}
	normal, reduced, immune := lost(0), lost(5), lost(10000)
	if normal == 0 || reduced >= normal || immune != 0 {
		t.Errorf("減免 0、5、10000 的總傷害：%d、%d、%d", normal, reduced, immune)
	}
}

func TestMonsterNightDamageAndAttackBonus(t *testing.T) {
	ghost := &world.NpcInfo{UndeadType: data.UndeadNormal, HitBonus: 4, DmgBonus: 6}
	if got := npcNightDamage(ghost, 100, true); got != 110 {
		t.Errorf("不死系夜晚傷害 %d，應為 110", got)
	}
	if npcNightDamage(ghost, 100, false) != 100 || npcNightDamage(&world.NpcInfo{}, 100, true) != 100 || npcNightDamage(ghost, 0, true) != 0 {
		t.Error("白天、一般怪物與沒打中不應增加傷害")
	}
	if ctx := npcAttackContext(ghost, &world.PlayerInfo{}); ctx.AttackerHitMod != 4 || ctx.AttackerDmgMod != 6 {
		t.Errorf("普攻加成沒有帶入 %+v", ctx)
	}
}

// 免疫魔法消除的怪物不會被緩速；其他怪物照舊。
func TestEraseImmuneMonsterCannotBeSlowed(t *testing.T) {
	fixStatusRoll(t, 0)
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")
	w.inField(t, p)
	mob := world.NewNpc(w.deps.Npcs.Get(45008), p.X, p.Y+1, p.MapID, 0, w.deps.SprTable)
	w.deps.World.AddNpc(mob)
	slow := w.deps.Skills.Get(29)
	for _, immune := range []bool{true, false} {
		mob.EraseImmune = immune
		for range 100 {
			w.skill.executeNpcDebuffSkill(p.Session, p, slow, mob)
			w.drain()
		}
		if mob.HasDebuff(29) == immune {
			t.Errorf("免疫=%v 時被緩速=%v", immune, mob.HasDebuff(29))
		}
	}
	if blockedByEraseImmune(47) {
		t.Error("弱化術不受魔法消除免疫影響")
	}
}

// 重生系統每個 tick 讓怪物回血；等級有範圍的怪物重生時重新抽等級。
func TestRespawnSystemRegeneratesAndRerolls(t *testing.T) {
	w := newFullWorld(t)
	sys := NewNpcRespawnSystem(w.deps.World, w.deps.MapData, w.deps)
	mob := w.npc(t, 45549, sweepX, sweepY)
	mob.HPRegen = world.NpcRegen{Amount: 10, Interval: 1}
	mob.HP = 1
	if sys.Update(200 * time.Millisecond); mob.HP != 11 {
		t.Fatalf("HP=%d，應為 11", mob.HP)
	}
	levels := map[int16]bool{}
	for range 60 {
		mob.HP, mob.Dead = 0, true
		w.deps.World.NpcDied(mob)
		mob.DeleteTimer, mob.RespawnTimer = 0, 1
		sys.Update(200 * time.Millisecond)
		if mob.Dead || mob.HP != mob.MaxHP {
			t.Fatalf("沒有正常重生 %+v", mob)
		}
		levels[mob.Level] = true
	}
	if len(levels) < 10 {
		t.Errorf("重生 60 次只有 %d 種等級", len(levels))
	}
}
