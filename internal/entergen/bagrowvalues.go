package entergen

import "github.com/lizhanyin/9yin-server-go/internal/rolestate"

// BagEquipRowValues 装备页背包行的装备域在行帧上的取值——bagItemViewRow 只给装备页
// （ViewID 2）的行补的那几位，同一口径：部位取行上存的 EquipType，品质未记（≤0）
// 回落 1，等级＝实例等级 > 目录真值 > 0，耐久未记回落 100 / 100（instanceHardiness）。
// 开光位不在这里（走 equipBuildOf）。gm bag 列背包拿它显示客户端看到的值；别的分类页的
// 行帧不带这几位。TestBagEquipRowValuesMatchRow 把这两处钉在一起。
func BagEquipRowValues(item rolestate.BagItem) (equipType string, colorLevel, level, hardiness, maxHardiness int) {
	var catalogLevel int
	if ItemStaticSource != nil {
		_, _, catalogLevel = ItemStaticSource(item.ConfigID)
	}
	colorLevel = item.ColorLevel
	if colorLevel <= 0 {
		colorLevel = 1
	}
	hardiness32, maxHardiness32 := instanceHardiness(item.ItemTraits)
	return item.EquipType, colorLevel, itemLevelOf(item.ItemTraits, catalogLevel), int(hardiness32), int(maxHardiness32)
}
