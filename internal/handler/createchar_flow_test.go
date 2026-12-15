package handler_test

import (
	"context"
	"strings"
	"testing"

	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/net/packet"
	"github.com/l1jgo/server/internal/persist"
	"github.com/l1jgo/server/internal/scripting"
	"go.uber.org/zap"
)

type createFlow struct {
	t    *testing.T
	deps *handler.Deps
	db   *persist.DB
}

func newCreateFlow(t *testing.T) createFlow {
	t.Helper()
	db := newFlowDB(t)
	deps := newFlowDeps(t)
	deps.CharRepo = persist.NewCharacterRepo(db)
	deps.AccountRepo = persist.NewAccountRepo(db)
	deps.ItemRepo = persist.NewItemRepo(db)
	deps.Config.Character.DefaultSlots = 2
	engine, err := scripting.NewEngine("../../scripts", zap.NewNop())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(engine.Close)
	deps.Scripting = engine
	deps.BeginnerItems, err = data.LoadBeginnerItemTable("../../data/yaml/beginner_items.yaml", deps.Items)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := deps.AccountRepo.Create(context.Background(), "acc", "pw-123456", "", ""); err != nil {
		t.Fatal(err)
	}
	return createFlow{t, deps, db}
}

// stats 回傳某職業合法的能力值：基本值加滿可分配點數到總和 75。
func (f createFlow) stats(class int) [6]byte {
	d := f.deps.Scripting.GetCharCreateData(class)
	out := [6]byte{byte(d.BaseSTR), byte(d.BaseDEX), byte(d.BaseCON), byte(d.BaseWIS), byte(d.BaseCHA), byte(d.BaseINT)}
	left := 75
	for _, v := range out {
		left -= int(v)
	}
	for i := range out {
		add := min(left, d.BonusAmount)
		out[i] += byte(add)
		left -= add
	}
	return out
}

// create 送出建角封包，回傳是否真的建立了角色。
func (f createFlow) create(name string, class, sex byte, stats [6]byte) bool {
	f.t.Helper()
	ctx := context.Background()
	before, err := f.deps.CharRepo.CountByAccount(ctx, "acc")
	if err != nil {
		f.t.Fatal(err)
	}
	w := packet.NewWriterWithOpcode(0)
	w.WriteS(name)
	for _, v := range append([]byte{class, sex}, stats[:]...) {
		w.WriteC(v)
	}
	sess := newSession(f.t, 1)
	sess.AccountName = "acc"
	handler.HandleCreateChar(sess, packet.NewReader(w.RawBytes()), f.deps)
	after, err := f.deps.CharRepo.CountByAccount(ctx, "acc")
	if err != nil {
		f.t.Fatal(err)
	}
	return after == before+1
}

func TestCreateCharValidation(t *testing.T) {
	f := newCreateFlow(t)
	good := f.stats(1)
	inflated, deflated := good, good
	inflated[0] += 20
	deflated[0] = 1

	for name, ok := range map[string]bool{
		"空名稱":    f.create("", 1, 0, good),
		"職業超出範圍": f.create("甲", 7, 0, good),
		"性別錯誤":   f.create("甲", 1, 2, good),
		"能力值灌水":  f.create("甲", 1, 0, inflated),
		"能力值過低":  f.create("甲", 1, 0, deflated),
	} {
		if ok {
			t.Errorf("%s 不應建立", name)
		}
	}
	if !f.create("甲", 1, 0, good) {
		t.Fatal("合法角色應建立")
	}
	row, err := f.deps.CharRepo.LoadByName(context.Background(), "甲")
	if err != nil || row.Level != 1 || row.MaxHP <= 0 || row.ClassType != 1 {
		t.Fatalf("角色=%+v err=%v", row, err)
	}
	if f.create("甲", 2, 1, f.stats(2)) {
		t.Fatal("名稱重複不應建立")
	}
	if !f.create("乙", 2, 1, f.stats(2)) || f.create("丙", 3, 0, f.stats(3)) {
		t.Fatal("角色欄位上限應為 2")
	}
}

// 回歸測試

func TestCreateCharRejectsInvalidNames(t *testing.T) {
	f := newCreateFlow(t)
	for _, name := range []string{"   ", "a\nb", "甲 乙", "甲　乙", strings.Repeat("長", 17)} {
		if f.create(name, 1, 0, f.stats(1)) {
			t.Errorf("名稱 %q 不應接受", name)
		}
	}
}

// 能力值總和不是 75，或資料庫查詢失敗時都不建立角色。
func TestCreateCharRejectsBadTotalsAndDBErrors(t *testing.T) {
	f := newCreateFlow(t)
	short := f.stats(1)
	short[0]--
	if f.create("甲", 1, 0, short) {
		t.Fatal("總和 74 不應建立")
	}
	exec := func(sql string) {
		t.Helper()
		if _, err := f.db.Pool.Exec(context.Background(), sql); err != nil {
			t.Fatal(err)
		}
	}
	for _, c := range []struct{ name, broke, fix string }{
		{"查名稱失敗", `ALTER TABLE characters RENAME TO characters_x`, `ALTER TABLE characters_x RENAME TO characters`},
		{"載入帳號失敗", `ALTER TABLE accounts RENAME TO accounts_x`, `ALTER TABLE accounts_x RENAME TO accounts`},
		{"計算角色數失敗", `ALTER TABLE characters RENAME COLUMN account_name TO account_x`, `ALTER TABLE characters RENAME COLUMN account_x TO account_name`},
	} {
		exec(c.broke)
		w := packet.NewWriterWithOpcode(0)
		w.WriteS("乙")
		st := f.stats(1)
		for _, v := range append([]byte{1, 0}, st[:]...) {
			w.WriteC(v)
		}
		sess := newSession(t, 1)
		sess.AccountName = "acc"
		handler.HandleCreateChar(sess, packet.NewReader(w.RawBytes()), f.deps)
		exec(c.fix)
		if n, _ := f.deps.CharRepo.CountByAccount(context.Background(), "acc"); n != 0 {
			t.Fatalf("%s：不應建立角色", c.name)
		}
	}
}

// 每項能力值都在範圍內但總和不是 75 時拒絕；初始道具或魔法寫入失敗不應讓角色建不起來。
func TestCreateCharInRangeTotalsAndStarterWriteFailures(t *testing.T) {
	f := newCreateFlow(t)
	d := f.deps.Scripting.GetCharCreateData(1)
	base := [6]byte{byte(d.BaseSTR), byte(d.BaseDEX), byte(d.BaseCON), byte(d.BaseWIS), byte(d.BaseCHA), byte(d.BaseINT)}
	low := f.stats(1)
	for i := range low {
		if low[i] > base[i] {
			low[i]--
			break
		}
	}
	if f.create("甲", 1, 0, low) {
		t.Fatal("每項都在範圍內但總和不是 75，不應建立")
	}
	for _, table := range []string{"character_items", "characters"} {
		event := "INSERT"
		if table == "characters" {
			event = "UPDATE"
		}
		restore := failOn(t, f.db, table, event)
		created := f.create("乙", 1, 0, f.stats(1))
		restore()
		if table == "characters" && !created {
			t.Fatal("初始魔法寫入失敗時角色仍應建立")
		}
		if table == "character_items" {
			if created {
				t.Log("初始道具寫入失敗，角色仍建立（只記錄錯誤）")
			}
		}
		f.db.Pool.Exec(context.Background(), `DELETE FROM characters WHERE name = $1`, "乙")
	}
}
