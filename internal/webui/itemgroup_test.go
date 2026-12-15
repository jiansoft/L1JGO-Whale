package webui

import (
	"io"
	"net/url"
	"strings"
	"testing"
)

func TestGroupOf(t *testing.T) {
	cases := []struct {
		t    itemTemplate
		want string
	}{
		{itemTemplate{Category: "weapon", Type: "sword"}, "weapon"},
		{itemTemplate{Category: "armor", Type: "helm"}, "helm"},
		{itemTemplate{Category: "armor", Type: "T"}, "tshirt"},
		{itemTemplate{Category: "armor", Type: "earring2"}, "earring"},
		{itemTemplate{Category: "armor", Type: "runeword_left"}, "armor_other"},
		{itemTemplate{Category: "etc", ItemType: "potion"}, "potion"},
		{itemTemplate{Category: "etc", ItemType: "gemstone"}, "gem"},
		{itemTemplate{Category: "etc", ItemType: "sting"}, "arrow"},
		{itemTemplate{Category: "etc", ItemType: "something-new"}, "etc_other"},
		{itemTemplate{Category: "etc"}, "etc_other"},
	}
	for _, c := range cases {
		if got := groupOf(c.t); got != c.want {
			t.Errorf("%+v → %s want %s", c.t, got, c.want)
		}
		if itemGroupLabels[groupOf(c.t)] == "" {
			t.Errorf("分類 %s 沒有顯示名稱", groupOf(c.t))
		}
	}
}

func TestGroupChipsKeepDisplayOrder(t *testing.T) {
	got := groupChips(map[string]int{"potion": 2, "weapon": 1, "ring": 5, "helm": 0})
	if len(got) != 3 || got[0].Key != "weapon" || got[1].Key != "ring" || got[2].Key != "potion" || got[1].Count != 5 {
		t.Fatalf("%+v", got)
	}
}

func TestSearchItemsByGroup(t *testing.T) {
	items := map[int32]itemTemplate{
		1: {ItemID: 1, Name: "長劍", Category: "weapon", Type: "sword"},
		2: {ItemID: 2, Name: "長靴", Category: "armor", Type: "boots"},
		3: {ItemID: 3, Name: "治癒藥水", Category: "etc", ItemType: "potion"},
		4: {ItemID: 4, Name: "強力藥水", Category: "etc", ItemType: "potion"},
	}
	no := func(int32) bool { return false }
	names := func(q, group string) string {
		var out []string
		for _, h := range searchItems(items, q, group, no) {
			out = append(out, h.Name)
		}
		return strings.Join(out, ",")
	}
	if got := names("長", ""); got != "長劍,長靴" {
		t.Fatalf("不限分類 %s", got)
	}
	if got := names("長", "boots"); got != "長靴" {
		t.Fatalf("限定長靴 %s", got)
	}
	if got := names("", "potion"); got != "治癒藥水,強力藥水" {
		t.Fatalf("只選分類要列出該分類 %s", got)
	}
	if got := names("藥水", "weapon"); got != "" {
		t.Fatalf("分類不符不應出現 %s", got)
	}
	if got := names("", ""); got != "" {
		t.Fatalf("沒有關鍵字也沒有分類要回傳空 %s", got)
	}
}

func TestWarehouseGroupRendering(t *testing.T) {
	a := newAddApp(t, &fakeWarehouse{})
	a.data.items[600] = itemTemplate{ItemID: 600, Name: "治癒藥水", Category: "etc", ItemType: "potion", Bless: 1}
	page := buildCharacterPage(a.data, character{Name: "x", KnownSpells: []byte("[]")}, nil,
		[]warehouseRow{{ID: 1, Type: 3, ItemID: 1, Count: 1, Bless: 1}, {ID: 2, Type: 3, ItemID: 600, Count: 5, Bless: 1}}, nil, nil, nil)
	page.ID = 7
	page.Add = a.newAddForm(url.Values{})
	var b strings.Builder
	if err := a.pages["character"].Execute(io.Writer(&b), view{Data: page}); err != nil {
		t.Fatal(err)
	}
	html := b.String()
	for _, want := range []string{`data-group-chips`, `data-group="weapon"`, `data-group="potion"`, `data-item-group`, `<option value="boots">長靴</option>`} {
		if !strings.Contains(html, want) {
			t.Fatalf("缺少 %s", want)
		}
	}
}
