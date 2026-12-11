package entergen

// 风物志 / 身份装帧测试：四张官方记录表的整推字节（CardRec 位图 / UseCardRec 两列 /
// CardSkillRec 含 f32 列 / FashionSuitRec 六列）、活对象重建（倒序删＋整加）、分帧、
// 外观装饰层（卡 > 整套 > 分件 > 图纸 > 外观 > 裸身；没有装饰层逐字节同旧口径）、
// 0x0D 的 Hair / 尾部装饰属性、View40 预留段。

import (
	"bytes"
	"encoding/binary"
	"math"
	"slices"
	"testing"

	"github.com/lizhanyin/9yin-server-go/internal/clientdata"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

// cardLayers 登记装饰层取面，测试结束恢复原值。
func cardLayers(t *testing.T, fn CosmeticLayersFunc) {
	t.Helper()
	old := cosmeticLayers.Load()
	SetCosmeticLayers(fn)
	t.Cleanup(func() { cosmeticLayers.Store(old) })
}

// cardSkillIDsHook 登记卡牌技能取面，测试结束恢复原值。
func cardSkillIDsHook(t *testing.T, fn CardSkillIDsFunc) {
	t.Helper()
	old := cardSkillIDs.Load()
	SetCardSkillIDs(fn)
	t.Cleanup(func() { cardSkillIDs.Store(old) })
}

// cardRecordRows 拆 0x11 多行帧为逐行字节（按官方 schema 列型求行宽）。
func cardRecordRows(t *testing.T, frame []byte, recordIndex uint16) [][]byte {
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
			case 3, 5:
				off += 4
			case 2:
				off += 2
			case 1:
				off++
			case 4, 6:
				off += 8
			default:
				t.Fatalf("列型 %d 未处理", col)
			}
		}
		rows = append(rows, frame[start:off])
	}
	return rows
}

// cardFrameHead 0x11 帧头：op/target、obj、own、rec、rowStart、rows。
func cardFrameHead(t *testing.T, frame []byte) (record, rowStart, rows uint16) {
	t.Helper()
	if len(frame) < 16 || frame[0] != 0x11 || frame[1] != 0 {
		t.Fatalf("不是 0x11 记录加行帧：%x", frame[:min(len(frame), 16)])
	}
	return binary.LittleEndian.Uint16(frame[10:]), binary.LittleEndian.Uint16(frame[12:]), binary.LittleEndian.Uint16(frame[14:])
}

func cardSchema(t *testing.T, name string, wantIndex uint16, wantCols []byte) uint16 {
	t.Helper()
	schema, ok := clientdata.RecordSchemaByName(name)
	if !ok {
		t.Fatalf("官方表无 %s", name)
	}
	if schema.Index != wantIndex || !bytes.Equal(schema.ColumnTypes, wantCols) {
		t.Fatalf("%s 官方形态变了：index=%d cols=%v", name, schema.Index, schema.ColumnTypes)
	}
	return wantIndex
}

func TestCardRecordSchemas(t *testing.T) {
	cardSchema(t, "CardRec", 322, []byte{3})
	cardSchema(t, "UseCardRec", 324, []byte{2, 2})
	cardSchema(t, "CardSkillRec", 326, []byte{7, 5, 5, 2})
	cardSchema(t, "FashionSuitRec", 315, []byte{7, 3, 3, 4, 3, 3})
}

// CardRec 位图：一行一个 u32，从 0 行起稠密；空位图零帧。
func TestCardRecFrames(t *testing.T) {
	const obj, own = 0x2F05, 0x2F05
	bitmap := []uint32{0x00000021, 0x00000100, 0x10}
	frames, err := CardRecFrames(obj, own, bitmap)
	if err != nil {
		t.Fatal(err)
	}
	if len(frames) != 1 {
		t.Fatalf("帧数=%d want 1", len(frames))
	}
	record, rowStart, rows := cardFrameHead(t, frames[0])
	if record != 322 || rowStart != 0 || rows != 3 {
		t.Fatalf("rec=%d rowStart=%d rows=%d", record, rowStart, rows)
	}
	if got := binary.LittleEndian.Uint32(frames[0][2:]); got != obj {
		t.Fatalf("obj=%#x", got)
	}
	if got := binary.LittleEndian.Uint32(frames[0][6:]); got != own {
		t.Fatalf("own=%#x", got)
	}
	got := cardRecordRows(t, frames[0], 322)
	want := [][]byte{
		binary.LittleEndian.AppendUint32(nil, 0x21),
		binary.LittleEndian.AppendUint32(nil, 0x100),
		binary.LittleEndian.AppendUint32(nil, 0x10),
	}
	if len(got) != len(want) {
		t.Fatalf("行数=%d want %d", len(got), len(want))
	}
	for i := range want {
		if !bytes.Equal(got[i], want[i]) {
			t.Fatalf("第 %d 行=%x want %x", i, got[i], want[i])
		}
	}
	if empty, err := CardRecFrames(obj, own, nil); err != nil || len(empty) != 0 {
		t.Fatalf("空位图应零帧：%v %d", err, len(empty))
	}
}

// UseCardRec：一行一张 (卡号 u16, 0)；越界卡号丢弃。
func TestUseCardRecFrames(t *testing.T) {
	frames, err := UseCardRecFrames(7, 9, []int32{5, 100, 0, 70000})
	if err != nil {
		t.Fatal(err)
	}
	record, _, rows := cardFrameHead(t, frames[0])
	if record != 324 || rows != 2 {
		t.Fatalf("rec=%d rows=%d", record, rows)
	}
	got := cardRecordRows(t, frames[0], 324)
	want := [][]byte{
		{5, 0, 0, 0},
		{100, 0, 0, 0},
	}
	for i := range want {
		if !bytes.Equal(got[i], want[i]) {
			t.Fatalf("第 %d 行=%x want %x", i, got[i], want[i])
		}
	}
	if empty, err := UseCardRecFrames(7, 9, nil); err != nil || len(empty) != 0 {
		t.Fatalf("空表应零帧：%v %d", err, len(empty))
	}
}

