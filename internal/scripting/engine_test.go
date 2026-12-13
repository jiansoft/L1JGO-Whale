package scripting

import (
	"os"
	"path/filepath"
	"testing"

	"go.uber.org/zap"
)

func newRepoEngine(t *testing.T) *Engine {
	t.Helper()
	e, err := NewEngine("../../scripts", zap.NewNop())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(e.Close)
	return e
}

// scriptEngine 用一份臨時腳本建立 engine，用來模擬函式缺漏、出錯、回傳型別錯誤。
func scriptEngine(t *testing.T, lua string) *Engine {
	t.Helper()
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "core"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "core", "x.lua"), []byte(lua), 0o600); err != nil {
		t.Fatal(err)
	}
	e, err := NewEngine(dir, zap.NewNop())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(e.Close)
	return e
}

func TestNewEngineErrors(t *testing.T) {
	for _, sub := range []string{"core", "combat", "item"} {
		dir := t.TempDir()
		if err := os.MkdirAll(filepath.Join(dir, sub), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, sub, "bad.lua"), []byte("function ("), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := NewEngine(dir, zap.NewNop()); err == nil {
			t.Errorf("%s 語法錯誤應回報", sub)
		}
	}
}

// 以正式腳本呼叫每個橋接函式，確認欄位名稱兩邊對得上。
func TestRepoScripts(t *testing.T) {
	e := newRepoEngine(t)

	melee := CombatContext{AttackerLevel: 50, AttackerSTR: 18, AttackerBaseSTR: 18, AttackerDEX: 12, AttackerWeapon: 20, AttackerHitMod: 500, TargetAC: 10, TargetLevel: 1, TargetClassType: -1}
	ranged := RangedCombatContext{AttackerLevel: 50, AttackerSTR: 12, AttackerDEX: 18, AttackerBaseDEX: 18, AttackerBowDmg: 20, AttackerArrowDmg: 2, AttackerBowHitMod: 500, TargetAC: 10, TargetLevel: 1, TargetClassType: -1}
	for name, calc := range map[string]func() CombatResult{
		"近戰":   func() CombatResult { return e.CalcMeleeAttack(melee) },
		"遠程":   func() CombatResult { return e.CalcRangedAttack(ranged) },
		"怪物近戰": func() CombatResult { return e.CalcNpcMelee(melee) },
		"怪物遠程": func() CombatResult { return e.CalcNpcRanged(melee) },
	} {
		hits := 0
		for range 200 {
			r := calc()
			if r.Damage < 0 {
				t.Fatalf("%s 傷害為負", name)
			}
			if r.IsHit && r.Damage > 0 {
				hits++
			}
		}
		if hits == 0 {
			t.Errorf("%s 高命中值卻從未造成傷害", name)
		}
	}

	skill := e.CalcSkillDamage(SkillDamageContext{SkillID: 4, DamageValue: 20, DamageDice: 6, DamageDiceCount: 2, SkillLevel: 1, AttackerLevel: 50, AttackerINT: 18, AttackerSP: 3, AttackerMagicLevel: 5, TargetMR: 10})
	if skill.Damage < 0 || skill.HitCount < 1 {
		t.Errorf("技能傷害=%+v", skill)
	}

	if e.LevelFromExp(0) != 1 || e.ExpForLevel(50) <= e.ExpForLevel(49) || e.LevelFromExp(e.ExpForLevel(50)) != 50 {
		t.Error("經驗表前後不一致")
	}
	for class := range 7 {
		data := e.GetCharCreateData(class)
		if data == nil || data.BaseSTR <= 0 || data.BaseHP <= 0 || data.MaleGFX == data.FemaleGFX {
			t.Fatalf("職業 %d 創角資料=%+v", class, data)
		}
		if e.CalcInitHP(class, data.BaseCON) <= 0 || e.CalcInitMP(class, data.BaseWIS) <= 0 {
			t.Errorf("職業 %d 初始 HP/MP 應大於 0", class)
		}
		if up := e.CalcLevelUp(class, 18, 18); up.HP <= 0 || up.MP < 0 {
			t.Errorf("職業 %d 升級=%+v", class, up)
		}
		if e.GetHPRegenInterval(50, class) <= 0 {
			t.Errorf("職業 %d 回血間隔應大於 0", class)
		}
		e.GetSpellTiers(class)
	}
	if e.GetCharCreateData(99) != nil || e.GetSpellTiers(99) != nil {
		t.Error("未知職業應回傳 nil")
	}
	if tiers := e.GetSpellTiers(3); len(tiers) == 0 || tiers[0].MaxSkillLevel == 0 {
		t.Errorf("法師法術階級=%+v", tiers)
	}

	buffs, nonCancel, potions, revive := 0, 0, 0, 0
	for id := range 1000 {
		if e.GetBuffEffect(id, 50) != nil {
			buffs++
		}
		if e.IsNonCancellable(id) {
			nonCancel++
		}
		if e.GetResurrectEffect(id) != nil {
			revive++
		}
	}
	for id := 40000; id < 41000; id++ {
		if p := e.GetPotionEffect(id); p != nil {
			if p.Type == "" {
				t.Fatalf("藥水 %d 缺少類型", id)
			}
			potions++
		}
	}
	if buffs == 0 || nonCancel == 0 || potions == 0 || revive == 0 {
		t.Fatalf("buffs=%d nonCancel=%d potions=%d revive=%d", buffs, nonCancel, potions, revive)
	}

	if e.CalcHeal(10, 6, 2, 18, 0, 10) <= 0 {
		t.Error("治療量應大於 0")
	}
	if loc := e.GetRespawnLocation(4); loc == nil || loc.X == 0 {
		t.Errorf("重生點=%+v", loc)
	}
	for _, at := range [][3]int{{4, 33084, 33391}, {0, 0, 0}, {9999, 0, 0}} {
		if loc := e.GetHomeScrollLocation(at[0], at[1], at[2]); loc == nil || loc.X == 0 {
			t.Errorf("回卷 %v → %+v", at, loc)
		}
	}
	if e.CalcDeathExpPenalty(1, 0) != 0 || e.CalcDeathExpPenalty(60, e.ExpForLevel(60)) <= 0 || e.CalcResExp(60) <= 0 || e.CalcResExpCost(60, 0) <= 0 {
		t.Error("死亡經驗公式錯誤")
	}

	if r := e.CalcEnchant(EnchantContext{ScrollBless: 1, EnchantLvl: 0, SafeEnchant: 6, Category: 1}); r.Result != "success" || r.Amount != 1 {
		t.Errorf("安全值以下必成功 %+v", r)
	}
	if r := e.CalcEnchant(EnchantContext{ScrollBless: 2, EnchantLvl: -7, SafeEnchant: 6, Category: 1}); r.Result != "break" {
		t.Errorf("詛咒卷 -7 應損毀 %+v", r)
	}

	if e.CalcPKLawfulPenalty(50, 0).NewLawful >= 0 {
		t.Error("PK 應降低正義值")
	}
	e.CalcPKItemDrop(-32768)
	if timers := e.GetPKTimers(); timers.PinkNameTicks <= 0 || timers.WantedTicks <= 0 {
		t.Errorf("PK 計時=%+v", timers)
	}
	if th := e.GetPKThresholds(); th.Warning <= 0 || th.Punish <= th.Warning {
		t.Errorf("PK 門檻=%+v", th)
	}
	if d := e.CalcDurabilityDamage(DurabilityContext{EnchantLvl: 3, Bless: 1}); d.MaxDurability <= 0 {
		t.Errorf("耐久=%+v", d)
	}
	if e.CalcHPRegenAmount(HPRegenContext{Level: 50, Con: 18, Food: 225, HasExoticVitalize: true, HasAdditionalFire: true}) <= 0 {
		t.Error("HP 回復量應大於 0")
	}
	if e.CalcMPRegenAmount(MPRegenContext{Wis: 18, Food: 225, HasExoticVitalize: true, HasAdditionalFire: true, HasBluePotion: true}) <= 0 {
		t.Error("MP 回復量應大於 0")
	}
	cmds := e.RunNpcAI(AIContext{NpcID: 1, HP: 10, MaxHP: 10, Agro: true, TargetID: 1, TargetDist: 1, CanAttack: true, CanMove: true, Ranged: 1})
	if len(cmds) == 0 || cmds[0].Type != "attack" {
		t.Errorf("貼身目標應攻擊 %+v", cmds)
	}
}

