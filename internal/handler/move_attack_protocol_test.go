package handler

import (
	"testing"

	"github.com/l1jgo/server/internal/config"
	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/net/packet"
	"github.com/l1jgo/server/internal/world"
	"go.uber.org/zap"
)

func TestDecodeMoveHeading(t *testing.T) {
	for raw := range 256 {
		h, ok := decodeMoveHeading(byte(raw))
		switch {
		case raw <= 7:
			if !ok || h != int16(raw) {
				t.Fatalf("明文 %d → %d,%v", raw, h, ok)
			}
		case raw^0x49 <= 7:
			if !ok || h != int16(raw^0x49) {
				t.Fatalf("XOR %#x → %d,%v", raw, h, ok)
			}
		default:
			if ok {
				t.Fatalf("%#x 不是合法方向", raw)
			}
		}
	}
}

// 不論設定的語系，明文與 XOR 方向都接受；截短封包、非法方向不移動；
// 連續步伐不會因為伺服器處理間隔太短被丟棄。
func TestHandleMoveProtocol(t *testing.T) {
	ws := world.NewState()
	sess := newHandlerTestSession(t, 1)
	p := &world.PlayerInfo{SessionID: sess.ID, Session: sess, CharID: 1, Name: "走路", X: 32000, Y: 32000, MapID: 4,
		Inv: world.NewInventory(), Known: world.NewKnownEntities()}
	ws.AddPlayer(p)
	deps := &Deps{World: ws, Log: zap.NewNop(), Config: &config.Config{Server: config.ServerConfig{Language: 3}}}
	move := func(body ...any) {
		w := packet.NewWriterWithOpcode(packet.C_OPCODE_MOVE)
		for _, v := range body {
			switch v := v.(type) {
			case uint16:
				w.WriteH(v)
			case byte:
				w.WriteC(v)
			}
		}
		HandleMove(sess, packet.NewReader(w.RawBytes()), deps)
	}

	move(uint16(0), uint16(0)) // 少了方向
	if p.X != 32000 || p.Y != 32000 {
		t.Fatal("截短封包不可移動")
	}
	move(uint16(0), uint16(0), byte(0x20))
	if p.X != 32000 || p.Y != 32000 {
		t.Fatal("非法方向不可移動")
	}
	move(uint16(0), uint16(0), byte(2)) // 明文向東
	move(uint16(0), uint16(0), byte(2^0x49))
	if p.X != 32002 || p.Y != 32000 {
		t.Fatalf("台版語系也要接受明文方向，且連續兩步都要生效：(%d,%d)", p.X, p.Y)
	}
	deps.Config.Server.Language = 5
	move(uint16(0), uint16(0), byte(4^0x49)) // XOR 向南
	if p.Y != 32001 {
		t.Fatalf("其他語系也要接受 XOR 方向：(%d,%d)", p.X, p.Y)
	}
}

// 攻擊封包要完整才排入；保留目標座標；死亡的玩家不能攻擊。
func TestQueueClientAttack(t *testing.T) {
	ws := world.NewState()
	sess := newHandlerTestSession(t, 1)
	p := &world.PlayerInfo{SessionID: sess.ID, Session: sess, CharID: 1, Name: "攻擊", Inv: world.NewInventory()}
	ws.AddPlayer(p)
	combat := &captureCombatQueue{}
	deps := &Deps{World: ws, Combat: combat, Log: zap.NewNop()}

	short := packet.NewWriterWithOpcode(packet.C_OPCODE_ATTACK)
	short.WriteD(5)
	HandleAttack(sess, packet.NewReader(short.RawBytes()), deps)
	if len(combat.requests) != 0 {
		t.Fatal("截短的攻擊封包不可排入")
	}

	w := packet.NewWriterWithOpcode(packet.C_OPCODE_ATTACK)
	w.WriteD(5)
	w.WriteH(123)
	w.WriteH(456)
	HandleFarAttack(sess, packet.NewReader(w.Bytes()), deps)
	if len(combat.requests) != 1 {
		t.Fatalf("要排入一次攻擊：%+v", combat.requests)
	}
	got := combat.requests[0]
	if got.TargetID != 5 || got.TargetX != 123 || got.TargetY != 456 || got.IsMelee || !got.FromClient {
		t.Fatalf("攻擊要求=%+v", got)
	}

	p.Dead = true
	HandleAttack(sess, attackReader(5), deps)
	deps.Combat = nil
	p.Dead = false
	HandleAttack(sess, attackReader(5), deps)
	if len(combat.requests) != 1 {
		t.Fatal("死亡時不可攻擊；沒有戰鬥系統時不排入")
	}
}

