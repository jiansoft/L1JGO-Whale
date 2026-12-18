package system

import (
	"testing"

	"github.com/l1jgo/server/internal/persist"
	"github.com/l1jgo/server/internal/world"
	"go.uber.org/zap"
)

// 自動存檔分散到一輪的各 tick；WAL 只在整輪成功後標記到輪開始時的最大 id。
func TestAutoSaveSpreadsAcrossTicks(t *testing.T) {
	db := newFlowDB(t)
	w := newFullWorld(t)
	ctx := t.Context()
	chars, items, wal := persist.NewCharacterRepo(db), persist.NewItemRepo(db), persist.NewWALRepo(db)
	accounts := persist.NewAccountRepo(db)
	var players []*world.PlayerInfo
	for _, name := range []string{"一", "二", "三"} {
		if _, err := accounts.Create(ctx, name, "pw-123456", "", ""); err != nil {
			t.Fatal(err)
		}
		row := &persist.CharacterRow{AccountName: name, Name: name, Level: 1}
		if err := chars.Create(ctx, row); err != nil {
			t.Fatal(err)
		}
		players = append(players, w.player(t, row.ID, name))
	}
	sys := NewPersistenceSystem(w.deps.World, chars, items, persist.NewBuffRepo(db), wal, zap.NewNop(), 2)
	writeWAL := func() {
		t.Helper()
		if err := wal.WriteWAL(ctx, []persist.WALEntry{{TxType: "trade", FromChar: players[0].CharID, ToChar: players[1].CharID, GoldAmount: 1}}); err != nil {
			t.Fatal(err)
		}
	}
	pending := func() int64 {
		t.Helper()
		id, err := wal.LatestUnprocessedID(ctx)
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	dirtyAll := func() {
		for _, p := range players {
			p.Dirty = true
		}
	}

	// 3 位玩家、一輪 2 ticks：第一個 tick 存 2 位（進位），第二個 tick 存 1 位
	dirtyAll()
	writeWAL()
	before := pending()
	sys.Update(0)
	if players[0].Dirty || players[1].Dirty || !players[2].Dirty {
		t.Fatal("第一個 tick 應依 CharID 存前兩位")
	}
	writeWAL() // 輪中途寫入：已存過的玩家還沒包含這筆異動
	sys.Update(0)
	if players[2].Dirty {
		t.Fatal("第二個 tick 應存完剩下的玩家")
	}
	if got := pending(); got <= before {
		t.Fatalf("輪中途寫入的 WAL 不可被標記：剩 %d，輪開始時 %d", got, before)
	}

	// 下一輪：中途下線的玩家略過；整輪成功後連上一輪中途那筆也標記
	dirtyAll()
	w.deps.World.RemovePlayer(players[2].SessionID)
	sys.Update(0)
	sys.Update(0)
	if pending() != 0 {
		t.Fatal("整輪成功後應標記本輪開始前的 WAL")
	}

	// 有人存檔失敗的一輪不標記 WAL，變更標記保留
	dirtyAll()
	writeWAL()
	restore := failOn(t, db, "characters", "UPDATE")
	sys.Update(0)
	sys.Update(0)
	restore()
	if pending() == 0 || !players[0].Dirty {
		t.Fatal("存檔失敗的一輪不可標記 WAL")
	}
	// 關機存檔全部成功才標記全部
	sys.SaveAllPlayers()
	if pending() != 0 || players[0].Dirty {
		t.Fatal("關機存檔成功後應標記全部 WAL")
	}
}

// 讀不到 WAL 進度時，這一輪照常存檔但不標記；間隔設 0 時當成每 tick 一輪。
func TestAutoSaveWALProgressFailure(t *testing.T) {
	w := newFullWorld(t)
	db := closedDB(t)
	sys := NewPersistenceSystem(w.deps.World, persist.NewCharacterRepo(db), persist.NewItemRepo(db), persist.NewBuffRepo(db), persist.NewWALRepo(db), zap.NewNop(), 0)
	p := w.player(t, 1, "甲")
	p.Dirty = true
	sys.Update(0)
	if !sys.failed || sys.ticksLeft != 0 || !p.Dirty {
		t.Fatalf("WAL 讀取失敗應記為失敗：failed=%v ticksLeft=%d", sys.failed, sys.ticksLeft)
	}
	none := NewPersistenceSystem(w.deps.World, persist.NewCharacterRepo(db), persist.NewItemRepo(db), nil, nil, zap.NewNop(), 1)
	none.Update(0)
	none.SaveAllPlayers()
}
