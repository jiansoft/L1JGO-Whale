package data

import (
	"bufio"
	"os"
	"strconv"
	"strings"
	"testing"
)

// maxClientGfx 是 13081901 客戶端動畫表的最大編號；送出更大的編號會讓客戶端存取無效記憶體而閃退。
const maxClientGfx = 12339

// maxPlainClientGfx 是沒有載入擴充變身檔時的上限。地上的道具所有人都看得到，外型要守住這個上限。
const maxPlainClientGfx = 12233

// clientIcons 讀取客戶端實際有圖檔的道具圖示編號，每行是單一編號或「起-迄」。
func clientIcons(t *testing.T) map[int32]bool {
	t.Helper()
	f, err := os.Open("testdata/client_icons.txt")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	icons := make(map[int32]bool)
	for sc := bufio.NewScanner(f); sc.Scan(); {
		first, last, ok := strings.Cut(strings.TrimSpace(sc.Text()), "-")
		if !ok {
			last = first
		}
		from, err1 := strconv.Atoi(first)
		to, err2 := strconv.Atoi(last)
		if err1 != nil || err2 != nil {
			t.Fatalf("圖示清單格式錯誤：%q", sc.Text())
		}
		for id := from; id <= to; id++ {
			icons[int32(id)] = true
		}
	}
	return icons
}

func TestItemGraphicsExistInClient(t *testing.T) {
	const dir = "../../data/yaml/"
	items, err := LoadItemTable(dir+"weapon_list.yaml", dir+"armor_list.yaml", dir+"etcitem_list.yaml")
	if err != nil {
		t.Fatal(err)
	}
	icons := clientIcons(t)
	for id, item := range items.items {
		if !icons[item.InvGfx] {
			t.Errorf("道具 %d（%s）的圖示 %d 在客戶端不存在", id, item.Name, item.InvGfx)
		}
		if item.GrdGfx > maxPlainClientGfx {
			t.Errorf("道具 %d（%s）的地面外型 %d 超出客戶端上限", id, item.Name, item.GrdGfx)
		}
	}
}

func TestGfxExistsInClient(t *testing.T) {
	for id, npc := range load(t, LoadNpcTable, "npc_list.yaml").templates {
		if npc.GfxID > maxClientGfx {
			t.Errorf("NPC %d 外型 %d 超出客戶端上限", id, npc.GfxID)
		}
	}
	for mob, skills := range load(t, LoadMobSkillTable, "mob_skill_list.yaml").skills {
		for _, s := range skills {
			if s.GfxID > maxClientGfx {
				t.Errorf("怪物 %d 的技能 %d 特效 %d 超出客戶端上限", mob, s.ActNo, s.GfxID)
			}
		}
	}
	for id, s := range load(t, LoadSkillTable, "skill_list.yaml").skills {
		if s.CastGfx > maxClientGfx {
			t.Errorf("技能 %d 特效 %d 超出客戶端上限", id, s.CastGfx)
		}
	}
}

// 掉落表的道具都要存在，否則打倒怪物時不會掉出來。
func TestDropItemsExist(t *testing.T) {
	const dir = "../../data/yaml/"
	items, err := LoadItemTable(dir+"weapon_list.yaml", dir+"armor_list.yaml", dir+"etcitem_list.yaml")
	if err != nil {
		t.Fatal(err)
	}
	for mob, drops := range load(t, LoadDropTable, "drop_list.yaml").drops {
		for _, d := range drops {
			if items.Get(d.ItemID) == nil {
				t.Errorf("怪物 %d 掉落的道具 %d 不存在", mob, d.ItemID)
			}
		}
	}
}
