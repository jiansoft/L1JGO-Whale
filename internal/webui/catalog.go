package webui

// 圖鑑資料：怪物、掉落、出沒地點、商店販售與道具說明文字。
// 全部取自遊戲目錄的資料檔，載入一次後唯讀，不需要資料庫。

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/l1jgo/server/internal/data"
)

// itemDescFile 是道具說明文字檔（客戶端 Text 的 ItemDesc-c.tbl），屬於遊戲客戶端內容，
// 不放進版本控制；沒有這個檔案時道具頁只是不顯示說明文字。
const itemDescFile = "data/text/ItemDesc-c.tbl"

type monster struct {
	data.NpcTemplate
	Boss      bool
	DropCount int
}

// dropSource 是「某個怪物會掉某個道具」；道具頁用它反查。
type dropSource struct {
	MobID        int32
	Min, Max     int
	Chance       int // 百萬分率，1_000_000 = 100%
	EnchantLevel int
}

// spawnSpot 是怪物的一個出沒點（同地圖同範圍的重複列已合併）。
type spawnSpot struct {
	MapID          int32
	Count          int
	Area           string // 座標範圍或定點
	RespawnSec     int    // 最長
	RespawnMin     int    // 最短，0=固定
	Cycle          string // Boss 週期名稱；一般怪物為空
	X1, Y1, X2, Y2 int32
}

// shopOffer 是「某個 NPC 賣某個道具」。
type shopOffer struct {
	NpcID int32
	Price int32
	Pack  int32
}

type catalog struct {
	monsters   []*monster // 依等級、編號排序
	byID       map[int32]*monster
	dropsByMob map[int32][]data.DropItem
	droppedBy  map[int32][]dropSource
	spawns     map[int32][]spawnSpot
	soldBy     map[int32][]shopOffer
	itemDesc   map[int32]string
}

func (c *catalog) monster(id int32) *monster {
	if c == nil {
		return nil
	}
	return c.byID[id]
}

func (c *catalog) description(descID int32) string {
	if c == nil || descID <= 0 {
		return ""
	}
	return c.itemDesc[descID]
}

type dropFile struct {
	Drops []struct {
		MobID int32           `yaml:"mob_id"`
		Items []data.DropItem `yaml:"items"`
	} `yaml:"drops"`
}

type shopFile struct {
	Shops []struct {
		NpcID int32           `yaml:"npc_id"`
		Items []data.ShopItem `yaml:"items"`
	} `yaml:"shops"`
}

