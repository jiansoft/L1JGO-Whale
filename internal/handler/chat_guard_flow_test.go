package handler_test

import (
	"context"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/l1jgo/server/internal/chatlog"
	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/handler"
	l1net "github.com/l1jgo/server/internal/net"
	"github.com/l1jgo/server/internal/net/packet"
	"github.com/l1jgo/server/internal/persist"
	"github.com/l1jgo/server/internal/world"
	"go.uber.org/zap"
)

// hasMsg 回報是否收到指定編號的伺服器訊息。
func hasMsg(packets [][]byte, id uint16) bool {
	return slices.ContainsFunc(packets, func(p []byte) bool {
		return p[0] == packet.S_OPCODE_MESSAGE_CODE && p[1] == byte(id) && p[2] == byte(id>>8)
	})
}

// hasBanIcon 回報是否收到指定秒數的禁言圖示。
func hasBanIcon(packets [][]byte, seconds uint16) bool {
	return contains(packets, packet.S_OPCODE_EVENT, []byte{packet.S_OPCODE_EVENT, 36, byte(seconds), byte(seconds >> 8)})
}

func TestGMChatBan(t *testing.T) {
	deps, gm, sess := newGMFlow(t)
	run := gmRunner(t, deps, gm, sess)
	p, pSess := newPlayer(t, deps, 2, "乙")
	p.Level = 60
	otherGM, _ := newPlayer(t, deps, 3, "丙")
	otherGM.AccessLevel = 200

	for cmd, reply := range map[string]string{
		".chatng": "用法", ".chatng 乙": "用法", ".chatng 乙 x": "用法", ".chatng 乙 -1": "用法", ".chatng 乙 1001": "用法",
		".chatng 沒這個人 5": "找不到玩家", ".chatng 丙 5": "不能對 GM 使用", ".chatng 乙 0": "沒有被禁言",
	} {
		if got := run(cmd); !says(got, reply) {
			t.Errorf("%q 應回覆「%s」", cmd, reply)
		}
	}
	if p.HasBuff(handler.SkillStatusChatBan) || otherGM.HasBuff(handler.SkillStatusChatBan) {
		t.Fatal("參數不正確時不可禁言")
	}

	drain(pSess)
	run(".chatng 乙 5")
	if got := drain(pSess); !hasBanIcon(got, 300) || !hasMsg(got, 286) {
		t.Error("應顯示禁言圖示與訊息")
	}
	if buff := p.GetBuff(handler.SkillStatusChatBan); buff == nil || buff.TicksLeft != 300*5 {
		t.Fatalf("禁言時間 %+v", buff)
	}
	p.X, p.Y = gm.X+1, gm.Y
	for _, channel := range []byte{handler.ChatNormal, handler.ChatShout, handler.ChatWorld, handler.ChatTrade, handler.ChatClan} {
		handler.HandleChat(pSess, request(channel, "被擋下的話"), deps)
		if !hasMsg(drain(pSess), 242) || says(drain(sess), "被擋下的話") {
			t.Errorf("頻道 %d 沒有擋下", channel)
		}
	}
	handler.HandleWhisper(pSess, request(gm.Name, "被擋下的話"), deps)
	if !hasMsg(drain(pSess), 242) || says(drain(sess), "被擋下的話") {
		t.Error("密語沒有擋下")
	}
	if run(".chatng 乙 0"); p.HasBuff(handler.SkillStatusChatBan) {
		t.Fatal("0 分鐘應解除禁言")
	}
	if got := drain(pSess); !hasBanIcon(got, 0) || !hasMsg(got, 288) {
		t.Error("解除時應收起圖示並通知")
	}
	handler.HandleChat(pSess, request(byte(handler.ChatNormal), "可以說了"), deps)
	if !says(drain(sess), "可以說了") {
		t.Error("解除後應能說話")
	}
}

