// Package luaparity 是「Lua 搬回 Go」的對照測試用工具：載入搬遷前的 Lua 腳本（各套件的 testdata/legacy_lua），
// 讓 Go 實作能與舊版以同一個亂數種子逐筆比對結果。只給測試使用，正式程式不引用。
package luaparity

import (
	"math/rand"
	"path/filepath"
	"testing"

	lua "github.com/yuin/gopher-lua"
)

// Load 載入 dir 下指定的 Lua 檔（依序），測試結束自動關閉。
func Load(t testing.TB, dir string, files ...string) *lua.LState {
	t.Helper()
	L := lua.NewState()
	t.Cleanup(L.Close)
	for _, f := range files {
		if err := L.DoFile(filepath.Join(dir, f)); err != nil {
			t.Fatalf("載入 %s：%v", f, err)
		}
	}
	return L
}

// Table 把欄位對應表轉成 Lua table；值可為 int、bool、string、float64。
func Table(L *lua.LState, fields map[string]any) *lua.LTable {
	tbl := L.NewTable()
	for k, v := range fields {
		switch x := v.(type) {
		case int:
			tbl.RawSetString(k, lua.LNumber(x))
		case int32:
			tbl.RawSetString(k, lua.LNumber(x))
		case float64:
			tbl.RawSetString(k, lua.LNumber(x))
		case bool:
			tbl.RawSetString(k, lua.LBool(x))
		case string:
			tbl.RawSetString(k, lua.LString(x))
		default:
			panic("luaparity.Table：不支援的型別")
		}
	}
	return tbl
}

// Call 以 protected 模式呼叫 Lua 全域函式，出錯回傳 nil（舊橋接層出錯時會改走回退值）。
func Call(L *lua.LState, name string, args ...lua.LValue) lua.LValue {
	if err := L.CallByParam(lua.P{Fn: L.GetGlobal(name), NRet: 1, Protect: true}, args...); err != nil {
		return nil
	}
	ret := L.Get(-1)
	L.Pop(1)
	return ret
}

// CallInt 呼叫 Lua 函式並取整數結果（與舊橋接層的 callIntFunc 相同：出錯回 0）。
func CallInt(L *lua.LState, name string, args ...int) int {
	lArgs := make([]lua.LValue, len(args))
	for i, a := range args {
		lArgs[i] = lua.LNumber(a)
	}
	ret := Call(L, name, lArgs...)
	if ret == nil {
		return 0
	}
	return int(lua.LVAsNumber(ret))
}

// Int 讀取 Lua table 的整數欄位。
func Int(t *lua.LTable, key string) int { return int(lua.LVAsNumber(t.RawGetString(key))) }

// Bool 讀取 Lua table 的布林欄位（只有 true 才算真，與舊橋接層相同）。
func Bool(t *lua.LTable, key string) bool { return t.RawGetString(key) == lua.LTrue }

// SameRandom 以同一個種子分別執行 legacy 與 native，回傳兩者結果與各自之後的下一個亂數；
// 下一個亂數相同代表兩邊消耗的亂數次數一致。
func SameRandom[T any](seed int64, legacy, native func() T) (l, g T, ln, gn int64) {
	rand.Seed(seed)
	l = legacy()
	ln = rand.Int63()
	rand.Seed(seed)
	g = native()
	gn = rand.Int63()
	return
}

// Inputs 以固定種子產生可重現的測試輸入，不干擾被測的全域亂數。
type Inputs struct{ r *rand.Rand }

// NewInputs 建立輸入產生器。
func NewInputs() Inputs { return Inputs{rand.New(rand.NewSource(20261219))} }

// Between 回傳 [lo, hi] 的整數。
func (in Inputs) Between(lo, hi int) int { return lo + in.r.Intn(hi-lo+1) }

// Pick 從清單隨機挑一個。
func (in Inputs) Pick(n int) int { return in.r.Intn(n) }

// Chance 以 1/n 機率回傳 true。
func (in Inputs) Chance(n int) bool { return in.r.Intn(n) == 0 }
