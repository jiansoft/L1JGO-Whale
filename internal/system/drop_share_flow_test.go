package system

import (
	"testing"

	"github.com/l1jgo/server/internal/world"
)

// 自動分配隊伍：掉落物只分給同地圖、在範圍內且活著的隊員，仇恨越高越常拿到。
func TestAutoShareDropsGoToNearbyLivingMembers(t *testing.T) {
	w := newFullWorld(t)
	ws := w.deps.World
	killer := w.player(t, 1, "甲")
	w.inField(t, killer)
	near := w.player(t, 2, "乙")
	far := w.player(t, 3, "丙")
	dead := w.player(t, 4, "丁")
	ws.UpdatePosition(near.SessionID, killer.X+1, killer.Y, killer.MapID, 0)
	ws.UpdatePosition(far.SessionID, killer.X+40, killer.Y, killer.MapID, 0)
	ws.UpdatePosition(dead.SessionID, killer.X, killer.Y+1, killer.MapID, 0)
	dead.Dead = true

	party := ws.Parties.CreateParty(killer.CharID, near.CharID, world.PartyTypeAutoShare)
	ws.Parties.AddMember(killer.CharID, far.CharID)
	ws.Parties.AddMember(killer.CharID, dead.CharID)
	for _, p := range []*world.PlayerInfo{killer, near, far, dead} {
		p.PartyID = party.LeaderID
	}
	w.deps.Config.Rates.DropRate = 1000

	mob := w.npc(t, 45005, killer.X, killer.Y+2)
	mob.HateList = map[uint64]int32{killer.SessionID: 1, near.SessionID: 99}
	count := func(p *world.PlayerInfo) int32 {
		if it := p.Inv.FindByItemID(40056); it != nil {
			return it.Count
		}
		return 0
	}
	for range 200 {
		w.deps.ItemUse.GiveDrops(killer, mob)
	}
	w.drain()
	if count(far) != 0 || count(dead) != 0 {
		t.Errorf("範圍外或死亡的隊員不應分到：遠=%d 死=%d", count(far), count(dead))
	}
	if count(killer)+count(near) != 200 || count(near) <= count(killer) {
		t.Errorf("仇恨高的隊員應拿得多：擊殺者=%d 隊員=%d", count(killer), count(near))
	}

	// 打過的人走遠了就分不到，全部給擊殺者
	ws.UpdatePosition(near.SessionID, killer.X+40, killer.Y+1, killer.MapID, 0)
	before := count(killer)
	for range 10 {
		w.deps.ItemUse.GiveDrops(killer, mob)
	}
	if count(killer) != before+10 {
		t.Errorf("擊殺者應拿到全部：%d → %d", before, count(killer))
	}

	// 一般隊伍也照仇恨抽，沒動手的隊員分不到
	delete(mob.HateList, near.SessionID)
	party.PartyType = world.PartyTypeNormal
	ws.UpdatePosition(near.SessionID, killer.X+1, killer.Y, killer.MapID, 0)
	nearBefore := count(near)
	for range 10 {
		w.deps.ItemUse.GiveDrops(killer, mob)
	}
	if count(near) != nearBefore {
		t.Error("沒動手的隊員不應分到掉落物")
	}
	w.drain()
}