// CardSkillRec：(技能, 半径 f32, 射程 f32, 卡号 u16)——colType 5 写 IEEE f32。
func TestCardSkillRecFrames(t *testing.T) {
	frames, err := CardSkillRecFrames(7, 9, []CardSkillRow{
		{Skill: "fwz_weapon_005", Radius: 2.5, Range: 8, Card: 7},
		{Skill: "", Card: 8},
		{Skill: "fwz_s024_003", Card: 0},
	})
	if err != nil {
		t.Fatal(err)
	}
	record, _, rows := cardFrameHead(t, frames[0])
	if record != 326 || rows != 1 {
		t.Fatalf("rec=%d rows=%d", record, rows)
	}
	row := cardRecordRows(t, frames[0], 326)[0]
	want := binary.LittleEndian.AppendUint32(nil, uint32(len("fwz_weapon_005")+1))
	want = append(want, "fwz_weapon_005"...)
	want = append(want, 0)
	want = binary.LittleEndian.AppendUint32(want, math.Float32bits(2.5))
	want = binary.LittleEndian.AppendUint32(want, math.Float32bits(8))
	want = binary.LittleEndian.AppendUint16(want, 7)
	if !bytes.Equal(row, want) {
		t.Fatalf("行=%x want %x", row, want)
	}
	// 与单行整行加同形。
	single, err := RecordAddCellsFrame(7, 9, 326, []RecordCell{RecordString("fwz_weapon_005"), RecordFloat32(2.5), RecordFloat32(8), RecordInt(7)})
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(row, single[16:]) {
		t.Fatalf("与单行整行加不同：%x vs %x", row, single[16:])
	}
	// RecordFloat32 零值 / nil 写 0。
	zero, err := RecordAddCellsFrame(7, 9, 326, []RecordCell{RecordString("a"), RecordFloat32(0), {}, RecordInt(1)})
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(zero[16+4+2:], []byte{0, 0, 0, 0, 0, 0, 0, 0, 1, 0}) {
		t.Fatalf("零值 f32 列：%x", zero[16:])
	}
}

// FashionSuitRec：(ConfigID, 0, 0, 0, 0, 1)＝永久激活；空 ConfigID 丢弃。
func TestFashionSuitRecFrames(t *testing.T) {
	frames, err := FashionSuitRecFrames(7, 9, []string{"fashion_suit_001", ""})
	if err != nil {
		t.Fatal(err)
	}
	record, _, rows := cardFrameHead(t, frames[0])
	if record != 315 || rows != 1 {
		t.Fatalf("rec=%d rows=%d", record, rows)
	}
	row := cardRecordRows(t, frames[0], 315)[0]
	want := binary.LittleEndian.AppendUint32(nil, uint32(len("fashion_suit_001")+1))
	want = append(want, "fashion_suit_001"...)
	want = append(want, 0)
	want = binary.LittleEndian.AppendUint32(want, 0)
	want = binary.LittleEndian.AppendUint32(want, 0)
	want = binary.LittleEndian.AppendUint64(want, 0)
	want = binary.LittleEndian.AppendUint32(want, 0)
	want = binary.LittleEndian.AppendUint32(want, 1)
	if !bytes.Equal(row, want) {
		t.Fatalf("行=%x want %x", row, want)
	}
}

// 分帧：65 行 → 两帧（64＋1），第二帧 rowStart=64。
func TestRecordAddRowsFramesChunking(t *testing.T) {
	rows := make([][]RecordCell, 65)
	for i := range rows {
		rows[i] = []RecordCell{RecordInt(uint32(i + 1)), RecordInt(0)}
	}
	frames, err := RecordAddRowsFrames(7, 9, 324, 0, rows)
	if err != nil {
		t.Fatal(err)
	}
	if len(frames) != 2 {
		t.Fatalf("帧数=%d want 2", len(frames))
	}
	_, rowStart, count := cardFrameHead(t, frames[0])
	if rowStart != 0 || count != 64 {
		t.Fatalf("首帧 rowStart=%d rows=%d", rowStart, count)
	}
	_, rowStart, count = cardFrameHead(t, frames[1])
	if rowStart != 64 || count != 1 {
		t.Fatalf("次帧 rowStart=%d rows=%d", rowStart, count)
	}
	if got := cardRecordRows(t, frames[1], 324)[0]; !bytes.Equal(got, []byte{65, 0, 0, 0}) {
		t.Fatalf("次帧行=%x", got)
	}
	// rowStart 偏移透传。
	frames, err = RecordAddRowsFrames(7, 9, 324, 10, rows[:1])
	if err != nil || len(frames) != 1 {
		t.Fatalf("%v %d", err, len(frames))
	}
	if _, rowStart, _ = cardFrameHead(t, frames[0]); rowStart != 10 {
		t.Fatalf("rowStart=%d want 10", rowStart)
	}
}

// 活对象重建：倒序 0x12 删旧行（2,1,0）→ 0x11 从 0 行整加；旧行 0 只加；新表空只删。
func TestRecordRebuildFrames(t *testing.T) {
	rows := UseCardRecRows([]int32{3, 4})
	frames, err := RecordRebuildFrames(7, 9, 324, 3, rows)
	if err != nil {
		t.Fatal(err)
	}
	if len(frames) != 4 {
		t.Fatalf("帧数=%d want 4", len(frames))
	}
	for i, wantRow := range []uint16{2, 1, 0} {
		f := frames[i]
		if f[0] != 0x12 || binary.LittleEndian.Uint32(f[2:]) != 7 || binary.LittleEndian.Uint32(f[6:]) != 9 ||
			binary.LittleEndian.Uint16(f[10:]) != 324 || binary.LittleEndian.Uint16(f[12:]) != wantRow {
			t.Fatalf("删行帧 %d=%x want row %d", i, f, wantRow)
		}
	}
	if _, rowStart, count := cardFrameHead(t, frames[3]); rowStart != 0 || count != 2 {
		t.Fatalf("加行帧 rowStart=%d rows=%d", rowStart, count)
	}
	fresh, err := RecordRebuildFrames(7, 9, 324, 0, rows)
	if err != nil || len(fresh) != 1 {
		t.Fatalf("旧行 0 应只加：%v %d", err, len(fresh))
	}
	cleared, err := RecordRebuildFrames(7, 9, 324, 2, nil)
	if err != nil || len(cleared) != 2 {
		t.Fatalf("新表空应只删：%v %d", err, len(cleared))
	}
	if frames := RecordClearFrames(7, 9, 324, 0); len(frames) != 0 {
		t.Fatalf("rows<=0 应零帧")
	}
}

