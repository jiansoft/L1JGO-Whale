package handler

import (
	"fmt"

	"github.com/l1jgo/server/internal/net"
	"github.com/l1jgo/server/internal/net/packet"
	"github.com/l1jgo/server/internal/world"
	"go.uber.org/zap"
)

// maxBookmarks 取登入清單封包順序表的格數上限（原版 Java 為 50）。
const maxBookmarks = 127

// HandleBookmark processes C_BOOKMARK (opcode 165) — player adds a bookmark at current location.
// Format: [S name]
func HandleBookmark(sess *net.Session, r *packet.Reader, deps *Deps) {
	name := r.ReadS()
	if name == "" {
		return
	}

	player := deps.World.GetBySession(sess.ID)
	if player == nil {
		return
	}

	if player.AccessLevel < 200 && !canBookmarkHere(player, deps) {
		sendServerMessage(sess, 214) // 這個地點不能夠標記。
		return
	}

	if len(player.Bookmarks) >= maxBookmarks {
		sendServerMessage(sess, 82) // "Bookmark limit reached"
		return
	}

	// Check for duplicate name
	for _, bm := range player.Bookmarks {
		if bm.Name == name {
			return
		}
	}

	// Generate a unique ID based on max existing ID + 1
	var bmID int32
	for _, bm := range player.Bookmarks {
		if bm.ID > bmID {
			bmID = bm.ID
		}
	}
	bmID++

	bm := world.Bookmark{
		ID:    bmID,
		Name:  name,
		X:     player.X,
		Y:     player.Y,
		MapID: player.MapID,
	}
	player.Bookmarks = append(player.Bookmarks, bm)

	// Send confirmation to client
	sendAddBookmark(sess, &bm)

	deps.Log.Info(fmt.Sprintf("書籤已新增  角色=%s  書籤=%s  x=%d  y=%d  地圖=%d", player.Name, name, bm.X, bm.Y, bm.MapID))
}

// canBookmarkHere 回報玩家所在位置能不能記憶：地圖要允許，且不在攻城區與血盟小屋內（l1j-tw C_AddBookmark）。
func canBookmarkHere(p *world.PlayerInfo, deps *Deps) bool {
	if deps.MapData != nil {
		if m := deps.MapData.GetInfo(p.MapID); m != nil && !m.Markable {
			return false
		}
	}
	if deps.Castles != nil && deps.Castles.GetCastleIDByArea(p.X, p.Y, p.MapID) != 0 {
		return false
	}
	return deps.Houses == nil || deps.Houses.FindHouseAt(p.X, p.Y, p.MapID) == nil
}

// HandleDeleteBookmark processes C_DELETE_BOOKMARK (opcode 3) — player deletes a bookmark.
// Format: [S name]
func HandleDeleteBookmark(sess *net.Session, r *packet.Reader, deps *Deps) {
	name := r.ReadS()
	if name == "" {
		return
	}

	player := deps.World.GetBySession(sess.ID)
	if player == nil {
		return
	}

	// Find and remove bookmark by name
	for i, bm := range player.Bookmarks {
		if bm.Name == name {
			player.Bookmarks = append(player.Bookmarks[:i], player.Bookmarks[i+1:]...)
			deps.Log.Debug("bookmark deleted",
				zap.String("player", player.Name),
				zap.String("bookmark", name),
			)
			return
		}
	}
}

// SendAllBookmarks sends all of a player's bookmarks to the client on login.
// Uses the bulk-load format (opcode 64 / S_OPCODE_CHARRESET) so the client
// silently populates the bookmark list without showing the "added" popup.
func SendAllBookmarks(sess *net.Session, bookmarks []world.Bookmark) {
	count := len(bookmarks)
	if count > maxBookmarks {
		count = maxBookmarks
	}

	w := packet.NewWriterWithOpcode(packet.S_OPCODE_CHARSYNACK) // S_OPCODE_CHARRESET = 64
	w.WriteC(0x2a)
	w.WriteC(0x80)
	w.WriteC(0x00)
	w.WriteC(0x02)

	// 127-byte slot occupancy array: slot index if occupied, 0x00 if empty
	for i := 0; i < maxBookmarks; i++ {
		if i < count {
			w.WriteC(byte(i))
		} else {
			w.WriteC(0x00)
		}
	}

	w.WriteH(maxBookmarks) // 客戶端的記憶空間大小
	w.WriteH(uint16(count))

	// Each bookmark: [H x][H y][S name][H mapID][D id]
	for i := 0; i < count; i++ {
		bm := &bookmarks[i]
		w.WriteH(uint16(bm.X))
		w.WriteH(uint16(bm.Y))
		w.WriteS(bm.Name)
		w.WriteH(uint16(bm.MapID))
		w.WriteD(bm.ID)
	}

	sess.Send(w.Bytes())
}

// sendAddBookmark sends S_ADD_BOOKMARK (opcode 92) for a single bookmark.
// Format: [S name][H mapID][D bookmarkID][H x][H y]
func sendAddBookmark(sess *net.Session, bm *world.Bookmark) {
	w := packet.NewWriterWithOpcode(packet.S_OPCODE_ADD_BOOKMARK)
	w.WriteS(bm.Name)
	w.WriteH(uint16(bm.MapID))
	w.WriteD(bm.ID)
	w.WriteH(uint16(bm.X))
	w.WriteH(uint16(bm.Y))
	sess.Send(w.Bytes())
}

// handleBookmarkSort 處理 C_Windows type 0x22：玩家在記憶座標視窗拖曳排序。
// 封包剩下的位元組是順序表：第 k 格放的是原本第 order[k] 筆書籤，只看前 count 格。
// 書籤清單本身就是存檔順序，所以直接照順序表重排；下次登入時送出的順序表是 0..n-1，
// 顯示出來就是玩家排好的順序。順序表不合法（長度不夠、重複、超出範圍）就整個忽略。
func handleBookmarkSort(player *world.PlayerInfo, r *packet.Reader) {
	count := len(player.Bookmarks)
	if count < 2 || r.Remaining() < count {
		return
	}
	order := r.ReadBytes(count)
	seen := make([]bool, count)
	sorted := make([]world.Bookmark, count)
	for k, idx := range order {
		if int(idx) >= count || seen[idx] {
			return
		}
		seen[idx] = true
		sorted[k] = player.Bookmarks[idx]
	}
	player.Bookmarks = sorted
	player.Dirty = true
}

// maxBookmarkNameLen 書籤名稱最長位元組數（Big5，與客戶端輸入框一致）。
const maxBookmarkNameLen = 24

// handleBookmarkRename 處理 C_Windows type 0x27：變更書籤名稱。
// 封包：[D 筆數] 之後每筆 [D 書籤編號][S 新名稱]。
// 找不到編號、名稱空白或過長、與其他書籤重名的略過，其餘照改。
func handleBookmarkRename(player *world.PlayerInfo, r *packet.Reader) {
	n := int(r.ReadD())
	for ; n > 0 && r.Remaining() > 0; n-- {
		id := r.ReadD()
		name := r.ReadS()
		if name == "" || len(name) > maxBookmarkNameLen {
			continue
		}
		idx := -1
		taken := false
		for i := range player.Bookmarks {
			if player.Bookmarks[i].ID == id {
				idx = i
			} else if player.Bookmarks[i].Name == name {
				taken = true
			}
		}
		if idx >= 0 && !taken {
			player.Bookmarks[idx].Name = name
			player.Dirty = true
		}
	}
}
