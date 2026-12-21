package combat

import (
	"math/rand"
	"os"
	"path/filepath"
	"testing"

	lua "github.com/yuin/gopher-lua"
)

// legacyLua 載入搬遷前的 Lua 戰鬥腳本（testdata/legacy_lua，與 scripts/ 當時內容相同），
// 作為 Go 實作的對照組。
func legacyLua(t *testing.T) *lua.LState {
	t.Helper()
	L := lua.NewState()
	t.Cleanup(L.Close)
	for _, dir := range []string{"core", "combat"} {
		entries, err := os.ReadDir(filepath.Join("testdata", "legacy_lua", dir))
		if err != nil {
			t.Fatalf("讀取舊 Lua 目錄 %s：%v", dir, err)
		}
		for _, e := range entries {
			if err := L.DoFile(filepath.Join("testdata", "legacy_lua", dir, e.Name())); err != nil {
				t.Fatalf("載入 %s：%v", e.Name(), err)
			}
		}
	}
	return L
}

// luaFields 把欄位對應表轉成 Lua table。
func luaFields(L *lua.LState, fields map[string]int) *lua.LTable {
	tbl := L.NewTable()
	for k, v := range fields {
		tbl.RawSetString(k, lua.LNumber(v))
	}
	return tbl
}

// callLegacy 以 protected 模式呼叫舊 Lua 函式；出錯回傳 nil（舊橋接層會改回退值）。
func callLegacy(L *lua.LState, name string, args ...lua.LValue) lua.LValue {
	if err := L.CallByParam(lua.P{Fn: L.GetGlobal(name), NRet: 1, Protect: true}, args...); err != nil {
		return nil
	}
	ret := L.Get(-1)
	L.Pop(1)
	return ret
}

// legacyCombat 照舊橋接層的方式解讀 {is_hit, damage}；錯誤時回退 {true, 1}。
func legacyCombat(ret lua.LValue) CombatResult {
	rt, ok := ret.(*lua.LTable)
	if !ok {
		return CombatResult{IsHit: true, Damage: 1}
	}
	return CombatResult{
		IsHit:  rt.RawGetString("is_hit") == lua.LTrue,
		Damage: int(lua.LVAsNumber(rt.RawGetString("damage"))),
	}
}

// sameRandomPath 以同一個種子分別跑舊 Lua 與 Go，回傳兩者結果與呼叫後下一個亂數；
// 下一個亂數相同代表兩邊消耗的亂數次數也相同。
func sameRandomPath[T any](seed int64, legacy, native func() T) (T, T, int64, int64) {
	rand.Seed(seed)
	l := legacy()
	ln := rand.Int63()
	rand.Seed(seed)
	g := native()
	gn := rand.Int63()
	return l, g, ln, gn
}