// 装饰层逐部位优先级：卡牌 > 整套 > 分件 > 图纸 > 外观数据 > 系号 > 裸身；空槽也顶上；
// 没有登记取面 / 取面给空层 → 与旧口径一致。
func TestCosmeticSlotPriority(t *testing.T) {
	const (
		cardModel  = `obj\char\b_card\b_card_cloth01`
		suitModel  = `obj\char\b_suit\b_suit_cloth01`
		suitHat    = `obj\char\b_suit\b_suit_hat01`
		pieceModel = `obj\char\b_piece\b_piece_cloth01`
		blendModel = `obj\char\b_jianghu001\b_cloth001`
		lookModel  = `obj\char\b_look\b_look_cloth01`
	)
	attireHooks(t, nil, nil, func(blend string, sex int) (EquipLook, bool) {
		if blend == "Tab_b_cloth0001" {
			return EquipLook{Model: blendModel}, true
		}
		return EquipLook{}, false
	}, nil)
	t.Cleanup(func() { SetEquipLooks(nil) })
	SetEquipLooks(func(configID string, sex int) (EquipLook, bool) {
		if configID == "cloth_b0005" {
			return EquipLook{Model: lookModel}, true
		}
		return EquipLook{}, false
	})
	state := &rolestate.RoleState{Sex: 1, Appearance: []string{"", "", "", "", `obj\char\b_hair001`}, Equips: []rolestate.EquipItem{
		{Slot: EquipSlotCloth, ConfigID: "cloth_b0003", EquipType: "Cloth", ItemTraits: rolestate.ItemTraits{Blend: "Tab_b_cloth0001"}},
	}}
	cardLayers(t, nil)
	if got := EquipSlotModel(state, EquipSlotCloth); got != blendModel {
		t.Fatalf("无取面：图纸层 %q", got)
	}
	cardLayers(t, func(*rolestate.RoleState) CosmeticLayers { return CosmeticLayers{} })
	if got := EquipSlotModel(state, EquipSlotCloth); got != blendModel {
		t.Fatalf("空装饰层应同旧口径：%q", got)
	}
	if got := EquipSlotModel(state, EquipSlotPants); got != bareBodyModel("b", "pants") {
		t.Fatalf("空槽裸身：%q", got)
	}
	// 分件。
	cardLayers(t, func(*rolestate.RoleState) CosmeticLayers {
		return CosmeticLayers{Pieces: map[string]string{"Cloth": pieceModel}}
	})
	if got := EquipSlotModel(state, EquipSlotCloth); got != pieceModel {
		t.Fatalf("分件层：%q", got)
	}
	if got := wornSlotModel(state, EquipSlotCloth); got != pieceModel {
		t.Fatalf("wornSlotModel 分件层：%q", got)
	}
	// 整套只声明帽子：帽＝套装头模，衣仍下落到分件。
	cardLayers(t, func(*rolestate.RoleState) CosmeticLayers {
		return CosmeticLayers{Suit: map[string]string{"Hat": suitHat}, Pieces: map[string]string{"Cloth": pieceModel}}
	})
	if got := EquipSlotModel(state, EquipSlotHat); got != suitHat {
		t.Fatalf("整套头模：%q", got)
	}
	if got := EquipSlotModel(state, EquipSlotCloth); got != pieceModel {
		t.Fatalf("整套未声明部位应下落分件：%q", got)
	}
	// 整套声明衣：衣＝整套，帽仍＝整套头模；裤下落到裸身（分件没声明）。
	cardLayers(t, func(*rolestate.RoleState) CosmeticLayers {
		return CosmeticLayers{Suit: map[string]string{"Cloth": suitModel, "Hat": suitHat}, Pieces: map[string]string{"Cloth": pieceModel}}
	})
	if got := EquipSlotModel(state, EquipSlotCloth); got != suitModel {
		t.Fatalf("整套层：%q", got)
	}
	// 卡牌最高；卡只声明衣时帽仍是套装头模；空槽（裤）卡也顶上。
	cardLayers(t, func(*rolestate.RoleState) CosmeticLayers {
		return CosmeticLayers{
			Cards:  map[string]string{"Cloth": cardModel, "Pants": `obj\char\b_card\b_card_pants01`},
			Suit:   map[string]string{"Cloth": suitModel, "Hat": suitHat},
			Pieces: map[string]string{"Cloth": pieceModel},
		}
	})
	if got := EquipSlotModel(state, EquipSlotCloth); got != cardModel {
		t.Fatalf("卡牌层：%q", got)
	}
	if got := wornSlotModel(state, EquipSlotCloth); got != cardModel {
		t.Fatalf("wornSlotModel 卡牌层：%q", got)
	}
	if got := EquipSlotModel(state, EquipSlotHat); got != suitHat {
		t.Fatalf("卡未声明帽应下落套装头模：%q", got)
	}
	if got := EquipSlotModel(state, EquipSlotPants); got != `obj\char\b_card\b_card_pants01` {
		t.Fatalf("空槽卡模型：%q", got)
	}
	if got := wornSlotModel(state, EquipSlotPants); got != `obj\char\b_card\b_card_pants01` {
		t.Fatalf("空槽 wornSlotModel 卡模型：%q", got)
	}
	// 武器槽不参与装饰层合成。
	if got := EquipSlotModel(state, EquipSlotWeapon); got != "" {
		t.Fatalf("武器槽：%q", got)
	}
	// 分件在图纸 / 外观之上：槽上的件有图纸时仍取分件。
	state.Equips[0].ItemTraits.Blend = ""
	state.Equips[0].ConfigID = "cloth_b0005"
	cardLayers(t, func(*rolestate.RoleState) CosmeticLayers {
		return CosmeticLayers{Pieces: map[string]string{"Cloth": pieceModel}}
	})
	if got := EquipSlotModel(state, EquipSlotCloth); got != pieceModel {
		t.Fatalf("分件应先于外观数据：%q", got)
	}
	cardLayers(t, nil)
	if got := EquipSlotModel(state, EquipSlotCloth); got != lookModel {
		t.Fatalf("外观数据层：%q", got)
	}
	// CosmeticHead：卡 > 整套 > 分件。
	if got := CosmeticHead(CosmeticLayers{Cards: map[string]string{"Hat": "c"}, Suit: map[string]string{"Hat": "s"}}); got != "c" {
		t.Fatalf("CosmeticHead 卡：%q", got)
	}
	if got := CosmeticHead(CosmeticLayers{Suit: map[string]string{"Hat": "s"}, Pieces: map[string]string{"Hat": "p"}}); got != "s" {
		t.Fatalf("CosmeticHead 整套：%q", got)
	}
	if got := CosmeticHead(CosmeticLayers{Pieces: map[string]string{"Hat": "p"}}); got != "p" {
		t.Fatalf("CosmeticHead 分件：%q", got)
	}
	if got := CosmeticHead(CosmeticLayers{}); got != "" {
		t.Fatalf("CosmeticHead 空：%q", got)
	}
	if (CosmeticLayers{}).Any() || !(CosmeticLayers{Waist: "w"}).Any() {
		t.Fatal("Any")
	}
}

