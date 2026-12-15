package handler

import (
	"encoding/binary"
	"testing"
	"time"

	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/persist"
	"github.com/l1jgo/server/internal/scripting"
	"github.com/l1jgo/server/internal/world"
	"go.uber.org/zap"
)

// 圖示表裡的每一個 buff，施加與取消都只送一個封包。
func TestEveryBuffIconSendsOnePacket(t *testing.T) {
	icons, err := data.LoadBuffIconTable("../../data/yaml/buff_icon_map.yaml")
	if err != nil {
		t.Fatal(err)
	}
	deps := &Deps{BuffIcons: icons}
	p := &world.PlayerInfo{CharID: 1, Session: builderSession(t, 1), Str: 18, Dex: 18}
	sentTypes := 0
	for skillID := int32(0); skillID < 500; skillID++ {
		if icons.Get(skillID) == nil {
			continue
		}
		for _, seconds := range []uint16{120, 0} {
			sendBuffIcon(p, skillID, seconds, deps)
			if n := len(sent(p.Session)); n != 1 {
				t.Errorf("技能 %d（%s）秒數 %d 送出 %d 個封包", skillID, icons.Get(skillID).Type, seconds, n)
			}
		}
		sentTypes++
	}
	sendBuffIcon(p, 99999, 10, deps)
	if sentTypes == 0 || len(sent(p.Session)) != 0 {
		t.Fatalf("圖示 %d 種", sentTypes)
	}
}

func TestCharConfigAndMailListPackets(t *testing.T) {
	sess := builderSession(t, 1)
	config := func(length uint32, data ...byte) []byte {
		return append(binary.LittleEndian.AppendUint32(nil, length), data...)
	}
	sendCharConfig(sess, nil)
	sendCharConfig(sess, config(0, 1))
	if n := len(sent(sess)); n != 0 {
		t.Fatalf("空設定不應送出：%d", n)
	}
	sendCharConfig(sess, config(1, 9))
	if n := len(sent(sess)); n != 1 {
		t.Fatalf("設定應送出一次：%d", n)
	}

	me := &world.PlayerInfo{Name: "甲", Session: sess}
	mails := []persist.MailRow{
		{ID: 1, Sender: "甲", Receiver: "乙", Date: time.Unix(1000, 0), Subject: []byte{'a', 0, 0}},
		{ID: 2, Sender: "乙", Receiver: "甲", ReadStatus: 1, Date: time.Unix(2000, 0), Subject: []byte{'b', 0, 0}},
	}
	SendMailList(sess, me, nil, 0)
	SendMailList(sess, me, mails, 0)
	got := sent(sess)
	if len(got) != 2 || len(got[1]) <= len(got[0]) {
		t.Fatalf("信件列表封包：%d", len(got))
	}
}

func TestBaseHPMPGrowsWithLevel(t *testing.T) {
	engine, err := scripting.NewEngine("../../scripts", zap.NewNop())
	if err != nil {
		t.Fatal(err)
	}
	defer engine.Close()
	deps := &Deps{Scripting: engine}
	for class := int16(0); class < 7; class++ {
		lowHP, lowMP := calcBaseHPMP(class, 1, 18, 18, deps)
		highHP, highMP := calcBaseHPMP(class, 60, 18, 18, deps)
		if lowHP <= 0 || lowMP < 0 || highHP <= lowHP || highMP < lowMP {
			t.Errorf("職業 %d：%d/%d → %d/%d", class, lowHP, lowMP, highHP, highMP)
		}
	}
}

func TestStartLiveDialogNeedsKnownRenderer(t *testing.T) {
	sess := builderSession(t, 1)
	p := &world.PlayerInfo{Session: sess}
	RegisterLiveDialogRenderer("test_live", func(*world.PlayerInfo) string { return "內容" })
	StartLiveDialog(nil, p, 1, "test_live", 1, 10)
	StartLiveDialog(sess, p, 1, "no_such_key", 1, 10)
	if p.LiveDialog != nil || len(sent(sess)) != 0 {
		t.Fatal("不應開啟對話")
	}
	StartLiveDialog(sess, p, 1, "test_live", 1, 10)
	if p.LiveDialog == nil || p.LiveDialog.ExpiresAt-p.LiveDialog.NextRefreshAt != 9 || len(sent(sess)) != 1 {
		t.Fatalf("對話狀態：%+v", p.LiveDialog)
	}
}
