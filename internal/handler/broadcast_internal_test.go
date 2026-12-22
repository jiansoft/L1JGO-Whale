package handler

import (
	"testing"

	"github.com/l1jgo/server/internal/world"
)

// 單一封包的廣播包裝函式：各送出一個非空封包。
func TestBroadcastWrappersSendPackets(t *testing.T) {
	sess := builderSession(t, 1)
	calls := map[string]func(){
		"SendPoison":            func() { SendPoison(sess, 7, 1) },
		"SendActionGfx":         func() { SendActionGfx(sess, 7, 3) },
		"SendAttackPacket":      func() { SendAttackPacket(sess, 7, 8, 9, 2) },
		"sendMoveObject":        func() { sendMoveObject(sess, 7, 1, 2, 3) },
		"sendChangeHeading":     func() { sendChangeHeading(sess, 7, 3) },
		"SendIconShield":        func() { SendIconShield(sess, 10, 1) },
		"SendIconStrup":         func() { SendIconStrup(sess, 10, 18, 1) },
		"SendIconDexup":         func() { SendIconDexup(sess, 10, 18, 1) },
		"SendIconAura":          func() { SendIconAura(sess, 1, 10) },
		"SendIconBrand":         func() { SendIconBrand(sess, 1, 10) },
		"SendIconGfx":           func() { SendIconGfx(sess, 1, 10) },
		"SendNoneTimeIcon":      func() { SendNoneTimeIcon(sess, true, 5) },
		"SendTrueTarget":        func() { SendTrueTarget(sess, 7, 8, "標記") },
		"SendGreenMessage":      func() { SendGreenMessage(sess, "公告") },
		"SendItemBoard":         func() { SendItemBoard(sess, 1, "看板") },
		"SendShowDrop":          func() { SendShowDrop(sess, 1, 100) },
		"SendWeaponEnchantIcon": func() { SendWeaponEnchantIcon(sess, 1, 10, true) },
		"SendPacketBoxDk":       func() { SendPacketBoxDk(sess, 2) },
		"SendDodgeIcon":         func() { SendDodgeIcon(sess, 5, false) },
		"SendMapID":             func() { SendMapID(sess, 4, true) },
	}
	for name, call := range calls {
		call()
		if got := sent(sess); len(got) != 1 || len(got[0]) < 2 {
			t.Errorf("%s 送出 %d 個封包", name, len(got))
		}
	}

	// 沒有連線時安靜略過
	SendNoneTimeIcon(nil, true, 5)
	SendTrueTarget(nil, 7, 8, "")
	SendItemBoard(nil, 1, "")
	SendShowDrop(nil, 1, 100)
	SendWeaponEnchantIcon(nil, 1, 10, true)
	SendPacketBoxDk(nil, 2)
}

// 傷害數字依位數送出對應數量的圖示，0 傷害顯示 MISS。
func TestDamageNumbersPerDigit(t *testing.T) {
	sess := builderSession(t, 1)
	for damage, want := range map[int32]int{0: 1, 5: 1, 30: 2, 100: 3, 9000: 4, 12345: 5} {
		SendDamageNumbers(sess, 7, damage)
		if got := len(sent(sess)); got != want {
			t.Errorf("傷害 %d 送出 %d 個圖示，應為 %d", damage, got, want)
		}
	}
}

func TestPlayerLightUpdatesOnlyOnChange(t *testing.T) {
	ws := world.NewState()
	p := &world.PlayerInfo{CharID: 1, SessionID: 1, Session: builderSession(t, 1), Inv: world.NewInventory(), LightSize: 14}
	ws.AddPlayer(p)
	UpdatePlayerLight(p, ws)
	if p.LightSize != CalcPlayerLight(p) {
		t.Fatalf("光源未更新：%d", p.LightSize)
	}
	sent(p.Session)
	UpdatePlayerLight(p, ws)
	if n := len(sent(p.Session)); n != 0 {
		t.Fatalf("光源沒變卻廣播 %d 次", n)
	}
}
