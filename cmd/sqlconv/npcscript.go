package main

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/l1jgo/server/internal/data"
)

// xmlNode 保留任意 XML 節點的順序與屬性。
type xmlNode struct {
	XMLName  xml.Name
	Attrs    []xml.Attr `xml:",any,attr"`
	Children []xmlNode  `xml:",any"`
}

func (n *xmlNode) attr(name string) string {
	for _, a := range n.Attrs {
		if a.Name.Local == name {
			return a.Value
		}
	}
	return ""
}

func (n *xmlNode) num(name string, def int64) int64 {
	if v, err := strconv.ParseInt(n.attr(name), 10, 32); err == nil {
		return v
	}
	return def
}

// readJavaXML 從 SQL 目錄往上找 data/xml 底下的檔案。
func readJavaXML(sqlDir string, name ...string) (*xmlNode, error) {
	rel := filepath.Join(append([]string{"data", "xml"}, name...)...)
	for dir := filepath.Clean(sqlDir); ; dir = filepath.Dir(dir) {
		raw, err := os.ReadFile(filepath.Join(dir, rel))
		if err == nil {
			var root xmlNode
			if err := xml.Unmarshal(bytes.TrimPrefix(raw, []byte("\ufeff")), &root); err != nil {
				return nil, fmt.Errorf("parse %s: %w", rel, err)
			}
			return &root, nil
		}
		if dir == filepath.Dir(dir) {
			return nil, fmt.Errorf("找不到 %s（從 %s 往上找）", rel, sqlDir)
		}
	}
}

// javaQuestIDs 對應 L1NpcXmlParser._questIds（鍵為小寫）。
var javaQuestIDs = map[string]int32{
	"level15": 1, "level30": 2, "level45": 3, "level50": 4, "lyra": 10, "oilskinmant": 11,
	"doromond": 20, "ruba": 21, "lukein": 23, "tbox1": 24, "tbox2": 25, "tbox3": 26,
	"cadmus": 31, "resta": 30, "kamyla": 32, "lizard": 34, "desire": 36, "shadows": 37,
	"toscroll": 39, "moonoflongbow": 40, "generalhamelofresentment": 41,
}

// javaToGoItem 是同一件裝備在兩邊編號不同的對照（四龍頂級盔甲、庫庫爾坎之盾）。
func javaToGoItem(id int32) int32 {
	switch {
	case id >= 21115 && id <= 21130:
		return id - 21115 + 21200
	case id == 21131:
		return 28000
	}
	return id
}

func questRef(id, step string) (*data.NpcScriptQuest, error) {
	if id == "" {
		return nil, nil
	}
	q := &data.NpcScriptQuest{ID: javaQuestIDs[strings.ToLower(id)], Step: data.QuestStepInProgress}
	if q.ID == 0 {
		return nil, fmt.Errorf("未知的任務 %q", id)
	}
	switch {
	case strings.EqualFold(step, "End"):
		q.Step = 255
	case step != "":
		v, err := strconv.ParseInt(step, 10, 32)
		if err != nil {
			return nil, fmt.Errorf("任務步驟 %q: %w", step, err)
		}
		q.Step = int32(v)
	}
	return q, nil
}

// toNpcScript 轉換一個動作節點與它的子節點。
func toNpcScript(n *xmlNode) (data.NpcScript, error) {
	s := data.NpcScript{
		Name:     n.attr("Name"),
		NpcIDs:   parseNpcIds(n.attr("NpcId")),
		LevelMin: int16(n.num("LevelMin", 0)),
		LevelMax: int16(n.num("LevelMax", 0)),
		Class:    strings.ToUpper(n.attr("Class")),
	}
	var err error
	if s.Quest, err = questRef(n.attr("QuestId"), n.attr("QuestStep")); err != nil {
		return s, err
	}
	switch n.XMLName.Local {
	case "Action":
		s.Do, err = toNpcScripts(n.Children)
	case "ShowHtml":
		s.Html = &data.NpcScriptHtml{ID: n.attr("HtmlId")}
		for _, c := range n.Children {
			s.Html.Args = append(s.Html.Args, c.attr("Value"))
		}
	case "SetQuest":
		s.SetQuest, err = questRef(n.attr("Id"), n.attr("Step"))
	case "Teleport":
		s.Teleport = &data.NpcScriptTeleport{
			X: int32(n.num("X", -1)), Y: int32(n.num("Y", -1)), MapID: int16(n.num("Map", -1)),
			Heading: int16(n.num("Heading", 5)), Price: int32(n.num("Price", 0)),
		}
	case "MakeItem":
		s.Make = &data.NpcScriptMake{AmountInputable: !strings.EqualFold(n.attr("AmountInputable"), "false")}
		for i := range n.Children {
			c := &n.Children[i]
			item := data.NpcScriptItem{ItemID: javaToGoItem(int32(c.num("ItemId", 0))), Amount: int32(c.num("Amount", 0))}
			switch c.XMLName.Local {
			case "Item":
				s.Make.Items = append(s.Make.Items, item)
			case "Material":
				s.Make.Materials = append(s.Make.Materials, item)
			case "Succeed":
				s.Make.Succeed, err = toNpcScripts(c.Children)
			case "Fail":
				s.Make.Fail, err = toNpcScripts(c.Children)
			}
			if err != nil {
				return s, err
			}
		}
	default:
		err = fmt.Errorf("未知的動作 <%s>", n.XMLName.Local)
	}
	return s, err
}

