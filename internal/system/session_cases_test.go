package system

// 連線的收拾：處理封包途中斷線、離線時的比賽、隊伍、寵物與帳號標記。

import (
	"testing"
	"time"

	"github.com/l1jgo/server/internal/handler"
	l1net "github.com/l1jgo/server/internal/net"
	"github.com/l1jgo/server/internal/net/packet"
	"github.com/l1jgo/server/internal/persist"
	"github.com/l1jgo/server/internal/world"
	"go.uber.org/zap"
)

type raceLeaver struct {
	handler.PolyRaceManager
	left []string
}

func (r *raceLeaver) Leave(p *world.PlayerInfo) { r.left = append(r.left, p.Name) }

func TestLeavingTheWorldCleansUp(t *testing.T) {
	f := newDisconnectFlow(t)
	race := &raceLeaver{}
	f.in.SetPolyRace(race)
	f.in.petRepo = persist.NewPetRepo(f.db)
	f.deps.PetRepo = f.in.petRepo
	leader, second, third := f.saved(t, "隊長"), f.saved(t, "隊員"), f.saved(t, "另一位")
	f.deps.World.Parties.CreateParty(leader.CharID, second.CharID, world.PartyTypeNormal)
	f.deps.World.Parties.AddMember(leader.CharID, third.CharID)
	for _, p := range []*world.PlayerInfo{leader, second, third} {
		p.PartyID = leader.CharID
	}
	f.deps.World.AddPet(&world.PetInfo{ID: 9001, OwnerCharID: leader.CharID, ItemObjID: 5001, NpcID: wildDog, Name: "小白", Level: 7,
		HP: 10, MaxHP: 20, X: leader.X, Y: leader.Y, MapID: leader.MapID})
	f.in.handleDisconnect(leader.Session)
	if len(race.left) != 1 || second.PartyID != 0 || third.PartyID != 0 {
		t.Errorf("退出比賽 %v，隊伍 %d %d", race.left, second.PartyID, third.PartyID)
	}
	if row, err := f.in.petRepo.LoadByItemObjID(t.Context(), 5001); err != nil || row == nil || row.Level != 7 {
		t.Errorf("寵物要存檔 %+v %v", row, err)
	}

	second.PartyID = 777 // 隊伍早就不在了
	second.PartyLeader = true
	f.in.accountRepo = persist.NewAccountRepo(closedDB(t)) // 標記離線失敗，下次登入會清掉
	f.in.handleDisconnect(second.Session)
	if second.PartyID != 0 || second.PartyLeader || f.deps.World.GetByCharID(second.CharID) != nil {
		t.Error("人要離開世界")
	}
}

// 封包有問題只記錄；一次處理不完的留到下一次；收拾過的連線不再處理。
func TestInputHandlesBadAndLeftoverPackets(t *testing.T) {
	w := newFullWorld(t)
	srv, err := l1net.NewServer("127.0.0.1:0", 16, 64, 0, zap.NewNop())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(srv.Shutdown)
	reg, store := packet.NewRegistry(zap.NewNop()), l1net.NewSessionStore()
	a, b := w.player(t, 1, "甲"), w.player(t, 2, "乙")
	handled := 0
	reg.Register(packet.C_OPCODE_ATTR, []packet.SessionState{packet.StateInWorld}, func(sess any, _ *packet.Reader) {
		handled++
		other := map[uint64]uint64{1: 2, 2: 1}[sess.(*l1net.Session).ID]
		store.Remove(other)
	})
	in := NewInputSystem(srv, reg, store, 2, nil, nil, nil, nil, w.deps.World, nil, nil, zap.NewNop())
	for _, p := range []*world.PlayerInfo{a, b} {
		p.Session.SetState(packet.StateInWorld)
		store.Add(p.Session)
		p.Session.Receive([]byte{packet.C_OPCODE_ATTR})
	}
	in.Update(0)
	if handled != 1 || store.Len() != 1 {
		t.Fatalf("處理了 %d 個，剩 %d 條連線", handled, store.Len())
	}

	left := a
	if store.Get(1) == nil {
		left = b
	}
	for range 5 {
		left.Session.Receive([]byte{packet.C_OPCODE_ATTR})
	}
	for _, want := range []int{3, 5, 6} {
		if in.Update(0); handled != want {
			t.Fatalf("處理了 %d 個，應該是 %d", handled, want)
		}
	}
	bad := []byte{}
	left.Session.Receive(bad)
	in.Update(time.Second)
	w.deps.World.RemovePlayer(left.SessionID) // 這裡只看連線，角色存檔另外測
	left.Session.AccountName = ""
	left.Session.Receive(bad)
	left.Session.Close()
	in.Update(time.Second)
	if store.Len() != 0 {
		t.Fatal("斷線要收拾乾淨")
	}
}
