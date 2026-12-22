package system

// 依 cmd/l1jgo/main.go 的方式接上全部資料表與系統，供掃描與流程測試使用。

import (
	"sync"
	"testing"
	"time"

	"github.com/l1jgo/server/internal/config"
	"github.com/l1jgo/server/internal/core/event"
	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/data/datatest"
	"github.com/l1jgo/server/internal/handler"
	l1net "github.com/l1jgo/server/internal/net"
	"github.com/l1jgo/server/internal/scripting"
	"github.com/l1jgo/server/internal/world"
	"go.uber.org/zap"
)

const yamlDir = "../../data/yaml/"

// gameData 是唯讀資料表；全部測試共用一份。
var gameData = sync.OnceValues(func() (*handler.Deps, error) {
	d := &handler.Deps{}
	var err error
	load := func(fn func() error) {
		if err == nil {
			err = fn()
		}
	}
	load(func() (e error) { d.Items, e = flowItems(); return })
	load(func() (e error) { d.Npcs, e = datatest.Npcs(); return })
	load(func() (e error) { d.Skills, e = datatest.Skills(); return })
	load(func() (e error) { d.MobSkills, e = data.LoadMobSkillTable(yamlDir + "mob_skill_list.yaml"); return })
	load(func() (e error) { d.Polys, e = datatest.Polymorphs(); return })
	load(func() (e error) { d.SprTable, e = datatest.Sprs(); return })
	load(func() (e error) { d.MapData, e = data.LoadMapData(yamlDir+"map_list.yaml", "../../map"); return })
	load(func() (e error) { d.MobGroups, e = data.LoadMobGroupTable(yamlDir + "mobgroup_list.yaml"); return })
	load(func() (e error) { d.NpcActions, e = data.LoadNpcActionTable(yamlDir + "npc_action_list.yaml"); return })
	load(func() (e error) { d.Shops, e = data.LoadShopTable(yamlDir + "shop_list.yaml"); return })
	load(func() (e error) { d.Drops, e = data.LoadDropTable(yamlDir + "drop_list.yaml"); return })
	load(func() (e error) { d.Teleports, e = data.LoadTeleportTable(yamlDir + "teleport_list.yaml"); return })
	load(func() (e error) {
		d.TeleportHtml, e = data.LoadTeleportHtmlTable(yamlDir + "teleport_html.yaml")
		return
	})
	load(func() (e error) { d.Portals, e = data.LoadPortalTable(yamlDir + "portal_list.yaml"); return })
	load(func() (e error) {
		d.RandomPortals, e = data.LoadRandomPortalTable(yamlDir + "portal_random_list.yaml")
		return
	})
	load(func() (e error) { d.ArmorSets, e = data.LoadArmorSetTable(yamlDir + "armor_set_list.yaml"); return })
	load(func() (e error) { d.ItemPowers, e = data.LoadItemPowerTable(yamlDir + "item_power.yaml"); return })
	load(func() (e error) {
		d.ItemMaking, e = data.LoadItemMakingTable(yamlDir + "item_making_list.yaml")
		return
	})
	load(func() (e error) {
		d.FireCrystals, e = data.LoadFireCrystalTable(yamlDir + "fire_crystal_list.yaml")
		return
	})
	load(func() (e error) {
		d.FireSmithRecipes, e = data.LoadFireSmithRecipeTable(yamlDir + "firesmith_recipe_list.yaml")
		return
	})
	load(func() (e error) { d.Resolvents, e = data.LoadResolventTable(yamlDir + "resolvent_list.yaml"); return })
	load(func() (e error) {
		d.SpellbookReqs, e = data.LoadSpellbookReqTable(yamlDir + "spellbook_level_req.yaml")
		return
	})
	load(func() (e error) { d.BuffIcons, e = data.LoadBuffIconTable(yamlDir + "buff_icon_map.yaml"); return })
	load(func() (e error) { d.NpcServices, e = data.LoadNpcServiceTable(yamlDir + "npc_services.yaml"); return })
	load(func() (e error) { d.PetTypes, e = data.LoadPetTypeTable(yamlDir + "pet_types.yaml"); return })
	load(func() (e error) { d.PetItems, e = data.LoadPetItemTable(yamlDir + "pet_items.yaml"); return })
	load(func() (e error) { d.Dolls, e = data.LoadDollTable(yamlDir + "dolls.yaml"); return })
	load(func() (e error) { d.Hierarchs, e = data.LoadHierarchTable(yamlDir + "hierarchs.yaml"); return })
	load(func() (e error) {
		d.TeleportPages, e = data.LoadTeleportPageTable(yamlDir + "npc_teleport_page.yaml")
		return
	})
	load(func() (e error) { d.WeaponSkills, e = data.LoadWeaponSkillTable(yamlDir + "weapon_skill.yaml"); return })
	load(func() (e error) {
		d.Doors, e = data.LoadDoorTable(yamlDir+"door_gfx.yaml", yamlDir+"door_spawn.yaml")
		return
	})
	load(func() (e error) { d.ItemBoxes, e = data.LoadItemBoxTable(yamlDir + "item_box.yaml"); return })
	load(func() (e error) {
		d.NpcScripts, e = data.LoadNpcScriptTable(yamlDir+"npc_scripts.yaml", yamlDir+"npc_quest_scripts.yaml", yamlDir+"item_scripts.yaml")
		return
	})
	load(func() (e error) {
		d.TreasureBoxes, e = data.LoadTreasureBoxTable(yamlDir + "treasure_box.yaml")
		return
	})
	load(func() (e error) { d.ItemUpgrades, e = data.LoadItemUpgradeTable(yamlDir + "item_upgrade.yaml"); return })
	load(func() (e error) { d.ItemVIPs, e = data.LoadItemVIPTable(yamlDir + "item_vip.yaml"); return })
	load(func() (e error) { d.NpcChats, e = data.LoadNpcChatTable(yamlDir + "npc_chat.yaml"); return })
	load(func() (e error) { d.Houses, e = data.LoadHouseTable(yamlDir + "house_list.yaml"); return })
	load(func() (e error) { d.Towns, e = data.LoadTownTable(yamlDir + "town_list.yaml"); return })
	load(func() (e error) { d.QuestData, e = data.LoadQuestTable(yamlDir + "quests.yaml"); return })
	load(func() (e error) { d.Castles, e = data.LoadCastleTable(yamlDir + "castles.yaml"); return })
	load(func() (e error) { d.WarGifts, e = data.LoadWarGiftTable(yamlDir + "castle_war_gifts.yaml"); return })
	load(func() (e error) { d.ShopCn, e = data.LoadShopCn("../../data"); return })
	load(func() (e error) { d.PowerItems, e = data.LoadPowerItems("../../data"); return })
	return d, err
})

