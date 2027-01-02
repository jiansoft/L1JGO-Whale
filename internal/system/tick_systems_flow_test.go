package system

// 每 tick 執行的系統：NPC 喊話、限時地圖、連線輸入。

import (
	"net"
	"slices"
	"testing"
	"time"

	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/handler"
	l1net "github.com/l1jgo/server/internal/net"
	"github.com/l1jgo/server/internal/net/packet"
	"github.com/l1jgo/server/internal/persist"
	"github.com/l1jgo/server/internal/world"
	"go.uber.org/zap"
	"go.uber.org/zap/zaptest/observer"
)

func TestNpcChatSequence(t *testing.T) {
	w := newFullWorld(t)
	w.player(t, 1, "甲")
	s := NewNpcChatSystem(w.deps.World, w.deps)
	s.Phase()
	run := func(n int) {
		for range n {
			s.Update(200 * time.Millisecond)
			w.drain()
		}
	}

	// 克特：五句、間隔 5 秒、不重複
	kurt := w.npc(t, 45600, sweepX+2, sweepY)
	run(1)
	if !kurt.ChatActive || kurt.ChatStep != 1 {
		t.Fatalf("出現時應開始說話：active=%v step=%d", kurt.ChatActive, kurt.ChatStep)
	}
	run(5 * 25)
	if kurt.ChatActive || kurt.ChatStep != 5 {
		t.Errorf("五句說完應停止：active=%v step=%d", kurt.ChatActive, kurt.ChatStep)
	}

	// 西瑪：延遲 15 秒後大喊，之後每 20 秒重複
	sima := w.npc(t, 45464, sweepX+3, sweepY)
	run(1)
	if sima.ChatStep != 0 || sima.ChatDelayTicks == 0 {
		t.Fatalf("應先延遲：step=%d delay=%d", sima.ChatStep, sima.ChatDelayTicks)
	}
	run(75)
	if sima.ChatStep != 0 || sima.ChatRepeatTicks == 0 {
		t.Errorf("說完應進入重複等待：step=%d repeat=%d", sima.ChatStep, sima.ChatRepeatTicks)
	}
	run(101)
	if !sima.ChatActive {
		t.Error("重複型的喊話不應停止")
	}

	// 被攻擊時只觸發一次；表裡沒有對應資料就不啟動
	var attacked int32
	for id := int32(1); id < 200000 && attacked == 0; id++ {
		if w.deps.NpcChats.Get(id, data.ChatTimingUnderAttack) != nil && w.deps.Npcs.Get(id) != nil {
			attacked = id
		}
	}
	if attacked != 0 {
		n := w.npc(t, attacked, sweepX+4, sweepY)
		StartNpcChat(n, data.ChatTimingUnderAttack, w.deps.NpcChats)
		n.ChatStep = 9
		StartNpcChat(n, data.ChatTimingUnderAttack, w.deps.NpcChats)
		if n.ChatStep != 9 {
			t.Error("被攻擊的喊話只應觸發一次")
		}
	}
	plain := w.npc(t, 45005, sweepX+5, sweepY)
	StartNpcChat(plain, data.ChatTimingDead, w.deps.NpcChats)
	StartNpcChat(plain, data.ChatTimingDead, nil)
	if plain.ChatActive {
		t.Error("沒有喊話資料不應啟動")
	}
	// 喊話進行中資料被移除時要停止
	kurt.ChatActive, kurt.ChatTiming = true, 99
	run(1)
	if kurt.ChatActive {
		t.Error("找不到資料時應停止")
	}
	if msToTicks(0) != 0 || msToTicks(1) != 1 || msToTicks(1000) != 5 {
		t.Error("毫秒換算錯誤")
	}
}

// 預設沒有限時：今天待了很久的人照樣能一直待在地監。
func TestDungeonsUnlimitedByDefault(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")
	s := NewMapTimerSystem(w.deps.World, w.deps)
	grp := handler.GetMapTimerGroup(11)
	w.deps.World.UpdatePosition(p.SessionID, 32728, 32724, 11, 0)
	p.MapTimeUsed = map[int]int{grp.OrderID: grp.MaxTimeSec}
	s.OnEnterTimedMap(p, 11)
	for range 15 {
		s.Update(200 * time.Millisecond)
		w.drain()
	}
	if p.MapID != 11 || p.MapTimeUsed[grp.OrderID] != grp.MaxTimeSec {
		t.Errorf("沒有限時卻被送到圖 %d，已用 %d 秒", p.MapID, p.MapTimeUsed[grp.OrderID])
	}
}

