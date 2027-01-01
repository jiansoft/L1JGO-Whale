package world

import (
	"testing"
	"unsafe"
)

// 幾千人、幾萬隻 NPC 每一圈都要讀的欄位要擠在最前面幾條快取線裡，
// 分散開來時，主迴圈大部分的時間都在等記憶體。
func TestHotFieldsShareCacheLines(t *testing.T) {
	const line = 64
	var p PlayerInfo
	if end := unsafe.Offsetof(p.Known) + unsafe.Sizeof(p.Known); end > line {
		t.Errorf("找附近的人要讀的欄位到第 %d 位元組，要在 %d 以內", end, line)
	}
	var n NpcInfo
	if end := unsafe.Offsetof(n.Impl) + unsafe.Sizeof(n.Impl); end > line {
		t.Errorf("找附近的 NPC 要讀的欄位到第 %d 位元組，要在 %d 以內", end, line)
	}
	if end := unsafe.Offsetof(n.PickupID) + unsafe.Sizeof(n.PickupID); end > 2*line {
		t.Errorf("判斷 NPC 有沒有事做要讀的欄位到第 %d 位元組，要在 %d 以內", end, 2*line)
	}
}

// 數量最多的幾個結構不可以悄悄變大：Go 照固定的級距配置記憶體，超過一級就每一個都多佔一截。
// 加欄位後超過時，先把小的欄位補進空洞；真的放不下再調高這裡的數字。
func TestCommonStructsStaySmall(t *testing.T) {
	for _, s := range []struct {
		name      string
		size, top uintptr
	}{
		{"InvItem", unsafe.Sizeof(InvItem{}), 128},
		{"NpcInfo", unsafe.Sizeof(NpcInfo{}), 768},
		{"PlayerInfo", unsafe.Sizeof(PlayerInfo{}), 2048},
	} {
		if s.size > s.top {
			t.Errorf("%s 是 %d 位元組，不可以超過 %d", s.name, s.size, s.top)
		}
	}
}