// snapshot 呼叫所有橋接函式，回傳各自的結果。
func snapshot(e *Engine) map[string]any {
	out := map[string]any{
		"melee":      e.CalcMeleeAttack(CombatContext{}),
		"ranged":     e.CalcRangedAttack(RangedCombatContext{}),
		"npcMelee":   e.CalcNpcMelee(CombatContext{}),
		"npcRanged":  e.CalcNpcRanged(CombatContext{}),
		"skill":      e.CalcSkillDamage(SkillDamageContext{AttackerTrueSP: 1, AttackerFullSP: 2}),
		"levelFrom":  e.LevelFromExp(1),
		"expFor":     e.ExpForLevel(1),
		"nonCancel":  e.IsNonCancellable(1),
		"heal":       e.CalcHeal(1, 1, 1, 1, 1, 1),
		"deathExp":   e.CalcDeathExpPenalty(1, 1),
		"resExp":     e.CalcResExp(1),
		"resCost":    e.CalcResExpCost(1, 1),
		"enchant":    e.CalcEnchant(EnchantContext{}),
		"pkLawful":   e.CalcPKLawfulPenalty(1, 5000),
		"pkDrop":     e.CalcPKItemDrop(0),
		"pkTimers":   e.GetPKTimers(),
		"thresholds": e.GetPKThresholds(),
		"durability": e.CalcDurabilityDamage(DurabilityContext{EnchantLvl: 2}),
		"hpInterval": e.GetHPRegenInterval(1, 1),
		"hpRegen":    e.CalcHPRegenAmount(HPRegenContext{}),
		"mpRegen":    e.CalcMPRegenAmount(MPRegenContext{}),
	}
	for name, isNil := range map[string]bool{
		"buff":    e.GetBuffEffect(1, 1) == nil,
		"potion":  e.GetPotionEffect(1) == nil,
		"create":  e.GetCharCreateData(1) == nil,
		"revive":  e.GetResurrectEffect(1) == nil,
		"tiers":   e.GetSpellTiers(1) == nil,
		"respawn": e.GetRespawnLocation(1) == nil,
		"home":    e.GetHomeScrollLocation(1, 1, 1) == nil,
		"ai":      e.RunNpcAI(AIContext{Skills: []MobSkillEntry{{}}}) == nil,
	} {
		out[name+"Nil"] = isNil
	}
	return out
}

