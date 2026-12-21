package system

// 寵物戰死、同伴被包圍、門的可見性、技能書與復活寵物。

import (
	"testing"

	"github.com/l1jgo/server/internal/world"
)

func TestPetDiesFromRetaliation(t *testing.T) {
	f := newPetFlow(t)
	pet, _ := f.adopt(t, 45034)
	mob := f.npc(t, 45005, pet.X+1, pet.Y)
	mob.Level, mob.HP, mob.MaxHP, mob.AC = 80, 1_000_000, 1_000_000, 10
	pet.Level, pet.STR, pet.DEX, pet.AtkDmg = 99, 127, 127, 50
	pet.AC = 10
	for range 200 {
		if pet.Dead {
			break
		}
		pet.HP, pet.AggroTarget = 1, mob.ID
		f.compAI.petAttackTarget(pet)
		f.drain()
	}
	if !pet.Dead || pet.HP > 0 {
		t.Fatalf("反擊應讓寵物死亡：dead=%v hp=%d", pet.Dead, pet.HP)
	}

	// 復活卷軸：活著的寵物不消耗，死亡的消耗一張
	iu := f.deps.ItemUse.(*ItemUseSystem)
	scroll := give(t, f.deps, f.owner, 40089, 3)
	// 寵物召喚在主人周圍隨機一格，有 1/25 會重疊；與玩家同格時復活會被拒絕（訊息 592），所以固定放到旁邊。
	pet.X, pet.Y = f.owner.X+1, f.owner.Y
	if !iu.UseResurrectionScroll(f.owner.Session, f.owner, scroll, pet.ID) || total(f.owner, 40089) != 2 {
		t.Fatalf("復活寵物：卷軸=%d", total(f.owner, 40089))
	}
	if pet.Dead {
		t.Fatal("寵物應復活")
	}
	if iu.UseResurrectionScroll(f.owner.Session, f.owner, scroll, pet.ID) || total(f.owner, 40089) != 2 {
		t.Fatal("活著的寵物不可消耗卷軸")
	}
}

// 同伴不可穿過玩家；四周被玩家佔滿時走穿越的最後手段。
func TestCompanionStepsAroundPlayers(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")
	w.inField(t, p)
	mob := w.npc(t, 45005, p.X+3, p.Y+3)
	update := func(_, x, y int32, h int16) { mob.X, mob.Y, mob.Heading = x, y, h }
	sx, sy := mob.X, mob.Y
	i := int32(10)
	for _, d := range [][2]int32{{1, 0}, {1, 1}, {0, 1}, {-1, 1}, {-1, 0}, {-1, -1}, {0, -1}, {1, -1}} {
		other := w.player(t, i, "圍"+string(rune('a'+i)))
		w.deps.World.UpdatePosition(other.SessionID, sx+d[0], sy+d[1], p.MapID, 0)
		i++
	}
	w.compAI.companionMoveToward(mob.ID, sx, sy, p.MapID, 0, sx+5, sy, update)
	if chebyshevDist(mob.X, mob.Y, sx, sy) > 1 {
		t.Fatalf("一次最多走一格：%d,%d → %d,%d", sx, sy, mob.X, mob.Y)
	}
	w.compAI.companionMoveToward(mob.ID, mob.X, mob.Y, p.MapID, 0, mob.X, mob.Y, update)
}

func TestDoorsAppearAndDisappear(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")
	w.inField(t, p)
	p.Known = world.NewKnownEntities()
	v := NewVisibilitySystem(w.deps.World, w.deps)
	door := &world.DoorInfo{ID: world.NextDoorID(), DoorID: 1, X: p.X + 2, Y: p.Y, MapID: p.MapID}
	w.deps.World.AddDoor(door)
	v.updateDoorVisibility(p)
	if _, ok := p.Known.Doors[door.ID]; !ok {
		t.Fatal("附近的門應被看見")
	}
	w.drain()
	v.updateDoorVisibility(p)
	w.deps.World.UpdatePosition(p.SessionID, p.X+200, p.Y, p.MapID, 0)
	p.X += 0
	v.updateDoorVisibility(p)
	if len(p.Known.Doors) != 0 {
		t.Fatalf("離開後應移除：%v", p.Known.Doors)
	}
}

// 技能書：認不出名稱或已學會時不消耗。
func TestSpellBookIsKeptWhenUnusable(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")
	w.inField(t, p)
	other := w.player(t, 2, "乙")
	w.deps.World.UpdatePosition(other.SessionID, p.X+1, p.Y, p.MapID, 0)
	iu := w.deps.ItemUse.(*ItemUseSystem)
	p.Level, p.ClassType, p.Lawful = 99, 3, 32767

	book := give(t, w.deps, p, 40170, 1)
	info := *w.deps.Items.Get(40170)
	for _, name := range []string{"沒有括號", "魔法書（不存在的技能）"} {
		bad := info
		bad.Name = name
		iu.UseSpellBook(p.Session, p, book, &bad)
		if total(p, 40170) != 1 || len(p.KnownSpells) != 0 {
			t.Fatalf("%s 不應消耗", name)
		}
	}
	skill := w.deps.Skills.GetByName(extractSkillName(info.Name))
	if skill == nil {
		t.Fatalf("道具 %s 找不到技能", info.Name)
	}
	p.KnownSpells = []int32{skill.SkillID}
	iu.UseSpellBook(p.Session, p, book, &info)
	if total(p, 40170) != 1 || len(p.KnownSpells) != 1 {
		t.Fatal("已學會不應消耗")
	}
}
