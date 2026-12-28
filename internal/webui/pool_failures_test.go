package webui

import (
	"testing"
)

// DSN 無法解析，或連線池已關閉時，建立連線池與寫入都要回錯誤。
func TestPoolsReportBadDSNAndClosedPool(t *testing.T) {
	ctx := t.Context()
	if _, err := newStore(ctx, "postgres://%zz"); err == nil {
		t.Error("無法解析的 DSN：唯讀連線池要回錯誤")
	}
	if _, err := newPGWriter(ctx, "postgres://%zz"); err == nil {
		t.Error("無法解析的 DSN：寫入連線池要回錯誤")
	}

	dsn, _ := testSchemaDSN(t)
	w, err := newPGWriter(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	w.pool.Close()
	if err := w.add(ctx, nil); err != nil {
		t.Errorf("空的新增不碰資料庫：%v", err)
	}
	if err := w.add(ctx, []warehouseAdd{{Account: "x", ItemID: 1, Count: 1}}); err == nil {
		t.Error("連線池關閉時新增要回錯誤")
	}
	if _, err := w.removeBag(ctx, 1, []int32{1}); err == nil {
		t.Error("連線池關閉時刪除背包要回錯誤")
	}
	if _, err := w.remove(ctx, "x", []int32{1}); err == nil {
		t.Error("連線池關閉時刪除倉庫要回錯誤")
	}
	if err := w.setStats(ctx, 1, map[string]int64{"str": 1}); err == nil {
		t.Error("連線池關閉時改能力值要回錯誤")
	}
	if err := w.setBuffs(ctx, 1, buffChange{}); err == nil {
		t.Error("連線池關閉時改狀態要回錯誤")
	}

	st, err := newStore(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	st.pool.Close()
	reads := map[string]func() error{
		"統計":    func() error { _, e := st.stats(ctx); return e },
		"職業統計":  func() error { _, e := st.classCounts(ctx); return e },
		"等級統計":  func() error { _, e := st.levelCounts(ctx); return e },
		"角色總數":  func() error { _, e := st.characterCount(ctx, ""); return e },
		"角色列表":  func() error { _, e := st.characters(ctx, "", "", "", 10, 0); return e },
		"角色":    func() error { _, e := st.character(ctx, 1); return e },
		"背包":    func() error { _, e := st.inventory(ctx, 1); return e },
		"倉庫":    func() error { _, e := st.warehouse(ctx, "x"); return e },
		"狀態":    func() error { _, e := st.buffs(ctx, 1); return e },
		"任務":    func() error { _, e := st.quests(ctx, 1); return e },
		"寵物":    func() error { _, e := st.pets(ctx, 1); return e },
		"血盟":    func() error { _, e := st.clans(ctx); return e },
		"單一血盟":  func() error { _, e := st.clan(ctx, 1); return e },
		"血盟成員數": func() error { _, _, e := st.clanMemberCounts(ctx, 1); return e },
		"血盟成員":  func() error { _, e := st.clanMembers(ctx, 1, "", "", 10, 0); return e },
	}
	for name, read := range reads {
		if err := read(); err == nil {
			t.Errorf("%s：連線池關閉時要回錯誤", name)
		}
	}
}
