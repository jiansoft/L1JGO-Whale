package handler_test

import (
	"testing"

	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/world"
)

func bookmarkNames(p *world.PlayerInfo) string {
	out := ""
	for _, b := range p.Bookmarks {
		out += b.Name + ","
	}
	return out
}

// 記憶座標視窗：拖曳排序照順序表重排、改名只改存在且不重名的書籤；壞封包整個忽略。
func TestBookmarkSortAndRename(t *testing.T) {
	deps := newFlowDeps(t)
	p, sess := newPlayer(t, deps, 1, "甲")
	p.Bookmarks = []world.Bookmark{{ID: 1, Name: "甲地"}, {ID: 2, Name: "乙地"}, {ID: 3, Name: "丙地"}}
	send := func(values ...any) {
		handler.HandleWindows(sess, request(values...), deps)
	}

	send(byte(0x22), byte(2), byte(0), byte(1), byte(0), byte(0)) // 順序表尾巴多的位元組不影響
	if got := bookmarkNames(p); got != "丙地,甲地,乙地," || !p.Dirty {
		t.Fatalf("排序後=%s dirty=%v", got, p.Dirty)
	}
	for _, bad := range [][]any{
		{byte(0x22), byte(0), byte(0), byte(1)}, // 重複
		{byte(0x22), byte(0), byte(1), byte(9)}, // 超出範圍
		{byte(0x22), byte(0), byte(1)},          // 長度不足
	} {
		send(bad...)
		if got := bookmarkNames(p); got != "丙地,甲地,乙地," {
			t.Fatalf("壞順序表不該動：%s", got)
		}
	}

	send(byte(0x27), int32(4),
		int32(1), "新家", // 改名
		int32(2), "新家", // 與剛改好的重名，略過
		int32(9), "不存在", // 找不到
		int32(3), "") // 空白
	if got := bookmarkNames(p); got != "丙地,新家,乙地," {
		t.Fatalf("改名後=%s", got)
	}
}