func TestMapTimerExpiresAndResets(t *testing.T) {
	w := newFullWorld(t)
	w.deps.Config.Gameplay.DungeonTimeLimit = true
	w.deps.CharRepo = persist.NewCharacterRepo(newFlowDB(t)) // 跨日重置會清資料庫
	p := w.player(t, 1, "甲")
	s := NewMapTimerSystem(w.deps.World, w.deps)
	s.Phase()
	grp := handler.GetMapTimerGroup(30)
	if grp == nil {
		t.Fatal("地圖 30 應是限時地圖")
	}
	w.deps.World.UpdatePosition(p.SessionID, 32700, 32800, 30, 0)
	p.MapTimeUsed = map[int]int{grp.OrderID: grp.MaxTimeSec - 2}
	s.OnEnterTimedMap(p, 30)
	if p.MapTimerGroupIdx != grp.OrderID || p.MapTimerRemaining != 2 {
		t.Fatalf("剩餘=%d", p.MapTimerRemaining)
	}
	// 死亡時不扣時間
	p.Dead = true
	if s.TickMapTimer(p) || p.MapTimerRemaining != 2 {
		t.Error("死亡時不應計時")
	}
	p.Dead = false
	for range 15 { // 5 tick 為一秒
		s.Update(200 * time.Millisecond)
		w.drain()
	}
	if p.MapID != grp.ExitMapID || p.X != grp.ExitX || p.Y != grp.ExitY {
		t.Errorf("時間到應傳送出去：(%d,%d,%d)", p.X, p.Y, p.MapID)
	}

	// 用完時間的人再進去剩 0；離開地圖停止計時
	s.OnEnterTimedMap(p, 30)
	if p.MapTimerRemaining != 0 {
		t.Errorf("剩餘=%d", p.MapTimerRemaining)
	}
	s.OnEnterTimedMap(p, 4)
	if p.MapTimerGroupIdx != -1 || s.TickMapTimer(p) {
		t.Error("離開後不應再計時")
	}

	// 跨日重置；仍在限時地圖的人重新開始計時
	w.deps.World.UpdatePosition(p.SessionID, 32700, 32800, 30, 0)
	s.lastDay = -1
	s.Update(200 * time.Millisecond)
	if p.MapTimeUsed[grp.OrderID] != 0 || p.MapTimerRemaining != grp.MaxTimeSec {
		t.Errorf("跨日後已用=%d 剩餘=%d", p.MapTimeUsed[grp.OrderID], p.MapTimerRemaining)
	}
}

// 很多人同時斷線時要分批處理，每次輪詢至少處理一位；時間足夠時一次做完。
func TestInputSystemSpreadsMassDisconnect(t *testing.T) {
	tests := []struct {
		name   string
		budget time.Duration
		want   []int // 每次輪詢後剩下的連線數
	}{
		{"時間用完就留到下一次", 0, []int{3, 2, 1, 0}},
		{"時間足夠時一次做完", time.Minute, []int{1, 1}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := newDisconnectFlow(t)
			srv, err := l1net.NewServer("127.0.0.1:0", 16, 64, 0, f.deps.Log)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(srv.Shutdown)
			store := l1net.NewSessionStore()
			in := NewInputSystem(srv, packet.NewRegistry(f.deps.Log), store, 8, f.deps.AccountRepo, f.deps.CharRepo, f.deps.ItemRepo,
				f.deps.BuffRepo, f.deps.World, f.deps.MapData, nil, f.deps.Log)
			in.disconnectBudget = tt.budget
			for id := range uint64(4) {
				sess := newSkillTestSession(t, 7001+id)
				store.Add(sess)
				if id > 0 || tt.budget == 0 { // 第二種情況留一個人在線上
					sess.Close()
				}
			}
			for i, want := range tt.want {
				in.Update(0)
				if store.Len() != want {
					t.Fatalf("第 %d 次輪詢後剩 %d 條連線，應為 %d", i+1, store.Len(), want)
				}
			}
		})
	}
}

// 日誌要看得出哪種封包最花時間，回報過的不再算一次；處理太久的封包馬上寫下來。
func TestInputSystemCosts(t *testing.T) {
	core, logs := observer.New(zap.WarnLevel)
	log := zap.New(core)
	srv, err := l1net.NewServer("127.0.0.1:0", 16, 64, 0, log)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(srv.Shutdown)
	reg := packet.NewRegistry(log)
	for opcode, spent := range map[byte]time.Duration{packet.C_OPCODE_MOVE: 200, packet.C_OPCODE_CHANGE_DIRECTION: 50, packet.C_OPCODE_ATTACK: 1} {
		reg.Register(opcode, []packet.SessionState{packet.StateHandshake}, func(sess any, _ *packet.Reader) {
			time.Sleep(spent * time.Millisecond)
			sess.(*l1net.Session).Send([]byte{1})
		})
	}
	store := l1net.NewSessionStore()
	in := NewInputSystem(srv, reg, store, 8, nil, nil, nil, nil, world.NewState(), nil, nil, log)
	conn, other := net.Pipe()
	t.Cleanup(func() { conn.Close(); other.Close() })
	sess := l1net.NewSession(conn, 1, 8, 8, 0, log)
	store.Add(sess)
	for _, opcode := range []byte{packet.C_OPCODE_ATTACK, packet.C_OPCODE_CHANGE_DIRECTION, packet.C_OPCODE_MOVE} {
		sess.Receive([]byte{opcode})
	}
	in.Update(0)
	var names []string
	for _, c := range in.TakeCosts() {
		if c.Spent > 0 && c.Name != "送封包" {
			names = append(names, c.Name)
		}
	}
	if !slices.Equal(names, []string{"走路", "轉向", "攻擊"}) || sess.OutQueue.Len() != 3 {
		t.Errorf("要照花的時間排：%v；送出 %d 個封包", names, sess.OutQueue.Len())
	}
	slow := map[any]bool{}
	for _, entry := range logs.FilterMessage("處理一個封包太久").All() {
		slow[entry.ContextMap()["packet"]] = true
	}
	if !slow["走路"] || slow["攻擊"] {
		t.Errorf("只有超過 %v 的要寫下來：%v", slowPacket, slow)
	}
	for _, c := range in.TakeCosts() {
		if c.Spent != 0 {
			t.Errorf("回報過要重新開始算：%+v", c)
		}
	}
}

