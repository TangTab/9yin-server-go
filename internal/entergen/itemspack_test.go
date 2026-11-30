package entergen

// 背包行目录联查钩子测试（官服 ViewAdd 十项口径，初始账号抓包样本：
// taskitem_9h LogicPack=4 FuncPack=1）。客户端 custom_delete_item 前的
// 删除闸门查行对象 QueryProp("LogicPack") → STATIC_DATA_ITEM_LOGIC
// CantDelete——行缺属性＝「不能丢弃」件拦不住、服务端静默拒收（2026-11-30
// 真机 61280：玉匣子 LogicPack=11 CantDelete=1 拖出丢弃零提示零反应）。
// 装备域 Level 同走目录真值（tips_func_equip get_desc_info 拼
// desc_<ConfigID>_<Level>——行发 0＝描述键错位 desc_…_0，玉匣子应为 8）。

import (
	"testing"

	"github.com/lizhanyin/9yin-server-go/internal/clientdata"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

var itemPackRowNames = []string{
	"ConfigID", "ItemType", "Amount", "MaxAmount", "BindStatus", "UniqueID",
	"EquipType", "MaxBuildCount", "CurBuildCount", "RecoverFlag", "ColorLevel",
	"Hardiness", "MaxHardiness", "Level", "Photo", "PropBuilt", "LogicPack", "FuncPack",
}

func rowPropsByName(t *testing.T, item rolestate.BagItem) map[string]PropertyValue {
	t.Helper()
	out := map[string]PropertyValue{}
	for _, p := range bagItemViewRow(item) {
		name := ""
		for _, n := range itemPackRowNames {
			if entry, ok := clientdata.PlayerProperty(n); ok && entry.Index == p.Index {
				name = n
				break
			}
		}
		if name == "" {
			t.Fatalf("idx %d 非物品行属性", p.Index)
		}
		out[name] = p.Value
	}
	return out
}

func TestBagItemViewRowPacks(t *testing.T) {
	prev := ItemStaticSource
	ItemStaticSource = func(configID string) (logic, funcPack, level int) {
		switch configID {
		case "SC_EQUIPBAG_taosha_1":
			return 11, 0, 8
		case "SC_EQUIPBAG_005":
			return 41, 0, 8
		case "taskitem_9h":
			return 4, 1, 0
		}
		return 0, 0, 0
	}
	t.Cleanup(func() { ItemStaticSource = prev })

	box := rowPropsByName(t, rolestate.BagItem{Slot: 1, ConfigID: "SC_EQUIPBAG_taosha_1", ViewID: 2, EquipType: ""})
	if got := box["LogicPack"].Int32; got != 11 {
		t.Fatalf("LogicPack=%d, want 11（玉匣子 30 天 CantDelete）", got)
	}
	if _, has := box["FuncPack"]; has {
		t.Fatalf("FuncPack 不应下发（目录无该属性）: %+v", box["FuncPack"])
	}
	plain := rowPropsByName(t, rolestate.BagItem{Slot: 2, ConfigID: "taskitem_9h", ViewID: 4})
	if got := plain["LogicPack"].Int32; got != 4 {
		t.Fatalf("LogicPack=%d, want 4", got)
	}
	if got := plain["FuncPack"].Int32; got != 1 {
		t.Fatalf("FuncPack=%d, want 1", got)
	}

	// 描述键位：装备页行 Level＝目录真值（desc_<ConfigID>_<Level>）。
	desc := rowPropsByName(t, rolestate.BagItem{Slot: 3, ConfigID: "SC_EQUIPBAG_005", ViewID: 2, EquipType: ""})
	if got := desc["Level"].Byte; got != 8 {
		t.Fatalf("Level=%d, want 8（desc_sc_equipbag_005_8）", got)
	}
	// 纸娃娃行同口径。
	doll := equipItemViewRow(rolestate.EquipItem{Slot: 22, ConfigID: "SC_EQUIPBAG_005", EquipType: "Weapon"})
	dollLevel := byte(0)
	for _, p := range doll {
		if entry, ok := clientdata.PlayerProperty("Level"); ok && entry.Index == p.Index {
			dollLevel = p.Value.Byte
		}
	}
	if dollLevel != 8 {
		t.Fatalf("纸娃娃 Level=%d, want 8", dollLevel)
	}

	// 钩子 nil / 未命中＝旧行为：行不带两项、Level 回落 0。
	ItemStaticSource = nil
	bare := bagItemViewRow(rolestate.BagItem{Slot: 4, ConfigID: "x", ViewID: 1})
	if len(bare) != 6 {
		t.Fatalf("nil 钩子行属性数=%d, want 6", len(bare))
	}
	bareEquip := bagItemViewRow(rolestate.BagItem{Slot: 5, ConfigID: "x", ViewID: 2, EquipType: "Weapon"})
	for _, p := range bareEquip {
		if entry, ok := clientdata.PlayerProperty("Level"); ok && entry.Index == p.Index && p.Value.Byte != 0 {
			t.Fatalf("未命中目录 Level 应回落 0, got %d", p.Value.Byte)
		}
	}
}
