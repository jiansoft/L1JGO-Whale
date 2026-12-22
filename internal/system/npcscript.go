package system

import (
	"context"
	"fmt"
	"strconv"
	"time"

	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/net"
	"github.com/l1jgo/server/internal/world"
	"go.uber.org/zap"
)

const questDone int32 = 255

// closeHtml 關閉對話視窗（Java: L1NpcHtml.HTML_CLOSE）。
var closeHtml = &data.NpcScriptHtml{}

// NpcScriptSystem 執行 npc_scripts.yaml 的動作：製作、任務步驟、對話頁與有條件的傳送。
// 實作 handler.NpcScriptManager 介面。
type NpcScriptSystem struct {
	deps *handler.Deps
}

// NewNpcScriptSystem 建立 NPC 腳本系統。
func NewNpcScriptSystem(deps *handler.Deps) *NpcScriptSystem {
	return &NpcScriptSystem{deps: deps}
}

// scriptRun 是一次執行的對象。
type scriptRun struct {
	s      *NpcScriptSystem
	sess   *net.Session
	player *world.PlayerInfo
	npc    *world.NpcInfo
	action string
}

// RunNpcScript 執行 NPC 動作，沒有符合條件的腳本時回傳 false。
// amount 為 0 是點選對話按鈕；大於 0 是玩家在數量視窗輸入的製作份數。
func (s *NpcScriptSystem) RunNpcScript(sess *net.Session, player *world.PlayerInfo, npc *world.NpcInfo, action string, amount int32) bool {
	script := s.deps.NpcScripts.Find(action, npc.NpcID, player.Level, player.ClassType, player.QuestStep)
	if script == nil {
		return false
	}
	run := &scriptRun{s: s, sess: sess, player: player, npc: npc, action: action}
	if html := run.node(script, amount); html != nil {
		handler.SendHypertextWithData(sess, npc.ID, html.ID, html.Args)
	}
	return true
}

// node 執行一個節點並回傳要顯示的對話頁；nil 代表不改變目前視窗。
// amount 大於 0 時只執行製作，其他動作在開啟數量視窗前已經執行過。
func (r *scriptRun) node(n *data.NpcScript, amount int32) *data.NpcScriptHtml {
	var html *data.NpcScriptHtml
	if n.Make != nil {
		html = r.make(n.Make, amount)
	}
	if amount == 0 {
		if n.Teleport != nil {
			html = r.teleport(n.Teleport)
		}
		if n.SetQuest != nil {
			setQuestStep(r.s.deps, r.player, n.SetQuest.ID, n.SetQuest.Step)
		}
		if n.Html != nil {
			html = n.Html
		}
	}
	return lastHtml(r.nodes(n.Do, amount), html)
}

// nodes 依序執行條件符合的節點，以最後一個對話頁為準。
func (r *scriptRun) nodes(list []data.NpcScript, amount int32) *data.NpcScriptHtml {
	var html *data.NpcScriptHtml
	for i := range list {
		n := &list[i]
		if n.Accepts(r.npc.NpcID, r.player.Level, r.player.ClassType, r.player.QuestStep) {
			html = lastHtml(r.node(n, amount), html)
		}
	}
	return html
}

func lastHtml(last, previous *data.NpcScriptHtml) *data.NpcScriptHtml {
	if last != nil {
		return last
	}
	return previous
}

func (r *scriptRun) make(m *data.NpcScriptMake, amount int32) *data.NpcScriptHtml {
	if amount == 0 {
		if sets := materialSets(r.player.Inv, m.Materials); sets > 1 && m.AmountInputable {
			handler.SendInputAmount(r.sess, r.npc.ID, sets, r.action)
			r.player.PendingCraftAction = r.action
			return nil
		}
		amount = 1
	}
	next := m.Fail
	if r.exchange(m, amount) {
		next = m.Succeed
	}
	return lastHtml(r.nodes(next, 0), closeHtml)
}

// exchange 用材料換道具；材料、背包格數或負重不足時不動任何道具並回傳 false。
func (r *scriptRun) exchange(m *data.NpcScriptMake, amount int32) bool {
	deps, inv := r.s.deps, r.player.Inv
	enough := true
	for _, mat := range m.Materials {
		short := int64(mat.Amount)*int64(amount) - int64(countUnequippedByID(inv, mat.ItemID))
		if short > 0 {
			handler.SendServerMessageArgs(r.sess, 337, fmt.Sprintf("%s(%d)", itemName(deps, mat.ItemID), short))
			enough = false
		}
	}
	if !enough || !hasRoomFor(deps, r.sess, r.player, m.Items, amount) {
		return false
	}
	for _, mat := range m.Materials {
		consumeUnequipped(r.sess, r.player, mat.ItemID, mat.Amount*amount)
	}
	for _, it := range m.Items {
		count := it.Amount * amount
		if count <= 0 { // 只收材料的傳送用數量 0 表示不給道具
			continue
		}
		if _, ok := deps.ItemCreate.GiveItem(r.sess, r.player, it.ItemID, count); ok {
			handler.SendServerMessageArgs(r.sess, 143, r.npc.Name, countedName(itemName(deps, it.ItemID), count))
		}
	}
	r.player.Dirty = true
	handler.SendWeightUpdate(r.sess, r.player)
	return true
}

