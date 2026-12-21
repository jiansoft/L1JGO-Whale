// Package datatest 讓測試共用解析好的遊戲資料表。
//
// 解析 YAML 占 handler、system 測試約六成的 CPU 時間（-race 下更明顯），所以每個資料表整個測試程序只解析一次。
// 代價是所有測試拿到同一份資料：需要改表內容的測試必須自行還原，或改用 data.LoadXxx 載入私有的一份。
// 使用本套件的測試套件要在 TestMain 呼叫 Verify 抓出沒還原的修改。
package datatest

import (
	"errors"
	"fmt"
	"path/filepath"
	"reflect"
	"runtime"
	"sync"

	"github.com/l1jgo/server/internal/data"
)

var (
	mu     sync.Mutex
	checks []func() error
)

// yamlPath 以本檔位置推算 data/yaml 的路徑，讓任何套件目錄下的測試都找得到。
func yamlPath(name string) string {
	_, file, _, _ := runtime.Caller(0)
	return filepath.Join(filepath.Dir(file), "..", "..", "..", "data", "yaml", name)
}

// shared 包裝 load：第一次呼叫才載入，並登記一個供 Verify 使用的比對檢查。
func shared[T any](name string, load func() (T, error)) func() (T, error) {
	return sync.OnceValues(func() (T, error) {
		v, err := load()
		if err == nil {
			mu.Lock()
			defer mu.Unlock()
			checks = append(checks, unchanged(name, v, load))
		}
		return v, err
	})
}

// unchanged 回傳一個檢查：重新載入一份，確認共用的 v 仍與原始資料相同。
func unchanged[T any](name string, v T, load func() (T, error)) func() error {
	return func() error {
		fresh, err := load()
		if err != nil {
			return fmt.Errorf("重新載入 %s: %w", name, err)
		}
		if !reflect.DeepEqual(v, fresh) {
			return fmt.Errorf("共用資料表 %s 被測試修改後沒有還原", name)
		}
		return nil
	}
}

// Verify 檢查所有已載入的共用資料表都沒有被測試改過。
func Verify() error {
	mu.Lock()
	defer mu.Unlock()
	var errs []error
	for _, check := range checks {
		errs = append(errs, check())
	}
	return errors.Join(errs...)
}

// Items 回傳共用的武器、防具、道具表。
var Items = shared("items", func() (*data.ItemTable, error) {
	return data.LoadItemTable(yamlPath("weapon_list.yaml"), yamlPath("armor_list.yaml"), yamlPath("etcitem_list.yaml"))
})

// Npcs 回傳共用的 NPC 表。
var Npcs = shared("npcs", func() (*data.NpcTable, error) {
	return data.LoadNpcTable(yamlPath("npc_list.yaml"))
})

// Skills 回傳共用的技能表。
var Skills = shared("skills", func() (*data.SkillTable, error) {
	return data.LoadSkillTable(yamlPath("skill_list.yaml"))
})

// Sprs 回傳共用的 sprite 動作表。
var Sprs = shared("sprs", func() (*data.SprTable, error) {
	return data.LoadSprTable(yamlPath("spr_action.yaml"))
})

// Polymorphs 回傳共用的變身表。
var Polymorphs = shared("polymorphs", func() (*data.PolymorphTable, error) {
	return data.LoadPolymorphTable(yamlPath("polymorph_list.yaml"))
})
