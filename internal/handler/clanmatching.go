package handler

import (
	"context"
	"math/rand/v2"
	"slices"
	"time"

	"github.com/l1jgo/server/internal/net"
	"github.com/l1jgo/server/internal/net/packet"
	"github.com/l1jgo/server/internal/persist"
	"github.com/l1jgo/server/internal/world"
	"go.uber.org/zap"
)

// --- 血盟配對系統（Clan Matching） ---
// Java: C_ClanMatching.java (opcode 76), S_ClanMatching.java (opcode 0)
// 7 種操作：登錄/取消/推薦目錄/已申請/邀請/申請加入/許可拒絕

// clanListingTextMax 是介紹文的字數上限（資料庫欄位長度）。
const clanListingTextMax = 255

// ClanMatchingManager 管理血盟推薦的登錄與申請；repo 不為 nil 時先寫資料庫，成功才更新記憶體。
type ClanMatchingManager struct {
	repo     *persist.ClanMatchingRepo
	log      *zap.Logger
	listings map[string]*persist.ClanListing // 血盟名稱 → 登錄
	applies  map[int32][]*persist.ClanApply  // 血盟 ID → 收到的申請
}

// NewClanMatchingManager 建構血盟推薦管理器。
func NewClanMatchingManager(repo *persist.ClanMatchingRepo, log *zap.Logger) *ClanMatchingManager {
	return &ClanMatchingManager{
		repo:     repo,
		log:      log,
		listings: make(map[string]*persist.ClanListing),
		applies:  make(map[int32][]*persist.ClanApply),
	}
}

// Load 從資料庫載入登錄與申請，伺服器啟動時呼叫一次。
func (m *ClanMatchingManager) Load(ctx context.Context) error {
	listings, applies, err := m.repo.LoadAll(ctx)
	if err != nil {
		return err
	}
	for i := range listings {
		m.listings[listings[i].ClanName] = &listings[i]
	}
	for i := range applies {
		a := &applies[i]
		m.applies[a.ClanID] = append(m.applies[a.ClanID], a)
	}
	return nil
}

