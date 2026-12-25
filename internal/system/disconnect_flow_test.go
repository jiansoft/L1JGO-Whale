package system

// 斷線處理：角色資料必須寫回資料庫，隊伍、交易與同伴要收拾乾淨。

import (
	"testing"

	"github.com/l1jgo/server/internal/persist"
	"github.com/l1jgo/server/internal/world"
)

type disconnectFlow struct {
	*fullWorld
	in *InputSystem
	db *persist.DB
}

func newDisconnectFlow(t *testing.T) *disconnectFlow {
	t.Helper()
	db := newFlowDB(t)
	w := newFullWorld(t)
	w.deps.AccountRepo, w.deps.CharRepo = persist.NewAccountRepo(db), persist.NewCharacterRepo(db)
	w.deps.ItemRepo, w.deps.BuffRepo = persist.NewItemRepo(db), persist.NewBuffRepo(db)
	in := &InputSystem{
		worldState: w.deps.World, mapData: w.deps.MapData, log: w.deps.Log,
		accountRepo: w.deps.AccountRepo, charRepo: w.deps.CharRepo,
		itemRepo: w.deps.ItemRepo, buffRepo: w.deps.BuffRepo,
	}
	return &disconnectFlow{fullWorld: w, in: in, db: db}
}

// saved 建立資料庫裡真的存在的角色。
func (f *disconnectFlow) saved(t *testing.T, name string) *world.PlayerInfo {
	t.Helper()
	if _, err := f.deps.AccountRepo.Create(t.Context(), name, "pw-123456", "", ""); err != nil {
		t.Fatal(err)
	}
	row := &persist.CharacterRow{AccountName: name, Name: name, Level: 30}
	if err := f.deps.CharRepo.Create(t.Context(), row); err != nil {
		t.Fatal(err)
	}
	p := f.player(t, row.ID, name)
	p.Session.AccountName = name
	return p
}

func TestDisconnectKeepsSpellsAndDropsExpiredBuffs(t *testing.T) {
	f := newDisconnectFlow(t)
	p := f.saved(t, "法師")
	ctx := t.Context()

	// 先前自動存檔留下的 buff；之後角色身上已經沒有任何 buff
	if err := f.deps.BuffRepo.SaveBuffs(ctx, p.CharID, []persist.BuffRow{{CharID: p.CharID, SkillID: 26, RemainingTime: 100}}); err != nil {
		t.Fatal(err)
	}
	p.KnownSpells = []int32{4, 26}
	p.ActiveBuffs = nil
	give(t, f.deps, p, world.AdenaItemID, 777)
	if err := f.deps.CharRepo.SetOnline(ctx, p.CharID, true); err != nil {
		t.Fatal(err)
	}

	f.in.handleDisconnect(p.Session)

	var online bool
	if err := f.db.Pool.QueryRow(ctx, "SELECT online_status FROM characters WHERE id = $1", p.CharID).Scan(&online); err != nil || online {
		t.Errorf("離開後角色要記成離線 online=%v err=%v", online, err)
	}

	spells, err := f.deps.CharRepo.LoadKnownSpells(ctx, "法師")
	if err != nil || len(spells) != 2 {
		t.Errorf("剛學的魔法應保存 %v %v", spells, err)
	}
	buffs, err := f.deps.BuffRepo.LoadByCharID(ctx, p.CharID)
	if err != nil || len(buffs) != 0 {
		t.Errorf("已消失的 buff 不應在下次登入復活 %v %v", buffs, err)
	}
	items, err := f.deps.ItemRepo.LoadByCharID(ctx, p.CharID)
	if err != nil || len(items) != 1 || items[0].Count != 777 {
		t.Errorf("背包 %v %v", items, err)
	}
}

func TestDisconnectCleansUpGroupsTradeAndCompanions(t *testing.T) {
	f := newDisconnectFlow(t)
	ws := f.deps.World
	leader, second, third := f.saved(t, "甲"), f.saved(t, "乙"), f.saved(t, "丙")

	// 三人隊伍與聊天隊伍、血盟倉庫鎖定、交易中、決鬥中
	ws.Parties.CreateParty(leader.CharID, second.CharID, world.PartyTypeNormal)
	ws.Parties.AddMember(leader.CharID, third.CharID)
	ws.ChatParties.CreateParty(leader.CharID, second.CharID)
	ws.ChatParties.AddMember(leader.CharID, third.CharID)
	for _, p := range []*world.PlayerInfo{leader, second, third} {
		p.PartyID = leader.CharID
	}
	ws.Clans.AddClan(&world.ClanInfo{ClanID: 9, WarehouseUsingCharID: third.CharID, Members: map[int32]*world.ClanMember{}})
	third.ClanID = 9
	offered := give(t, f.deps, third, 35, 1)
	give(t, f.deps, third, world.AdenaItemID, 500)
	f.deps.Trade.InitiateTrade(third.Session, third, second)
	f.deps.Trade.HandleYesNo(second.Session, second, third.CharID, true)
	f.deps.Trade.AddItem(third.Session, third, offered.ObjectID, 1)
	third.FightId, second.FightId = second.CharID, third.CharID

	f.in.handleDisconnect(third.Session)
	if len(ws.Parties.GetParty(leader.CharID).Members) != 2 || second.TradePartnerID != 0 || second.FightId != 0 {
		t.Fatal("一般隊員斷線後隊伍續存、交易與決鬥結束")
	}
	if ws.Clans.GetClan(9).WarehouseUsingCharID != 0 {
		t.Fatal("血盟倉庫應解鎖")
	}
	items, err := f.deps.ItemRepo.LoadByCharID(t.Context(), third.CharID)
	if err != nil || len(items) != 2 {
		t.Fatalf("交易中放上去的道具應存回 %v %v", items, err)
	}

	f.in.handleDisconnect(leader.Session)
	if ws.Parties.GetParty(second.CharID) != nil || second.PartyID != 0 || ws.ChatParties.IsInParty(second.CharID) {
		t.Fatal("隊長斷線應解散")
	}
}
