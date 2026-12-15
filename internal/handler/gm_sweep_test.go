package handler_test

import (
	"sync"
	"testing"

	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/handler"
	l1net "github.com/l1jgo/server/internal/net"
	"github.com/l1jgo/server/internal/persist"
	"github.com/l1jgo/server/internal/scripting"
	"github.com/l1jgo/server/internal/system"
	"github.com/l1jgo/server/internal/world"
	"go.uber.org/zap"
)

var flowTables = sync.OnceValues(func() (*handler.Deps, error) {
	d := &handler.Deps{}
	var err error
	if d.Skills, err = data.LoadSkillTable("../../data/yaml/skill_list.yaml"); err != nil {
		return nil, err
	}
	if d.Npcs, err = data.LoadNpcTable("../../data/yaml/npc_list.yaml"); err != nil {
		return nil, err
	}
	if d.Polys, err = data.LoadPolymorphTable("../../data/yaml/polymorph_list.yaml"); err != nil {
		return nil, err
	}
	d.SprTable, err = data.LoadSprTable("../../data/yaml/spr_action.yaml")
	return d, err
})

// TestGMCommandSweep 依序執行各指令與錯誤參數，確認不會 panic，並檢查主要效果。
// newGMSweep 建立接上技能、變身、戰鬥與資料庫的 GM 測試環境，旁邊站著玩家乙。
func newGMSweep(t *testing.T) (*handler.Deps, *world.PlayerInfo, *l1net.Session, *world.PlayerInfo) {
	t.Helper()
	deps, p, sess := newGMFlow(t)
	tables, err := flowTables()
	if err != nil {
		t.Fatal(err)
	}
	engine, err := scripting.NewEngine("../../scripts", zap.NewNop())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(engine.Close)
	deps.Scripting = engine
	deps.Skills, deps.Npcs, deps.Polys, deps.SprTable = tables.Skills, tables.Npcs, tables.Polys, tables.SprTable
	deps.Skill = system.NewSkillSystem(deps)
	deps.Polymorph = system.NewPolymorphSystem(deps)
	deps.Death = system.NewDeathSystem(deps)
	deps.Combat = system.NewCombatSystem(deps)
	db := newFlowDB(t)
	deps.CharRepo, deps.ItemRepo = persist.NewCharacterRepo(db), persist.NewItemRepo(db)
	other, _ := newPlayer(t, deps, 2, "乙")
	p.X, p.Y, other.X, other.Y = 33000, 33000, 33001, 33000
	p.HP, p.MaxHP, p.MP, p.MaxMP = 50, 100, 10, 100
	return deps, p, sess, other
}

func TestGMCommandSweep(t *testing.T) {
	deps, p, sess, other := newGMSweep(t)

	run := func(cmds ...string) {
		t.Helper()
		for _, cmd := range cmds {
			if !handler.HandleGMCommand(sess, p, cmd, deps) {
				t.Fatalf("%q 應視為指令", cmd)
			}
			drain(sess)
		}
	}

	run(".help", ".nosuchcommand")
	run(".level", ".level x", ".level 0", ".level 52")
	if p.Level != 52 {
		t.Fatalf("等級=%d", p.Level)
	}
	run(".hp", ".hp x", ".hp 77", ".mp", ".mp x", ".mp 33")
	if p.HP != 77 || p.MP != 33 {
		t.Fatalf("HP=%d MP=%d", p.HP, p.MP)
	}
	run(".heal")
	if p.HP != p.MaxHP || p.MP != p.MaxMP {
		t.Fatalf("補滿後 HP=%d/%d MP=%d/%d", p.HP, p.MaxHP, p.MP, p.MaxMP)
	}
	run(".stat", ".stat str x", ".stat luck 1", ".stat str 25", ".stat dex 24", ".stat con 23", ".stat wis 22", ".stat int 21", ".stat cha 20")
	if p.Str != 25 || p.Dex != 24 || p.Con != 23 || p.Wis != 22 || p.Intel != 21 || p.Cha != 20 {
		t.Fatalf("能力值 %d %d %d %d %d %d", p.Str, p.Dex, p.Con, p.Wis, p.Intel, p.Cha)
	}
	run(".move", ".move x 1", ".move 1 x", ".move 32000 32000 x", ".move 33500 33500", ".warp 33000 33000 4")
	if p.X != 33000 || p.Y != 33000 {
		t.Fatalf("座標 %d,%d", p.X, p.Y)
	}
	run(".lawful", ".lawful x", ".l 100")
	run(".spell", ".spell x", ".spell 999999", ".spell 1", ".spell 1", ".allskill")
	if len(p.KnownSpells) < 2 {
		t.Fatalf("學會的技能只有 %d 個", len(p.KnownSpells))
	}
	run(".spawn", ".spawn x", ".spawn 999999999", ".spawn 45005", ".spawn 45005 3")
	if len(deps.World.GetNearbyNpcs(p.X, p.Y, p.MapID)) == 0 {
		t.Fatal("應召出 NPC")
	}
	run(".kill", ".kill 不存在", ".kill 乙", ".killall")
	run(".rez 不存在", ".rez 乙")
	if other.Dead {
		t.Fatal("乙應已復活")
	}
	run(".speed", ".speed x", ".speed 9", ".speed 1", ".speed 2", ".speed 3", ".speed 4", ".speed 0")
	run(".who", ".goto", ".goto 不存在", ".goto 乙", ".recall", ".recall 不存在", ".recall 乙")
	if other.X != p.X || other.Y != p.Y {
		t.Fatalf("召喚後 乙=%d,%d", other.X, other.Y)
	}
	run(".exp", ".exp x", ".exp 1000")
	run(".class", ".class x", ".class 99", ".class knight", ".class 1", ".class elf", ".class 3", ".class royal")
	run(".save", ".ac", ".loc", ".loc 測試點")
	run(".poly", ".poly x", ".poly 999999", ".poly 240", ".undopoly", ".undopoly 不存在", ".undopoly 乙")
	run(".polygfx", ".polygfx x", ".polygfx 240", ".undopoly", ".polygfx 乙 240")
	run(".wall", ".wall 3", ".clearwall")
	run(".weather", ".weather x", ".weather 1", ".weather 0", ".time", ".time set", ".time set x", ".time set 12", ".time set 99")
	run(".buff", ".buff x", ".buff 999999", ".buff 43", ".allbuff", ".clearbuff")
	run(".poison", ".poison damage", ".poison silence", ".poison para", ".poison cure", ".water on", ".water off", ".water")
	run(".broken", ".broken 5", ".invisible")
	if !p.Invisible {
		t.Fatal("應進入隱身")
	}
	run(".invisible", ".slottest", ".slottest 1", ".slotexpand", ".slotexpand 1", ".slotexpand2", ".slotexpand2 1")
	run(".cleartest")
}

