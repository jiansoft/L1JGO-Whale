package system

import (
	"context"
	"errors"
	"net/netip"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"github.com/l1jgo/server/internal/ipban"
	l1net "github.com/l1jgo/server/internal/net"
	"github.com/l1jgo/server/internal/net/packet"
	"github.com/l1jgo/server/internal/persist"
	"github.com/l1jgo/server/internal/world"
	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
	"go.uber.org/zap/zaptest/observer"
)

func TestShutdownNoticeTimes(t *testing.T) {
	var got []time.Duration
	for left := 125 * time.Minute; left > 0; {
		left = nextNotice(left)
		got = append(got, left)
	}
	want := []time.Duration{2 * time.Hour, time.Hour}
	for m := 50; m >= 10; m -= 10 {
		want = append(want, time.Duration(m)*time.Minute)
	}
	for m := 9; m >= 1; m-- {
		want = append(want, time.Duration(m)*time.Minute)
	}
	for _, s := range []int{30, 10, 5, 4, 3, 2, 1, 0} {
		want = append(want, time.Duration(s)*time.Second)
	}
	if !slices.Equal(got, want) {
		t.Fatalf("公告時間 %v\n應為 %v", got, want)
	}
}

func TestShutdownCountdown(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")
	s := NewShutdownSystem(w.deps.World)
	const tick = 200 * time.Millisecond
	notices := func(d time.Duration) int { // 每則公告是聊天與畫面中央兩個封包
		packets := len(drainSkillTestPackets(p.Session))
		for range d / tick {
			s.Update(tick)
			packets += len(drainSkillTestPackets(p.Session))
		}
		return packets / 2
	}
	finished := func() bool {
		select {
		case <-s.Done():
			return true
		default:
			return false
		}
	}

	if s.Cancel() || notices(time.Minute) != 0 {
		t.Fatal("沒有倒數時不可公告")
	}
	s.Schedule(2 * time.Minute)
	if n := notices(0); n != 1 {
		t.Fatalf("開始倒數應立刻公告，得到 %d 則", n)
	}
	if n := notices(time.Minute); n != 1 {
		t.Fatalf("剩一分鐘應公告一次，得到 %d 則", n)
	}
	if !s.Cancel() || notices(5*time.Minute) != 1 || finished() {
		t.Fatal("取消後只公告一次取消，且不可關閉")
	}

	s.Schedule(time.Minute)
	notices(0)
	if n := notices(time.Minute - tick); n != 7 || finished() {
		t.Fatalf("最後一分鐘應公告 30、10、5、4、3、2、1 秒，得到 %d 則", n)
	}
	s.Update(tick)
	if !finished() || s.Cancel() {
		t.Fatal("時間到應通知關閉，之後不能再取消")
	}
	// 主迴圈還沒處理時再次到期不可卡住
	for range 2 {
		s.Schedule(0)
		s.Update(tick)
	}
	if !finished() || finished() {
		t.Fatal("0 分鐘應立刻關閉，且只通知一次")
	}
	s.Phase()
}

type kickRecorder struct {
	accounts []string
	ips      ipban.List
}

func (k *kickRecorder) KickAccount(account string) int {
	k.accounts = append(k.accounts, account)
	if account == "已離線" {
		return 0
	}
	return 1
}

func (k *kickRecorder) AccountConnected(string) bool { return false }

func (k *kickRecorder) BlockIPs(list ipban.List) int {
	k.ips = list
	return len(list)
}

