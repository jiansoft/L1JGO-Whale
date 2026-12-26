package system

import (
	"context"
	"time"

	coresys "github.com/l1jgo/server/internal/core/system"
	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/ipban"
	"github.com/l1jgo/server/internal/itemflow"
	"github.com/l1jgo/server/internal/net"
	"github.com/l1jgo/server/internal/net/packet"
	"github.com/l1jgo/server/internal/persist"
	"github.com/l1jgo/server/internal/world"
	"go.uber.org/zap"
)

// maxDisconnectTime 是一次輪詢最多花在處理斷線的時間。
// 每位玩家離線都要同步存檔數毫秒，網路業者斷線時可能有上百人同時離開，
// 一次做完會讓還在線上的人卡住。
const maxDisconnectTime = 20 * time.Millisecond

const (
	flushInterval = 20 * time.Millisecond // 旁邊的人看到別人動作的封包，等多久一起送出
	flushSlowest  = 60 * time.Millisecond // 人再多也不會等更久
	flushRate     = 80_000                // 一秒大約替大家送幾次；每一次都要呼叫作業系統，幾千人時伺服器大半的 CPU 都花在這裡
)

// flushEvery 是有 n 條連線時，隔多久一起送一次。1,600 人以內都是 flushInterval。
func flushEvery(n int) time.Duration {
	return min(max(flushInterval, time.Duration(n)*time.Second/flushRate), flushSlowest)
}

// InputSystem drains packet queues from all sessions and dispatches them
// through the packet registry. Phase 0 (Input).
type InputSystem struct {
	netServer    *net.Server
	registry     *packet.Registry
	store        *net.SessionStore
	maxPerTick   int
	log          *zap.Logger
	accountRepo  *persist.AccountRepo
	charRepo     *persist.CharacterRepo
	itemRepo     *persist.ItemRepo
	buffRepo     *persist.BuffRepo
	worldState   *world.State
	mapData      *data.MapDataTable
	petRepo      *persist.PetRepo
	hauntedHouse handler.HauntedHouseManager // 鬼屋副本（斷線時移除成員）
	polyRace     handler.PolyRaceManager     // 寵物競速（斷線時退出比賽）
	questWorld   handler.QuestWorldManager   // 任務副本（斷線時移除成員 — MISS-P0-003）
	logins       *handler.LoginWorker        // 背景登入驗證（每次輪詢時完成已驗證好的登入）
	itemFlow     *itemflow.Recorder          // 道具流向紀錄（nil = 不記錄）

	disconnectBudget time.Duration // 見 maxDisconnectTime
	idleTimeout      time.Duration // 多久沒有操作就斷線（0 = 不檢查）
}

func NewInputSystem(
	netServer *net.Server,
	registry *packet.Registry,
	store *net.SessionStore,
	maxPerTick int,
	accountRepo *persist.AccountRepo,
	charRepo *persist.CharacterRepo,
	itemRepo *persist.ItemRepo,
	buffRepo *persist.BuffRepo,
	worldState *world.State,
	mapData *data.MapDataTable,
	petRepo *persist.PetRepo,
	log *zap.Logger,
) *InputSystem {
	return &InputSystem{
		netServer:   netServer,
		registry:    registry,
		store:       store,
		maxPerTick:  maxPerTick,
		log:         log,
		accountRepo: accountRepo,
		charRepo:    charRepo,
		itemRepo:    itemRepo,
		buffRepo:    buffRepo,
		worldState:  worldState,
		mapData:     mapData,
		petRepo:     petRepo,

		disconnectBudget: maxDisconnectTime,
	}
}

// SetLogins 設定背景登入驗證器。
func (s *InputSystem) SetLogins(logins *handler.LoginWorker) { s.logins = logins }

// SetItemFlow 設定道具流向紀錄器。
func (s *InputSystem) SetItemFlow(flow *itemflow.Recorder) { s.itemFlow = flow }

// SetIdleTimeout 設定多久沒有操作就斷線；0 代表不檢查。
func (s *InputSystem) SetIdleTimeout(d time.Duration) { s.idleTimeout = d }

