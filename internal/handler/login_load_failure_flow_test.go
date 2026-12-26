package handler_test

// 登入時的道具與角色資料安全：讀不到就不可進遊戲，空背包不可重領金幣。

import (
	"slices"
	"testing"

	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/persist"
	"github.com/l1jgo/server/internal/world"
)

// enterDeps 建立可完成進入世界流程的依賴與一名角色。
func enterDeps(t *testing.T) (*handler.Deps, *persist.DB, *persist.CharacterRow) {
	t.Helper()
	deps := accountDeps(t)
	db := newFlowDB(t)
	deps.CharRepo, deps.ItemRepo, deps.BuffRepo = persist.NewCharacterRepo(db), persist.NewItemRepo(db), persist.NewBuffRepo(db)
	deps.QuestRepo = persist.NewQuestRepo(db)
	deps.AccountRepo = persist.NewAccountRepo(db)
	if _, err := deps.AccountRepo.Create(t.Context(), "acc", "pw-123456", "", ""); err != nil {
		t.Fatal(err)
	}
	row := &persist.CharacterRow{AccountName: "acc", Name: "勇者", ClassType: 1, Level: 50, HighLevel: 50,
		HP: 100, MaxHP: 100, MP: 10, MaxMP: 10, X: 33442, Y: 32797, MapID: 4, Food: 100,
		Str: 18, Dex: 12, Con: 14, Wis: 12, Intel: 10, Cha: 12}
	if err := deps.CharRepo.Create(t.Context(), row); err != nil {
		t.Fatal(err)
	}
	return deps, db, row
}

func enter(t *testing.T, deps *handler.Deps, id uint64) *world.PlayerInfo {
	t.Helper()
	sess := newSession(t, id)
	sess.AccountName = "acc"
	handler.HandleEnterWorld(sess, request("勇者"), deps)
	return deps.World.GetBySession(id)
}

// 魔杖剩幾次就是幾次，重新登入不會補滿。
func TestEnterWorldKeepsWandCharges(t *testing.T) {
	deps, db, row := enterDeps(t)
	for _, charges := range []int{0, 3} {
		if _, err := db.Pool.Exec(t.Context(),
			`INSERT INTO character_items (char_id, item_id, count, charge_count) VALUES ($1, 40007, 1, $2)`, row.ID, charges); err != nil {
			t.Fatal(err)
		}
	}
	p := enter(t, deps, 1)
	if p == nil {
		t.Fatal("進入世界失敗")
	}
	var got []int16
	for _, it := range p.Inv.Items {
		if it.ItemID == 40007 {
			got = append(got, it.ChargeCount)
		}
	}
	slices.Sort(got)
	if !slices.Equal(got, []int16{0, 3}) {
		t.Fatalf("登入後的次數 %v", got)
	}
}

func TestEnterWorldRefusedWhenCharacterDataCannotLoad(t *testing.T) {
	for _, table := range []string{"character_items", "character_buffs", "character_quests"} {
		t.Run(table, func(t *testing.T) {
			deps, db, _ := enterDeps(t)
			if _, err := db.Pool.Exec(t.Context(), "ALTER TABLE "+table+" RENAME TO moved_away"); err != nil {
				t.Fatal(err)
			}
			if p := enter(t, deps, 1); p != nil {
				t.Fatalf("%s 讀取失敗仍進入世界：背包 %d 件", table, p.Inv.Size())
			}
		})
	}
	for _, column := range []string{"known_spells", "bookmarks", "map_times"} {
		t.Run(column, func(t *testing.T) {
			deps, db, _ := enterDeps(t)
			// 型別改成陣列讓解析失敗，角色主資料仍讀得到
			if _, err := db.Pool.Exec(t.Context(), "ALTER TABLE characters ALTER COLUMN "+column+" DROP DEFAULT, ALTER COLUMN "+column+" TYPE text USING 'x'"); err != nil {
				t.Fatal(err)
			}
			if enter(t, deps, 1) != nil {
				t.Fatalf("%s 讀取失敗仍進入世界", column)
			}
		})
	}
}

// 建角時已發過起始金幣，背包清空後重新登入不可再領。
func TestEnterWorldDoesNotRegrantGoldForEmptyBag(t *testing.T) {
	deps, _, _ := enterDeps(t)
	p := enter(t, deps, 1)
	if p == nil {
		t.Fatal("應能進入世界")
	}
	if n := total(p, world.AdenaItemID); n != 0 {
		t.Fatalf("空背包角色登入拿到 %d 金幣", n)
	}
}
