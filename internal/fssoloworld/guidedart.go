package fssoloworld

// guidedart.go 新手副本（born_single_01）里暗器普攻的每击伤害：固定值，缺省 50，不与角色
// 属性、飞镖自身伤害相关（用户 2026-12-14 定的口径）。
//
// 官服（完整引导-女）：1343《攻克救火》第一步的三只韩家护院是一镖一个（#5934 / #5975：
// 命中帧记的是公式值 6，人却死了）——官服另有专门规则，帧里看不出数值，按 50 做；护院
// 血上限官服是 46（taskspawn.go taskSpawnOfficialLife），一镖正好打死。
//
// 哪些技能：暗器普攻族 hw_normal_（飞镖 hw_normal_fb 所在的一族，另有 zl / dw / fd / jk /
// hy）。只换伤害数值：闪避 / 暴击的判定与帧照旧。
//
// 开关 NINEYIN_GUIDE_DART_DAMAGE=<每击伤害>：没设＝50；0 / off / 负数 / 非数＝不固定（走公式）。

import (
	"os"
	"strconv"
	"strings"

	"github.com/lizhanyin/9yin-server-go/internal/skilldata"
)

const (
	guideDartEnv     = "NINEYIN_GUIDE_DART_DAMAGE"
	guideDartDefault = 50
	guideDartFamily  = "hw_normal_"
	// guideDartMax 固定值的上限：命中帧里的伤害是 int32，再大也用不上。
	guideDartMax = 2e9
)

// guideDartDamage 新手副本里暗器普攻的每击固定伤害（0＝不固定）。
func guideDartDamage() float64 {
	raw := strings.TrimSpace(os.Getenv(guideDartEnv))
	if raw == "" {
		return guideDartDefault
	}
	value, err := strconv.ParseFloat(raw, 64)
	// NaN / Inf 要单独挡：ParseFloat 收 "NaN" "Inf"，NaN 比不成大小，int(Inf) 溢出成负数——
	// 那一击会把怪的血加回去。
	if err != nil || !(value > 0) || value > guideDartMax {
		return 0
	}
	return value
}

// guideDartSkill 是不是暗器普攻族（飞镖 hw_normal_fb 所在的 hw_normal_ 族）。
func guideDartSkill(def skilldata.Definition) bool {
	return strings.HasPrefix(def.ID, guideDartFamily)
}

// guideDartPin 这一手是不是新手副本里的暗器普攻、要不要固定伤害：返回每击固定值，0＝不固定
// （不在新手副本 / 不是这一族 / 开关关着）。同 botPinDamage（AI 玩家固定伤害）的接法：
// hitNPC 结算之后只换数值，闪避 / 暴击的判定与帧照旧。
func guideDartPin(pl *Player, def skilldata.Definition) float64 {
	if !guideDartSkill(def) || !guideSceneOf(pl) {
		return 0
	}
	return guideDartDamage()
}
