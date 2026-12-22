package handler_test

import (
	"context"
	"testing"

	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/dialog"
	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/persist"
	"github.com/l1jgo/server/internal/system"
	"go.uber.org/zap"
)

// newServerDeps 在 newItemDeps 之上接上其餘的資料表、資料庫與系統，接近正式伺服器。
func newServerDeps(t *testing.T) *handler.Deps {
	t.Helper()
	const dir = "../../data/yaml/"
	db := newFlowDB(t)
	deps := newItemDeps(t)
	seedCharRows(t, db)

	deps.AccountRepo = persist.NewAccountRepo(db)
	deps.CharRepo = persist.NewCharacterRepo(db)
	deps.ItemRepo = persist.NewItemRepo(db)
	deps.ClanRepo = persist.NewClanRepo(db)
	deps.WarehouseRepo = persist.NewWarehouseRepo(db)
	deps.BuffRepo = persist.NewBuffRepo(db)
	deps.BoardRepo = persist.NewBoardRepo(db)
	deps.MailRepo = persist.NewMailRepo(db)
	deps.CastleRepo = persist.NewCastleRepo(db)
	deps.HouseRepo = persist.NewHouseRepo(db)

	deps.NpcActions = must[*data.NpcActionTable](t)(data.LoadNpcActionTable(dir + "npc_action_list.yaml"))
	deps.Shops = must[*data.ShopTable](t)(data.LoadShopTable(dir + "shop_list.yaml"))
	deps.Drops = must[*data.DropTable](t)(data.LoadDropTable(dir + "drop_list.yaml"))
	deps.Teleports = must[*data.TeleportTable](t)(data.LoadTeleportTable(dir + "teleport_list.yaml"))
	deps.TeleportHtml = must[*data.TeleportHtmlTable](t)(data.LoadTeleportHtmlTable(dir + "teleport_html.yaml"))
	deps.TeleportPages = must[*data.TeleportPageTable](t)(data.LoadTeleportPageTable(dir + "npc_teleport_page.yaml"))
	deps.ItemMaking = must[*data.ItemMakingTable](t)(data.LoadItemMakingTable(dir + "item_making_list.yaml"))
	deps.NpcScripts = must[*data.NpcScriptTable](t)(data.LoadNpcScriptTable(dir+"npc_scripts.yaml", dir+"npc_quest_scripts.yaml", dir+"item_scripts.yaml"))
	deps.FireCrystals = must[*data.FireCrystalTable](t)(data.LoadFireCrystalTable(dir + "fire_crystal_list.yaml"))
	deps.FireSmithRecipes = must[*data.FireSmithRecipeTable](t)(data.LoadFireSmithRecipeTable(dir + "firesmith_recipe_list.yaml"))
	deps.NpcServices = must[*data.NpcServiceTable](t)(data.LoadNpcServiceTable(dir + "npc_services.yaml"))
	deps.PetTypes = must[*data.PetTypeTable](t)(data.LoadPetTypeTable(dir + "pet_types.yaml"))
	deps.PetItems = must[*data.PetItemTable](t)(data.LoadPetItemTable(dir + "pet_items.yaml"))
	deps.Hierarchs = must[*data.HierarchTable](t)(data.LoadHierarchTable(dir + "hierarchs.yaml"))
	deps.Houses = must[*data.HouseTable](t)(data.LoadHouseTable(dir + "house_list.yaml"))
	deps.QuestData = must[*data.QuestTable](t)(data.LoadQuestTable(dir + "quests.yaml"))
	deps.Castles = must[*data.CastleTable](t)(data.LoadCastleTable(dir + "castles.yaml"))
	deps.ClanMatching = handler.NewClanMatchingManager(persist.NewClanMatchingRepo(db), zap.NewNop())
	deps.Alliances = handler.NewAllianceManager()
	deps.Dialogs = dialog.NewManager()
	deps.Dialogs.SetAll(must[map[int32]*dialog.Registry](t)(dialog.LoadAll("../../data/dialogs")))

	deps.Trade = system.NewTradeSystem(deps)
	deps.Party = system.NewPartySystem(deps)
	deps.Clan = system.NewClanSystem(deps)
	deps.Mail = system.NewMailSystem(deps)
	deps.Shop = system.NewShopSystem(deps)
	deps.Craft = system.NewCraftSystem(deps)
	deps.NpcScript = system.NewNpcScriptSystem(deps)
	deps.PetLife = system.NewPetSystem(deps)
	deps.HierarchMgr = system.NewHierarchSystem(deps)
	deps.PetMatch = system.NewPetMatchSystem(deps)
	deps.Quest = system.NewQuestSystem(deps)
	deps.Warehouse = system.NewWarehouseSystem(deps)
	deps.PvP = system.NewPvPSystem(deps)
	deps.ShopCnMgr = system.NewShopCnSystem(deps)
	deps.PowerItemMgr = system.NewPowerItemSystem(deps)
	deps.SpellShopMgr = system.NewSpellShopSystem(deps)
	deps.GMCmd = system.NewGMCommandSystem(deps)
	deps.PrivShop = system.NewPrivateShopSystem(deps)
	deps.Castle = system.NewCastleSystem(deps)
	deps.War = system.NewWarSystem(deps)
	deps.Combat = system.NewCombatSystem(deps)
	deps.Death = system.NewDeathSystem(deps)
	deps.NpcSvc = system.NewNpcServiceSystem(deps)
	deps.CharReset = system.NewCharResetSystem(deps)
	deps.StatAlloc = system.NewStatAllocSystem(deps)
	deps.Marriage = system.NewMarriageSystem(deps)
	deps.Inn = system.NewInnSystem(deps)
	deps.Summon = system.NewSummonSystem(deps)
	deps.InnRooms = map[int32]map[int32]*persist.InnRoom{}
	deps.Ranking = system.NewRankingSystem(deps.World, deps)

	auctionRepo := persist.NewAuctionRepo(db)
	deps.Auction = system.NewAuctionSystem(deps.World, deps, auctionRepo)
	deps.PetRepo = persist.NewPetRepo(db)
	deps.WorldLeaver = system.NewInputSystem(nil, nil, nil, 0, deps.AccountRepo, deps.CharRepo, deps.ItemRepo, deps.BuffRepo, deps.World, deps.MapData, deps.PetRepo, deps.Log)
	return deps
}

// seedCharRows 建立 ID 1～9 的角色資料列（測試玩家用的 CharID），讓需要整份背包
// 寫入的流程（倉庫、城堡寶庫，character_items 有外鍵）可以提交；角色序號跳到 1000 之後，
// 測試自己建立的角色不會撞號。
func seedCharRows(t *testing.T, db *persist.DB) {
	t.Helper()
	ctx := context.Background()
	for _, sql := range []string{
		`INSERT INTO accounts (name, password_hash) VALUES ('flowseed', '') ON CONFLICT DO NOTHING`,
		`INSERT INTO characters (id, account_name, name, class_type, sex, class_id, str, dex, con, wis, cha, intel, hp, mp, max_hp, max_mp)
		 SELECT g, 'flowseed', 'flowseed' || g, 0, 0, 0, 10, 10, 10, 10, 10, 10, 10, 10, 10, 10 FROM generate_series(1, 9) g
		 ON CONFLICT (id) DO NOTHING`,
		`SELECT setval(pg_get_serial_sequence('characters', 'id'), GREATEST(1000, (SELECT max(id) FROM characters)))`,
	} {
		if _, err := db.Pool.Exec(ctx, sql); err != nil {
			t.Fatal(err)
		}
	}
}