// dispatch 處理一個封包，並記錄這個封包造成的背包變動。
func (s *InputSystem) dispatch(sess *net.Session, data []byte) error {
	var opcode byte
	if len(data) > 0 {
		opcode = data[0] // 處理完後 data 會被回收，先取出
	}
	if opcode != packet.C_OPCODE_ALIVE { // 客戶端會定時自動送出，不算操作
		sess.LastActive = time.Now()
	}
	err := sess.DispatchInput(s.registry, data)
	if s.itemFlow != nil {
		s.itemFlow.Record(s.worldState.GetBySession(sess.ID), packetReason(opcode), "")
	}
	return err
}

// SetPolyRace 設定寵物競速管理器（斷線時退出比賽用）。
func (s *InputSystem) SetPolyRace(race handler.PolyRaceManager) { s.polyRace = race }

// SetHauntedHouse 設定鬼屋副本管理器（斷線時移除成員用）。
func (s *InputSystem) SetHauntedHouse(hh handler.HauntedHouseManager) {
	s.hauntedHouse = hh
}

// SetQuestWorld 設定任務副本管理器（斷線時移除成員用 — MISS-P0-003）。
func (s *InputSystem) SetQuestWorld(qw handler.QuestWorldManager) {
	s.questWorld = qw
}

func (s *InputSystem) Phase() coresys.Phase { return coresys.PhaseInput }

func (s *InputSystem) Update(_ time.Duration) {
	// Accept new sessions
	for {
		select {
		case sess := <-s.netServer.NewSessions():
			sess.LastActive = time.Now()
			s.store.Add(sess)
		default:
			goto doneNew
		}
	}
doneNew:

	// Process dead sessions
	for {
		select {
		case id := <-s.netServer.DeadSessions():
			s.store.Remove(id)
		default:
			goto doneDead
		}
	}
doneDead:

	if s.logins != nil {
		s.logins.Poll()
	}

	// 只看有封包或已經斷線的連線，每條最多處理 maxPerTick 個封包
	var firstClosed time.Time // 這次輪詢開始處理斷線的時間
	for _, sess := range s.store.Ready() {
		if s.store.Get(sess.ID) != sess {
			continue // 已經收拾完了
		}
		if sess.IsClosed() {
			// 每次至少處理一位，超過時間的留到下一次輪詢
			if firstClosed.IsZero() {
				firstClosed = time.Now()
			} else if time.Since(firstClosed) >= s.disconnectBudget {
				s.store.Again(sess)
				continue
			}
			s.finishSession(sess.ID, sess)
			continue
		}

		processed := false
		for i := 0; i < s.maxPerTick; i++ {
			select {
			case data := <-sess.InQueue:
				processed = true
				if err := s.dispatch(sess, data); err != nil {
					s.log.Debug("封包分派錯誤",
						zap.Uint64("session", sess.ID),
						zap.Error(err),
					)
				}
			default:
				goto nextSession
			}
		}
		s.store.Again(sess) // 可能還有沒處理的
	nextSession:
		if processed { // 送封包來的人馬上看到結果
			sess.FlushOutput()
		}
		// Mark player dirty if any in-world packets were processed this tick.
		// PersistenceSystem will only save dirty players.
		if processed && sess.State() == packet.StateInWorld {
			if p := s.worldState.GetBySession(sess.ID); p != nil {
				p.Dirty = true
			}
		}
	}

	// 其他人看到的（例如旁邊的人走動）隔一小段時間再一起送，不等 Phase 4 的 OutputSystem。
	// 人很多時每次輪詢都送，等於一次只送一兩個封包，時間都花在呼叫作業系統。
	if time.Since(s.store.FlushedAt) >= flushEvery(s.store.Len()) {
		s.closeIdle()
		s.store.FlushAll()
	}
}

// closeIdle 讓太久沒有操作的連線斷線（Java: ClientThreadObserver）；擺攤中的玩家除外。
func (s *InputSystem) closeIdle() {
	if s.idleTimeout <= 0 {
		return
	}
	now := time.Now()
	s.kick(func(sess *net.Session) bool {
		if now.Sub(sess.LastActive) < s.idleTimeout {
			return false
		}
		p := s.worldState.GetBySession(sess.ID)
		if p != nil && p.PrivateShop {
			return false
		}
		s.log.Info("閒置太久，斷線", zap.Uint64("session", sess.ID), zap.String("account", sess.AccountName))
		return true
	})
}

