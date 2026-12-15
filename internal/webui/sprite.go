package webui

// 怪物圖片：從客戶端 Sprite*.pak 的 <gfx>-<動作>.spr 解出一張靜態圖。
//
// .spr 的結構（逆向得來，只實作靜態圖需要的部分）：
//
//	0xFF, 調色盤色數（0 = 256）, 調色盤（每色 RGB555 little-endian）
//	影格數（1 byte），每個影格：x, y, 寬, 高（各 int16）+ 4 bytes + 區塊數（uint16）
//	  + 每區塊 5 bytes：dx, dy（int8）、c、區塊編號（uint16）
//	區塊總數（uint32）、每區塊的位移表（uint32），再一個 uint32，之後是區塊資料
//	區塊資料：x, y, 寬, 高（各 1 byte），每列為「段數，每段 = 略過的 byte 數（像素×2）、像素數、調色盤索引」
//
// 影像被切成一塊塊 24 像素寬的區塊；區塊的位置由紀錄的 dx 與 c 決定（見 layout），
// 不是由 dy。這個規則是拿狼、骷髏、食人妖精、哥布林、騎士等幾個看得出形狀的圖比對出來的。

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
)

const (
	maxSprBytes = 1 << 20 // 單一 .spr 上限；超過視為索引損毀
	spriteStand = 3       // 優先使用的動作：待機
)

var errBadSpr = errors.New("spr 格式錯誤")

type sprPixel struct {
	x, y int
	c    color.NRGBA
}

type sprBlock struct {
	hx, hy int
	dx, dy int // 紀錄裡的格子座標（決定區塊擺放位置）
	pixels []sprPixel
}

// decodeSpr 解出第一個影格的所有區塊。
func decodeSpr(b []byte) ([]sprBlock, error) {
	if len(b) < 3 {
		return nil, errBadSpr
	}
	// 有調色盤的版本以 0xFF 開頭；沒有的版本第一個 byte 就是影格數，像素直接存 RGB555
	var pal []color.NRGBA
	p := 0
	if b[0] == 0xff {
		n := int(b[1])
		if n == 0 {
			n = 256
		}
		p = 2 + n*2
		if len(b) < p+1 {
			return nil, errBadSpr
		}
		pal = make([]color.NRGBA, n)
		for i := range pal {
			pal[i] = rgb555(binary.LittleEndian.Uint16(b[2+i*2:]))
		}
	}
	frames := int(b[p])
	p++
	if frames == 0 {
		return nil, errBadSpr
	}
	type rec struct{ dx, dy, idx int }
	var first []rec
	for f := range frames {
		if len(b) < p+14 {
			return nil, errBadSpr
		}
		count := int(binary.LittleEndian.Uint16(b[p+12:]))
		p += 14
		if len(b) < p+count*5 {
			return nil, errBadSpr
		}
		if f == 0 {
			for i := range count {
				r := b[p+i*5:]
				first = append(first, rec{int(int8(r[0])), int(int8(r[1])), int(binary.LittleEndian.Uint16(r[3:]))})
			}
		}
		p += count * 5
	}
	if len(b) < p+4 {
		return nil, errBadSpr
	}
	total := int(binary.LittleEndian.Uint32(b[p:]))
	p += 4
	if total <= 0 || total > 4096 || len(b) < p+total*4+4 {
		return nil, errBadSpr
	}
	offs := make([]int, total+1)
	for i := range total {
		offs[i] = int(binary.LittleEndian.Uint32(b[p+i*4:]))
	}
	p += total*4 + 4 // 位移表後面多一個意義不明的 uint32
	data := b[p:]
	offs[total] = len(data)

	var blocks []sprBlock
	for _, r := range first {
		if r.idx >= total || offs[r.idx] > offs[r.idx+1] || offs[r.idx+1] > len(data) {
			return nil, errBadSpr
		}
		blk, err := decodeSprBlock(data[offs[r.idx]:offs[r.idx+1]], pal)
		if err != nil {
			return nil, err
		}
		blk.dx, blk.dy = r.dx, r.dy
		blocks = append(blocks, blk)
	}
	return blocks, nil
}

