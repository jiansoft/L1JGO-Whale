package system

import (
	"slices"
	"testing"
	"time"

	"github.com/l1jgo/server/internal/handler"
	l1net "github.com/l1jgo/server/internal/net"
	"github.com/l1jgo/server/internal/net/packet"
	"github.com/l1jgo/server/internal/world"
	"go.uber.org/zap"
)

// 禁言時間到要通知；死亡與相消術都洗不掉。
func TestChatBanExpires(t *testing.T) {
	w := newFullWorld(t)
	p := w.player(t, 1, "甲")
	p.AddBuff(&world.ActiveBuff{SkillID: handler.SkillStatusChatBan, TicksLeft: 2})
	w.skill.ClearAllBuffsOnDeath(p)
	w.skill.cancelAllBuffs(p)
	w.drain()
	if w.skill.tickPlayerBuffs(p); !p.HasBuff(handler.SkillStatusChatBan) {
		t.Fatal("時間還沒到")
	}
	w.skill.tickPlayerBuffs(p)
	if p.HasBuff(handler.SkillStatusChatBan) {
		t.Fatal("時間到應解除")
	}
	if !slices.ContainsFunc(drainSkillTestPackets(p.Session), func(pkt []byte) bool {
		return pkt[0] == packet.S_OPCODE_MESSAGE_CODE && pkt[1] == 288&0xFF && pkt[2] == 288>>8
	}) {
		t.Error("應通知可以說話了")
	}
}

func TestIdleTimeout(t *testing.T) {
	w := newFullWorld(t)
	srv, err := l1net.NewServer("127.0.0.1:0", 16, 64, 0, zap.NewNop())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(srv.Shutdown)
	reg := packet.NewRegistry(zap.NewNop())
	for _, op := range []byte{packet.C_OPCODE_ALIVE, packet.C_OPCODE_ATTR} {
		reg.Register(op, []packet.SessionState{packet.StateInWorld}, func(any, *packet.Reader) {})
	}
	store := l1net.NewSessionStore()
	in := NewInputSystem(srv, reg, store, 8, nil, nil, nil, nil, w.deps.World, nil, nil, zap.NewNop())

	idle, active, alive, shop := w.player(t, 1, "閒置"), w.player(t, 2, "操作中"), w.player(t, 3, "只有心跳"), w.player(t, 4, "擺攤")
	shop.PrivateShop = true
	all := []*world.PlayerInfo{idle, active, alive, shop}
	for _, p := range all {
		p.Session.SetState(packet.StateInWorld)
		p.Session.LastActive = time.Now().Add(-time.Hour)
		store.Add(p.Session)
	}
	in.closeIdle()
	for _, p := range all {
		if p.Session.IsClosed() {
			t.Fatalf("沒有啟用時不可斷線：%s", p.Name)
		}
	}
	in.SetIdleTimeout(15 * time.Minute)
	active.Session.Receive([]byte{packet.C_OPCODE_ATTR})
	alive.Session.Receive([]byte{packet.C_OPCODE_ALIVE})
	in.Update(0)
	for p, want := range map[*world.PlayerInfo]bool{idle: true, active: false, alive: true, shop: false} {
		if p.Session.IsClosed() != want {
			t.Errorf("%s 斷線=%v，應為 %v", p.Name, !want, want)
		}
	}
}

// 人越多隔越久才送一次，但有上限。
func TestFlushEvery(t *testing.T) {
	for n, want := range map[int]time.Duration{0: 20, 1100: 20, 2200: 40, 4400: 80, 6000: 105, 20000: 105} {
		if got := flushEvery(n); got != want*time.Millisecond {
			t.Errorf("%d 條連線隔 %v 送一次，應該是 %d 毫秒", n, got, want)
		}
	}
}

// 送封包來的人馬上收到回應；旁邊的人看到的隔一小段時間再一起送。
func TestInputAnswersFirstThenBystanders(t *testing.T) {
	w := newFullWorld(t)
	srv, err := l1net.NewServer("127.0.0.1:0", 16, 64, 0, zap.NewNop())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(srv.Shutdown)
	mover, watcher := w.player(t, 1, "走路的人"), w.player(t, 2, "旁邊的人")
	reg, store := packet.NewRegistry(zap.NewNop()), l1net.NewSessionStore()
	reg.Register(packet.C_OPCODE_ATTR, []packet.SessionState{packet.StateInWorld}, func(any, *packet.Reader) {
		mover.Session.Send([]byte{1})
		watcher.Session.Send([]byte{1})
	})
	for _, p := range []*world.PlayerInfo{mover, watcher} {
		p.Session.SetState(packet.StateInWorld)
		store.Add(p.Session)
	}
	in := NewInputSystem(srv, reg, store, 8, nil, nil, nil, nil, w.deps.World, nil, nil, zap.NewNop())
	w.drain()
	store.FlushedAt = time.Now().Add(time.Hour) // 剛送過
	mover.Session.Receive([]byte{packet.C_OPCODE_ATTR})
	in.Update(0)
	if a, b := mover.Session.OutQueue.Len(), watcher.Session.OutQueue.Len(); a != 1 || b != 0 {
		t.Errorf("送封包的人收到 %d 個、旁邊的人收到 %d 個，應該是 1 與 0", a, b)
	}
	store.FlushedAt = time.Now().Add(-flushInterval)
	in.Update(0)
	if n := watcher.Session.OutQueue.Len(); n != 1 || time.Since(store.FlushedAt) > time.Minute {
		t.Errorf("時間到了，旁邊的人收到 %d 個，應該是 1", n)
	}
}

// 倒下後加速與勇敢都要停下來，自己和旁邊的人都要收到。
func TestDeathEndsHasteAndBrave(t *testing.T) {
	w := newFullWorld(t)
	p, watcher := w.player(t, 1, "甲"), w.player(t, 2, "乙")
	p.AddBuff(&world.ActiveBuff{SkillID: 43, TicksLeft: 100, SetMoveSpeed: 1})
	p.AddBuff(&world.ActiveBuff{SkillID: handler.SkillStatusBrave, TicksLeft: 100, SetBraveSpeed: 1})
	p.MoveSpeed, p.HasteTicks, p.BraveSpeed = 1, 100, 1
	w.drain()
	w.skill.ClearAllBuffsOnDeath(p)
	if len(p.ActiveBuffs) != 0 || p.MoveSpeed != 0 || p.HasteTicks != 0 || p.BraveSpeed != 0 {
		t.Errorf("還有 %d 個效果，加速 %d（%d），勇敢 %d", len(p.ActiveBuffs), p.MoveSpeed, p.HasteTicks, p.BraveSpeed)
	}
	packets := drainSkillTestPackets(watcher.Session)
	for _, opcode := range []byte{packet.S_OPCODE_SPEED, packet.S_OPCODE_SKILLBRAVE} {
		if !slices.ContainsFunc(packets, func(pkt []byte) bool { return pkt[0] == opcode }) {
			t.Errorf("旁邊的人沒收到 %d", opcode)
		}
	}
}