// fullWorld 是一套接好全部系統的遊戲世界。
type fullWorld struct {
	deps     *handler.Deps
	skill    *SkillSystem
	combat   *CombatSystem
	npcAI    *NpcAISystem
	compAI   *CompanionAISystem
	sessions []*l1net.Session
}

func newFullWorld(t *testing.T) *fullWorld {
	t.Helper()
	tables, err := gameData()
	if err != nil {
		t.Fatal(err)
	}
	d := *tables
	// 地圖的動態阻擋標記是共用且可變的，清掉前面測試在出生區域留下的格子
	for x := sweepX - 150; x <= sweepX+150; x++ {
		for y := sweepY - 150; y <= sweepY+450; y++ {
			d.MapData.SetImpassable(sweepMap, x, y, false)
		}
	}
	d.World = world.NewState()
	d.Log = zap.NewNop()
	if d.Config, err = config.Load("../../config/server.toml"); err != nil {
		t.Fatal(err)
	}
	engine := scripting.NewEngine(zap.NewNop())
	d.Scripting = engine
	trapData, err := data.LoadTrapData("../../data/yaml")
	if err != nil {
		t.Fatal(err)
	}
	d.TrapMgr = world.NewTrapManager(trapData, d.MapData)
	d.ClanMatching = handler.NewClanMatchingManager(nil, zap.NewNop())
	d.Alliances = handler.NewAllianceManager()
	d.Bus = event.NewBus()

	deps := &d
	deps.Trade = NewTradeSystem(deps)
	deps.Party = NewPartySystem(deps)
	deps.Clan = NewClanSystem(deps)
	deps.Equip = NewEquipSystem(deps)
	deps.ItemUse = NewItemUseSystem(deps)
	deps.Mail = NewMailSystem(deps)
	deps.Shop = NewShopSystem(deps)
	deps.Craft = NewCraftSystem(deps)
	deps.NpcScript = NewNpcScriptSystem(deps)
	deps.ItemGround = NewItemGroundSystem(deps)
	deps.ItemCreate = NewItemCreateSystem(deps)
	deps.PetLife = NewPetSystem(deps)
	deps.DollMgr = NewDollSystem(deps)
	deps.HierarchMgr = NewHierarchSystem(deps)
	deps.PetMatch = NewPetMatchSystem(deps)
	deps.Quest = NewQuestSystem(deps)
	deps.Trap = NewTrapSystem(deps)
	deps.Warehouse = NewWarehouseSystem(deps)
	deps.PvP = NewPvPSystem(deps)
	deps.ShopCnMgr = NewShopCnSystem(deps)
	deps.PowerItemMgr = NewPowerItemSystem(deps)
	deps.SpellShopMgr = NewSpellShopSystem(deps)
	deps.GMCmd = NewGMCommandSystem(deps)
	deps.PrivShop = NewPrivateShopSystem(deps)
	deps.Castle = NewCastleSystem(deps)
	deps.War = NewWarSystem(deps)
	w := &fullWorld{deps: deps}
	w.combat = NewCombatSystem(deps)
	deps.Combat = w.combat
	w.skill = NewSkillSystem(deps)
	deps.Skill = w.skill
	deps.Death = NewDeathSystem(deps)
	deps.Polymorph = NewPolymorphSystem(deps)
	deps.NpcSvc = NewNpcServiceSystem(deps)
	deps.CharReset = NewCharResetSystem(deps)
	deps.StatAlloc = NewStatAllocSystem(deps)
	deps.Marriage = NewMarriageSystem(deps)
	deps.Inn = NewInnSystem(deps)
	deps.Summon = NewSummonSystem(deps)
	deps.MapTimer = NewMapTimerSystem(deps.World, deps)
	deps.HauntedHouse = NewHauntedHouseSystem(deps.World, deps)
	deps.DragonDoor = NewDragonDoorSystem(deps.World, deps)
	deps.Ranking = NewRankingSystem(deps.World, deps)
	deps.Fishing = NewFishingSystem(deps)
	w.npcAI = NewNpcAISystem(deps.World, deps)
	w.compAI = NewCompanionAISystem(deps.World, deps)
	return w
}