// 正在背景讀角色資料的連線，後面的封包留在佇列裡，讀好之後照順序處理。
func TestInputWaitsWhileCharacterLoads(t *testing.T) {
	log := zap.NewNop()
	srv, err := l1net.NewServer("127.0.0.1:0", 16, 64, 0, log)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(srv.Shutdown)
	var got []byte
	reg := packet.NewRegistry(log)
	for _, opcode := range []byte{packet.C_OPCODE_ENTER_WORLD, packet.C_OPCODE_MOVE, packet.C_OPCODE_ATTACK} {
		reg.Register(opcode, []packet.SessionState{packet.StateHandshake}, func(sess any, _ *packet.Reader) {
			got = append(got, opcode)
			sess.(*l1net.Session).Held = opcode == packet.C_OPCODE_ENTER_WORLD
		})
	}
	store := l1net.NewSessionStore()
	in := NewInputSystem(srv, reg, store, 8, nil, nil, nil, nil, world.NewState(), nil, nil, log)
	conn, other := net.Pipe()
	t.Cleanup(func() { conn.Close(); other.Close() })
	sess := l1net.NewSession(conn, 1, 8, 8, 0, log)
	store.Add(sess)
	want := []byte{packet.C_OPCODE_ENTER_WORLD, packet.C_OPCODE_MOVE, packet.C_OPCODE_ATTACK}
	for _, opcode := range want {
		sess.Receive([]byte{opcode})
	}
	for range 3 {
		in.Update(0)
	}
	if !slices.Equal(got, want[:1]) {
		t.Fatalf("讀好之前處理了 %v", got)
	}
	sess.Held = false
	in.Update(0)
	if !slices.Equal(got, want) {
		t.Errorf("讀好之後要照順序處理：%v", got)
	}
}

func TestInputSystemSessionLifecycle(t *testing.T) {
	f := newDisconnectFlow(t)
	srv, err := l1net.NewServer("127.0.0.1:0", 16, 64, 0, f.deps.Log)
	if err != nil {
		t.Fatal(err)
	}
	go srv.AcceptLoop()
	t.Cleanup(srv.Shutdown)

	reg := packet.NewRegistry(f.deps.Log)
	got := 0
	reg.Register(packet.C_OPCODE_VERSION, []packet.SessionState{packet.StateHandshake, packet.StateVersionOK, packet.StateAuthenticated, packet.StateInWorld}, func(sess any, r *packet.Reader) {
		got++
	})
	store := l1net.NewSessionStore()
	in := NewInputSystem(srv, reg, store, 8, f.deps.AccountRepo, f.deps.CharRepo, f.deps.ItemRepo, f.deps.BuffRepo,
		f.deps.World, f.deps.MapData, nil, f.deps.Log)
	in.Phase()
	f.deps.Logins = handler.NewLoginWorker(f.deps, 0)
	in.SetLogins(f.deps.Logins)
	if _, err := f.deps.AccountRepo.Create(t.Context(), "bg", "pw-123456", "", ""); err != nil {
		t.Fatal(err)
	}

	conn, err := net.Dial("tcp", srv.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	waitFor := func(what string, cond func() bool) {
		t.Helper()
		deadline := time.Now().Add(5 * time.Second)
		for !cond() {
			if time.Now().After(deadline) {
				t.Fatalf("等待逾時：%s", what)
			}
			in.Update(200 * time.Millisecond)
			time.Sleep(10 * time.Millisecond)
		}
	}
	waitFor("新連線", func() bool { return store.Len() == 1 })
	var sess *l1net.Session
	store.ForEach(func(s *l1net.Session) { sess = s })

	// 直接把封包放進輸入佇列，模擬已解密的資料
	sess.Receive([]byte{packet.C_OPCODE_VERSION})
	sess.Receive([]byte{0xFE}) // 未註冊的 opcode
	waitFor("處理封包", func() bool { return got == 1 })

	// 密碼在背景驗證，由 InputSystem 輪詢完成登入
	sess.SetState(packet.StateVersionOK)
	handler.HandleAuthDirect(sess, packet.NewReader([]byte("\x77bg\x00pw-123456\x00")), f.deps)
	if sess.AccountName != "" {
		t.Fatal("驗證不可在主迴圈完成")
	}
	waitFor("背景登入", func() bool { return sess.AccountName == "bg" && sess.State() == packet.StateAuthenticated })

	_ = conn.Close()
	waitFor("斷線清理", func() bool { return store.Len() == 0 })
}
