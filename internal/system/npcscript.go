package system

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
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
	deps      *handler.Deps
	busyUntil map[int32]time.Time // 各 NPC 休息到什麼時候
}

// NewNpcScriptSystem 建立 NPC 腳本系統。
func NewNpcScriptSystem(deps *handler.Deps) *NpcScriptSystem {
	return &NpcScriptSystem{deps: deps, busyUntil: make(map[int32]time.Time)}
}

// scriptRun 是一次執行的對象。
type scriptRun struct {
	s      *NpcScriptSystem
	sess   *net.Session
	player *world.PlayerInfo
	npc    *world.NpcInfo // 使用道具觸發時為 nil
	item   *world.InvItem // 正在使用的道具，由 NPC 觸發時為 nil
	target *world.InvItem // 玩家選擇要對它使用的道具
	action string

	fold    bool // 比對動作名稱時忽略大小寫
	acted   bool // 已執行過任何效果
	aborted bool // take 或 give 做不到，後面的步驟都不執行
}

// RunNpcScript 執行 NPC 動作，沒有符合條件的腳本時回傳 false。
// amount 為 0 是點選對話按鈕；大於 0 是玩家在數量視窗輸入的製作份數。
func (s *NpcScriptSystem) RunNpcScript(sess *net.Session, player *world.PlayerInfo, npc *world.NpcInfo, action string, amount int32) bool {
	run := &scriptRun{s: s, sess: sess, player: player, npc: npc, action: action}
	if script := s.deps.NpcScripts.Find(action, npc.NpcID, run); script != nil {
		run.show(run.node(script, amount))
		return true
	}
	script := s.deps.NpcScripts.ForNpc(npc.NpcID)
	if script == nil || amount > 0 {
		return false
	}
	// 同一個 NPC 可能同時有 "A" 與 "a"，先找大小寫相同的，沒有才忽略大小寫（Java: equalsIgnoreCase）。
	for _, fold := range []bool{false, true} {
		run.fold = fold
		if !run.accepts(script) {
			continue
		}
		if html := run.node(script, 0); run.acted {
			run.show(html)
			return true
		}
	}
	return false
}

// TalkNpcScript 依玩家狀態決定點擊 NPC 時的對話頁，沒有適用的對話時回傳 false。
func (s *NpcScriptSystem) TalkNpcScript(sess *net.Session, player *world.PlayerInfo, npc *world.NpcInfo) bool {
	script := s.deps.NpcScripts.Talk(npc.NpcID)
	run := &scriptRun{s: s, sess: sess, player: player, npc: npc}
	if script == nil || !run.accepts(script) {
		return false
	}
	html := run.node(script, 0)
	run.show(html)
	return html != nil
}

// show 顯示對話頁；nil 代表不改變目前視窗。
func (r *scriptRun) show(html *data.NpcScriptHtml) {
	if html != nil {
		id, args := r.page(html)
		handler.SendHypertextWithData(r.sess, r.objID(), id, args)
	}
}

// objID 是對話視窗的主人：NPC，或使用道具的玩家自己。
func (r *scriptRun) objID() int32 {
	if r.npc != nil {
		return r.npc.ID
	}
	return r.player.CharID
}

func (r *scriptRun) npcID() int32 {
	if r.npc != nil {
		return r.npc.NpcID
	}
	return 0
}

// accepts 檢查節點的動作名稱與條件。
func (r *scriptRun) accepts(n *data.NpcScript) bool {
	return r.named(n) && n.Accepts(r.npcID(), r)
}

func (r *scriptRun) named(n *data.NpcScript) bool {
	if n.Name == "" && len(n.Names) == 0 {
		return true
	}
	same := func(name string) bool { return name == r.action || r.fold && strings.EqualFold(name, r.action) }
	return n.Name != "" && same(n.Name) || slices.ContainsFunc(n.Names, same)
}

// busy 檢查 NPC 是否還在休息（Java: TeleportDelyTimer）。
func (s *NpcScriptSystem) busy(npcID int32) bool {
	return time.Now().Before(s.busyUntil[npcID])
}

