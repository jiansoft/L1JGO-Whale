package handler_test

// 版本握手、角色列表、傳送門、拒絕名單、測試用 GM 指令與寵物、召喚選單。

import (
	"strings"
	"testing"

	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/net/packet"
	"github.com/l1jgo/server/internal/scripting"
	"github.com/l1jgo/server/internal/world"
	"go.uber.org/zap"
)

func TestVersionAndCharacterList(t *testing.T) {
	deps := newServerDeps(t)
	engine := scripting.NewEngine(zap.NewNop())
	deps.Scripting = engine
	deps.Config.Character.DefaultSlots = 4
	deps.BeginnerItems = must[*data.BeginnerItemTable](t)(data.LoadBeginnerItemTable("../../data/yaml/beginner_items.yaml", deps.Items))

	sess := newSession(t, 7)
	handler.HandleVersion(sess, request(), deps)
	if sess.State() != packet.StateVersionOK || !contains(drain(sess), packet.S_OPCODE_VERSION_CHECK, nil) {
		t.Fatalf("版本握手後狀態=%v", sess.State())
	}

	if _, err := deps.AccountRepo.Create(t.Context(), "acc", "pw-123456", "", ""); err != nil {
		t.Fatal(err)
	}
	first := login(t, deps, 8, "acc", "pw-123456")
	drain(first)
	createHero(t, deps, first, "勇者")
	drain(first)

	// 仍在線上的帳號不可重複登入
	if contains(drain(login(t, deps, 10, "acc", "pw-123456")), packet.S_OPCODE_CHARACTER_INFO, nil) {
		t.Error("重複登入不應取得角色列表")
	}
	if err := deps.AccountRepo.SetOnline(t.Context(), "acc", false); err != nil {
		t.Fatal(err)
	}
	again := login(t, deps, 9, "ACC", "pw-123456")
	if !contains(drain(again), packet.S_OPCODE_CHARACTER_INFO, []byte{}) {
		t.Error("角色列表應包含角色資料")
	}
}

func TestPortalAndExcludeList(t *testing.T) {
	deps := newServerDeps(t)
	deps.Portals = must[*data.PortalTable](t)(data.LoadPortalTable("../../data/yaml/portal_list.yaml"))
	deps.Config.Gameplay.MaxExcludeList = 2
	p, sess := newPlayer(t, deps, 1, "甲")

	// 找一個一般傳送門
	var src [2]int32
	var portal *data.PortalEntry
	for x := int32(32600); x < 33000 && portal == nil; x++ {
		for y := int32(32700); y < 33000 && portal == nil; y++ {
			if e := deps.Portals.Get(x, y, 4); e != nil {
				// 旅館門（目的地是 16384 起的旅館地圖）要有鑰匙，另有測試
				if dock, _ := handler.CheckShipDock(x, y, 4, p); !dock && e.DstMapID < 16384 {
					portal, src = e, [2]int32{x, y}
				}
			}
		}
	}
	if portal == nil {
		t.Fatal("地圖 4 找不到傳送門")
	}
	enter := func() {
		handler.HandleEnterPortal(sess, request(uint16(src[0]), uint16(src[1])), deps)
		drain(sess)
	}
	at := func(x, y int32) { deps.World.UpdatePosition(p.SessionID, x, y, 4, 0) }

	at(src[0]+10, src[1])
	enter()
	if p.X != src[0]+10 {
		t.Error("離傳送門太遠不應傳送")
	}
	at(src[0], src[1])
	p.Dead = true
	enter()
	p.Dead = false
	if p.X != src[0] || p.Y != src[1] {
		t.Error("死亡時不應傳送")
	}
	enter()
	if p.X != portal.DstX || p.Y != portal.DstY || p.MapID != portal.DstMapID {
		t.Errorf("傳送到 (%d,%d,%d)", p.X, p.Y, p.MapID)
	}

	exclude := func(name string) {
		handler.HandleExclude(sess, request(name), deps)
		drain(sess)
	}
	exclude("")
	exclude("Bob")
	exclude("carol")
	exclude("dave") // 超過上限
	if strings.Join(p.ExcludeList, ",") != "Bob,carol" {
		t.Errorf("黑名單=%v", p.ExcludeList)
	}
	exclude("BOB") // 再次指定即移除
	if strings.Join(p.ExcludeList, ",") != "carol" {
		t.Errorf("移除後=%v", p.ExcludeList)
	}
}

