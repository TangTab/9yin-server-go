// zhenqi.go 真气系数与每日配额（share/skill/jingmai/zhenqi.ini）。
//
//	[power_zhenqi] <实力等级>=<每日真气配额>      官服新号 PowerLevel=1 → ZQPLValue=89040
//	[zhenqi_modify] damage_max / livepoint_max / lifepoint_max  单次入账折算上限
//	                damage_ratio 0.1 / livepoint_ratio 0.001 / lifepoint_ratio 0.01
//	                vip_ratio 5 / novip_ratio 1      名俊倍率
//	                random_min 0.8 / random_max 1.2   入账波动
package jingmaidata

import "strings"

// ZhenQi 真气系数表。
type ZhenQi struct {
	// Quota 实力等级 → 每日真气配额。
	Quota map[int32]int32
	// maxPower 配额表里最高的实力等级（超出按最高档）。
	maxPower int32
	// DamageMax 等三项单次入账的折算上限。
	DamageMax, LivepointMax, LifepointMax float64
	// DamageRatio 等三项折算比。
	DamageRatio, LivepointRatio, LifepointRatio float64
	// VIPRatio / NoVIPRatio 名俊与普通倍率。
	VIPRatio, NoVIPRatio float64
	// RandomMin / RandomMax 入账波动区间。
	RandomMin, RandomMax float64
}

// QuotaFor 实力等级的每日真气配额（表缺席 0；超出最高档按最高档）。
func (z ZhenQi) QuotaFor(powerLevel int32) int32 {
	if len(z.Quota) == 0 {
		return 0
	}
	if v, ok := z.Quota[powerLevel]; ok {
		return v
	}
	if powerLevel > z.maxPower {
		return z.Quota[z.maxPower]
	}
	return 0
}

// loadZhenQi zhenqi.ini。
func (c *Catalog) loadZhenQi(root string) {
	c.zhenQi = ZhenQi{
		Quota:       map[int32]int32{},
		DamageRatio: 0.1, LivepointRatio: 0.001, LifepointRatio: 0.01,
		VIPRatio: 5, NoVIPRatio: 1, RandomMin: 0.8, RandomMax: 1.2,
	}
	err := readItems(root, []string{"skill", "jingmai", "zhenqi.ini"}, func(section, key, value string) error {
		v, _ := atof(value)
		switch section {
		case "power_zhenqi":
			if level, ok := atoi32(key); ok && v > 0 {
				c.zhenQi.Quota[level] = int32(v)
				if level > c.zhenQi.maxPower {
					c.zhenQi.maxPower = level
				}
			}
		case "zhenqi_modify":
			switch strings.TrimSpace(key) {
			case "damage_max":
				c.zhenQi.DamageMax = v
			case "livepoint_max":
				c.zhenQi.LivepointMax = v
			case "lifepoint_max":
				c.zhenQi.LifepointMax = v
			case "damage_ratio":
				c.zhenQi.DamageRatio = v
			case "livepoint_ratio":
				c.zhenQi.LivepointRatio = v
			case "lifepoint_ratio":
				c.zhenQi.LifepointRatio = v
			case "vip_ratio":
				c.zhenQi.VIPRatio = v
			case "novip_ratio":
				c.zhenQi.NoVIPRatio = v
			case "random_min":
				c.zhenQi.RandomMin = v
			case "random_max":
				c.zhenQi.RandomMax = v
			}
		}
		return nil
	})
	if err != nil {
		c.missing("share/skill/jingmai/zhenqi.ini")
	}
}

// ZhenQiOf 真气系数表。
func (c *Catalog) ZhenQiOf() ZhenQi {
	if c == nil {
		return ZhenQi{}
	}
	return c.zhenQi
}
