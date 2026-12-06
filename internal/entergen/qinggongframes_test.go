package entergen

// qinggongframes_test.go View46 官服行形、QingGongRec 整块、ActiveQGSkillRec 压实
// 行集 / 行操作的用例——基准是官服抓包的原始字节（2026-12-01 大号登陆.pcapng、
// 战斗\l.pcapng；真 LZ 解码器解出压缩批内层后逐字节抄进下面的官服样本）。

import (
	"bytes"
	"encoding/binary"
	"encoding/hex"
	"testing"

	"github.com/lizhanyin/9yin-server-go/internal/clientdata"
	"github.com/lizhanyin/9yin-server-go/internal/qinggong"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

// 官服样本（hex）。
//
// 大号登陆.pcapng（obj 0e095cbc / own 08964ca0）：
//
//	#2066  建视图 vid=46 cap=512
//	#2067  View46 行 1  QG_JH_06_001 五层   （九列）
//	#2068  View46 行 2  QG_JH_05_001 五层
//	#2069  View46 行 3  QG_JH_03_001 五层
//	#2070  View46 行 4  QG_JH_04_001 五层
//	#2071  View46 行 5  QG_JH_gj_002 一层   （六列）
//	#428   QingGongRec 十八行（线上是 0x29 压缩批，内层＝去 op 的 0x11 体；这里补回 0x11）
//	#430   ActiveQGSkillRec 五行（四被动 + 激活的蝶恋花 col1=21）
//
// 战斗\l.pcapng（obj 0e0f2c03 / own 095c0c6f）——只学四个被动的号：
//
//	#283   QingGongRec 十二行   #285  ActiveQGSkillRec 四行
const (
	qgWireObjBig    = uint32(0x0e095cbc)
	qgWireOwnBig    = uint32(0x08964ca0)
	qgWireObjSmall  = uint32(0x0e0f2c03)
	qgWireOwnSmall  = uint32(0x095c0c6f)
	qgWireViewCrate = "152e0000020000"
	qgWireView1     = "182e0001000900a7050d00000051475f4a485f30365f303031006807ed030000c60829280900c40871170000c00505fb08050000002a08050000004e0802ca0805000000"
	qgWireView2     = "182e0002000900a7050d00000051475f4a485f30355f303031006807ed030000c60889a10700c40889130000c00505fb08090000002a08050000004e0802ca0805000000"
	qgWireView3     = "182e0003000900a7050d00000051475f4a485f30335f303031006807ed030000c60849940400c408b90b0000c00505fb08020000002a08050000004e0802ca0805000000"
	qgWireView4     = "182e0004000900a7050d00000051475f4a485f30345f303031006807ed030000c608e91a0600c408a10f0000c00505fb08070000002a08050000004e0802ca0805000000"
	qgWireView5     = "182e0005000600a7050d00000051475f4a485f676a5f303032006807ed030000c60889a30100c40832040000c005012a0801000000"
	qgWireRec18     = "1100bc5c090ea04c96087400000012000b00000071696e67676f6e675f31000b00000071696e67676f6e675f34000b00000071696e67676f6e675f36000b00000071696e67676f6e675f35000c00000071696e67676f6e675f3131000b00000071696e67676f6e675f37000b00000071696e67676f6e675f32000b00000071696e67676f6e675f33000c00000071696e67676f6e675f3130000c00000071696e67676f6e675f3132000b00000071696e67676f6e675f39000b00000071696e67676f6e675f38000c00000071696e67676f6e675f3230000c00000071696e67676f6e675f3231000c00000071696e67676f6e675f3232000c00000071696e67676f6e675f3233000c00000071696e67676f6e675f3234000c00000071696e67676f6e675f323500"
	qgWireActive5   = "1100bc5c090ea04c96087500000005000d00000051475f4a485f30365f30303100060d00000051475f4a485f30355f30303100050d00000051475f4a485f30335f30303100030d00000051475f4a485f30345f30303100040d00000051475f4a485f676a5f3030320015"
	qgWireRec12     = "1100032c0f0e6f0c5c09740000000c000b00000071696e67676f6e675f31000b00000071696e67676f6e675f34000b00000071696e67676f6e675f36000b00000071696e67676f6e675f35000c00000071696e67676f6e675f3131000b00000071696e67676f6e675f37000b00000071696e67676f6e675f32000b00000071696e67676f6e675f33000c00000071696e67676f6e675f3130000c00000071696e67676f6e675f3132000b00000071696e67676f6e675f39000b00000071696e67676f6e675f3800"
	qgWireActive4   = "1100032c0f0e6f0c5c097500000004000d00000051475f4a485f30365f30303100060d00000051475f4a485f30355f30303100050d00000051475f4a485f30335f30303100030d00000051475f4a485f30345f3030310004"
)

// 官服大号的轻功档（两张抓包反推）。
var (
	qgBigAccountCategories = []string{"qinggong_1", "qinggong_4", "qinggong_6", "qinggong_5", "qinggong_11",
		"qinggong_7", "qinggong_2", "qinggong_3", "qinggong_10", "qinggong_12", "qinggong_9", "qinggong_8"}
	qgBigAccountPassives = []string{"QG_JH_06_001", "QG_JH_05_001", "QG_JH_03_001", "QG_JH_04_001"}
)

// qgWireRow 官服行上的 View46 数据面（目录联查的结果值；fssoloworld 的真数据根
// 用例另证这些值确实由 qgskillprop / wuxuebaseinfo 联查得到）。
func qgWireRow(id string, _ int32) (QingGongSkillRowInfo, bool) {
	switch id {
	case "QG_JH_06_001":
		return QingGongSkillRowInfo{Level: 5, MaxLevel: 5, VarPropNo: 600105, StaticData: 6001, ItemType: 1005, ConsumeDec: 5, Quality: 2, WuXing: 5}, true
	case "QG_JH_05_001":
		return QingGongSkillRowInfo{Level: 5, MaxLevel: 5, VarPropNo: 500105, StaticData: 5001, ItemType: 1005, ConsumeDec: 9, Quality: 2, WuXing: 5}, true
	case "QG_JH_03_001":
		return QingGongSkillRowInfo{Level: 5, MaxLevel: 5, VarPropNo: 300105, StaticData: 3001, ItemType: 1005, ConsumeDec: 2, Quality: 2, WuXing: 5}, true
	case "QG_JH_04_001":
		return QingGongSkillRowInfo{Level: 5, MaxLevel: 5, VarPropNo: 400105, StaticData: 4001, ItemType: 1005, ConsumeDec: 7, Quality: 2, WuXing: 5}, true
	case "QG_JH_gj_002":
		return QingGongSkillRowInfo{Level: 1, MaxLevel: 1, VarPropNo: 107401, StaticData: 1074, ItemType: 1005}, true
	}
	return QingGongSkillRowInfo{}, false
}

func qingGongResetSources(t *testing.T) {
	t.Helper()
	t.Cleanup(func() {
		SetQingGongRowSource(nil)
		SetQingGongHighLearned(nil)
		SetQingGongActiveSource(nil)
		SetQingGongTotalSource(nil)
	})
}

func qgWireBytes(t *testing.T, text string) []byte {
	t.Helper()
	raw, err := hex.DecodeString(text)
	if err != nil {
		t.Fatalf("官服样本 hex: %v", err)
	}
	return raw
}

// qgAssertOfficial 逐字节对官服样本；不符时打出第一处差异的偏移。
func qgAssertOfficial(t *testing.T, name string, got []byte, want string) {
	t.Helper()
	wantBytes := qgWireBytes(t, want)
	if bytes.Equal(got, wantBytes) {
		return
	}
	at := 0
	for at < len(got) && at < len(wantBytes) && got[at] == wantBytes[at] {
		at++
	}
	t.Fatalf("%s 与官服字节不符（首差 @%d，长度 %d / %d）\n got  %x\n want %x",
		name, at, len(got), len(wantBytes), got, wantBytes)
}

func playerIdxBytes(name string) []byte {
	var buf [2]byte
	binary.LittleEndian.PutUint16(buf[:], clientdata.MustPlayerProperty(name).Index)
	return buf[:]
}

func equalStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// TestQingGongViewFramesOfficialBytes 大号登录的 View46 簇（建视图 + 五行）逐字节
// 对官服 #2066..#2071：列序、零值省列、Level / Quality 的 byte 线型、行号 1 起。
func TestQingGongViewFramesOfficialBytes(t *testing.T) {
	qingGongResetSources(t)
	var gotLevel int32
	SetQingGongRowSource(func(id string, savedLevel int32) (QingGongSkillRowInfo, bool) {
		gotLevel = savedLevel
		return qgWireRow(id, savedLevel)
	})
	state := rolestate.RoleState{QingGongSkills: append(append([]string{}, qgBigAccountPassives...), "QG_JH_gj_002")}
	state.QingGongLevel = map[string]int32{"QG_JH_06_001": 5}
	frames, err := QingGongViewFrames(state)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{qgWireViewCrate, qgWireView1, qgWireView2, qgWireView3, qgWireView4, qgWireView5}
	if len(frames) != len(want) {
		t.Fatalf("帧数 = %d, want %d", len(frames), len(want))
	}
	for i, text := range want {
		qgAssertOfficial(t, "View46 簇帧 "+string(rune('0'+i)), frames[i], text)
	}
	// 行数据面收到的是存档层（最后一次调用是蝶恋花，没记层 → 0）。
	if gotLevel != 0 {
		t.Fatalf("没记层的实例应收 0, got %d", gotLevel)
	}
}

// TestQingGongRowFrameZeroOmission 官服行里没有的列不发；有值才发且顺序固定。
func TestQingGongRowFrameZeroOmission(t *testing.T) {
	qingGongResetSources(t)
	names := func(props []ViewProperty) []string {
		out := make([]string, 0, len(props))
		for _, prop := range props {
			entry, ok := clientdata.PropertyByIndex(int(prop.Index))
			if !ok {
				t.Fatalf("属性下标 %d 不在官方表", prop.Index)
			}
			out = append(out, entry.Name)
		}
		return out
	}
	SetQingGongRowSource(func(string, int32) (QingGongSkillRowInfo, bool) {
		// 被动九列全有。
		return QingGongSkillRowInfo{Level: 5, MaxLevel: 5, VarPropNo: 600105, StaticData: 6001,
			ItemType: 1005, ConsumeDec: 5, Quality: 2, WuXing: 5}, true
	})
	full := []string{"ConfigID", "ItemType", "VarPropNo", "StaticData", "Level", "Consumedec", "MaxLevel", "Quality", "WuXing"}
	if got := names(qingGongViewProps("QG_JH_06_001", 0)); !equalStrings(got, full) {
		t.Fatalf("九列序 = %v", got)
	}
	// Level / Quality 官方表型 byte，其余整列 int32——线型变了这里要跟着改
	//（行线型不带类型标签，写错整行错位）。
	for _, name := range []string{"Level", "Quality"} {
		if entry := clientdata.MustPlayerProperty(name); entry.TypeCode != 1 {
			t.Fatalf("官方表 %s 线型 = %d, want 1（byte）", name, entry.TypeCode)
		}
	}
	for _, name := range []string{"ItemType", "VarPropNo", "StaticData", "Consumedec", "MaxLevel", "WuXing"} {
		if entry := clientdata.MustPlayerProperty(name); entry.TypeCode != 3 {
			t.Fatalf("官方表 %s 线型 = %d, want 3（int32）", name, entry.TypeCode)
		}
	}
	// 大轻功本体：六列（Consumedec / Quality / WuXing 零省）。
	SetQingGongRowSource(func(string, int32) (QingGongSkillRowInfo, bool) {
		return QingGongSkillRowInfo{Level: 1, MaxLevel: 1, VarPropNo: 107401, StaticData: 1074, ItemType: 1005}, true
	})
	if got := names(qingGongViewProps("QG_JH_gj_002", 0)); !equalStrings(got, []string{"ConfigID", "ItemType", "VarPropNo", "StaticData", "Level", "MaxLevel"}) {
		t.Fatalf("大轻功六列序 = %v", got)
	}
	// VarPropNo 0 再省一列。
	SetQingGongRowSource(func(string, int32) (QingGongSkillRowInfo, bool) {
		return QingGongSkillRowInfo{Level: 1, MaxLevel: 1, StaticData: 1073, ItemType: 1005}, true
	})
	if got := names(qingGongViewProps("x", 0)); len(got) != 5 {
		t.Fatalf("无 VarPropNo 行属性数 = %d, want 5", len(got))
	}
}

// TestQingGongRowFrameLegacyShape 未登记数据面：旧行形（只 ConfigID，无 IsActive）。
func TestQingGongRowFrameLegacyShape(t *testing.T) {
	qingGongResetSources(t)
	// 0x18 视图行帧是 7B 短帧头（op + vid + slot + count）。
	frame, err := QingGongRowFrame(2, rolestate.RoleState{}, "qinggong_gaojie")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(frame[7:], playerIdxBytes("ConfigID")) {
		t.Fatal("旧行形应含 ConfigID 列")
	}
	if bytes.Contains(frame[7:], playerIdxBytes("IsActive")) {
		t.Fatal("IsActive 不在官服行里（激活态客户端读 ActiveQGSkillRec）")
	}
}

// qgRowNames 0x18 视图行帧的属性名字序（行线型不带类型标签，宽度按官方表 TypeCode：
// 1 字节 / 3 int32 / 7 窄串〔u32 长度含尾 NUL〕）。
func qgRowNames(t *testing.T, frame []byte) []string {
	t.Helper()
	var out []string
	for offset := 7; offset < len(frame); {
		entry, ok := clientdata.PropertyByIndex(int(binary.LittleEndian.Uint16(frame[offset:])))
		if !ok {
			t.Fatalf("属性下标不在官方表：%x", frame[offset:offset+2])
		}
		offset += 2
		out = append(out, entry.Name)
		switch entry.TypeCode {
		case 1:
			offset++
		case 3:
			offset += 4
		case 7:
			offset += 4 + int(binary.LittleEndian.Uint32(frame[offset:]))
		default:
			t.Fatalf("%s 线型 %d 没覆盖", entry.Name, entry.TypeCode)
		}
	}
	return out
}

// qgLevelRow 穿云纵按层取的行数据面（目录联查的等价物：层＝存档层权威化、没记过取
// 初始层 1；段号＝600101＋层−1；Consumedec 1..5；上限 5）。别的实例不认。
func qgLevelRow(id string, saved int32) (QingGongSkillRowInfo, bool) {
	if id != "QG_JH_06_001" {
		return QingGongSkillRowInfo{}, false
	}
	level := saved
	if level < 1 || level > 5 {
		level = 1
	}
	return QingGongSkillRowInfo{Level: level, MaxLevel: 5, VarPropNo: 600100 + level, StaticData: 6001,
		ItemType: 1005, ConsumeDec: level, Quality: 2, WuXing: 5}, true
}

// qgCurve 穿云纵的层需求曲线（wuxuelevelinfo.ini [QG_JH_06_001] r=层,79600×层）：只有
// 1..4 层的行，满层没有。
func qgCurve(id string, level int32) (int32, bool) {
	if id != "QG_JH_06_001" || level < 1 || level >= 5 {
		return 0, false
	}
	return 79600 * level, true
}

// TestQingGongRowProgress View46 行带本层进度：层需求取面登记且非零才多出 CurFillValue /
// TotalFillValue 两列（接在官服列之后——行是带属性号的列表，列序客户端不敏感）；满层 /
// 没登记时与官服样本同形（官服满层的行逐字节不变——qgWireView1 / qgWireView4，哪怕层
// 需求取面对满层也给值）。
func TestQingGongRowProgress(t *testing.T) {
	qingGongResetSources(t)
	SetQingGongRowSource(qgWireRow)
	SetQingGongTotalSource(func(id string, level int32) (int32, bool) {
		return 79600 * level, true
	})
	// 官服大号的四个被动（全在满层）。
	state := rolestate.RoleState{QingGongSkills: qgBigAccountPassives, QingGongLevel: map[string]int32{}}
	for _, id := range qgBigAccountPassives {
		state.QingGongLevel[id] = 5
	}
	frames, err := QingGongViewFrames(state)
	if err != nil || len(frames) != 5 {
		t.Fatalf("View46 行数 %d err=%v", len(frames), err)
	}
	qgAssertOfficial(t, "#2067", frames[1], qgWireView1)
	qgAssertOfficial(t, "#2070", frames[4], qgWireView4)

	// 穿云纵 2 层、本层积 30000：官服列之后接 CurFillValue / TotalFillValue。
	SetQingGongRowSource(qgLevelRow)
	state.QingGongLevel["QG_JH_06_001"] = 2
	state.QingGongFill = map[string]int32{"QG_JH_06_001": 30000}
	frame, err := QingGongRowFrame(1, state, "QG_JH_06_001")
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"ConfigID", "ItemType", "VarPropNo", "StaticData", "Level", "Consumedec", "MaxLevel",
		"Quality", "WuXing", "CurFillValue", "TotalFillValue"}
	if got := qgRowNames(t, frame); !equalStrings(got, want) {
		t.Fatalf("带进度的行 = %v", got)
	}
	if props := decodeViewRowProps(t, frame); props["CurFillValue"] != "30000" || props["TotalFillValue"] != "159200" {
		t.Fatalf("进度列值 = %v", props)
	}
	if p, ok := QingGongProgressOf(&state, "QG_JH_06_001"); !ok || p.Level != 2 || p.MaxLevel != 5 ||
		p.Fill != 30000 || p.Total != 159200 {
		t.Fatalf("QingGongProgressOf = %+v ok=%v", p, ok)
	}
	// 没登记层需求：修炼面里所需 0，行里不出 TotalFillValue。
	SetQingGongTotalSource(nil)
	frame, _ = QingGongRowFrame(1, state, "QG_JH_06_001")
	if got := qgRowNames(t, frame); !equalStrings(got, []string{"ConfigID", "ItemType", "VarPropNo", "StaticData",
		"Level", "Consumedec", "MaxLevel", "Quality", "WuXing", "CurFillValue"}) {
		t.Fatalf("没登记层需求的行 = %v", got)
	}
	// 目录里没有的实例：给不出修炼面。
	if _, ok := QingGongProgressOf(&state, "QG_x"); ok {
		t.Fatal("目录里没有的实例不应给出修炼面")
	}
}

