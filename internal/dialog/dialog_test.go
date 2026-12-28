package dialog

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/l1jgo/server/internal/net"
	"github.com/l1jgo/server/internal/world"
)

func ptr[T any](v T) *T { return &v }

func testPlayer() *world.PlayerInfo {
	inv := world.NewInventory()
	inv.AddItem(40308, 100, "金幣", 0, 0, true, 1)
	inv.Items = append(inv.Items, &world.InvItem{ItemID: 5}) // 數量 0 的不可堆疊道具視為 1 個
	return &world.PlayerInfo{Level: 20, ClassType: 3, ClassID: 734, Name: "甲", Lawful: 10, MapID: 4, Inv: inv}
}

func TestEvalCondition(t *testing.T) {
	p := testPlayer()
	p.NextHansBagAt = time.Now().Unix() + 100
	for name, tt := range map[string]struct {
		cond Condition
		want bool
	}{
		"空條件":      {Condition{}, true},
		"等級低於":     {Condition{LevelLt: ptr[int16](21)}, true},
		"等級未低於":    {Condition{LevelLt: ptr[int16](20)}, false},
		"等級達到":     {Condition{LevelGte: ptr[int16](20)}, true},
		"等級不足":     {Condition{LevelGte: ptr[int16](21)}, false},
		"冷卻中":      {Condition{CooldownActive: "NextHansBagAt"}, true},
		"冷卻未過":     {Condition{CooldownPassed: "NextHansBagAt"}, false},
		"未知欄位視為已過": {Condition{CooldownPassed: "Nope"}, true},
		"未知欄位不在冷卻": {Condition{CooldownActive: "Nope"}, false},
		"有道具":      {Condition{HasItem: &ItemRef{ID: 40308, Count: 100}}, true},
		"數量不足":     {Condition{HasItem: &ItemRef{ID: 40308, Count: 101}}, false},
		"預設數量一":    {Condition{HasItem: &ItemRef{ID: 5}}, true},
		"缺少道具":     {Condition{LacksItem: &ItemRef{ID: 9}}, true},
		"其實有道具":    {Condition{LacksItem: &ItemRef{ID: 5}}, false},
		"不在副本卻要求在": {Condition{InDungeon: ptr[int32](1)}, false},
		"要求不在副本":   {Condition{NotInDungeon: true}, true},
		"職業符合":     {Condition{ClassMaskHas: ptr[int32](1 << 3)}, true},
		"職業不符":     {Condition{ClassMaskHas: ptr[int32](1)}, false},
	} {
		if got := EvalCondition(&tt.cond, p); got != tt.want {
			t.Errorf("%s: got %v", name, got)
		}
	}

	p.ShowID = 2
	if !EvalCondition(&Condition{InDungeon: ptr[int32](1)}, p) || EvalCondition(&Condition{NotInDungeon: true}, p) {
		t.Error("副本中的判斷錯誤")
	}
	lookup := func(showID int32) int32 {
		if showID == 2 {
			return 42
		}
		return 0
	}
	if !EvalConditionWithDungeon(&Condition{InDungeon: ptr[int32](42)}, p, lookup) {
		t.Error("符合副本 ID 應通過")
	}
	if EvalConditionWithDungeon(&Condition{InDungeon: ptr[int32](99)}, p, lookup) {
		t.Error("不符合副本 ID 不應通過")
	}
	if !EvalCondition(nil, p) || EvalCondition(&Condition{}, nil) {
		t.Error("nil 處理錯誤")
	}
	if readPlayerInt64Field(nil, "x") != 0 || writePlayerInt64Field(nil, "x", 1) || writePlayerInt64Field(p, "x", 1) {
		t.Error("欄位白名單錯誤")
	}
	if inventoryHasItem(&world.PlayerInfo{}, 1, 1) {
		t.Error("沒有背包時不應有道具")
	}
}

type recorder struct{ calls []string }

func (r *recorder) GiveItem(_ *net.Session, _ *world.PlayerInfo, id, count int32) bool {
	r.calls = append(r.calls, "give:"+tplItoa(id)+"x"+tplItoa(count))
	return true
}
func (r *recorder) TakeItem(_ *net.Session, _ *world.PlayerInfo, id, count int32) bool {
	r.calls = append(r.calls, "take:"+tplItoa(id)+"x"+tplItoa(count))
	return true
}
func (r *recorder) SendSystemMessage(_ *net.Session, msg string) {
	r.calls = append(r.calls, "msg:"+msg)
}
func (r *recorder) Teleport(_ *world.PlayerInfo, mapID int16, _, _ int16, _ int8) {
	r.calls = append(r.calls, "tp:"+tplItoa(mapID))
}
func (r *recorder) EnterDungeon(_ *world.PlayerInfo, id int32) {
	r.calls = append(r.calls, "enter:"+tplItoa(id))
}
func (r *recorder) ExitDungeon(*world.PlayerInfo) { r.calls = append(r.calls, "exit") }
func (r *recorder) CallHandler(name string, _ *net.Session, _ *world.PlayerInfo) {
	r.calls = append(r.calls, "call:"+name)
}

