package entergen

// 梳妆阁图纸帧测试：blend_collect_rec 整推（官方 schema 179 [7 3 3 1]、200 行分帧、
// 字节与单行整行加同形）、就绪簇挂接、行帧外观来源段（图纸 ReplacePack/ReplaceID
// 与装备 ArtPack 互斥、绑图纸撤 Photo）、槽位模型的图纸层、0x0D 的 Hat / ShowEquipType。

import (
	"bytes"
	"encoding/binary"
	"testing"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/clientdata"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

// attireRowProps 行属性集按官方属性表名寻址（下标→名，不依赖固定名单）。
func attireRowProps(t *testing.T, props []ViewProperty) map[string]PropertyValue {
	t.Helper()
	byName := map[string]PropertyValue{}
	for _, p := range props {
		entry, ok := clientdata.PropertyByIndex(int(p.Index))
		if !ok {
			t.Fatalf("idx %d 不在官方属性表", p.Index)
		}
		if _, dup := byName[entry.Name]; dup {
			t.Fatalf("属性 %s 重复下发", entry.Name)
		}
		byName[entry.Name] = p.Value
	}
	return byName
}

// attireHooks 登记图纸相关的四个取面，测试结束恢复原值。
func attireHooks(t *testing.T, art func(string) (int, bool), blend func(string) (int, bool), looks BlueprintLooksFunc, ids func(int) []string) {
	t.Helper()
	oldArt, oldBlend, oldIDs, oldLooks := itemArtPack.Load(), blendSource.Load(), blendCollectIDs.Load(), blueprintLooks.Load()
	SetItemArtPack(art)
	SetBlendSource(blend)
	SetBlendCollectIDs(ids)
	SetBlueprintLooks(looks)
	t.Cleanup(func() {
		itemArtPack.Store(oldArt)
		blendSource.Store(oldBlend)
		blendCollectIDs.Store(oldIDs)
		blueprintLooks.Store(oldLooks)
	})
}

// recordRowBodies 拆多行 0x11 帧的帧体（16B 头之后）为逐行字节：按 schema 列型
// 求行宽后切分。
func recordRowBodies(t *testing.T, frame []byte, recordIndex uint16) [][]byte {
	t.Helper()
	schema, ok := clientdata.RecordSchemaByIndex(int(recordIndex))
	if !ok {
		t.Fatalf("record %d 不在官方表", recordIndex)
	}
	off := 16
	var rows [][]byte
	for len(frame) > off {
		start := off
		for _, col := range schema.ColumnTypes {
			switch col {
			case 7:
				ln := int(binary.LittleEndian.Uint32(frame[off:]))
				off += 4 + ln
			case 3:
				off += 4
			case 1:
				off++
			default:
				t.Fatalf("列型 %d 未处理", col)
			}
		}
		rows = append(rows, frame[start:off])
	}
	return rows
}

func TestBlendCollectFramesBytes(t *testing.T) {
	schema, ok := clientdata.RecordSchemaByName("blend_collect_rec")
	if !ok {
		t.Fatal("官方表无 blend_collect_rec")
	}
	if schema.Index != 179 || !bytes.Equal(schema.ColumnTypes, []byte{7, 3, 3, 1}) {
		t.Fatalf("blend_collect_rec 官方形态变了：index=%d cols=%v", schema.Index, schema.ColumnTypes)
	}
	owns := map[string]int32{"Tab_b_cloth0001": 1, "Tab_b_helmet0001": 3}
	frames, err := BlendCollectFrames(0x2F05, 0x2F05, []string{"Tab_b_cloth0001", "Tab_b_helmet0001"}, ownOfMap(owns))
	if err != nil {
		t.Fatal(err)
	}
	if len(frames) != 1 {
		t.Fatalf("帧数=%d, want 1", len(frames))
	}
	frame := frames[0]
	if frame[0] != 0x11 || frame[1] != 0 {
		t.Fatalf("帧头 op/target = %02x %02x", frame[0], frame[1])
	}
	if got := binary.LittleEndian.Uint32(frame[2:]); got != 0x2F05 {
		t.Fatalf("obj=%#x", got)
	}
	if got := binary.LittleEndian.Uint32(frame[6:]); got != 0x2F05 {
		t.Fatalf("own=%#x", got)
	}
	if got := binary.LittleEndian.Uint16(frame[10:]); got != 179 {
		t.Fatalf("rec=%d", got)
	}
	if rowStart, n := binary.LittleEndian.Uint16(frame[12:]), binary.LittleEndian.Uint16(frame[14:]); rowStart != 0 || n != 2 {
		t.Fatalf("rowStart=%d rows=%d", rowStart, n)
	}
	rows := recordRowBodies(t, frame, 179)
	if len(rows) != 2 {
		t.Fatalf("行数=%d", len(rows))
	}
	for i, id := range []string{"Tab_b_cloth0001", "Tab_b_helmet0001"} {
		single, err := RecordAddCellsFrame(0x2F05, 0x2F05, 179, []RecordCell{RecordString(id), RecordInt(uint32(owns[id])), RecordInt(0), RecordByte(1)})
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(rows[i], single[16:]) {
			t.Fatalf("第 %d 行字节与单行整行加不同：%x vs %x", i, rows[i], single[16:])
		}
	}
	// 线值：窄串（u32 长度含结尾 0）、OWN=收藏件数、USED=0、ACTIVE=1（第 2 行 OWN=3）。
	want := binary.LittleEndian.AppendUint32(nil, uint32(len("Tab_b_cloth0001")+1))
	want = append(want, "Tab_b_cloth0001"...)
	want = append(want, 0)
	want = binary.LittleEndian.AppendUint32(want, 1)
	want = binary.LittleEndian.AppendUint32(want, 0)
	want = append(want, 1)
	if !bytes.Equal(rows[0], want) {
		t.Fatalf("首行=%x want %x", rows[0], want)
	}
	// 第 2 行（帽）OWN=3：串段之后紧跟 OWN 3、USED 0、ACTIVE 1。
	ln := int(binary.LittleEndian.Uint32(rows[1][:4]))
	wantTail := binary.LittleEndian.AppendUint32(nil, 3)
	wantTail = binary.LittleEndian.AppendUint32(wantTail, 0)
	wantTail = append(wantTail, 1)
	if tail := rows[1][4+ln:]; !bytes.Equal(tail, wantTail) {
		t.Fatalf("第 2 行 OWN 段=%x want %x", tail, wantTail)
	}
	// 没收藏的图纸（取面 nil / 没有条目 / 0 / 负值）：OWN=0 / USED=0 / ACTIVE=0——客户端列表显示「未收集」。
	noneWant := binary.LittleEndian.AppendUint32(nil, uint32(len("Tab_b_cloth0001")+1))
	noneWant = append(noneWant, "Tab_b_cloth0001"...)
	noneWant = append(noneWant, 0)
	noneWant = binary.LittleEndian.AppendUint32(noneWant, 0)
	noneWant = binary.LittleEndian.AppendUint32(noneWant, 0)
	noneWant = append(noneWant, 0)
	for _, owned := range []map[string]int32{nil, {}, {"Tab_b_cloth0001": 0}, {"Tab_b_cloth0001": -2}} {
		none, err := BlendCollectFrames(0x2F06, 0x2F06, []string{"Tab_b_cloth0001"}, ownOfMap(owned))
		if err != nil || len(none) != 1 {
			t.Fatalf("未收藏行 owned=%v：%v %v", owned, err, none)
		}
		if got := recordRowBodies(t, none[0], 179); !bytes.Equal(got[0], noneWant) {
			t.Fatalf("未收藏行 owned=%v：%x want %x", owned, got[0], noneWant)
		}
	}
	// 取面 nil（没带收藏件数）：同样 OWN=0 / ACTIVE=0。
	none, err := BlendCollectFrames(0x2F06, 0x2F06, []string{"Tab_b_cloth0001"}, nil)
	if err != nil || len(none) != 1 {
		t.Fatalf("取面 nil：%v %v", err, none)
	}
	if got := recordRowBodies(t, none[0], 179); !bytes.Equal(got[0], noneWant) {
		t.Fatalf("取面 nil：%x want %x", got[0], noneWant)
	}

	if empty, err := BlendCollectFrames(1, 1, nil, nil); err != nil || len(empty) != 0 {
		t.Fatalf("零图纸应零帧：%v %d", err, len(empty))
	}
}

func TestBlendCollectFramesChunking(t *testing.T) {
	if blendCollectRowsPerFrame != 64 {
		t.Fatalf("片宽=%d, want 64（身份位图整表分片同款）", blendCollectRowsPerFrame)
	}
	const total = 450
	ids := make([]string, total)
	for i := range ids {
		ids[i] = "Tab_g_cloth" + string(rune('0'+i/100%10)) + string(rune('0'+i/10%10)) + string(rune('0'+i%10))
	}
	frames, err := BlendCollectFrames(7, 9, ids, nil)
	if err != nil {
		t.Fatal(err)
	}
	wantFrames := (total + blendCollectRowsPerFrame - 1) / blendCollectRowsPerFrame
	if len(frames) != wantFrames {
		t.Fatalf("帧数=%d, want %d", len(frames), wantFrames)
	}
	got := 0
	for i, frame := range frames {
		wantRows := min(blendCollectRowsPerFrame, total-got)
		if rs, n := binary.LittleEndian.Uint16(frame[12:]), binary.LittleEndian.Uint16(frame[14:]); int(rs) != got || int(n) != wantRows {
			t.Fatalf("帧 %d rowStart=%d rows=%d, want %d/%d", i, rs, n, got, wantRows)
		}
		rows := recordRowBodies(t, frame, 179)
		if len(rows) != wantRows {
			t.Fatalf("帧 %d 实际行数=%d", i, len(rows))
		}
		ln := int(binary.LittleEndian.Uint32(rows[0][:4]))
		if string(rows[0][4:4+ln-1]) != ids[got] {
			t.Fatalf("帧 %d 首行串不接续：%q vs %q", i, rows[0][4:4+ln-1], ids[got])
		}
		got += len(rows)
	}
	if got != total {
		t.Fatalf("总行数=%d", got)
	}
}

// 活对象重放前的清表：rows 行 → 从尾行倒序的 0x12（record 179）；0 行零帧。
func TestBlendCollectClearFrames(t *testing.T) {
	if frames := BlendCollectClearFrames(1, 1, 0); frames != nil {
		t.Fatalf("0 行应零帧：%x", frames)
	}
	frames := BlendCollectClearFrames(0x2F05, 0x2F06, 3)
	if len(frames) != 3 {
		t.Fatalf("帧数=%d", len(frames))
	}
	for i, frame := range frames {
		if len(frame) != 14 || frame[0] != 0x12 || frame[1] != 0 ||
			binary.LittleEndian.Uint32(frame[2:]) != 0x2F05 || binary.LittleEndian.Uint32(frame[6:]) != 0x2F06 ||
			binary.LittleEndian.Uint16(frame[10:]) != 179 || binary.LittleEndian.Uint16(frame[12:]) != uint16(2-i) {
			t.Fatalf("清表帧 %d 形态错：%x", i, frame)
		}
	}
}

func TestBlendCollectFramesForHook(t *testing.T) {
	identity := Identity{ObjectID: 1, OwnerID: 1}
	if frames, err := BlendCollectFramesFor(identity, 1, nil); err != nil || frames != nil {
		t.Fatalf("未登记取面应零帧：%v %v", frames, err)
	}
	attireHooks(t, nil, nil, nil, func(sex int) []string {
		if sex == 2 {
			return []string{"Tab_g_cloth0001"}
		}
		return []string{"Tab_b_cloth0001", "Tab_b_helmet0001"}
	})
	frames, err := BlendCollectFramesFor(identity, 2, nil)
	if err != nil {
		t.Fatal(err)
	}
	rows := recordRowBodies(t, frames[0], 179)
	ln := int(binary.LittleEndian.Uint32(rows[0][:4]))
	if string(rows[0][4:4+ln-1]) != "Tab_g_cloth0001" || len(frames) != 1 {
		t.Fatalf("女号应只推女图纸：%q %d", rows[0][4:4+ln-1], len(frames))
	}
	if frames, err := BlendCollectFramesFor(identity, 1, nil); err != nil || len(recordRowBodies(t, frames[0], 179)) != 2 {
		t.Fatalf("男号两行：%v %v", frames, err)
	}
	// OWN 取存档、行序＝登记列表的下标：第 2 行（帽）OWN=2，第 1 行（衣）没收藏 0。
	frames, err = BlendCollectFramesFor(identity, 1, ownOfMap(map[string]int32{"Tab_b_helmet0001": 2}))
	if err != nil {
		t.Fatal(err)
	}
	rows = recordRowBodies(t, frames[0], 179)
	ownOf := func(row []byte) uint32 {
		return binary.LittleEndian.Uint32(row[4+int(binary.LittleEndian.Uint32(row[:4])):])
	}
	if ownOf(rows[1]) != 2 || ownOf(rows[0]) != 0 {
		t.Fatalf("整推行的 OWN：%x", rows)
	}
}

// 就绪簇：登记了图纸目录才带 blend_collect_rec 整推（未登记时帧序列与旧口径
// 逐字节一致——下方的 noHook 快照就是现有行为）。
func TestReadyFramesContainBlendCollect(t *testing.T) {
	ctx := testContext(t)
	noHook, err := ReadyFrames(ctx, time.Unix(0, 0))
	if err != nil {
		t.Fatal(err)
	}
	hasBlend := func(frames [][]byte) bool {
		for _, f := range frames {
			if f[0] == 0x11 && binary.LittleEndian.Uint16(f[10:12]) == 179 {
				return true
			}
		}
		return false
	}
	if hasBlend(noHook) {
		t.Fatal("未登记取面不应推 blend_collect_rec")
	}
	attireHooks(t, nil, nil, nil, func(int) []string { return []string{"Tab_b_cloth0001"} })
	withHook, err := ReadyFrames(ctx, time.Unix(0, 0))
	if err != nil {
		t.Fatal(err)
	}
	if !hasBlend(withHook) || len(withHook) != len(noHook)+1 {
		t.Fatalf("登记后应恰多一帧 blend_collect_rec：%d vs %d", len(withHook), len(noHook))
	}
	// 去掉多出的那一帧后其余帧逐字节不变。
	rest := withHook[:len(withHook)-1]
	if !hasBlend(rest) && len(rest) == len(noHook) {
		for i := range rest {
			if !bytes.Equal(rest[i], noHook[i]) {
				t.Fatalf("帧 %d 被改动", i)
			}
		}
	} else {
		// 整推不在末尾：按序跳过 0x11/179 帧比对。
		j := 0
		for _, f := range withHook {
			if f[0] == 0x11 && binary.LittleEndian.Uint16(f[10:12]) == 179 {
				continue
			}
			if !bytes.Equal(f, noHook[j]) {
				t.Fatalf("帧 %d 被改动", j)
			}
			j++
		}
		if j != len(noHook) {
			t.Fatalf("帧数不接续 %d/%d", j, len(noHook))
		}
	}
}

// 行帧外观来源段：绑图纸 → ReplacePack + ReplaceID（不发 ArtPack / Photo）；
// 没绑 → 装备自己的 ArtPack（宿主登记了取面才有）＋ Photo 照发；图纸不在目录
// （取面未命中）按没绑处理。
func TestEquipmentRowLookSource(t *testing.T) {
	const helmet = "helmet_daxia_30301"
	art := func(configID string) (int, bool) {
		if configID == helmet {
			return 1304, true
		}
		return 0, false
	}
	blend := func(id string) (int, bool) {
		if id == "Tab_b_cloth0001" {
			return 1401, true
		}
		return 0, false
	}
	attireHooks(t, art, blend, nil, nil)

	// 纸娃娃行：绑图纸。
	worn := rolestate.EquipItem{Slot: EquipSlotCloth, ConfigID: "cloth_b0001", EquipType: "Cloth", UID: "u1", ItemTraits: rolestate.ItemTraits{Blend: "Tab_b_cloth0001"}}
	props := attireRowProps(t, equipItemViewRow(worn))
	if props["ReplacePack"].Int32 != 1401 || props["ReplaceID"].Text != "Tab_b_cloth0001" {
		t.Fatalf("ReplacePack=%v ReplaceID=%v", props["ReplacePack"], props["ReplaceID"])
	}
	if _, has := props["ArtPack"]; has {
		t.Fatal("绑图纸的行不应再发 ArtPack")
	}
	// 位序：外观来源段紧跟 UniqueID 之前、EquipType 之后于它。
	names := make([]string, 0, 20)
	for _, p := range equipItemViewRow(worn) {
		names = append(names, attireNameOf(t, p.Index))
	}
	if !attireInOrder(names, "UniqueID", "ReplacePack", "ReplaceID", "EquipType") {
		t.Fatalf("纸娃娃行位序=%v", names)
	}
	// 纸娃娃行：没绑 → 装备 ArtPack。
	hat := rolestate.EquipItem{Slot: EquipSlotHat, ConfigID: helmet, EquipType: "Hat", UID: "u2"}
	props = attireRowProps(t, equipItemViewRow(hat))
	if props["ArtPack"].Int32 != 1304 {
		t.Fatalf("ArtPack=%v", props["ArtPack"])
	}
	if _, has := props["ReplacePack"]; has {
		t.Fatal("没绑图纸不应发 ReplacePack")
	}
	// 纸娃娃行：图纸不在目录 → 退回装备 ArtPack。
	hat.ItemTraits.Blend = "Tab_b_missing"
	if props = attireRowProps(t, equipItemViewRow(hat)); props["ArtPack"].Int32 != 1304 || props["ReplaceID"].Text != "" {
		t.Fatalf("图纸不在目录应按没绑：ArtPack=%v ReplaceID=%v", props["ArtPack"], props["ReplaceID"])
	}
	// 纸娃娃行：取面没登记 → 没绑图纸的布衣行零变化（六通用 + 装备域 6 位；不可开光的
	// 件不带开光位——官服行形态）。
	attireHooks(t, nil, nil, nil, nil)
	if n := len(equipItemViewRow(worn)); n != 6+6 {
		t.Fatalf("未登记取面的布衣纸娃娃行属性数=%d", n)
	}

	// 背包装备页行：绑图纸撤 Photo、发 ReplacePack/ReplaceID；Photo 位仍原位序。
	attireHooks(t, art, blend, nil, nil)
	bag := rolestate.BagItem{Slot: 3, ConfigID: "cloth_b0001", EquipType: "Cloth", ItemType: 140, ViewID: 2, UID: "u3", Photo: "icon\\item\\cloth_b0001", ItemTraits: rolestate.ItemTraits{Blend: "Tab_b_cloth0001"}}
	names = names[:0]
	for _, p := range bagItemViewRow(bag) {
		names = append(names, attireNameOf(t, p.Index))
	}
	if !attireInOrder(names, "UniqueID", "ReplacePack", "ReplaceID", "EquipType") {
		t.Fatalf("背包行位序=%v", names)
	}
	if props = attireRowProps(t, bagItemViewRow(bag)); props["ReplacePack"].Int32 != 1401 {
		t.Fatalf("背包行 ReplacePack=%v", props["ReplacePack"])
	}
	for _, name := range names {
		if name == "Photo" || name == "ArtPack" {
			t.Fatalf("绑图纸的背包行不应发 %s：%v", name, names)
		}
	}
	bag.ItemTraits.Blend = ""
	names = names[:0]
	for _, p := range bagItemViewRow(bag) {
		names = append(names, attireNameOf(t, p.Index))
	}
	if !attireInOrder(names, "Level", "Photo") {
		t.Fatalf("没绑图纸的背包行应照发 Photo（Level 之后）：%v", names)
	}
}

func attireNameOf(t *testing.T, idx uint16) string {
	t.Helper()
	entry, ok := clientdata.PropertyByIndex(int(idx))
	if !ok {
		t.Fatalf("idx %d 不在官方属性表", idx)
	}
	return entry.Name
}

// attireInOrder names 里 want… 是否按序相邻出现。
func attireInOrder(names []string, want ...string) bool {
	for i := 0; i+len(want) <= len(names); i++ {
		ok := true
		for k, w := range want {
			if names[i+k] != w {
				ok = false
				break
			}
		}
		if ok {
			return true
		}
	}
	return false
}

// 槽位模型的图纸层：槽上的件绑了图纸（且图纸有模型）→ 图纸模型，先于幻化 /
// 自身外观；图纸无模型 → 回落旧口径；帽槽绑图纸出帽模型，没绑仍回填发型。
func TestEquipSlotModelBlueprint(t *testing.T) {
	blueprintModel := `obj\char\b_jianghu001\b_cloth001`
	attireHooks(t, nil, nil, func(blend string, sex int) (EquipLook, bool) {
		if blend == "Tab_b_cloth0001" {
			if sex == 2 {
				return EquipLook{Model: `obj\char\g_jianghu001\g_cloth001`}, true
			}
			return EquipLook{Model: blueprintModel}, true
		}
		return EquipLook{}, false
	}, nil)
	state := &rolestate.RoleState{Sex: 1, Appearance: []string{"", "", "", "", `obj\char\b_hair001`}, Equips: []rolestate.EquipItem{
		{Slot: EquipSlotCloth, ConfigID: "cloth_b0003", EquipType: "Cloth", ItemTraits: rolestate.ItemTraits{Skin: "cloth_b0002", Blend: "Tab_b_cloth0001"}},
		{Slot: EquipSlotHat, ConfigID: "helmet_daxia_30301", EquipType: "Hat"},
	}}
	if got := EquipSlotModel(state, EquipSlotCloth); got != blueprintModel {
		t.Fatalf("图纸应先于幻化：%q", got)
	}
	if got := wornSlotModel(state, EquipSlotCloth); got != blueprintModel {
		t.Fatalf("wornSlotModel 图纸层：%q", got)
	}
	if got := EquipSlotModel(state, EquipSlotHat); got != `obj\char\b_hair001` {
		t.Fatalf("帽没绑图纸仍应回填发型：%q", got)
	}
	if got := wornSlotModel(state, EquipSlotHat); got != "" {
		t.Fatalf("帽没模型不应推 Hat：%q", got)
	}
	// 帽绑图纸：帽槽出图纸模型，0x10 外观组带 Hat。
	state.Equips[1].ItemTraits.Blend = "Tab_b_cloth0001"
	if got := EquipSlotModel(state, EquipSlotHat); got != blueprintModel {
		t.Fatalf("帽绑图纸应出图纸模型：%q", got)
	}
	props := EquipAppearanceProps(state)
	found := map[string]string{}
	for _, p := range props {
		if p.Value.Text != "" {
			found[p.Name] = p.Value.Text
		}
	}
	if found["Hat"] != blueprintModel || found["Cloth"] != blueprintModel {
		t.Fatalf("外观组 Hat=%q Cloth=%q", found["Hat"], found["Cloth"])
	}
	// 图纸无模型（取面未命中）→ 回落。
	state.Equips[1].ItemTraits.Blend = "Tab_b_missing"
	state.Equips[0].ItemTraits.Blend = "Tab_b_missing"
	if got := EquipSlotModel(state, EquipSlotCloth); got != clothSeriesModel("b", "cloth", 2) {
		t.Fatalf("图纸不在目录应回落：%q", got)
	}
	if got := wornSlotModel(state, EquipSlotHat); got != "" {
		t.Fatalf("图纸不在目录的帽不应推 Hat：%q", got)
	}
	// 女号取图纸的女模型。
	state.Sex = 2
	state.Equips[0].ItemTraits.Blend = "Tab_b_cloth0001"
	if got := EquipSlotModel(state, EquipSlotCloth); got != `obj\char\g_jianghu001\g_cloth001` {
		t.Fatalf("女号图纸模型：%q", got)
	}
}

// 0x0D：帽槽上有模型的件 → Hat=该模型（Hair 不动）；ShowEquipType 只在非 0 时
// 进 0x0D；0x10 外观组的 ShowEquipType 发存档值（越界回 0）。
func TestAppearanceFrameHatAndShowEquipType(t *testing.T) {
	const hatModel = `obj\char\b_FBjianghu003\b_FBhelmet003`
	attireHooks(t, nil, nil, nil, nil)
	t.Cleanup(func() { SetEquipLooks(nil) })
	SetEquipLooks(func(configID string, sex int) (EquipLook, bool) {
		if configID == "helmet_daxia_30301" {
			return EquipLook{Model: hatModel}, true
		}
		return EquipLook{}, false
	})
	ctx := testContext(t)
	frame, err := AppearanceFrame(ctx)
	if err != nil {
		t.Fatal(err)
	}
	bare := decodeAppearanceProps(t, frame)
	if _, has := bare["ShowEquipType"]; has {
		t.Fatal("ShowEquipType=0 不进 0x0D")
	}
	if bare["Hat"] != bare["Hair"] {
		t.Fatalf("无帽 Hat 应回填发型：%q vs %q", bare["Hat"], bare["Hair"])
	}
	ctx.State.Equips = []rolestate.EquipItem{{Slot: EquipSlotHat, ConfigID: "helmet_daxia_30301", EquipType: "Hat", UID: "u2"}}
	ctx.State.ShowEquipType = 2
	frame, err = AppearanceFrame(ctx)
	if err != nil {
		t.Fatal(err)
	}
	dressed := decodeAppearanceProps(t, frame)
	if dressed["Hat"] != hatModel {
		t.Fatalf("Hat=%q want %q", dressed["Hat"], hatModel)
	}
	if dressed["Hair"] != bare["Hair"] {
		t.Fatalf("戴帽不应动 Hair：%q vs %q", dressed["Hair"], bare["Hair"])
	}
	if dressed["ShowEquipType"] != "2" {
		t.Fatalf("ShowEquipType=%q", dressed["ShowEquipType"])
	}
	for _, p := range EquipAppearanceProps(&ctx.State) {
		if p.Name == "ShowEquipType" && p.Value.Byte != 2 {
			t.Fatalf("0x10 ShowEquipType=%d want 2", p.Value.Byte)
		}
	}
	ctx.State.ShowEquipType = 7
	for _, p := range EquipAppearanceProps(&ctx.State) {
		if p.Name == "ShowEquipType" && p.Value.Byte != 0 {
			t.Fatalf("越界 ShowEquipType 应回 0：%d", p.Value.Byte)
		}
	}
	frame, err = AppearanceFrame(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if got := decodeAppearanceProps(t, frame)["ShowEquipType"]; got != "0" {
		t.Fatalf("0x0D 的越界 ShowEquipType 同样回 0：%q", got)
	}
}

// suitCells blend_collect_suit 的行体：每行 u32(串长+1) + 串 + 00（窄串列的线上形）。
func suitCells(suits ...string) []byte {
	var out []byte
	for _, suit := range suits {
		out = binary.LittleEndian.AppendUint32(out, uint32(len(suit)+1))
		out = append(out, suit...)
		out = append(out, 0)
	}
	return out
}

// blend_collect_suit（精修套装槽）：官方 schema 180 一列窄串；整推与官服重入形逐字节
// 一致（初始账号登陆-完整引导-女 17.827：row=0 rows=4，四行各 01 00 00 00 00＝空窄串）；
// 存档有套装的行＝u32 长度＋串＋00；保存改格帧；越界拒。
func TestBlendCollectSuitFramesMatchOfficial(t *testing.T) {
	cardSchema(t, "blend_collect_suit", 180, []byte{7})
	frames, err := BlendCollectSuitFrames(0x2F05, 0x2F05, [4]string{})
	if err != nil {
		t.Fatal(err)
	}
	if len(frames) != 1 {
		t.Fatalf("应是一张 0x11 四行帧，得 %d 张", len(frames))
	}
	record, rowStart, rows := cardFrameHead(t, frames[0])
	if record != 180 || rowStart != 0 || rows != 4 {
		t.Fatalf("帧头 rec=%d rowStart=%d rows=%d, want 180/0/4", record, rowStart, rows)
	}
	if want := suitCells("", "", "", ""); !bytes.Equal(frames[0][16:], want) {
		t.Fatalf("空槽行体:\n got %x\nwant %x", frames[0][16:], want)
	}
	frames, err = BlendCollectSuitFrames(0x2F05, 0x2F05, [4]string{"Tab_b_cloth0001,Tab_b_helmet0001", "", "Tab_g_cloth0002", ""})
	if err != nil || len(frames) != 1 {
		t.Fatalf("有套装的整推: %v %d", err, len(frames))
	}
	want := suitCells("Tab_b_cloth0001,Tab_b_helmet0001", "", "Tab_g_cloth0002", "")
	if !bytes.Equal(frames[0][16:], want) {
		t.Fatalf("有套装的行体:\n got %x\nwant %x", frames[0][16:], want)
	}
	frame, err := BlendCollectSuitGridFrame(7, 9, 2, "Tab_b_cloth0001")
	if err != nil {
		t.Fatal(err)
	}
	// 13 00 obj own | b4 00 | 格数 1 | 行 2 | 列 0 | u32 长度＋串＋00
	wantGrid := append(vipHex(t, "13 00 07 00 00 00 09 00 00 00 b4 00 01 00 02 00 00"), suitCells("Tab_b_cloth0001")...)
	if got := frame; !bytes.Equal(got, wantGrid) {
		t.Fatalf("保存改格帧:\n got %x\nwant %x", got, want)
	}
	if _, err := BlendCollectSuitGridFrame(7, 9, 4, "x"); err == nil {
		t.Fatal("行 4 越界应报错")
	}
	if _, err := BlendCollectSuitGridFrame(7, 9, -1, "x"); err == nil {
		t.Fatal("行 -1 越界应报错")
	}
}

// 挂载计划行源：登录簇恒带一张 blend_collect_suit 四行帧，存档的套装落在对应行。
func TestMountSequenceCarriesBlendCollectSuit(t *testing.T) {
	ctx := testContext(t)
	ctx.State.AttireSuits[3] = "Tab_b_cloth0001"
	frames, err := MountSequenceFrames(ctx)
	if err != nil {
		t.Fatal(err)
	}
	found := 0
	for _, f := range frames {
		if f[0] != 0x11 || binary.LittleEndian.Uint16(f[10:]) != RecordBlendCollectSuit {
			continue
		}
		found++
		if rows := binary.LittleEndian.Uint16(f[14:]); rows != 4 {
			t.Fatalf("blend_collect_suit 行数 = %d, want 4", rows)
		}
		want := suitCells("", "", "", "Tab_b_cloth0001")
		if !bytes.Equal(f[16:], want) {
			t.Fatalf("行体:\n got %x\nwant %x", f[16:], want)
		}
	}
	if found != 1 {
		t.Fatalf("登录簇应恰有一张 blend_collect_suit 行帧，得 %d", found)
	}
}
