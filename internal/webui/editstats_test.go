package webui

import (
	"context"
	"log/slog"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func (f *fakeWarehouse) setStats(_ context.Context, _ int32, changes map[string]int64) error {
	f.stats = append(f.stats, changes)
	return f.err
}

var statChar = character{ID: 7, Name: "角色", Account: "acc", ClassType: 1, Level: 10,
	Str: 18, Dex: 12, Con: 16, Wis: 9, Intel: 8, Cha: 10, MaxHP: 100, MaxMP: 20, HP: 50, MP: 5, Food: 40,
	KnownSpells: []byte("[]")}

// statPost 模擬瀏覽器送出：所有欄位帶目前值與 old_ 值，再套用 edits。
func statPost(edits ...string) url.Values {
	v := url.Values{"password": {"s3cret"}}
	for _, f := range (&app{}).newStatForm(statChar, nil).Fields {
		v.Set(f.Key, f.Value)
		v.Set("old_"+f.Key, f.Old)
	}
	for i := 0; i < len(edits); i += 2 {
		v.Set(edits[i], edits[i+1])
	}
	return v
}

func TestEditStats(t *testing.T) {
	exp := map[int]int64{8: 500, 10: 1000, 52: 9999}
	tests := []struct {
		name string
		form url.Values
		msg  string
		want map[string]int64
	}{
		{name: "只寫改過的欄位", form: statPost("str", "35", "lawful", "32767"), msg: "ok",
			want: map[string]int64{"str": 35, "lawful": 32767}},
		{name: "改上限時目前值補滿", form: statPost("max_hp", "500"), msg: "ok",
			want: map[string]int64{"max_hp": 500, "hp": 450}},
		{name: "改等級同步經驗", form: statPost("level", "52"), msg: "ok",
			want: map[string]int64{"level": 52, "exp": 9999}},
		{name: "降級扣回 HP/MP，MP 不低於 0", form: statPost("level", "8", "recalc", "1"), msg: "ok",
			want: map[string]int64{"level": 8, "exp": 500, "max_hp": 68, "hp": 18, "max_mp": 14, "mp": 0}},
		{name: "升級逐級增加並用新體質，手動值優先", form: statPost("level", "52", "con", "20", "max_mp", "77", "recalc", "1"), msg: "ok",
			want: map[string]int64{"level": 52, "exp": 9999, "con": 20, "max_hp": 940, "hp": 890, "max_mp": 77, "mp": 62}},
		{name: "沒改任何值", form: statPost(), msg: "nochange"},
		{name: "超出範圍", form: statPost("level", "100"), msg: "range"},
		{name: "非整數", form: statPost("str", "1.5"), msg: "range"},
		{name: "密碼錯誤", form: statPost("str", "35", "password", "x"), msg: "password"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fake := &fakeWarehouse{}
			a := newAddApp(t, fake)
			a.data.exp = exp
			a.owner = func(context.Context, int32) (character, error) { return statChar, nil }
			a.levelUp = func(_ character, con, _ int16, _, _ int64) (int, int) { return int(con), 3 }

			r := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:8080/characters/7/stats", strings.NewReader(tt.form.Encode()))
			r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			w := httptest.NewRecorder()
			a.routes().ServeHTTP(w, r)

			loc := w.Header().Get("Location")
			u, err := url.Parse(loc)
			if err != nil || w.Code != http.StatusSeeOther || u.Query().Get("smsg") != tt.msg {
				t.Fatalf("code=%d loc=%s want smsg=%s", w.Code, loc, tt.msg)
			}
			if tt.want == nil {
				if len(fake.stats) != 0 {
					t.Fatalf("不應寫入 %v", fake.stats)
				}
				return
			}
			if len(fake.stats) != 1 || !maps.Equal(fake.stats[0], tt.want) {
				t.Fatalf("寫入=%v want %v", fake.stats, tt.want)
			}
		})
	}
}

func TestStatFormRendering(t *testing.T) {
	a, err := newApp(slog.New(slog.DiscardHandler), config{}, "test", nil, &gameData{items: testItems})
	if err != nil {
		t.Fatal(err)
	}
	page := buildCharacterPage(a.data, statChar, nil, nil, nil, nil, nil)
	online := statChar
	online.Online = true
	page.Edit = a.newStatForm(online, url.Values{"smsg": {"online"}, "str": {"35"}})
	var b strings.Builder
	if err := a.pages["character"].Execute(&b, view{Data: page}); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`class="form-grid" disabled`, `data-open`, `name="str" value="35"`, `name="old_str" value="18"`, "請先登出遊戲"} {
		if !strings.Contains(b.String(), want) {
			t.Fatalf("表單缺少 %s", want)
		}
	}
}