// TestQingGongProgressFrames 轻功行的两个行级增量帧（0x10 isView=1 view=46，owner＝行号）：
// 进度帧带 CurFillValue（所需 >0 时带 TotalFillValue）；升层帧带变了的列——Level（byte）/
// VarPropNo / Consumedec / TotalFillValue，CurFillValue 归零显式推 0；满层时层需求曲线
// 没有那一行，TotalFillValue 也显式推 0。
func TestQingGongProgressFrames(t *testing.T) {
	qingGongResetSources(t)
	SetQingGongRowSource(qgLevelRow)
	SetQingGongTotalSource(qgCurve)
	decode := func(frame []byte, err error) (row uint32, props map[string]string) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		if frame[0] != 0x10 || frame[1] != 1 || binary.LittleEndian.Uint32(frame[2:]) != ViewportQingGong {
			t.Fatalf("不是 View46 视图行属性帧：%x", frame[:12])
		}
		return binary.LittleEndian.Uint32(frame[6:]), decodePlayerProps(t, frame)
	}

	row, got := decode(QingGongProgressUpdateFrame(3, 30000, 159200))
	if row != 3 || got["CurFillValue"] != "30000" || got["TotalFillValue"] != "159200" {
		t.Fatalf("进度帧 row=%d props=%v", row, got)
	}
	if _, err := QingGongProgressUpdateFrame(0, 1, 1); err == nil {
		t.Fatal("行号 0 应越界")
	}
	if _, err := QingGongRowLevelUpFrame(rolestate.RoleState{}, rolestate.RoleState{}, 0, "x"); err == nil {
		t.Fatal("升层帧行号 0 应越界")
	}

	// 穿云纵 2 层积满 → 3 层：层 / 段号 / Consumedec 跟新层走，进度归零，层需求换新层的。
	before := rolestate.RoleState{QingGongLevel: map[string]int32{"QG_JH_06_001": 2},
		QingGongFill: map[string]int32{"QG_JH_06_001": 159200}}
	after := rolestate.RoleState{QingGongLevel: map[string]int32{"QG_JH_06_001": 3},
		QingGongFill: map[string]int32{"QG_JH_06_001": 0}}
	row, got = decode(QingGongRowLevelUpFrame(before, after, 1, "QG_JH_06_001"))
	if row != 1 || len(got) != 5 || got["Level"] != "3" || got["VarPropNo"] != "600103" ||
		got["Consumedec"] != "3" || got["CurFillValue"] != "0" || got["TotalFillValue"] != "238800" {
		t.Fatalf("升层帧 row=%d props=%v", row, got)
	}
	// 4 层 → 5 层（满层）：曲线没有 5 层的行，TotalFillValue 显式推 0。
	before = rolestate.RoleState{QingGongLevel: map[string]int32{"QG_JH_06_001": 4},
		QingGongFill: map[string]int32{"QG_JH_06_001": 318400}}
	after = rolestate.RoleState{QingGongLevel: map[string]int32{"QG_JH_06_001": 5}}
	_, got = decode(QingGongRowLevelUpFrame(before, after, 1, "QG_JH_06_001"))
	if len(got) != 5 || got["Level"] != "5" || got["TotalFillValue"] != "0" || got["CurFillValue"] != "0" {
		t.Fatalf("满层升层帧 props=%v", got)
	}
	// 前后一样：零帧。
	if frame, err := QingGongRowLevelUpFrame(after, after, 1, "QG_JH_06_001"); err != nil || frame != nil {
		t.Fatalf("没变化应零帧：%x err=%v", frame, err)
	}
}

