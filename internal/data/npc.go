package data

import (
	"cmp"
	"fmt"
	"os"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"
)

// 不死系種類，NpcTemplate.UndeadType 的值（Java: npc.undead）。
const (
	UndeadNone       = 0
	UndeadNormal     = 1
	UndeadDemon      = 2 // 惡魔系
	UndeadBoss       = 3
	UndeadNoWeakness = 4 // 銀製與祝福武器沒有加成
	UndeadSilverOnly = 5 // 不是不死系，但怕銀製武器
)

// NpcTemplate holds static data for an NPC type loaded from YAML.
type NpcTemplate struct {
	NpcID          int32  `yaml:"npc_id"`
	Name           string `yaml:"name"`
	NameID         string `yaml:"nameid"`
	Impl           string `yaml:"impl"` // L1Monster, L1Merchant, L1Guard, etc.
	GfxID          int32  `yaml:"gfx_id"`
	Level          int16  `yaml:"level"`
	HP             int32  `yaml:"hp"`
	MP             int32  `yaml:"mp"`
	AC             int16  `yaml:"ac"`
	STR            int16  `yaml:"str"`
	DEX            int16  `yaml:"dex"`
	CON            int16  `yaml:"con"`
	WIS            int16  `yaml:"wis"`
	INT            int16  `yaml:"intel"`
	MR             int16  `yaml:"mr"`
	Exp            int32  `yaml:"exp"`
	Lawful         int32  `yaml:"lawful"`
	Karma          int32  `yaml:"karma"` // 打倒時增減的友好度
	Size           string `yaml:"size"`
	Ranged         int16  `yaml:"ranged"`
	AtkSpeed       int16  `yaml:"atk_speed"`
	AtkMagicSpeed  int16  `yaml:"atk_magic_speed"`
	SubMagicSpeed  int16  `yaml:"sub_magic_speed"`
	PassiveSpeed   int16  `yaml:"passive_speed"`
	Undead         bool   `yaml:"undead"`
	UndeadType     int16  `yaml:"undead_type"` // 不死系種類，見 Undead*
	TurnUndeadable *bool  `yaml:"turn_undeadable"`
	EraseImmune    bool   `yaml:"erase_immune"` // 緩速、魔力奪取、地面障礙、風之枷鎖無效
	Agro           bool   `yaml:"agro"`
	Family         string `yaml:"family"`
	AgroFamily     int16  `yaml:"agro_family"`
	Tameable       bool   `yaml:"tameable"`
	Hard           bool   `yaml:"hard"`
	CantResurrect  bool   `yaml:"cant_resurrect"`

	// 行為
	AgroPoly     bool    `yaml:"agro_poly"`     // 主動攻擊變身中的玩家（只有 agro 的怪物不理會變身的玩家）
	AgroInvis    bool    `yaml:"agro_invis"`    // 看得到隱身的玩家
	AgroGfx      []int32 `yaml:"agro_gfx"`      // 主動攻擊特定職業（0=王族 1=騎士 2=妖精 3=法師 4=黑暗妖精）或特定外型編號
	TransformID  int32   `yaml:"transform_id"`  // 被打倒後變成這種怪物繼續戰鬥，不給經驗也不掉寶
	TransformGfx int32   `yaml:"transform_gfx"` // 變身時的特效
	PickupItem   bool    `yaml:"pickup_item"`   // 會撿走地上的道具，打倒牠才能拿回來
	DigestItem   int     `yaml:"digest_item"`   // 撿走的道具幾秒後消化掉（0=不會）
	Teleport     bool    `yaml:"teleport"`      // 會瞬移到目標身邊
	Doppel       bool    `yaml:"doppel"`        // 變形怪：變成目標玩家的樣子
	BraveSpeed   bool    `yaml:"brave_speed"`   // 二段加速

	PoisonAtk byte  `yaml:"poison_atk"` // 毒攻擊類型: 0=無, 1=傷害毒, 2=沉默毒, 4=麻痺毒
	FireRes   int16 `yaml:"fire_res"`   // 火抗
	WaterRes  int16 `yaml:"water_res"`  // 水抗
	WindRes   int16 `yaml:"wind_res"`   // 風抗
	EarthRes  int16 `yaml:"earth_res"`  // 地抗
	WeakAttr  int16 `yaml:"weak_attr"`  // 害怕屬性 bitmask：1=地, 2=火, 4=水, 8=風
	LightSize int16 `yaml:"light_size"` // 光源半徑（0=無光源）

	DamageReduction int32 `yaml:"damage_reduction"` // 每次受到的物理傷害固定減少的點數

	// 自動回復：每隔 interval 毫秒回復一次，沒滿血魔就會持續回復
	HPR         int32 `yaml:"hpr"`
	HPRInterval int   `yaml:"hpr_interval"`
	MPR         int32 `yaml:"mpr"`
	MPRInterval int   `yaml:"mpr_interval"`

	// 等級範圍：每次出生從 level～random_level 抽一個等級，其他數值按比例落在各自的範圍內（0=固定）
	RandomLevel  int16 `yaml:"random_level"`
	RandomHP     int32 `yaml:"random_hp"`
	RandomMP     int32 `yaml:"random_mp"`
	RandomAC     int16 `yaml:"random_ac"`
	RandomLawful int32 `yaml:"random_lawful"`
	RandomExp    bool  `yaml:"random_exp"` // 經驗值改為 等級² + 1

	// WeaponRequired 副本怪武器需求：玩家必須裝備指定 item_id 的右手武器才能造成傷害（0=不要求）。
	// 對應火龍窟副本「必須裝備真死亡騎士烈炎之劍」機制；範圍涵蓋玩家近戰、技能、武器 proc。
	WeaponRequired int32 `yaml:"weapon_required"`
}

