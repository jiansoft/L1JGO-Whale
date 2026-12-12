package webui

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

// iconStore 從遊戲客戶端的 Sprite*.pak 即時解出道具圖示（<inv_gfx>.tbt）。
// 圖檔只存在記憶體，不複製進本專案。
type iconStore struct {
	entries map[int32]pakEntry
	table   *pakEntry // spellicon.idx 的位置
	mu      sync.Mutex
	cache   map[int32][]byte
}

type pakEntry struct {
	pak          string
	offset, size uint32
}

const (
	idxRecordSize = 28        // offset(4) + name(20) + size(4)
	maxIconBytes  = 64 * 1024 // 圖示最大只有幾 KB，超過視為索引損毀
)

// openIconStore 讀取客戶端目錄的 Sprite.idx、Sprite00~15.idx；同名以先讀到的為準。
func openIconStore(clientDir string) (*iconStore, error) {
	s := &iconStore{entries: map[int32]pakEntry{}, cache: map[int32][]byte{}}
	names := []string{"Sprite"}
	for i := range 16 {
		names = append(names, fmt.Sprintf("Sprite%02d", i))
	}
	for _, name := range names {
		raw, err := os.ReadFile(filepath.Join(clientDir, name+".idx"))
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		s.addIndex(filepath.Join(clientDir, name+".pak"), raw)
	}
	if len(s.entries) == 0 {
		return nil, fmt.Errorf("%s 找不到任何道具圖示（Sprite*.idx）", clientDir)
	}
	return s, nil
}

// addIndex 解析索引：uint32 筆數 + 固定長度紀錄。格式不符的索引直接略過。
func (s *iconStore) addIndex(pak string, raw []byte) {
	if len(raw) < 4 || int(binary.LittleEndian.Uint32(raw))*idxRecordSize != len(raw)-4 {
		return
	}
	for rec := raw[4:]; len(rec) >= idxRecordSize; rec = rec[idxRecordSize:] {
		name, _, _ := bytes.Cut(rec[4:24], []byte{0})
		entry := pakEntry{pak, binary.LittleEndian.Uint32(rec), binary.LittleEndian.Uint32(rec[24:])}
		if s.table == nil && strings.EqualFold(string(name), spellIconFile) {
			s.table = &entry
		}
		stem, ok := strings.CutSuffix(strings.ToLower(string(name)), ".tbt")
		if !ok {
			continue
		}
		var id int32
		if _, err := fmt.Sscanf(stem, "%d", &id); err != nil || fmt.Sprint(id) != stem {
			continue
		}
		if _, dup := s.entries[id]; !dup {
			s.entries[id] = entry
		}
	}
}

func (s *iconStore) has(id int32) bool {
	if s == nil {
		return false
	}
	_, ok := s.entries[id]
	return ok
}

// png 回傳指定圖示的 PNG；不存在時回傳 errNotFound。
func (s *iconStore) png(id int32) ([]byte, error) {
	if !s.has(id) {
		return nil, errNotFound
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if data, ok := s.cache[id]; ok {
		return data, nil
	}
	raw, err := readEntry(s.entries[id])
	if err != nil {
		return nil, fmt.Errorf("讀取圖示 %d: %w", id, err)
	}
	img, err := decodeTBT(raw)
	if err != nil {
		return nil, fmt.Errorf("解碼圖示 %d: %w", id, err)
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return nil, err
	}
	s.cache[id] = buf.Bytes()
	return buf.Bytes(), nil
}

func readEntry(e pakEntry) ([]byte, error) {
	if e.size > maxIconBytes {
		return nil, fmt.Errorf("大小異常: %d", e.size)
	}
	f, err := os.Open(e.pak)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	raw := make([]byte, e.size)
	if _, err := io.ReadFull(io.NewSectionReader(f, int64(e.offset), int64(e.size)), raw); err != nil {
		return nil, err
	}
	return raw, nil
}

// spellTable 回傳法術圖示對照表的原始內容；客戶端沒有時回傳 (nil, nil)。
func (s *iconStore) spellTable() ([]byte, error) {
	if s.table == nil {
		return nil, nil
	}
	return readEntry(*s.table)
}

func (s *iconStore) spells() []int32 {
	raw, err := s.spellTable()
	if err != nil {
		return nil
	}
	return parseSpellIcons(raw)
}

var errBadTBT = errors.New("tbt 格式錯誤")

// decodeTBT：x, y, 寬, 高（各 1 byte），之後每列為
// 段數，每段 = 略過的 byte 數（像素×2）、像素數、RGB555 little-endian 像素。
func decodeTBT(b []byte) (*image.NRGBA, error) {
	if len(b) < 4 {
		return nil, errBadTBT
	}
	ox, oy, w, h := int(b[0]), int(b[1]), int(b[2]), int(b[3])
	img := image.NewNRGBA(image.Rect(0, 0, max(32, ox+w), max(32, oy+h)))
	pos := 4
	for row := range h {
		if pos >= len(b) {
			return nil, errBadTBT
		}
		segments := int(b[pos])
		pos++
		x := 0
		for range segments {
			if pos+2 > len(b) {
				return nil, errBadTBT
			}
			x += int(b[pos]) / 2
			count := int(b[pos+1])
			pos += 2
			if pos+count*2 > len(b) || x+count > w {
				return nil, errBadTBT
			}
			for range count {
				v := binary.LittleEndian.Uint16(b[pos:])
				pos += 2
				img.SetNRGBA(ox+x, oy+row, color.NRGBA{expand5(v >> 10), expand5(v >> 5), expand5(v), 0xff})
				x++
			}
		}
	}
	return img, nil
}

// expand5 把 5-bit 色階放大成 8-bit。
func expand5(v uint16) uint8 {
	c := uint8(v & 0x1f)
	return c<<3 | c>>2
}
