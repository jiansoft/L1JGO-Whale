package handler

import (
	"github.com/l1jgo/server/internal/world"
)

// 玩家的 ShowID 決定看得到誰：正數是任務副本，負數是旅館房間（鑰匙編號取負值），0 是一般世界。

// SceneOn 決定玩家到 mapID 之後的 ShowID。離開副本的地圖就退出副本，
// 不然回到村莊會看不到任何人；旅館裡只有拿同一把鑰匙的人看得到彼此（Java: L1PcInstance.onPerceive）。
func SceneOn(p *world.PlayerInfo, mapID int16, deps *Deps) int32 {
	if p.ShowID > 0 {
		if inDungeonMap(p.ShowID, mapID, deps) {
			return p.ShowID
		}
		leaveDungeon(p, deps)
	}
	for npcID, c := range innRoomCoords {
		if int32(mapID) != c[2] && int32(mapID) != c[5] {
			continue
		}
		if key := innKey(p, npcID, deps); key != nil {
			return -key.InnKeyID
		}
	}
	return 0
}

// inDungeonMap 回報 mapID 是不是這個副本的地圖；查不到副本資料的伺服器當作還在裡面。
func inDungeonMap(showID int32, mapID int16, deps *Deps) bool {
	dungeons, ok := deps.QuestWorld.(dungeonInstanceGetter)
	if !ok {
		return true
	}
	inst := dungeons.Get(showID)
	return inst != nil && inst.MapID == mapID
}

func leaveDungeon(p *world.PlayerInfo, deps *Deps) {
	if p.ShowID > 0 && deps.QuestWorld != nil {
		deps.QuestWorld.Exit(p)
	}
}

// teleportBeside 把玩家傳送到 host 所在的地圖，並進到同一個副本或旅館房間，兩個人才看得到彼此。
// 這樣進副本的人只是訪客：不算副本成員，離開時不會讓副本結束。
func teleportBeside(p, host *world.PlayerInfo, x, y int32, deps *Deps) {
	if p.ShowID != host.ShowID {
		leaveDungeon(p, deps)
	}
	teleportInto(p.Session, p, x, y, host.MapID, 5, host.ShowID, deps)
}
