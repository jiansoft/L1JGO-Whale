package system

// 傳送術、魔法卷軸施法與時段出生。

import (
	"testing"
	"time"

	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/world"
)

func TestTeleportSpellRules(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")
	mate := w.player(t, 2, "乙")
	busy := w.player(t, 3, "丙")
	ws := w.deps.World

	cast := func(skillID, bookmark int32) {
		p.MP, p.SkillDelayUntil = p.MaxMP, time.Time{}
		w.skill.executeTeleportSpell(p.Session, p, w.deps.Skills.Get(skillID), bookmark)
		w.drain()
	}
	home := func() {
		for _, pl := range []*world.PlayerInfo{p, mate, busy} {
			ws.UpdatePosition(pl.SessionID, sweepX, sweepY, sweepMap, 0)
		}
	}
	at := func(pl *world.PlayerInfo) [3]int32 { return [3]int32{pl.X, pl.Y, int32(pl.MapID)} }
	start := [3]int32{sweepX, sweepY, int32(sweepMap)}

	home()
	cast(5, 0)
	if at(p) == start || chebyshev(p.X, p.Y, sweepX, sweepY) > 200 || p.MapID != sweepMap {
		t.Errorf("隨機傳送後位置 %v", at(p))
	}

	p.Bookmarks = []world.Bookmark{{ID: 3, Name: "家", X: sweepX + 5, Y: sweepY, MapID: sweepMap}}
	home()
	cast(5, 3)
	if at(p) != [3]int32{sweepX + 5, sweepY, int32(sweepMap)} {
		t.Errorf("書籤傳送後位置 %v", at(p))
	}
	home()
	mp := p.MaxMP
	cast(5, 99) // 不存在的書籤
	if at(p) != start || p.MP != mp {
		t.Errorf("不存在的書籤：位置 %v MP=%d", at(p), p.MP)
	}

	p.AddBuff(&world.ActiveBuff{SkillID: 192, TicksLeft: 100})
	cast(5, 3)
	if at(p) != start {
		t.Errorf("奪命之雷中不應能瞬移：%v", at(p))
	}
	p.RemoveBuff(192)

	// 集體傳送：同血盟 3 格內的成員一起走；可詢問者先問，擺攤者留下
	p.ClanID, mate.ClanID, busy.ClanID = 7, 7, 7
	mate.NoAskMassTeleport, busy.PrivateShop = true, true
	home()
	cast(69, 3)
	dest := [3]int32{sweepX + 5, sweepY, int32(sweepMap)}
	if at(p) != dest || at(mate) != dest || at(busy) != start {
		t.Errorf("集體傳送：甲 %v 乙 %v 丙 %v", at(p), at(mate), at(busy))
	}
	mate.NoAskMassTeleport = false
	home()
	cast(69, 3)
	if at(mate) != start || mate.PendingYesNoType != 748 || mate.TeleportX != sweepX+5 {
		t.Errorf("應先詢問：乙 %v 型別=%d", at(mate), mate.PendingYesNoType)
	}

	// 不可傳送的地圖
	var locked int16
	for id := int16(1); id < 2000 && locked == 0; id++ {
		if mi := w.deps.MapData.GetInfo(id); mi != nil && !mi.Teleportable && !mi.Escapable && (id < 3301 || id > 3310) {
			locked = id
		}
	}
	if locked == 0 {
		t.Fatal("找不到不可傳送的地圖")
	}
	for _, skillID := range []int32{5, 69} {
		ws.UpdatePosition(p.SessionID, sweepX, sweepY, locked, 0)
		p.Bookmarks[0].MapID = locked
		mp = p.MaxMP
		cast(skillID, 0)
		if at(p) != [3]int32{sweepX, sweepY, int32(locked)} || p.MP != mp {
			t.Errorf("技能 %d 在地圖 %d 仍傳走：%v", skillID, locked, at(p))
		}
	}
}

func TestMagicScrollDispatch(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")
	other := w.player(t, 2, "乙")
	mob := w.npc(t, 45005, sweepX+2, sweepY)

	skills := sortedSkills(w)
	var ps panics
	for i, skill := range skills {
		for _, targetID := range []int32{p.CharID, other.CharID, mob.ID, 0} {
			resetPlayer(p, int16(i%7))
			p.ClanID, other.ClanID, p.Level, p.Lawful = 7, 7, 90, 32767
			give(t, w.deps, p, world.AdenaItemID, 100000)
			mob.Dead, mob.HP = false, mob.MaxHP
			ps.run(skill.Name, func() {
				w.skill.castMagicScrollSkill(p.Session, p, skill, targetID, sweepX+1, sweepY, time.Now())
			})
			checkVitals(t, skill.Name, p)
			checkInventory(t, skill.Name, p)
			for _, x := range w.deps.World.NpcList() {
				if x.ID != mob.ID {
					w.deps.World.RemoveNpc(x.ID)
				}
			}
			w.drain()
		}
	}
	ps.report(t)

	// 麻痺、沉默、不能施法的變形下卷軸不生效
	teleport := w.deps.Skills.Get(5)
	for name, block := range map[string]func(){
		"麻痺": func() { p.Paralyzed = true },
		"沉默": func() { p.Silenced = true },
	} {
		resetPlayer(p, 1)
		w.deps.World.UpdatePosition(p.SessionID, sweepX, sweepY, sweepMap, 0)
		block()
		w.skill.castMagicScrollSkill(p.Session, p, teleport, 0, 0, 0, time.Now())
		if p.X != sweepX || p.Y != sweepY {
			t.Errorf("%s時仍傳送了", name)
		}
		w.drain()
	}
}

func TestTimeSpawnFollowsGameClock(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")
	spawns := []data.TimeSpawn{
		{NpcID: 45005, MapID: sweepMap, X: p.X + 2, Y: p.Y, Count: 3, RespawnDelay: 30},
		{NpcID: 999999999, MapID: sweepMap, X: p.X, Y: p.Y, Count: 1},
	}
	s := NewTimeSpawnSystem(w.deps.World, w.deps.MapData, w.deps, spawns)
	minute := 12 * 60
	s.minute = func() int { return minute }
	s.Phase()

	// Start/End 由載入器解析；直接建立的資料視為空時段
	s.Update(time.Second)
	if len(w.deps.World.NpcList()) != 0 {
		t.Fatal("時段外不應出生")
	}
	s.spawn(0)
	s.spawn(1)
	list := w.deps.World.NpcList()
	if len(list) != 3 || list[0].RespawnDelay != 30 {
		t.Fatalf("出生 %d 隻", len(list))
	}
	list[0].Dead = true // 屍體與存活的都要在時段結束時移除
	s.remove(0)
	s.remove(1)
	if n := len(w.deps.World.NpcList()); n != 0 {
		t.Errorf("時段結束後仍有 %d 隻", n)
	}
	w.drain()
}
