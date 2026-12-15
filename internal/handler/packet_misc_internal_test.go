package handler

import (
	"testing"

	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/world"
)

// 小型通知封包：每個送出函式都要確實送出封包，建構函式要帶出內容。
func TestSmallNoticePackets(t *testing.T) {
	sess := builderSession(t, 1)
	p := &world.PlayerInfo{CharID: 1, SessionID: 1, Session: sess, Inv: world.NewInventory(), MapID: 4}
	deps := &Deps{World: world.NewState()}
	deps.World.AddPlayer(p)
	item := p.Inv.AddItem(40010, 1, "藥水", 1, 1, true, 1)
	info := &data.ItemInfo{Name: "藥水"}

	for name, send := range map[string]func(){
		"護盾圖示":   func() { sendIconShield(sess, 10, 1) },
		"水之生命解除": func() { SendWaterLifeCancel(sess) },
		"傷害數字":   func() { SendDamageNumbers(sess, 2, 1234) },
		"精準目標":   func() { SendTrueTarget(sess, 2, 1, "集火") },
		"弱點階段":   func() { SendPacketBoxDk(sess, 2) },
		"舒服多了":   func() { SendPacketBoxHpMsg(sess) },
		"告示板":    func() { SendItemBoard(sess, 1, "內容") },
		"回憶藥水":   func() { SendCharResetElixir(sess, 5) },
		"限時地圖":   func() { SendMapTimer(sess, 90) },
		"信件音效":   func() { SendMailSound(sess, 1) },
		"道具顏色":   func() { sendItemColor(sess, item.ObjectID, 0) },
		"道具名稱":   func() { sendItemNameUpdate(sess, item, info) },
		"勇敢廣播":   func() { sendBraveToAll(p, deps, 1, 10) },
		"加速廣播":   func() { sendSpeedToAll(p, deps, 1, 10) },
	} {
		send()
		if len(sent(sess)) == 0 {
			t.Errorf("%s 沒有送出封包", name)
		}
	}
	if len(BuildCastleMaster(1, 2)) == 0 || len(BuildPacketBoxDk(2)) == 0 {
		t.Error("封包不可為空")
	}
}

// 背包裡有結婚戒指與箭矢時要找得到，沒有時回零值。
func TestFindRingAndArrow(t *testing.T) {
	items, err := data.LoadItemTable("../../data/yaml/weapon_list.yaml", "../../data/yaml/armor_list.yaml", "../../data/yaml/etcitem_list.yaml")
	if err != nil {
		t.Fatal(err)
	}
	deps := &Deps{Items: items}
	p := &world.PlayerInfo{Inv: world.NewInventory()}
	if findRingID(p) != 0 || findRingID(&world.PlayerInfo{}) != 0 || FindArrow(p, deps) != nil {
		t.Fatal("空背包不應找到任何東西")
	}
	p.Inv.AddItem(ringMinID, 1, "戒指", 0, 0, false, 1)
	p.Inv.AddItem(40743, 5, "箭", 0, 0, true, 1)
	if findRingID(p) != ringMinID || FindArrow(p, deps) == nil {
		t.Fatalf("戒指=%d 箭=%v", findRingID(p), FindArrow(p, deps))
	}
}

type recordingQuestWorld struct {
	QuestWorldManager
	entered, exited int
}

func (r *recordingQuestWorld) Enter(*world.PlayerInfo, int32) *world.QuestInstance {
	r.entered++
	return nil
}

func (r *recordingQuestWorld) Exit(*world.PlayerInfo) bool {
	r.exited++
	return true
}

// 對話腳本的效果：只拿得走未裝備且數量足夠的道具，缺子系統時安全失敗。
func TestDialogEffects(t *testing.T) {
	sess := builderSession(t, 1)
	p := &world.PlayerInfo{Session: sess, Inv: world.NewInventory()}
	worn := p.Inv.AddItem(35, 1, "劍", 0, 0, false, 1)
	worn.Equipped = true
	p.Inv.AddItem(40308, 100, "金幣", 0, 0, true, 1)
	quest := &recordingQuestWorld{}
	a := newDialogEffectAdapter(&Deps{QuestWorld: quest})

	if a.GiveItem(sess, p, 40010, 1) {
		t.Error("沒有道具系統時應回報失敗")
	}
	if a.TakeItem(sess, p, 35, 1) || a.TakeItem(sess, p, 40308, 101) || a.TakeItem(sess, nil, 40308, 1) {
		t.Error("裝備中、數量不足或沒有角色時不可拿走")
	}
	if !a.TakeItem(sess, p, 40308, 40) || p.Inv.GetAdena() != 60 {
		t.Errorf("扣款後剩 %d", p.Inv.GetAdena())
	}
	if !a.TakeItem(sess, p, 40308, 60) || p.Inv.GetAdena() != 0 {
		t.Error("拿完應從背包移除")
	}
	a.SendSystemMessage(sess, "訊息")
	a.Teleport(p, 4, 10, 20, 2)
	a.Teleport(nil, 4, 10, 20, 2)
	if p.X != 10 || p.Y != 20 || p.MapID != 4 {
		t.Errorf("傳送到 (%d,%d,%d)", p.X, p.Y, p.MapID)
	}
	a.ExitDungeon(p) // 不在副本裡不會動作
	p.ShowID = 3
	a.EnterDungeon(p, 1)
	a.ExitDungeon(p)
	a.EnterDungeon(nil, 1)
	a.ExitDungeon(nil)
	if quest.entered != 1 || quest.exited != 1 {
		t.Errorf("進出副本次數 %d/%d", quest.entered, quest.exited)
	}

	SetDialogManagerForLive(&Deps{})
	if RenderLiveDialog(yamlDialogRenderKey, p) != "" || RenderLiveDialog("沒有這個", p) != "" {
		t.Error("沒有對話資料時應回空字串")
	}
}
