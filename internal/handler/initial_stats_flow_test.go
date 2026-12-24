package handler_test

import (
	"testing"

	"github.com/l1jgo/server/internal/charcalc"
	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/net/packet"
	"github.com/l1jgo/server/internal/world"
)

// 建立角色時分配的能力要存進資料庫，登入後算出加成並告訴客戶端。
func TestCreatedStatsGiveBonusAfterLogin(t *testing.T) {
	f := newCreateFlow(t)
	if !f.create("勇者", 1, 0, [6]byte{18, 13, 14, 10, 12, 8}) {
		t.Fatal("建立角色失敗")
	}
	row, err := f.deps.CharRepo.LoadByName(t.Context(), "勇者")
	if err != nil || row == nil {
		t.Fatal(err)
	}
	if got, want := charcalc.InitialStatsFrom(row.InitialStats), (charcalc.InitialStats{Str: 18, Dex: 13, Con: 14, Wis: 10, Cha: 12, Int: 8}); got != want {
		t.Fatalf("存下的創角能力 %+v，應為 %+v", got, want)
	}

	sess := newSession(t, 1)
	handler.SendInitialGrowth(sess, &world.PlayerInfo{ClassType: 1, Initial: charcalc.InitialStatsFrom(row.InitialStats)})
	// 力量 +2、敏捷 +1、精神 +1
	if !contains(drain(sess), packet.S_OPCODE_CHARSYNACK, []byte{4, 0x02, 0x11, 0x00}) {
		t.Error("沒有送創角能力的增加量")
	}
}

// 創角加成算進抗魔、防禦與負重；沒有紀錄的舊角色不變。
func TestInitialStatsAffectArmorResistanceAndLoad(t *testing.T) {
	p := &world.PlayerInfo{ClassType: 1, Level: 1, Str: 18, Dex: 15, Con: 17, Wis: 12, AC: 10}
	handler.SyncBaseACMR(p)
	ac, mr, load := p.AC, handler.TotalMR(p), world.PlayerMaxWeight(p)
	p.SetInitial(charcalc.InitialStats{Str: 18, Dex: 15, Con: 17, Wis: 12, Cha: 12, Int: 8})
	if !handler.SyncBaseACMR(p) || p.AC != ac-3 || handler.TotalMR(p) != mr+2 {
		t.Errorf("防禦 %d→%d，抗魔 %d→%d", ac, p.AC, mr, handler.TotalMR(p))
	}
	if got := world.PlayerMaxWeight(p); got != load*104/100 { // 騎士體質 15 以上多 4%
		t.Errorf("負重 %d→%d", load, got)
	}
}
