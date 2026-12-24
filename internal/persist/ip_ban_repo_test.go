package persist

import (
	"context"
	"net/netip"
	"testing"

	"github.com/l1jgo/server/internal/ipban"
)

func TestIPBanRepo(t *testing.T) {
	db := testDB(t)
	ctx := t.Context()
	repo := NewIPBanRepo(db)
	one, segment := netip.MustParsePrefix("1.2.3.4/32"), netip.MustParsePrefix("10.0.0.0/24")
	v6 := netip.MustParsePrefix("2001:db8::1/128")

	ok(t, repo.Add(ctx, one, "外掛", "管理員"), repo.Add(ctx, segment, "", ""), repo.Add(ctx, v6, "", ""))
	ok(t, repo.Add(ctx, one, "外掛與洗版", "網頁")) // 重複封鎖要更新原因
	bans := must[[]IPBan](t)(repo.List(ctx))
	if len(bans) != 3 || bans[0].IP != one || bans[0].Reason != "外掛與洗版" || bans[0].BannedBy != "網頁" || bans[0].CreatedAt.IsZero() {
		t.Fatalf("名單 %+v", bans)
	}
	ips := must[ipban.List](t)(repo.IPs(ctx))
	for addr, want := range map[string]bool{"1.2.3.4:5000": true, "1.2.3.5:5000": false, "10.0.0.9:1": true, "[2001:db8::1]:1": true} {
		if ips.Contains(addr) != want {
			t.Errorf("%s 封鎖=%v，應為 %v", addr, !want, want)
		}
	}

	if removed := must[bool](t)(repo.Remove(ctx, one)); !removed {
		t.Fatal("應解除封鎖")
	}
	if removed := must[bool](t)(repo.Remove(ctx, one)); removed {
		t.Fatal("不在名單內要回報")
	}
	if ips := must[ipban.List](t)(repo.IPs(ctx)); len(ips) != 2 || ips.Contains("1.2.3.4") {
		t.Fatalf("剩下的名單 %v", ips)
	}

	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := repo.List(canceled); err == nil {
		t.Error("List 失敗應回傳錯誤")
	}
	if _, err := repo.IPs(canceled); err == nil {
		t.Error("IPs 失敗應回傳錯誤")
	}
	if _, err := repo.Remove(canceled, one); err == nil {
		t.Error("Remove 失敗應回傳錯誤")
	}
	if repo.Add(canceled, one, "", "") == nil {
		t.Error("Add 失敗應回傳錯誤")
	}
}