// node 執行一個節點並回傳要顯示的對話頁；nil 代表不改變目前視窗。
// amount 大於 0 時只執行製作，其他動作在開啟數量視窗前已經執行過。
func (r *scriptRun) node(n *data.NpcScript, amount int32) *data.NpcScriptHtml {
	r.acted = r.acted || n.Acts()
	var html *data.NpcScriptHtml
	if amount == 0 && !(r.partyTeleport(n.Party) && r.pay(n) && r.special(n.Special)) {
		r.aborted = true
		return closeHtml
	}
	if n.Make != nil {
		html = r.make(n.Make, amount)
	}
	if amount == 0 {
		r.apply(n)
		if n.Busy > 0 {
			r.s.busyUntil[r.npcID()] = time.Now().Add(time.Duration(n.Busy) * time.Second)
		}
		if n.Teleport != nil {
			html = r.teleport(n.Teleport)
		}
		if n.SetQuest != nil {
			r.setQuest(n.SetQuest)
		}
		if n.Html != nil {
			html = n.Html
		}
	}
	html = lastHtml(r.nodes(n.First, amount, true), html)
	return lastHtml(r.nodes(n.Do, amount, false), html)
}

// nodes 依序執行條件符合的節點，以最後一個對話頁為準；firstOnly 只執行第一個符合的。
func (r *scriptRun) nodes(list []data.NpcScript, amount int32, firstOnly bool) *data.NpcScriptHtml {
	var html *data.NpcScriptHtml
	for i := range list {
		if r.aborted {
			break
		}
		if n := &list[i]; r.accepts(n) {
			html = lastHtml(r.node(n, amount), html)
			if firstOnly {
				break
			}
		}
	}
	return html
}

// pay 收走並給予節點指定的道具，任一項做不到就什麼都不動並回傳 false。
func (r *scriptRun) pay(n *data.NpcScript) bool {
	give := slices.Clone(n.Give)
	for _, it := range n.Refill {
		if short := it.Amount - countHeld(r.player.Inv, it.ItemID); short > 0 {
			give = append(give, data.NpcScriptItem{ItemID: it.ItemID, Amount: short})
		}
	}
	if len(n.Take) == 0 && len(give) == 0 && n.Pet == nil {
		return true
	}
	if n.Pet != nil && !hasRoomFor(r.s.deps, r.sess, r.player, []data.NpcScriptItem{{ItemID: petCollarNormal, Amount: 1}}, 1) {
		return false
	}
	return r.exchange(&data.NpcScriptMake{Items: give, Materials: n.Take}, 1)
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
			handler.SendInputAmount(r.sess, r.objID(), sets, r.action)
			r.player.PendingCraftAction = r.action
			return nil
		}
		amount = 1
	}
	next := m.Fail
	if r.exchange(m, amount) {
		next = m.Succeed
	}
	return lastHtml(r.nodes(next, 0, false), closeHtml)
}

// exchange 用材料換道具；材料、背包格數或負重不足時不動任何道具並回傳 false。
func (r *scriptRun) exchange(m *data.NpcScriptMake, amount int32) bool {
	deps, inv := r.s.deps, r.player.Inv
	enough := true
	for _, mat := range m.Materials {
		short := int64(mat.Amount)*int64(amount) - int64(countSpare(inv, mat))
		if short > 0 {
			handler.SendServerMessageArgs(r.sess, 337, missingName(deps, mat, short))
			enough = false
		}
	}
	if !enough || !hasRoomFor(deps, r.sess, r.player, m.Items, amount) {
		return false
	}
	for _, mat := range m.Materials {
		consumeSpare(r.sess, r.player, mat, amount)
	}
	for _, it := range m.Items {
		count := it.Amount * amount
		if count <= 0 { // 只收材料的傳送用數量 0 表示不給道具
			continue
		}
		if _, ok := deps.ItemCreate.GiveItem(r.sess, r.player, it.ItemID, count); ok {
			r.announce(countedName(itemName(deps, it.ItemID), count))
		}
	}
	r.player.Dirty = true
	handler.SendWeightUpdate(r.sess, r.player)
	return true
}