// finishSession 處理一條已關閉的連線：做完剩下的封包、存檔並移出世界。
func (s *InputSystem) finishSession(id uint64, sess *net.Session) {
	// Drain any remaining packets BEFORE cleanup (e.g. C_SAVEIO sent just before disconnect).
	// Use the last known state so handlers like HandleCharConfig can still find the player.
drain:
	for range s.maxPerTick {
		select {
		case data := <-sess.InQueue:
			if err := s.dispatch(sess, data); err != nil {
				s.log.Debug("封包分派錯誤 (斷線中)",
					zap.Uint64("session", sess.ID),
					zap.Error(err),
				)
			}
		default:
			break drain
		}
	}
	// 連線已關閉：丟掉斷線後才產生的暫存封包（該送的已由 CloseAfterFlush 交給 writeLoop）
	sess.FlushOutput()
	s.handleDisconnect(sess)
	s.netServer.NotifyDead(id)
	s.store.Remove(id)
}

// KickAccount 讓一個帳號的所有連線斷線（包含停在選角畫面的），回傳斷了幾條。
// 存檔與下線由之後的斷線流程處理。
func (s *InputSystem) KickAccount(account string) int {
	return s.kick(func(sess *net.Session) bool { return sess.AccountName == account })
}

// AccountConnected 回報帳號是不是還有連線（包含已斷線、還沒收拾完的）。
func (s *InputSystem) AccountConnected(account string) bool {
	for _, sess := range s.store.Raw() {
		if sess.AccountName == account {
			return true
		}
	}
	return false
}

// BlockIPs 更新封鎖的 IP：新連線直接拒絕，已經連上的斷線，回傳斷了幾條。
func (s *InputSystem) BlockIPs(list ipban.List) int {
	s.netServer.SetBannedIPs(list)
	return s.kick(func(sess *net.Session) bool { return list.Contains(sess.IP) })
}

// kick 讓符合條件的連線斷線。
func (s *InputSystem) kick(match func(*net.Session) bool) (kicked int) {
	s.store.ForEach(func(sess *net.Session) {
		if sess.IsClosed() || !match(sess) {
			return
		}
		if sess.State() == packet.StateInWorld {
			handler.SendServerMessage(sess, 64) // 與世界的連線已中斷。
		}
		sess.CloseAfterFlush()
		kicked++
	})
	return kicked
}

// handleDisconnect cleans up when a session closes:
// removes from world state, broadcasts S_REMOVE_OBJECT, saves position, marks offline.
func (s *InputSystem) handleDisconnect(sess *net.Session) {
	s.LeaveWorld(sess)

	// Mark account offline
	if sess.AccountName != "" {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		if err := s.accountRepo.SetOnline(ctx, sess.AccountName, false); err != nil { // 下次登入時會清掉殘留的標記
			s.log.Error("設定離線狀態資料庫錯誤", zap.String("account", sess.AccountName), zap.Error(err))
		}
		cancel()
	}
}