func (n *NpcTemplate) EffectiveTurnUndeadable() bool {
	if n == nil {
		return false
	}
	if n.TurnUndeadable != nil {
		return *n.TurnUndeadable
	}
	return n.Undead
}

// SpawnEntry defines where and how many NPCs to spawn.
type SpawnEntry struct {
	NpcID         int32  `yaml:"npc_id"`
	MapID         int16  `yaml:"map_id"`
	X             int32  `yaml:"x"`
	Y             int32  `yaml:"y"`
	Count         int    `yaml:"count"`
	RandomX       int32  `yaml:"randomx"`
	RandomY       int32  `yaml:"randomy"`
	LocX1         int32  `yaml:"locx1"`
	LocY1         int32  `yaml:"locy1"`
	LocX2         int32  `yaml:"locx2"`
	LocY2         int32  `yaml:"locy2"`
	Heading       int16  `yaml:"heading"`
	RespawnDelay  int    `yaml:"respawn_delay"` // 重生秒數，0=屍體消失後馬上重生
	RespawnMin    int    `yaml:"respawn_min"`   // 最短重生秒數，實際在最短與 RespawnDelay 之間隨機；0=固定用 RespawnDelay
	MobGroupID    int32  `yaml:"mob_group_id"`  // 怪物群體 ID（0=無群體）
	RespawnScreen bool   `yaml:"respawn_screen"`
	MovementDist  int    `yaml:"movement_distance"`
	Rest          bool   `yaml:"rest"`
	AvoidPC       bool   `yaml:"avoid_pc"`    // 玩家看得到的地方不重生
	NearPlayer    bool   `yaml:"near_player"` // 在同地圖隨機一位玩家的附近重生
	Spread        string `yaml:"spread"`      // "point"=固定座標 "area"=散佈（預設 area）
}

type npcListFile struct {
	Npcs []NpcTemplate `yaml:"npcs"`
}

type spawnListFile struct {
	Spawns []SpawnEntry `yaml:"spawns"`
}

