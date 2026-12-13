package webui

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/l1jgo/server/internal/scripting"
	"go.uber.org/zap"
)

func (f *fakeWarehouse) setBuffs(_ context.Context, _ int32, ch buffChange) error {
	f.buffs = append(f.buffs, ch)
	return f.err
}

// 目錄裡的每個 ID 都要有名稱與定義，否則畫面上會出現「#編號」或整項消失。
func TestBuffCatalogMatchesGameData(t *testing.T) {
	gd, err := loadGameData("../..")
	if err != nil {
		t.Fatal(err)
	}
	engine, err := scripting.NewEngine("../../scripts", zap.NewNop())
	if err != nil {
		t.Fatal(err)
	}
	defer engine.Close()
	a := &app{data: gd, buffEffect: engine.GetBuffEffect}
	seen := map[int32]bool{}
	for _, g := range buffCatalog {
		for _, id := range g.IDs {
			if seen[id] {
				t.Errorf("%d 重複", id)
			}
			seen[id] = true
			if name := gd.buffName(id); strings.HasPrefix(name, "#") {
				t.Errorf("%d 沒有名稱", id)
			}
			if _, ok := a.buffDef(id, statChar); !ok {
				t.Errorf("%d 沒有 Buff 定義", id)
			}
		}
	}
}

func fakeBuffs(id, _ int) *scripting.BuffEffect {
	switch id {
	case 43:
		return &scripting.BuffEffect{MoveSpeed: 1, Exclusions: []int{29, 76, 54}}
	case 54:
		return &scripting.BuffEffect{MoveSpeed: 1, Exclusions: []int{43, 29, 76}}
	case 42:
		return &scripting.BuffEffect{Str: 5, Exclusions: []int{109}}
	}
	return &scripting.BuffEffect{}
}

func TestPlanBuffs(t *testing.T) {
	a := &app{buffEffect: fakeBuffs}
	form := func(kv ...string) url.Values {
		v := url.Values{"minutes": {"30"}}
		for i := 0; i < len(kv); i += 2 {
			v.Add(kv[i], kv[i+1])
		}
		if m := v["minutes"]; len(m) > 1 {
			v.Set("minutes", m[len(m)-1])
		}
		return v
	}

	ch, msg := a.planBuffs(statChar, form("buff", "42", "buff", "3", "old_buff", "3", "old_buff", "21"))
	if msg != "" || len(ch.Add) != 1 || ch.Add[0].SkillID != 42 || ch.Seconds != 1800 || ch.Retime != nil {
		t.Fatalf("msg=%s ch=%+v", msg, ch)
	}
	// 取消勾選的 21 與互斥的 109 都要刪
	if !slices.Contains(ch.Remove, 21) || !slices.Contains(ch.Remove, 109) || slices.Contains(ch.Remove, 3) {
		t.Fatalf("remove=%v", ch.Remove)
	}
	if ch.DropHaste || ch.DropBrave {
		t.Fatal("非加速類不可清掉加速狀態")
	}

	ch, msg = a.planBuffs(statChar, form("buff", "1001"))
	if msg != "" || !ch.DropHaste || ch.DropBrave {
		t.Fatalf("自我加速藥水應取代其他移動加速 msg=%s ch=%+v", msg, ch)
	}

	ch, msg = a.planBuffs(statChar, form("buff", "3", "old_buff", "3", "retime", "1", "minutes", "5"))
	if msg != "" || !slices.Equal(ch.Retime, []int32{3}) || ch.Seconds != 300 {
		t.Fatalf("重設時間 msg=%s ch=%+v", msg, ch)
	}

	// 只移除時不需要時間
	if _, msg := a.planBuffs(statChar, url.Values{"old_buff": {"3"}}); msg != "" {
		t.Fatalf("msg=%s", msg)
	}
	for _, tt := range []struct {
		form url.Values
		want string
	}{
		{form("buff", "43", "buff", "54"), "conflict"},
		{form("buff", "43", "buff", "1001"), "conflict"},
		{form("buff", "1000", "buff", "1016"), "conflict"},
		{form("buff", "9999"), "input"},
		{form("buff", "abc"), "input"},
		{form("buff", "3", "minutes", "0"), "minutes"},
		{form("buff", "3", "minutes", "43201"), "minutes"},
		{form("buff", "3", "old_buff", "3"), "nochange"},
	} {
		if _, msg := a.planBuffs(statChar, tt.form); msg != tt.want {
			t.Errorf("%v → %q want %q", tt.form, msg, tt.want)
		}
	}
}

func TestEditBuffsHandlerAndForm(t *testing.T) {
	fake := &fakeWarehouse{}
	a := newAddApp(t, fake)
	a.buffEffect = fakeBuffs
	a.owner = func(context.Context, int32) (character, error) { return statChar, nil }

	post := func(v url.Values) string {
		r := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:8080/characters/7/buffs", strings.NewReader(v.Encode()))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		w := httptest.NewRecorder()
		a.routes().ServeHTTP(w, r)
		return w.Header().Get("Location")
	}
	v := url.Values{"buff": {"42"}, "minutes": {"10"}, "password": {"nope"}}
	if loc := post(v); !strings.Contains(loc, "bmsg=password") || !strings.Contains(loc, "buffs=42") || len(fake.buffs) != 0 {
		t.Fatalf("loc=%s writes=%d", loc, len(fake.buffs))
	}
	v.Set("password", "s3cret")
	if loc := post(v); !strings.Contains(loc, "bmsg=ok") || !strings.HasSuffix(loc, "#buffs") || len(fake.buffs) != 1 {
		t.Fatalf("loc=%s writes=%d", loc, len(fake.buffs))
	}

	active := []buffRow{{SkillID: 3, Remaining: 90, AC: -2}, {SkillID: 29, Remaining: 20}}
	page := buildCharacterPage(a.data, statChar, nil, nil, active, nil, nil)
	page.Edit = a.newStatForm(statChar, nil)
	page.BuffEdit = a.newBuffForm(statChar, active, nil)
	var b strings.Builder
	if err := a.pages["character"].Execute(&b, view{Data: page}); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`name="old_buff" value="3"`, `name="old_buff" value="29"`, "其他（目前生效", `剩 0:01:30`, "admin.js"} {
		if !strings.Contains(b.String(), want) {
			t.Errorf("視窗缺少 %s", want)
		}
	}
}
