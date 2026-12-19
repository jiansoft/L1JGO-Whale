package expcalc

import (
	"path/filepath"
	"testing"

	lua "github.com/yuin/gopher-lua"
)

// legacyLua 載入搬遷前的 Lua（testdata/legacy_lua）當對照組。
func legacyLua(t *testing.T) *lua.LState {
	t.Helper()
	L := lua.NewState()
	t.Cleanup(L.Close)
	for _, name := range []string{"tables.lua", "levelup.lua"} {
		if err := L.DoFile(filepath.Join("testdata", "legacy_lua", name)); err != nil {
			t.Fatalf("載入 %s：%v", name, err)
		}
	}
	return L
}

// callInt 呼叫舊 Lua 函式並取整數結果（與舊橋接層 callIntFunc 相同）。
func callInt(t *testing.T, L *lua.LState, name string, args ...int) int {
	t.Helper()
	lArgs := make([]lua.LValue, len(args))
	for i, a := range args {
		lArgs[i] = lua.LNumber(a)
	}
	if err := L.CallByParam(lua.P{Fn: L.GetGlobal(name), NRet: 1, Protect: true}, lArgs...); err != nil {
		t.Fatalf("%s%v：%v", name, args, err)
	}
	r := L.Get(-1)
	L.Pop(1)
	return int(lua.LVAsNumber(r))
}
