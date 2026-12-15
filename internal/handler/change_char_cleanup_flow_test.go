package handler_test

import (
	"testing"

	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/world"
)

// 切換角色和斷線一樣要收拾乾淨：召喚獸、娃娃、寵物離開世界，血盟倉庫解鎖。
func TestChangeCharCleansUpLikeDisconnect(t *testing.T) {
	deps := accountDeps(t)
	deps.Config.Character.AutoCreateAccounts = true
	sess := login(t, deps, 1, "keeper", "secret-1")
	createHero(t, deps, sess, "勇者")
	handler.HandleEnterWorld(sess, request("勇者"), deps)
	drain(sess)
	p := deps.World.GetBySession(sess.ID)
	if p == nil {
		t.Fatal("進入世界失敗")
	}
	ws := deps.World
	ws.AddSummon(&world.SummonInfo{ID: world.NextNpcID(), OwnerCharID: p.CharID, X: p.X, Y: p.Y, MapID: p.MapID, HP: 1, MaxHP: 1})
	ws.AddDoll(&world.DollInfo{ID: world.NextNpcID(), OwnerCharID: p.CharID, X: p.X, Y: p.Y, MapID: p.MapID})
	ws.AddPet(&world.PetInfo{ID: world.NextNpcID(), OwnerCharID: p.CharID, X: p.X, Y: p.Y, MapID: p.MapID, HP: 1, MaxHP: 1})
	clan := &world.ClanInfo{ClanID: 888, ClanName: "測試盟", Members: map[int32]*world.ClanMember{}, WarehouseUsingCharID: p.CharID}
	ws.Clans.AddClan(clan)
	p.ClanID = clan.ClanID

	handler.HandleChangeChar(sess, request(), deps)
	drain(sess)

	if n := len(ws.GetSummonsByOwner(p.CharID)); n != 0 {
		t.Errorf("召喚獸還留在世界：%d", n)
	}
	if n := len(ws.GetDollsByOwner(p.CharID)); n != 0 {
		t.Errorf("娃娃還留在世界：%d", n)
	}
	if n := len(ws.GetPetsByOwner(p.CharID)); n != 0 {
		t.Errorf("寵物還留在世界：%d", n)
	}
	if clan.WarehouseUsingCharID != 0 {
		t.Error("血盟倉庫應解鎖")
	}
}