// 禁言會存檔，重新登入不能躲掉。
func TestChatBanSurvivesRelogin(t *testing.T) {
	deps := accountDeps(t)
	deps.Config.Character.AutoCreateAccounts = true
	deps.BuffIcons = must[*data.BuffIconTable](t)(data.LoadBuffIconTable("../../data/yaml/buff_icon_map.yaml"))
	sess := login(t, deps, 1, "talker", "secret-1")
	createHero(t, deps, sess, "話多")
	ch := must[*persist.CharacterRow](t)(deps.CharRepo.LoadByName(t.Context(), "話多"))
	before := &world.PlayerInfo{CharID: ch.ID}
	before.AddBuff(&world.ActiveBuff{SkillID: handler.SkillStatusChatBan, TicksLeft: 600 * 5})
	if err := deps.BuffRepo.SaveBuffs(t.Context(), ch.ID, handler.BuffRowsFromPlayer(before)); err != nil {
		t.Fatal(err)
	}
	handler.HandleEnterWorld(sess, request("話多"), deps)
	got := drain(sess)
	p := deps.World.GetBySession(sess.ID)
	if buff := p.GetBuff(handler.SkillStatusChatBan); buff == nil || buff.TicksLeft != 600*5 {
		t.Fatalf("登入後的禁言 %+v", buff)
	}
	if !hasBanIcon(got, 600) {
		t.Error("登入時應顯示禁言圖示")
	}
}

func TestChatFloodBan(t *testing.T) {
	deps := newFlowDeps(t)
	p, sess := newPlayer(t, deps, 1, "甲")
	say := func(n int) (got [][]byte) {
		for range n {
			handler.HandleChat(sess, request(byte(handler.ChatNormal), "洗"), deps)
			got = append(got, drain(sess)...)
		}
		return got
	}
	say(3)
	p.ChatSince = p.ChatSince.Add(-3 * time.Second) // 過了 2 秒，重新計算
	if say(4); p.HasBuff(handler.SkillStatusChatBan) {
		t.Fatal("間隔夠久不算洗頻")
	}
	if got := say(1); !p.HasBuff(handler.SkillStatusChatBan) || !hasBanIcon(got, 120) || !hasMsg(got, 153) || !says(got, "洗") {
		t.Fatal("2 秒內第 4 句送出後應禁言 2 分鐘")
	}
	if buff := p.GetBuff(handler.SkillStatusChatBan); buff.TicksLeft != 120*5 {
		t.Fatalf("禁言 %d tick", buff.TicksLeft)
	}

	gm, gmSess := newPlayer(t, deps, 2, "管理")
	gm.AccessLevel = 200
	for range 10 {
		handler.HandleChat(gmSess, request(byte(handler.ChatNormal), "公告"), deps)
		drain(gmSess)
	}
	if gm.HasBuff(handler.SkillStatusChatBan) {
		t.Error("GM 不受限制")
	}
}

func TestGMWorldChatSwitch(t *testing.T) {
	deps, gm, sess := newGMFlow(t)
	run := gmRunner(t, deps, gm, sess)
	p, pSess := newPlayer(t, deps, 2, "乙")
	p.Level, p.Food = 60, 100
	if !says(run(".chat"), "開啟") || !says(run(".chat x"), "用法") || deps.World.WorldChatOff {
		t.Fatal("預設開啟，參數不正確時不變更")
	}
	if !says(run(".chat off"), "關閉") || !says(run(".chat"), "關閉") {
		t.Fatal("應關閉全體聊天")
	}
	for _, channel := range []byte{handler.ChatWorld, handler.ChatTrade} {
		p.ChatLines = 0
		handler.HandleChat(pSess, request(channel, "玩家的話"), deps)
		if !hasMsg(drain(pSess), 510) || says(drain(sess), "玩家的話") {
			t.Errorf("頻道 %d 應關閉", channel)
		}
		gm.Food = 100
		handler.HandleChat(sess, request(channel, "管理的話"), deps)
		drain(sess)
		if !says(drain(pSess), "管理的話") {
			t.Errorf("GM 仍可使用頻道 %d", channel)
		}
	}
	if p.Food != 100 {
		t.Error("沒有送出時不可扣飽食度")
	}
	run(".chat on")
	handler.HandleChat(pSess, request(byte(handler.ChatWorld), "重新開放"), deps)
	if !says(drain(sess), "重新開放") {
		t.Error("開啟後應能說話")
	}
}

