package handler_test

import (
	"bytes"
	"testing"

	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/data/datatest"
	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/net/packet"
	"github.com/l1jgo/server/internal/persist"
	"github.com/l1jgo/server/internal/system"
	"github.com/l1jgo/server/internal/world"
)

const invisCloak = 20077

// 隱身中說話不會洩漏是誰頭上的文字，也不能撿道具（Java: S_ChatPacket、C_PickUpItem）。
func TestInvisiblePlayerChatAndPickup(t *testing.T) {
	deps := newFlowDeps(t)
	deps.ItemGround = system.NewItemGroundSystem(deps)
	p, sess := newPlayer(t, deps, 7001, "甲")
	_, other := newPlayer(t, deps, 7002, "乙")
	ground := &world.GroundItem{ID: world.NextGroundItemID(), ItemID: 40308, Count: 5, X: p.X, Y: p.Y, MapID: p.MapID}
	deps.World.AddGroundItem(ground)

	speaker := func(kind byte) []byte {
		t.Helper()
		handler.HandleChat(sess, request(kind, "哈囉"), deps)
		for _, pk := range drain(other) {
			if pk[0] == packet.S_OPCODE_SAY && pk[1] == kind {
				return pk[2:6]
			}
		}
		t.Fatalf("頻道 %d 沒有送給附近的人", kind)
		return nil
	}
	pickup := func() int32 {
		handler.HandlePickupItem(sess, request(uint16(p.X), uint16(p.Y), ground.ID, int32(5)), deps)
		return total(p, 40308)
	}

	p.AddBuff(&world.ActiveBuff{SkillID: 60, SetInvisible: true})
	p.Invisible = true
	for _, kind := range []byte{handler.ChatNormal, handler.ChatShout} {
		if got := speaker(kind); !bytes.Equal(got, le32(0)) {
			t.Errorf("隱身時頻道 %d 的說話者=%v，預期 0", kind, got)
		}
	}
	if got := pickup(); got != 0 {
		t.Errorf("隱身中撿到了 %d 金幣", got)
	}

	p.RemoveBuff(60)
	p.Invisible = false
	for _, kind := range []byte{handler.ChatNormal, handler.ChatShout} {
		if got := speaker(kind); !bytes.Equal(got, le32(p.CharID)) {
			t.Errorf("現身時頻道 %d 的說話者=%v，預期 %d", kind, got, p.CharID)
		}
	}
	if got := pickup(); got != 5 {
		t.Errorf("現身後撿到 %d 金幣，預期 5", got)
	}
}

// 穿著隱身斗篷登入就是隱身的：自己看得到隱身效果，附近的人看不到他；先前就隱身的人也不會出現在他的畫面上。
func TestEnterWorldWearingInvisCloak(t *testing.T) {
	deps := newServerDeps(t)
	db := newFlowDB(t)
	deps.QuestRepo, deps.BuddyRepo, deps.ExcludeRepo = persist.NewQuestRepo(db), persist.NewBuddyRepo(db), persist.NewExcludeRepo(db)
	deps.CharRepo, deps.ItemRepo, deps.BuffRepo = persist.NewCharacterRepo(db), persist.NewItemRepo(db), persist.NewBuffRepo(db)
	deps.AccountRepo, deps.ClanRepo = persist.NewAccountRepo(db), persist.NewClanRepo(db)
	deps.Skills = must[*data.SkillTable](t)(datatest.Skills())
	deps.Skill = system.NewSkillSystem(deps)
	deps.Equip = system.NewEquipSystem(deps)
	ctx := t.Context()
	if _, err := deps.AccountRepo.Create(ctx, "acc", "pw-123456", "", ""); err != nil {
		t.Fatal(err)
	}
	row := &persist.CharacterRow{AccountName: "acc", Name: "斗篷", ClassType: 1, Level: 50, HighLevel: 50,
		HP: 100, MaxHP: 100, X: 33000, Y: 33000, MapID: 4, Str: 18, Dex: 18, Con: 18, Wis: 18, Intel: 18, Cha: 18}
	if err := deps.CharRepo.Create(ctx, row); err != nil {
		t.Fatal(err)
	}
	bag := world.NewInventory()
	var equip world.Equipment
	cloak := bag.AddItem(invisCloak, 1, "隱身斗篷", 0, 0, false, 1)
	cloak.Equipped = true
	equip.Set(world.SlotCloak, cloak)
	if err := deps.ItemRepo.SaveInventory(ctx, row.ID, bag, &equip); err != nil {
		t.Fatal(err)
	}

	viewer, viewerSess := newPlayer(t, deps, 7001, "路人")
	hidden, _ := newPlayer(t, deps, 7002, "先隱身的人")
	hidden.Invisible = true
	for _, p := range []*world.PlayerInfo{viewer, hidden} {
		deps.World.UpdatePosition(p.SessionID, 33001, 33000, 4, 0)
	}

	sess := newSession(t, 1)
	sess.AccountName = "acc"
	handler.HandleEnterWorld(sess, request(row.Name), deps)
	p := deps.World.GetBySession(sess.ID)
	if p == nil || !p.Invisible || !handler.IsSkillInvisible(p) {
		t.Fatalf("穿著隱身斗篷登入應該是隱身的：%+v", p)
	}
	if !contains(drain(sess), packet.S_OPCODE_INVISIBLE, append(le32(p.CharID), 1)) {
		t.Error("自己沒收到隱身效果")
	}
	if contains(drain(viewerSess), packet.S_OPCODE_PUT_OBJECT, le32(p.CharID)) {
		t.Error("附近的人看到了隱身的角色")
	}
	if !contains32(p.Known.Players, viewer.CharID) || contains32(p.Known.Players, hidden.CharID) {
		t.Errorf("登入後看得到的玩家=%v", p.Known.Players)
	}
}