// TestQingGongRecBlockOfficialBytes QingGongRec 登录整块逐字节对官服：一张 0x11 多行帧
// （大号十八行＝十二类别 + 高阶六行；l 号十二行＝只有类别）。
func TestQingGongRecBlockOfficialBytes(t *testing.T) {
	qingGongResetSources(t)
	record := clientdata.MustRecordIndexByName("QingGongRec")
	ctx := func(state rolestate.RoleState, objectID, ownerID uint32) Context {
		return Context{State: state, Identity: Identity{ObjectID: objectID, OwnerID: ownerID}}
	}
	// 大号：类别 + 六行。
	SetQingGongHighLearned(func(rolestate.RoleState) bool { return true })
	state := rolestate.RoleState{QingGongCategories: append([]string{}, qgBigAccountCategories...)}
	frames, err := qingGongRows(ctx(state, qgWireObjBig, qgWireOwnBig), record)
	if err != nil || len(frames) != 1 {
		t.Fatalf("整块应一张 0x11, got %d (err=%v)", len(frames), err)
	}
	qgAssertOfficial(t, "QingGongRec 十八行", frames[0], qgWireRec18)
	// 六行已经在类别里（同一批书先学了类别再学实例）→ 不重复。
	withHigh := rolestate.RoleState{QingGongCategories: append(append([]string{}, qgBigAccountCategories...), qinggong.HighRecordIDs...)}
	frames, err = qingGongRows(ctx(withHigh, qgWireObjBig, qgWireOwnBig), record)
	if err != nil || len(frames) != 1 {
		t.Fatalf("整块应一张 0x11, got %d (err=%v)", len(frames), err)
	}
	qgAssertOfficial(t, "QingGongRec 十八行（六行已在类别里）", frames[0], qgWireRec18)
	// l 号：只学了被动，没学大轻功 → 只有类别行。
	SetQingGongHighLearned(nil)
	frames, err = qingGongRows(ctx(state, qgWireObjSmall, qgWireOwnSmall), record)
	if err != nil || len(frames) != 1 {
		t.Fatalf("整块应一张 0x11, got %d (err=%v)", len(frames), err)
	}
	qgAssertOfficial(t, "QingGongRec 十二行", frames[0], qgWireRec12)
	// 没有行零帧。
	frames, err = qingGongRows(ctx(rolestate.RoleState{}, 1, 1), record)
	if err != nil || len(frames) != 0 {
		t.Fatalf("空类别应零帧, got %d (err=%v)", len(frames), err)
	}
}

