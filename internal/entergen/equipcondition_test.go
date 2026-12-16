package entergen

// equipcondition_test.go 内功常驻 buff 的「按已穿武器类型生效」条件属性包进面板
//（buff_varprop 的 @EquipModifyPackRec → modifypack/equippack）：行限定 EquipType /
// ItemType，对当前已穿装备判定。真实数据：锦衣三内 ng_jz_003 的 6–15 级挂
// buf_ng_jz_003 一档——单手剑（102，包 83）与双手剑（105，包 422）各「武器攻击力 +13」。

import (
	"reflect"
	"testing"

	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

// registerNeiGongEquipPacks 用真实内功目录登记条件属性包取面（宿主同款）。
func registerNeiGongEquipPacks(t *testing.T, h *realNeiGongHost) {
	t.Helper()
	prev := neiGongEquipPacks.Load()
	t.Cleanup(func() { neiGongEquipPacks.Store(prev) })
	SetNeiGongEquipPacks(func(book rolestate.NeiGongBook) ([]string, bool) {
		staticData := int32(book.StaticData)
		if staticData == 0 {
			if meta, found := h.cat.BookMetaOf(book.ConfigID); found {
				staticData = meta.StaticData
			}
		}
		return h.cat.RunningEquipPacks(staticData, int32(book.Level)), true
	})
}

func TestNeiGongEquipPacksInPanel(t *testing.T) {
	h := newRealNeiGongHost(t)
	registerNeiGongEquipPacks(t, h)
	st, book := h.state("ng_jz_003", 6)
	// 面板取面登记的是目录合成值（newRealNeiGongHost 把资源取面置空 → 走行通路）。
	minDamage := func(worn []rolestate.EquipItem) float64 {
		state := st
		state.Equips = worn
		return PanelOf(state, book).Snapshot().X("MinMeleeDamage")
	}
	base := minDamage(nil)
	for _, tc := range []struct {
		name string
		worn []rolestate.EquipItem
		want float64 // 相对空手的武器区间增量
	}{
		{"没穿武器：条件包不生效", nil, 0},
		{"双手剑（ItemType 105）：+13", []rolestate.EquipItem{{Slot: 22, ConfigID: "x", EquipType: "Weapon", ItemType: 105}}, 13},
		{"单手剑（ItemType 102）：+13", []rolestate.EquipItem{{Slot: 22, ConfigID: "x", EquipType: "Weapon", ItemType: 102}}, 13},
		{"刀（ItemType 101）：不在条件内", []rolestate.EquipItem{{Slot: 22, ConfigID: "x", EquipType: "Weapon", ItemType: 101}}, 0},
		{"EquipType 不符（衣服ItemType 105 也不算）", []rolestate.EquipItem{{Slot: 3, ConfigID: "x", EquipType: "Cloth", ItemType: 105}}, 0},
		{"EquipType 大小写不敏感", []rolestate.EquipItem{{Slot: 22, ConfigID: "x", EquipType: "weapon", ItemType: 105}}, 13},
	} {
		if got := minDamage(tc.worn) - base; got != tc.want {
			t.Errorf("%s：MinMeleeDamage 增量 = %g, want %g", tc.name, got, tc.want)
		}
	}
	// 高一档：16 级 +18；常规内功（坐忘功）没有条件包。
	st16, book16 := h.state("ng_jz_003", 16)
	base16 := PanelOf(st16, book16).Snapshot().X("MinMeleeDamage")
	st16.Equips = []rolestate.EquipItem{{Slot: 22, ConfigID: "x", EquipType: "Weapon", ItemType: 105}}
	if got := PanelOf(st16, book16).Snapshot().X("MinMeleeDamage") - base16; got != 18 {
		t.Errorf("16 级双手剑：MinMeleeDamage 增量 = %g, want 18", got)
	}
	jh, jhBook := h.state("ng_jh_001", 6)
	jh.Equips = []rolestate.EquipItem{{Slot: 22, ConfigID: "x", EquipType: "Weapon", ItemType: 105}}
	jhBase, _ := h.state("ng_jh_001", 6)
	if a, b := PanelOf(jh, jhBook).Snapshot().X("MinMeleeDamage"), PanelOf(jhBase, jhBook).Snapshot().X("MinMeleeDamage"); a != b {
		t.Errorf("坐忘功不该有条件包: %g vs %g", a, b)
	}
	// 取面撤销：条件包不计入。
	SetNeiGongEquipPacks(nil)
	state := st
	state.Equips = []rolestate.EquipItem{{Slot: 22, ConfigID: "x", EquipType: "Weapon", ItemType: 105}}
	if got := PanelOf(state, book).Snapshot().X("MinMeleeDamage") - base; got != 0 {
		t.Errorf("撤销取面后增量 = %g, want 0", got)
	}
	if packs := h.cat.RunningEquipPacks(19, 6); !reflect.DeepEqual(packs, []string{"83", "422"}) {
		t.Errorf("目录取面 = %v, want [83 422]", packs)
	}
}

// TestPropBuiltOnItemRows 实例词条在装备行上的串（参考服口径，官服帧待核）：属性词条
// "1,<包>;"、招式词条 "2,<包>;"，按引用次序；没有词条不发 PropBuilt，道具页行也不发。
func TestPropBuiltOnItemRows(t *testing.T) {
	traits := rolestate.ItemTraits{Props: []string{"8530", "8530"}, Skills: []string{"4666"}}
	builtOf := func(props []ViewProperty) (string, bool) {
		for _, prop := range props {
			if prop.Index == playerIdx("PropBuilt") {
				return prop.Value.Text, true
			}
		}
		return "", false
	}
	for name, props := range map[string][]ViewProperty{
		"背包装备行": bagItemViewRow(rolestate.BagItem{ViewID: 2, ConfigID: "w", EquipType: "Weapon", ItemTraits: traits}),
		"纸娃娃行":  equipItemViewRow(rolestate.EquipItem{Slot: 22, ConfigID: "w", EquipType: "Weapon", ItemTraits: traits}),
	} {
		if got, ok := builtOf(props); !ok || got != "1,8530;1,8530;2,4666;" {
			t.Errorf("%s PropBuilt = %q,%t, want %q,true", name, got, ok, "1,8530;1,8530;2,4666;")
		}
	}
	for name, props := range map[string][]ViewProperty{
		"没有词条的装备行": bagItemViewRow(rolestate.BagItem{ViewID: 2, ConfigID: "cloth_b0001", EquipType: "Cloth"}),
		"道具页行":     bagItemViewRow(rolestate.BagItem{ViewID: 1, ConfigID: "x", ItemTraits: traits}),
	} {
		if got, ok := builtOf(props); ok {
			t.Errorf("%s 不该带 PropBuilt: %q", name, got)
		}
	}
	if got := propBuiltOf(nil, nil, []string{"1"}); got != "2,1;" {
		t.Errorf("只有招式词条 = %q, want %q", got, "2,1;")
	}
	if got := propBuiltOf([]string{"2,3506;", "1,13242;"}, []string{"8530"}, []string{"4666"}); got != "2,3506;;1,13242;;" {
		t.Errorf("开光词条优先 = %q", got)
	}
	if got := propBuiltOf(nil, nil, nil); got != "" {
		t.Errorf("没有词条 = %q, want 空", got)
	}
}
