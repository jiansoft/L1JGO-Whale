package handler_test

// GM 指令寫回資料庫的結果，以及每個指令配上各種壞參數。

import (
	"testing"

	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/persist"
	"github.com/l1jgo/server/internal/world"
)

func TestGMSaveAndBadArguments(t *testing.T) {
	deps := newServerDeps(t)
	ctx := t.Context()
	if _, err := deps.AccountRepo.Create(ctx, "gm", "pw-123456", "", ""); err != nil {
		t.Fatal(err)
	}
	row := &persist.CharacterRow{AccountName: "gm", Name: "管理員", Level: 1, ClassType: 1}
	if err := deps.CharRepo.Create(ctx, row); err != nil {
		t.Fatal(err)
	}
	p, sess := newPlayer(t, deps, row.ID, "管理員")
	other, otherSess := newPlayer(t, deps, row.ID+1, "路人")
	p.Level, p.ClassType, p.HP, p.MaxHP, p.MP, p.MaxMP = 1, 1, 50, 50, 20, 20
	p.Str, p.Con = 18, 18

	run := func(text string) bool {
		ok := handler.HandleGMCommand(sess, p, text, deps)
		drain(sess)
		drain(otherSess)
		checkBag(t, text, p)
		return ok
	}

	// 一般玩家的指令當成聊天
	p.AccessLevel = 0
	if run(".gold 100") || total(p, world.AdenaItemID) != 0 {
		t.Fatal("一般玩家不可使用 GM 指令")
	}
	p.AccessLevel = 200
	if run("哈囉") || !run(".") || !run(".不存在的指令") {
		t.Fatal("指令判定")
	}

	run(".gold 5000")
	run(".item 40010 20")
	run(".item 35 2 +7")
	if total(p, world.AdenaItemID) != 5000 || total(p, 40010) != 20 || total(p, 35) != 2 {
		t.Fatalf("給予道具 %d %d %d", total(p, world.AdenaItemID), total(p, 40010), total(p, 35))
	}
	for _, it := range p.Inv.Items {
		if it.ItemID == 35 && it.EnchantLvl != 7 {
			t.Fatalf("強化值 %d", it.EnchantLvl)
		}
	}
	run(".level 52")
	run(".stat str 30")
	run(".spell 4")
	if p.Level != 52 || p.Str != 30 {
		t.Fatalf("等級 %d 力量 %d", p.Level, p.Str)
	}
	run(".move 33100 33100 4")
	if p.X != 33100 || p.Y != 33100 {
		t.Fatalf("座標 %d,%d", p.X, p.Y)
	}
	run(".recall 路人")
	if other.X != p.X {
		t.Fatalf("召回 %d", other.X)
	}

	run(".save")
	items, err := deps.ItemRepo.LoadByCharID(ctx, p.CharID)
	if err != nil || len(items) == 0 {
		t.Fatalf("存檔後背包 %v %v", items, err)
	}
	saved, err := deps.CharRepo.LoadByName(ctx, "管理員")
	if err != nil || saved.Level != 52 {
		t.Fatalf("存檔後角色 %+v %v", saved, err)
	}

	// 每個指令配上缺參數、壞參數、超界值與正常值
	commands := []string{
		"help", "level", "hp", "mp", "heal", "stat", "move", "warp", "teleport", "item",
		"gold", "adena", "lawful", "law", "l", "spell", "allskill", "spawn", "kill", "killall",
		"speed", "who", "goto", "recall", "exp", "class", "save", "rez", "resurrect", "ac",
		"poly", "polygfx", "undopoly", "loc", "pos", "coord", "wall", "clearwall", "weather",
		"buff", "allbuff", "clearbuff", "poison", "broken", "water", "cleartest",
		"invisible", "slottest", "slotexpand", "slotexpand2", "time",
	}
	args := []string{
		"", "x", "0", "1", "2", "3", "5", "-1", "99999999999", "路人", "不存在",
		"str 18", "dex x", "con -1", "wis 99999", "int 25", "cha 25", "luk 1",
		"1 2 3", "33000 33000 4", "33000 x", "40010 0", "40010 -5", "不存在的道具 1", "35 +127", "35 1 +x",
		"45005 3", "45005 -1", "on", "off", "damage", "silence", "para", "list", "all",
		"set 12:00", "26 60", "87 1", "king", "knight", "elf", "wizard", "darkelf", "dragon", "illusion",
		"add 5", "save 名稱", "del 名稱",
	}
	for _, cmd := range commands {
		for _, arg := range args {
			p.Dead, p.HP, p.MapID, p.X, p.Y = false, max(p.HP, 1), 4, 33000, 33000
			p.Inv = world.NewInventory()
			give(t, deps, p, 35, 1)
			run("." + cmd + " " + arg)
		}
		for _, n := range deps.World.NpcList() {
			deps.World.RemoveNpc(n.ID)
		}
	}
	run(".stresstest 5")
	run(".cleartest")
}
