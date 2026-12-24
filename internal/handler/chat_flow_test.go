package handler_test

import (
	"testing"

	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/world"
)

// 血盟、隊伍、交易頻道與密語：只送給該收的人，被封鎖時對方收不到；dmg 指令切換傷害數字。
func TestChatChannelsReachTheRightPeople(t *testing.T) {
	deps, leader, member, outsider := clanFixture(t)
	say := func(p *world.PlayerInfo, kind byte, text string) {
		drain(leader.Session)
		drain(member.Session)
		drain(outsider.Session)
		p.ChatLines = 0 // 這裡不測洗頻禁言
		handler.HandleChat(p.Session, request(kind, text), deps)
	}
	got := func(p *world.PlayerInfo) bool { return len(drain(p.Session)) > 0 }

	say(leader, handler.ChatClan, "盟頻")
	if !got(member) || got(outsider) {
		t.Fatal("血盟頻道只送給盟員")
	}
	say(outsider, handler.ChatClan, "沒有血盟")
	if got(member) {
		t.Fatal("沒有血盟的人不能用盟頻")
	}

	// 幹部頻道：聯合血盟的幹部互通；盟主公告：全盟都收得到，封鎖也擋不住
	say(leader, handler.ChatOfficer, "一般君主")
	if got(leader) || got(member) {
		t.Fatal("一般血盟的君主不能用幹部頻道")
	}
	leader.ClanRank = world.ClanRankLeaguePrince
	say(leader, handler.ChatOfficer, "幹部")
	if !got(leader) || got(member) {
		t.Fatal("幹部頻道只送給幹部")
	}
	member.ClanRank = world.ClanRankLeagueGuardian
	say(leader, handler.ChatOfficer, "幹部")
	if !got(member) || got(outsider) {
		t.Fatal("聯盟守護騎士應收到幹部頻道")
	}
	member.ExcludeList = []string{leader.Name}
	say(leader, handler.ChatOfficer, "被封鎖")
	if got(member) {
		t.Fatal("封鎖的人收不到幹部頻道")
	}
	say(leader, handler.ChatClanNotice, "公告")
	if !got(member) || !got(leader) || got(outsider) {
		t.Fatal("盟主公告應送給全盟")
	}
	member.ExcludeList = nil
	say(member, handler.ChatClanNotice, "不是盟主")
	if got(leader) {
		t.Fatal("只有盟主能發公告")
	}

	say(leader, handler.ChatParty, "沒有隊伍")
	if got(member) {
		t.Fatal("沒有隊伍不能用隊頻")
	}
	deps.World.Parties.CreateParty(leader.CharID, outsider.CharID, world.PartyType(0))
	say(leader, handler.ChatParty, "隊頻")
	if !got(outsider) || got(member) {
		t.Fatal("隊伍頻道只送給隊員")
	}

	say(member, handler.ChatTrade, "收購")
	if !got(leader) || !got(outsider) {
		t.Fatal("交易頻道送給所有人")
	}
	outsider.ExcludeList = []string{member.Name}
	say(member, handler.ChatTrade, "再收購")
	if got(outsider) {
		t.Fatal("封鎖的人收不到交易頻道")
	}
	say(member, handler.ChatNormal, "")
	say(member, 99, "未知頻道")

	// 密語
	whisper := func(from *world.PlayerInfo, to, text string) {
		drain(from.Session)
		drain(leader.Session)
		handler.HandleWhisper(from.Session, request(to, text), deps)
	}
	whisper(member, leader.Name, "悄悄話")
	if !got(leader) || !got(member) {
		t.Fatal("密語應送到對方並回顯給自己")
	}
	whisper(member, outsider.Name, "被封鎖")
	if !got(member) {
		t.Fatal("被封鎖時應通知發話者")
	}
	whisper(member, "不存在的人", "找不到")
	if !got(member) {
		t.Fatal("找不到對象應通知")
	}
	whisper(member, "", "")

	deps.Config.Gameplay.DamageNumbers = true
	view := member.AttackView
	say(member, handler.ChatNormal, "dmg")
	say(member, handler.ChatNormal, "DMG")
	say(member, handler.ChatNormal, "dmg")
	if member.AttackView == view {
		t.Fatal("dmg 應切換傷害數字顯示")
	}
	drain(member.Session)
	// 伺服器關閉傷害數字後，玩家不能自己打開
	deps.Config.Gameplay.DamageNumbers = false
	member.AttackView = false
	say(member, handler.ChatNormal, "dmg")
	if member.AttackView || !got(member) {
		t.Fatal("伺服器關閉傷害數字時，dmg 只應回覆提示")
	}
	handler.HandleSay(member.Session, request(byte(handler.ChatNormal), "大家好"), deps)
	if !got(member) {
		t.Fatal("一般說話應回顯給自己")
	}
}