// announce 告知玩家得到的道具。
func (r *scriptRun) announce(name string) {
	if r.npc != nil {
		handler.SendServerMessageArgs(r.sess, 143, r.npc.Name, name) // %0 給你 %1
		return
	}
	handler.SendServerMessageArgs(r.sess, 403, name) // 獲得 %0
}

func (r *scriptRun) teleport(t *data.NpcScriptTeleport) *data.NpcScriptHtml {
	if t.Price > 0 {
		if countUnequippedByID(r.player.Inv, world.AdenaItemID) < t.Price {
			handler.SendServerMessageArgs(r.sess, 337, "$4") // 金幣不足
			return closeHtml
		}
		consumeUnequipped(r.sess, r.player, world.AdenaItemID, t.Price)
	}
	if t.Clan {
		r.clanTeleport(t)
	}
	handler.TeleportPlayer(r.sess, r.player, t.X, t.Y, t.MapID, t.Heading, r.s.deps)
	return nil
}

func (r *scriptRun) setQuest(q *data.NpcScriptQuest) {
	if q.Back && q.Step < r.player.QuestStep(q.ID) {
		saveQuestStep(r.s.deps, r.player, q.ID, q.Step)
		return
	}
	setQuestStep(r.s.deps, r.player, q.ID, q.Step)
}

// setQuestStep 推進任務步驟並立即寫入資料庫。步驟只進不退，避免重送舊的對話動作重跑已完成的任務。
func setQuestStep(deps *handler.Deps, player *world.PlayerInfo, questID, step int32) {
	if step > player.QuestStep(questID) {
		saveQuestStep(deps, player, questID, step)
	}
}

func saveQuestStep(deps *handler.Deps, player *world.PlayerInfo, questID, step int32) {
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

// countSpare 計算可以交出去的數量：未裝備，且強化值與要求相同。
func countSpare(inv *world.Inventory, m data.NpcScriptItem) int32 {
	if m.Enchant == 0 {
		return countUnequippedByID(inv, m.ItemID)
	}
	var n int32
	for _, it := range inv.Items {
		if it.ItemID == m.ItemID && !it.Equipped && it.EnchantLvl == m.Enchant {
			n += it.Count
		}
	}
	return n
}

func consumeSpare(sess *net.Session, player *world.PlayerInfo, m data.NpcScriptItem, sets int32) {
	if m.Enchant == 0 {
		consumeUnequipped(sess, player, m.ItemID, m.Amount*sets)
		return
	}
	for left := m.Amount * sets; left > 0; left-- {
		i := slices.IndexFunc(player.Inv.Items, func(it *world.InvItem) bool {
			return it.ItemID == m.ItemID && !it.Equipped && it.EnchantLvl == m.Enchant
		})
		if i < 0 {
			return
		}
		objID := player.Inv.Items[i].ObjectID
		player.Inv.RemoveItem(objID, 1)
		handler.SendRemoveInventoryItem(sess, objID)
	}
}

// missingName 是材料不足訊息的道具名稱；金幣只顯示名稱，其他附上缺少的數量。
func missingName(deps *handler.Deps, m data.NpcScriptItem, short int64) string {
	if m.ItemID == world.AdenaItemID {
		return "$4"
	}
	name := itemName(deps, m.ItemID)
	if m.Enchant != 0 {
		return fmt.Sprintf("%+d %s", m.Enchant, name)
	}
	return fmt.Sprintf("%s(%d)", name, short)
}

// countHeld 計算持有數量，包含裝備中的。
func countHeld(inv *world.Inventory, itemID int32) (n int32) {
	for _, it := range inv.Items {
		if it.ItemID == itemID {
			n += it.Count
		}
	}
	return n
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
