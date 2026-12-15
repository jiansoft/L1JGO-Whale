package system

import (
	"testing"

	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/handler"
)

// 魔法娃娃：每種加成召喚時套上、收回時完整拿掉；同種不能叫兩隻；隱身中不能叫；娃娃技能會補傷害。
func TestDollPowersRoundTrip(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")
	w.inField(t, p)
	dolls := NewDollSystem(w.deps)
	var powers []data.DollPowerDef
	for _, typ := range []string{"hp", "mp", "ac", "hit", "bow_hit", "bow_dmg", "sp", "mr", "hpr", "mpr",
		"fire_res", "water_res", "wind_res", "earth_res", "dodge", "str", "dex", "con", "wis", "int", "cha",
		"stun_resist", "freeze_resist", "weight"} {
		powers = append(powers, data.DollPowerDef{Type: typ, Value: 2})
	}
	powers = append(powers,
		data.DollPowerDef{Type: "dmg", Value: 3},
		data.DollPowerDef{Type: "dmg", Value: 5, Chance: 10},
		data.DollPowerDef{Type: "dmg_reduction", Value: 2},
		data.DollPowerDef{Type: "dmg_reduction", Value: 4, Chance: 20},
		data.DollPowerDef{Type: "hp_regen_tick", Value: 5, Param: 10},
		data.DollPowerDef{Type: "mp_regen_tick", Value: 3, Param: 8},
		data.DollPowerDef{Type: "skill", Value: 17, Chance: 100},
	)
	def := &data.DollDef{ItemID: 41248, GfxID: 1, Name: "測試娃娃", Duration: 60, Powers: powers}
	item := give(t, w.deps, p, 41248, 1)
	before := statsOf(p)

	dolls.UseDoll(p.Session, p, item, def)
	w.drain()
	if len(w.deps.World.GetDollsByOwner(p.CharID)) != 1 || statsOf(p) == before {
		t.Fatal("娃娃應召喚並套用加成")
	}

	// 娃娃技能：機率 100 時每次攻擊都追加傷害
	npc := w.npc(t, 45005, p.X+1, p.Y)
	if dmg := processDollSkillProc(p, npc, nil, w.deps); dmg < 1 || dmg > 200 {
		t.Fatalf("娃娃技能傷害=%d", dmg)
	}

	// 同種娃娃不能重複；另一個道具同種也不行
	second := give(t, w.deps, p, 41248, 1)
	second.ItemID = 41248
	dolls.UseDoll(p.Session, p, second, def)
	if len(w.deps.World.GetDollsByOwner(p.CharID)) != 1 {
		t.Fatal("同種娃娃不能叫兩隻")
	}

	// 再用一次同一個道具 → 收回，加成完整拿掉
	dolls.UseDoll(p.Session, p, item, def)
	w.drain()
	if len(w.deps.World.GetDollsByOwner(p.CharID)) != 0 {
		t.Fatal("再用一次應收回娃娃")
	}
	if statsOf(p) != before {
		t.Fatalf("收回後能力值沒復原：%+v → %+v", before, statsOf(p))
	}

	// 隱身中不能召喚；數量上限
	p.Invisible = true
	dolls.UseDoll(p.Session, p, item, def)
	p.Invisible = false
	if len(w.deps.World.GetDollsByOwner(p.CharID)) != 0 {
		t.Fatal("隱身中不能召喚")
	}
	for i := range handler.MaxDollCount + 1 {
		it := give(t, w.deps, p, 41248, 1)
		it.ItemID = 50000 + int32(i)
		dolls.UseDoll(p.Session, p, it, &data.DollDef{ItemID: it.ItemID, Duration: 60})
	}
	if n := len(w.deps.World.GetDollsByOwner(p.CharID)); n != handler.MaxDollCount {
		t.Fatalf("娃娃數量上限 %d，實際 %d", handler.MaxDollCount, n)
	}
	w.drain()
}