// chatStore 收下聊天紀錄。
type chatStore struct {
	mu   sync.Mutex
	rows []persist.ChatLogRow
}

func (s *chatStore) Insert(_ context.Context, rows []persist.ChatLogRow) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.rows = append(s.rows, rows...)
	return nil
}

func (s *chatStore) Purge(context.Context, time.Time) (int64, error) { return 0, nil }

// 各頻道真的送出的發言都要記錄；被擋下的不記。
func TestChatLogRecordsEveryChannel(t *testing.T) {
	deps := newFlowDeps(t)
	store := &chatStore{}
	deps.ChatLog = chatlog.New(store, zap.NewNop(), true, 0)
	deps.Alliances = handler.NewAllianceManager()
	p, sess := newPlayer(t, deps, 1, "甲")
	p.AccessLevel, p.Food = 200, 100
	other, otherSess := newPlayer(t, deps, 2, "乙")
	say := func(s *l1net.Session, channel byte, text string) {
		handler.HandleChat(s, request(channel, text), deps)
		drain(sess)
		drain(otherSess)
	}
	channels := []byte{handler.ChatNormal, handler.ChatShout, handler.ChatWorld, handler.ChatTrade, handler.ChatClan,
		handler.ChatOfficer, handler.ChatClanNotice, handler.ChatParty, handler.ChatAlliance}

	other.AddBuff(&world.ActiveBuff{SkillID: handler.SkillStatusChatBan, TicksLeft: 100})
	say(otherSess, handler.ChatNormal, "被禁言")
	for _, channel := range channels[4:] {
		say(sess, channel, "沒有血盟或隊伍")
	}

	deps.World.Clans.AddClan(&world.ClanInfo{ClanID: 7, ClanName: "測試盟", LeaderID: p.CharID, Members: map[int32]*world.ClanMember{p.CharID: {CharID: p.CharID}}})
	deps.World.Clans.AddClan(&world.ClanInfo{ClanID: 8, ClanName: "友盟", Members: map[int32]*world.ClanMember{other.CharID: {CharID: other.CharID}}})
	deps.Alliances.AddAlliance(&handler.AllianceInfo{OrderID: 1, ClanIDs: [4]int32{7, 8}})
	p.ClanID, p.ClanName = 7, "測試盟"
	deps.World.Parties.CreateParty(p.CharID, other.CharID, world.PartyTypeNormal)
	for _, channel := range channels {
		p.ClanRank = world.ClanRankLeagueVicePrince
		if channel == handler.ChatClanNotice {
			p.ClanRank = world.ClanRankPrince
		}
		say(sess, channel, "內容")
	}
	handler.HandleWhisper(sess, request("乙", "悄悄話"), deps)
	handler.HandleWhisper(sess, request("沒這個人", "送不出去"), deps)
	deps.ChatLog.Close()

	var got []byte
	for _, row := range store.rows[:len(store.rows)-1] {
		got = append(got, byte(row.Channel))
		if row.Text != "內容" || row.CharID != 1 || row.CharName != "甲" || row.Account != "甲" || row.ClanName != "測試盟" ||
			row.MapID != 4 || row.X != p.X || row.Y != p.Y || row.At.IsZero() || row.Target != "" {
			t.Errorf("紀錄內容 %+v", row)
		}
	}
	if !slices.Equal(got, channels) {
		t.Errorf("記錄的頻道 %v，應為 %v", got, channels)
	}
	if last := store.rows[len(store.rows)-1]; last.Channel != handler.ChatWhisper || last.Target != "乙" || last.Text != "悄悄話" {
		t.Errorf("密語紀錄 %+v", last)
	}
}