// NpcTable holds all NPC templates indexed by NpcID.
type NpcTable struct {
	templates map[int32]*NpcTemplate
}

// LoadNpcTable loads NPC templates from a YAML file.
func LoadNpcTable(path string) (*NpcTable, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read npc_list: %w", err)
	}
	var f npcListFile
	if err := yaml.Unmarshal(data, &f); err != nil {
		return nil, fmt.Errorf("parse npc_list: %w", err)
	}
	t := &NpcTable{templates: make(map[int32]*NpcTemplate, len(f.Npcs))}
	for i := range f.Npcs {
		npc := &f.Npcs[i]
		t.templates[npc.NpcID] = npc
	}
	return t, nil
}

// Get returns an NPC template by ID, or nil if not found.
func (t *NpcTable) Get(npcID int32) *NpcTemplate {
	return t.templates[npcID]
}

// Count returns the number of loaded templates.
func (t *NpcTable) Count() int {
	return len(t.templates)
}

// FindByName 依名稱找 NPC，忽略空白；有完全相符的就只回傳這些，否則回傳名稱包含 query 的。依編號排序。
func (t *NpcTable) FindByName(query string) []*NpcTemplate {
	query = strings.ReplaceAll(query, " ", "")
	if query == "" {
		return nil
	}
	var exact, partial []*NpcTemplate
	for _, npc := range t.templates {
		switch name := strings.ReplaceAll(npc.Name, " ", ""); {
		case name == query:
			exact = append(exact, npc)
		case strings.Contains(name, query):
			partial = append(partial, npc)
		}
	}
	found := exact
	if len(found) == 0 {
		found = partial
	}
	slices.SortFunc(found, func(a, b *NpcTemplate) int { return cmp.Compare(a.NpcID, b.NpcID) })
	return found
}

// LoadSpawnList loads spawn entries from a YAML file.
func LoadSpawnList(path string) ([]SpawnEntry, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read spawn_list: %w", err)
	}
	var f spawnListFile
	if err := yaml.Unmarshal(data, &f); err != nil {
		return nil, fmt.Errorf("parse spawn_list: %w", err)
	}
	return f.Spawns, nil
}

// LightSpawnEntry 路燈生成點位（夜晚生成光源 NPC）。
type LightSpawnEntry struct {
	NpcID int32 `yaml:"npc_id"`
	X     int32 `yaml:"x"`
	Y     int32 `yaml:"y"`
	MapID int16 `yaml:"map_id"`
}

// LoadLightSpawnList 從 YAML 載入路燈生成點位。
func LoadLightSpawnList(path string) ([]LightSpawnEntry, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read light_spawn_list: %w", err)
	}
	var entries []LightSpawnEntry
	if err := yaml.Unmarshal(raw, &entries); err != nil {
		return nil, fmt.Errorf("parse light_spawn_list: %w", err)
	}
	return entries, nil
}

// NpcAction holds dialog data for an NPC (which HTML to show on click).
type NpcAction struct {
	NpcID        int32  `yaml:"npc_id"`
	NormalAction string `yaml:"normal_action"`
	CaoticAction string `yaml:"caotic_action"`
	TeleportURL  string `yaml:"teleport_url,omitempty"`
	TeleportURLA string `yaml:"teleport_urla,omitempty"`
}

type npcActionListFile struct {
	Actions []NpcAction `yaml:"actions"`
}

// NpcActionTable holds NPC dialog data indexed by NpcID.
type NpcActionTable struct {
	actions map[int32]*NpcAction
}

// LoadNpcActionTable loads NPC dialog actions from a YAML file.
func LoadNpcActionTable(path string) (*NpcActionTable, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read npc_action_list: %w", err)
	}
	var f npcActionListFile
	if err := yaml.Unmarshal(raw, &f); err != nil {
		return nil, fmt.Errorf("parse npc_action_list: %w", err)
	}
	t := &NpcActionTable{actions: make(map[int32]*NpcAction, len(f.Actions))}
	for i := range f.Actions {
		a := &f.Actions[i]
		t.actions[a.NpcID] = a
	}
	return t, nil
}