// 风物志的头（CardHead，cosmetic.go）是帽位最低的一档：卡牌帽 / 服装声明不渲染 / 槽上的真帽
// （图纸、外观数据）都轮不到才顶上，只排在建角发型之前；单值与 0x0D（EquipSlotModel）、外观组
// （wornSlotModel）、旁观者建档同源；只在帽位；Hair 从不动。
func TestCardHeadLowestHatTier(t *testing.T) {
	const (
		head      = `obj\char\b_festival_1_62\b_helmet_1_62`
		cardHat   = `obj\char\b_card\b_card_hat01`
		lookHat   = `obj\char\b_look\b_look_hat01`
		blendHat  = `obj\char\b_blend\b_blend_hat01`
		suitCloth = `obj\char\b_suit\b_suit_cloth01`
	)
	attireHooks(t, nil, nil, func(blend string, sex int) (EquipLook, bool) {
		if blend == "Tab_hat0001" {
			return EquipLook{Model: blendHat}, true
		}
		return EquipLook{}, false
	}, nil)
	t.Cleanup(func() { SetEquipLooks(nil) })
	SetEquipLooks(func(configID string, sex int) (EquipLook, bool) {
		if configID == "helmet_b0001" {
			return EquipLook{Model: lookHat}, true
		}
		return EquipLook{}, false
	})
	state := &rolestate.RoleState{Sex: 1, Appearance: []string{"", "", "", "", `obj\char\b_hair001`}}
	hair := HairModel(state)
	layers := func(l CosmeticLayers) {
		t.Helper()
		cardLayers(t, func(*rolestate.RoleState) CosmeticLayers { return l })
	}
	// model 单值 / 0x0D 的帽位；worn 外观组的帽位（空＝跳过保持客户端现值）。
	model := func(where, want string) {
		t.Helper()
		if got := EquipSlotModel(state, EquipSlotHat); got != want {
			t.Fatalf("%s：帽位=%q want %q", where, got, want)
		}
	}
	worn := func(where, want string) {
		t.Helper()
		if got := wornSlotModel(state, EquipSlotHat); got != want {
			t.Fatalf("%s：外观组的帽位=%q want %q", where, got, want)
		}
	}
	// 没登记取面 / 空装饰层：帽位回填发型，外观组不带帽（旧口径）。
	cardLayers(t, nil)
	model("没取面", hair)
	layers(CosmeticLayers{})
	model("空装饰层", hair)
	worn("空装饰层", "")
	// 头在位：单值 / 0x0D / 外观组都是它；别的槽不受影响。
	layers(CosmeticLayers{CardHead: head})
	model("风物志的头", head)
	worn("风物志的头", head)
	if got := EquipSlotModel(state, EquipSlotCloth); got != bareBodyModel("b", "cloth") {
		t.Fatalf("头只管帽位：衣=%q", got)
	}
	if got := wornSlotModel(state, EquipSlotCloth); got != "" {
		t.Fatalf("头只管帽位：外观组的衣=%q", got)
	}
	appearance := EquipAppearanceProps(state)
	if propTextOf(appearance, "Hat") != head || propTextOf(appearance, "Hair") != "" {
		t.Fatalf("外观组应带 Hat＝头、不带 Hair：%v", appearance)
	}
	ctx := testContext(t)
	ctx.State = *state
	_, _, _, _, props := decodeBystanderFrame(t, mustBystanderFrame(t, ctx))
	if got := propTextOf(props, "Hat"); got != head || propTextOf(props, "Hair") != hair {
		t.Fatalf("旁观者建档应带 Hat＝头、Hair＝建号发型：Hat=%q Hair=%q", got, propTextOf(props, "Hair"))
	}
	// 卡牌帽（帽卡 / 自带 Hat 的卡）压过它。
	layers(CosmeticLayers{Cards: map[string]string{"Hat": cardHat}, CardHead: head})
	model("卡牌帽", cardHat)
	worn("卡牌帽", cardHat)
	// 服装声明帽不渲染：不渲染，不落到头。
	layers(CosmeticLayers{Suit: map[string]string{"Cloth": suitCloth}, SuitHidden: map[string]bool{"Hat": true}, CardHead: head})
	model("服装不渲染帽", "")
	worn("服装不渲染帽", "")
	// 槽上的真帽：外观数据 / 图纸都压过它；帽件没有外观数据才落到头。
	layers(CosmeticLayers{CardHead: head})
	state.Equips = []rolestate.EquipItem{{Slot: EquipSlotHat, ConfigID: "helmet_b0001", EquipType: "Hat", ItemType: 140}}
	model("真帽外观数据", lookHat)
	worn("真帽外观数据", lookHat)
	state.Equips[0].ItemTraits.Blend = "Tab_hat0001"
	model("真帽图纸", blendHat)
	worn("真帽图纸", blendHat)
	state.Equips[0].ItemTraits.Blend, state.Equips[0].ConfigID = "", "helmet_nolook"
	model("帽件没有外观数据", head)
	worn("帽件没有外观数据", head)
	// 头撤掉：回发型。
	state.Equips = nil
	layers(CosmeticLayers{})
	model("头撤掉", hair)
	worn("头撤掉", "")
}

