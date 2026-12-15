package webui

import (
	"bytes"
	"encoding/binary"
	"image/png"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// buildSpr 組一個最小的 .spr：2 色調色盤、1 個影格、每個區塊一列。
// blocks 的每個元素是 {dx, x, y, 略過, 像素...}（c 固定 18）；略過的單位是「像素×2」。
func buildSpr(blocks ...[]byte) []byte {
	var b bytes.Buffer
	b.Write([]byte{0xff, 2})
	_ = binary.Write(&b, binary.LittleEndian, []uint16{0x7c00, 0x001f}) // 紅、藍
	b.WriteByte(1)                                                      // 影格數
	_ = binary.Write(&b, binary.LittleEndian, []int16{0, 0, 24, 24})
	b.Write([]byte{0, 0, 0, 0})
	_ = binary.Write(&b, binary.LittleEndian, uint16(len(blocks)))
	for i := range blocks {
		b.Write([]byte{blocks[i][0], 0, 18}) // dx, dy, c
		_ = binary.Write(&b, binary.LittleEndian, uint16(i))
	}
	_ = binary.Write(&b, binary.LittleEndian, uint32(len(blocks)))
	var data bytes.Buffer
	for _, blk := range blocks {
		_ = binary.Write(&b, binary.LittleEndian, uint32(data.Len()))
		x, y, skip, px := blk[1], blk[2], blk[3], blk[4:]
		data.Write([]byte{x, y, byte(len(px)), 1, 1, skip, byte(len(px))})
		data.Write(px)
	}
	_ = binary.Write(&b, binary.LittleEndian, uint32(data.Len()))
	b.Write(data.Bytes())
	return b.Bytes()
}

func TestRenderSpr(t *testing.T) {
	// 區塊 1 的 dx 比區塊 0 大 1，所以往右 24 像素
	spr := buildSpr([]byte{0, 2, 0, 4, 0, 1}, []byte{1, 0, 0, 0, 1, 1})
	data, err := renderSpr(spr)
	if err != nil {
		t.Fatal(err)
	}
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	// 區塊 0：x = 2 + 4/2 = 4、4+1；區塊 1：x = 24 + 0；裁掉空白後最左邊是 x=4
	if b := img.Bounds(); b.Dx() != 24+2-4 || b.Dy() != 1 {
		t.Fatalf("裁切後尺寸 %v", b)
	}
	if r, _, bl, a := img.At(0, 0).RGBA(); r>>8 != 0xff || bl != 0 || a == 0 {
		t.Fatalf("第一個像素應是紅色 r=%x b=%x a=%x", r, bl, a)
	}
	if _, _, bl, _ := img.At(1, 0).RGBA(); bl>>8 != 0xff {
		t.Fatal("第二個像素應是藍色")
	}
}

func TestDecodeSprRejectsBadInput(t *testing.T) {
	good := buildSpr([]byte{0, 0, 0, 0, 0})
	for name, in := range map[string][]byte{
		"空":     nil,
		"沒有調色盤": {1, 2, 3},
		"截斷":    good[:len(good)-3],
		"影格數為零": append(append([]byte{}, good[:6]...), append([]byte{0}, good[7:]...)...),
	} {
		if _, err := renderSpr(in); err == nil {
			t.Errorf("%s：應回報格式錯誤", name)
		}
	}
	// 區塊編號超出範圍
	bad := append([]byte{}, good...)
	bad[7+14+3] = 9
	if _, err := renderSpr(bad); err == nil {
		t.Error("區塊編號超出範圍應回報錯誤")
	}
	// 調色盤索引超出時略過該像素；整張都沒有像素就是錯誤
	if _, err := renderSpr(buildSpr([]byte{0, 0, 0, 0, 9})); err == nil {
		t.Error("沒有任何有效像素應回報錯誤")
	}
}

func TestSpriteStoreAndExport(t *testing.T) {
	dir := t.TempDir()
	spr := buildSpr([]byte{0, 0, 0, 0, 0})
	// 索引：筆數 + 每筆 offset(4) + 名稱(20) + 大小(4)
	var idx bytes.Buffer
	_ = binary.Write(&idx, binary.LittleEndian, uint32(3))
	var pak bytes.Buffer
	add := func(name string, content []byte) {
		rec := make([]byte, idxRecordSize)
		binary.LittleEndian.PutUint32(rec, uint32(pak.Len()))
		copy(rec[4:24], name)
		binary.LittleEndian.PutUint32(rec[24:], uint32(len(content)))
		idx.Write(rec)
		pak.Write(content)
	}
	add("77-3.SPR", spr) // 動作編號與副檔名大小寫都要接受
	add("78-0.spr", []byte("壞掉的檔案"))
	add("79.png", []byte("不是 spr"))
	if err := os.WriteFile(filepath.Join(dir, "Sprite.idx"), idx.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "Sprite.pak"), pak.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}

	store, err := openSpriteStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	if !store.has(77) || store.has(78) || store.has(79) || store.has(1) {
		t.Fatal("只有 gfx 77 解得出來")
	}
	if _, err := store.png(78); err == nil {
		t.Fatal("壞檔不應有圖")
	}
	if _, err := openSpriteStore(t.TempDir()); err == nil {
		t.Fatal("沒有索引應回報錯誤")
	}

	out := t.TempDir()
	written, missing, err := exportMonsterImages(store, []int32{77, 78, 1}, out)
	if err != nil || written != 1 || missing != 2 {
		t.Fatalf("written=%d missing=%d err=%v", written, missing, err)
	}
	d := openDirMonsterImages(out)
	if d == nil || !d.has(77) || d.has(78) {
		t.Fatalf("匯出的目錄要能再讀回來 %+v", d)
	}
	if data, err := d.png(77); err != nil || !bytes.HasPrefix(data, []byte("\x89PNG")) {
		t.Fatalf("err=%v", err)
	}
	if _, err := d.png(5); err == nil {
		t.Fatal("不存在的圖要回報找不到")
	}
	if openDirMonsterImages(t.TempDir()) != nil {
		t.Fatal("空目錄不是圖片來源")
	}
}