// TestQingGongActiveRecBlockOfficialBytes ActiveQGSkillRec 整块逐字节对官服：压实行集
// （已学被动 + 激活的大轻功末行），新号零帧。
func TestQingGongActiveRecBlockOfficialBytes(t *testing.T) {
	qingGongResetSources(t)
	state := rolestate.RoleState{}
	// 行源缺席 / 行集为空：零帧（官服新号没有这张表的帧）。
	frames, err := QingGongActiveRecFrames(1, 1, state)
	if err != nil || len(frames) != 0 {
		t.Fatalf("未登记行源应零帧, got %d (err=%v)", len(frames), err)
	}
	SetQingGongActiveSource(func(rolestate.RoleState) []QingGongActiveRow {
		return []QingGongActiveRow{
			{"QG_JH_06_001", 6}, {"QG_JH_05_001", 5}, {"QG_JH_03_001", 3}, {"QG_JH_04_001", 4}, {"QG_JH_gj_002", 21},
		}
	})
	frames, err = QingGongActiveRecFrames(qgWireObjBig, qgWireOwnBig, state)
	if err != nil || len(frames) != 1 {
		t.Fatalf("整块应一张 0x11 多行帧, got %d (err=%v)", len(frames), err)
	}
	qgAssertOfficial(t, "ActiveQGSkillRec 五行", frames[0], qgWireActive5)
	SetQingGongActiveSource(func(rolestate.RoleState) []QingGongActiveRow {
		return []QingGongActiveRow{{"QG_JH_06_001", 6}, {"QG_JH_05_001", 5}, {"QG_JH_03_001", 3}, {"QG_JH_04_001", 4}}
	})
	frames, err = QingGongActiveRecFrames(qgWireObjSmall, qgWireOwnSmall, state)
	if err != nil || len(frames) != 1 {
		t.Fatalf("整块应一张 0x11 多行帧, got %d (err=%v)", len(frames), err)
	}
	qgAssertOfficial(t, "ActiveQGSkillRec 四行", frames[0], qgWireActive4)
	// 行集为空：零帧。
	SetQingGongActiveSource(func(rolestate.RoleState) []QingGongActiveRow { return nil })
	frames, err = QingGongActiveRecFrames(1, 1, state)
	if err != nil || len(frames) != 0 {
		t.Fatalf("空行集应零帧, got %d (err=%v)", len(frames), err)
	}
}

