package system

import (
	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/world"
)

// newRuntimeNpcFromTemplate 建立遊戲進行中臨時產生的 NPC，可指定所在副本與重生秒數。
func newRuntimeNpcFromTemplate(tmpl *data.NpcTemplate, x, y int32, mapID, heading int16, showID int32, respawnDelay int, sprTable *data.SprTable) *world.NpcInfo {
	if tmpl == nil {
		return nil
	}
	npc := world.NewNpc(tmpl, x, y, mapID, heading, sprTable)
	npc.ShowID = showID
	npc.RespawnDelay = respawnDelay
	return npc
}
