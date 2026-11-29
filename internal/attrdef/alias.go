// alias.go 别名表：属性包里写错或旧写法的属性名 → 协议表里的名字。
//
// 只收语义显然的拼写变体。每条的目标都在协议表里（New 校验）。形近不同义
// 的旧名不在这里，见 attrdef.go 头注释。
package attrdef

var aliases = map[string]string{
	"MelePowerAdd":   "MeleePowerAdd",
	"DxeAdd":         "DexAdd",
	"phyDefAdd":      "PhyDefAdd",
	"Stradd":         "StrAdd",
	"StaAd":          "StaAdd",
	"MaxHPadd":       "MaxHPAdd",
	"MagicVaProAdd":  "MagicVaProbAdd",
	"MagicProVaAdd":  "MagicVaProbAdd",
	"MagicProbVaAdd": "MagicVaProbAdd",
	"PhyProVaAdd":    "PhyVaProbAdd",
	"PhyProbVaAdd":   "PhyVaProbAdd",
	"PhyDamgeMul":    "PhyDamageMul",
	"JuiDamageMul":   "JujDamageMul",
	"shotPowerAdd":   "ShotPowerAdd",
	"MpResumeMul":    "MPResumeMul",
	"SpeedRadio":     "SpeedRatio",
	"WalkSpeedAd":    "WalkSpeedAdd",
	"RunSpeedAd":     "RunSpeedAdd",

	// 下面两条字形有歧义，由所在包的其它行定：
	// SqiAdd 出现在「全属性提高 10%」包（proppack 96024），五维行里独缺罡气；
	// SraAdd 出现在「师徒 BUFF2」包（97027），五维行里独缺体魄——按字形更像
	// StrAdd，不能按字形映射。
	"SqiAdd": "SpiAdd",
	"SraAdd": "StaAdd",
}