func (r *scriptRun) teleport(t *data.NpcScriptTeleport) *data.NpcScriptHtml {
	if t.Price > 0 {
		if countUnequippedByID(r.player.Inv, world.AdenaItemID) < t.Price {
			handler.SendServerMessageArgs(r.sess, 337, "$4") // 金幣不足
			return closeHtml
		}
		consumeUnequipped(r.sess, r.player, world.AdenaItemID, t.Price)
	}
	handler.TeleportPlayer(r.sess, r.player, t.X, t.Y, t.MapID, t.Heading, r.s.deps)
	return nil
}

// setQuestStep 推進任務步驟並立即寫入資料庫。步驟只進不退，避免重送舊的對話動作重跑已完成的任務。
func setQuestStep(deps *handler.Deps, player *world.PlayerInfo, questID, step int32) {
	if step <= player.QuestStep(questID) {
		return
	}
	player.SetQuestStep(questID, step)
	player.Dirty = true
	if deps.QuestRepo == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := deps.QuestRepo.SetStep(ctx, player.CharID, questID, step); err != nil {
		deps.Log.Error("任務步驟寫入失敗", zap.Int32("charID", player.CharID),
			zap.Int32("questID", questID), zap.Int32("step", step), zap.Error(err))
	}
}

// materialSets 計算未裝備的材料夠做幾份。
func materialSets(inv *world.Inventory, materials []data.NpcScriptItem) int32 {
	craft := make([]data.CraftMaterial, len(materials))
	for i, m := range materials {
		craft[i] = data.CraftMaterial{ItemID: m.ItemID, Amount: m.Amount}
	}
	return countMaterialSets(inv, craft)
}

// hasRoomFor 檢查背包能不能放下 sets 份道具；放不下時送出原因。
func hasRoomFor(deps *handler.Deps, sess *net.Session, player *world.PlayerInfo, items []data.NpcScriptItem, sets int32) bool {
	var slots, weight int64
	for _, it := range items {
		info := deps.Items.Get(it.ItemID)
		if info == nil {
			deps.Log.Warn("要給予的道具不存在", zap.Int32("itemID", it.ItemID))
			return false
		}
		count := int64(it.Amount) * int64(sets)
		if !player.Inv.StackFits(it.ItemID, count) {
			sendStackLimit(sess)
			return false
		}
		switch {
		case !info.Stackable && it.ItemID != world.AdenaItemID:
			slots += count
		case count > 0 && player.Inv.FindByItemID(it.ItemID) == nil:
			slots++
		}
		weight += int64(info.Weight) * count
	}
	if int64(player.Inv.Size())+slots > int64(world.MaxInventorySize) {
		handler.SendServerMessage(sess, 263)
		return false
	}
	if player.Inv.IsOverWeight(weight, world.PlayerMaxWeight(player)) {
		handler.SendServerMessage(sess, 82)
		return false
	}
	return true
}

// consumeUnequipped 從未裝備的道具扣除數量，可跨多個堆疊；呼叫前要先確認數量足夠。
func consumeUnequipped(sess *net.Session, player *world.PlayerInfo, itemID, count int32) {
	for count > 0 {
		slot := cheapestUnequipped(player.Inv, itemID)
		if slot == nil {
			return
		}
		take := min(count, slot.Count)
		if player.Inv.RemoveItem(slot.ObjectID, take) {
			handler.SendRemoveInventoryItem(sess, slot.ObjectID)
		} else {
			handler.SendItemCountUpdate(sess, slot)
		}
		count -= take
	}
	player.Dirty = true
}

// cheapestUnequipped 選出最不值錢的一件：先挑未封印的，再挑強化值最低的（Java: L1Inventory.consumeItem）。
func cheapestUnequipped(inv *world.Inventory, itemID int32) *world.InvItem {
	cost := func(it *world.InvItem) int {
		c := int(it.EnchantLvl)
		if it.Bless >= 128 {
			c += 1000
		}
		return c
	}
	var best *world.InvItem
	for _, it := range inv.Items {
		if it.ItemID == itemID && !it.Equipped && (best == nil || cost(it) < cost(best)) {
			best = it
		}
	}
	return best
}

func itemName(deps *handler.Deps, itemID int32) string {
	if info := deps.Items.Get(itemID); info != nil {
		return info.Name
	}
	return "item#" + strconv.Itoa(int(itemID))
}

func countedName(name string, count int32) string {
	if count > 1 {
		return fmt.Sprintf("%s (%d)", name, count)
	}
	return name
}