// 腳本缺函式、執行錯誤或回傳型別不對時，一律退回安全預設值，不可 panic。
func TestBrokenScriptsFallBack(t *testing.T) {
	names := []string{"calc_melee_attack", "calc_ranged_attack", "calc_npc_melee", "calc_npc_ranged", "calc_skill_damage",
		"level_from_exp", "exp_for_level", "get_buff_effect", "is_non_cancellable", "calc_level_up_hp", "calc_level_up_mp",
		"get_potion_effect", "calc_heal_amount", "get_char_create_data", "calc_init_hp", "calc_init_mp", "get_resurrect_effect",
		"get_spell_tiers", "get_respawn_location", "get_home_scroll_location", "calc_death_exp_penalty", "calc_res_exp",
		"calc_res_exp_cost", "calc_enchant", "npc_ai", "calc_pk_lawful_penalty", "calc_pk_item_drop", "get_pk_timers",
		"get_pk_thresholds", "calc_durability_damage", "get_hp_regen_interval", "calc_hp_regen_amount", "calc_mp_regen_amount"}
	define := func(body string) string {
		src := ""
		for _, n := range names {
			src += "function " + n + "() " + body + " end\n"
		}
		return src
	}
	for mode, src := range map[string]string{
		"缺函式":    "",
		"執行錯誤":   define(`error("boom")`),
		"回傳字串":   define(`return "oops"`),
		"回傳 nil": define(`return nil`),
	} {
		t.Run(mode, func(t *testing.T) {
			got := snapshot(scriptEngine(t, src))
			if got["melee"] != (CombatResult{IsHit: true, Damage: 1}) && mode != "回傳 nil" {
				t.Errorf("melee=%+v", got["melee"])
			}
			if got["enchant"] != (EnchantResult{Result: "fail"}) {
				t.Errorf("enchant=%+v", got["enchant"])
			}
			if got["pkLawful"] != (PKLawfulResult{NewLawful: 4000}) {
				t.Errorf("pkLawful=%+v", got["pkLawful"])
			}
			if got["thresholds"] != (PKThresholds{Warning: 5, Punish: 10}) || got["pkTimers"] != (PKTimers{PinkNameTicks: 900, WantedTicks: 432000}) {
				t.Errorf("PK 預設值錯誤 %+v %+v", got["thresholds"], got["pkTimers"])
			}
			if got["durability"] != (DurabilityResult{MaxDurability: 7}) || got["levelFrom"] != 0 || got["nonCancel"] != false {
				t.Errorf("durability=%+v level=%v", got["durability"], got["levelFrom"])
			}
			for _, k := range []string{"buffNil", "potionNil", "createNil", "reviveNil", "tiersNil", "respawnNil", "homeNil", "aiNil"} {
				if got[k] != true {
					t.Errorf("%s 應為 nil", k)
				}
			}
		})
	}
}
