package system

import (
	"context"
	"fmt"
	"time"

	"github.com/l1jgo/server/internal/persist"
	"github.com/l1jgo/server/internal/world"
	"go.uber.org/zap"
)

// l1j-tw 的屠龍副本只存在記憶體，重啟就消失；這裡改成把開著的門存進資料庫，
// 重啟後在原地重新開門，從還沒打倒的階段繼續。

const (
	valleySlot        = int16(len(dragonLairs) * lairsPerDragon) // 巨龍谷入口接在所有副本後面
	dragonTick        = 200 * time.Millisecond
	dragonSaveTimeout = 2 * time.Second
)

// dragonStore 保存開著的門；由 persist.DragonRepo 實作。
type dragonStore interface {
	LoadAll(ctx context.Context) ([]persist.DragonPortal, error)
	Save(ctx context.Context, p persist.DragonPortal) error
	Delete(ctx context.Context, slot int16) error
}

// Load 重新開啟重啟前還沒關閉的門，之後的變化都寫進 store。
func (s *DragonSlayerSystem) Load(ctx context.Context, store dragonStore) error {
	portals, err := store.LoadAll(ctx)
	if err != nil {
		return err
	}
	s.store = store
	for _, p := range portals {
		life := int(p.ExpiresAt.Sub(s.now()) / dragonTick)
		if life <= 0 || !s.restore(p, life) {
			s.forget(p.Slot)
		}
	}
	return nil
}

// restore 重新開啟一個門，回報是否成功。
// 裡面的人登入時會回到威頓村，所以還沒打倒的階段要從頭開始，也要重新開放入場。
func (s *DragonSlayerSystem) restore(p persist.DragonPortal, life int) bool {
	if p.Slot == valleySlot {
		s.valley, s.valleyTicks = s.spawn(valleyPortalNpc, p.X, p.Y, p.MapID, p.Heading), life
		return s.valley != nil
	}
	if p.Slot < 0 || p.Slot > valleySlot || p.Stage < 0 {
		return false
	}
	lair := &dragonLairs[p.Slot/lairsPerDragon]
	if int(p.Stage) >= len(lair.dragons) {
		return false
	}
	portal := s.spawn(lair.portalNpc, p.X, p.Y, p.MapID, p.Heading)
	if portal == nil {
		return false
	}
	s.runs[p.Slot] = &dragonRun{lair: lair, slot: int(p.Slot), portal: portal, life: life, stage: int(p.Stage)}
	s.deps.Log.Info(fmt.Sprintf("重新開啟龍之門扉  副本=%s  編號=%d  已打倒階段=%d", lair.name, p.Slot, p.Stage))
	return true
}

// remember 把開著的門寫進資料庫。
func (s *DragonSlayerSystem) remember(slot int16, stage int, portal *world.NpcInfo, life int) {
	if s.store == nil || portal == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), dragonSaveTimeout)
	defer cancel()
	err := s.store.Save(ctx, persist.DragonPortal{
		Slot: slot, Stage: int16(stage), X: portal.X, Y: portal.Y, MapID: portal.MapID, Heading: portal.Heading,
		ExpiresAt: s.now().Add(time.Duration(life) * dragonTick),
	})
	if err != nil {
		s.deps.Log.Error("儲存屠龍副本進度失敗", zap.Int16("slot", slot), zap.Error(err))
	}
}

// forget 移除已關閉的門。
func (s *DragonSlayerSystem) forget(slot int16) {
	if s.store == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), dragonSaveTimeout)
	defer cancel()
	if err := s.store.Delete(ctx, slot); err != nil {
		s.deps.Log.Error("清除屠龍副本進度失敗", zap.Int16("slot", slot), zap.Error(err))
	}
}
