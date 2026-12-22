package main

import (
	"encoding/xml"
	"os"
	"path/filepath"
	"testing"

	"github.com/l1jgo/server/internal/data"
)

func TestToNpcScript(t *testing.T) {
	const src = `<Action Name="a" NpcId="1,2" LevelMin="45" Class="pk" QuestId="Level45" QuestStep="End">
		<MakeItem AmountInputable="false"><Item ItemId="21115" Amount="1"/><Material ItemId="40308" Amount="5"/>
			<Succeed><SetQuest Id="Level45" Step="2"/></Succeed><Fail><ShowHtml HtmlId="no"><Data Value="x"/></ShowHtml></Fail></MakeItem>
		<Teleport X="1" Y="2" Map="3"/></Action>`
	var n xmlNode
	if err := xml.Unmarshal([]byte(src), &n); err != nil {
		t.Fatal(err)
	}
	s, err := toNpcScript(&n)
	if err != nil {
		t.Fatal(err)
	}
	m := s.Do[0].Make
	if s.Name != "a" || len(s.NpcIDs) != 2 || s.LevelMin != 45 || s.Class != "PK" || *s.Quest != (data.NpcScriptQuest{ID: 3, Step: 255}) {
		t.Fatalf("條件錯誤: %+v", s)
	}
	if m.AmountInputable || m.Items[0].ItemID != 21200 || m.Materials[0].Amount != 5 || m.Succeed[0].SetQuest.Step != 2 || m.Fail[0].Html.Args[0] != "x" {
		t.Fatalf("製作錯誤: %+v", m)
	}
	if tp := s.Do[1].Teleport; tp.Heading != 5 || tp.MapID != 3 || !needsScript(&s) {
		t.Fatalf("傳送錯誤: %+v", tp)
	}
	for _, bad := range []string{`<Foo/>`, `<SetQuest Id="nope" Step="1"/>`, `<Action QuestId="Level15" QuestStep="x"/>`} {
		var n xmlNode
		if err := xml.Unmarshal([]byte(bad), &n); err != nil {
			t.Fatal(err)
		}
		if _, err := toNpcScript(&n); err == nil {
			t.Errorf("%s 應回傳錯誤", bad)
		}
	}
}

func TestConvertTreasureBoxKeepsLastDuplicate(t *testing.T) {
	root, out := t.TempDir(), t.TempDir()
	dir := filepath.Join(root, "data", "xml", "Item")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	const src = `<TreasureBoxList><TreasureBox ItemId="1" Type="SPECIFIC"><Item ItemId="5" Count="1"/></TreasureBox>
		<TreasureBox ItemId="1" Type="RANDOM"><Item ItemId="6" Count="2" Chance="12.5"/></TreasureBox></TreasureBoxList>`
	if err := os.WriteFile(filepath.Join(dir, "TreasureBox.xml"), []byte(src), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := convertTreasureBox(filepath.Join(root, "db", "Taiwan"), out); err != nil {
		t.Fatal(err)
	}
	table, err := data.LoadTreasureBoxTable(filepath.Join(out, "treasure_box.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if box := table.Get(1); table.Count() != 1 || !box.Random || box.Items[0].Chance != 125000 {
		t.Fatalf("%+v", box)
	}
}
