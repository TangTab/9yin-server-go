package fssoloworld

// qinggongdeliver_test.go 大轻功数据下发回归（2026-12-04 真机「大轻功的数据没有下发」）：
// 官服抓包（资料\大号登陆.pcapng、战斗\l.pcapng）定版的三张表——View46 行形、
// ActiveQGSkillRec 压实行集、QingGongRec 只有类别行——与学会当刻的推帧、登录自愈。
// 夹具与小工具沿用 qinggong_test.go（同包）。

import (
	"bytes"
	"encoding/binary"
	"encoding/hex"
	"os"
	"strings"
	"testing"

	"github.com/lizhanyin/9yin-server-go/internal/clientdata"
	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/qinggong"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

// 官服样本（hex；与 entergen/qinggongframes_test.go 同一份）。大号登陆.pcapng
// #2066..#2071（View46 建视图 + 五行）、#428（QingGongRec 十八行，补回 0x11）、
// #430（ActiveQGSkillRec 五行）；战斗\l.pcapng #283 / #285（只学被动的号）。
const (
	qgDevViewCreate = "152e0000020000"
	qgDevView1      = "182e0001000900a7050d00000051475f4a485f30365f303031006807ed030000c60829280900c40871170000c00505fb08050000002a08050000004e0802ca0805000000"
	qgDevView2      = "182e0002000900a7050d00000051475f4a485f30355f303031006807ed030000c60889a10700c40889130000c00505fb08090000002a08050000004e0802ca0805000000"
	qgDevView3      = "182e0003000900a7050d00000051475f4a485f30335f303031006807ed030000c60849940400c408b90b0000c00505fb08020000002a08050000004e0802ca0805000000"
	qgDevView4      = "182e0004000900a7050d00000051475f4a485f30345f303031006807ed030000c608e91a0600c408a10f0000c00505fb08070000002a08050000004e0802ca0805000000"
	qgDevView5      = "182e0005000600a7050d00000051475f4a485f676a5f303032006807ed030000c60889a30100c40832040000c005012a0801000000"
	qgDevRec18      = "1100bc5c090ea04c96087400000012000b00000071696e67676f6e675f31000b00000071696e67676f6e675f34000b00000071696e67676f6e675f36000b00000071696e67676f6e675f35000c00000071696e67676f6e675f3131000b00000071696e67676f6e675f37000b00000071696e67676f6e675f32000b00000071696e67676f6e675f33000c00000071696e67676f6e675f3130000c00000071696e67676f6e675f3132000b00000071696e67676f6e675f39000b00000071696e67676f6e675f38000c00000071696e67676f6e675f3230000c00000071696e67676f6e675f3231000c00000071696e67676f6e675f3232000c00000071696e67676f6e675f3233000c00000071696e67676f6e675f3234000c00000071696e67676f6e675f323500"
	qgDevActive5    = "1100bc5c090ea04c96087500000005000d00000051475f4a485f30365f30303100060d00000051475f4a485f30355f30303100050d00000051475f4a485f30335f30303100030d00000051475f4a485f30345f30303100040d00000051475f4a485f676a5f3030320015"
	qgDevRec12      = "1100032c0f0e6f0c5c09740000000c000b00000071696e67676f6e675f31000b00000071696e67676f6e675f34000b00000071696e67676f6e675f36000b00000071696e67676f6e675f35000c00000071696e67676f6e675f3131000b00000071696e67676f6e675f37000b00000071696e67676f6e675f32000b00000071696e67676f6e675f33000c00000071696e67676f6e675f3130000c00000071696e67676f6e675f3132000b00000071696e67676f6e675f39000b00000071696e67676f6e675f3800"
	qgDevActive4    = "1100032c0f0e6f0c5c097500000004000d00000051475f4a485f30365f30303100060d00000051475f4a485f30355f30303100050d00000051475f4a485f30335f30303100030d00000051475f4a485f30345f3030310004"
)

var (
	qgDevCategories = []string{"qinggong_1", "qinggong_4", "qinggong_6", "qinggong_5", "qinggong_11",
		"qinggong_7", "qinggong_2", "qinggong_3", "qinggong_10", "qinggong_12", "qinggong_9", "qinggong_8"}
	qgDevPassives = []string{"QG_JH_06_001", "QG_JH_05_001", "QG_JH_03_001", "QG_JH_04_001"}
)

// qgDevHex 官服样本字节。
func qgDevHex(t *testing.T, text string) []byte {
	t.Helper()
	raw, err := hex.DecodeString(text)
	if err != nil {
		t.Fatalf("官服样本 hex: %v", err)
	}
	return raw
}

// qgDevAssert 逐字节对官服样本。
func qgDevAssert(t *testing.T, name string, got []byte, want string) {
	t.Helper()
	wantBytes := qgDevHex(t, want)
	if !bytes.Equal(got, wantBytes) {
		at := 0
		for at < len(got) && at < len(wantBytes) && got[at] == wantBytes[at] {
			at++
		}
		t.Fatalf("%s 与官服字节不符（首差 @%d，长度 %d / %d）\n got  %x\n want %x",
			name, at, len(got), len(wantBytes), got, wantBytes)
	}
}

// qgRealRoot 用真数据根装目录（NINEYIN_QINGGONG_ROOT 指部署根 Res；未设 skip），并按
// qingGongCatalogOf 的同一套登记面接入 entergen。
func qgRealRoot(t *testing.T) {
	t.Helper()
	root := os.Getenv("NINEYIN_QINGGONG_ROOT")
	if root == "" {
		t.Skip("NINEYIN_QINGGONG_ROOT 未设置（指部署根 Res 跑真数据根对拍）")
	}
	set, err := qinggong.LoadAll(root)
	if err != nil {
		t.Fatalf("装载 %s: %v", root, err)
	}
	prevSet := qingGongCatalogSet
	qingGongCatalogSet = set
	entergen.SetQingGongRowSource(qingGongRowInfoOf)
	entergen.SetQingGongHighLearned(qingGongHighLearned)
	entergen.SetQingGongActiveSource(qingGongActiveRowsOf)
	t.Cleanup(func() {
		qingGongCatalogSet = prevSet
		entergen.SetQingGongRowSource(nil)
		entergen.SetQingGongHighLearned(nil)
		entergen.SetQingGongActiveSource(nil)
		entergen.SetQingGongPacks(nil)
	})
}

// qgDevFindRec 帧序里某张记录表的 0x11 帧。
func qgDevFindRec(t *testing.T, frames [][]byte, name string) []byte {
	t.Helper()
	record := clientdata.MustRecordIndexByName(name)
	for _, frame := range frames {
		if len(frame) >= 16 && frame[0] == 0x11 && binary.LittleEndian.Uint16(frame[10:12]) == record {
			return frame
		}
	}
	t.Fatalf("帧序里没有 %s 的 0x11: %x", name, frames)
	return nil
}

// TestQingGongLoginOfficialBytesBigAccount 真数据根：按官服大号的档建登录帧，View46 簇 /
// ActiveQGSkillRec / QingGongRec 逐字节对 大号登陆.pcapng——行上的 Consumedec / Quality /
// WuXing / VarPropNo / Level 都由目录联查得到，不是写死的样本值。
func TestQingGongLoginOfficialBytesBigAccount(t *testing.T) {
	qgRealRoot(t)
	const objectID, ownerID = uint32(0x0e095cbc), uint32(0x08964ca0)
	state := rolestate.RoleState{
		QingGongCategories: append([]string{}, qgDevCategories...),
		QingGongSkills:     append(append([]string{}, qgDevPassives...), "QG_JH_gj_002"),
		QingGongLevel: map[string]int32{"QG_JH_06_001": 5, "QG_JH_05_001": 5,
			"QG_JH_03_001": 5, "QG_JH_04_001": 5, "QG_JH_gj_002": 1},
		QingGongActive: "QG_JH_gj_002",
	}
	frames, err := entergen.QingGongViewFrames(state)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{qgDevViewCreate, qgDevView1, qgDevView2, qgDevView3, qgDevView4, qgDevView5}
	if len(frames) != len(want) {
		t.Fatalf("View46 簇帧数 = %d, want %d", len(frames), len(want))
	}
	for i, text := range want {
		qgDevAssert(t, "View46 簇帧 "+string(rune('0'+i)), frames[i], text)
	}
	frames, err = entergen.QingGongActiveRecFrames(objectID, ownerID, state)
	if err != nil || len(frames) != 1 {
		t.Fatalf("ActiveQGSkillRec 整块 = %d 帧 err=%v, want 1", len(frames), err)
	}
	qgDevAssert(t, "ActiveQGSkillRec 五行", frames[0], qgDevActive5)
	frames, err = entergen.MountSequenceFrames(entergen.Context{
		State: state, Identity: entergen.Identity{ObjectID: objectID, OwnerID: ownerID}})
	if err != nil {
		t.Fatal(err)
	}
	qgDevAssert(t, "QingGongRec 十八行", qgDevFindRec(t, frames, "QingGongRec"), qgDevRec18)
}

// TestQingGongLoginOfficialBytesPassiveOnly 真数据根：只学四个被动、没学大轻功的号
// （战斗\l.pcapng）——ActiveQGSkillRec 四行、QingGongRec 只有十二个类别行。
func TestQingGongLoginOfficialBytesPassiveOnly(t *testing.T) {
	qgRealRoot(t)
	const objectID, ownerID = uint32(0x0e0f2c03), uint32(0x095c0c6f)
	state := rolestate.RoleState{
		QingGongCategories: append([]string{}, qgDevCategories...),
		QingGongSkills:     append([]string{}, qgDevPassives...),
		QingGongLevel:      map[string]int32{"QG_JH_06_001": 5, "QG_JH_05_001": 5, "QG_JH_03_001": 5, "QG_JH_04_001": 5},
	}
	frames, err := entergen.QingGongActiveRecFrames(objectID, ownerID, state)
	if err != nil || len(frames) != 1 {
		t.Fatalf("ActiveQGSkillRec 整块 = %d 帧 err=%v, want 1", len(frames), err)
	}
	qgDevAssert(t, "ActiveQGSkillRec 四行", frames[0], qgDevActive4)
	frames, err = entergen.MountSequenceFrames(entergen.Context{
		State: state, Identity: entergen.Identity{ObjectID: objectID, OwnerID: ownerID}})
	if err != nil {
		t.Fatal(err)
	}
	qgDevAssert(t, "QingGongRec 十二行", qgDevFindRec(t, frames, "QingGongRec"), qgDevRec12)
	// View46：建视图 + 四行被动。
	frames, err = entergen.QingGongViewFrames(state)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{qgDevViewCreate, qgDevView1, qgDevView2, qgDevView3, qgDevView4}
	if len(frames) != len(want) {
		t.Fatalf("View46 簇帧数 = %d, want %d", len(frames), len(want))
	}
	for i, text := range want {
		qgDevAssert(t, "View46 簇帧 "+string(rune('0'+i)), frames[i], text)
	}
}

// ---- 学会当刻的推帧 ----

// qgDevViewIndexOf 0x18 视图行帧的视图号与行号。
func qgDevViewIndexOf(frame []byte) (view, index int) {
	return int(binary.LittleEndian.Uint16(frame[1:3])), int(binary.LittleEndian.Uint16(frame[3:5]))
}

// TestQingGongLearnSkillFrames 学会当刻把登录态补齐到客户端：
//
//	第一个大轻功本体 → QingGongRec 六行（行 1..6 依次追加）＋ View46 行 1；不进 ActiveQGSkillRec
//	被动           → View46 行 2 ＋ ActiveQGSkillRec 行 0
//	第二个本体      → 只 View46 行 3（六行补过了）
func TestQingGongLearnSkillFrames(t *testing.T) {
	s, pl := qgFixture(t)
	st := &pl.roleState
	st.QingGongSkills, st.QingGongLevel, st.QingGongActive = nil, nil, ""
	st.QingGongCategories = []string{"qinggong_9"}
	learn := func(id string) [][]byte {
		skill, ok := qingGongCatalogSet.Skill(id)
		if !ok {
			t.Fatalf("%s 不在夹具目录", id)
		}
		return qgCapture(t, pl, func() { s.sendFrames(pl, s.qgLearnSkill(pl, id, skill, true)) })
	}
	recQingGong := clientdata.MustRecordIndexByName("QingGongRec")
	recActive := clientdata.MustRecordIndexByName("ActiveQGSkillRec")

	frames := learn("QG_JH_gj_001")
	if len(frames) != 7 {
		t.Fatalf("学第一个本体应 6 张 QingGongRec 补行 + 1 张 View46 行: %s", qgFrameOps(frames))
	}
	for i := 0; i < 6; i++ {
		frame := frames[i]
		if frame[0] != 0x11 || binary.LittleEndian.Uint16(frame[10:12]) != recQingGong || qgRecordRowOf(frame) != 1+i {
			t.Fatalf("QingGongRec 补行 %d 应 0x11 行 %d（类别行之后依次追加）: %x", i, 1+i, frame[:16])
		}
		if !bytes.Contains(frame, []byte(qinggong.HighRecordIDs[i]+"\x00")) {
			t.Fatalf("补行 %d 应是 %s: %x", i, qinggong.HighRecordIDs[i], frame)
		}
	}
	if view, index := qgDevViewIndexOf(frames[6]); frames[6][0] != 0x18 || view != entergen.ViewportQingGong || index != 1 {
		t.Fatalf("本体应追加 View46 行 1: %x", frames[6][:7])
	}
	if rows := qgActiveRows(st); len(rows) != 0 {
		t.Fatalf("本体学会不进 ActiveQGSkillRec: %+v", rows)
	}
	if st.QingGongLevel["QG_JH_gj_001"] != 1 {
		t.Fatalf("层应落目录初始层 1: %v", st.QingGongLevel)
	}

	frames = learn("QG_JH_04_001")
	if len(frames) != 2 {
		t.Fatalf("学被动应 View46 行 + ActiveQGSkillRec 行: %s", qgFrameOps(frames))
	}
	if view, index := qgDevViewIndexOf(frames[0]); frames[0][0] != 0x18 || view != entergen.ViewportQingGong || index != 2 {
		t.Fatalf("被动应追加 View46 行 2: %x", frames[0][:7])
	}
	if !bytes.Contains(frames[0], []byte("QG_JH_04_001\x00")) {
		t.Fatalf("View46 行应带 ConfigID: %x", frames[0])
	}
	if frames[1][0] != 0x11 || binary.LittleEndian.Uint16(frames[1][10:12]) != recActive || qgRecordRowOf(frames[1]) != 0 {
		t.Fatalf("被动应在 ActiveQGSkillRec 行 0 插记录行: %x", frames[1][:16])
	}
	if frames[1][len(frames[1])-1] != 4 {
		t.Fatalf("被动行 col1 应是 QingGongType 4: %x", frames[1][16:])
	}

	frames = learn("QG_JH_gj_002")
	if len(frames) != 1 {
		t.Fatalf("学第二个本体只应 View46 行（六行补过了）: %s", qgFrameOps(frames))
	}
	if view, index := qgDevViewIndexOf(frames[0]); frames[0][0] != 0x18 || view != entergen.ViewportQingGong || index != 3 {
		t.Fatalf("第二个本体应追加 View46 行 3: %x", frames[0][:7])
	}
	// 已学的再来一次：零帧。
	if again := learn("QG_JH_gj_002"); len(again) != 0 {
		t.Fatalf("已学实例应零帧: %s", qgFrameOps(again))
	}
	// 与登录整推同形：此刻重登的 View46 行序就是行 1..3。
	login, err := entergen.QingGongViewFrames(*st)
	if err != nil || len(login) != 4 {
		t.Fatalf("登录 View46 簇 = %d 帧 err=%v, want 4", len(login), err)
	}
	for i, id := range st.QingGongSkills {
		if !bytes.Contains(login[i+1], []byte(id+"\x00")) {
			t.Fatalf("登录行 %d 应是 %s: %x", i+1, id, login[i+1])
		}
	}
}

// TestApplyQingGongLearnFrameOrder 道具书路径的帧序：实例 → View46 行 → 九阴志笔记行 →
// m98 → m141 → m1，QingGongRec 不记实例；类别 → QingGongRec 行（插在类别行末尾）→ 九阴志
// 笔记行 → m98 → m141 → m1（官服 初始账号登陆-任务-入门3 #3013..#3019）。
func TestApplyQingGongLearnFrameOrder(t *testing.T) {
	s, pl := qgFixture(t)
	st := &pl.roleState
	st.QingGongSkills, st.QingGongLevel, st.QingGongActive = nil, nil, ""
	st.QingGongCategories = []string{"qinggong_9", "qinggong_4"}

	b := newFrameBuilder(pl)
	s.applyQingGongLearn(pl, "QG_JH_gj_001", b)
	if b.err != nil {
		t.Fatal(b.err)
	}
	// 六行补推 + View46 行 + 九阴志笔记行 + m98 + m141 + m1。
	if len(b.frames) != 11 {
		t.Fatalf("实例书帧数 = %d, want 11（六行补推 + View46 行 + 笔记行 + m98/m141/m1）: %s", len(b.frames), qgFrameOps(b.frames))
	}
	if view, _ := qgDevViewIndexOf(b.frames[6]); b.frames[6][0] != 0x18 || view != entergen.ViewportQingGong {
		t.Fatalf("第 7 帧应是 View46 行: %x", b.frames[6][:7])
	}
	if note := b.frames[7]; note[0] != 0x11 || !bytes.Contains(note, []byte("QG_JH_gj_001")) ||
		qgRecordRowOf(note) != len(st.WuxueNotes)-1 {
		t.Fatalf("第 8 帧应是九阴志笔记行: %x", note)
	}
	for i, id := range []int32{98, 141, 1} {
		if qgCustomID(b.frames[8+i]) != id {
			t.Fatalf("第 %d 帧应是 m%d: %s", 9+i, id, qgFrameOps(b.frames))
		}
	}
	if len(st.QingGongCategories) != 2 || len(st.QingGongSkills) != 1 || st.QingGongSkills[0] != "QG_JH_gj_001" {
		t.Fatalf("实例只落已学实例集: cats=%v skills=%v", st.QingGongCategories, st.QingGongSkills)
	}
	if !bytes.Contains(b.frames[9], []byte("QG_JH_gj_001")) {
		t.Fatalf("m141 应带实例名: %x", b.frames[9])
	}

	// 类别书：行号＝已有类别数（插在类别行末尾、高阶六行之前）。
	b = newFrameBuilder(pl)
	s.applyQingGongLearn(pl, "qinggong_5", b)
	if b.err != nil {
		t.Fatal(b.err)
	}
	recQingGong := clientdata.MustRecordIndexByName("QingGongRec")
	if len(b.frames) != 5 || b.frames[0][0] != 0x11 ||
		binary.LittleEndian.Uint16(b.frames[0][10:12]) != recQingGong || qgRecordRowOf(b.frames[0]) != 2 {
		t.Fatalf("类别书应为 QingGongRec 行 2 + 笔记行 + m98/m141/m1: %s", qgFrameOps(b.frames))
	}
	if len(st.QingGongCategories) != 3 || st.QingGongCategories[2] != "qinggong_5" || len(st.QingGongSkills) != 1 {
		t.Fatalf("类别书只落类别集: cats=%v skills=%v", st.QingGongCategories, st.QingGongSkills)
	}
}

// TestQingGongHighRecordFramesDedupe 六行补推只补客户端没有的：同一批书先学了类别
// （qinggong_20..25 已是类别行）再学本体 → 零帧；只学了一部分 → 缺的接在表尾。
func TestQingGongHighRecordFramesDedupe(t *testing.T) {
	s, pl := qgFixture(t)
	st := &pl.roleState
	st.QingGongSkills, st.QingGongLevel, st.QingGongActive = nil, nil, ""
	st.QingGongCategories = []string{"qinggong_9", "qinggong_20", "qinggong_21"}
	frames := s.qgHighRecordFrames(pl)
	if len(frames) != 4 {
		t.Fatalf("应补缺的四行, got %d", len(frames))
	}
	for i, frame := range frames {
		if qgRecordRowOf(frame) != 3+i || !bytes.Contains(frame, []byte(qinggong.HighRecordIDs[2+i]+"\x00")) {
			t.Fatalf("补行 %d 应是 %s 行 %d: %x", i, qinggong.HighRecordIDs[2+i], 3+i, frame)
		}
	}
	// 整套六行都已在类别里 → 零帧。
	st.QingGongCategories = append(st.QingGongCategories, qinggong.HighRecordIDs[2:]...)
	if frames := s.qgHighRecordFrames(pl); len(frames) != 0 {
		t.Fatalf("六行齐了不应再补: %x", frames)
	}
	// 学会本体走同一条：类别里六行已齐 → 本体只带 View46 行。
	b := newFrameBuilder(pl)
	s.applyQingGongLearn(pl, "QG_JH_gj_001", b)
	if len(b.frames) != 5 || b.frames[0][0] != 0x18 || b.frames[1][0] != 0x11 {
		t.Fatalf("六行已齐时学本体应只有 View46 行 + 笔记行 + m98/m141/m1: %s", qgFrameOps(b.frames))
	}
}

// TestApplyQingGongPageBookAfterInstance 反过来的顺序：先学本体（六行已作为记录行追加到
// 客户端表尾）再学「高阶」页书 → 六行只落状态、不再插帧；重登整块的行序与会话里的
// 客户端记录一致。
func TestApplyQingGongPageBookAfterInstance(t *testing.T) {
	s, pl := qgFixture(t)
	st := &pl.roleState
	st.QingGongSkills, st.QingGongLevel, st.QingGongActive = nil, nil, ""
	st.QingGongCategories = []string{"qinggong_9"}
	b := newFrameBuilder(pl)
	s.applyQingGongLearn(pl, "QG_JH_gj_001", b)
	if b.err != nil || len(b.frames) != 11 {
		t.Fatalf("学本体应 六行补推 + View46 行 + 笔记行 + m98/m141/m1: %d err=%v %s", len(b.frames), b.err, qgFrameOps(b.frames))
	}
	// 此刻客户端 QingGongRec 的行序：类别行 + 追加到表尾的六行。
	client := append([]string{"qinggong_9"}, qinggong.HighRecordIDs...)

	b = newFrameBuilder(pl)
	s.applyQingGongLearn(pl, qinggong.HighCategoryID, b)
	if b.err != nil {
		t.Fatal(b.err)
	}
	if len(b.frames) != 4 || b.frames[0][0] != 0x11 || !bytes.Contains(b.frames[0], []byte("qinggong_gaojie")) {
		t.Fatalf("页书只剩 笔记行 + m98/m141/m1，六行不应再插: %s", qgFrameOps(b.frames))
	}
	for i, id := range []int32{98, 141, 1} {
		if qgCustomID(b.frames[1+i]) != id {
			t.Fatalf("第 %d 帧应是 m%d: %s", i+2, id, qgFrameOps(b.frames))
		}
	}
	if got := entergen.QingGongCategoryIDs(*st); strings.Join(got, ",") != strings.Join(client, ",") {
		t.Fatalf("重登整块行序应与客户端记录一致:\n got  %v\n want %v", got, client)
	}
	// 再学一个普通类别：行号＝已有类别数（7），接在表尾——仍与登录整块同序。
	b = newFrameBuilder(pl)
	s.applyQingGongLearn(pl, "qinggong_5", b)
	if len(b.frames) != 5 || b.frames[0][0] != 0x11 || qgRecordRowOf(b.frames[0]) != 7 {
		t.Fatalf("普通类别书应 QingGongRec 行 7 + 笔记行 + m98/m141/m1: %s", qgFrameOps(b.frames))
	}
	client = append(client, "qinggong_5")
	if got := entergen.QingGongCategoryIDs(*st); strings.Join(got, ",") != strings.Join(client, ",") {
		t.Fatalf("重登整块行序应与客户端记录一致:\n got  %v\n want %v", got, client)
	}
}

// TestQingGongLoginPrepareHeals 登录自愈：旧口径记进类别表的实例挪回已学实例、去重、
// 清非法激活态——进场帧（QingGongRec / ActiveQGSkillRec / View46）都按 healed 后的档建。
func TestQingGongLoginPrepareHeals(t *testing.T) {
	s, pl := qgFixture(t)
	st := &pl.roleState
	// 12-01「照 qinggong 接入」留下的档：实例 QG_JH_04_001 被当成类别、类别有重复、
	// 激活态指着被动（旧口径允许把秘策切进激活位）。
	st.QingGongCategories = []string{"qinggong_9", "QG_JH_04_001", "qinggong_9", "qinggong_4", "QG_JH_gj_002"}
	st.QingGongSkills = []string{"QG_JH_gjskill_001", "QG_JH_gjskill_001", "QG_JH_gj_001"}
	st.QingGongActive = "QG_JH_gjskill_001"
	s.qingGongLoginPrepare(pl)
	if got := st.QingGongCategories; len(got) != 2 || got[0] != "qinggong_9" || got[1] != "qinggong_4" {
		t.Fatalf("类别表 = %v, want [qinggong_9 qinggong_4]", got)
	}
	if got := st.QingGongSkills; len(got) != 4 || got[0] != "QG_JH_gjskill_001" || got[1] != "QG_JH_gj_001" ||
		got[2] != "QG_JH_04_001" || got[3] != "QG_JH_gj_002" {
		t.Fatalf("已学实例 = %v, want [gjskill_001 gj_001 04_001 gj_002]（去重、实例挪回）", got)
	}
	if st.QingGongActive != "" {
		t.Fatalf("被动不能占激活位, active=%q", st.QingGongActive)
	}
	if st.QingGongLevel["QG_JH_04_001"] != 1 {
		t.Fatalf("挪回的实例层应取目录初始层 1: %v", st.QingGongLevel)
	}
	// 大轻功本体的激活态保留。
	st.QingGongActive = "QG_JH_gj_002"
	s.qingGongLoginPrepare(pl)
	if st.QingGongActive != "QG_JH_gj_002" {
		t.Fatalf("本体的激活态应保留, active=%q", st.QingGongActive)
	}
	// healed 后的 ActiveQGSkillRec：秘策、挪回来的 04_001 两行被动 + 蝶恋花激活行。
	rows := qgActiveRows(st)
	if len(rows) != 3 || rows[0].ConfigID != "QG_JH_gjskill_001" || rows[0].Type != 20 ||
		rows[1].ConfigID != "QG_JH_04_001" || rows[1].Type != 4 ||
		rows[2].ConfigID != "QG_JH_gj_002" || rows[2].Type != 21 {
		t.Fatalf("行集 = %+v", rows)
	}
}