// 掃描用的固定地點：地圖 4 的一塊空地。
const (
	sweepX   int32 = 33442
	sweepY   int32 = 32797
	sweepMap int16 = 4
)

func (w *fullWorld) player(t *testing.T, id int32, name string) *world.PlayerInfo {
	t.Helper()
	sess := newSkillTestSession(t, uint64(id))
	sess.AccountName = name
	w.sessions = append(w.sessions, sess)
	p := &world.PlayerInfo{
		SessionID: uint64(id), Session: sess, CharID: id, Name: name,
		X: sweepX + id%10, Y: sweepY, MapID: sweepMap,
	}
	resetPlayer(p, 1)
	w.deps.World.AddPlayer(p)
	return p
}

// resetPlayer 把角色恢復成乾淨狀態（不改位置與身分）。
func resetPlayer(p *world.PlayerInfo, classType int16) {
	*p = world.PlayerInfo{
		SessionID: p.SessionID, Session: p.Session, CharID: p.CharID, Name: p.Name,
		X: p.X, Y: p.Y, MapID: p.MapID,
		Known: world.NewKnownEntities(), Inv: world.NewInventory(),
		ClassType: classType, Level: 60,
		HP: 500, MaxHP: 1000, MP: 500, MaxMP: 1000,
		Str: 18, Dex: 18, Con: 18, Wis: 18, Intel: 18, Cha: 18,
	}
}

func (w *fullWorld) npc(t *testing.T, npcID, x, y int32) *world.NpcInfo {
	t.Helper()
	tmpl := w.deps.Npcs.Get(npcID)
	if tmpl == nil {
		t.Fatalf("NPC 表沒有 %d", npcID)
	}
	n := newNpcFromTemplate(tmpl, x, y, sweepMap, 0, w.deps.SprTable)
	w.deps.World.AddNpc(n)
	return n
}

// drain 丟掉累積的封包，避免輸出佇列塞滿。
func (w *fullWorld) drain() {
	for _, s := range w.sessions {
		drainSkillTestPackets(s)
	}
}

// tick 推進技能、戰鬥與 AI 系統 n 次。
func (w *fullWorld) tick(n int) {
	const dt = 200 * time.Millisecond
	for range n {
		w.skill.Update(dt)
		w.combat.Update(dt)
		w.npcAI.Update(dt)
		w.compAI.Update(dt)
		w.drain()
	}
}