func decodeSprBlock(b []byte, pal []color.NRGBA) (sprBlock, error) {
	if len(b) < 4 {
		return sprBlock{}, errBadSpr
	}
	blk := sprBlock{hx: int(b[0]), hy: int(b[1])}
	rows := int(b[3])
	q := 4
	for row := range rows {
		if q >= len(b) {
			return sprBlock{}, errBadSpr
		}
		segs := int(b[q])
		q++
		x := 0
		for range segs {
			if q+2 > len(b) {
				return sprBlock{}, errBadSpr
			}
			x += int(b[q]) / 2
			count := int(b[q+1])
			q += 2
			size := count
			if pal == nil {
				size = count * 2
			}
			if q+size > len(b) {
				return sprBlock{}, errBadSpr
			}
			for k := range count {
				if pal == nil {
					blk.pixels = append(blk.pixels, sprPixel{blk.hx + x + k, blk.hy + row, rgb555(binary.LittleEndian.Uint16(b[q+k*2:]))})
				} else if idx := int(b[q+k]); idx < len(pal) {
					blk.pixels = append(blk.pixels, sprPixel{blk.hx + x + k, blk.hy + row, pal[idx]})
				}
			}
			x += count
			q += size
		}
	}
	return blk, nil
}

// 拼圖用的格子，大小依內容決定（大型 Boss 可以到上千像素）；比 map 快很多。
const maxCanvasSide = 2048

type canvas struct {
	w, h   int // 格子大小
	ox, oy int // 圖上座標 (0,0) 在格子裡的位置
	px     []color.NRGBA
	set    []bool
	n      int // 已畫的像素數
}

func newCanvas(minX, minY, maxX, maxY int) *canvas {
	w, h := maxX-minX+1, maxY-minY+1
	return &canvas{w: w, h: h, ox: -minX, oy: -minY, px: make([]color.NRGBA, w*h), set: make([]bool, w*h)}
}

// draw 把區塊放在 (dx, dy)。
func (c *canvas) draw(blk sprBlock, dx, dy int) {
	for _, p := range blk.pixels {
		i := (p.y+dy+c.oy)*c.w + p.x + dx + c.ox
		if !c.set[i] {
			c.n++
		}
		c.px[i], c.set[i] = p.c, true
	}
}

// blockOffset 是區塊在整張圖上的位置。紀錄的 c 欄位等於 18 + 4*row，所以不必讀它（它只有 1 byte，大圖會溢位）。
func blockOffset(blk sprBlock) (int, int) {
	row := blk.dx/2 - blk.dy
	if blk.dx < 0 && blk.dx%2 != 0 {
		row--
	}
	return 24 * (blk.dx - row), -12 * row
}

// layout 把所有區塊拼成一張圖。
func layout(blocks []sprBlock) (*canvas, error) {
	minX, minY, maxX, maxY := 1<<30, 1<<30, -1<<30, -1<<30
	for _, blk := range blocks {
		dx, dy := blockOffset(blk)
		for _, p := range blk.pixels {
			minX, minY = min(minX, p.x+dx), min(minY, p.y+dy)
			maxX, maxY = max(maxX, p.x+dx), max(maxY, p.y+dy)
		}
	}
	if maxX < minX || maxX-minX >= maxCanvasSide || maxY-minY >= maxCanvasSide {
		return nil, errBadSpr
	}
	c := newCanvas(minX, minY, maxX, maxY)
	for _, blk := range blocks {
		dx, dy := blockOffset(blk)
		c.draw(blk, dx, dy)
	}
	return c, nil
}