// LeaveWorld 讓玩家離開世界並存檔，回傳離開的角色（不在世界中時回 nil）。
// 斷線與切換角色共用這一套收拾流程；帳號是否下線由呼叫端決定。
func (s *InputSystem) LeaveWorld(sess *net.Session) *world.PlayerInfo {
	// Clear player tile before removal (for NPC pathfinding)
	if pre := s.worldState.GetBySession(sess.ID); pre != nil && s.mapData != nil {
		s.mapData.SetImpassable(pre.MapID, pre.X, pre.Y, false)
	}

	// Remove from world state and broadcast removal
	player := s.worldState.RemovePlayer(sess.ID)
	if player != nil {
		clearPlayerTomb(s.worldState, player)
		if s.polyRace != nil {
			s.polyRace.Leave(player)
		}

		// Clean up trade if in progress — restore partner's items (items are deducted on add-to-trade)
		if player.TradePartnerID != 0 {
			partner := s.worldState.GetByCharID(player.TradePartnerID)
			if partner != nil {
				// Restore partner's deducted trade items back to their inventory
				restoreTradeItemsOnDisconnect(partner)
				s.itemFlow.Record(partner, reasonTradeCancel, player.Name)
				if partner.TradeWindowOpen {
					sendTradeStatusPacket(partner.Session, 1) // 1 = cancelled
				}
				partner.TradePartnerID = 0
				partner.TradeWindowOpen = false
				partner.TradeOk = false
				partner.TradeItems = nil
				partner.TradeGold = 0
			}
			// Disconnecting player's items are lost (they disconnected mid-trade)
			// Items were already deducted but player is gone — restore to inventory for DB save
			restoreTradeItemsOnDisconnect(player)
			s.itemFlow.Record(player, reasonTradeCancel, "")
			player.TradePartnerID = 0
			player.TradeWindowOpen = false
			player.TradeItems = nil
			player.TradeGold = 0
		}

		// 決鬥中斷線：清除對手的決鬥狀態
		handler.ClearDuelOnDisconnect(player, s.worldState)

		// Clean up party membership — matching Java breakup logic:
		// Leader leaves or only 2 members → dissolve entire party.
		if player.PartyID != 0 {
			party := s.worldState.Parties.GetParty(player.CharID)
			if party != nil {
				isLeader := party.LeaderID == player.CharID
				memberCount := len(party.Members)

				if isLeader || memberCount == 2 {
					// Breakup: dissolve entire party
					members := make([]*world.PlayerInfo, 0, len(party.Members))
					for _, id := range party.Members {
						m := s.worldState.GetByCharID(id)
						if m != nil {
							members = append(members, m)
						}
					}
					s.worldState.Parties.Dissolve(party.LeaderID)

					// Clear HP meters and notify all members
					for i, a := range members {
						for j, b := range members {
							if i != j {
								sendHpMeterPacket(a.Session, b.CharID, 0xFF)
							}
						}
						sendHpMeterPacket(a.Session, a.CharID, 0xFF)
						a.PartyID = 0
						a.PartyLeader = false
						sendServerMessagePacket(a.Session, 418) // 隊伍已解散
					}
				} else {
					// Non-leader leaves, party continues
					partyID := party.LeaderID
					// Clear HP meters between leaver and remaining
					for _, memberID := range party.Members {
						if memberID == player.CharID {
							continue
						}
						member := s.worldState.GetByCharID(memberID)
						if member != nil {
							sendHpMeterPacket(member.Session, player.CharID, 0xFF)
						}
					}

					s.worldState.Parties.RemoveMember(player.CharID)
					player.PartyID = 0
					player.PartyLeader = false

					// Notify remaining members
					remaining := s.worldState.Parties.GetParty(partyID)
					if remaining != nil {
						for _, memberID := range remaining.Members {
							member := s.worldState.GetByCharID(memberID)
							if member != nil {
								sendServerMessageArgsPacket(member.Session, 420, player.Name) // %0離開了隊伍
							}
						}
					}
				}
			} else {
				player.PartyID = 0
				player.PartyLeader = false
			}
		}

		// Clean up chat party membership
		if s.worldState.ChatParties.IsInParty(player.CharID) {
			chatParty := s.worldState.ChatParties.GetParty(player.CharID)
			if chatParty != nil {
				isLeader := chatParty.LeaderID == player.CharID
				if isLeader || len(chatParty.Members) == 2 {
					// Dissolve chat party
					members := make([]*world.PlayerInfo, 0, len(chatParty.Members))
					for _, id := range chatParty.Members {
						m := s.worldState.GetByCharID(id)
						if m != nil {
							members = append(members, m)
						}
					}
					s.worldState.ChatParties.Dissolve(chatParty.LeaderID)
					for _, m := range members {
						sendServerMessagePacket(m.Session, 418) // 隊伍已解散
					}
				} else {
					s.worldState.ChatParties.RemoveMember(player.CharID)
					remaining := s.worldState.ChatParties.GetParty(chatParty.LeaderID)
					if remaining != nil {
						for _, memberID := range remaining.Members {
							member := s.worldState.GetByCharID(memberID)
							if member != nil {
								sendServerMessageArgsPacket(member.Session, 420, player.Name)
							}
						}
					}
				}
			}
		}

		// 釋放血盟倉庫鎖定（Java: QuitGame / L1PcInstance 離線清理）
		if player.ClanID != 0 {
			if clan := s.worldState.Clans.GetClan(player.ClanID); clan != nil {
				if clan.WarehouseUsingCharID == player.CharID {
					clan.WarehouseUsingCharID = 0
				}
			}
		}

		// 鬼屋副本：斷線時移除成員
		if s.hauntedHouse != nil {
			s.hauntedHouse.RemoveOnDisconnect(player)
		}

		// 任務副本：斷線時移除成員（MISS-P0-003）
		if s.questWorld != nil {
			s.questWorld.RemoveOnDisconnect(player)
		}

		// Clean up all companion entities (summons, dolls, followers)
		s.cleanupCompanions(player)

		s.itemFlow.Record(player, reasonLeave, "")
		s.itemFlow.Forget(player)

		// 廣播移除 + 解鎖格子給附近玩家
		broadcastDisconnectRemoveObject(player, s.worldState, sess.ID)

		// Save full character state to DB
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		row := handler.CharacterSaveRow(player)
		if err := s.charRepo.SaveCharacter(ctx, row); err != nil {
			s.log.Error("斷線存檔角色失敗",
				zap.String("name", player.Name),
				zap.Error(err),
			)
		}
		if err := s.charRepo.SetOnline(ctx, player.CharID, false); err != nil {
			s.log.Error("記錄角色下線失敗", zap.String("name", player.Name), zap.Error(err))
		}
		cancel()

		// Save inventory items to DB
		if s.itemRepo != nil {
			ctx2, cancel2 := context.WithTimeout(context.Background(), 5*time.Second)
			if err := s.itemRepo.SaveInventory(ctx2, player.CharID, player.Inv, &player.Equip); err != nil {
				s.log.Error("斷線存檔背包失敗",
					zap.String("name", player.Name),
					zap.Error(err),
				)
			}
			cancel2()
		}

		// Save bookmarks to DB (JSONB)
		ctx3, cancel3 := context.WithTimeout(context.Background(), 3*time.Second)
		if err := s.charRepo.SaveBookmarks(ctx3, player.Name, bookmarksToRows(player.Bookmarks)); err != nil {
			s.log.Error("斷線存檔書籤失敗",
				zap.String("name", player.Name),
				zap.Error(err),
			)
		}
		cancel3()

		// 魔法書學會的魔法；漏存的話，下次自動存檔前斷線就會遺失
		ctxSpell, cancelSpell := context.WithTimeout(context.Background(), 3*time.Second)
		if err := s.charRepo.SaveKnownSpells(ctxSpell, player.Name, player.KnownSpells); err != nil {
			s.log.Error("斷線存檔魔法書失敗",
				zap.String("name", player.Name),
				zap.Error(err),
			)
		}
		cancelSpell()

		// 存檔限時地圖已使用時間（JSONB）
		if len(player.MapTimeUsed) > 0 {
			ctx3b, cancel3b := context.WithTimeout(context.Background(), 3*time.Second)
			if err := s.charRepo.SaveMapTimes(ctx3b, player.Name, player.MapTimeUsed); err != nil {
				s.log.Error("斷線存檔限時地圖時間失敗",
					zap.String("name", player.Name),
					zap.Error(err),
				)
			}
			cancel3b()
		}

		// Save active buffs to DB (including polymorph state)
		// 沒有 buff 也要寫入：要清掉先前自動存檔留下的紀錄，否則下次登入會復活
		if s.buffRepo != nil {
			buffRows := handler.BuffRowsFromPlayer(player)
			ctx4, cancel4 := context.WithTimeout(context.Background(), 3*time.Second)
			if err := s.buffRepo.SaveBuffs(ctx4, player.CharID, buffRows); err != nil {
				s.log.Error("斷線存檔buff失敗",
					zap.String("name", player.Name),
					zap.Error(err),
				)
			}
			cancel4()
		}
	}
	return player
}