// 外观 0x10 组：登记取面但没有任何装饰层 → 与没登记逐字节一致；有装饰层 → ShowEquipType
// 回显存档档位、空槽出装饰模型、卡武器换 Weapon，组尾带非空装饰属性 WeaponMode / Cloak /
// Waist / CardDecorates（与 0x0D 的 CosmeticProps 同一份）。装饰头模在位时只占 Hat——本组从不带
// Hair（官服 Hair 恒为建角发型、运行期 0 帧；2026-12-09 订正，此前头模在位追加 Hair=""）。
func TestEquipAppearancePropsCosmetic(t *testing.T) {
	t.Cleanup(func() { SetEquipLooks(nil) })
	state := &rolestate.RoleState{Sex: 1, Appearance: []string{"", "", "", "", `obj\char\b_hair001`}, ShowEquipType: 1, Equips: []rolestate.EquipItem{
		{Slot: EquipSlotPants, ConfigID: "pants_b0002", EquipType: "Pants"},
	}}
	cardLayers(t, nil)
	plain := EquipAppearanceProps(state)
	cardLayers(t, func(*rolestate.RoleState) CosmeticLayers { return CosmeticLayers{} })
	same := EquipAppearanceProps(state)
	if len(plain) != len(same) {
		t.Fatalf("空装饰层属性数=%d want %d", len(same), len(plain))
	}
	for i := range plain {
		if plain[i].Name != same[i].Name || plain[i].Index != same[i].Index ||
			plain[i].Value.Text != same[i].Value.Text || plain[i].Value.Byte != same[i].Value.Byte {
			t.Fatalf("空装饰层第 %d 项变了：%+v vs %+v", i, same[i], plain[i])
		}
	}
	dressed := func() CosmeticLayers {
		return CosmeticLayers{
			Cards:      map[string]string{"Hat": `obj\char\b_card\b_card_hat01`, "Cloth": `obj\char\b_card\b_card_cloth01`},
			Weapon:     "blade_card_001",
			WeaponMode: "blade1_1",
			Cloak:      "back_1",
			Waist:      "waist_1",
			Decorates:  "back:back_1",
		}
	}
	cardLayers(t, func(*rolestate.RoleState) CosmeticLayers { return dressed() })
	props := EquipAppearanceProps(state)
	var names []string
	values := map[string]PropertyValue{}
	for _, p := range props {
		names = append(names, p.Name)
		values[p.Name] = p.Value
	}
	want := []string{"ShowEquipType", "Cloth", "Pants", "Hat", "ShotWeapon", "Weapon", "ActionSet", "WeaponMode", "Cloak", "Waist", "CardDecorates"}
	if len(names) != len(want) {
		t.Fatalf("属性序=%v want %v", names, want)
	}
	for i := range want {
		if names[i] != want[i] {
			t.Fatalf("属性序=%v want %v", names, want)
		}
	}
	for _, p := range plain {
		if p.Name == "Hair" { // 没装饰层的号这一组也从不带 Hair
			t.Fatalf("外观组不该带 Hair：%+v", p)
		}
	}
	if values["ShowEquipType"].Byte != 1 {
		t.Fatalf("ShowEquipType=%d want 1（回显存档档位，取面不顶）", values["ShowEquipType"].Byte)
	}
	if values["Cloth"].Text != `obj\char\b_card\b_card_cloth01` {
		t.Fatalf("空槽应出卡模型：Cloth=%q", values["Cloth"].Text)
	}
	if values["Pants"].Text != clothSeriesModel("b", "pants", 2) {
		t.Fatalf("装饰层没声明的部位应落到真实装备：%q", values["Pants"].Text)
	}
	if values["Hat"].Text != `obj\char\b_card\b_card_hat01` {
		t.Fatalf("Hat=%q", values["Hat"].Text)
	}
	if _, has := values["Hair"]; has { // 装饰头模在位也不动 Hair
		t.Fatalf("装饰头模在位外观组不该带 Hair：%v", names)
	}
	if values["Weapon"].Text != "blade_card_001" || values["WeaponMode"].Text != "blade1_1" {
		t.Fatalf("Weapon=%q WeaponMode=%q", values["Weapon"].Text, values["WeaponMode"].Text)
	}
	if values["ActionSet"].Text != "" {
		t.Fatalf("没穿武器 ActionSet=%q", values["ActionSet"].Text)
	}
	// 装饰属性跟 0x0D 的 CosmeticProps 同一份：非空才带（披风 / 腰饰 / 背饰臂饰旗）。
	if values["Cloak"].Text != "back_1" || values["Waist"].Text != "waist_1" || values["CardDecorates"].Text != "back:back_1" {
		t.Fatalf("装饰属性 Cloak=%q Waist=%q CardDecorates=%q", values["Cloak"].Text, values["Waist"].Text, values["CardDecorates"].Text)
	}
	// 越界存档档位回 0。
	state.ShowEquipType = 7
	cardLayers(t, func(*rolestate.RoleState) CosmeticLayers { return CosmeticLayers{} })
	for _, p := range EquipAppearanceProps(state) {
		if p.Name == "ShowEquipType" && p.Value.Byte != 0 {
			t.Fatalf("越界档位应回 0：%d", p.Value.Byte)
		}
	}
	// 没有卡武器 → 不带 WeaponMode；只有披风 → 组尾只带 Cloak（Hair 三种情形都不带）。
	state.ShowEquipType = 1
	cardLayers(t, func(*rolestate.RoleState) CosmeticLayers { return CosmeticLayers{Cloak: "back_1"} })
	props = EquipAppearanceProps(state)
	if len(props) == 0 || props[len(props)-1].Name != "Cloak" || props[len(props)-1].Value.Text != "back_1" {
		t.Fatalf("只有披风时组尾应带 Cloak：%+v", props)
	}
	for _, p := range props {
		if p.Name == "Hair" || p.Name == "WeaponMode" || p.Name == "Waist" || p.Name == "CardDecorates" {
			t.Fatalf("不应带 %s", p.Name)
		}
	}
}

