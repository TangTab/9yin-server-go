package entergen

import (
	"testing"

	"github.com/lizhanyin/9yin-server-go/internal/clientdata"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

// bagEquipDomainOf 一行属性集里的装备域五位（部位 / 品质 / 等级 / 耐久 / 上限），按属性名
// 寻址；行上没带的位不在返回的表里。
func bagEquipDomainOf(t *testing.T, item rolestate.BagItem) map[string]PropertyValue {
	t.Helper()
	names := map[uint16]string{}
	for _, name := range []string{"EquipType", "ColorLevel", "Level", "Hardiness", "MaxHardiness"} {
		entry, ok := clientdata.PlayerProperty(name)
		if !ok {
			t.Fatalf("属性 %s 不在 2433 表", name)
		}
		names[entry.Index] = name
	}
	out := map[string]PropertyValue{}
	for _, p := range bagItemViewRow(item) {
		if name, ok := names[p.Index]; ok {
			out[name] = p.Value
		}
	}
	return out
}

// TestBagEquipRowValuesMatchRow BagEquipRowValues 与 bagItemViewRow 给装备页（ViewID 2）
// 的行发的装备域逐位相同：部位取行上存的值、品质 / 耐久未记回落、等级三级回落。两边各有
// 一份口径就是漂移之源——这里不写死数值，只钉「相等」。
func TestBagEquipRowValuesMatchRow(t *testing.T) {
	old := ItemStaticSource
	ItemStaticSource = func(configID string) (logic, funcPack, level int) {
		if configID == "jade_box" {
			return 0, 0, 8
		}
		return 0, 0, 0
	}
	t.Cleanup(func() { ItemStaticSource = old })

	for _, c := range []struct {
		name string
		item rolestate.BagItem
	}{
		{"全未记", rolestate.BagItem{ViewID: 2, ConfigID: "blade", EquipType: "Blade"}},
		{"部位空串照发", rolestate.BagItem{ViewID: 2, ConfigID: "blade"}},
		{"记了品质", rolestate.BagItem{ViewID: 2, ConfigID: "blade", EquipType: "Blade",
			ItemTraits: rolestate.ItemTraits{ColorLevel: 5}}},
		{"目录有等级", rolestate.BagItem{ViewID: 2, ConfigID: "jade_box", EquipType: "Treasure"}},
		{"实例等级压过目录", rolestate.BagItem{ViewID: 2, ConfigID: "jade_box", EquipType: "Treasure",
			ItemTraits: rolestate.ItemTraits{Level: 3}}},
		{"记了耐久", rolestate.BagItem{ViewID: 2, ConfigID: "blade", EquipType: "Blade",
			ItemTraits: rolestate.ItemTraits{Hardiness: 80, MaxHardiness: 120}}},
		{"有上限没当前值", rolestate.BagItem{ViewID: 2, ConfigID: "blade", EquipType: "Blade",
			ItemTraits: rolestate.ItemTraits{MaxHardiness: 150}}},
	} {
		row := bagEquipDomainOf(t, c.item)
		if len(row) != 5 {
			t.Fatalf("%s：装备页行应带装备域五位, got %d", c.name, len(row))
		}
		equipType, colorLevel, level, hardiness, maxHardiness := BagEquipRowValues(c.item)
		if row["EquipType"].Text != equipType || int(row["ColorLevel"].Int32) != colorLevel ||
			int(row["Level"].Byte) != level ||
			int(row["Hardiness"].Int32) != hardiness || int(row["MaxHardiness"].Int32) != maxHardiness {
			t.Errorf("%s：取面 %q|%d|%d|%d|%d 与行帧 %+v 不一致", c.name, equipType, colorLevel, level, hardiness, maxHardiness, row)
		}
	}

	// 目录钩子没挂：等级回落 0，品质 / 耐久照回落。
	ItemStaticSource = nil
	if equipType, colorLevel, level, hardiness, maxHardiness := BagEquipRowValues(rolestate.BagItem{ViewID: 2, ConfigID: "jade_box", EquipType: "Treasure"}); equipType != "Treasure" || level != 0 {
		t.Fatalf("没挂目录钩子: %q|%d|%d|%d|%d", equipType, colorLevel, level, hardiness, maxHardiness)
	}

	// 别的分类页（道具 1 / 材料 3 / 任务 4）的行帧不带装备域——gm bag 只给装备页的行
	// 这几位。哪天行帧给别的页也补了，这里会红：gmbag.go 的口径要跟着放开。
	for _, page := range []int{1, 3, 4} {
		item := rolestate.BagItem{ViewID: page, ConfigID: "blade", EquipType: "Blade", Amount: 3,
			ItemTraits: rolestate.ItemTraits{ColorLevel: 4, Level: 5, Hardiness: 80, MaxHardiness: 100}}
		if row := bagEquipDomainOf(t, item); len(row) != 0 {
			t.Errorf("分类页 %d 的行帧不该带装备域, got %+v", page, row)
		}
	}
}
