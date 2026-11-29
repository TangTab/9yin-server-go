// base.go 白板初值：没有任何来源时各槽的值。
//
// 全部取自官服抓包实测（取证文档 docs/combat/属性系统取证-官服0D与分层口径.md）：
//
//	0x0D 物化帧   五维基础位 = 3（完整引导-女 #487，真解码器解出）
//	0x10 登录段   四份抓包交叉验证：MaxHP = 70 + 2·Str + 7·Sta、MaxMP = 40 + 4·Ing + 1·Spi
//	             四个号逐个精确（97 / 122 / 131 / 4160 与 55 / 65 / 69 / 4033）
//
// 一条订正：威力、命中、闪避、暴击值、封劲、内功防御这些槽没有白板常数——
// 纯新号官服帧就是五维的推导值（MeleePower=3、PhyHit=3、Dodge=3、VaDef=2、
// MinMagicDef=1），没有 80 / 50 / 35 / 16 这一层。b-line 建号表那一套是对照
// 口径，官服帧里不成立。
//
// 外功防御、四系防御、招架耐力加成、各种 Add 位的白板都是 0：官服新号帧里
// 没有这些位，脱掉布衣后外功防御为 0。
package attrdef

import "strings"

const (
	sourceOfficial0D = "官服 0x0D 物化帧（完整引导-女 #487）"
	sourceOfficial10 = "官服 0x10 登录段（16 份抓包）"
)

// Base 一项白板初值。
type Base struct {
	Value float64
	// Source 出处说明。
	Source string
	// Official 出自官服口径（本表全部是）。
	Official bool
	// Note 备注：推导规则不明的项在这里说明。
	Note string
}

var baseValues = map[string]Base{
	// 五维基础位。
	"Str": {3, sourceOfficial0D, true, ""},
	"Dex": {3, sourceOfficial0D, true, ""},
	"Ing": {3, sourceOfficial0D, true, ""},
	"Spi": {3, sourceOfficial0D, true, ""},
	"Sta": {3, sourceOfficial0D, true, ""},

	// 资源与招架上限。
	"MaxHP":    {70, "官服 0x10：70 + 2·Str + 7·Sta，四个号逐个精确", true, ""},
	"MaxMP":    {40, "官服 0x10：40 + 4·Ing + 1·Spi，四个号逐个精确", true, ""},
	"MaxSP":    {50, sourceOfficial10, true, "无内功的新号帧值；运行内功时另加档位（官服帧另见 80 / 90 / 130），规则见 entergen/ragecap.go"},
	"MaxParry": {72, sourceOfficial10, true, "纯新号帧值；含五维推导还是固定值未明（五维加成 2/3/2/2/2 的号帧值 140，但含内功包分量）"},

	// 招架 / 化解与回复。
	"PhyParryDamRes":   {50, sourceOfficial10, true, ""},
	"MagicParryDamRes": {50, sourceOfficial10, true, ""},
	"ParryRatio":       {100, sourceOfficial10, true, ""},
	"HPHeartSpeed":     {5000, sourceOfficial10, true, "回复间隔，毫秒"},
	"MPHeartSpeed":     {5000, sourceOfficial10, true, "回复间隔，毫秒"},
	"HPUpSpeed":        {3, sourceOfficial10, true, "纯新号帧值；与体魄的关系未明（体魄 7 的号是 4、486 的号是 44）"},
	"MPUpSpeed":        {3, sourceOfficial10, true, "纯新号帧值；与罡气的关系未明（罡气 257 的号是 43）"},

	// 轻功。
	"MaxQingGongPoint":   {150, sourceOfficial0D, true, ""},
	"MaxGJQingGongPoint": {150, sourceOfficial0D, true, ""},

	// 伤害区间（纯新号，徒手）。
	"MinMeleeDamage": {3, sourceOfficial10, true, "有武器的号是武器区间（280 / 307），走装备直列"},
	"MaxMeleeDamage": {5, sourceOfficial10, true, ""},
	"MinShotDamage":  {1, sourceOfficial10, true, ""},
	"MaxShotDamage":  {1, sourceOfficial10, true, ""},
}

// baseOf 白板初值。名字以 Mul 结尾的协议倍率槽不在表里，白板是 1.0（官服帧
// 五系 DamageMul、ResumeMul、ResumeOnceMul 登录段都是 1.0——无加成即 1 倍）；
// 内部倍率槽（*ConsumeMul 等）不在这里给，由消费方定。
func baseOf(name string) (Base, bool) {
	if base, ok := baseValues[name]; ok {
		return base, true
	}
	if def, ok := defaultTable.ByName(name); ok && !def.Internal && def.Unit == UnitRatio && strings.HasSuffix(name, "Mul") {
		return Base{Value: 1, Source: sourceOfficial10, Official: true, Note: "倍率槽：无加成即 1 倍"}, true
	}
	return Base{}, false
}
