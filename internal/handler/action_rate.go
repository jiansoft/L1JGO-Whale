package handler

import (
	"time"

	"github.com/l1jgo/server/internal/data"
	"github.com/l1jgo/server/internal/world"
	"go.uber.org/zap"
)

// 攻擊與移動的頻率檢查（Java: AcceleratorChecker）。攻擊超過上限的不算；
// 移動只寫日誌，因為丟掉步伐會讓伺服器座標落後、角色被拉回。
const (
	// actionBurst 是停手或網路卡頓期間最多能累積的額度。
	actionBurst = 2 * time.Second
	// moveTolerance 是移動的容許百分比：部分變身的走路時間與客戶端差到 1.5 倍，放寬到不會誤報。
	moveTolerance = 160
	// fastestAttackMs、fastestMoveMs 是客戶端動畫表裡可變身外型的最短時間，用在伺服器沒有資料的外型。
	fastestAttackMs = 440
	fastestMoveMs   = 240
)

// allowAttack 回報這次攻擊是否在合理攻速內。
func allowAttack(p *world.PlayerInfo, deps *Deps, now time.Time) bool {
	if skipRateCheck(p, deps) {
		return true
	}
	interval := attackInterval(p, deps.SprTable)
	limit := interval * 100 / time.Duration(max(deps.Config.RateLimit.AttackTolerance, 100))
	if p.AttackGate.Allow(now, limit, actionBurst) {
		return true
	}
	if count, report := p.AttackGate.Exceed(now); report {
		deps.Log.Warn("攻擊頻率過高，多出的攻擊不計算", zap.String("角色", p.Name),
			zap.Int("一分鐘內超過次數", count), zap.Duration("理論間隔", interval))
	}
	return false
}

// watchMove 記錄走路太快的玩家，不影響移動。
func watchMove(p *world.PlayerInfo, deps *Deps, now time.Time) {
	if skipRateCheck(p, deps) {
		return
	}
	interval := moveInterval(p, deps.SprTable)
	if p.MoveGate.Allow(now, interval*100/moveTolerance, actionBurst) {
		return
	}
	if count, report := p.MoveGate.Exceed(now); report {
		deps.Log.Warn("移動頻率過高，只記錄不阻擋", zap.String("角色", p.Name),
			zap.Int("一分鐘內超過次數", count), zap.Duration("理論間隔", interval))
	}
}

// skipRateCheck 回報是否不檢查：設定關閉、GM，以及速度由比賽決定的寵物競速（Java 同樣例外）。
func skipRateCheck(p *world.PlayerInfo, deps *Deps) bool {
	return deps.Config == nil || !deps.Config.RateLimit.Enabled || deps.Config.RateLimit.AttackTolerance <= 0 ||
		p.AccessLevel >= gmAccessLevel || p.MapID == PolyRaceMapID
}

// attackInterval 是玩家目前外型、武器與加速狀態下，一次攻擊的理論時間（Java: getRightInterval）。
func attackInterval(p *world.PlayerInfo, sprs *data.SprTable) time.Duration {
	ms := 0
	if sprs != nil {
		ms = sprs.GetAttackSpeed(int(PlayerGfx(p)), int(p.CurrentWeapon)+1)
	}
	if ms <= 0 {
		ms = fastestAttackMs
	}
	return scaleInterval(ms, speedFactor(p, true))
}

// moveInterval 是玩家目前走一步的理論時間。
func moveInterval(p *world.PlayerInfo, sprs *data.SprTable) time.Duration {
	ms := 0
	if sprs != nil {
		ms = sprs.GetMoveSpeed(int(PlayerGfx(p)), int(p.CurrentWeapon))
	}
	if ms <= 0 {
		ms = fastestMoveMs
	}
	return scaleInterval(ms, speedFactor(p, false))
}

func scaleInterval(ms int, factor float64) time.Duration {
	return time.Duration(float64(ms) * factor * float64(time.Millisecond))
}

// speedFactor 是加速狀態讓動作時間縮短的倍率。只計入加速，不計入緩速：
// 狀態剛改變時客戶端會晚一點才變慢，算進去會誤擋正常玩家。
func speedFactor(p *world.PlayerInfo, attack bool) float64 {
	factor := 1.0
	if p.MoveSpeed == 1 {
		factor *= 0.75
	}
	switch p.BraveSpeed {
	case 1: // 勇敢藥水、血之渴望
		factor *= 0.75
	case 3: // 精靈餅乾
		factor *= 0.87
	case 4: // 神聖疾走、行走加速、風之疾走：只加快移動
		if !attack {
			factor *= 0.75
		}
	case 5: // 超級加速
		factor *= 0.375
	}
	if p.HasBuff(SkillStatusThirdSpeed) { // 巧克力蛋糕
		factor *= 0.87
	}
	return factor
}
