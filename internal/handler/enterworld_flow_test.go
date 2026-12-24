package handler_test

import (
	"testing"

	"github.com/l1jgo/server/internal/handler"
	"github.com/l1jgo/server/internal/net/packet"
	"github.com/l1jgo/server/internal/persist"
)

// TestEnterWorldAccessLevel 確認 GM 權限設在帳號或角色上都生效，一般玩家不能用 GM 指令。
func TestEnterWorldAccessLevel(t *testing.T) {
	db := newFlowDB(t)
	for i, c := range []struct {
		name                     string
		account, character, want int16
	}{
		{"player", 0, 0, 0},
		{"accountgm", 200, 0, 200},
		{"chargm", 0, 200, 200},
	} {
		t.Run(c.name, func(t *testing.T) {
			deps := newFlowDeps(t)
			deps.CharRepo = persist.NewCharacterRepo(db)
			deps.AccountRepo = persist.NewAccountRepo(db)
			deps.ItemRepo = persist.NewItemRepo(db)
			deps.ClanRepo = persist.NewClanRepo(db)
			deps.BuffRepo = persist.NewBuffRepo(db)
			deps.BuddyRepo = persist.NewBuddyRepo(db)
			deps.ExcludeRepo = persist.NewExcludeRepo(db)

			if _, err := deps.AccountRepo.Create(t.Context(), c.name, "pw-123456", "", ""); err != nil {
				t.Fatal(err)
			}
			if _, err := db.Pool.Exec(t.Context(), `UPDATE accounts SET access_level = $1 WHERE name = $2`, c.account, c.name); err != nil {
				t.Fatal(err)
			}
			row := &persist.CharacterRow{
				AccountName: c.name, Name: c.name, Level: 10, HP: 100, MaxHP: 100,
				X: 33000, Y: 33000, MapID: 4, AccessLevel: c.character,
			}
			if err := deps.CharRepo.Create(t.Context(), row); err != nil {
				t.Fatal(err)
			}

			deps.Config.Announcement.Login = []string{"歡迎光臨", "週三維護"}
			sess := newSession(t, uint64(i+1))
			sess.AccountName = c.name
			handler.HandleEnterWorld(sess, request(c.name), deps)
			p := deps.World.GetBySession(sess.ID)
			if p == nil {
				t.Fatal("應進入世界")
			}
			if p.AccessLevel != c.want {
				t.Fatalf("權限=%d，預期 %d", p.AccessLevel, c.want)
			}
			out := drain(sess)
			for _, line := range deps.Config.Announcement.Login {
				if !contains(out, packet.S_OPCODE_MESSAGE, packet.EncodeString(line)) {
					t.Errorf("登入後沒看到公告 %s", line)
				}
			}
			isGM := c.want >= 200
			if got := handler.HandleGMCommand(sess, p, ".help", deps); got != isGM {
				t.Fatalf("HandleGMCommand=%v，預期 %v", got, isGM)
			}
		})
	}
}