func TestMonsterImageRoute(t *testing.T) {
	a := newAddApp(t, nil)
	get := func(path string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		a.routes().ServeHTTP(w, httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8080"+path, nil))
		return w
	}
	if w := get("/mimg/77.png"); w.Code != http.StatusNotFound {
		t.Fatalf("沒有圖片來源時應 404，code=%d", w.Code)
	}
	if w := get("/mimg/abc"); w.Code != http.StatusNotFound {
		t.Fatalf("code=%d", w.Code)
	}

	dir := t.TempDir()
	sub := filepath.Join(dir, monsterImageDir)
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sub, "77.png"), []byte("\x89PNG-fake"), 0o644); err != nil {
		t.Fatal(err)
	}
	imgs, err := openMonsterImages(slog.New(slog.DiscardHandler), config{IconsDir: dir})
	if err != nil {
		t.Fatal(err)
	}
	a.monsterImgs = imgs
	w := get("/mimg/77.png")
	if w.Code != 200 || w.Header().Get("Content-Type") != "image/png" || !strings.HasPrefix(w.Body.String(), "\x89PNG") {
		t.Fatalf("code=%d type=%s", w.Code, w.Header().Get("Content-Type"))
	}
	if _, err := openMonsterImages(slog.New(slog.DiscardHandler), config{IconsDir: t.TempDir()}); err != nil {
		t.Fatalf("沒有任何來源只是不顯示圖片 err=%v", err)
	}
	if _, err := openMonsterImages(slog.New(slog.DiscardHandler), config{IconsDir: t.TempDir(), ClientDir: t.TempDir()}); err == nil {
		t.Fatal("客戶端目錄沒有索引應回報錯誤")
	}
}

func TestRenderSprDropsDust(t *testing.T) {
	body := append([]byte{0, 0, 0, 0}, bytes.Repeat([]byte{0}, 20)...)
	dust := []byte{3, 0, 0, 0, 1}
	data, err := renderSpr(buildSpr(body, dust))
	if err != nil {
		t.Fatal(err)
	}
	if cfg, err := png.DecodeConfig(bytes.NewReader(data)); err != nil || cfg.Width != 20 {
		t.Fatalf("離主體很遠的零星像素應被去掉 cfg=%+v err=%v", cfg, err)
	}
	// 整張圖本來就很小時不能刪光
	data, err = renderSpr(buildSpr([]byte{0, 0, 0, 0, 0, 1, 0}, []byte{3, 0, 0, 0, 1}))
	if err != nil {
		t.Fatal(err)
	}
	if cfg, err := png.DecodeConfig(bytes.NewReader(data)); err != nil || cfg.Width < 24 {
		t.Fatalf("小圖要保留 cfg=%+v err=%v", cfg, err)
	}
}

// 沒有調色盤的版本：第一個 byte 是影格數，像素直接存 RGB555。
func TestDecodeSprWithoutPalette(t *testing.T) {
	var b bytes.Buffer
	b.WriteByte(1) // 影格數
	_ = binary.Write(&b, binary.LittleEndian, []int16{0, 0, 24, 24})
	b.Write([]byte{0, 0, 0, 0})
	_ = binary.Write(&b, binary.LittleEndian, uint16(1))
	b.Write([]byte{0, 0, 18})
	_ = binary.Write(&b, binary.LittleEndian, uint16(0))
	_ = binary.Write(&b, binary.LittleEndian, uint32(1))
	_ = binary.Write(&b, binary.LittleEndian, uint32(0))
	_ = binary.Write(&b, binary.LittleEndian, uint32(0))
	// 區塊：x,y,寬,高；1 列 1 段，略過 0、2 個像素（紅、綠）
	blk := []byte{0, 0, 2, 1, 1, 0, 2, 0x00, 0x7c, 0xe0, 0x03}
	b.Write(blk)
	blocks, err := decodeSpr(b.Bytes())
	if err != nil || len(blocks) != 1 || len(blocks[0].pixels) != 2 {
		t.Fatalf("blocks=%+v err=%v", blocks, err)
	}
	if p := blocks[0].pixels; p[0].c.R != 0xff || p[1].c.G != 0xff {
		t.Fatalf("像素顏色不對 %+v", p)
	}
}