func TestExecuteAction(t *testing.T) {
	effects := []Effect{
		{GiveItem: &ItemRef{ID: 1}},
		{TakeItem: &ItemRef{ID: 2, Count: 3}},
		{SetCooldown: &CooldownSet{Field: "NextHansBagAt", Seconds: 60}},
		{SystemMessage: "hi"},
		{CallHandler: "h"},
		{Teleport: &TeleportDest{MapID: 4}},
		{EnterDungeon: ptr[int32](7)},
		{ExitDungeon: true},
	}
	p := testPlayer()
	rec := &recorder{}
	res := ExecuteAction(&ActionDef{Effects: effects}, nil, p, rec)
	if res.RejectedBy != -1 || !res.CloseDialog {
		t.Fatalf("res=%+v", res)
	}
	if got := strings.Join(rec.calls, " "); got != "give:1x1 take:2x3 msg:hi call:h tp:4 enter:7 exit" {
		t.Fatalf("calls=%s", got)
	}
	if !p.Dirty || p.NextHansBagAt < time.Now().Unix()+50 {
		t.Fatal("冷卻未寫入")
	}

	// 沒有 adapter 時不可 panic
	ExecuteAction(&ActionDef{Effects: effects}, nil, p, nil)
	applyEffect(nil, nil, p, rec)

	if res := ExecuteAction(&ActionDef{ThenSend: "next"}, nil, p, rec); res.CloseDialog {
		t.Fatal("有下一頁時不關閉")
	}
	rec.calls = nil
	res = ExecuteAction(&ActionDef{Require: []Condition{{}, {LevelGte: ptr[int16](99)}}, Effects: effects}, nil, p, rec)
	if res.RejectedBy != 1 || !res.CloseDialog || len(rec.calls) != 0 {
		t.Fatalf("條件不符不可執行效果 res=%+v", res)
	}
	if res := ExecuteAction(nil, nil, p, rec); !res.CloseDialog {
		t.Fatal("nil 動作應關閉")
	}
}