func TestGMDiagnosticCommands(t *testing.T) {
	deps, p, sess := newGMFlow(t)
	tables, err := flowTables()
	if err != nil {
		t.Fatal(err)
	}
	deps.Npcs, deps.SprTable = tables.Npcs, tables.SprTable
	other, _ := newPlayer(t, deps, 2, "乙")
	p.HP, p.MaxHP, other.MaxHP, other.MaxMP = 100, 100, 80, 40
	run := func(cmds ...string) {
		t.Helper()
		for _, cmd := range cmds {
			if !handler.HandleGMCommand(sess, p, cmd, deps) {
				t.Fatalf("%q 應視為指令", cmd)
			}
			drain(sess)
		}
	}

	run(".rez", ".rez 沒有人", ".rez 乙")
	other.Dead, other.HP = true, 0
	run(".rez 乙")
	if other.Dead || other.HP != 80 || other.MP != 40 {
		t.Errorf("復活後 HP=%d MP=%d", other.HP, other.MP)
	}
	p.Dead, p.HP = true, 0
	run(".rez")
	if p.Dead || p.HP != 100 {
		t.Error("自己應復活")
	}

	for h := range int16(8) {
		p.Heading = h
		run(".wall " + string(rune('1'+h%6)))
	}
	run(".wall x", ".clearwall")
	if n := len(deps.World.GetNearbyDoors(p.X, p.Y, p.MapID)); n != 0 {
		t.Errorf("清除後仍有 %d 面牆", n)
	}

	run(".stresstest", ".stresstest x", ".stresstest 999999999", ".stresstest 45005 25 6")
	if n := len(deps.World.NpcList()); n == 0 || n > 25 {
		t.Errorf("壓力測試生成 %d 隻", n)
	}
	keeper := &world.NpcInfo{ID: world.NextNpcID(), NpcID: 50111, Impl: "L1Merchant", MapID: p.MapID, X: p.X + 1, Y: p.Y, HP: 1, MaxHP: 1}
	deps.World.AddNpc(keeper)
	run(".cleartest")
	for _, npc := range deps.World.NpcList() {
		if npc.Dead != npc.StressTest {
			t.Errorf("%s：壓力測試的怪物 %v，清除後死亡 %v", npc.Name, npc.StressTest, npc.Dead)
		}
	}

	run(".slottest", ".slottest clearall", ".slottest clear", ".slottest clear x", ".slottest clear 5",
		".slottest scan", ".slottest scan x", ".slottest scan 35", ".slottest x", ".slottest 35",
		".slottest 35 x", ".slottest 35 5", ".slottest 999999999 5")
}

func TestCompanionMenus(t *testing.T) {
	deps := newServerDeps(t)
	p, sess := newPlayer(t, deps, 1, "甲")
	pet := &world.PetInfo{ID: world.NextNpcID(), OwnerCharID: p.CharID, NpcID: 45005, Name: "小白", Level: 5,
		HP: 40, MaxHP: 50, X: p.X + 1, Y: p.Y, MapID: p.MapID}
	sum := &world.SummonInfo{ID: world.NextNpcID(), OwnerCharID: p.CharID, NpcID: 45005, Level: 5,
		HP: 40, MaxHP: 50, X: p.X + 1, Y: p.Y, MapID: p.MapID}
	deps.World.AddPet(pet)
	deps.World.AddSummon(sum)

	for name, id := range map[string]int32{"寵物": pet.ID, "召喚獸": sum.ID} {
		handler.HandleNpcTalk(sess, request(id), deps)
		if !contains(drain(sess), packet.S_OPCODE_HYPERTEXT, le32(id)) {
			t.Errorf("%s 應開啟控制選單", name)
		}
	}
}

type fishingSpy struct {
	handler.FishingManager
	x, y int32
}

func (s *fishingSpy) StartFishing(_ *world.PlayerInfo, x, y int32) { s.x, s.y = x, y }

// 使用釣竿時，釣線要拋到玩家點的位置。
func TestFishingPoleCastsWhereClicked(t *testing.T) {
	deps := newServerDeps(t)
	p, sess := newPlayer(t, deps, 1, "甲")
	pole := give(t, deps, p, 41293, 1)
	handler.HandleUseItem(sess, request(pole.ObjectID, uint16(32700), uint16(32800)), deps) // 沒有釣魚系統時不動作
	spy := &fishingSpy{}
	deps.Fishing = spy
	if handler.HandleUseItem(sess, request(pole.ObjectID, uint16(32700), uint16(32800)), deps); spy.x != 32700 || spy.y != 32800 {
		t.Errorf("釣線拋到 (%d,%d)", spy.x, spy.y)
	}
}
