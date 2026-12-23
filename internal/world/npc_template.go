package world

import (
	"math"

	"github.com/l1jgo/server/internal/data"
)

const tickMillis = 200 // 遊戲迴圈一個 tick 的毫秒數

// NewNpc 依模板建立位於指定座標的 NPC，並把該座標記成出生點。
// 所有生怪的地方都從這裡建立，模板新增欄位時只要改這一處。
// sprTable 可以是 nil，此時速度直接用模板的數值。
func NewNpc(tmpl *data.NpcTemplate, x, y int32, mapID, heading int16, sprTable *data.SprTable) *NpcInfo {
	atkSpeed, moveSpeed := npcSpeeds(tmpl, sprTable)
	npc := &NpcInfo{
		ID:                NextNpcID(),
		NpcID:             tmpl.NpcID,
		Impl:              tmpl.Impl,
		GfxID:             tmpl.GfxID,
		LightSize:         byte(tmpl.LightSize),
		Name:              tmpl.Name,
		NameID:            tmpl.NameID,
		X:                 x,
		Y:                 y,
		MapID:             mapID,
		Heading:           heading,
		Size:              tmpl.Size,
		Undead:            tmpl.Undead,
		UndeadType:        tmpl.UndeadType,
		TurnUndeadable:    tmpl.EffectiveTurnUndeadable(),
		TurnUndeadableSet: true,
		EraseImmune:       tmpl.EraseImmune,
		Hard:              tmpl.Hard,
		CantResurrect:     tmpl.CantResurrect,
		Agro:              tmpl.Agro,
		Family:            tmpl.Family,
		AgroFamily:        tmpl.AgroFamily,
		Ranged:            tmpl.Ranged,
		AtkSpeed:          atkSpeed,
		AtkMagicSpeed:     tmpl.AtkMagicSpeed,
		SubMagicSpeed:     tmpl.SubMagicSpeed,
		MoveSpeed:         moveSpeed,
		PoisonAtk:         tmpl.PoisonAtk,
		FireRes:           tmpl.FireRes,
		WaterRes:          tmpl.WaterRes,
		WindRes:           tmpl.WindRes,
		EarthRes:          tmpl.EarthRes,
		WeakAttr:          tmpl.WeakAttr,
		DamageReduction:   tmpl.DamageReduction,
		WeaponRequired:    tmpl.WeaponRequired,
		HPRegen:           newNpcRegen(tmpl.HPR, tmpl.HPRInterval),
		MPRegen:           newNpcRegen(tmpl.MPR, tmpl.MPRInterval),
		SpawnX:            x,
		SpawnY:            y,
		SpawnMapID:        mapID,
	}
	npc.RollStats(tmpl)
	return npc
}

// npcSpeeds 是攻擊與移動一次的毫秒數，以外型動畫的長度為準；模板寫 0 代表不會攻擊或移動。
func npcSpeeds(tmpl *data.NpcTemplate, sprTable *data.SprTable) (atk, move int16) {
	atk, move = tmpl.AtkSpeed, tmpl.PassiveSpeed
	if sprTable == nil {
		return atk, move
	}
	if atk != 0 {
		if v := sprTable.GetAttackSpeed(int(tmpl.GfxID), data.ActAttack); v > 0 {
			atk = int16(v)
		}
	}
	if move != 0 {
		if v := sprTable.GetMoveSpeed(int(tmpl.GfxID), data.ActWalk); v > 0 {
			move = int16(v)
		}
	}
	return atk, move
}

// RollStats 設定等級、血量、能力值與經驗，並補滿血魔。
// 模板有等級範圍時每次出生重新抽一次，其餘數值依抽到的等級按比例決定（Java: setting_template）。
//
// Java 不論抽到幾級，都把「最高等級－最低等級」整個加到能力值，再以兩倍加到命中與傷害，
// 抽到 7 級的怪物也會多打 86 點；這裡只加實際多出來的等級。
func (n *NpcInfo) RollStats(tmpl *data.NpcTemplate) {
	var gained int16
	var rate float64
	if span := tmpl.RandomLevel - tmpl.Level; span > 0 {
		gained = int16(RandInt(int(span) + 1))
		rate = float64(gained) / float64(span)
	}
	between := func(low, high int32) int32 {
		if high == 0 { // 這個數值沒有範圍
			return low
		}
		return low + int32(rate*float64(high-low))
	}
	stat := func(v int16) int16 {
		if gained == 0 {
			return v
		}
		return min(v+gained, math.MaxInt8)
	}

	n.Level = tmpl.Level + gained
	n.MaxHP = between(tmpl.HP, tmpl.RandomHP)
	n.MaxMP = between(tmpl.MP, tmpl.RandomMP)
	n.HP, n.MP = n.MaxHP, n.MaxMP
	n.AC = int16(between(int32(tmpl.AC), int32(tmpl.RandomAC)))
	n.Lawful = between(tmpl.Lawful, tmpl.RandomLawful)
	n.STR, n.DEX, n.Intel, n.MR = stat(tmpl.STR), stat(tmpl.DEX), stat(tmpl.INT), stat(tmpl.MR)
	n.HitBonus, n.DmgBonus = gained*2, gained*2
	n.AtkDmg = int32(n.Level) + int32(n.STR)/3
	n.Exp = tmpl.Exp
	if tmpl.RandomExp {
		n.Exp = int32(n.Level)*int32(n.Level) + 1
	}
}

// NpcRegen 是怪物的自動回復：每隔 Interval 個 tick 回復 Amount 點。零值代表不回復。
type NpcRegen struct {
	Amount   int32
	Interval int
	wait     int // 已經等了幾個 tick
}

func newNpcRegen(amount int32, intervalMillis int) NpcRegen {
	if amount <= 0 || intervalMillis <= 0 {
		return NpcRegen{}
	}
	return NpcRegen{Amount: amount, Interval: (intervalMillis + tickMillis - 1) / tickMillis}
}

// tick 推進一個 tick 並回傳新的數值；已經滿了就重新計時（Java 也是滿了就停掉計時器）。
func (r *NpcRegen) tick(cur, limit int32) int32 {
	if r.Amount <= 0 || cur >= limit {
		r.wait = 0
		return cur
	}
	if r.wait++; r.wait < r.Interval {
		return cur
	}
	r.wait = 0
	return min(cur+r.Amount, limit)
}

// TickRegen 讓活著的怪物自動回血回魔，戰鬥中也會回復（Java: L1NpcRegenerationTimer）。
func (n *NpcInfo) TickRegen() {
	if n.Dead || n.HP <= 0 {
		return
	}
	n.HP = n.HPRegen.tick(n.HP, n.MaxHP)
	n.MP = n.MPRegen.tick(n.MP, n.MaxMP)
}

// StrongerAtNight 回報怪物在夜晚普攻是否比較痛（Java: isUndeadDamage）。
func (n *NpcInfo) StrongerAtNight() bool {
	switch n.UndeadType {
	case data.UndeadNormal, data.UndeadBoss, data.UndeadNoWeakness:
		return true
	}
	return false
}