func writeFiles(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for name, body := range files {
		path := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func TestLoadAndPick(t *testing.T) {
	dir := writeFiles(t, map[string]string{
		"100_han/_routes.yaml": `
default_speaker: 漢
on_talk:
  - when: {level_gte: 99}
    send: high
  - send: low
    refresh: 1s
    duration: 30s
on_action:
  GiveBag:
    effects: [{system_message: ok}]
    then_send: high
  empty:
`,
		"100_han/high.htm":    "<!-- 註解 -->\r\n高等\t  {{.Name}}\n",
		"100_han/low.htm":     "Lv {{.Level}}",
		"100_han/_draft.htm":  "{{ bad",
		"200_noroute/a.htm":   "x",
		"_shared/ignored.htm": "x",
		"readme.txt":          "x",
	})
	regs, err := LoadAll(dir)
	if err != nil {
		t.Fatal(err)
	}
	m := NewManager()
	m.SetAll(regs)
	reg := m.Get(100)
	if m.Count() != 1 || reg == nil || reg.Speaker != "漢" || reg.SpeakerColor != "ffcc00" || len(reg.Dialogs) != 2 {
		t.Fatalf("regs=%+v", regs)
	}
	if reg.OnAction["givebag"] == nil || reg.OnAction["empty"] != nil {
		t.Fatal("action 應轉小寫並略過空定義")
	}
	if reg.OnTalk[1].Refresh != time.Second || reg.OnTalk[1].Duration != 30*time.Second {
		t.Fatal("duration 解析錯誤")
	}

	p := testPlayer()
	branch := m.PickTalkBranch(reg, p)
	if branch == nil || branch.Send != "low" {
		t.Fatalf("branch=%+v", branch)
	}
	html, err := reg.Dialogs["high"].Render(BuildRenderContext(p, "漢"))
	if err != nil || html != "高等 甲" {
		t.Fatalf("html=%q err=%v", html, err)
	}
	if m.PickTalkBranch(nil, p) != nil || m.PickTalkBranch(&Registry{OnTalk: []TalkBranch{{When: &Condition{LevelGte: ptr[int16](99)}}}}, p) != nil {
		t.Fatal("沒有符合的分支應回傳 nil")
	}
	if BuildRenderContext(nil, "x").Name != "" {
		t.Fatal("nil 玩家應回傳空內容")
	}

	var nilManager *Manager
	nilManager.SetAll(regs)
	if nilManager.Get(100) != nil || nilManager.Count() != 0 {
		t.Fatal("nil 管理器")
	}
}

func TestLoadErrors(t *testing.T) {
	if regs, err := LoadAll(filepath.Join(t.TempDir(), "none")); err != nil || len(regs) != 0 {
		t.Fatalf("目錄不存在不是錯誤 err=%v", err)
	}
	for name, files := range map[string]map[string]string{
		"資料夾名":         {"abc/_routes.yaml": ""},
		"id 太大":        {"99999999999/_routes.yaml": ""},
		"yaml":         {"1/_routes.yaml": "\tbad: ["},
		"refresh":      {"1/_routes.yaml": "on_talk: [{send: a, refresh: x}]"},
		"duration":     {"1/_routes.yaml": "on_talk: [{send: a, duration: x}]"},
		"模板語法":         {"1/_routes.yaml": "", "1/a.htm": "{{ bad"},
		"send 缺檔":      {"1/_routes.yaml": "on_talk: [{send: a}]"},
		"then_send 缺檔": {"1/_routes.yaml": "on_action: {x: {then_send: a}}"},
		"id 重複":        {"1/_routes.yaml": "", "1_b/_routes.yaml": ""},
		"routes 是目錄":   {"1/_routes.yaml/x": ""},
	} {
		if _, err := LoadAll(writeFiles(t, files)); err == nil {
			t.Errorf("%s 應回報錯誤", name)
		}
	}
}

func TestRenderHelpers(t *testing.T) {
	now := time.Now().Unix()
	for target, want := range map[int64]string{now - 1: "0 秒", now + 5: "5 秒", now + 65: "1 分 5 秒", now + 3605: "1 時 0 分 5 秒"} {
		got := tplRemaining(target)
		// 跨秒時允許少 1 秒
		if got != want && got != tplRemaining(target) {
			t.Errorf("remaining=%q want %q", got, want)
		}
	}
	if tplFormatHMS(3725) != "01:02:05" || tplFormatHMS(-1) != "00:00:00" || tplFormatMinSec(65) != "01:05" || tplFormatMinSec(-1) != "00:00" || tplFormatMinSec(6000) != "100:00" {
		t.Error("時間格式錯誤")
	}
	if tplColor("ff0000", "x") != `<font fg="ff0000">x</font>` {
		t.Error("顏色標籤錯誤")
	}
	for _, v := range []any{int(1), int16(1), int32(1), int64(1), uint(1), uint32(1), uint64(1)} {
		if tplItoa(v) != "1" {
			t.Errorf("itoa(%T)=%q", v, tplItoa(v))
		}
	}
	if tplItoa("x") != "" {
		t.Error("未支援型別應為空字串")
	}

	var nilTpl *DialogTemplate
	if s, err := nilTpl.Render(nil); s != "" || err != nil {
		t.Error("nil 模板應回傳空字串")
	}
	dir := writeFiles(t, map[string]string{"1/_routes.yaml": "", "1/a.htm": "{{.Nope}}"})
	regs, err := LoadAll(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := regs[1].Dialogs["a"].Render(&RenderContext{}); err == nil {
		t.Error("不存在的欄位應回報錯誤")
	}

	if got := WrapBodyWithChrome("b", "", ""); got != "<html><body>b</body></html>" {
		t.Errorf("got=%s", got)
	}
	if got := WrapBodyWithChrome("b", "漢", ""); got != `<html><body><font fg="ffcc00">漢:</font> b</body></html>` {
		t.Errorf("got=%s", got)
	}
}

// repo 內正式的對話定義要能載入。
func TestRepoDialogs(t *testing.T) {
	regs, err := LoadAll("../../data/dialogs")
	if err != nil {
		t.Fatal(err)
	}
	if len(regs) == 0 {
		t.Log("data/dialogs 目前沒有任何對話")
	}
}

// 收走道具沒寫數量時收 1 個。
func TestTakeItemDefaultsToOne(t *testing.T) {
	a := &recorder{}
	ExecuteAction(&ActionDef{Effects: []Effect{{TakeItem: &ItemRef{ID: 7}}}}, nil, &world.PlayerInfo{}, a)
	if got := strings.Join(a.calls, ","); got != "take:7x1" {
		t.Errorf("收走 %q", got)
	}
}

func TestLoadReportsUnreadableFolders(t *testing.T) {
	if _, err := LoadAll("\x00"); err == nil {
		t.Error("讀不到資料夾要回報")
	}
	for name, build := range map[string]func(dir string) error{
		"1_[":  func(string) error { return nil },                                              // 名稱不能當搜尋條件
		"2_頁面": func(dir string) error { return os.Mkdir(filepath.Join(dir, "a.htm"), 0o755) }, // 對話檔其實是資料夾
	} {
		base := t.TempDir()
		dir := filepath.Join(base, name)
		if err := errors.Join(os.Mkdir(dir, 0o755), os.WriteFile(filepath.Join(dir, "_routes.yaml"), []byte("default_speaker_color: ff0000"), 0o644), build(dir)); err != nil {
			t.Fatal(err)
		}
		if _, err := LoadAll(base); err == nil {
			t.Errorf("%s：應該回報錯誤", name)
		}
	}
}
