package world

import (
	"reflect"
	"testing"
)

func TestCanSeeInvisiblePlayers(t *testing.T) {
	for _, tt := range []struct {
		name          string
		viewer, other PlayerInfo
		want          bool
	}{
		{"沒有隱身", PlayerInfo{}, PlayerInfo{}, true},
		{"隱身的玩家", PlayerInfo{}, PlayerInfo{Invisible: true}, false},
		{"GM 沒開 findinvis", PlayerInfo{AccessLevel: 200}, PlayerInfo{Invisible: true}, false},
		{"GM 開了 findinvis", PlayerInfo{AccessLevel: 200, FindInvis: true}, PlayerInfo{Invisible: true}, true},
		{"隱身的 GM 誰都看不到", PlayerInfo{AccessLevel: 200, FindInvis: true}, PlayerInfo{Invisible: true, AccessLevel: 200}, false},
	} {
		if got := tt.viewer.CanSee(&tt.other); got != tt.want {
			t.Errorf("%s：CanSee=%v，預期 %v", tt.name, got, tt.want)
		}
	}
}

// 傳送與被擋下移動後，客戶端會清掉畫面上的所有東西，所以每一類記錄都要清空才會重送。
func TestKnownEntitiesResetClearsEverything(t *testing.T) {
	k := NewKnownEntities()
	fields := reflect.ValueOf(k).Elem()
	for i := range fields.NumField() {
		m := fields.Field(i)
		if m.Kind() == reflect.Slice {
			m.Set(reflect.MakeSlice(m.Type(), 1, 1))
			continue
		}
		if m.IsNil() {
			m.Set(reflect.MakeMap(m.Type()))
		}
		m.SetMapIndex(reflect.ValueOf(int32(1)), reflect.Zero(m.Type().Elem()))
	}
	k.Reset()
	for i := range fields.NumField() {
		if n := fields.Field(i).Len(); n != 0 {
			t.Errorf("%s 還留著 %d 筆", fields.Type().Field(i).Name, n)
		}
	}
}
