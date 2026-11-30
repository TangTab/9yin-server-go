package entergen

// treasureframe_test.go 异宝帧面：三张宝物记录行 / 预览行的字节布局（target=1、
// 倒序、LE 偏移、col8 槽号）、0x10 ping、0x13/0x14 的 target 变体、宝物行的专属
// 视图属性、与普通装备的记录行互斥、宝物词条经既有 equipSource 进面板。
// 口径对照参考服 9yin-go-server2 的 treasure_records_test.go / treasure_recast_test.go。

import (
	"encoding/binary"
	"math"
	"os"
	"path/filepath"
	"testing"

	"github.com/lizhanyin/9yin-server-go/internal/clientdata"
	"github.com/lizhanyin/9yin-server-go/internal/modifypack"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

func recIndexOf(t *testing.T, name string) uint16 {
	t.Helper()
	return clientdata.MustRecordIndexByName(name)
}

// recordFrameRecordIndex 0x11/0x13/0x14 帧的记录表下标（偏移 10 的 u16）。
func recordFrameRecordIndex(frame []byte) uint16 {
	return binary.LittleEndian.Uint16(frame[10:])
}

func TestTreasureRecordFramesLayout(t *testing.T) {
	st := &rolestate.TreasureState{
		RandomProps: []rolestate.TreasureProp{
			{ID: 0, Value: 364, Lock: 1, Flag: 0, ReviseLevel: 0, RevisePower: 0},
			{ID: 14, Value: 2},
		},
		RandomSkills: []rolestate.TreasureSkill{{ID: 12, Value: 35, TaoLuType: 0}, {ID: 40, Value: 11, TaoLuType: 2}},
		Temp:         []rolestate.TreasureTemp{{Type: 0, ID: 40, Value: 11, Flag: 2}},
	}
	frames, err := TreasureRecordFrames(121, 3, st)
	if err != nil {
		t.Fatal(err)
	}
	if len(frames) != 2+2+1+1 {
		t.Fatalf("帧数 = %d, want 2 属性行 + 2 招式行 + 清表 + 1 预览行", len(frames))
	}
	randomProp, randomSkill, temp := recIndexOf(t, "RandomPropRec"), recIndexOf(t, "RandomSkillRec"), recIndexOf(t, "TempTersureRec")
	if randomProp == randomSkill || randomSkill == temp {
		t.Fatalf("三张表下标不该相同: %d %d %d", randomProp, randomSkill, temp)
	}
	// 第一帧＝最后一条属性行（倒序）：[11][01][obj][own][rec][row 0][n 1]{int32,f64,int32×4}。
	f := frames[0]
	if len(f) != 16+4+8+4*4 || f[0] != 0x11 || f[1] != 1 {
		t.Fatalf("属性行帧头错: len=%d % x", len(f), f[:16])
	}
	if binary.LittleEndian.Uint32(f[2:]) != 121 || binary.LittleEndian.Uint32(f[6:]) != 3 ||
		recordFrameRecordIndex(f) != randomProp || binary.LittleEndian.Uint16(f[12:]) != 0 || binary.LittleEndian.Uint16(f[14:]) != 1 {
		t.Fatalf("属性行寻址错: % x", f[:16])
	}
	if id := int32(binary.LittleEndian.Uint32(f[16:])); id != 14 {
		t.Fatalf("倒序：首帧应是 prop[1]（id 14），得 %d", id)
	}
	if v := math.Float64frombits(binary.LittleEndian.Uint64(f[20:])); v != 2 {
		t.Fatalf("prop[1].Value = %v", v)
	}
	f = frames[1]
	if id := int32(binary.LittleEndian.Uint32(f[16:])); id != 0 {
		t.Fatalf("第二帧应是 prop[0]（id 0），得 %d", id)
	}
	if v := math.Float64frombits(binary.LittleEndian.Uint64(f[20:])); v != 364 {
		t.Fatalf("prop[0].Value = %v", v)
	}
	if lock := binary.LittleEndian.Uint32(f[28:]); lock != 1 {
		t.Fatalf("col2 Lock = %d, want 1", lock)
	}
	// 招式行：[int32 id][int32 skillId][f64 value][int32 taoluType]，倒序。
	f = frames[2]
	if recordFrameRecordIndex(f) != randomSkill || len(f) != 16+20 {
		t.Fatalf("招式行帧错: rec=%d len=%d", recordFrameRecordIndex(f), len(f))
	}
	if id := int32(binary.LittleEndian.Uint32(f[16:])); id != 40 {
		t.Fatalf("招式行倒序：首帧应是 skills[1]（id 40），得 %d", id)
	}
	if skillID := int32(binary.LittleEndian.Uint32(f[20:])); skillID != 0 {
		t.Fatalf("col1 SkillID 必须为 0，得 %d", skillID)
	}
	if tl := int32(binary.LittleEndian.Uint32(f[32:])); tl != 2 {
		t.Fatalf("col3 TaoLuType = %d, want 2", tl)
	}
	if id := int32(binary.LittleEndian.Uint32(frames[3][16:])); id != 12 {
		t.Fatalf("第二招式帧应是 skills[0]（id 12），得 %d", id)
	}
	// 预览：先 0x14 清表（target=1、保留 obj/own），再倒序补行；col8＝槽号。
	f = frames[4]
	if len(f) != 12 || f[0] != 0x14 || f[1] != 1 || binary.LittleEndian.Uint32(f[2:]) != 121 ||
		binary.LittleEndian.Uint32(f[6:]) != 3 || recordFrameRecordIndex(f) != temp {
		t.Fatalf("清表帧错: % x", f)
	}
	f = frames[5]
	if len(f) != 16+4+4+8+4*5 || recordFrameRecordIndex(f) != temp {
		t.Fatalf("预览行帧错: len=%d", len(f))
	}
	if typ := int32(binary.LittleEndian.Uint32(f[16:])); typ != 0 {
		t.Fatalf("预览行 Type = %d, want 0（招式）", typ)
	}
	// col8（skill_flag）＝Flag：参考服这里写死 0，副套路「指定后效果」永远空白。
	if flag := binary.LittleEndian.Uint32(f[48:]); flag != 2 {
		t.Fatalf("col8 skill_flag = %d, want 2", flag)
	}
}

func TestTreasureRecordFramesWithoutTempOmitClear(t *testing.T) {
	st := &rolestate.TreasureState{RandomProps: []rolestate.TreasureProp{{ID: 0, Value: 100}}}
	frames, err := TreasureRecordFrames(121, 1, st)
	if err != nil {
		t.Fatal(err)
	}
	if len(frames) != 1 || frames[0][0] != 0x11 {
		t.Fatalf("无预览不该发清表: %d 帧", len(frames))
	}
	if empty, _ := TreasureRecordFrames(121, 1, &rolestate.TreasureState{}); len(empty) != 0 {
		t.Fatalf("无权威行应零帧, 得 %d", len(empty))
	}
	if none, _ := TreasureRecordFrames(121, 1, nil); len(none) != 0 {
		t.Fatal("nil 状态应零帧")
	}
}

func TestTreasureTempFramesReverseOrderAndFlag(t *testing.T) {
	temp := recIndexOf(t, "TempTersureRec")
	rows := []rolestate.TreasureTemp{
		{Type: 1, ID: 0, Value: 120},
		{Type: 0, ID: 7, Value: 9},
		{Type: 0, ID: 9, Value: 12, Flag: 1},
	}
	frames, err := TreasureTempFrames(1, 25, rows)
	if err != nil {
		t.Fatal(err)
	}
	if len(frames) != 1+len(rows) || frames[0][0] != 0x14 || recordFrameRecordIndex(frames[0]) != temp {
		t.Fatalf("预览帧数/清表错: %d", len(frames))
	}
	wantIDs := []int32{9, 7, 0}
	wantFlags := []uint32{1, 0, 0}
	for i, id := range wantIDs {
		f := frames[1+i]
		if got := int32(binary.LittleEndian.Uint32(f[20:])); got != id {
			t.Fatalf("预览行应倒序：第 %d 帧 id=%d, want %d", i, got, id)
		}
		if got := binary.LittleEndian.Uint32(f[48:]); got != wantFlags[i] {
			t.Fatalf("第 %d 帧 col8=%d, want %d（只有带槽号的招式行非 0）", i, got, wantFlags[i])
		}
	}
}

func TestTreasurePingAndTargetVariants(t *testing.T) {
	// 0x10 ping：isViewObject=1、obj=视图、own=槽位、单属性 Amount（本编码无类型位：
	// [idx u16][按值型直接写]）。与官服 useItemLockFrame 样本同形。
	ping, err := TreasurePingFrame(121, 7, 1)
	if err != nil {
		t.Fatal(err)
	}
	amount := clientdata.MustPlayerProperty("Amount").Index
	if len(ping) != 12+2+4 || ping[0] != 0x10 || ping[1] != 1 ||
		binary.LittleEndian.Uint32(ping[2:]) != 121 || binary.LittleEndian.Uint32(ping[6:]) != 7 ||
		binary.LittleEndian.Uint16(ping[10:]) != 1 || binary.LittleEndian.Uint16(ping[12:]) != amount ||
		binary.LittleEndian.Uint32(ping[14:]) != 1 {
		t.Fatalf("ping 帧错: % x", ping)
	}
	// 0x13 逐格写 target 变体：官方 16B 头 + [列 u8][int32]；单格更新与参考服字节相同。
	randomProp := recIndexOf(t, "RandomPropRec")
	grid, err := RecordGridTargetFrame(1, 121, 7, randomProp, 2, GridInt(2, 1))
	if err != nil {
		t.Fatal(err)
	}
	if len(grid) != 16+1+4 || grid[0] != 0x13 || grid[1] != 1 || binary.LittleEndian.Uint32(grid[2:]) != 121 ||
		binary.LittleEndian.Uint32(grid[6:]) != 7 || recordFrameRecordIndex(grid) != randomProp ||
		binary.LittleEndian.Uint16(grid[12:]) != 1 || binary.LittleEndian.Uint16(grid[14:]) != 2 ||
		grid[16] != 2 || binary.LittleEndian.Uint32(grid[17:]) != 1 {
		t.Fatalf("grid 帧错: len=%d % x", len(grid), grid)
	}
	// 对拍参考服 serverRecordGridCellsTarget：13 01 [obj][own] [rec][n=1][row u16][col u8][int32]。
	ref := []byte{0x13, 0x01, 121, 0, 0, 0, 7, 0, 0, 0, byte(randomProp), byte(randomProp >> 8), 1, 0, 2, 0, 2, 1, 0, 0, 0}
	if string(grid) != string(ref) {
		t.Fatalf("与参考服单格更新字节不一致: % x vs % x", grid, ref)
	}
	if _, err := RecordGridTargetFrame(4, 1, 1, randomProp, 0, GridInt(0, 0)); err == nil {
		t.Fatal("target>3 应报错")
	}
	if _, err := RecordGridTargetFrame(1, 1, 1, randomProp, 0, GridInt(6, 0)); err == nil {
		t.Fatal("列越界应报错")
	}
	// 0x14 清表保留 obj/own（RecordMountFrame 在 sub≠0 时清零，不能复用）。
	clear := RecordClearTargetFrame(1, 121, 7, randomProp)
	mount := RecordMountFrame(1, 121, 7, randomProp)
	if string(clear[2:10]) == string(mount[2:10]) {
		t.Fatalf("清表帧应保留 obj/own: clear=% x mount=% x", clear, mount)
	}
}

func TestTreasureRowsUseRandomRecordsOnly(t *testing.T) {
	randomProp := recIndexOf(t, "RandomPropRec")
	modifyProp := recIndexOf(t, "PropModifyPackRec")
	st := &rolestate.TreasureState{RandomProps: []rolestate.TreasureProp{{ID: 0, Value: 120}}}
	item := rolestate.BagItem{Slot: 1, ConfigID: "treasure_abc", ItemType: 146, EquipType: "Treasure", ViewID: 2,
		ItemTraits: rolestate.ItemTraits{Props: []string{"1512"}, Treasure: st}}
	frames, err := BagItemPushFrames(item)
	if err != nil {
		t.Fatal(err)
	}
	// 0x19 预清 + 0x18 行 + 0x19 镜像清位 + 1 条 RandomPropRec。
	if len(frames) != 4 || frames[0][0] != 0x19 || frames[1][0] != 0x18 || frames[2][0] != 0x19 {
		t.Fatalf("入包帧组形态错: %d 帧 % x", len(frames), frames[0])
	}
	if frames[3][0] != 0x11 || recordFrameRecordIndex(frames[3]) != randomProp {
		t.Fatalf("宝物记录行应是 RandomPropRec: rec=%d want=%d", recordFrameRecordIndex(frames[3]), randomProp)
	}
	for _, f := range frames {
		if f[0] == 0x11 && recordFrameRecordIndex(f) == modifyProp {
			t.Fatal("宝物不该再发 PropModifyPackRec（tooltip 会渲染两遍）")
		}
	}
	// 普通装备照旧：PropModifyPackRec。
	plain := rolestate.BagItem{Slot: 2, ConfigID: "sword_x", ItemType: 101, EquipType: "Weapon", ViewID: 2,
		ItemTraits: rolestate.ItemTraits{Props: []string{"1512"}}}
	frames, err = BagItemPushFrames(plain)
	if err != nil {
		t.Fatal(err)
	}
	if len(frames) != 4 || recordFrameRecordIndex(frames[3]) != modifyProp {
		t.Fatalf("普通装备应发 PropModifyPackRec: %d 帧", len(frames))
	}
	// 纸娃娃行同样互斥。
	worn := rolestate.EquipItem{Slot: 25, ConfigID: "treasure_abc", ItemType: 146, EquipType: "Treasure",
		ItemTraits: rolestate.ItemTraits{Props: []string{"1512"}, Treasure: st}}
	frames, err = EquipRowPushFrames(worn)
	if err != nil {
		t.Fatal(err)
	}
	if len(frames) != 2 || frames[0][0] != 0x18 || frames[1][0] != 0x11 || recordFrameRecordIndex(frames[1]) != randomProp {
		t.Fatalf("纸娃娃宝物行应带 RandomPropRec: %d 帧", len(frames))
	}
}

func TestTreasureRowViewProps(t *testing.T) {
	prev := TreasureStaticSource
	TreasureStaticSource = func(configID string) int {
		if configID == "treasure_abc" {
			return 4
		}
		return 0
	}
	t.Cleanup(func() { TreasureStaticSource = prev })
	prevStatic := ItemStaticSource
	ItemStaticSource = func(string) (int, int, int) { return 0, 0, 64 }
	t.Cleanup(func() { ItemStaticSource = prevStatic })

	st := &rolestate.TreasureState{
		TersureTaoLuValue:   7,
		TaoluID:             "CS_gb_dgbf",
		SecondTaoLuCounts:   2,
		SecondTaoLuActive:   1,
		SecondTaoLuDisabled: 0,
		TersureReqLevel:     70,
		Star:                3,
	}
	item := rolestate.BagItem{Slot: 1, ConfigID: "treasure_abc", ItemType: 146, EquipType: "Treasure", ViewID: 2,
		ItemTraits: rolestate.ItemTraits{Level: 74, Treasure: st}}
	props := bagItemViewRow(item)
	want := map[string]float64{
		"TaoLuValue": 7, "TersureType": 4, "SecondTaoLuCounts": 2, "SecondTaoLuActive": 1,
		"SecondTaoLuDisabled": 0, "SecondTaoLuAllow": 1, "CurGrandPropCounts": 3, "ReqLevel": 70, "Level": 74,
	}
	got := map[string]float64{}
	strs := map[string]string{}
	for _, p := range props {
		entry, ok := clientdata.PropertyByIndex(int(p.Index))
		if !ok {
			t.Fatalf("属性下标 %d 不在官方表", p.Index)
		}
		if p.Value.kind == 7 {
			strs[entry.Name] = p.Value.Text
		} else if p.Value.kind == 1 {
			got[entry.Name] = float64(p.Value.Byte) // 行帧 Level 是 byte 型
		} else {
			got[entry.Name] = float64(p.Value.Int32)
		}
	}
	for name, v := range want {
		if got[name] != v {
			t.Errorf("%s = %v, want %v", name, got[name], v)
		}
	}
	if strs["TaoLuID"] != "CS_gb_dgbf" {
		t.Errorf("TaoLuID = %q, want 主套路名（官方表 2347 串型）", strs["TaoLuID"])
	}
	if _, has := got["HhtTaoluValue"]; has {
		t.Error("HhtTaoluValue 是参考服自造名，不该发")
	}
	// 普通装备不带宝物专属位。
	plain := bagItemViewRow(rolestate.BagItem{Slot: 2, ConfigID: "sword_x", ItemType: 101, EquipType: "Weapon", ViewID: 2})
	for _, p := range plain {
		if entry, ok := clientdata.PropertyByIndex(int(p.Index)); ok && (entry.Name == "TaoLuValue" || entry.Name == "TersureType") {
			t.Fatalf("普通装备不该带 %s", entry.Name)
		}
	}
	// 纸娃娃行同样带；无主套路名时不发 TaoLuID。
	worn := equipItemViewRow(rolestate.EquipItem{Slot: 25, ConfigID: "treasure_abc", ItemType: 146, EquipType: "Treasure",
		ItemTraits: rolestate.ItemTraits{Treasure: &rolestate.TreasureState{}}})
	sawAllow := false
	for _, p := range worn {
		entry, _ := clientdata.PropertyByIndex(int(p.Index))
		if entry.Name == "SecondTaoLuAllow" {
			sawAllow = true
		}
		if entry.Name == "TaoLuID" {
			t.Fatal("没有主套路不该发 TaoLuID")
		}
	}
	if !sawAllow {
		t.Fatal("纸娃娃宝物行缺 SecondTaoLuAllow")
	}
}

func TestBagPageOfWireView(t *testing.T) {
	for wire, page := range map[uint16]int{2: 1, 174: 1, 121: 2, 176: 2, 123: 3, 178: 3, 125: 4, 180: 4, 999: 0} {
		if got := BagPageOfWireView(wire); got != page {
			t.Errorf("BagPageOfWireView(%d) = %d, want %d", wire, got, page)
		}
	}
}

// TestTreasurePropsReachPanel 宝物战斗轨（ItemTraits.Props）经既有 equipSource 进
// 面板：穿戴生效、卸下归零——异宝不需要新的面板来源。
func TestTreasurePropsReachPanel(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "share", "modifypack", "proppack.ini")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("[1512]\nr=,MaxHPAdd,120,0\n[19763]\nr=,PhyVaProbAdd,1,0,0\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	packs, err := modifypack.Load(root, modifypack.Prop)
	if err != nil {
		t.Fatal(err)
	}
	prevPacks, prevItems := modifypack.Default(), equipItems.Load()
	modifypack.SetDefault(packs)
	SetEquipItems(func(configID string) (EquipItemAttrs, bool) { return EquipItemAttrs{}, true })
	t.Cleanup(func() {
		modifypack.SetDefault(prevPacks)
		equipItems.Store(prevItems)
	})

	st := rolestate.RoleState{Str: 20, Sta: 20}
	base := PanelOf(st, rolestate.NeiGongBook{})
	st.Equips = []rolestate.EquipItem{{Slot: 25, ConfigID: "treasure_abc", EquipType: "Treasure",
		ItemTraits: rolestate.ItemTraits{Props: []string{"1512", "19763"}, Treasure: &rolestate.TreasureState{}}}}
	worn := PanelOf(st, rolestate.NeiGongBook{})
	if got := worn.Add("MaxHP") - base.Add("MaxHP"); got != 120 {
		t.Errorf("穿戴宝物 MaxHPAdd 增量 = %d, want 120", got)
	}
	// PhyVaProbAdd 是独立的点数槽（没有 X 位），读槽位本身。
	if got := worn.Snapshot().Slot("PhyVaProbAdd") - base.Snapshot().Slot("PhyVaProbAdd"); got != 1 {
		t.Errorf("穿戴宝物 PhyVaProbAdd 增量 = %v, want 1", got)
	}
	st.Equips = nil
	if got := PanelOf(st, rolestate.NeiGongBook{}).Add("MaxHP"); got != base.Add("MaxHP") {
		t.Errorf("卸下后 MaxHPAdd = %d, want 回基线 %d", got, base.Add("MaxHP"))
	}
}
