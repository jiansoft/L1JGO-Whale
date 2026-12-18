package webui

import (
	"io"
	"os"
	"path/filepath"
	"testing"
)

// copyGameFiles 把 loadGameData 需要的檔案複製一份，讓測試可以弄壞其中一個。
func copyGameFiles(t *testing.T) string {
	t.Helper()
	dst := t.TempDir()
	copyTree := func(rel string) {
		src := filepath.Join("..", "..", rel)
		err := filepath.WalkDir(src, func(p string, d os.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return err
			}
			r, _ := filepath.Rel(filepath.Join("..", ".."), p)
			out := filepath.Join(dst, r)
			if err := os.MkdirAll(filepath.Dir(out), 0o755); err != nil {
				return err
			}
			in, err := os.Open(p)
			if err != nil {
				return err
			}
			defer in.Close()
			f, err := os.Create(out)
			if err != nil {
				return err
			}
			defer f.Close()
			_, err = io.Copy(f, in)
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	copyTree(filepath.Join("data", "yaml"))
	copyTree(filepath.Join("scripts", "core"))
	if _, err := os.Stat(filepath.Join("..", "..", "data", "text")); err == nil {
		copyTree(filepath.Join("data", "text"))
	}
	return dst
}

// 任何一個圖鑑資料檔壞掉或不見，載入都要回錯誤，不可帶著殘缺的資料啟動。
func TestLoadGameDataFailsOnBrokenFiles(t *testing.T) {
	base := copyGameFiles(t)
	if _, err := loadGameData(base); err != nil {
		t.Fatalf("完整資料應能載入：%v", err)
	}
	files := []string{
		"npc_list.yaml", "drop_list.yaml", "boss_spawn.yaml", "shop_list.yaml",
		"spellbook_level_req.yaml", "skill_icon_override.yaml", "skill_list.yaml", "map_list.yaml",
		"quests.yaml", "weapon_list.yaml", "armor_list.yaml", "etcitem_list.yaml",
	}
	for _, f := range files {
		path := filepath.Join(base, "data", "yaml", f)
		orig, err := os.ReadFile(path)
		if err != nil {
			continue // 這個版本沒有該檔
		}
		for name, content := range map[string][]byte{"壞掉": []byte("::: [ not yaml"), "不見": nil} {
			if content == nil {
				os.Remove(path)
			} else if err := os.WriteFile(path, content, 0o644); err != nil {
				t.Fatal(err)
			}
			if _, err := loadGameData(base); err == nil {
				t.Errorf("%s %s 時載入應回錯誤", f, name)
			}
		}
		if err := os.WriteFile(path, orig, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	// 經驗表（Lua）不見
	lua := filepath.Join(base, "scripts", "core", "tables.lua")
	os.Remove(lua)
	if _, err := loadGameData(base); err == nil {
		t.Error("經驗表不見時載入應回錯誤")
	}
}