// 回落线只有两条、逐部位回落（用户 2026-12-04）：分件装没声明的部位就是真实装备；服装声明
// 不渲染的部位不渲染（用户 2026-12-05「按试穿逻辑改」：按服装表的帽 / 裤 / 鞋外观包列逐部位
// 判——-1、整套 180 的 0 / 缺列不渲染，时装外套的 0 / 缺列保留装备件；此前是「有衣没裤」一刀
// 切）。三条通道（2026-12-05 订正「不渲染 ≠ 空槽基线」——空槽基线是江湖装的默认装，服装
// 在显示时带它就是用户报的「身份装档把默认装并进来显示」）：
//   - 0x10 外观组通道（wornSlotModel）：被盖住的槽跳过；
//   - 运行期单值帧通道（EquipSlotModel）：回空串（官服 大号服装切换 t=26.944：切北原身份装
//     → 帽 / 裤 / 鞋三个单值帧都是空串）；
//   - 0x0D 通道：被盖住的帽 / 裤 / 鞋不带（官服整体装建档帽 / 裤 / 鞋 0 帧，Hair 照带）。
//
// 声明了裤的分件装三条通道同值。
func TestCosmeticWholeBodyAndPerPart(t *testing.T) {
	t.Cleanup(func() { SetEquipLooks(nil) })
	const (
		suitModel  = `obj\char\b_suit\b_suit_cloth01`
		suitPants  = `obj\char\b_suit\b_suit_pants01`
		suitHat    = `obj\char\b_suit\b_suit_hat01`
		coatModel  = `obj\char\b_coat\b_coat`
		coatHat    = `obj\char\b_coat\b_coat_h`
		pantsCard  = `obj\char\b_card\b_card_pants01`
		cardCloth  = `obj\char\b_card\b_card_cloth01`
		coatShoes  = `obj\char\b_coat\b_coat_shoes`
		lookHat    = `obj\char\b_look\b_look_hat01`
		hairModel  = `obj\char\b_hair001`
		bareCloth  = `obj\char\b_jianghu000\b_cloth000`
		barePants  = `obj\char\b_jianghu000\b_pants000`
		bareShoes  = `obj\char\b_jianghu000\b_shoes000`
		equipPants = `obj\char\b_jianghu002\b_pants002`
		equipShoes = `obj\char\b_jianghu002\b_shoes002`
	)
	SetEquipLooks(func(configID string, sex int) (EquipLook, bool) {
		if configID == "helmet_b0002" {
			return EquipLook{Model: lookHat}, true
		}
		return EquipLook{}, false
	})
	state := &rolestate.RoleState{Sex: 1, Appearance: []string{"", "", "", "", hairModel}, Equips: []rolestate.EquipItem{
		{Slot: EquipSlotPants, ConfigID: "pants_b0002", EquipType: "Pants"},
		{Slot: EquipSlotShoes, ConfigID: "shoes_b0002", EquipType: "Shoes"},
		{Slot: EquipSlotHat, ConfigID: "helmet_b0002", EquipType: "Hat"},
	}}
	if bareBodyModel("b", "pants") != barePants || bareBodyModel("b", "shoes") != bareShoes ||
		clothSeriesModel("b", "pants", 2) != equipPants || clothSeriesModel("b", "shoes", 2) != equipShoes {
		t.Fatalf("夹具模型路径变了：%q %q %q %q", bareBodyModel("b", "pants"), bareBodyModel("b", "shoes"), clothSeriesModel("b", "pants", 2), clothSeriesModel("b", "shoes", 2))
	}
	for slot, want := range map[int]string{EquipSlotPants: equipPants, EquipSlotShoes: equipShoes, EquipSlotHat: lookHat} {
		if got := EquipSlotModel(state, slot); got != want {
			t.Fatalf("没有装饰层 槽 %d=%q want %q", slot, got, want)
		}
	}
	// check：四槽逐槽对拍三条通道。push＝运行期单值帧通道（EquipSlotModel）应有的值；groupWorn
	// ＝外观组通道应有的值（空＝该槽跳过）；hidden＝是否被整体装盖住（盖住的帽 / 裤 / 鞋 0x0D 不带）。
	check := func(step string, layers CosmeticLayers, push, groupWorn map[int]string, hidden map[int]bool) {
		t.Helper()
		ctx := testContext(t)
		ctx.State = *state
		frame, err := AppearanceFrame(ctx)
		if err != nil {
			t.Fatal(err)
		}
		var names []string
		materialize := map[string]string{}
		for _, p := range walkAppearanceProps(t, frame) {
			names = append(names, p.name)
			materialize[p.name] = p.val
		}
		for _, slot := range []int{EquipSlotCloth, EquipSlotPants, EquipSlotShoes, EquipSlotHat} {
			if got := EquipSlotModel(state, slot); got != push[slot] {
				t.Fatalf("%s：单值帧通道 槽 %d=%q want %q", step, slot, got, push[slot])
			}
			if got := wornSlotModel(state, slot); got != groupWorn[slot] {
				t.Fatalf("%s：外观组通道 槽 %d=%q want %q", step, slot, got, groupWorn[slot])
			}
			if got := CosmeticHidden(layers, slot); got != hidden[slot] {
				t.Fatalf("%s：CosmeticHidden 槽 %d=%v want %v", step, slot, got, hidden[slot])
			}
			// 0x0D：衣恒带；帽 / 裤 / 鞋被整体装盖住时不带（不渲染，不是空槽基线）；带了的同单值帧。
			name := EquipSlotPropName(slot)
			value, has := materialize[name]
			if hidden[slot] {
				if has {
					t.Fatalf("%s：0x0D 不应带被整体装盖住的 %s（=%q）", step, name, value)
				}
			} else if !has || value != push[slot] {
				t.Fatalf("%s：0x0D 通道 %s=%q（有=%v）want %q", step, name, value, has, push[slot])
			}
		}
		// 0x0D 属性序不变：Hair → Face → Cloth → [Pants] → [Shoes] → ActionSet。
		wantOrder := []string{"Hair", "Face", "Cloth"}
		if !hidden[EquipSlotPants] {
			wantOrder = append(wantOrder, "Pants")
		}
		if !hidden[EquipSlotShoes] {
			wantOrder = append(wantOrder, "Shoes")
		}
		wantOrder = append(wantOrder, "ActionSet")
		at := slices.Index(names, "Hair")
		if at < 0 || !slices.Equal(names[at:min(at+len(wantOrder), len(names))], wantOrder) {
			t.Fatalf("%s：0x0D 属性序=%v want %v 起于 Hair", step, names, wantOrder)
		}
		// Hair 恒为建号发型：装饰头模在位也不清（官服建档 Hair 恒发，2026-12-09 订正）。
		if materialize["Hair"] != hairModel {
			t.Fatalf("%s：0x0D 的 Hair=%q want 建号发型 %q", step, materialize["Hair"], hairModel)
		}
		var groupNames []string
		for _, p := range EquipAppearanceProps(state) {
			groupNames = append(groupNames, p.Name)
		}
		want := []string{"ShowEquipType"}
		for _, pair := range []struct {
			slot int
			name string
		}{{EquipSlotCloth, "Cloth"}, {EquipSlotPants, "Pants"}, {EquipSlotShoes, "Shoes"}, {EquipSlotHat, "Hat"}} {
			if groupWorn[pair.slot] != "" {
				want = append(want, pair.name)
			}
		}
		// 外观组从不带 Hair（此前装饰头模在位追加 Hair=""，2026-12-09 订正去掉）。
		if slices.Contains(groupNames, "Hair") {
			t.Fatalf("%s：外观组不该带 Hair：%v", step, groupNames)
		}
		want = append(want, "ShotWeapon", "Weapon", "ActionSet")
		if !slices.Equal(groupNames, want) {
			t.Fatalf("%s：外观组=%v want %v", step, groupNames, want)
		}
	}
	// use 登记装饰层并返回（check 对拍 CosmeticHidden 用）。
	use := func(layers CosmeticLayers) CosmeticLayers {
		cardLayers(t, func(*rolestate.RoleState) CosmeticLayers { return layers })
		return layers
	}

	// 分件装声明衣裤：衣裤＝整套，鞋 / 帽落到真实装备（三条通道同值）。
	check("分件整套", use(CosmeticLayers{Suit: map[string]string{"Cloth": suitModel, "Pants": suitPants}}),
		map[int]string{EquipSlotCloth: suitModel, EquipSlotPants: suitPants, EquipSlotShoes: equipShoes, EquipSlotHat: lookHat},
		map[int]string{EquipSlotCloth: suitModel, EquipSlotPants: suitPants, EquipSlotShoes: equipShoes, EquipSlotHat: lookHat},
		map[int]bool{})

	allHidden := map[string]bool{"Hat": true, "Pants": true, "Shoes": true}
	// 整套缺列的帽 / 裤 / 鞋不渲染（单值帧回空串、0x0D 不带），不露出真实装备，也不带空槽
	// 基线（江湖装的默认装 / 发型）。
	check("整体整套", use(CosmeticLayers{Suit: map[string]string{"Cloth": suitModel}, SuitHidden: allHidden}),
		map[int]string{EquipSlotCloth: suitModel, EquipSlotPants: "", EquipSlotShoes: "", EquipSlotHat: ""},
		map[int]string{EquipSlotCloth: suitModel},
		map[int]bool{EquipSlotPants: true, EquipSlotShoes: true, EquipSlotHat: true})

	// 整体装自带帽：帽＝整套的，裤 / 鞋仍不渲染。
	check("整体整套带帽", use(CosmeticLayers{Suit: map[string]string{"Cloth": suitModel, "Hat": suitHat}, SuitHidden: map[string]bool{"Pants": true, "Shoes": true}}),
		map[int]string{EquipSlotCloth: suitModel, EquipSlotPants: "", EquipSlotShoes: "", EquipSlotHat: suitHat},
		map[int]string{EquipSlotCloth: suitModel, EquipSlotHat: suitHat},
		map[int]bool{EquipSlotPants: true, EquipSlotShoes: true})

	// 时装外套（裤鞋 -1）+ 裤卡：卡牌声明的部位照常显示，没声明的鞋不渲染、帽＝外套自带的。
	check("整体外套加裤卡", use(CosmeticLayers{Pieces: map[string]string{"Cloth": coatModel, "Hat": coatHat}, PiecesHidden: allHidden, Cards: map[string]string{"Pants": pantsCard}}),
		map[int]string{EquipSlotCloth: coatModel, EquipSlotPants: pantsCard, EquipSlotShoes: "", EquipSlotHat: coatHat},
		map[int]string{EquipSlotCloth: coatModel, EquipSlotPants: pantsCard, EquipSlotHat: coatHat},
		map[int]bool{EquipSlotShoes: true})

	// 三态（客户端试穿 try_put_on）：时装外套帽 / 鞋列写 0＝保留身上原来的装备件，只有裤 -1。
	// 「有衣没裤」不再是整体装。
	equipFour := map[int]string{EquipSlotCloth: coatModel, EquipSlotPants: equipPants, EquipSlotShoes: equipShoes, EquipSlotHat: lookHat}
	check("外套保留装备件", use(CosmeticLayers{Pieces: map[string]string{"Cloth": coatModel}, PiecesHidden: map[string]bool{"Pants": true}}),
		map[int]string{EquipSlotCloth: coatModel, EquipSlotPants: "", EquipSlotShoes: equipShoes, EquipSlotHat: lookHat},
		map[int]string{EquipSlotCloth: coatModel, EquipSlotShoes: equipShoes, EquipSlotHat: lookHat},
		map[int]bool{EquipSlotPants: true})
	// 外套三列都没写：有衣没裤也不是整体装，裤 / 鞋 / 帽都是真实装备。
	check("外套没写裤鞋帽", use(CosmeticLayers{Pieces: map[string]string{"Cloth": coatModel}}),
		equipFour, equipFour, map[int]bool{})
	// 单件的时装帽压过外套的「帽不渲染」：给了模型的部位不算被盖住。
	check("分件帽压不渲染", use(CosmeticLayers{Pieces: map[string]string{"Cloth": coatModel, "Hat": coatHat}, PiecesHidden: allHidden}),
		map[int]string{EquipSlotCloth: coatModel, EquipSlotPants: "", EquipSlotShoes: "", EquipSlotHat: coatHat},
		map[int]string{EquipSlotCloth: coatModel, EquipSlotHat: coatHat},
		map[int]bool{EquipSlotPants: true, EquipSlotShoes: true})
	// 身上一件真装备都没有（江湖装的默认装＝裸身 000 族）：不渲染的部位同样不渲染——单值帧
	// 回空串、0x0D 不带，不能把默认装并进来（用户 2026-12-05 报的就是这个）。
	dressed := state.Equips
	state.Equips = nil
	check("空身穿整体整套", use(CosmeticLayers{Suit: map[string]string{"Cloth": suitModel}, SuitHidden: allHidden}),
		map[int]string{EquipSlotCloth: suitModel, EquipSlotPants: "", EquipSlotShoes: "", EquipSlotHat: ""},
		map[int]string{EquipSlotCloth: suitModel},
		map[int]bool{EquipSlotPants: true, EquipSlotShoes: true, EquipSlotHat: true})
	// 空身穿没写裤鞋帽的外套：裤 / 鞋落到默认装（这时带默认装是对的，回落线只有两条）。
	check("空身穿保留装备件的外套", use(CosmeticLayers{Pieces: map[string]string{"Cloth": coatModel}, PiecesHidden: map[string]bool{"Pants": true}}),
		map[int]string{EquipSlotCloth: coatModel, EquipSlotPants: "", EquipSlotShoes: bareShoes, EquipSlotHat: hairModel},
		map[int]string{EquipSlotCloth: coatModel}, // 鞋 / 帽位空槽：外观组跳过
		map[int]bool{EquipSlotPants: true})
	// 卸掉整套（没有任何装饰层声明）：才是空槽基线（衣裤鞋裸身 000 族、帽位发型）。
	check("空身卸整套", use(CosmeticLayers{}),
		map[int]string{EquipSlotCloth: bareCloth, EquipSlotPants: barePants, EquipSlotShoes: bareShoes, EquipSlotHat: hairModel},
		map[int]string{},
		map[int]bool{})
	state.Equips = dressed

	// 时装档衣是卡牌的分件衣、身上还有声明裤鞋不渲染的外套：显示的衣不是外套的，它不盖——裤落到
	// 真实装备，鞋分件照常。
	check("卡衣压整体外套", use(CosmeticLayers{Cards: map[string]string{"Cloth": cardCloth}, Pieces: map[string]string{"Cloth": coatModel, "Shoes": coatShoes}, PiecesHidden: map[string]bool{"Pants": true}}),
		map[int]string{EquipSlotCloth: cardCloth, EquipSlotPants: equipPants, EquipSlotShoes: coatShoes, EquipSlotHat: lookHat},
		map[int]string{EquipSlotCloth: cardCloth, EquipSlotPants: equipPants, EquipSlotShoes: coatShoes, EquipSlotHat: lookHat},
		map[int]bool{})

	// 卡衣压声明帽裤鞋不渲染的整套：同理，整套不在显示就不盖。
	cardOverSuit := map[int]string{EquipSlotCloth: cardCloth, EquipSlotPants: equipPants, EquipSlotShoes: equipShoes, EquipSlotHat: lookHat}
	check("卡衣压整套", use(CosmeticLayers{Cards: map[string]string{"Cloth": cardCloth}, Suit: map[string]string{"Cloth": suitModel}, SuitHidden: allHidden}),
		cardOverSuit, cardOverSuit, map[int]bool{})

	// 分件外套（声明了裤、没声明不渲染）：鞋 / 帽落到真实装备。
	check("分件外套", use(CosmeticLayers{Pieces: map[string]string{"Cloth": coatModel, "Pants": suitPants}}),
		map[int]string{EquipSlotCloth: coatModel, EquipSlotPants: suitPants, EquipSlotShoes: equipShoes, EquipSlotHat: lookHat},
		map[int]string{EquipSlotCloth: coatModel, EquipSlotPants: suitPants, EquipSlotShoes: equipShoes, EquipSlotHat: lookHat},
		map[int]bool{})

	// 只有时装帽分件（没有衣）不是整体装：其余部位照常是真实装备。
	check("只有时装帽", use(CosmeticLayers{Pieces: map[string]string{"Hat": coatHat}}),
		map[int]string{EquipSlotCloth: bareCloth, EquipSlotPants: equipPants, EquipSlotShoes: equipShoes, EquipSlotHat: coatHat},
		map[int]string{EquipSlotPants: equipPants, EquipSlotShoes: equipShoes, EquipSlotHat: coatHat},
		map[int]bool{})
}