// bookmarksToRows converts world.Bookmark slice to persist.BookmarkRow slice for JSONB storage.
func bookmarksToRows(bms []world.Bookmark) []persist.BookmarkRow {
	rows := make([]persist.BookmarkRow, len(bms))
	for i, bm := range bms {
		rows[i] = persist.BookmarkRow{
			ID:    bm.ID,
			Name:  bm.Name,
			X:     bm.X,
			Y:     bm.Y,
			MapID: bm.MapID,
		}
	}
	return rows
}

// buildRemoveObjectPacket builds a reusable S_REMOVE_OBJECT byte slice.
func buildRemoveObjectPacket(charID int32) []byte {
	w := packet.NewWriterWithOpcode(packet.S_OPCODE_REMOVE_OBJECT)
	w.WriteD(charID)
	return w.Bytes()
}

func broadcastDisconnectRemoveObject(player *world.PlayerInfo, ws *world.State, excludeSession uint64) {
	if player == nil || ws == nil {
		return
	}
	nearby := ws.GetNearbyPlayersInShow(player.X, player.Y, player.MapID, excludeSession, player.ShowID)
	removePacket := buildRemoveObjectPacket(player.CharID)
	for _, other := range nearby {
		other.Session.Send(removePacket)
	}
}

// SessionCount returns the current number of active sessions.
func (s *InputSystem) SessionCount() int {
	return len(s.store.Raw())
}

