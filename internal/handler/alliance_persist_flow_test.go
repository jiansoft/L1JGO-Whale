package handler_test

import (
	"bytes"
	"slices"
	"testing"

	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/net/packet"
	"github.com/l1jgo/server/internal/persist"
	"github.com/l1jgo/server/internal/world"
)

// 聯盟的建立、加入、退出、解散都要先寫進資料庫；寫入失敗時記憶體維持原狀，重試後兩邊一致。
func TestAllianceChangesArePersisted(t *testing.T) {
	db := newFlowDB(t)
	deps := newFlowDeps(t)
	deps.Alliances = handler.NewAllianceManager()
	deps.AllianceRepo = persist.NewAllianceRepo(db)

	leaders := make([]*world.PlayerInfo, 4)
	for i := range leaders {
		id := int32(i + 1)
		p, _ := newPlayer(t, deps, id, string(rune('甲'+i)))
		p.ClanID = 100 + id
		deps.World.Clans.AddClan(&world.ClanInfo{
			ClanID: p.ClanID, ClanName: "盟" + p.Name, LeaderID: id,
			Members: map[int32]*world.ClanMember{id: {CharID: id}},
		})
		leaders[i] = p
	}
	a, b, c, d := leaders[0], leaders[1], leaders[2], leaders[3]

	// join：inviter 面對 target 邀請，target 按下同意。
	join := func(inviter, target *world.PlayerInfo) {
		t.Helper()
		for i, p := range leaders { // 其他人先移開，避免擋在面前
			deps.World.UpdatePosition(p.SessionID, 33100+int32(i)*10, 33100, 4, 0)
		}
		deps.World.UpdatePosition(inviter.SessionID, 33000, 33000, 4, 0)
		deps.World.UpdatePosition(target.SessionID, 33000, 32999, 4, 4)
		handler.HandleRankControl(inviter.Session, request(byte(3), byte(0), ""), deps)
		if target.PendingYesNoType != 223 {
			t.Fatalf("%s 應收到聯盟邀請", target.Name)
		}
		handler.HandleAttr(target.Session, request(uint16(223), byte(1)), deps)
	}
	leave := func(p *world.PlayerInfo) {
		t.Helper()
		handler.HandleRankControl(p.Session, request(byte(4), byte(0), ""), deps)
		if p.PendingYesNoType != 1210 {
			t.Fatalf("%s 應收到退出聯盟的確認視窗", p.Name)
		}
		handler.HandleAttr(p.Session, request(uint16(1210), byte(1)), deps)
	}
	// expect 比對資料庫與記憶體；沒有 clanIDs 代表聯盟不存在。
	expect := func(step string, clanIDs ...int32) {
		t.Helper()
		rows, err := deps.AllianceRepo.LoadAll(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		var saved []int32
		for _, r := range rows {
			for _, id := range r.ClanIDs {
				if id != 0 {
					saved = append(saved, id)
				}
			}
		}
		if !slices.Equal(saved, clanIDs) {
			t.Fatalf("%s：資料庫=%v，預期 %v", step, saved, clanIDs)
		}
		for _, p := range leaders {
			joined := deps.Alliances.GetAllianceByClan(p.ClanID) != nil
			if joined != slices.Contains(clanIDs, p.ClanID) {
				t.Fatalf("%s：血盟 %d 在記憶體的聯盟狀態=%v，與資料庫不一致", step, p.ClanID, joined)
			}
		}
	}

	restore := failOn(t, db, "character_alliance", "INSERT")
	join(a, b)
	expect("建立時寫入失敗")
	restore()
	join(a, b)
	expect("建立", 101, 102)

	restore = failOn(t, db, "character_alliance", "UPDATE")
	join(a, c)
	expect("加入時寫入失敗", 101, 102)
	restore()
	join(a, c)
	join(a, d)
	expect("加入", 101, 102, 103, 104)

	restore = failOn(t, db, "character_alliance", "UPDATE")
	leave(d)
	expect("退出時寫入失敗", 101, 102, 103, 104)
	restore()
	leave(d)
	leave(c)
	expect("退出", 101, 102)

	restore = failOn(t, db, "character_alliance", "DELETE")
	leave(b)
	expect("解散時寫入失敗", 101, 102)
	restore()
	leave(b)
	expect("只剩一個血盟時解散")
}

// 聯盟聊天只送給聯盟內的線上盟員；隱身時不透露發話者。
func TestAllianceChatReachesAlliedClans(t *testing.T) {
	deps := newFlowDeps(t)
	speaker, _ := newPlayer(t, deps, 1, "甲")
	ally, _ := newPlayer(t, deps, 2, "乙")
	outsider, _ := newPlayer(t, deps, 3, "丙")
	for i, p := range []*world.PlayerInfo{speaker, ally, outsider} {
		p.ClanID = 101 + int32(i)
		p.Food = 100
		deps.World.Clans.AddClan(&world.ClanInfo{
			ClanID: p.ClanID, ClanName: "盟" + p.Name, LeaderID: p.CharID,
			Members: map[int32]*world.ClanMember{p.CharID: {CharID: p.CharID}},
		})
	}
	say := func() {
		handler.HandleChat(speaker.Session, request(byte(handler.ChatAlliance), "集合"), deps)
	}
	text := bytes.TrimRight(packet.EncodeString("[盟甲][甲] 集合"), "\x00")

	say() // 沒有聯盟管理器時忽略
	deps.Alliances = handler.NewAllianceManager()
	say()
	if contains(drain(speaker.Session), packet.S_OPCODE_SAY, text) {
		t.Fatal("沒有聯盟時不應送出聯盟聊天")
	}

	// 第三格是已不存在的血盟，應略過
	deps.Alliances.AddAlliance(&handler.AllianceInfo{OrderID: 1, ClanIDs: [4]int32{101, 102, 999, 0}})
	speaker.Invisible = true
	say()
	hidden := append([]byte{handler.ChatAlliance, 0, 0, 0, 0}, text...)
	for _, p := range []*world.PlayerInfo{speaker, ally} {
		if !contains(drain(p.Session), packet.S_OPCODE_SAY, hidden) {
			t.Errorf("%s 應收到不含發話者 ID 的聯盟聊天", p.Name)
		}
	}
	if contains(drain(outsider.Session), packet.S_OPCODE_SAY, text) {
		t.Error("聯盟外的血盟不應收到聯盟聊天")
	}
}

// 從使用道具封包點燈、燒盡、加燈油，全程使用正式道具表。
func TestLanternLifecycleThroughUseItem(t *testing.T) {
	deps := newServerDeps(t)
	p, sess := newPlayer(t, deps, 1, "甲")
	lantern := give(t, deps, p, 40002, 1)
	oil := give(t, deps, p, 40003, 2)
	use := func(it *world.InvItem) {
		handler.HandleUseItem(sess, request(it.ObjectID), deps)
	}

	use(lantern)
	if !lantern.Lit {
		t.Fatal("燈籠應點亮")
	}
	lantern.LightFuel = 1
	handler.TickPlayerLightFuel(p, deps)
	use(lantern)
	if lantern.Lit {
		t.Fatal("燃料耗盡後不應再點亮")
	}
	use(oil)
	if lantern.LightFuel != handler.DefaultLightFuel(40002) || total(p, 40003) != 1 {
		t.Fatalf("加燈油後 fuel=%d、剩餘燈油=%d", lantern.LightFuel, total(p, 40003))
	}
	use(lantern)
	if !lantern.Lit {
		t.Fatal("加滿燃料後應能點亮")
	}
}