// 0x0D：装饰头模在位只占 Hat、Hair 照带（建号发型；2026-12-09 订正，此前清空）；撤掉后 Hair
// 不变、Hat 回填发型；ShowEquipType 回显存档档位（非 0 才带）；WeaponMode / Cloak / Waist /
// CardDecorates 非空才带。
func TestAppearanceFrameCosmetic(t *testing.T) {
	cardLayers(t, nil)
	ctx := testContext(t)
	frame, err := AppearanceFrame(ctx)
	if err != nil {
		t.Fatal(err)
	}
	bare := decodeAppearanceProps(t, frame)
	for _, name := range []string{"WeaponMode", "Cloak", "Waist", "CardDecorates"} {
		if _, has := bare[name]; has {
			t.Fatalf("没有装饰层不应带 %s", name)
		}
	}
	ctx.State.ShowEquipType = 2
	cardLayers(t, func(*rolestate.RoleState) CosmeticLayers {
		return CosmeticLayers{Cards: map[string]string{"Hat": `obj\char\b_card\b_card_hat01`}, WeaponMode: "bow1_1", Cloak: "back_1", Decorates: "back:back_1;Arm:arm_5"}
	})
	frame, err = AppearanceFrame(ctx)
	if err != nil {
		t.Fatal(err)
	}
	dressed := decodeAppearanceProps(t, frame)
	// 官服形：戴着卡牌头模的玩家建档同样 Hair=g_hairX（群战包 541 人全带）。
	if dressed["Hat"] != `obj\char\b_card\b_card_hat01` || dressed["Hair"] == "" || dressed["Hair"] != bare["Hair"] {
		t.Fatalf("Hat=%q Hair=%q want Hair＝建号发型 %q", dressed["Hat"], dressed["Hair"], bare["Hair"])
	}
	if dressed["ShowEquipType"] != "2" || dressed["WeaponMode"] != "bow1_1" || dressed["Cloak"] != "back_1" || dressed["CardDecorates"] != "back:back_1;Arm:arm_5" {
		t.Fatalf("装饰属性：show=%q wm=%q cloak=%q deco=%q", dressed["ShowEquipType"], dressed["WeaponMode"], dressed["Cloak"], dressed["CardDecorates"])
	}
	if _, has := dressed["Waist"]; has {
		t.Fatal("空 Waist 不应带")
	}
	// 装饰头模撤掉：Hair 不动、Hat 回填发型；存档档位 0（不带）。
	ctx.State.ShowEquipType = 0
	cardLayers(t, func(*rolestate.RoleState) CosmeticLayers { return CosmeticLayers{Cloak: "back_1"} })
	frame, err = AppearanceFrame(ctx)
	if err != nil {
		t.Fatal(err)
	}
	restored := decodeAppearanceProps(t, frame)
	if restored["Hair"] != bare["Hair"] || restored["Hat"] != bare["Hair"] {
		t.Fatalf("Hair=%q Hat=%q want %q", restored["Hair"], restored["Hat"], bare["Hair"])
	}
	if _, has := restored["ShowEquipType"]; has {
		t.Fatal("ShowEquipType=0 不进 0x0D")
	}
}