// Get returns an NPC action by NPC ID, or nil if not found.
func (t *NpcActionTable) Get(npcID int32) *NpcAction {
	return t.actions[npcID]
}

// Count returns the number of loaded NPC actions.
func (t *NpcActionTable) Count() int {
	return len(t.actions)
}

// TeleportDest holds a single teleport destination for an NPC action.
type TeleportDest struct {
	Action  string `yaml:"action"`
	NpcID   int32  `yaml:"npc_id"`
	X       int32  `yaml:"x"`
	Y       int32  `yaml:"y"`
	MapID   int16  `yaml:"map_id"`
	Heading int16  `yaml:"heading"`
	Price   int32  `yaml:"price"`
}

type teleportListFile struct {
	Teleports []TeleportDest `yaml:"teleports"`
}

// teleportKey is the composite lookup key: (npc_id, action_name).
type teleportKey struct {
	npcID  int32
	action string
}

// TeleportTable holds teleport destinations indexed by (npcID, action).
type TeleportTable struct {
	dests map[teleportKey]*TeleportDest
}

// LoadTeleportTable loads teleport destinations from a YAML file.
func LoadTeleportTable(path string) (*TeleportTable, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read teleport_list: %w", err)
	}
	var f teleportListFile
	if err := yaml.Unmarshal(raw, &f); err != nil {
		return nil, fmt.Errorf("parse teleport_list: %w", err)
	}
	t := &TeleportTable{dests: make(map[teleportKey]*TeleportDest, len(f.Teleports))}
	for i := range f.Teleports {
		d := &f.Teleports[i]
		t.dests[teleportKey{npcID: d.NpcID, action: d.Action}] = d
	}
	return t, nil
}

// Get returns a teleport destination by NPC ID and action name, or nil if not found.
func (t *TeleportTable) Get(npcID int32, action string) *TeleportDest {
	return t.dests[teleportKey{npcID: npcID, action: action}]
}

// Count returns the number of loaded teleport destinations.
func (t *TeleportTable) Count() int {
	return len(t.dests)
}

// TeleportHtmlData holds data values for a teleport HTML dialog page.
type TeleportHtmlData struct {
	ActionName string   `yaml:"action_name"`
	HtmlID     string   `yaml:"html_id"`
	NpcID      int32    `yaml:"npc_id"`
	Data       []string `yaml:"data"`
}

type teleportHtmlFile struct {
	HtmlData []TeleportHtmlData `yaml:"html_data"`
}

// TeleportHtmlTable holds HTML data values indexed by (npcID, actionName).
type TeleportHtmlTable struct {
	entries map[teleportKey]*TeleportHtmlData
}

// LoadTeleportHtmlTable loads teleport HTML data values from a YAML file.
func LoadTeleportHtmlTable(path string) (*TeleportHtmlTable, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read teleport_html: %w", err)
	}
	var f teleportHtmlFile
	if err := yaml.Unmarshal(raw, &f); err != nil {
		return nil, fmt.Errorf("parse teleport_html: %w", err)
	}
	t := &TeleportHtmlTable{entries: make(map[teleportKey]*TeleportHtmlData, len(f.HtmlData))}
	for i := range f.HtmlData {
		h := &f.HtmlData[i]
		t.entries[teleportKey{npcID: h.NpcID, action: h.ActionName}] = h
	}
	return t, nil
}

// Get returns HTML data for a teleport dialog by NPC ID and action name.
func (t *TeleportHtmlTable) Get(npcID int32, actionName string) *TeleportHtmlData {
	return t.entries[teleportKey{npcID: npcID, action: actionName}]
}

// Count returns the number of loaded HTML data entries.
func (t *TeleportHtmlTable) Count() int {
	return len(t.entries)
}
