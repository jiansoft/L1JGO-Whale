package main

import (
	"fmt"
	"hash/fnv"
	"time"
)

// ============================================================
// 自己練功：人多了以後，村莊附近到處都有人，不用每個人都編隊。一部分人這一陣子自己打，過一陣子再重抽。
// 去地下或很遠的野外時，怪物又多又強，還是整隊去。
// ============================================================

const loneFor = time.Hour // 多久重抽一次

// loner 判斷 name 這一陣子是不是自己練功。照名字與時段算，重新上線也一樣；每個人重抽的時間錯開，才不會一起散隊。
func (c *crew) loner(name string, now time.Time) bool {
	if c.cfg.lone <= 0 {
		return false
	}
	h := fnv.New32a()
	_, _ = h.Write([]byte(name))
	period := int64(loneFor / time.Second)
	turn := (now.Unix() + int64(h.Sum32())%period) / period
	h.Reset()
	_, _ = fmt.Fprint(h, turn, name) // 時段放前面，後面的名字會把它打散；放後面的話只差最後一個字，每次重抽的結果都相關
	return int(h.Sum32()%100) < c.cfg.lone
}