// 道具超過等級上限：送 S_PacketBox(MSG_LEVEL_OVER)。
func TestHandlerLevelOverPacket(t *testing.T) {
	sess := newHandlerTestSession(t, 1)
	if checkLevelRestriction(sess, 30, &data.ItemInfo{MaxLevel: 20}) {
		t.Fatal("超過上限不可使用")
	}
	sess.FlushOutput()
	got := sess.OutQueue.Pop()
	if len(got) < 4 || got[0] != packet.S_OPCODE_EVENT || got[1] != 12 || got[2] != 0 || got[3] != 20 {
		t.Fatalf("封包=% x", got)
	}
	SendLevelOver(sess, 5)
}

// 負重條 >= 197 時攻擊封包不排入，回 110。
func TestAttackBlockedWhenOverweight(t *testing.T) {
	ws := world.NewState()
	sess := newHandlerTestSession(t, 1)
	p := &world.PlayerInfo{SessionID: sess.ID, Session: sess, CharID: 1, Name: "重", Str: 10, Con: 10, Inv: world.NewInventory()}
	ws.AddPlayer(p)
	combat := &captureCombatQueue{}
	deps := &Deps{World: ws, Combat: combat, Log: zap.NewNop()}
	heavy := p.Inv.AddItem(1, 1, "鐵塊", 0, 0, false, 1)
	heavy.Weight = world.PlayerMaxWeight(p) * 1000

	HandleAttack(sess, attackReader(5), deps)
	if len(combat.requests) != 0 || !isOverweightForCombat(p) || !IsOverweightForCombat(p) {
		t.Fatal("超重時不可攻擊")
	}
	sess.FlushOutput()
	if got := sess.OutQueue.Pop(); got[0] != packet.S_OPCODE_MESSAGE_CODE || got[1] != byte(msgTooHeavyToFight) {
		t.Fatalf("要回 110：% x", got)
	}
	heavy.Weight = 0
	HandleAttack(sess, attackReader(5), deps)
	if len(combat.requests) != 1 || isOverweightForCombat(nil) {
		t.Fatal("負重正常時要排入")
	}
}

// 隱身術、暗隱術生效時攻擊封包不排入（Java C_Attack）。
func TestAttackBlockedWhileSkillInvisible(t *testing.T) {
	for _, skill := range []int32{60, 97} {
		ws := world.NewState()
		sess := newHandlerTestSession(t, 1)
		p := &world.PlayerInfo{SessionID: sess.ID, Session: sess, CharID: 1, Name: "隱", Inv: world.NewInventory()}
		ws.AddPlayer(p)
		p.AddBuff(&world.ActiveBuff{SkillID: skill, TicksLeft: 100})
		combat := &captureCombatQueue{}
		HandleAttack(sess, attackReader(5), &Deps{World: ws, Combat: combat, Log: zap.NewNop()})
		if len(combat.requests) != 0 || !IsSkillInvisible(p) {
			t.Fatalf("技能 %d 隱身中不可攻擊", skill)
		}
	}
	if isSkillInvisible(nil) {
		t.Fatal("nil 不是隱身")
	}
}
