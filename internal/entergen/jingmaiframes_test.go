package entergen

// jingmaiframes_test.go 经脉域帧面（jingmai.go）：穴位行、珍宝记录与已激活
// 经脉表、八件套属性、加成位单帧族、真气入账帧序。官服锚点＝「完整引导-女」
// 抓包的 plug_record 帧（`11 01 2d 00 00 00 01 00 00 00 a3 01 …`：视图对象
// 45 行 1、表 419）。
//
// 夹具经脉系统与 internal/jingmai 的夹具同形（jm_a：MaxHPAdd/StaAdd 随层倍增；
// jm_b：MaxHPAdd/MaxParryAdd）。

import (
	"encoding/binary"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/clientdata"
	"github.com/lizhanyin/9yin-server-go/internal/fivedim"
	"github.com/lizhanyin/9yin-server-go/internal/jingmai"
	"github.com/lizhanyin/9yin-server-go/internal/jingmaidata"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

func jingMaiFixtureFiles() map[string]string {
	varprop, packs := "", ""
	for lv := 1; lv <= 9; lv++ {
		varprop += "[" + strconv.Itoa(101000+lv) + "]\nLevel=" + strconv.Itoa(lv) + "\n@PropModifyPackRec=" + strconv.Itoa(99+lv) + "\n"
		packs += "[" + strconv.Itoa(99+lv) + "]\nr=,MaxHPAdd," + strconv.Itoa(10*lv) + ",0\nr=,StaAdd," + strconv.Itoa(2*lv) + ",0\n"
	}
	varprop += "[102001]\nLevel=1\n@PropModifyPackRec=201\n"
	packs += "[201]\nr=,MaxHPAdd,30,0\nr=,MaxParryAdd,5,0\n"
	return map[string]string{
		"share/skill/jingmai/jingmai.ini": "[jm_a]\nItemType=1003\nName=甲经\nStaticData=1\nscript=JingMai\n" +
			"[jm_b]\nItemType=1003\nName=乙经\nStaticData=2\nscript=JingMai\n",
		"share/skill/jingmai/jingmai_static.ini":  "[1]\nMinVarPropNo=101001\nMaxVarPropNo=101009\n[2]\nMinVarPropNo=102001\nMaxVarPropNo=102001\n",
		"share/skill/jingmai/jingmai_varprop.ini": varprop,
		"share/faculty/wuxuelevelinfo.ini":        "[jm_a]\nr=1,100,43,\n[jm_b]\nr=1,60,43,\n",
		"share/skill/xuewei/xuewei.ini":           "[xw_1001]\nItemType=1004\nName=穴一\nStaticData=7\nscript=XueWei\n",
		"share/skill/xuewei/xuewei_static.ini":    "[7]\nMinVarPropNo=1010107\nMaxVarPropNo=1010107\n",
		"share/skill/jingmai/wuji.ini":            "[wuji_info]\nResetCost=100000\n[xuewei_wuji]\nxw_1001=2\n",
		"share/modifypack/proppack.ini":           packs,
		"share/skill/jingmai/zhenqi.ini":          "[power_zhenqi]\n0=1000\n1=89040\n[zhenqi_modify]\ndamage_ratio=0.1\nvip_ratio=5\n",
	}
}

// withJingMaiSystem 用夹具目录登记经脉系统（经脉系统本体、五维的经脉来源、
// 缺省档目录），用例结束后恢复原登记。
func withJingMaiSystem(t *testing.T) *jingmai.System {
	t.Helper()
	root := t.TempDir()
	for name, body := range jingMaiFixtureFiles() {
		path := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	cat, err := jingmaidata.Load(root)
	if err != nil {
		t.Fatalf("装载夹具经脉目录: %v", err)
	}
	now := time.Date(2026, 11, 23, 12, 0, 0, 0, time.Local)
	sys := jingmai.New(cat)
	sys.Now = func() time.Time { return now }
	oldSrc, oldCat, oldSys := fivedim.Meridian(), fivedim.Default(), jingmai.Default()
	jingmai.SetDefault(sys)
	fivedim.SetMeridian(sys)
	fivedim.SetDefault(cat.Levels)
	t.Cleanup(func() {
		jingmai.SetDefault(oldSys)
		fivedim.SetMeridian(oldSrc)
		fivedim.SetDefault(oldCat)
	})
	return sys
}

func jmOpenState(sys *jingmai.System, active ...string) rolestate.RoleState {
	st := rolestate.RoleState{}
	for _, id := range []string{"jm_a", "jm_b"} {
		_, _ = sys.Open(&st, id)
	}
	st.JingMaiState.Active = append([]string(nil), active...)
	return st
}

// decodePlayerProps 玩家 / 视图对象 0x10 帧的属性字典（[10][x][obj:4][own:4]
// [n:2]{[propidx:2][值]}；线型 1/2/3/4/5/7）。
func decodePlayerProps(t *testing.T, frame []byte) map[string]string {
	t.Helper()
	if frame[0] != 0x10 {
		t.Fatalf("op = %#x，要 0x10", frame[0])
	}
	n := int(decU16(frame, 10))
	off := 12
	out := map[string]string{}
	for i := 0; i < n; i++ {
		idx := decU16(frame, off)
		off += 2
		entry, ok := clientdata.PropertyByIndex(int(idx))
		if !ok {
			t.Fatalf("未知属性 idx=%d", idx)
		}
		var val string
		switch entry.TypeCode {
		case 1:
			val = strconv.Itoa(int(frame[off]))
			off++
		case 2:
			val = strconv.Itoa(int(decU16(frame, off)))
			off += 2
		case 3:
			val = strconv.Itoa(int(int32(decU32(frame, off))))
			off += 4
		case 4:
			val = strconv.FormatInt(int64(binary.LittleEndian.Uint64(frame[off:])), 10)
			off += 8
		case 5:
			val = strconv.FormatFloat(float64(decU32(frame, off)), 'g', -1, 32)
			off += 4
		case 7:
			ln := int(decU32(frame, off))
			off += 4
			val = string(frame[off : off+ln-1])
			off += ln
		default:
			t.Fatalf("属性 %s 未覆盖的表线型 %d", entry.Name, entry.TypeCode)
		}
		out[entry.Name] = val
	}
	if off != len(frame) {
		t.Fatalf("帧消费 %d / %d 字节", off, len(frame))
	}
	return out
}

// recordCells 解 0x11 记录加行帧：{头, obj, own, 表号, 行号, 各格}。格型按
// 窄串（u32 长度含尾 NUL）与 int32 交替读出（plug_record 的列型）。
type recordFrame struct {
	flag        byte
	obj, own    uint32
	record, row uint16
	str1, str2  string
	value       uint32
	raw         []byte
}

func decodePlugRecord(t *testing.T, frame []byte) recordFrame {
	t.Helper()
	if frame[0] != 0x11 {
		t.Fatalf("op = %#x，要 0x11", frame[0])
	}
	out := recordFrame{raw: frame, flag: frame[1], obj: decU32(frame, 2), own: decU32(frame, 6),
		record: decU16(frame, 10), row: decU16(frame, 12)}
	if count := decU16(frame, 14); count != 1 {
		t.Fatalf("行数 = %d，要 1", count)
	}
	var off int
	out.str1, off = recordStringCell(frame, 16)
	out.value = decU32(frame, off)
	off += 4
	out.str2, off = recordStringCell(frame, off)
	if off != len(frame) {
		t.Fatalf("帧消费 %d / %d 字节", off, len(frame))
	}
	return out
}

func decodeActiveRecord(t *testing.T, frame []byte) recordFrame {
	t.Helper()
	if frame[0] != 0x11 {
		t.Fatalf("op = %#x，要 0x11", frame[0])
	}
	out := recordFrame{raw: frame, flag: frame[1], obj: decU32(frame, 2), own: decU32(frame, 6),
		record: decU16(frame, 10), row: decU16(frame, 12)}
	if count := decU16(frame, 14); count != 1 {
		t.Fatalf("行数 = %d，要 1", count)
	}
	var off int
	out.str1, off = recordStringCell(frame, 16)
	if off != len(frame) {
		t.Fatalf("帧消费 %d / %d 字节", off, len(frame))
	}
	return out
}

func TestJingMaiXueWeiRowFrames(t *testing.T) {
	withJingMaiSystem(t)
	st := rolestate.RoleState{JingMaiState: rolestate.JingMaiState{XueWei: []string{"xw_1001"}}}
	frame, err := JingMaiXueWeiRowFrame(0, &st, "xw_1001")
	if err != nil {
		t.Fatal(err)
	}
	if frame[0] != 0x18 || decU16(frame, 1) != ViewportXueWei || decU16(frame, 3) != 1 {
		t.Fatalf("穴位行头 = % x", frame[:7])
	}
	// 官服大号登录簇的行形状（A-切换武器与招架 16.454 `18 2c 00 01 00 05 00
	// … "xw_0801" 1004 1010167 67 1`＋新冲开的穴位带 RonghuiLevel=1）：列序与
	// 线型逐字节一致。
	want, _ := ViewAddFrame(ViewportXueWei, 1, []ViewProperty{
		{playerIdx("ConfigID"), StringValue("xw_1001")},
		{playerIdx("ItemType"), Int32Value(1004)},
		{playerIdx("VarPropNo"), Int32Value(1010107)},
		{playerIdx("StaticData"), Int32Value(7)},
		{playerIdx("Level"), ByteValue(1)},
		{playerIdx("RonghuiLevel"), WordValue(1)},
	})
	if string(frame) != string(want) {
		t.Errorf("穴位行 = % x，要 % x", frame, want)
	}
	// 融汇升段：RonghuiLevel 取存档段。
	st.JingMaiState.XueWeiRonghui = map[string]int32{"xw_1001": 2}
	if frame, _ = JingMaiXueWeiRowFrame(0, &st, "xw_1001"); decodeViewRowProps(t, frame)["RonghuiLevel"] != "2" {
		t.Errorf("升段后穴位行 RonghuiLevel 应为 2: % x", frame)
	}
	if row, err := JingMaiXueWeiRonghuiFrame(3, 2); err != nil || row[1] != 1 || decU32(row, 2) != ViewportXueWei ||
		decU32(row, 6) != 3 || decU16(row, len(row)-2) != 2 {
		t.Errorf("融汇升段帧 = % x %v", row, err)
	}
	// 建视图＋行；空穴位只建容器。
	st = rolestate.RoleState{JingMaiState: rolestate.JingMaiState{XueWei: []string{"xw_1001", "xw_1001"}}}
	frames, err := JingMaiXueWeiViewFrames(st)
	if err != nil || len(frames) != 3 {
		t.Fatalf("视图帧 = %d %v", len(frames), err)
	}
	if frames[0][0] != 0x15 || decU16(frames[0], 1) != ViewportXueWei {
		t.Fatalf("建视图帧 = % x", frames[0][:7])
	}
	if idx := decU16(frames[2], 3); idx != 2 {
		t.Errorf("第二穴行号 = %d，要 2", idx)
	}
	if rows, err := JingMaiXueWeiRows(st); err != nil || len(rows) != 2 {
		t.Errorf("穴位行 = %d %v", len(rows), err)
	}
	// 没有经脉目录：档号 0，其余照发。
	jingmai.SetDefault(nil)
	if frame, _ := JingMaiXueWeiRowFrame(0, &st, "xw_1001"); decodeViewRowProps(t, frame)["VarPropNo"] != "0" {
		t.Errorf("无目录的穴位行 = % x", frame)
	}
}

// TestJingMaiWuJiFrames 武技点（穴位冲开的奖励）：有上限才发，MaxWuJiPoint →
// WuJiPoint 两个单属性帧；剩余＝上限 − 已花。
func TestJingMaiWuJiFrames(t *testing.T) {
	withJingMaiSystem(t)
	id := Identity{ObjectID: 7, OwnerID: 3}
	if frames, err := JingMaiWuJiFrames(id, rolestate.RoleState{}); err != nil || len(frames) != 0 {
		t.Fatalf("没冲开穴位 = %d %v，要 0", len(frames), err)
	}
	st := rolestate.RoleState{JingMaiState: rolestate.JingMaiState{XueWei: []string{"xw_1001", "xw_1001"}}}
	frames, err := JingMaiWuJiFrames(id, st)
	if err != nil || len(frames) != 2 {
		t.Fatalf("武技点帧 = %d %v", len(frames), err)
	}
	for i, want := range []struct{ name, value string }{{"MaxWuJiPoint", "2"}, {"WuJiPoint", "2"}} {
		name, value := decodePlayerPropNameValue(t, frames[i])
		if name != want.name || value != want.value || decU32(frames[i], 2) != 7 || decU32(frames[i], 6) != 3 {
			t.Errorf("帧 %d = %s=%s，要 %s=%s（同一穴重复不重复计）", i, name, value, want.name, want.value)
		}
	}
	st.JingMaiState.WuJiSpent = 1
	frames, _ = JingMaiWuJiFrames(id, st)
	if name, value := decodePlayerPropNameValue(t, frames[1]); name != "WuJiPoint" || value != "1" {
		t.Errorf("花掉 1 点后 = %s=%s，要 WuJiPoint=1", name, value)
	}
	st.JingMaiState.WuJiSpent = 9
	frames, _ = JingMaiWuJiFrames(id, st)
	if name, value := decodePlayerPropNameValue(t, frames[1]); name != "WuJiPoint" || value != "0" {
		t.Errorf("花超了不为负: %s=%s", name, value)
	}
}

func TestJingMaiRecordFrames(t *testing.T) {
	id := Identity{ObjectID: 7, OwnerID: 3}
	st := rolestate.RoleState{
		JingMai: []rolestate.Meridian{{ConfigID: "jm_a", StaticData: 1, Level: 1}, {ConfigID: "jm_b", StaticData: 2, Level: 1}},
		JingMaiState: rolestate.JingMaiState{
			Active: []string{"jm_a"},
			Tonics: []rolestate.TonicRecord{
				{JingMai: "jm_b", Prop: "MaxHPAdd", Value: 9, Item: "q_t2"},
				{JingMai: "jm_a", Prop: "StaAdd", Value: 4, Item: "qizhen_0101"},
			},
		},
	}
	plug := clientdata.MustRecordIndexByName("plug_record")
	active := clientdata.MustRecordIndexByName("active_jingmai_rec")
	if plug != 419 || active != 162 {
		t.Fatalf("记录表下标 plug_record=%d active_jingmai_rec=%d（官方 schema 419 / 162）", plug, active)
	}
	frames, err := JingMaiRecordFrames(id, st)
	if err != nil {
		t.Fatal(err)
	}
	if len(frames) != 3 {
		t.Fatalf("记录帧 = %d，要 3（jm_a 一条珍宝、jm_b 一条珍宝、已激活一行）", len(frames))
	}
	// 官服 plug_record 帧头：11 01 2d000000 01000000 a301。
	want := []byte{0x11, 0x01, 0x2d, 0, 0, 0, 1, 0, 0, 0, 0xa3, 0x01}
	if string(frames[0][:12]) != string(want) {
		t.Errorf("plug_record 帧头 = % x，要 % x", frames[0][:12], want)
	}
	a := decodePlugRecord(t, frames[0])
	if a.flag != 1 || a.obj != ViewportJingMai || a.own != 1 || a.record != plug || a.row != 0 ||
		a.str1 != "StaAdd" || a.value != 4 || a.str2 != "qizhen_0101" {
		t.Errorf("jm_a 珍宝行 = %+v", a)
	}
	b := decodePlugRecord(t, frames[1])
	if b.obj != ViewportJingMai || b.own != 2 || b.row != 0 || b.str1 != "MaxHPAdd" || b.value != 9 || b.str2 != "q_t2" {
		t.Errorf("jm_b 珍宝行 = %+v", b)
	}
	c := decodeActiveRecord(t, frames[2])
	if c.flag != 0 || c.obj != 7 || c.own != 3 || c.record != active || c.row != 0 || c.str1 != "jm_a" {
		t.Errorf("已激活行 = %+v", c)
	}
	// 无珍宝、无激活、无经脉：零帧。
	if empty, err := JingMaiRecordFrames(id, rolestate.RoleState{}); err != nil || len(empty) != 0 {
		t.Errorf("空存档记录帧 = %d %v", len(empty), err)
	}
}

func TestJingMaiRecordRewrite(t *testing.T) {
	id := Identity{ObjectID: 7, OwnerID: 3}
	plug := clientdata.MustRecordIndexByName("plug_record")
	active := clientdata.MustRecordIndexByName("active_jingmai_rec")
	st := rolestate.RoleState{JingMai: []rolestate.Meridian{{ConfigID: "jm_a"}},
		JingMaiState: rolestate.JingMaiState{Tonics: []rolestate.TonicRecord{
			{JingMai: "jm_a", Prop: "StaAdd", Value: 4, Item: "qizhen_0101"},
			{JingMai: "jm_a", Prop: "MaxHPAdd", Value: 9, Item: "qizhen_0102"},
		}}}
	frames := PlugRecordRewriteFrames("jm_a", 1, 1, st)
	if len(frames) != 3 {
		t.Fatalf("重写帧 = %d，要 3（删 1 行、加 2 行）", len(frames))
	}
	del := frames[0]
	if del[0] != 0x12 || del[1] != 1 || decU32(del, 2) != ViewportJingMai || decU32(del, 6) != 1 ||
		decU16(del, 10) != plug || decU16(del, 12) != 0 {
		t.Errorf("删行帧 = % x", del)
	}
	for i, want := range []recordFrame{
		{row: 0, str1: "StaAdd", value: 4, str2: "qizhen_0101"},
		{row: 1, str1: "MaxHPAdd", value: 9, str2: "qizhen_0102"},
	} {
		got := decodePlugRecord(t, frames[i+1])
		if got.flag != 1 || got.obj != ViewportJingMai || got.own != 1 || got.record != plug ||
			got.row != want.row || got.str1 != want.str1 || got.value != want.value || got.str2 != want.str2 {
			t.Errorf("加行 %d = %+v，要 %+v", i, got, want)
		}
	}
	// 珍宝归零：记录条数回到 0 时只剩删行帧。
	st.JingMaiState.Tonics = nil
	if frames = PlugRecordRewriteFrames("jm_a", 1, 2, st); len(frames) != 2 || frames[0][0] != 0x12 || frames[1][0] != 0x12 {
		t.Errorf("清空重写帧 = %d", len(frames))
	}
	// 已激活表重写：倒序删旧行，再整表重加。
	st = rolestate.RoleState{JingMaiState: rolestate.JingMaiState{Active: []string{"jm_b"}}}
	frames, err := ActiveRewriteFrames(id, 2, st)
	if err != nil || len(frames) != 3 {
		t.Fatalf("激活表重写帧 = %d %v", len(frames), err)
	}
	if frames[0][0] != 0x12 || frames[1][0] != 0x12 || decU16(frames[0], 12) != 1 || decU16(frames[1], 12) != 0 ||
		decU32(frames[0], 2) != 7 || decU32(frames[0], 6) != 3 || decU16(frames[0], 10) != active {
		t.Errorf("删行序 = % x / % x", frames[0], frames[1])
	}
	if got := decodeActiveRecord(t, frames[2]); got.str1 != "jm_b" || got.row != 0 {
		t.Errorf("重加行 = %+v", got)
	}
}

func TestJingMaiPropsFrames(t *testing.T) {
	withJingMaiSystem(t)
	id := Identity{ObjectID: 7, OwnerID: 3}
	st := rolestate.RoleState{JingMai: []rolestate.Meridian{{ConfigID: "jm_a", Level: 2}, {ConfigID: "jm_b", Level: 3}}}
	st.JingMaiState.Cur, st.JingMaiState.Last = "jm_a", "jm_b"
	st.JingMaiState.ActLimit = 4
	// 真气计数带日戳（没日戳的存量值按换日清零——zhenqi.go ensureDay）。
	st.JingMaiState.ZhenQiDay = "2026-11-23"
	st.JingMaiState.ZhenQiGain, st.JingMaiState.ZhenQiExtra, st.JingMaiState.ZhenQiBank = 12, 50, 7
	frame, err := JingMaiPropsFrame(id, st)
	if err != nil {
		t.Fatal(err)
	}
	props := decodePlayerProps(t, frame)
	if decU32(frame, 2) != 7 || decU32(frame, 6) != 3 {
		t.Errorf("帧头对象 = %d/%d，要 7/3", decU32(frame, 2), decU32(frame, 6))
	}
	want := map[string]string{
		"CurJingMai": "jm_a", "LastJingMai": "jm_b", "JingMaiTotalLevel": "5", "jmActCount": "4",
		"ZhenQiDayValue": "12", "ZQPLValue": "1000", "ZQActlValue": "50", "ZQUnUsedValue": "7",
	}
	if len(props) != len(want) {
		t.Errorf("八件套列数 = %d（%v），要 %d", len(props), props, len(want))
	}
	for name, value := range want {
		if props[name] != value {
			t.Errorf("%s = %q，要 %q", name, props[name], value)
		}
	}
	// 真气入账通知（官服序的后半，[View45,行] CurFillValue 由调用方先发）：
	// m1 [2,"8065",经脉,点数] → 0x10 [ZhenQiDayValue, ZhenQiDayLast]（有变化才发）→ m435 [2]。
	st.JingMaiState.ZhenQiGain = 13
	frames, err := JingMaiNotifyFrames(id, st, "jm_a", 13, 12, 1000)
	if err != nil || len(frames) != 3 {
		t.Fatalf("入账帧 = %d %v", len(frames), err)
	}
	tip, _ := CustomMessageFrame(1, CustomInt(2), CustomString("8065"), CustomString("jm_a"), CustomInt(13))
	if string(frames[0]) != string(tip) {
		t.Errorf("得真气提示 = % x，要 % x", frames[0], tip)
	}
	props = decodePlayerProps(t, frames[1])
	// 今日剩余 = 配额 1000 ＋ 丹药追加 50 − 已得 13。
	if props["ZhenQiDayValue"] != "13" || props["ZhenQiDayLast"] != "1037" || len(props) != 2 {
		t.Errorf("入账属性帧 = %v", props)
	}
	m435, _ := CustomMessageFrame(ServerCustomJingmaiMsg, CustomInt(2))
	if string(frames[2]) != string(m435) {
		t.Errorf("m435 = % x，要 % x", frames[2], m435)
	}
	// 没入账、没变化：零帧；只变了今日已得：只发它。
	if same, _ := JingMaiNotifyFrames(id, st, "jm_a", 0, 13, 1037); len(same) != 0 {
		t.Errorf("无变化且不得气 = %d 帧，要 0", len(same))
	}
	if part, _ := JingMaiNotifyFrames(id, st, "jm_a", 0, 12, 1037); len(part) != 1 {
		t.Errorf("只变今日已得 = %d 帧，要 1", len(part))
	}
	// 进度 / 升层帧：0x10 [View45, 行] mode=1。
	progress, err := JingMaiProgressFrame(2, 33)
	if err != nil || progress[1] != 1 || decU32(progress, 2) != ViewportJingMai || decU32(progress, 6) != 2 {
		t.Fatalf("进度帧头 = % x %v", progress, err)
	}
	if props = decodePlayerProps(t, progress); props["CurFillValue"] != "33" || len(props) != 1 {
		t.Errorf("进度帧 = %v", props)
	}
	levelUp, err := JingMaiLevelUpFrame(2, 3, 4, 500)
	if err != nil {
		t.Fatal(err)
	}
	props = decodePlayerProps(t, levelUp)
	for name, value := range map[string]string{"CurFillValue": "3", "Level": "4", "TotalFillValue": "500"} {
		if props[name] != value {
			t.Errorf("升层帧 %s = %q，要 %q", name, props[name], value)
		}
	}
}

// TestJingMaiPanelDelta 经脉激活 / 取消后的面板推送只含变化的位（PanelDelta；
// 宿主 jingMaiBonusChanged 走它）。加成位＝统一面板的 XAdd 位（包分量：书的
// 资源 Add＋已激活经脉；五维加成位＝内功＋经脉总量），开通未激活不加，推导
// 不进 Add 位。
func TestJingMaiPanelDelta(t *testing.T) {
	sys := withJingMaiSystem(t)
	zero := rolestate.NeiGongBook{}
	plain, active := jmOpenState(sys), jmOpenState(sys, "jm_a", "jm_b")
	text := func(values []PanelChange) string {
		parts := make([]string, len(values))
		for i, v := range values {
			parts[i] = fmt.Sprintf("%s=%g", v.Name, v.Value)
		}
		return strings.Join(parts, " | ")
	}
	// 激活 jm_a（1 级：MaxHPAdd 10、StaAdd 2）与 jm_b（MaxHPAdd 30、MaxParryAdd 5）：
	// 加成位段按「五维 Add → 固定加成位」的次序只有三个变化的位；推导位段只有随
	// 体魄变的 MaxHP（2 的 ×7 进 X 位）与 VaDef。MaxHPAdd = 两条经脉直写 10＋30。
	adds, derived := PanelDelta(PanelOf(plain, zero).Snapshot(), PanelOf(active, zero).Snapshot())
	if got := text(adds); got != "StaAdd=2 | MaxHPAdd=40 | MaxParryAdd=5" {
		t.Errorf("激活的加成位段 = %s", got)
	}
	if got := text(derived); got != "MaxHP=14 | VaDef=1" {
		t.Errorf("激活的推导位段 = %s", got)
	}
	// 取消激活：同样的位归 0（客户端要把加成清掉），推导位回到无经脉的值。
	adds, derived = PanelDelta(PanelOf(active, zero).Snapshot(), PanelOf(plain, zero).Snapshot())
	if got := text(adds); got != "StaAdd=0 | MaxHPAdd=0 | MaxParryAdd=0" {
		t.Errorf("取消激活的加成位段 = %s", got)
	}
	if got := text(derived); got != "MaxHP=0 | VaDef=0" {
		t.Errorf("取消激活的推导位段 = %s", got)
	}
	// 运行书带五维加成时，五维加成位＝书＋经脉（不是只剩经脉那一份）：
	// StrAdd 书 2 没变不出，StaAdd 3 → 5；MaxHPAdd 书 40 ＋ 经脉 40 ＝ 80；MaxHP 与
	// VaDef 随五维总量变（白板 0：2×2＋7×3＝25 → 2×2＋7×5＝39、VaDef 2 → 3）。
	// diff 给的是变化后的新值，不是增量。
	book := rolestate.NeiGongBook{ConfigID: "ng_jh_001", StrAdd: 2, StaAdd: 3, MaxHPAdd: 40}
	adds, derived = PanelDelta(PanelOf(plain, book).Snapshot(), PanelOf(active, book).Snapshot())
	if got := text(adds); got != "StaAdd=5 | MaxHPAdd=80 | MaxParryAdd=5" {
		t.Errorf("带书激活的加成位段 = %s", got)
	}
	if got := text(derived); got != "MaxHP=39 | VaDef=3" {
		t.Errorf("带书激活的推导位段 = %s", got)
	}
	if got := PanelOf(active, book).Add("StaAdd"); got != 5 {
		t.Errorf("带书 StaAdd = %d，要 5（书 3＋经脉 2）", got)
	}
	if got := PanelOf(active, book).Add("MaxHPAdd"); got != 80 {
		t.Errorf("带书 MaxHPAdd = %d，要 80（书 40＋经脉 40）", got)
	}
	if got := JingMaiBonusNames(active); len(got) != 3 {
		t.Errorf("加成属性名 = %v", got)
	}
	if got := JingMaiBonusNames(plain); len(got) != 0 {
		t.Errorf("未激活却有加成属性名 = %v", got)
	}
	// 没有登记经脉系统（经脉本体 / 五维经脉来源撤销）：取值不 panic——经脉分量
	// 仍可经缺省档目录取到。
	jingmai.SetDefault(nil)
	fivedim.SetMeridian(nil)
	adds, derived = PanelDelta(PanelOf(plain, zero).Snapshot(), PanelOf(active, zero).Snapshot())
	if adds == nil && derived == nil {
		t.Log("无经脉系统时没有变化位")
	}
}

// TestJingMaiVitalBatchEmbedsState 登录两路帧（0x0D、人物数据批）内嵌经脉八件套
// 与经脉加成：开通未激活不加，激活后资源四件与 StaAdd 跟着变。
func TestJingMaiVitalBatchEmbedsState(t *testing.T) {
	sys := withJingMaiSystem(t)
	ctx := testContext(t)
	st := &ctx.State
	if _, err := sys.Open(st, "jm_a"); err != nil {
		t.Fatal(err)
	}
	st.JingMaiState.Cur, st.JingMaiState.Last = "jm_a", "jm_a"
	st.JingMaiState.ActLimit, st.JingMaiState.PowerLevel = 5, 1
	st.JingMaiState.ZhenQiDay = "2026-11-23"
	st.JingMaiState.ZhenQiGain, st.JingMaiState.ZhenQiExtra, st.JingMaiState.ZhenQiBank = 12, 50, 7
	eight := map[string]string{
		"CurJingMai": "jm_a", "LastJingMai": "jm_a", "JingMaiTotalLevel": "1", "jmActCount": "5",
		"ZhenQiDayValue": "12", "ZQPLValue": "89040", "ZQActlValue": "50", "ZQUnUsedValue": "7",
	}
	vital, err := PlayerVitalBatchFrame(ctx)
	if err != nil {
		t.Fatal(err)
	}
	plain := vitalProps(t, vital)
	for name, want := range eight {
		if plain[name] != want {
			t.Errorf("人物数据批 %s = %q，要 %q", name, plain[name], want)
		}
	}
	appearance, err := AppearanceFrame(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for name, want := range eight {
		if got := decodeAppearanceProps(t, appearance)[name]; got != want {
			t.Errorf("0x0D %s = %q，要 %q", name, got, want)
		}
	}
	// 激活 jm_a（1 级：MaxHPAdd 10、StaAdd 2）：MaxHPAdd 只加直写 10（体魄 2 的
	// ×7 推导进 X 位：MaxHP 70 → 84）；MeleePowerAdd 不含推导，仍为 0。
	st.JingMaiState.Active = []string{"jm_a"}
	vital, err = PlayerVitalBatchFrame(ctx)
	if err != nil {
		t.Fatal(err)
	}
	active := vitalProps(t, vital)
	for name, want := range map[string]int32{"MaxHPAdd": 10, "StaAdd": 2, "MaxMPAdd": 0, "MaxParryAdd": 0,
		"MeleePowerAdd": 0, "MaxHP": 2 * attrHPPerSta} {
		before, _ := strconv.Atoi(plain[name])
		after, _ := strconv.Atoi(active[name])
		if int32(after-before) != want {
			t.Errorf("激活后 %s 增量 = %d（%s → %s），要 %d", name, after-before, plain[name], active[name], want)
		}
	}
}
