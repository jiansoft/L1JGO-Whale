package handler_test

// 進入世界的資料在背景讀：主迴圈不等資料庫，讀的時候角色被改過、連線斷了或發生異常都要處理好。

import (
	"testing"
	"time"

	"github.com/l1jgo/server/internal/handler"
	l1net "github.com/l1jgo/server/internal/net"
	"github.com/l1jgo/server/internal/persist"
	"github.com/l1jgo/server/internal/world"
)

// entryFlow 是背景讀取角色資料的測試環境。
type entryFlow struct {
	*handler.Deps
	db  *persist.DB
	row *persist.CharacterRow
}

func newEntryFlow(t *testing.T) entryFlow {
	t.Helper()
	deps, db, row := enterDeps(t)
	deps.Logins = handler.NewLoginWorker(deps, 0)
	return entryFlow{deps, db, row}
}

// start 要求進入世界，還沒有輪詢。
func (f entryFlow) start(t *testing.T, id uint64) *l1net.Session {
	t.Helper()
	sess := newSession(t, id)
	sess.AccountName = "acc"
	handler.HandleEnterWorld(sess, request("勇者"), f.Deps)
	if !sess.Held || f.World.GetBySession(id) != nil {
		t.Fatal("要在背景讀資料，主迴圈不等")
	}
	return sess
}

// waitOnline 等資料庫裡的上線紀錄變成 want；背景讀完資料時會記錄上線。
func (f entryFlow) waitOnline(t *testing.T, want bool) {
	t.Helper()
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(time.Millisecond) {
		var online bool
		if err := f.db.Pool.QueryRow(t.Context(), `SELECT online_status FROM characters WHERE id = $1`, f.row.ID).Scan(&online); err != nil {
			t.Fatal(err)
		}
		if online == want {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("上線紀錄一直不是 %v", want)
		}
	}
}

func TestEnterWorldLoadsInBackground(t *testing.T) {
	f := newEntryFlow(t)
	if err := f.CharRepo.SaveCharConfig(t.Context(), f.row.ID, []byte{1, 2, 3}); err != nil {
		t.Fatal(err)
	}
	sess := f.start(t, 1)
	waitLogin(t, f.Logins, func() bool { return !sess.Held })
	p := f.World.GetBySession(1)
	if p == nil || p.Name != "勇者" || p.X != f.row.X || sess.CharName != "勇者" || !p.Dirty {
		t.Fatalf("進入世界的角色 %+v", p)
	}
	if sess.OutQueue.Len() == 0 {
		t.Error("進入世界的封包要馬上送出")
	}
	f.waitOnline(t, true)
}

// 資料讀好、還沒進入世界時被趕出血盟：要重讀，不能帶著舊的血盟進去，存檔時又寫回資料庫。
func TestEnterWorldReloadsAfterOfflineEdit(t *testing.T) {
	f := newEntryFlow(t)
	clans := persist.NewClanRepo(f.db)
	clanID, err := clans.CreateClan(t.Context(), f.row.ID, "勇者", "舊盟", 1)
	if err != nil {
		t.Fatal(err)
	}
	sess := f.start(t, 1)
	f.waitOnline(t, true)
	if err := clans.RemoveMember(t.Context(), clanID, f.row.ID); err != nil {
		t.Fatal(err)
	}
	waitLogin(t, f.Logins, func() bool { return !sess.Held })
	if p := f.World.GetBySession(1); p == nil || p.ClanID != 0 || p.ClanName != "" {
		t.Fatalf("要用被改過之後的資料：%+v", p)
	}
}

// 讀資料時斷線：不進入世界，也不留下上線紀錄；同一個角色已經從別的連線進來時不能動他的紀錄。
func TestEnterWorldAbandonedWhileLoading(t *testing.T) {
	f := newEntryFlow(t)
	sess := f.start(t, 1)
	f.waitOnline(t, true)
	sess.Close()
	for f.World.GetBySession(1) == nil {
		f.Logins.Poll()
		var online bool
		if err := f.db.Pool.QueryRow(t.Context(), `SELECT online_status FROM characters WHERE id = $1`, f.row.ID).Scan(&online); err != nil {
			t.Fatal(err)
		}
		if !online {
			break
		}
	}
	if f.World.GetBySession(1) != nil {
		t.Fatal("斷線的不能進入世界")
	}

	late := f.start(t, 2)
	f.waitOnline(t, true)
	late.Close()
	f.World.AddPlayer(&world.PlayerInfo{SessionID: 3, Session: newSession(t, 3), CharID: f.row.ID, Name: "勇者", Inv: world.NewInventory()})
	time.Sleep(50 * time.Millisecond) // 讓背景把結果交出來
	f.Logins.Poll()
	f.waitOnline(t, true)
}

// 讀資料時發生異常：中斷這條連線，名額要還回來，別人還能進來。
func TestEnterWorldSurvivesPanic(t *testing.T) {
	f := newEntryFlow(t)
	repo := f.BuffRepo
	f.BuffRepo = persist.NewBuffRepo(nil) // 沒有資料庫，查詢會 panic
	for id := range uint64(6) {           // 比同時讀取的上限多
		sess := f.start(t, id+1)
		waitLogin(t, f.Logins, func() bool { return sess.IsClosed() })
	}
	f.BuffRepo = repo
	f.start(t, 9)
	waitLogin(t, f.Logins, func() bool { return f.World.GetBySession(9) != nil })
}

// 密碼對了之後角色清單也先在背景讀好；有角色等到期限要刪除的，由主迴圈處理。
func TestCharacterListLoadsInBackground(t *testing.T) {
	for name, deletedAt := range map[string]string{"一般": "NULL", "等待刪除": "NOW() + INTERVAL '1 day'", "到期": "NOW() - INTERVAL '1 day'"} {
		t.Run(name, func(t *testing.T) {
			f := newEntryFlow(t)
			if _, err := f.db.Pool.Exec(t.Context(), `UPDATE characters SET deleted_at = `+deletedAt); err != nil {
				t.Fatal(err)
			}
			sess := login(t, f.Deps, 1, "acc", "pw-123456")
			waitLogin(t, f.Logins, func() bool { return sess.AccountName == "acc" })
			want := 1
			if name == "到期" {
				want = 0
			}
			packs := 0
			for _, p := range drain(sess) {
				if p[0] == 93 { // S_CHARACTER_INFO
					packs++
				}
			}
			if packs != want {
				t.Errorf("清單有 %d 個角色，應該是 %d", packs, want)
			}
		})
	}
}