func loadCatalog(dir string) (*catalog, error) {
	c := &catalog{
		byID: map[int32]*monster{}, dropsByMob: map[int32][]data.DropItem{},
		droppedBy: map[int32][]dropSource{}, spawns: map[int32][]spawnSpot{}, soldBy: map[int32][]shopOffer{},
	}

	var npcs struct {
		Npcs []data.NpcTemplate `yaml:"npcs"`
	}
	if err := readYAML(dir, "npc_list.yaml", &npcs); err != nil {
		return nil, err
	}
	for _, n := range npcs.Npcs {
		if n.Impl == "L1Monster" && n.Name != "" {
			m := &monster{NpcTemplate: n}
			c.monsters = append(c.monsters, m)
			c.byID[n.NpcID] = m
		}
	}

	var drops dropFile
	if err := readYAML(dir, "drop_list.yaml", &drops); err != nil {
		return nil, err
	}
	for _, d := range drops.Drops {
		c.dropsByMob[d.MobID] = append(c.dropsByMob[d.MobID], d.Items...)
		if m := c.byID[d.MobID]; m != nil {
			m.DropCount += len(d.Items)
		}
		for _, it := range d.Items {
			c.droppedBy[it.ItemID] = append(c.droppedBy[it.ItemID], dropSource{
				MobID: d.MobID, Min: it.Min, Max: it.Max, Chance: it.Chance, EnchantLevel: it.EnchantLevel,
			})
		}
	}

	for _, file := range []string{"spawn_list.yaml", "spawn_supplement.yaml"} {
		var f struct {
			Spawns []data.SpawnEntry `yaml:"spawns"`
		}
		if err := readYAML(dir, file, &f); err != nil {
			return nil, err
		}
		for _, s := range f.Spawns {
			c.addSpawn(s.NpcID, spawnSpot{
				MapID: int32(s.MapID), Count: s.Count, RespawnSec: s.RespawnDelay, RespawnMin: s.RespawnMin,
				X1: s.LocX1, Y1: s.LocY1, X2: s.LocX2, Y2: s.LocY2,
			}, s.X, s.Y)
		}
	}
	var boss struct {
		Spawns []data.BossSpawn `yaml:"spawns"`
	}
	if err := readYAML(dir, "boss_spawn.yaml", &boss); err != nil {
		return nil, err
	}
	for _, s := range boss.Spawns {
		c.addSpawn(s.NpcID, spawnSpot{
			MapID: int32(s.MapID), Count: s.Count, Cycle: s.Cycle,
			X1: s.LocX1, Y1: s.LocY1, X2: s.LocX2, Y2: s.LocY2,
		}, s.X, s.Y)
		if m := c.byID[s.NpcID]; m != nil {
			m.Boss = true
		}
	}

	var shops shopFile
	if err := readYAML(dir, "shop_list.yaml", &shops); err != nil {
		return nil, err
	}
	for _, s := range shops.Shops {
		for _, it := range s.Items {
			if it.SellingPrice >= 0 {
				c.soldBy[it.ItemID] = append(c.soldBy[it.ItemID], shopOffer{NpcID: s.NpcID, Price: it.SellingPrice, Pack: max(it.PackCount, 1)})
			}
		}
	}

	slices.SortFunc(c.monsters, func(a, b *monster) int {
		if a.Level != b.Level {
			return int(a.Level) - int(b.Level)
		}
		return int(a.NpcID) - int(b.NpcID)
	})
	for _, list := range c.droppedBy {
		slices.SortFunc(list, func(a, b dropSource) int { return b.Chance - a.Chance })
	}

	desc, err := loadItemDesc(filepath.Join(dir, itemDescFile))
	if err != nil {
		return nil, err
	}
	c.itemDesc = desc
	return c, nil
}

// addSpawn 補上出沒範圍的描述，並把同地圖、同範圍的重複列合併。
func (c *catalog) addSpawn(npcID int32, s spawnSpot, x, y int32) {
	if npcID == 0 {
		return
	}
	if s.X1 != 0 || s.X2 != 0 {
		s.Area = strconv.Itoa(int(s.X1)) + "," + strconv.Itoa(int(s.Y1)) + " ～ " + strconv.Itoa(int(s.X2)) + "," + strconv.Itoa(int(s.Y2))
	} else {
		s.Area = "定點 " + strconv.Itoa(int(x)) + "," + strconv.Itoa(int(y))
	}
	list := c.spawns[npcID]
	for i := range list {
		if list[i].MapID == s.MapID && list[i].Area == s.Area && list[i].Cycle == s.Cycle && list[i].RespawnSec == s.RespawnSec && list[i].RespawnMin == s.RespawnMin {
			list[i].Count += s.Count
			return
		}
	}
	c.spawns[npcID] = append(list, s)
}

var descLine = regexp.MustCompile(`^(\d+) (.+)$`)

// loadItemDesc 讀「編號 說明」每行一筆的文字檔；檔案不存在時回傳空表。
func loadItemDesc(path string) (map[int32]string, error) {
	raw, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return map[int32]string{}, nil
	}
	if err != nil {
		return nil, err
	}
	return parseItemDesc(raw), nil
}

func parseItemDesc(raw []byte) map[int32]string {
	out := map[int32]string{}
	for _, line := range strings.Split(string(bytes.TrimPrefix(raw, []byte("\xef\xbb\xbf"))), "\n") {
		m := descLine.FindStringSubmatch(strings.TrimSpace(line))
		if m == nil {
			continue
		}
		if id, err := strconv.ParseInt(m[1], 10, 32); err == nil {
			out[int32(id)] = strings.TrimSpace(m[2])
		}
	}
	return out
}

// gfxIDs 回傳所有怪物用到的圖形編號（去重、由小到大）。
func (c *catalog) gfxIDs() []int32 {
	if c == nil {
		return nil
	}
	seen := map[int32]bool{}
	var out []int32
	for _, m := range c.monsters {
		if m.GfxID > 0 && !seen[m.GfxID] {
			seen[m.GfxID] = true
			out = append(out, m.GfxID)
		}
	}
	slices.Sort(out)
	return out
}
