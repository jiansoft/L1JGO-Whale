package handler_test

import (
	"bytes"
	"slices"
	"testing"
	"time"

	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/net/packet"
	"github.com/l1jgo/server/internal/world"
)

// 生存的吶喊：飽食度滿、拿武器、受傷而且吃飽超過一分鐘才能用；回復量與動畫依吃飽時間與武器強化，周圍的人也看得到。
func TestSurvivalShout(t *testing.T) {
	deps := newServerDeps(t)
	p, sess := newPlayer(t, deps, 1, "甲")
	_, near := newPlayer(t, deps, 2, "乙")
	p.MaxHP = 1000
	send := func(kind byte) (own, seen [][]byte) {
		drain(sess)
		drain(near)
		handler.HandleRankControl(sess, request(kind, byte(0), ""), deps)
		return drain(sess), drain(near)
	}
	shout := func() ([][]byte, [][]byte) { return send(5) }
	shows := func(pk [][]byte, gfx int32) bool {
		return slices.ContainsFunc(pk, func(b []byte) bool { return bytes.Equal(b, handler.BuildSkillEffect(p.CharID, gfx)) })
	}
	refused := func(pk [][]byte, msg uint16) bool {
		return contains(pk, packet.S_OPCODE_MESSAGE_CODE, []byte{byte(msg), byte(msg >> 8)})
	}

	p.HP = 100
	shout()
	p.Food = 225
	if own, _ := shout(); !refused(own, 1973) {
		t.Error("沒拿武器應提示")
	}
	if own, _ := send(6); !refused(own, 1973) {
		t.Error("沒拿武器不能顯示動畫")
	}
	sword := give(t, deps, p, 35, 1)
	p.Equip.Set(world.SlotWeapon, sword)
	sword.Equipped = true
	p.FoodFullTime = 0
	shout()
	if own, seen := send(6); !shows(own, 8683) || !shows(seen, 8683) {
		t.Error("還沒吃飽時也能顯示最低階的動畫")
	}
	p.FoodFullTime = time.Now().Unix()
	if own, _ := shout(); !refused(own, 1974) {
		t.Error("吃飽未滿一分鐘應提示")
	}
	p.FoodFullTime, p.HP = time.Now().Unix()-10*60, p.MaxHP
	if own, _ := shout(); !refused(own, 1974) || p.Food != 225 {
		t.Error("體力全滿時不應浪費飽食度")
	}
	p.HP, p.Dead = 100, true
	shout()
	p.Dead = false
	if p.HP != 100 || p.Food != 225 {
		t.Fatalf("條件不足時不應回復：HP=%d 飽食=%d", p.HP, p.Food)
	}
	own, seen := shout()
	for _, gfx := range []int32{8683, 829} {
		if !shows(own, gfx) || !shows(seen, gfx) {
			t.Errorf("自己和周圍的人都要看到特效 %d", gfx)
		}
	}
	if p.HP != 200 || p.Food != 0 {
		t.Fatalf("吃飽 10 分鐘應回復 10%%：HP=%d 飽食=%d", p.HP, p.Food)
	}
	for _, c := range []struct {
		enchant            int8
		want, head, weapon int32
	}{{-1, 300, 8684, 8907}, {6, 300, 8684, 8907}, {7, 450, 8685, 8909}, {9, 550, 8773, 8910}, {11, 700, 8686, 8908}} {
		p.HP, p.Food, p.FoodFullTime, sword.EnchantLvl = 0, 225, time.Now().Unix()-40*60, c.enchant
		if own, seen := send(6); !shows(own, c.head) || !shows(seen, c.head) || p.HP != 0 || p.Food != 225 {
			t.Errorf("+%d 武器只顯示動畫：HP=%d 飽食=%d", c.enchant, p.HP, p.Food)
		}
		own, seen := shout()
		if p.HP != c.want || !shows(own, c.head) || !shows(seen, c.weapon) {
			t.Errorf("+%d 武器吃飽 40 分鐘：HP=%d，預期 %d", c.enchant, p.HP, c.want)
		}
	}
}

func TestAllianceQuery(t *testing.T) {
	deps, leader, member, _ := clanFixture(t)
	query := func(p *world.PlayerInfo) [][]byte {
		handler.HandleRankControl(p.Session, request(byte(2), byte(0), ""), deps)
		return drain(p.Session)
	}
	lone, _ := newPlayer(t, deps, 900009, "散人")
	if len(query(lone)) == 0 {
		t.Fatal("沒有血盟應回覆訊息")
	}
	if len(query(leader)) == 0 {
		t.Fatal("沒有聯盟應回覆訊息")
	}
	ally := &world.ClanInfo{ClanID: 777, ClanName: "友盟", Members: map[int32]*world.ClanMember{}}
	deps.World.Clans.AddClan(ally)
	deps.Alliances.AddAlliance(&handler.AllianceInfo{OrderID: 1, ClanIDs: [4]int32{leader.ClanID, 777, 0, 0}})
	if !contains(query(member), packet.S_OPCODE_EVENT, bytes.TrimRight(packet.EncodeString("友盟"), "\x00")) {
		t.Fatal("聯盟查詢應列出其他血盟名稱")
	}
}

// Yes/No 回應：回應的類型必須與詢問的相同；復活同意依技能決定回復量。
func TestAttrResponses(t *testing.T) {
	deps := newServerDeps(t)
	p, sess := newPlayer(t, deps, 1, "甲")
	caster, _ := newPlayer(t, deps, 2, "乙")
	answer := func(mode uint16, yes byte, extra ...any) {
		args := append([]any{mode, yes}, extra...)
		handler.HandleAttr(sess, request(args...), deps)
		drain(sess)
		drain(caster.Session)
	}

	// 每一種同意對話框都要先詢問才算數
	for _, mode := range []uint16{252, 951, 953, 954, 97, 729, 4976, 630, 3312, 3313, 3590, 654, 653, 223, 738} {
		p.PendingYesNoType, p.PendingYesNoData = int16(mode), caster.CharID
		answer(mode, 0)
		answer(mode, 1)
	}
	p.PendingYesNoType, p.PendingYesNoData = 512, 0
	answer(512, 1, "新名字")
	p.TempID = 0
	answer(325, 1, "小白")
	if p.TempID != 0 {
		t.Fatal("寵物改名後應清除暫存")
	}
	// 前綴格式：mode 0 + 角色編號 + 真正的 mode
	handler.HandleAttr(sess, request(uint16(0), p.CharID, uint16(479), byte(1), "str"), deps)
	drain(sess)

	// 復活同意
	p.MaxHP, p.MaxMP, p.Level = 1000, 500, 52
	for _, c := range []struct {
		skill   int32
		accept  byte
		wantHP  int32
		revived bool
	}{
		{61, 0, 0, false},
		{61, 1, 500, true},
		{75, 1, 1000, true},
		{9999, 1, 52, true},
	} {
		p.Dead, p.HP, p.MP = true, 0, 0
		p.PendingResSkill, p.PendingResCaster, p.PendingResGres = c.skill, caster.CharID, c.skill == 75
		answer(321, c.accept)
		if p.Dead == c.revived || (c.revived && p.HP != c.wantHP) {
			t.Errorf("技能 %d 同意=%d：死亡=%v HP=%d", c.skill, c.accept, p.Dead, p.HP)
		}
	}
	// 施法者離線則不復活
	p.Dead, p.HP = true, 0
	p.PendingResSkill, p.PendingResCaster = 61, 999
	answer(322, 1)
	if !p.Dead {
		t.Fatal("施法者離線時不應復活")
	}
}