// View40 预留段：登录整推在已学技能行之后带卡牌技能行（785 起），行形态＝追加行
// （不带 MaxLevel）＋行内 CanUse；没登记 / 没技能零行；超出 15 条截断；清位帧 15 张。
func TestSkillViewFramesCardRows(t *testing.T) {
	state := rolestate.RoleState{Skills: []rolestate.StarterSkill{{ConfigID: "zs_normal_00", ItemType: 1000, Level: 1}}}
	cardSkillIDsHook(t, nil)
	frames, err := SkillViewFrames(state)
	if err != nil {
		t.Fatal(err)
	}
	if len(frames) != 2 {
		t.Fatalf("没登记取面：帧数=%d want 2", len(frames))
	}
	cardSkillIDsHook(t, func(rolestate.RoleState) []string { return []string{"fwz_weapon_005", "fwz_s024_003"} })
	frames, err = SkillViewFrames(state)
	if err != nil {
		t.Fatal(err)
	}
	if len(frames) != 4 {
		t.Fatalf("帧数=%d want 4", len(frames))
	}
	for i, id := range []string{"fwz_weapon_005", "fwz_s024_003"} {
		f := frames[2+i]
		if f[0] != 0x18 || binary.LittleEndian.Uint16(f[1:]) != ViewportSkill || binary.LittleEndian.Uint16(f[3:]) != uint16(785+i) {
			t.Fatalf("卡牌技能行帧头：%x", f[:7])
		}
		want, err := ViewAddFrame(ViewportSkill, uint16(785+i), skillRowProps(state, rolestate.StarterSkill{ConfigID: id, Level: 1}, true, false))
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(f, want) {
			t.Fatalf("行字节与追加行形态不同：%x vs %x", f, want)
		}
		row := attireRowProps(t, skillRowProps(state, rolestate.StarterSkill{ConfigID: id, Level: 1}, true, false))
		if _, has := row["MaxLevel"]; has {
			t.Fatal("卡牌技能行不带 MaxLevel")
		}
		if canUse, has := row["CanUse"]; !has || canUse.Byte != 1 {
			t.Fatalf("卡牌技能行应带 CanUse=1（技能目录缺席时没有使用限制＝可用）：%v", canUse)
		}
	}
	many := make([]string, 20)
	for i := range many {
		many[i] = "fwz_skill"
	}
	cardSkillIDsHook(t, func(rolestate.RoleState) []string { return many })
	frames, err = CardSkillViewRows(state, many)
	if err != nil || len(frames) != CardSkillViewMax {
		t.Fatalf("超出应截断：%v %d", err, len(frames))
	}
	clear := CardSkillViewClearFrames()
	if len(clear) != CardSkillViewMax {
		t.Fatalf("清位帧数=%d", len(clear))
	}
	last := clear[CardSkillViewMax-1]
	if last[0] != 0x19 || binary.LittleEndian.Uint16(last[1:]) != ViewportSkill || binary.LittleEndian.Uint16(last[3:]) != 799 {
		t.Fatalf("末张清位帧：%x", last)
	}
}