// save 執行一次資料庫寫入，回傳是否成功。
func (m *ClanMatchingManager) save(write func(ctx context.Context) error) bool {
	if m.repo == nil {
		return true
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := write(ctx); err != nil {
		m.log.Error("儲存血盟推薦失敗", zap.Error(err))
		return false
	}
	return true
}

// AddListing 新增或修改血盟登錄。
func (m *ClanMatchingManager) AddListing(l *persist.ClanListing) bool {
	if text := []rune(l.Text); len(text) > clanListingTextMax {
		l.Text = string(text[:clanListingTextMax])
	}
	if !m.save(func(ctx context.Context) error { return m.repo.SaveListing(ctx, l) }) {
		return false
	}
	m.listings[l.ClanName] = l
	return true
}

// RemoveListing 移除血盟登錄。
func (m *ClanMatchingManager) RemoveListing(clanName string) bool {
	if !m.save(func(ctx context.Context) error { return m.repo.DeleteListing(ctx, clanName) }) {
		return false
	}
	delete(m.listings, clanName)
	return true
}

// GetListing 取得血盟登錄資料。
func (m *ClanMatchingManager) GetListing(clanName string) *persist.ClanListing {
	return m.listings[clanName]
}

// AddApply 新增申請記錄；已經申請過時不重複新增。
func (m *ClanMatchingManager) AddApply(a *persist.ClanApply) bool {
	if m.HasApplied(a.ClanID, a.PCObjID) {
		return true
	}
	if !m.save(func(ctx context.Context) error { return m.repo.SaveApply(ctx, a) }) {
		return false
	}
	m.applies[a.ClanID] = append(m.applies[a.ClanID], a)
	return true
}

// HasApplied 檢查角色是否申請過這個血盟。
func (m *ClanMatchingManager) HasApplied(clanID, pcObjID int32) bool {
	return slices.ContainsFunc(m.applies[clanID], func(a *persist.ClanApply) bool { return a.PCObjID == pcObjID })
}

// GetApplies 取得血盟收到的所有申請。
func (m *ClanMatchingManager) GetApplies(clanID int32) []*persist.ClanApply {
	return m.applies[clanID]
}

// AppliedClans 取得角色申請過的血盟，依編號排序。
func (m *ClanMatchingManager) AppliedClans(pcObjID int32) []int32 {
	var clans []int32
	for clanID := range m.applies {
		if m.HasApplied(clanID, pcObjID) {
			clans = append(clans, clanID)
		}
	}
	slices.Sort(clans)
	return clans
}

// RemoveApply 移除一筆申請。
func (m *ClanMatchingManager) RemoveApply(clanID, pcObjID int32) bool {
	if !m.HasApplied(clanID, pcObjID) {
		return true
	}
	if !m.save(func(ctx context.Context) error { return m.repo.DeleteApplies(ctx, clanID, pcObjID) }) {
		return false
	}
	m.dropApply(clanID, pcObjID)
	return true
}

// RemoveApplicant 移除角色的所有申請（已加入血盟或角色已刪除）。
func (m *ClanMatchingManager) RemoveApplicant(pcObjID int32) {
	if m.save(func(ctx context.Context) error { return m.repo.DeleteApplies(ctx, 0, pcObjID) }) {
		for clanID := range m.applies {
			m.dropApply(clanID, pcObjID)
		}
	}
}

func (m *ClanMatchingManager) dropApply(clanID, pcObjID int32) {
	m.applies[clanID] = slices.DeleteFunc(m.applies[clanID], func(a *persist.ClanApply) bool { return a.PCObjID == pcObjID })
	if len(m.applies[clanID]) == 0 {
		delete(m.applies, clanID)
	}
}

// RemoveClan 移除已解散血盟的登錄與收到的申請；系統未載入時（nil）不動作。
func (m *ClanMatchingManager) RemoveClan(clanID int32, clanName string) {
	if m == nil {
		return
	}
	m.RemoveListing(clanName)
	if m.save(func(ctx context.Context) error { return m.repo.DeleteApplies(ctx, clanID, 0) }) {
		delete(m.applies, clanID)
	}
}

// sendClanHint 登入時依血盟狀態給提示（Java C_LoginToServer.checkPledgeRecommendation）。
func sendClanHint(sess *net.Session, player *world.PlayerInfo, deps *Deps) {
	if deps.ClanMatching == nil {
		return
	}
	if player.ClanID == 0 {
		switch {
		case player.ClassType == 0:
			SendServerMessage(sess, 3247) // 王族：可以建立血盟或申請加入
		case len(deps.ClanMatching.AppliedClans(player.CharID)) == 0:
			SendServerMessage(sess, 3245) // 建議申請加入血盟
		}
		return
	}
	clan := deps.World.Clans.GetClan(player.ClanID)
	if clan == nil || !world.IsClanOfficer(player.ClanRank) {
		return
	}
	switch {
	case deps.ClanMatching.GetListing(clan.ClanName) == nil:
		SendServerMessage(sess, 3246) // 建議登錄推薦血盟
	case len(deps.ClanMatching.GetApplies(clan.ClanID)) > 0:
		SendServerMessage(sess, 3248) // 有人申請入盟
	}
}

// HandleClanMatching 處理 C_ClanMatching（opcode 76）。
// Java: C_ClanMatching.java — readC() = type (0-6)
func HandleClanMatching(sess *net.Session, r *packet.Reader, deps *Deps) {
	opType := r.ReadC()

	player := deps.World.GetBySession(sess.ID)
	if player == nil {
		return
	}

	deps.Log.Debug("C_ClanMatching",
		zap.String("player", player.Name),
		zap.Uint8("type", opType),
	)

	if deps.ClanMatching == nil {
		return
	}

	switch opType {
	case 0: // 推薦血盟登錄/修改
		handleClanMatchingRegister(sess, r, player, deps)

	case 1: // 取消登錄
		handleClanMatchingCancel(sess, player, deps)

	case 2: // 打開推薦血盟目錄
		handleClanMatchingBrowse(sess, player, deps)

	case 3: // 打開已申請目錄
		handleClanMatchingMyApplies(sess, player, deps)

	case 4: // 打開邀請目錄（盟主查看申請列表）
		handleClanMatchingInvites(sess, player, deps)

	case 5: // 申請加入
		clanID := r.ReadD()
		handleClanMatchingApply(sess, player, clanID, deps)

	case 6: // 加入許可/拒絕/取消
		targetID := r.ReadD()
		subType := r.ReadC() // 1=許可, 2=拒絕, 3=自行取消
		handleClanMatchingDecision(sess, player, targetID, subType, deps)
	}
}

// handleClanMatchingRegister 處理血盟登錄（type=0）。
func handleClanMatchingRegister(sess *net.Session, r *packet.Reader, player *world.PlayerInfo, deps *Deps) {
	clanType := r.ReadC() // 0=戰鬥, 1=狩獵, 2=友好
	text := r.ReadS()

	if player.ClanID == 0 {
		return
	}

	clan := deps.World.Clans.GetClan(player.ClanID)
	if clan == nil || clan.LeaderID != player.CharID {
		return
	}

	if !deps.ClanMatching.AddListing(&persist.ClanListing{ClanName: clan.ClanName, Text: text, Type: int(clanType)}) {
		return
	}

	// 回應成功（Java: S_ClanMatching(true, clanname)）
	sendClanMatchingResult(sess, 0) // status=0 成功
}

// handleClanMatchingCancel 處理取消登錄（type=1）。
func handleClanMatchingCancel(sess *net.Session, player *world.PlayerInfo, deps *Deps) {
	if player.ClanID == 0 {
		return
	}
	clan := deps.World.Clans.GetClan(player.ClanID)
	if clan == nil || clan.LeaderID != player.CharID || !deps.ClanMatching.RemoveListing(clan.ClanName) {
		return
	}
	sendClanMatchingResult(sess, 1) // status=1 取消
}

// handleClanMatchingBrowse 打開推薦血盟目錄（type=2）。
func handleClanMatchingBrowse(sess *net.Session, player *world.PlayerInfo, deps *Deps) {
	var clans []*world.ClanInfo
	for name := range deps.ClanMatching.listings {
		if clan := deps.World.Clans.GetClanByName(name); clan != nil && !deps.ClanMatching.HasApplied(clan.ClanID, player.CharID) {
			clans = append(clans, clan)
		}
	}
	// 隨機挑選，讓每個血盟都有機會出現（Java: ORDER BY RAND() LIMIT 10）
	rand.Shuffle(len(clans), func(i, j int) { clans[i], clans[j] = clans[j], clans[i] })
	clans = clans[:min(len(clans), clanBrowseMax)]

	w := packet.NewWriterWithOpcode(packet.S_OPCODE_CLANMATCHING)
	w.WriteC(2)                // type=2
	w.WriteC(0)                // padding
	w.WriteC(byte(len(clans))) // count
	for _, clan := range clans {
		writeClanListing(w, clan, deps)
	}
	sess.Send(w.Bytes())
}

// clanBrowseMax 是推薦目錄一次列出的血盟數。
const clanBrowseMax = 10

// writeClanListing 寫入目錄裡的一個血盟；已取消登錄的血盟沒有介紹文。
func writeClanListing(w *packet.Writer, clan *world.ClanInfo, deps *Deps) {
	online := int32(0)
	for charID := range clan.Members {
		if deps.World.GetByCharID(charID) != nil {
			online++
		}
	}
	listing := deps.ClanMatching.GetListing(clan.ClanName)
	if listing == nil {
		listing = &persist.ClanListing{}
	}
	w.WriteD(clan.ClanID)
	w.WriteS(clan.ClanName)
	w.WriteS(clan.LeaderName)
	w.WriteD(online)
	w.WriteC(byte(listing.Type))
	w.WriteC(boolByte(clan.HasHouse > 0))
	w.WriteC(0) // 戰爭狀態
	w.WriteC(0) // 未使用
	w.WriteS(listing.Text)
	w.WriteD(clan.EmblemID)
}

// handleClanMatchingMyApplies 打開已申請目錄（type=3）。
// 每筆前面的編號用血盟 ID，客戶端取消申請（type=6、3）時會原樣送回。
func handleClanMatchingMyApplies(sess *net.Session, player *world.PlayerInfo, deps *Deps) {
	var clans []*world.ClanInfo
	for _, clanID := range deps.ClanMatching.AppliedClans(player.CharID) {
		if clan := deps.World.Clans.GetClan(clanID); clan != nil {
			clans = append(clans, clan)
		}
	}
	w := packet.NewWriterWithOpcode(packet.S_OPCODE_CLANMATCHING)
	w.WriteC(3) // type=3
	w.WriteC(0) // padding
	w.WriteC(byte(len(clans)))
	for _, clan := range clans {
		w.WriteD(clan.ClanID)
		w.WriteC(0)
		writeClanListing(w, clan, deps)
	}
	sess.Send(w.Bytes())
}

// handleClanMatchingInvites 打開邀請目錄（type=4，盟主查看申請列表）。
func handleClanMatchingInvites(sess *net.Session, player *world.PlayerInfo, deps *Deps) {
	if player.ClanID == 0 {
		return
	}
	clan := deps.World.Clans.GetClan(player.ClanID)
	if clan == nil {
		return
	}

	// 檢查是否已登錄
	listing := deps.ClanMatching.GetListing(clan.ClanName)
	if listing == nil {
		// 未登錄：回傳 error_code=130
		w := packet.NewWriterWithOpcode(packet.S_OPCODE_CLANMATCHING)
		w.WriteC(4)   // type=4
		w.WriteC(130) // error_code：未登錄
		sess.Send(w.Bytes())
		return
	}

	applicants := clanApplicants(player.ClanID, deps)

	w := packet.NewWriterWithOpcode(packet.S_OPCODE_CLANMATCHING)
	w.WriteC(4) // type=4
	w.WriteC(0) // padding
	w.WriteC(byte(listing.Type))
	w.WriteS(listing.Text)
	w.WriteC(byte(len(applicants)))
	for _, a := range applicants {
		w.WriteD(a.charID)
		w.WriteC(0) // padding
		w.WriteC(boolByte(a.online))
		w.WriteS(a.name)
		w.WriteC(byte(a.class))
		w.WriteH(uint16(a.lawful))
		w.WriteC(byte(a.level))
		w.WriteC(1) // 固定值
	}
	sess.Send(w.Bytes())
}

// clanApplicant 是邀請目錄裡的一位申請者。
type clanApplicant struct {
	charID       int32
	name         string
	online       bool
	class, level int16
	lawful       int32
}

// clanApplicants 列出申請者；離線的從資料庫讀取，角色已刪除的順便清掉申請。
func clanApplicants(clanID int32, deps *Deps) []clanApplicant {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	var list []clanApplicant
	for _, a := range slices.Clone(deps.ClanMatching.GetApplies(clanID)) {
		if p := deps.World.GetByCharID(a.PCObjID); p != nil {
			list = append(list, clanApplicant{p.CharID, p.Name, true, p.ClassType, p.Level, p.Lawful})
			continue
		}
		row, err := deps.CharRepo.LoadByName(ctx, a.PCName)
		if err != nil {
			deps.Log.Error("載入申請者失敗", zap.Int32("charID", a.PCObjID), zap.Error(err))
			continue
		}
		if row == nil || row.ID != a.PCObjID {
			deps.ClanMatching.RemoveApplicant(a.PCObjID)
			continue
		}
		list = append(list, clanApplicant{row.ID, row.Name, false, row.ClassType, row.Level, row.Lawful})
	}
	return list
}

// handleClanMatchingApply 申請加入血盟（type=5）。
func handleClanMatchingApply(sess *net.Session, player *world.PlayerInfo, clanID int32, deps *Deps) {
	if player.ClanID != 0 {
		SendServerMessage(sess, 89) // "你已經有血盟了"
		return
	}

	clan := deps.World.Clans.GetClan(clanID)
	if clan == nil {
		return
	}

	apply := &persist.ClanApply{
		PCName:   player.Name,
		PCObjID:  player.CharID,
		ClanName: clan.ClanName,
		ClanID:   clanID,
	}
	if !deps.ClanMatching.AddApply(apply) {
		return
	}

	// 回應客戶端
	w := packet.NewWriterWithOpcode(packet.S_OPCODE_CLANMATCHING)
	w.WriteC(5)      // type=5
	w.WriteC(0)      // padding
	w.WriteD(clanID) // target_id
	w.WriteC(0)      // htype
	sess.Send(w.Bytes())
}

// canApproveJoin 只有血盟幹部能處理入盟申請。
func canApproveJoin(player *world.PlayerInfo, deps *Deps) bool {
	clan := deps.World.Clans.GetClan(player.ClanID)
	if clan == nil {
		return false
	}
	member := clan.Members[player.CharID]
	return member != nil && world.IsClanOfficer(member.Rank)
}

// approveApplicant 核准申請並讓申請者加入血盟；沒有成功加入時保留申請。
func approveApplicant(sess *net.Session, player *world.PlayerInfo, targetID int32, deps *Deps) bool {
	// 只能核准真的提出過申請的人，否則任何人都能被直接拉進血盟
	if deps.Clan == nil || player.ClanID == 0 || !deps.ClanMatching.HasApplied(player.ClanID, targetID) || !canApproveJoin(player, deps) {
		return false
	}
	applicant := deps.World.GetByCharID(targetID)
	if applicant == nil { // 離線時不能加入，等對方上線
		i := slices.IndexFunc(deps.ClanMatching.GetApplies(player.ClanID), func(a *persist.ClanApply) bool { return a.PCObjID == targetID })
		SendServerMessageArgs(sess, 73, deps.ClanMatching.GetApplies(player.ClanID)[i].PCName) // %0 目前不在線上
		return false
	}
	if applicant.ClanID == 0 { // 申請後已加入或自創血盟的，申請作廢；不能當成聯合血盟
		deps.Clan.ApproveApplicant(sess, player, applicant)
		if applicant.ClanID != player.ClanID {
			return false
		}
	}
	deps.ClanMatching.RemoveApplicant(targetID)
	return true
}

// handleClanMatchingDecision 處理加入許可/拒絕/取消（type=6）。
func handleClanMatchingDecision(sess *net.Session, player *world.PlayerInfo, targetID int32, subType uint8, deps *Deps) {
	switch subType {
	case 1: // 許可
		if !approveApplicant(sess, player, targetID, deps) {
			return
		}

	case 2: // 拒絕
		if !canApproveJoin(player, deps) || !deps.ClanMatching.RemoveApply(player.ClanID, targetID) {
			return
		}
		// 通知申請人（如果線上）
		applicant := deps.World.GetByCharID(targetID)
		if applicant != nil {
			SendServerMessage(applicant.Session, 3267) // "加入邀請被拒絕"
		}

	case 3: // 自行取消申請
		// 取消自己對某血盟的申請
		if !deps.ClanMatching.RemoveApply(targetID, player.CharID) {
			return
		}
	}

	// 回應客戶端
	w := packet.NewWriterWithOpcode(packet.S_OPCODE_CLANMATCHING)
	w.WriteC(6)        // type=6
	w.WriteC(0)        // padding
	w.WriteD(targetID) // target_id
	w.WriteC(subType)  // htype
	sess.Send(w.Bytes())
}

// sendClanMatchingResult 發送血盟配對操作結果。
// Java: S_ClanMatching(boolean postStatus, String clanname)
func sendClanMatchingResult(sess *net.Session, status byte) {
	w := packet.NewWriterWithOpcode(packet.S_OPCODE_CLANMATCHING)
	w.WriteC(status) // 0=成功, 1=取消
	w.WriteC(0)      // padding
	w.WriteD(0)      // padding
	w.WriteC(0)      // padding
	sess.Send(w.Bytes())
}

// boolByte 將 bool 轉為 byte。
func boolByte(b bool) byte {
	if b {
		return 1
	}
	return 0
}