// renderSpr 回傳裁掉空白邊的 PNG。
func renderSpr(b []byte) ([]byte, error) {
	blocks, err := decodeSpr(b)
	if err != nil {
		return nil, err
	}
	cv, err := layout(blocks)
	if err != nil {
		return nil, err
	}
	cv.dropDust(10)
	if cv.n == 0 {
		return nil, errBadSpr
	}
	minX, minY, maxX, maxY := cv.w, cv.h, -1, -1
	for y := range cv.h {
		for x := range cv.w {
			if cv.set[y*cv.w+x] {
				minX, minY, maxX, maxY = min(minX, x), min(minY, y), max(maxX, x), max(maxY, y)
			}
		}
	}
	img := image.NewNRGBA(image.Rect(0, 0, maxX-minX+1, maxY-minY+1))
	for y := minY; y <= maxY; y++ {
		for x := minX; x <= maxX; x++ {
			if i := y*cv.w + x; cv.set[i] {
				img.SetNRGBA(x-minX, y-minY, cv.px[i])
			}
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// ---------- 來源 ----------

// monsterImages 以怪物的 gfx_id 取圖。
type monsterImages interface {
	has(gfx int32) bool
	png(gfx int32) ([]byte, error)
}

type noMonsterImages struct{}

func (noMonsterImages) has(int32) bool            { return false }
func (noMonsterImages) png(int32) ([]byte, error) { return nil, errNotFound }

// spriteStore 直接讀客戶端的 Sprite*.pak。
type spriteStore struct {
	entries map[int64]pakEntry // gfx*1000+動作
	mu      sync.Mutex
	cache   map[int32][]byte // 解不出來的記成 nil
}

func sprKey(gfx int32, action int) int64 { return int64(gfx)*1000 + int64(action) }

func openSpriteStore(clientDir string) (*spriteStore, error) {
	s := &spriteStore{entries: map[int64]pakEntry{}, cache: map[int32][]byte{}}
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
		return nil, fmt.Errorf("%s 找不到任何怪物圖片（Sprite*.idx）", clientDir)
	}
	return s, nil
}

func (s *spriteStore) addIndex(pak string, raw []byte) {
	if len(raw) < 4 || int(binary.LittleEndian.Uint32(raw))*idxRecordSize != len(raw)-4 {
		return
	}
	for rec := raw[4:]; len(rec) >= idxRecordSize; rec = rec[idxRecordSize:] {
		name, _, _ := bytes.Cut(rec[4:24], []byte{0})
		stem, ok := strings.CutSuffix(strings.ToLower(string(name)), ".spr")
		if !ok {
			continue
		}
		g, a, ok := strings.Cut(stem, "-")
		gfx, err1 := strconv.ParseInt(g, 10, 32)
		action, err2 := strconv.Atoi(a)
		if !ok || err1 != nil || err2 != nil || action < 0 || action >= 1000 {
			continue
		}
		if _, dup := s.entries[sprKey(int32(gfx), action)]; !dup {
			s.entries[sprKey(int32(gfx), action)] = pakEntry{pak, binary.LittleEndian.Uint32(rec), binary.LittleEndian.Uint32(rec[24:])}
		}
	}
}

// image 解出怪物的圖；優先「待機」動作，沒有就依序往後找。
func (s *spriteStore) image(gfx int32) []byte {
	s.mu.Lock()
	defer s.mu.Unlock()
	if data, ok := s.cache[gfx]; ok {
		return data
	}
	var data []byte
	for _, action := range append([]int{spriteStand}, 0, 1, 2, 4, 5, 6, 7, 8) {
		e, ok := s.entries[sprKey(gfx, action)]
		if !ok || e.size > maxSprBytes {
			continue
		}
		raw, err := readEntryN(e)
		if err != nil {
			continue
		}
		if out, err := renderSpr(raw); err == nil {
			data = out
			break
		}
	}
	s.cache[gfx] = data
	return data
}

func (s *spriteStore) has(gfx int32) bool { return s != nil && s.image(gfx) != nil }

func (s *spriteStore) png(gfx int32) ([]byte, error) {
	if data := s.image(gfx); data != nil {
		return data, nil
	}
	return nil, errNotFound
}

func readEntryN(e pakEntry) ([]byte, error) {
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

// dirMonsterImages 讀 -export-icons 匯出的 <icons-dir>/monsters/<gfx>.png。
type dirMonsterImages struct {
	dir string
	ids map[int32]bool
}

func openDirMonsterImages(iconsDir string) *dirMonsterImages {
	dir := filepath.Join(iconsDir, monsterImageDir)
	files, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	d := &dirMonsterImages{dir: dir, ids: map[int32]bool{}}
	for _, f := range files {
		if stem, ok := strings.CutSuffix(f.Name(), ".png"); ok {
			if id, err := strconv.ParseInt(stem, 10, 32); err == nil {
				d.ids[int32(id)] = true
			}
		}
	}
	if len(d.ids) == 0 {
		return nil
	}
	return d
}

func (d *dirMonsterImages) has(gfx int32) bool { return d.ids[gfx] }

func (d *dirMonsterImages) png(gfx int32) ([]byte, error) {
	if !d.has(gfx) {
		return nil, errNotFound
	}
	return os.ReadFile(filepath.Join(d.dir, strconv.Itoa(int(gfx))+".png"))
}

const monsterImageDir = "monsters"

// openMonsterImages 優先用匯出好的目錄，其次直接讀客戶端；都沒有就不顯示怪物圖。
func openMonsterImages(logger *slog.Logger, cfg config) (monsterImages, error) {
	if d := openDirMonsterImages(cfg.IconsDir); d != nil {
		logger.Info("怪物圖片已載入", "dir", filepath.Join(cfg.IconsDir, monsterImageDir), "count", len(d.ids))
		return d, nil
	}
	if cfg.ClientDir == "" {
		logger.Warn("沒有怪物圖片：找不到匯出的目錄，也未指定 -client-dir")
		return noMonsterImages{}, nil
	}
	s, err := openSpriteStore(cfg.ClientDir)
	if err != nil {
		return nil, err
	}
	logger.Info("怪物圖片已載入", "client", cfg.ClientDir)
	return s, nil
}

// exportMonsterImages 把圖鑑裡每種怪物的圖寫成 <dir>/monsters/<gfx>.png。
func exportMonsterImages(src *spriteStore, gfxIDs []int32, dir string) (written, missing int, err error) {
	out := filepath.Join(dir, monsterImageDir)
	if err := os.MkdirAll(out, 0o755); err != nil {
		return 0, 0, err
	}
	for _, gfx := range gfxIDs {
		data := src.image(gfx)
		if data == nil {
			missing++
			continue
		}
		if err := os.WriteFile(filepath.Join(out, strconv.Itoa(int(gfx))+".png"), data, 0o644); err != nil {
			return written, missing, err
		}
		written++
	}
	return written, missing, nil
}

func rgb555(v uint16) color.NRGBA {
	return color.NRGBA{expand5(v >> 10), expand5(v >> 5), expand5(v), 0xff}
}

// dropDust 去掉離主體很遠、只有幾個像素的零星碎塊（區塊邊緣的雜點）。
// 距離 3 像素以內的像素算同一塊，所以離得稍遠的武器尖端不會被誤刪。
func (c *canvas) dropDust(minSize int) {
	const reach = 3
	seen := make([]bool, len(c.set))
	var comps [][]int
	for start := range c.set {
		if !c.set[start] || seen[start] {
			continue
		}
		comp := []int{start}
		seen[start] = true
		for i := 0; i < len(comp); i++ {
			cx, cy := comp[i]%c.w, comp[i]/c.w
			for dy := -reach; dy <= reach; dy++ {
				for dx := -reach; dx <= reach; dx++ {
					x, y := cx+dx, cy+dy
					if x < 0 || y < 0 || x >= c.w || y >= c.h {
						continue
					}
					if j := y*c.w + x; c.set[j] && !seen[j] {
						seen[j] = true
						comp = append(comp, j)
					}
				}
			}
		}
		comps = append(comps, comp)
	}
	biggest := 0
	for _, comp := range comps {
		biggest = max(biggest, len(comp))
	}
	if biggest < minSize*2 {
		return // 整張圖都很小（例如小型怪），不要刪
	}
	for _, comp := range comps {
		if len(comp) >= minSize {
			continue
		}
		for _, i := range comp {
			c.set[i] = false
			c.n--
		}
	}
}
