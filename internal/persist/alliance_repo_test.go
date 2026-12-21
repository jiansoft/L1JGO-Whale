package persist

import (
	"context"
	"testing"
)

func TestAllianceRepoCRUD(t *testing.T) {
	db := testDB(t)
	ctx := context.Background()
	repo := NewAllianceRepo(db)

	id, err := repo.Create(ctx, [4]int32{101, 102, 0, 0})
	if err != nil || id <= 0 {
		t.Fatalf("Create failed: id=%d err=%v", id, err)
	}
	t.Cleanup(func() { _ = repo.Delete(ctx, id) })

	if err := repo.Update(ctx, id, [4]int32{101, 102, 103, 0}); err != nil {
		t.Fatalf("Update failed: %v", err)
	}

	rows, err := repo.LoadAll(ctx)
	if err != nil {
		t.Fatalf("LoadAll failed: %v", err)
	}
	found := false
	for _, r := range rows {
		if r.OrderID == id {
			found = true
			if r.ClanIDs != ([4]int32{101, 102, 103, 0}) {
				t.Fatalf("unexpected clanIDs: %+v", r.ClanIDs)
			}
		}
	}
	if !found {
		t.Fatalf("created alliance %d not returned by LoadAll", id)
	}

	if err := repo.Delete(ctx, id); err != nil {
		t.Fatalf("Delete failed: %v", err)
	}
}
