package system

import (
	"github.com/l1jgo/server/internal/parallel"
	"github.com/l1jgo/server/internal/world"
)

// sieveShare 是一份看幾隻 NPC。
const sieveShare = 2048

// sieve 從全世界幾萬隻 NPC 裡挑出這一圈需要處理的，由幾個核心一起看。大部分的 NPC 站在原地什麼事都沒有。
type sieve struct {
	parts [][]*world.NpcInfo // 每一份各自的結果；重複使用才不用一直配置記憶體
	found []*world.NpcInfo
}

// pick 回傳 list 裡 busy 的 NPC，順序不變；內容到下一次呼叫為止有效。
// busy 會同時在好幾個 goroutine 執行，只可以讀。處理前面的 NPC 時，後面的可能已經被移走，呼叫的人要自己確認。
func (s *sieve) pick(list []*world.NpcInfo, busy func(*world.NpcInfo) bool) []*world.NpcInfo {
	for len(s.parts)*sieveShare < len(list) {
		s.parts = append(s.parts, nil)
	}
	parts := parallel.Do(len(list), sieveShare, func(_, part, from, to int) {
		found := s.parts[part][:0]
		for _, npc := range list[from:to] {
			if busy(npc) {
				found = append(found, npc)
			}
		}
		s.parts[part] = found
	})
	s.found = s.found[:0]
	for _, found := range s.parts[:parts] {
		s.found = append(s.found, found...)
	}
	return s.found
}
