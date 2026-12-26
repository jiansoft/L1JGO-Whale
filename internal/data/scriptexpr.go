package data

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"unicode"
)

// ScriptVars 提供條件運算式需要的玩家狀態。
type ScriptVars interface {
	// ScriptValue 回傳變數值；arg 是括號內的編號，沒有括號的變數為 0。
	ScriptValue(name string, arg int32) int64
}

// scriptVarNames 是可用的變數；值為 true 的要帶編號，例如 item(40308)。
var scriptVarNames = map[string]bool{
	"level": false, "sex": false, "lawful": false, "poly": false, "polymorphed": false, "karma": false, "karma_level": false,
	"royal": false, "knight": false, "elf": false, "wizard": false, "darkelf": false, "dragonknight": false, "illusionist": false,
	"clan_leader": false, "night": false,
	"hometown": false,                         // 居住的村莊編號
	"map":      false, "x": false, "y": false, // 玩家位置
	"status":         true,  // 是否有這個編號的狀態
	"alive":          true,  // 世界上有沒有活著的這種 NPC
	"near":           true,  // 玩家看得到的範圍內有沒有這種 NPC
	"busy":           false, // NPC 休息中（見 NpcScript.Busy）
	"quest":          true,  // 任務步驟
	"item":           true,  // 持有數量（含裝備中）
	"charge":         true,  // 道具剩下的使用次數
	"equipped":       true,  // 是否裝備該道具
	"castle":         true,  // 血盟是否擁有該城堡
	"players_on_map": true,  // 地圖上的玩家數
	"rand":           true,  // 0 ~ n-1 的亂數，每次取值重擲
}

// scriptCond 是編譯後的條件。
type scriptCond func(ScriptVars) int64

// compileScriptCond 編譯條件運算式：支援 && || ! 比較與括號，值為整數或 scriptVarNames 的變數。
func compileScriptCond(src string) (scriptCond, error) {
	p := &condParser{tokens: condTokens(src)}
	cond, err := p.or()
	if err == nil && p.peek() != "" {
		err = fmt.Errorf("多餘的 %q", p.peek())
	}
	if err != nil {
		return nil, fmt.Errorf("條件 %q: %w", src, err)
	}
	return cond, nil
}

// condTokens 切出識別字、數字與運算子。
func condTokens(src string) []string {
	var tokens []string
	isWord := func(c byte) bool { return c == '_' || unicode.IsLetter(rune(c)) || unicode.IsDigit(rune(c)) }
	for i := 0; i < len(src); {
		start := i
		switch {
		case src[i] == ' ':
			i++
			continue
		case isWord(src[i]):
			for i < len(src) && isWord(src[i]) {
				i++
			}
		case i+1 < len(src) && strings.Contains("&& || == != >= <=", src[i:i+2]):
			i += 2
		default:
			i++
		}
		tokens = append(tokens, src[start:i])
	}
	return tokens
}

type condParser struct {
	tokens []string
	pos    int
}

func (p *condParser) peek() string {
	if p.pos < len(p.tokens) {
		return p.tokens[p.pos]
	}
	return ""
}

func (p *condParser) accept(token string) bool {
	if p.peek() != token {
		return false
	}
	p.pos++
	return true
}

func (p *condParser) or() (scriptCond, error) {
	return p.chain("||", p.and, func(a, b scriptCond) scriptCond {
		return func(v ScriptVars) int64 { return boolValue(a(v) != 0 || b(v) != 0) }
	})
}

func (p *condParser) and() (scriptCond, error) {
	return p.chain("&&", p.compare, func(a, b scriptCond) scriptCond {
		return func(v ScriptVars) int64 { return boolValue(a(v) != 0 && b(v) != 0) }
	})
}

func (p *condParser) chain(op string, next func() (scriptCond, error), join func(a, b scriptCond) scriptCond) (scriptCond, error) {
	left, err := next()
	for err == nil && p.accept(op) {
		var right scriptCond
		if right, err = next(); err == nil {
			left = join(left, right)
		}
	}
	return left, err
}

var condCompare = map[string]func(a, b int64) bool{
	"==": func(a, b int64) bool { return a == b },
	"!=": func(a, b int64) bool { return a != b },
	">=": func(a, b int64) bool { return a >= b },
	"<=": func(a, b int64) bool { return a <= b },
	">":  func(a, b int64) bool { return a > b },
	"<":  func(a, b int64) bool { return a < b },
}

func (p *condParser) compare() (scriptCond, error) {
	left, err := p.value()
	if err != nil {
		return nil, err
	}
	test, ok := condCompare[p.peek()]
	if !ok {
		return left, nil
	}
	p.pos++
	right, err := p.value()
	if err != nil {
		return nil, err
	}
	return func(v ScriptVars) int64 { return boolValue(test(left(v), right(v))) }, nil
}

func (p *condParser) value() (scriptCond, error) {
	switch {
	case p.accept("!"):
		inner, err := p.value()
		if err != nil {
			return nil, err
		}
		return func(v ScriptVars) int64 { return boolValue(inner(v) == 0) }, nil
	case p.accept("("):
		inner, err := p.or()
		if err == nil && !p.accept(")") {
			err = errors.New("缺少右括號")
		}
		return inner, err
	case p.accept("-"):
		n, err := p.number()
		return func(ScriptVars) int64 { return -int64(n) }, err
	}
	name := p.peek()
	needArg, known := scriptVarNames[name]
	if !known {
		n, err := p.number()
		return func(ScriptVars) int64 { return int64(n) }, err
	}
	p.pos++
	var arg int32
	if needArg {
		if !p.accept("(") {
			return nil, fmt.Errorf("%s 要帶編號", name)
		}
		var err error
		if arg, err = p.number(); err != nil {
			return nil, err
		}
		if !p.accept(")") {
			return nil, errors.New("缺少右括號")
		}
	}
	return func(v ScriptVars) int64 { return v.ScriptValue(name, arg) }, nil
}

func (p *condParser) number() (int32, error) {
	n, err := strconv.ParseInt(p.peek(), 10, 32)
	if err != nil {
		return 0, fmt.Errorf("不認得 %q", p.peek())
	}
	p.pos++
	return int32(n), nil
}

func boolValue(b bool) int64 {
	if b {
		return 1
	}
	return 0
}