// TestMountSequenceActiveAfterRec ActiveQGSkillRec 整块由挂载计划发，位＝紧跟
// QingGongRec（官服大号 #427/#428 → #429/#430，兵录 178 在 #490）；行源缺席或
// 行集为空时这张表零帧。
func TestMountSequenceActiveAfterRec(t *testing.T) {
	qingGongResetSources(t)
	ctx := Context{
		State:    rolestate.RoleState{QingGongCategories: append([]string{}, qgBigAccountCategories...)},
		Identity: Identity{ObjectID: qgWireObjBig, OwnerID: qgWireOwnBig},
	}
	rec := clientdata.MustRecordIndexByName("QingGongRec")
	active := clientdata.MustRecordIndexByName("ActiveQGSkillRec")
	blockOf := func(frames [][]byte, record uint16) int {
		for i, frame := range frames {
			if frame[0] == 0x11 && frame[1] == 0 && binary.LittleEndian.Uint16(frame[10:12]) == record {
				return i
			}
		}
		return -1
	}
	SetQingGongHighLearned(func(rolestate.RoleState) bool { return true })
	// 行源缺席：只有 QingGongRec 块。
	frames, err := MountSequenceFrames(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if atRec, atActive := blockOf(frames, rec), blockOf(frames, active); atRec < 0 || atActive >= 0 {
		t.Fatalf("未登记行源：QingGongRec 块 %d / ActiveQGSkillRec 块 %d（want ≥0 / -1）", atRec, atActive)
	}
	SetQingGongActiveSource(func(rolestate.RoleState) []QingGongActiveRow {
		return []QingGongActiveRow{
			{"QG_JH_06_001", 6}, {"QG_JH_05_001", 5}, {"QG_JH_03_001", 3}, {"QG_JH_04_001", 4}, {"QG_JH_gj_002", 21},
		}
	})
	frames, err = MountSequenceFrames(ctx)
	if err != nil {
		t.Fatal(err)
	}
	atRec, atActive := blockOf(frames, rec), blockOf(frames, active)
	if atRec < 0 || atActive != atRec+1 {
		t.Fatalf("ActiveQGSkillRec 块应紧跟 QingGongRec 块：rec=%d active=%d", atRec, atActive)
	}
	qgAssertOfficial(t, "QingGongRec 十八行", frames[atRec], qgWireRec18)
	qgAssertOfficial(t, "ActiveQGSkillRec 五行", frames[atActive], qgWireActive5)
	// 行集为空：QingGongRec 块照发，这张表零帧。
	SetQingGongActiveSource(func(rolestate.RoleState) []QingGongActiveRow { return nil })
	frames, err = MountSequenceFrames(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if atRec, atActive := blockOf(frames, rec), blockOf(frames, active); atRec < 0 || atActive >= 0 {
		t.Fatalf("空行集：QingGongRec 块 %d / ActiveQGSkillRec 块 %d（want ≥0 / -1）", atRec, atActive)
	}
}

func TestQingGongActiveRowOps(t *testing.T) {
	// 追加行：0x11 头 [op][target][obj][own][rec u16][行号 u16][行数 u16]，行体两格 [串, byte]。
	add, err := QingGongActiveAddFrame(1, 1, 4, "QG_JH_gj_003", 21)
	if err != nil {
		t.Fatal(err)
	}
	if add[0] != 0x11 || binary.LittleEndian.Uint16(add[14:]) != 1 || binary.LittleEndian.Uint16(add[12:]) != 4 {
		t.Fatalf("追加帧头 = %x（行号 4、行数 1）", add[:16])
	}
	if !bytes.Contains(add, []byte("QG_JH_gj_003\x00")) || add[len(add)-1] != 21 {
		t.Fatalf("行体 = %x", add[16:])
	}
	// 覆写行：0x13 头 [op][target][obj][own][rec u16][格数 u16][行号 u16]，两格。
	grid, err := QingGongActiveGridFrame(1, 1, 4, "QG_JH_gj_003", 21)
	if err != nil {
		t.Fatal(err)
	}
	if grid[0] != 0x13 || binary.LittleEndian.Uint16(grid[12:]) != 2 || binary.LittleEndian.Uint16(grid[14:]) != 4 {
		t.Fatalf("覆写帧头 = %x（格数 2、行 4）", grid[:16])
	}
	if !bytes.Contains(grid, []byte("QG_JH_gj_003\x00")) {
		t.Fatal("col0 覆写值缺席")
	}
	// 删行：0x12、14B、行号在末 u16。
	del := QingGongActiveDelFrame(1, 1, 4)
	if del[0] != 0x12 || len(del) != 14 || binary.LittleEndian.Uint16(del[12:]) != 4 {
		t.Fatalf("删行帧 = %x", del)
	}
}
