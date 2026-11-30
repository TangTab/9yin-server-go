package rolestate

// equipinstance_test.go 物品实例属性面（装备系统模型设计书 §四）：获取时生成的唯一 ID、
// 实例字段的存档兼容。

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

// TestNewItemUID 获取时生成的实例唯一 ID：官方形状 {roleUID}-001-{unix}-{序}，序号
// 随行身份推进——两件同模板的装备 ID 不同（裁决 Q-E7）。
func TestNewItemUID(t *testing.T) {
	st := RoleState{RoleUID: "ROLE1", Equips: StarterEquips(1, "ROLE1", 1000)}
	if uid := st.NewItemUID(2000); uid != "ROLE1-001-2000-0004" {
		t.Errorf("首个新 UID = %q, want ROLE1-001-2000-0004（已有三件，序号 4）", uid)
	}
	// 入包（行身份取同一个序号）后下一件再推进。
	seq := st.NextItemSeq()
	st.BagItems = append(st.BagItems, BagItem{Seq: seq, UID: st.NewItemUID(2000), ConfigID: "cloth_b0003"})
	st.BagItems = append(st.BagItems, BagItem{Seq: st.NextItemSeq(), UID: st.NewItemUID(2000), ConfigID: "cloth_b0003"})
	if a, b := st.BagItems[0].UID, st.BagItems[1].UID; a == b || a != "ROLE1-001-2000-0004" || b != "ROLE1-001-2000-0005" {
		t.Errorf("两件同模板的 UID = %q / %q, want …-0004 / …-0005", a, b)
	}
	// 旧档没有 RoleUID：从已有物品的 UID 前缀回落；再没有用 "0"。
	legacy := RoleState{Equips: StarterEquips(2, "R2", 1)}
	if uid := legacy.NewItemUID(9); !strings.HasPrefix(uid, "R2-001-9-") {
		t.Errorf("旧档的 UID = %q, want 前缀 R2-001-9-", uid)
	}
	bare := RoleState{}
	if uid := bare.NewItemUID(9); !strings.HasPrefix(uid, "0-001-9-") {
		t.Errorf("无角色的 UID = %q, want 前缀 0-001-9-", uid)
	}
}

// TestItemTraitsJSON 实例字段的存档兼容：旧档（没有这些键）读成零值、原有键照读；
// 新档落键并能原样读回；零值不落键。
func TestItemTraitsJSON(t *testing.T) {
	var old BagItem
	if err := json.Unmarshal([]byte(`{"slot":1,"configID":"x","equipType":"Cloth","colorLevel":3}`), &old); err != nil {
		t.Fatal(err)
	}
	if old.ColorLevel != 3 || !reflect.DeepEqual(old.ItemTraits, ItemTraits{ColorLevel: 3}) {
		t.Errorf("旧档读回 = %+v, want 只有 colorLevel=3", old)
	}
	fresh := BagItem{Slot: 2, ConfigID: "w", EquipType: "Weapon", UID: "R-001-1-0001", ItemTraits: ItemTraits{
		ColorLevel: 6, Props: []string{"13047", "13047"}, Skills: []string{"4666"}, Skin: "cloth_b0002",
		Hardiness: 80, MaxHardiness: 120, BuildCount: 2, MaxBuildCount: 2, Bind: 1,
	}}
	raw, err := MarshalRoleState(RoleState{BagItems: []BagItem{fresh}, Equips: []EquipItem{{Slot: 22, ConfigID: "w", ItemTraits: fresh.ItemTraits}}})
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{`"colorLevel":6`, `"props":["13047","13047"]`, `"skills":["4666"]`, `"skin":"cloth_b0002"`,
		`"hardiness":80`, `"maxHardiness":120`, `"buildCount":2`, `"maxBuildCount":2`, `"bind":1`} {
		if !strings.Contains(raw, key) {
			t.Errorf("存档缺 %s: %s", key, raw)
		}
	}
	back, err := UnmarshalRoleState(raw)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(back.BagItems, []BagItem{fresh}) {
		t.Errorf("背包行读回 = %+v, want %+v", back.BagItems[0], fresh)
	}
	if len(back.Equips) != 1 || !reflect.DeepEqual(back.Equips[0].ItemTraits, fresh.ItemTraits) || back.Equips[0].Slot != 22 {
		t.Errorf("装备行读回 = %+v", back.Equips)
	}
	plain, _ := MarshalRoleState(RoleState{BagItems: []BagItem{{Slot: 1, ConfigID: "x"}}})
	for _, key := range []string{"props", "skin", "hardiness", "buildCount", "bind"} {
		if strings.Contains(plain, key) {
			t.Errorf("零值不该落键 %q: %s", key, plain)
		}
	}
}
