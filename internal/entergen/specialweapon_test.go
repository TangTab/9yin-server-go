package entergen

// specialweapon_test.go 特殊武器（镇派兵器 / 倚天剑）的物品行：实例没有词条时模板包走
// 记录行通道（PropModifyPackRec / SkillModifyPackRec，倒序单行帧）、行上带模板的
// EffectPackID、不发 PropBuilt；实例已烙词条的仍以实例为准。

import (
	"encoding/binary"
	"testing"

	"github.com/lizhanyin/9yin-server-go/internal/clientdata"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

// withSpecialWeapons 登记三把合成的特殊武器（冷月刀 / 倚天剑的模板面，另加一把模板没写
// 特效包的），结束后撤销。
func withSpecialWeapons(t *testing.T) {
	t.Helper()
	SetSpecialWeaponPacks(func(configID string) (SpecialWeaponPacks, bool) {
		switch configID {
		case "blade_zp":
			return SpecialWeaponPacks{Props: []string{"95258", "95259", "95252", "95253"}, Skills: []string{"9659", "9679"}, EffectPack: 1715}, true
		case "sword_ytj":
			return SpecialWeaponPacks{Props: []string{"95510", "95511", "95512", "95513"}, EffectPack: 1029}, true
		case "blade_plain":
			return SpecialWeaponPacks{Props: []string{"95258"}}, true
		}
		return SpecialWeaponPacks{}, false
	})
	t.Cleanup(func() { SetSpecialWeaponPacks(nil) })
}

// rowNames 一行属性集里各属性名的值（数值位给数值、串位给串）。
func rowNames(t *testing.T, props []ViewProperty) (nums map[string]float64, strs map[string]string) {
	t.Helper()
	nums, strs = map[string]float64{}, map[string]string{}
	for _, p := range props {
		entry, ok := clientdata.PropertyByIndex(int(p.Index))
		if !ok {
			t.Fatalf("属性下标 %d 不在官方表", p.Index)
		}
		switch p.Value.kind {
		case 7:
			strs[entry.Name] = p.Value.Text
		case 1:
			nums[entry.Name] = float64(p.Value.Byte)
		default:
			nums[entry.Name] = float64(p.Value.Int32)
		}
	}
	return nums, strs
}

// recordRows 一帧 0x11 物品记录行的（表下标, 列值）。
func recordRow(t *testing.T, frame []byte) (record uint16, value uint32) {
	t.Helper()
	if frame[0] != 0x11 || frame[1] != 1 {
		t.Fatalf("记录帧应为 0x11 target=1: % x", frame[:2])
	}
	if row, count := binary.LittleEndian.Uint16(frame[12:]), binary.LittleEndian.Uint16(frame[14:]); row != 0 || count != 1 {
		t.Fatalf("记录帧应是在行 0 加一行: row=%d count=%d", row, count)
	}
	return binary.LittleEndian.Uint16(frame[10:]), binary.LittleEndian.Uint32(frame[16:])
}

func TestSpecialWeaponRowsCarryTemplatePacks(t *testing.T) {
	withSpecialWeapons(t)
	prop, skill := recIndexOf(t, "PropModifyPackRec"), recIndexOf(t, "SkillModifyPackRec")

	// 行属性：带模板的 EffectPackID、不带 PropBuilt。背包行与纸娃娃行同口径。
	for name, props := range map[string][]ViewProperty{
		"背包行":  bagItemViewRow(rolestate.BagItem{Slot: 7, ConfigID: "blade_zp", ItemType: 101, EquipType: "Weapon", ViewID: 2}),
		"纸娃娃行": equipItemViewRow(rolestate.EquipItem{Slot: 22, ConfigID: "blade_zp", ItemType: 101, EquipType: "Weapon"}),
	} {
		nums, strs := rowNames(t, props)
		if nums["EffectPackID"] != 1715 {
			t.Errorf("%s：EffectPackID = %v, want 1715（镇派兵器特效包）", name, nums["EffectPackID"])
		}
		if _, has := strs["PropBuilt"]; has {
			t.Errorf("%s：模板包走记录行，不该再发 PropBuilt（两套同发 tooltip 渲染两遍）", name)
		}
	}

	// 入包帧组：0x19 预清 + 0x18 行 + 0x19 镜像清位 + 记录行（属性包倒序、招式包倒序在后）。
	frames, err := BagItemPushFrames(rolestate.BagItem{Slot: 7, ConfigID: "blade_zp", ItemType: 101, EquipType: "Weapon", ViewID: 2, Amount: 1})
	if err != nil {
		t.Fatal(err)
	}
	if len(frames) != 3+6 {
		t.Fatalf("入包帧组 = %d 帧, want 9（3 + 4 属性包 + 2 招式包）", len(frames))
	}
	want := []struct {
		record uint16
		value  uint32
	}{{prop, 95253}, {prop, 95252}, {prop, 95259}, {prop, 95258}, {skill, 9679}, {skill, 9659}}
	for i, w := range want {
		f := frames[3+i]
		if obj, own := binary.LittleEndian.Uint32(f[2:]), binary.LittleEndian.Uint32(f[6:]); obj != 121 || own != 7 {
			t.Fatalf("记录帧 %d 寻址 = 视图 %d / 槽 %d, want 121 / 7", i, obj, own)
		}
		if record, value := recordRow(t, f); record != w.record || value != w.value {
			t.Errorf("记录帧 %d = (rec %d, %d), want (rec %d, %d)", i, record, value, w.record, w.value)
		}
	}

	// 穿戴帧组：0x18 纸娃娃行 + 记录行，寻址视图 1 / 槽 22。
	frames, err = EquipRowPushFrames(rolestate.EquipItem{Slot: 22, ConfigID: "blade_zp", ItemType: 101, EquipType: "Weapon"})
	if err != nil {
		t.Fatal(err)
	}
	if len(frames) != 1+6 {
		t.Fatalf("穿戴帧组 = %d 帧, want 7", len(frames))
	}
	for i, w := range want {
		f := frames[1+i]
		if obj, own := binary.LittleEndian.Uint32(f[2:]), binary.LittleEndian.Uint32(f[6:]); obj != uint32(equipDollView) || own != 22 {
			t.Fatalf("记录帧 %d 寻址 = 视图 %d / 槽 %d, want %d / 22", i, obj, own, equipDollView)
		}
		if record, value := recordRow(t, f); record != w.record || value != w.value {
			t.Errorf("穿戴记录帧 %d = (rec %d, %d), want (rec %d, %d)", i, record, value, w.record, w.value)
		}
	}

	// 掉落箱这类任意视窗的单格行同样带记录行。
	frames, err = ViewItemPushFrames(80, 3, rolestate.BagItem{Slot: 3, ConfigID: "blade_zp", ItemType: 101, EquipType: "Weapon", ViewID: 2, Amount: 1})
	if err != nil {
		t.Fatal(err)
	}
	if len(frames) != 1+6 || binary.LittleEndian.Uint32(frames[1][2:]) != 80 {
		t.Fatalf("视窗行帧组 = %d 帧（首记录行视图 %d）, want 7 帧 / 视图 80", len(frames), binary.LittleEndian.Uint32(frames[1][2:]))
	}

	// 倚天剑：只有 4 条属性包、没有招式包；特效包 1029。
	nums, _ := rowNames(t, equipItemViewRow(rolestate.EquipItem{Slot: 22, ConfigID: "sword_ytj", ItemType: 102, EquipType: "Weapon"}))
	if nums["EffectPackID"] != 1029 {
		t.Errorf("倚天剑 EffectPackID = %v, want 1029", nums["EffectPackID"])
	}
	frames, err = EquipRowPushFrames(rolestate.EquipItem{Slot: 22, ConfigID: "sword_ytj", ItemType: 102, EquipType: "Weapon"})
	if err != nil {
		t.Fatal(err)
	}
	if len(frames) != 1+4 {
		t.Fatalf("倚天剑穿戴帧组 = %d 帧, want 5", len(frames))
	}
	for i, value := range []uint32{95513, 95512, 95511, 95510} {
		if record, v := recordRow(t, frames[1+i]); record != prop || v != value {
			t.Errorf("倚天剑记录帧 %d = (rec %d, %d), want (PropModifyPackRec, %d)", i, record, v, value)
		}
	}

	// 模板没写特效包的：词条照走记录行，行上不发 EffectPackID（不发 0）。
	plainNums, plainStrs := rowNames(t, equipItemViewRow(rolestate.EquipItem{Slot: 22, ConfigID: "blade_plain", ItemType: 101, EquipType: "Weapon"}))
	if _, has := plainNums["EffectPackID"]; has {
		t.Error("模板没有特效包就不发 EffectPackID")
	}
	if _, has := plainStrs["PropBuilt"]; has {
		t.Error("没特效包的特殊武器也不发 PropBuilt")
	}
	if frames, err = EquipRowPushFrames(rolestate.EquipItem{Slot: 22, ConfigID: "blade_plain", ItemType: 101, EquipType: "Weapon"}); err != nil || len(frames) != 1+1 {
		t.Fatalf("无特效包的穿戴帧组 = %d 帧（err %v）, want 2", len(frames), err)
	}
	if record, value := recordRow(t, frames[1]); record != prop || value != 95258 {
		t.Errorf("无特效包的记录帧 = (rec %d, %d), want (PropModifyPackRec, 95258)", record, value)
	}
}

func TestSpecialWeaponInstanceAffixesWin(t *testing.T) {
	withSpecialWeapons(t)
	prop, skill := recIndexOf(t, "PropModifyPackRec"), recIndexOf(t, "SkillModifyPackRec")
	// 实例已烙词条（生成时含模板默认包）：行发 PropBuilt、不发 EffectPackID，记录行只发实例词条
	// ——与面板的「实例权威」同规则，模板包不再叠一份。
	item := rolestate.BagItem{Slot: 7, ConfigID: "blade_zp", ItemType: 101, EquipType: "Weapon", ViewID: 2,
		ItemTraits: rolestate.ItemTraits{Props: []string{"62992"}, Skills: []string{"3001"}}}
	nums, strs := rowNames(t, bagItemViewRow(item))
	if strs["PropBuilt"] != "1,62992;2,3001;" {
		t.Errorf("PropBuilt = %q, want 实例词条串", strs["PropBuilt"])
	}
	if _, has := nums["EffectPackID"]; has {
		t.Error("发了 PropBuilt 就不发 EffectPackID（两位互斥）")
	}
	frames, err := BagItemPushFrames(item)
	if err != nil {
		t.Fatal(err)
	}
	if len(frames) != 5 {
		t.Fatalf("帧组 = %d, want 5（3 + 实例的 1 属性 + 1 招式）", len(frames))
	}
	if record, value := recordRow(t, frames[3]); record != prop || value != 62992 {
		t.Errorf("记录帧 3 = (rec %d, %d), want (PropModifyPackRec, 62992)", record, value)
	}
	if record, value := recordRow(t, frames[4]); record != skill || value != 3001 {
		t.Errorf("记录帧 4 = (rec %d, %d), want (SkillModifyPackRec, 3001)", record, value)
	}
}

func TestSpecialWeaponRowsNeedHook(t *testing.T) {
	// 没登记取面 / 不是特殊武器：行与记录行都不带词条面（原行为）。
	SetSpecialWeaponPacks(nil)
	for name, props := range map[string][]ViewProperty{
		"没登记·背包行":  bagItemViewRow(rolestate.BagItem{Slot: 7, ConfigID: "blade_zp", ItemType: 101, EquipType: "Weapon", ViewID: 2}),
		"没登记·纸娃娃行": equipItemViewRow(rolestate.EquipItem{Slot: 22, ConfigID: "blade_zp", ItemType: 101, EquipType: "Weapon"}),
	} {
		nums, strs := rowNames(t, props)
		if _, has := nums["EffectPackID"]; has {
			t.Errorf("%s：不该带 EffectPackID", name)
		}
		if _, has := strs["PropBuilt"]; has {
			t.Errorf("%s：不该带 PropBuilt", name)
		}
	}
	if frames, err := BagItemPushFrames(rolestate.BagItem{Slot: 7, ConfigID: "blade_zp", ItemType: 101, EquipType: "Weapon", ViewID: 2}); err != nil || len(frames) != 3 {
		t.Fatalf("没登记时入包帧组 = %d 帧（err %v）, want 3", len(frames), err)
	}
	withSpecialWeapons(t)
	nums, strs := rowNames(t, bagItemViewRow(rolestate.BagItem{Slot: 7, ConfigID: "sword_60501", ItemType: 102, EquipType: "Weapon", ViewID: 2}))
	if _, has := nums["EffectPackID"]; has {
		t.Error("普通装备（取面不认）不该带 EffectPackID")
	}
	if _, has := strs["PropBuilt"]; has {
		t.Error("普通装备不该带 PropBuilt")
	}
	if frames, err := EquipRowPushFrames(rolestate.EquipItem{Slot: 22, ConfigID: "sword_60501", ItemType: 102, EquipType: "Weapon"}); err != nil || len(frames) != 1 {
		t.Fatalf("普通装备穿戴帧组 = %d 帧（err %v）, want 1", len(frames), err)
	}
}
