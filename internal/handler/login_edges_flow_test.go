package handler_test

import (
	"slices"
	"testing"

	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/net/packet"
	"github.com/l1jgo/server/internal/persist"
	"go.uber.org/zap"
)

// 上線紀錄寫不進去、道具表少了一種道具，都不能擋住登入，也不能弄丟其他道具。
func TestLoginSurvivesSmallProblems(t *testing.T) {
	deps, db, row := enterDeps(t)
	if err := deps.ItemRepo.AddNewItems(t.Context(), row.ID, []persist.NewItem{{ItemID: 999999, Count: 1}, {ItemID: 40010, Count: 3}}); err != nil {
		t.Fatal(err)
	}
	restore := failOn(t, db, "characters", "UPDATE")
	p := enter(t, deps, 1)
	restore()
	if p == nil {
		t.Fatal("登入失敗")
	}
	if potion := p.Inv.FindByItemID(40010); potion == nil || potion.Count != 3 || p.Inv.FindByItemID(999999) != nil {
		t.Error("認得的道具要在，不認得的略過")
	}

	reg := packet.NewRegistry(zap.NewNop())
	handler.RegisterAll(reg, deps)
	drain(p.Session)
	if err := reg.Dispatch(p.Session, packet.StateInWorld, []byte{packet.C_OPCODE_ALIVE, 0, 0, 0}); err != nil || !hasOpcode(drain(p.Session), packet.S_OPCODE_TIME) {
		t.Errorf("保持連線時要對時：%v", err)
	}
}

func TestMageStartsWithSpells(t *testing.T) {
	f := newCreateFlow(t)
	if !f.create("甲", 3, 0, f.stats(3)) {
		t.Fatal("建不出法師")
	}
	known, err := f.deps.CharRepo.LoadKnownSpells(t.Context(), "甲")
	if want := f.deps.Scripting.GetCharCreateData(3).InitialSpells; err != nil || len(known) != len(want) {
		t.Errorf("初始魔法 = %v（%v），應該是 %v", known, err, want)
	}
	defer failOn(t, f.db, "characters", "UPDATE OF known_spells")()
	if !f.create("乙", 3, 0, f.stats(3)) {
		t.Error("魔法存不進去時角色還是要建立")
	}
}

func TestGMSaveReportsAfterSpellFailure(t *testing.T) {
	deps, p, sess, _ := newGMSweep(t)
	defer failOn(t, connectFlowDB(t), "characters", "UPDATE OF known_spells")()
	out := gmRunner(t, deps, p, sess)(".save")
	if len(out) == 0 {
		t.Error("沒有回報存檔結果")
	}
}

// 資料庫裡沒有這間小屋時不收稅。
func TestHouseTaxWithoutRecord(t *testing.T) {
	e := newEstate(t)
	lord := e.lord(t, 1, "屋主", houseID, 5000)
	if _, err := connectFlowDB(t).Pool.Exec(t.Context(), `TRUNCATE houses CASCADE`); err != nil {
		t.Fatal(err)
	}
	handler.HandleNpcAction(lord.Session, request(keeperObj, "payfee"), e.deps)
	if adena(lord) != 5000 || slices.ContainsFunc(drain(lord.Session), func(b []byte) bool { return len(b) == 0 }) {
		t.Errorf("金幣剩 %d", adena(lord))
	}
}
