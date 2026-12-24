package handler

import (
	"bytes"
	"encoding/binary"
	"testing"

	"github.com/l1jgo/server/internal/config"
	"github.com/l1jgo/server/internal/net/packet"
	"github.com/l1jgo/server/internal/world"
	"go.uber.org/zap"
)

// 隱身的人移動、傳送、復活時只有開了 findinvis 的 GM 收得到，一般玩家連位置都不會收到。
func TestInvisiblePlayerIsNotLeakedToOthers(t *testing.T) {
	ws := world.NewState()
	deps := &Deps{World: ws, Config: &config.Config{}, Log: zap.NewNop()}
	add := func(id int32, name string, x int32) *world.PlayerInfo {
		return addMovementShowIDPlayer(ws, &world.PlayerInfo{
			CharID: id, Name: name, X: x, Y: 100, MapID: 900, MaxHP: 100, HP: 100, Inv: world.NewInventory(),
			SessionID: uint64(id), Session: newMovementShowIDTestSession(t, uint64(id)),
		})
	}
	hidden, viewer, gm := add(0x12345601, "隱身", 100), add(0x12345602, "路人", 101), add(0x12345603, "管理員", 102)
	gm.AccessLevel, gm.FindInvis = 200, true

	id := binary.LittleEndian.AppendUint32(nil, uint32(hidden.CharID))
	got := func(p *world.PlayerInfo) (n int) {
		for _, pk := range drainMovementShowIDPackets(p.Session) {
			// 移除封包本來就要送
			if pk[0] != packet.S_OPCODE_REMOVE_OBJECT && bytes.Contains(pk, id) {
				n++
			}
		}
		return n
	}
	events := []struct {
		name string
		run  func()
	}{
		{"移動", func() { HandleMove(hidden.Session, packet.NewReader([]byte{0, 0, 0, 0, 0, 2}), deps) }},
		{"轉向", func() { HandleChangeDirection(hidden.Session, packet.NewReader([]byte{0, 4}), deps) }},
		{"傳送", func() { teleportPlayer(hidden.Session, hidden, 103, 100, 900, 5, deps) }},
		{"GM 復活", func() { hidden.Dead = true; gmRez(gm.Session, gm, []string{hidden.Name}, deps) }},
	}
	for _, e := range events {
		hidden.Invisible = true
		e.run()
		if n := got(viewer); n != 0 {
			t.Errorf("%s：路人收到 %d 個隱身玩家的封包", e.name, n)
		}
		if got(gm) == 0 {
			t.Errorf("%s：開了 findinvis 的 GM 應該看得到", e.name)
		}
		hidden.Invisible = false
		e.run()
		if got(viewer) == 0 {
			t.Errorf("%s：沒有隱身時路人應該看得到", e.name)
		}
		got(gm)
		drainMovementShowIDPackets(hidden.Session)
	}

	// 反過來，傳送或被擋下移動的人也不會收到隱身的人
	hidden.Invisible = true
	for name, run := range map[string]func(){
		"傳送":    func() { teleportPlayer(viewer.Session, viewer, 101, 100, 900, 5, deps) },
		"被擋下移動": func() { rejectMove(viewer.Session, viewer, ws, deps) },
	} {
		run()
		if got(viewer) != 0 || len(viewer.Known.Players) != 1 {
			t.Errorf("%s：畫面上不該有隱身的人，記錄=%v", name, viewer.Known.Players)
		}
	}
}

// 自己的角色封包要帶隱身位元，否則傳送後自己看起來沒有隱身。
func TestOwnCharPackCarriesInvisibleBit(t *testing.T) {
	p := &world.PlayerInfo{CharID: 1, Name: "甲", Session: newMovementShowIDTestSession(t, 1)}
	status := func() byte {
		sendOwnCharPackPlayer(p.Session, p)
		pk := drainMovementShowIDPackets(p.Session)[0]
		i := bytes.Index(pk, packet.EncodeString(p.Name))
		if i < 0 {
			t.Fatal("封包裡沒有名字")
		}
		return pk[i+len(packet.EncodeString(p.Name))+2] // 名字、結尾 0、空稱號之後是狀態
	}
	if got := status(); got != 0x04 {
		t.Errorf("一般狀態=%#x，預期 0x4", got)
	}
	p.Invisible = true
	if got := status(); got != 0x06 {
		t.Errorf("隱身狀態=%#x，預期 0x6", got)
	}
}