func TestBanWatch(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		core, logs := observer.New(zapcore.InfoLevel)
		kicks := &kickRecorder{}
		down := errors.New("資料庫中斷")
		ips := ipban.List{netip.MustParsePrefix("1.2.3.4/32")}
		results := []struct {
			bans Bans
			err  error
		}{{Bans{}, nil}, {Bans{}, down}, {Bans{}, down}, {Bans{[]string{"壞人", "已離線"}, ips}, nil}, {Bans{}, down}}
		calls := 0
		s := NewBanWatchSystem(kicks, func(context.Context) (Bans, error) {
			r := results[min(calls, len(results)-1)]
			calls++
			return r.bans, r.err
		}, zap.New(core))
		s.Phase()

		stop := s.Start()
		for range 30 {
			time.Sleep(time.Second)
			synctest.Wait()
			s.Update(0)
		}
		stop()
		if !slices.Equal(kicks.accounts, []string{"壞人", "已離線"}) {
			t.Fatalf("斷線的帳號 %v", kicks.accounts)
		}
		if !slices.Equal(kicks.ips, ips) {
			t.Fatalf("查詢失敗時要沿用原本封鎖的 IP，得到 %v", kicks.ips)
		}
		if warn, info := logs.FilterLevelExact(zapcore.WarnLevel).Len(), logs.FilterLevelExact(zapcore.InfoLevel).Len(); warn != 2 || info != 2 {
			t.Fatalf("每次中斷只記一次（應 2 次，得 %d），只記錄真的斷線的（帳號與 IP 各 1 次，得 %d）", warn, info)
		}
	})
}

// 查詢發生異常時只影響那一次，下一輪照常。
func TestBanWatchSurvivesPanic(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		kicks, calls := &kickRecorder{}, 0
		s := NewBanWatchSystem(kicks, func(context.Context) (Bans, error) {
			if calls++; calls == 1 {
				panic("查詢異常")
			}
			return Bans{Accounts: []string{"壞人"}}, nil
		}, zap.NewNop())
		stop := s.Start()
		time.Sleep(2*banCheckInterval + time.Second)
		synctest.Wait()
		s.Update(0)
		stop()
		if !slices.Equal(kicks.accounts, []string{"壞人"}) {
			t.Fatalf("斷線的帳號 %v", kicks.accounts)
		}
	})
}

// 主迴圈已停止、沒有人接收結果，或查詢進行到一半時，停止都不可卡住。
func TestBanWatchStopsWhileBusy(t *testing.T) {
	for name, fetch := range map[string]func(context.Context) (Bans, error){
		"結果沒人接收": func(context.Context) (Bans, error) { return Bans{Accounts: []string{"a"}}, nil },
		"查詢中":    func(ctx context.Context) (Bans, error) { <-ctx.Done(); return Bans{}, ctx.Err() },
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				core, logs := observer.New(zapcore.WarnLevel)
				stop := NewBanWatchSystem(&kickRecorder{}, fetch, zap.New(core)).Start()
				time.Sleep(banCheckInterval + time.Second)
				synctest.Wait()
				stop()
				if logs.Len() != 0 {
					t.Fatalf("正常停止不是失敗：%v", logs.All())
				}
			})
		})
	}
}

func TestKickAccount(t *testing.T) {
	store := l1net.NewSessionStore()
	add := func(id uint64, account string, state packet.SessionState) *l1net.Session {
		sess := newSkillTestSession(t, id)
		sess.AccountName = account
		sess.SetState(state)
		store.Add(sess)
		return sess
	}
	playing, selecting := add(1, "壞人", packet.StateInWorld), add(2, "壞人", packet.StateAuthenticated)
	other := add(3, "好人", packet.StateInWorld)
	s := &InputSystem{store: store}
	if n := s.KickAccount("壞人"); n != 2 || !playing.IsClosed() || !selecting.IsClosed() || other.IsClosed() {
		t.Fatalf("應斷開同帳號的兩條連線，得到 %d", n)
	}
	if n := s.KickAccount("壞人"); n != 0 {
		t.Fatalf("已斷線的不重複處理，得到 %d", n)
	}
	if !s.AccountConnected("壞人") || !s.AccountConnected("好人") || s.AccountConnected("沒上線") {
		t.Fatal("還沒收拾完的連線仍佔著帳號")
	}
}