func toNpcScripts(nodes []xmlNode) ([]data.NpcScript, error) {
	var out []data.NpcScript
	for i := range nodes {
		s, err := toNpcScript(&nodes[i])
		if err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, nil
}

// needsScript 判斷傳送動作是否有 teleport_list.yaml 表達不了的條件（材料、等級）。
func needsScript(s *data.NpcScript) bool {
	if s.Make != nil || s.LevelMin > 0 || s.LevelMax > 0 {
		return true
	}
	for i := range s.Do {
		if needsScript(&s.Do[i]) {
			return true
		}
	}
	return false
}

// convertNpcScript 把 NpcActions/*.xml 轉成 npc_scripts.yaml，順序與 Java 載入順序相同。
// 一般傳送仍由 teleport_list.yaml 處理，只轉有材料或等級條件的傳送。
func convertNpcScript(sqlDir, outDir string) error {
	var all []data.NpcScript
	for _, name := range []string{"ItemMaking", "Quest", "SingleItemMaking", "Teleporter"} {
		root, err := readJavaXML(sqlDir, "NpcActions", name+".xml")
		if err != nil {
			return err
		}
		scripts, err := toNpcScripts(root.Children)
		if err != nil {
			return fmt.Errorf("%s.xml: %w", name, err)
		}
		before := len(all)
		for _, s := range scripts {
			if s.Name == "i" && s.Class == "K" && len(s.NpcIDs) == 0 {
				s.NpcIDs = []int32{70739} // 迪卡丁；Java 沒綁 NPC，會攔走騎士對其他 NPC 的同名動作
			}
			if strings.HasPrefix(s.Name, "request elite ") {
				continue // 四龍盔甲已在 item_making_list.yaml
			}
			if name != "Teleporter" || needsScript(&s) {
				all = append(all, s)
			}
		}
		fmt.Printf("  %s: %d scripts\n", name, len(all)-before)
	}
	return writeYAML(filepath.Join(outDir, "npc_scripts.yaml"),
		map[string]any{"scripts": all},
		"# NPC 動作腳本（製作、任務、有條件的傳送）— 由 sqlconv npcscript 從 data/xml/NpcActions/*.xml 轉換")
}

// convertTreasureBox 把 TreasureBox.xml 轉成 treasure_box.yaml；重複的寶箱以後面的為準（同 Java）。
func convertTreasureBox(sqlDir, outDir string) error {
	root, err := readJavaXML(sqlDir, "Item", "TreasureBox.xml")
	if err != nil {
		return err
	}
	var boxes []data.TreasureBox
	index := map[int32]int{}
	for i := range root.Children {
		n := &root.Children[i]
		b := data.TreasureBox{BoxID: int32(n.num("ItemId", 0)), Random: n.attr("Type") == "RANDOM"}
		for j := range n.Children {
			c := &n.Children[j]
			it := data.TreasureItem{
				ItemID: javaToGoItem(int32(c.num("ItemId", 0))), Count: int32(c.num("Count", 0)),
			}
			if b.Random {
				chance, err := strconv.ParseFloat(c.attr("Chance"), 64)
				if err != nil {
					return fmt.Errorf("寶箱 %d 的機率 %q: %w", b.BoxID, c.attr("Chance"), err)
				}
				it.Chance = int32(math.Round(chance * 10000))
			}
			b.Items = append(b.Items, it)
		}
		if at, dup := index[b.BoxID]; dup {
			boxes[at] = b
			continue
		}
		index[b.BoxID] = len(boxes)
		boxes = append(boxes, b)
	}
	fmt.Printf("  treasure_box: %d boxes\n", len(boxes))
	return writeYAML(filepath.Join(outDir, "treasure_box.yaml"),
		map[string]any{"boxes": boxes},
		"# 寶箱、袋子的內容 — 由 sqlconv treasurebox 從 data/xml/Item/TreasureBox.xml 轉換\n# random: 依 chance（百萬分率）抽一項；沒有 random 則全部給予")
}