// --- Disconnect cleanup packet helpers ---
// These duplicate minimal packet building from handler/ to avoid circular imports.

// restoreTradeItemsOnDisconnect restores deducted trade items/gold back to a player's inventory.
func restoreTradeItemsOnDisconnect(p *world.PlayerInfo) {
	for _, item := range p.TradeItems {
		existing := p.Inv.FindByItemID(item.ItemID)
		wasExisting := existing != nil && item.Stackable

		objID := int32(0)
		if !item.Stackable {
			objID = item.ObjectID
		}
		newItem := p.Inv.AddItemWithID(objID, item.ItemID, item.Count, item.Name, item.InvGfx, item.Weight, item.Stackable, item.Bless)
		copyInventoryItemState(newItem, item)
		if wasExisting {
			sendChangeItemUsePacket(p.Session, newItem)
		} else {
			sendAddItemPacket(p.Session, newItem)
		}
	}

	// Restore gold
	if p.TradeGold > 0 {
		adena := p.Inv.FindByItemID(world.AdenaItemID)
		if adena != nil {
			adena.Count = world.AddCount(adena.Count, p.TradeGold)
			sendChangeItemUsePacket(p.Session, adena)
		} else {
			newItem := p.Inv.AddItem(world.AdenaItemID, p.TradeGold, "金幣", 0, 0, true, 0)
			sendAddItemPacket(p.Session, newItem)
		}
	}
}

// sendTradeStatusPacket sends S_TRADESTATUS (opcode 112).
func sendTradeStatusPacket(sess *net.Session, status byte) {
	w := packet.NewWriterWithOpcode(packet.S_OPCODE_TRADESTATUS)
	w.WriteC(status)
	sess.Send(w.Bytes())
}

// sendChangeItemUsePacket sends S_CHANGE_ITEM_USE (opcode 24) — update stack count.
func sendChangeItemUsePacket(sess *net.Session, item *world.InvItem) {
	w := packet.NewWriterWithOpcode(packet.S_OPCODE_CHANGE_ITEM_USE)
	w.WriteD(item.ObjectID)
	w.WriteS(item.Name)
	w.WriteD(item.Count)
	w.WriteC(0)
	sess.Send(w.Bytes())
}

// sendAddItemPacket sends S_ADD_ITEM (opcode 15) — single item add to inventory.
// Matches handler/shop.go sendAddItem format.
func sendAddItemPacket(sess *net.Session, item *world.InvItem) {
	w := packet.NewWriterWithOpcode(packet.S_OPCODE_ADD_ITEM)
	w.WriteD(item.ObjectID)
	w.WriteH(world.ItemDescID(item.ItemID)) // descId — Java: switch(itemId) for material items
	w.WriteC(item.UseType)
	w.WriteC(0) // charge count
	w.WriteH(uint16(item.InvGfx))
	w.WriteC(world.EffectiveBless(item)) // bless: 3=unidentified
	w.WriteD(item.Count)
	w.WriteC(0) // itemStatusX
	w.WriteS(item.Name)
	w.WriteC(0) // status bytes length
	// 尾部固定 11 bytes（Java: S_AddItem 格式）
	w.WriteC(10) // 固定值 0x0A
	w.WriteH(0)
	w.WriteD(0)
	w.WriteD(0)
	sess.Send(w.Bytes())
}

// sendHpMeterPacket sends S_HPMeter (opcode 237). 0xFF = clear HP bar.
func sendHpMeterPacket(sess *net.Session, objectID int32, hpRatio int16) {
	w := packet.NewWriterWithOpcode(packet.S_OPCODE_HP_METER)
	w.WriteD(objectID)
	w.WriteH(uint16(hpRatio))
	sess.Send(w.Bytes())
}

