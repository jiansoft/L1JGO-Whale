package handler_test

import (
	"slices"
	"testing"

	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/data/datatest"
	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/net/packet"
	"github.com/l1jgo/server/internal/persist"
	"github.com/l1jgo/server/internal/world"
)

// 妖精屬性：只有妖精能選、選過不能再選、立即存檔；init 去除屬性並忘記有屬性的妖精魔法。
func TestElfAttributeSelection(t *testing.T) {
	deps := newServerDeps(t)
	deps.Skills = must[*data.SkillTable](t)(datatest.Skills())
	ctx := t.Context()
	if _, err := deps.AccountRepo.Create(ctx, "elf", "pw-123456", "", ""); err != nil {
		t.Fatal(err)
	}
	row := &persist.CharacterRow{AccountName: "elf", Name: "妖精", Level: 30, ClassType: 2}
	if err := deps.CharRepo.Create(ctx, row); err != nil {
		t.Fatal(err)
	}
	p, sess := newPlayer(t, deps, row.ID, "妖精")
	deps.World.AddNpc(&world.NpcInfo{ID: 900, NpcID: 70000, Name: "精靈", X: p.X, Y: p.Y, MapID: p.MapID})
	act := func(action string) [][]byte {
		handler.HandleNpcAction(sess, request(int32(900), action), deps)
		return drain(sess)
	}
	stored := func() int16 {
		saved, err := deps.CharRepo.LoadByName(ctx, "妖精")
		if err != nil {
			t.Fatal(err)
		}
		return saved.ElfAttr
	}

	p.ClassType = 1 // 不是妖精
	act("fire")
	if p.ElfAttr != 0 {
		t.Fatal("非妖精不可選屬性")
	}
	p.ClassType = 2
	got := act("fire")
	if p.ElfAttr != 2 || stored() != 2 {
		t.Fatalf("選火屬性：記憶體=%d 存檔=%d", p.ElfAttr, stored())
	}
	if !slices.ContainsFunc(got, func(pk []byte) bool { return pk[0] == packet.S_OPCODE_EVENT && pk[1] == 15 && pk[2] == 1 }) {
		t.Fatal("應送出 MSG_ELF 1")
	}
	act("water")
	if p.ElfAttr != 2 {
		t.Fatal("已有屬性不可再選")
	}

	// init：有屬性的妖精魔法要忘記，無屬性的保留
	var attrSpell, plainSpell int32
	for id := int32(129); id <= 176; id++ {
		if sk := deps.Skills.Get(id); sk != nil {
			if sk.Attr != 0 && attrSpell == 0 {
				attrSpell = id
			} else if sk.Attr == 0 && plainSpell == 0 {
				plainSpell = id
			}
		}
	}
	p.KnownSpells = []int32{1, plainSpell, attrSpell}
	got = act("init")
	if p.ElfAttr != 0 || stored() != 0 || slices.Contains(p.KnownSpells, attrSpell) || !slices.Contains(p.KnownSpells, plainSpell) {
		t.Fatalf("init：屬性=%d 存檔=%d 魔法=%v", p.ElfAttr, stored(), p.KnownSpells)
	}
	spells, err := deps.CharRepo.LoadKnownSpells(ctx, "妖精")
	if err != nil || slices.Contains(spells, attrSpell) {
		t.Fatalf("魔法書存檔=%v %v", spells, err)
	}
	if !slices.ContainsFunc(got, func(pk []byte) bool { return pk[0] == packet.S_OPCODE_DEL_SPELL && pk[1] == 32 && pk[20] == 248 }) {
		t.Fatal("應送出移除魔法封包")
	}
	act("init") // 沒有屬性時無效
	act("earth")
	if p.ElfAttr != 1 {
		t.Fatalf("去除後可重新選擇：%d", p.ElfAttr)
	}
	// 沒有資料庫時仍切換記憶體狀態
	deps.CharRepo = nil
	act("init")
	if p.ElfAttr != 0 || !p.Dirty {
		t.Fatal("沒有資料庫時也要去除屬性並標記待存檔")
	}
}
