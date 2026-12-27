package main

import (
	"strings"

	"go.uber.org/zap/zapcore"
)

// activities 是玩家平常玩遊戲就會一直出現的訊息。人多時每秒好幾十行，會把王出現、攻城、警告洗掉，
// 所以只寫進日誌檔，不顯示在視窗。訊息後面接的內容（兩個空白之後）不比對。
var activities = func() map[string]bool {
	set := map[string]bool{}
	for _, message := range []string{
		"NPC 被擊殺", "PK 擊殺", "event: PlayerKilled (PK)", "玩家死亡", "玩家重新開始", "玩家復活（同意）", "死亡掉落物品", "死亡狀態登入自動復活",
		"玩家連線", "登入成功", "角色進入世界", "玩家登出", "恢復buff", "C_SAVEIO: 儲存角色設定",
		"玩家傳送", "分頁傳送", "傳送門傳送", "回家卷軸", "指定傳送", "隨機傳送", "書籤傳送", "書籤已新增", "下船",
		"商店購買完成", "商店販賣完成", "交易完成", "製作完成", "任務動作完成", "信件寄出", "血盟信件寄出",
		"衝裝成功", "衝裝無變化", "衝裝碎裂", "衝裝降級", "飾品強化成功", "飾品強化失敗", "屬性強化成功",
		"火神精煉", "火神精煉/收 data=13", "火神精煉/淚加成", "火神合成/收 data=14", "火神合成/plus 命中", "火神合成/plus 扣除",
		"玩家升級", "玩家降級", "玩家學習魔法", "玩家從技能書學習技能", "配點完成", "萬能藥使用", "返生藥水", "玩家變身", "玩家解除變身",
		"加入隊伍", "隊長轉移", "狀態技能", "衝擊之暈", "破壞盔甲", "魔法相消術(NPC)", "UseWand",
		"怪物撿走地上的道具", "怪物把撿走的道具消化掉了", "食人妖精賽跑",
	} {
		set[message] = true
	}
	return set
}()

// quietCore 是視窗用的輸出：不顯示 activities。警告與錯誤一定顯示。
type quietCore struct{ zapcore.Core }

func (c quietCore) With(fields []zapcore.Field) zapcore.Core { return quietCore{c.Core.With(fields)} }

func (c quietCore) Check(e zapcore.Entry, ce *zapcore.CheckedEntry) *zapcore.CheckedEntry {
	if message, _, _ := strings.Cut(e.Message, "  "); e.Level <= zapcore.InfoLevel && activities[message] {
		return ce
	}
	return c.Core.Check(e, ce)
}
