package persist

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/l1jgo/server/internal/world"
)

// AuctionEntry 拍賣佈告欄的一筆記錄（血盟小屋拍賣）。
type AuctionEntry struct {
	HouseID    int32
	HouseName  string
	HouseArea  int32
	Deadline   time.Time
	Price      int64
	Location   string
	OldOwner   string
	OldOwnerID int32
	Bidder     string
	BidderID   int32
}

// AuctionRepo 拍賣佈告欄持久化操作。
type AuctionRepo struct {
	db *DB
}

// NewAuctionRepo 建構拍賣 repo。
func NewAuctionRepo(db *DB) *AuctionRepo {
	return &AuctionRepo{db: db}
}

// LoadAll 載入所有拍賣記錄。
func (r *AuctionRepo) LoadAll(ctx context.Context) ([]AuctionEntry, error) {
	rows, err := r.db.Pool.Query(ctx,
		`SELECT house_id, house_name, house_area, deadline, price, location,
		        old_owner, old_owner_id, bidder, bidder_id
		 FROM auction_board ORDER BY house_id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var result []AuctionEntry
	for rows.Next() {
		var e AuctionEntry
		if err := rows.Scan(&e.HouseID, &e.HouseName, &e.HouseArea,
			&e.Deadline, &e.Price, &e.Location,
			&e.OldOwner, &e.OldOwnerID, &e.Bidder, &e.BidderID); err != nil {
			return nil, err
		}
		result = append(result, e)
	}
	return result, rows.Err()
}

// UpdateBid 更新出價資料。
func (r *AuctionRepo) UpdateBid(ctx context.Context, houseID int32, price int64, bidder string, bidderID int32) error {
	_, err := r.db.Pool.Exec(ctx,
		`UPDATE auction_board SET price=$1, bidder=$2, bidder_id=$3 WHERE house_id=$4`,
		price, bidder, bidderID, houseID)
	return err
}

// UpdateDeadline 延期拍賣。
func (r *AuctionRepo) UpdateDeadline(ctx context.Context, houseID int32, deadline time.Time) error {
	_, err := r.db.Pool.Exec(ctx,
		`UPDATE auction_board SET deadline=$1 WHERE house_id=$2`,
		deadline, houseID)
	return err
}

// DeleteAuction 刪除拍賣記錄（結標後）。
func (r *AuctionRepo) DeleteAuction(ctx context.Context, houseID int32) error {
	_, err := r.db.Pool.Exec(ctx,
		`DELETE FROM auction_board WHERE house_id=$1`, houseID)
	return err
}

// InsertAuction 新增拍賣記錄（出售小屋用）。
func (r *AuctionRepo) InsertAuction(ctx context.Context, e *AuctionEntry) error {
	return insertAuction(ctx, r.db.Pool, e)
}

// insertAuction 寫入一筆拍賣；db 可以是連線池或交易。
func insertAuction(ctx context.Context, db interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
}, e *AuctionEntry) error {
	_, err := db.Exec(ctx,
		`INSERT INTO auction_board (house_id, house_name, house_area, deadline, price, location,
		                            old_owner, old_owner_id, bidder, bidder_id)
		 VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)
		 ON CONFLICT (house_id) DO UPDATE SET
		   deadline=$4, price=$5, old_owner=$7, old_owner_id=$8, bidder=$9, bidder_id=$10`,
		e.HouseID, e.HouseName, e.HouseArea, e.Deadline, e.Price, e.Location,
		e.OldOwner, e.OldOwnerID, e.Bidder, e.BidderID)
	return err
}

// refundOfflineGoldSQL 把金幣加到角色背包的第一疊金幣上（以堆疊上限為頂），沒有金幣就新增一疊。
const refundOfflineGoldSQL = `WITH stack AS (
			UPDATE character_items SET count = LEAST(count::bigint + $2::bigint, $4::bigint)
			WHERE id = (SELECT id FROM character_items WHERE char_id = $1::int AND item_id = $3::int ORDER BY id LIMIT 1)
			RETURNING id
		)
		INSERT INTO character_items (char_id, item_id, count, bless)
		SELECT $1::int, $3::int, $2::int, 1 WHERE NOT EXISTS (SELECT 1 FROM stack)`

// RefundOfflineGold 把金幣放回離線角色的背包。
// characters 沒有金幣欄位，金幣是 character_items 裡的一疊道具。
func (r *AuctionRepo) RefundOfflineGold(ctx context.Context, charID int32, amount int64) error {
	_, err := r.db.Pool.Exec(ctx, refundOfflineGoldSQL, charID, amount, world.AdenaItemID, world.MaxStackCount)
	return err
}

// ErrBidRejected 表示出價時拍賣已截止，或目前出價者已不是呼叫端看到的那一位。
var ErrBidRejected = errors.New("拍賣已截止或出價已變動")

// BidRefund 是退給前一位出價者的金幣。Online 非 nil 表示對方在線，寫入其（已加回金幣的）背包快照；
// 否則直接加到離線角色的背包。
type BidRefund struct {
	CharID int32
	Amount int64
	Online *InventorySnapshot
}

// PlaceBidWithInventory 在同一個交易內：更新出價（限未截止、且目前出價者仍是 prevBidderID）、
// 寫入出價者扣款後的背包，並退款給前一位出價者。任一步失敗整筆回滾，不會少退或多扣。
func (r *AuctionRepo) PlaceBidWithInventory(ctx context.Context, houseID int32, price int64, bidder string, bidderID, prevBidderID int32, snap InventorySnapshot, refund *BidRefund) error {
	tx, err := r.db.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(context.Background())
	tag, err := tx.Exec(ctx,
		`UPDATE auction_board SET price=$1, bidder=$2, bidder_id=$3
		 WHERE house_id=$4 AND bidder_id=$5 AND deadline > NOW()`,
		price, bidder, bidderID, houseID, prevBidderID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return ErrBidRejected
	}
	if err := saveInventoryTx(ctx, tx, snap.CharID, snap.Inv, snap.Equip); err != nil {
		return err
	}
	if refund != nil {
		if refund.Online != nil {
			err = saveInventoryTx(ctx, tx, refund.Online.CharID, refund.Online.Inv, refund.Online.Equip)
		} else {
			_, err = tx.Exec(ctx, refundOfflineGoldSQL, refund.CharID, refund.Amount, world.AdenaItemID, world.MaxStackCount)
		}
		if err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}
