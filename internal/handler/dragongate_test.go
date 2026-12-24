package handler

import (
	"bytes"
	"slices"
	"testing"

	"github.com/l1jgo/server/internal/net"
	"github.com/l1jgo/server/internal/net/packet"
	"github.com/l1jgo/server/internal/world"
	"go.uber.org/zap"
)

type fakeDragonSlayer struct {
	gates  []int32
	talked []int32
}

func (f *fakeDragonSlayer) FreeGates() [4]bool { return [4]bool{true, false} }
func (f *fakeDragonSlayer) OpenPortal(_ *net.Session, _ *world.PlayerInfo, gate int32) {
	f.gates = append(f.gates, gate)
}
func (f *fakeDragonSlayer) Talk(_ *net.Session, _ *world.PlayerInfo, npc *world.NpcInfo) {
	f.talked = append(f.talked, npc.NpcID)
}

// 龍之鑰匙顯示選單，選擇後交給屠龍副本系統；任務副本裡不能用。
func TestDragonGateMenu(t *testing.T) {
	sess := builderSession(t, 1)
	fake := &fakeDragonSlayer{}
	deps := &Deps{World: world.NewState(), Log: zap.NewNop(), DragonSlayer: fake}
	p := &world.PlayerInfo{CharID: 1, SessionID: 1, Session: sess, MapID: 4, X: 100, Y: 100,
		Known: world.NewKnownEntities(), Inv: world.NewInventory()}
	deps.World.AddPlayer(p)
	key := &world.InvItem{ObjectID: 77, ItemID: 47010}
	choose := func(gate int32) {
		w := packet.NewWriterWithOpcode(254)
		w.WriteC(6)
		w.WriteD(77)
		w.WriteD(gate)
		HandleWindows(sess, packet.NewReader(w.Bytes()), deps)
	}

	HandleDragonKeyUse(sess, p, key, deps)
	want := append(append([]byte{packet.S_OPCODE_EVENT, 102}, d32(77)...), 1, 0, 0, 0)
	if got := sent(sess); len(got) != 1 || !bytes.HasPrefix(got[0], want) {
		t.Errorf("選單封包 %v，應為 %v", got, want)
	}
	choose(1)
	p.ShowID = 5
	choose(0)
	HandleDragonKeyUse(sess, p, key, deps)
	if !slices.Equal(fake.gates, []int32{1}) {
		t.Errorf("任務副本裡不能開門：%v", fake.gates)
	}
	if got := sent(sess); len(got) != 1 || got[0][0] != packet.S_OPCODE_MESSAGE_CODE || got[0][1] != 79 {
		t.Errorf("應提示沒有任何事情發生：%v", got)
	}

	deps.World.AddNpc(&world.NpcInfo{ID: 500, NpcID: 81273, Impl: "L1DragonPortal", MapID: 4, X: 100, Y: 101})
	w := packet.NewWriterWithOpcode(34)
	w.WriteD(500)
	HandleNpcTalk(sess, packet.NewReader(w.Bytes()), deps)
	if !slices.Equal(fake.talked, []int32{81273}) {
		t.Errorf("點擊龍門應交給屠龍副本系統：%v", fake.talked)
	}
}

// 三天的血痕換算成秒會超過圖示欄位，登入時要用分鐘顯示。
func TestBloodstainIconRestored(t *testing.T) {
	sess := builderSession(t, 1)
	p := &world.PlayerInfo{Session: sess}
	for id, icon := range map[int32]byte{BloodstainAntharas: 82, BloodstainFafurion: 85} {
		p.ActiveBuffs = map[int32]*world.ActiveBuff{id: {SkillID: id, TicksLeft: 4320 * 60 * 5}}
		sendRestoredBuffIcons(p, &Deps{Log: zap.NewNop()})
		want := []byte{packet.S_OPCODE_EVENT, 100, icon, 0xE0, 0x10}
		if got := sent(sess); len(got) != 1 || !bytes.HasPrefix(got[0], want) {
			t.Errorf("血痕圖示 %v，應為 %v", got, want)
		}
	}
}
