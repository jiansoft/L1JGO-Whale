package handler_test

import (
	"bytes"
	"testing"
	"time"

	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/net/packet"
	"github.com/l1jgo/server/internal/world"
)

// 生存的吶喊：飽食度滿、拿武器、吃飽超過一分鐘才能用；回復量依吃飽時間與武器強化。
func TestSurvivalShout(t *testing.T) {
	deps := newServerDeps(t)
	p, sess := newPlayer(t, deps, 1, "甲")
	p.MaxHP = 1000
	shout := func() { handler.HandleRankControl(sess, request(byte(5), byte(0), ""), deps); drain(sess) }

	p.HP = 100
	shout()
	p.Food = 225
	shout()
	sword := give(t, deps, p, 35, 1)
	p.Equip.Set(world.SlotWeapon, sword)
	sword.Equipped = true
	p.FoodFullTime = 0
	shout()
	p.FoodFullTime = time.Now().Unix()
	shout()
	if p.HP != 100 || p.Food != 225 {
		t.Fatalf("條件不足時不應回復：HP=%d 飽食=%d", p.HP, p.Food)
	}
	p.FoodFullTime = time.Now().Unix() - 10*60
	shout()
	if p.HP != 200 || p.Food != 0 {
		t.Fatalf("吃飽 10 分鐘應回復 10%%：HP=%d 飽食=%d", p.HP, p.Food)
	}
	for _, c := range []struct {
		enchant int8
		want    int32
	}{{0, 300}, {7, 450}, {9, 550}, {11, 700}} {
		p.HP, p.Food, p.FoodFullTime, sword.EnchantLvl = 0, 225, time.Now().Unix()-40*60, c.enchant
		shout()
		if p.HP != c.want {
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
