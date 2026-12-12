package webui

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// iconSource 提供道具圖示：匯出好的 PNG 目錄，或直接讀客戶端資源檔。
type iconSource interface {
	has(id int32) bool
	png(id int32) ([]byte, error)
	spells() []int32 // skill_id-1 → 圖示編號
}

type noIcons struct{}

func (noIcons) has(int32) bool            { return false }
func (noIcons) png(int32) ([]byte, error) { return nil, errNotFound }
func (noIcons) spells() []int32           { return nil }

// dirIcons 讀取 -export-icons 產生的 <inv_gfx>.png，prod 不需要客戶端。
type dirIcons struct {
	dir string
	ids map[int32]bool

	spellIDs []int32
}

// openDirIcons 列出目錄中的圖示；目錄不存在或沒有圖示時回傳 (nil, nil)。
func openDirIcons(dir string) (*dirIcons, error) {
	files, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	d := &dirIcons{dir: dir, ids: map[int32]bool{}}
	for _, f := range files {
		stem, ok := strings.CutSuffix(f.Name(), ".png")
		if !ok {
			continue
		}
		if id, err := strconv.ParseInt(stem, 10, 32); err == nil {
			d.ids[int32(id)] = true
		}
	}
	if len(d.ids) == 0 {
		return nil, nil
	}
	raw, err := os.ReadFile(filepath.Join(dir, spellIconFile))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	d.spellIDs = parseSpellIcons(raw)
	return d, nil
}

func (d *dirIcons) spells() []int32 { return d.spellIDs }

func (d *dirIcons) has(id int32) bool { return d.ids[id] }

func (d *dirIcons) png(id int32) ([]byte, error) {
	if !d.has(id) {
		return nil, errNotFound
	}
	// 檔名由整數組成，不會跳出目錄
	return os.ReadFile(filepath.Join(d.dir, strconv.Itoa(int(id))+".png"))
}

// exportIcons 把客戶端所有道具圖示寫成 PNG；個別損毀的略過並回報數量。
func exportIcons(src *iconStore, dir string) (written, failed int, err error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return 0, 0, err
	}
	table, err := src.spellTable()
	if err != nil {
		return 0, 0, fmt.Errorf("讀取法術圖示對照表: %w", err)
	}
	if table != nil {
		if err := os.WriteFile(filepath.Join(dir, spellIconFile), table, 0o644); err != nil {
			return 0, 0, err
		}
	}
	for id := range src.entries {
		data, err := src.png(id)
		if err != nil {
			failed++
			continue
		}
		if err := os.WriteFile(filepath.Join(dir, strconv.Itoa(int(id))+".png"), data, 0o644); err != nil {
			return written, failed, fmt.Errorf("寫入圖示 %d: %w", id, err)
		}
		written++
	}
	return written, failed, nil
}