// 封鎖 IP 時，已經連上的（包含還沒登入的）都要斷線。
func TestBlockIPs(t *testing.T) {
	store := l1net.NewSessionStore()
	add := func(id uint64, ip string) *l1net.Session {
		sess := newSkillTestSession(t, id)
		sess.IP = ip
		store.Add(sess)
		return sess
	}
	first, second, other := add(1, "1.2.3.4:50001"), add(2, "1.2.3.4:50002"), add(3, "1.2.3.5:50001")
	s := &InputSystem{store: store, netServer: &l1net.Server{}}
	if n := s.BlockIPs(nil); n != 0 {
		t.Fatalf("空名單不可踢人，得到 %d", n)
	}
	if n := s.BlockIPs(ipban.List{netip.MustParsePrefix("1.2.3.4/32")}); n != 2 || !first.IsClosed() || !second.IsClosed() || other.IsClosed() {
		t.Fatalf("只斷開封鎖的 IP，得到 %d", n)
	}
}

func TestFetchBans(t *testing.T) {
	db := newFlowDB(t)
	ctx := t.Context()
	accounts, ips := persist.NewAccountRepo(db), persist.NewIPBanRepo(db)
	if _, err := accounts.Create(ctx, "bad", "pw-123456", "", ""); err != nil {
		t.Fatal(err)
	}
	if err := errors.Join(accounts.SetOnline(ctx, "bad", true), accounts.SetBanned(ctx, "bad", true),
		ips.Add(ctx, netip.MustParsePrefix("1.2.3.0/24"), "", "")); err != nil {
		t.Fatal(err)
	}
	bans, err := FetchBans(accounts, ips)(ctx)
	if err != nil || !slices.Equal(bans.Accounts, []string{"bad"}) || !bans.IPs.Contains("1.2.3.9") {
		t.Fatalf("封鎖名單 %+v %v", bans, err)
	}
	if _, err := FetchBans(persist.NewAccountRepo(closedDB(t)), ips)(ctx); err == nil {
		t.Fatal("查詢失敗要回報")
	}
}

// 一位玩家的資料壞掉時，其他玩家仍要存檔，且 WAL 不可標成已處理。
func TestSaveAllPlayersSurvivesBrokenPlayer(t *testing.T) {
	db := newFlowDB(t)
	w := newFullWorld(t)
	ctx := t.Context()
	chars, items, wal := persist.NewCharacterRepo(db), persist.NewItemRepo(db), persist.NewWALRepo(db)
	if _, err := persist.NewAccountRepo(db).Create(ctx, "a", "pw-123456", "", ""); err != nil {
		t.Fatal(err)
	}
	core, logs := observer.New(zapcore.ErrorLevel)
	sys := NewPersistenceSystem(w.deps.World, chars, items, persist.NewBuffRepo(db), wal, zap.New(core), 10)
	var ids []int32
	for i, name := range []string{"甲", "壞", "乙"} {
		row := &persist.CharacterRow{AccountName: "a", Name: name, Level: 1}
		if err := chars.Create(ctx, row); err != nil {
			t.Fatal(err)
		}
		p := w.player(t, row.ID, name)
		give(t, w.deps, p, world.AdenaItemID, 100)
		if i == 1 {
			p.Inv = nil
			continue
		}
		ids = append(ids, row.ID)
	}
	if err := wal.WriteWAL(ctx, []persist.WALEntry{{TxType: "shop"}}); err != nil {
		t.Fatal(err)
	}
	sys.SaveAllPlayers()
	for _, id := range ids {
		if rows, err := items.LoadByCharID(ctx, id); err != nil || len(rows) != 1 || rows[0].Count != 100 {
			t.Errorf("角色 %d 沒有存檔：%v %v", id, rows, err)
		}
	}
	if logs.FilterMessage("角色資料異常，無法存檔").Len() != 1 {
		t.Errorf("日誌 %v", logs.All())
	}
	if id, err := wal.LatestUnprocessedID(ctx); err != nil || id == 0 {
		t.Errorf("有人沒存到時 WAL 不可標成已處理：id=%d err=%v", id, err)
	}
}