// 帶參數的 GM 指令：清場、壓力測試、職業、正義值、道具參數與欄位測試。
func TestGMCommandArguments(t *testing.T) {
	deps, p, sess, _ := newGMSweep(t)
	run := func(cmds ...string) {
		t.Helper()
		for _, cmd := range cmds {
			if !handler.HandleGMCommand(sess, p, cmd, deps) {
				t.Fatalf("%q 應視為指令", cmd)
			}
			drain(sess)
		}
	}

	run(".spawn 45005 3")
	run(".killall")
	for _, n := range deps.World.GetNearbyNpcs(p.X, p.Y, p.MapID) {
		if !n.Dead {
			t.Fatalf("清場後 NPC %d 仍活著", n.ID)
		}
	}
	run(".killall")

	run(".stresstest", ".stresstest x", ".stresstest 45005 5 3", ".stresstest 45005 99999 x", ".cleartest")

	for i, want := range []int16{0, 1, 2, 3, 4, 5, 6} {
		run(".class " + string(rune('0'+i)))
		if p.ClassType != want {
			t.Fatalf(".class %d 後職業=%d", i, p.ClassType)
		}
	}
	run(".class -1", ".class 7")

	run(".lawful 99999", ".lawful +x", ".lawful +99999999999", ".lawful +1 不存在", ".lawful +1 a b")
	run(".lawful +99999")
	if p.Lawful != 32767 {
		t.Fatalf("正義值上限：%d", p.Lawful)
	}
	run(".lawful -99999")
	if p.Lawful != -32768 {
		t.Fatalf("正義值下限：%d", p.Lawful)
	}
	run(".law 0", ".lawful +5 me", ".lawful -5 乙")

	before := total(p, 40010)
	run(".item", ".item 40010 x", ".item 40010 0", ".item 40010 3", ".item 不存在的道具", ".item 999999999",
		".item 35 +7", ".item 35 +7 2", ".item 35 +x", ".item 35 +99", ".item 35 -3", ".item 40010 +1")
	if total(p, 40010) < before+3 {
		t.Fatalf("治癒藥水 %d → %d", before, total(p, 40010))
	}

	run(".slottest clearall", ".slottest clear 3", ".slottest clear x", ".slottest scan 20011", ".slottest scan x",
		".slottest 20011 3", ".slottest x 3", ".slottest 20011 x")
	run(".broken 0", ".broken 200", ".poly 乙 240", ".poly 240 乙")
}

// 指令參數寫錯時要擋下，不可給出道具。
func TestGMItemAndSlotArgumentErrors(t *testing.T) {
	deps, p, sess, _ := newGMSweep(t)
	deps.GMCmd = system.NewGMCommandSystem(deps)
	run := func(cmds ...string) {
		t.Helper()
		for _, cmd := range cmds {
			if !handler.HandleGMCommand(sess, p, cmd, deps) {
				t.Fatalf("%q 應視為指令", cmd)
			}
			drain(sess)
		}
	}
	before := p.Inv.Size()
	run(".item", ".item 劍", ".item 查無此物", ".item 999999", ".item 40010 +3", ".item 9 11",
		".item 9 +999", ".item 9 +999 2", ".item 9 2 +999", ".item 9 2 999", ".item 9 -999")
	if p.Inv.Size() != before {
		t.Fatalf("錯誤參數不應給道具：%d → %d", before, p.Inv.Size())
	}
	run(".item 9 2", ".item 9 +3", ".item 9 1 +3", ".item 9 +3 1", ".item 9 1 3")
	if p.Inv.Size() <= before {
		t.Fatal("正確參數應給道具")
	}
	run(".slottest", ".slottest clearall", ".slottest clear", ".slottest clear x", ".slottest clear 3",
		".slottest scan", ".slottest scan x", ".slottest scan 999999", ".slottest scan 9", ".slottest x 1", ".slottest 9 x", ".slottest 9 3", ".slottest 999999 3",
		".stresstest", ".stresstest x", ".stresstest 999999", ".cleartest")
}