// sendServerMessagePacket sends S_MESSAGE_CODE (opcode 71) — system message by ID.
func sendServerMessagePacket(sess *net.Session, msgID uint16) {
	w := packet.NewWriterWithOpcode(packet.S_OPCODE_MESSAGE_CODE)
	w.WriteH(msgID)
	w.WriteC(0)
	sess.Send(w.Bytes())
}

// sendServerMessageArgsPacket sends S_MESSAGE_CODE (opcode 71) with string args.
func sendServerMessageArgsPacket(sess *net.Session, msgID uint16, args ...string) {
	w := packet.NewWriterWithOpcode(packet.S_OPCODE_MESSAGE_CODE)
	w.WriteH(msgID)
	w.WriteC(byte(len(args)))
	for _, arg := range args {
		w.WriteS(arg)
	}
	sess.Send(w.Bytes())
}

// cleanupCompanions removes all companion entities owned by a disconnecting player.
// Summons: broadcast death sound + remove. Dolls: broadcast dismiss sound + remove (no bonus reversal needed — player offline).
// Followers: respawn original NPC + remove.
func (s *InputSystem) cleanupCompanions(player *world.PlayerInfo) {
	ws := s.worldState

	// Remove summons
	for _, sum := range ws.GetSummonsByOwner(player.CharID) {
		removeSummon(ws, sum)
	}

	// Remove dolls (no bonus reversal — player is leaving world)
	for _, doll := range ws.GetDollsByOwner(player.CharID) {
		ws.RemoveDoll(doll.ID)
		nearby := ws.GetNearbyPlayersInShow(doll.X, doll.Y, doll.MapID, 0, doll.ShowID)
		for _, viewer := range nearby {
			sendCompanionEffectPacket(viewer.Session, doll.ID, 5936) // dismiss sound
			sendRemoveCompanionPacket(viewer.Session, doll.ID)
		}
	}

	// Remove hierarch (no persistence — item-based, disappears on logout)
	if h := ws.GetHierarchByOwner(player.CharID); h != nil {
		ws.RemoveHierarch(h.ID)
		nearby := ws.GetNearbyPlayersInShow(h.X, h.Y, h.MapID, 0, h.ShowID)
		for _, viewer := range nearby {
			sendCompanionEffectPacket(viewer.Session, h.ID, 5936)
			sendRemoveCompanionPacket(viewer.Session, h.ID)
		}
	}

	// Remove pets — save to DB before removal (pets persist across sessions)
	for _, pet := range ws.GetPetsByOwner(player.CharID) {
		// Save pet state to DB
		if s.petRepo != nil {
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			s.petRepo.Save(ctx, petRow(pet))
			cancel()
		}
		ws.ReturnPetItems(player, pet)
		ws.RemovePet(pet.ID)
		nearby := ws.GetNearbyPlayersInShow(pet.X, pet.Y, pet.MapID, 0, pet.ShowID)
		for _, viewer := range nearby {
			sendRemoveCompanionPacket(viewer.Session, pet.ID)
		}
	}

	// Remove follower — respawn original NPC at spawn location
	if f := ws.GetFollowerByOwner(player.CharID); f != nil {
		ws.RemoveFollower(f.ID)
		nearby := ws.GetNearbyPlayersInShow(f.X, f.Y, f.MapID, 0, f.ShowID)
		for _, viewer := range nearby {
			sendRemoveCompanionPacket(viewer.Session, f.ID)
		}
		f.ReleaseOrig(1)
	}
}

// sendCompanionEffectPacket sends S_EFFECT (opcode 55) for companion sound effects.
func sendCompanionEffectPacket(sess *net.Session, objID int32, gfxID int32) {
	w := packet.NewWriterWithOpcode(packet.S_OPCODE_EFFECT)
	w.WriteD(objID)
	w.WriteH(uint16(gfxID))
	sess.Send(w.Bytes())
}

// sendRemoveCompanionPacket sends S_REMOVE_OBJECT for a companion entity.
func sendRemoveCompanionPacket(sess *net.Session, objID int32) {
	w := packet.NewWriterWithOpcode(packet.S_OPCODE_REMOVE_OBJECT)
	w.WriteD(objID)
	sess.Send(w.Bytes())
}
