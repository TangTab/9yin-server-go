package entergen

// jingmairestore_test.go View45 登录行的 MaxLevel 列（官服两份登录抓包同形）与
// gm jingmai reset 的行集 / 穴位行复位帧。

import (
	"fmt"
	"strconv"
	"strings"
	"testing"

	"github.com/lizhanyin/9yin-server-go/internal/clientdata"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

// viewRowColumns 0x18 视图行的有序列（「名=值」按线上顺序；decodeViewRowProps
// 是字典，看不出列位）。
func viewRowColumns(t *testing.T, frame []byte) string {
	t.Helper()
	n := int(decU16(frame, 5))
	off := 7
	out := make([]string, 0, n)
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
		case 7:
			ln := int(decU32(frame, off))
			off += 4
			val = string(frame[off : off+ln-1])
			off += ln
		default:
			t.Fatalf("属性 %s 未覆盖的表线型 %d", entry.Name, entry.TypeCode)
		}
		out = append(out, entry.Name+"="+val)
	}
	if off != len(frame) {
		t.Fatalf("行消费 %d / %d 字节", off, len(frame))
	}
	return strings.Join(out, " ")
}

// restoreText 行集 / 穴位行复位帧的可读串：0x19 记 del<视图>/<行>，0x18 记
// row<视图>/<行>[有序列]，0x10 视图对象帧记 V<视图>/<行>{名=值}。
func restoreText(t *testing.T, frames [][]byte) []string {
	t.Helper()
	out := make([]string, 0, len(frames))
	for _, frame := range frames {
		switch frame[0] {
		case 0x19:
			out = append(out, fmt.Sprintf("del%d/%d", decU16(frame, 1), decU16(frame, 3)))
		case 0x18:
			out = append(out, fmt.Sprintf("row%d/%d[%s]", decU16(frame, 1), decU16(frame, 3), viewRowColumns(t, frame)))
		case 0x10:
			if frame[1] != 1 {
				t.Fatalf("视图对象帧的 x 字节 = %d", frame[1])
			}
			name, value := decodePlayerPropNameValue(t, frame)
			out = append(out, fmt.Sprintf("V%d/%d{%s=%s}", decU32(frame, 2), decU32(frame, 6), name, value))
		default:
			t.Fatalf("复位帧里不该有 op %#x", frame[0])
		}
	}
	return out
}

// TestJingMaiLoginViewRowColumns 登录整推的 View45 行带 MaxLevel 列，列序照官服
// 登录抓包（A-初始账号登陆 1.481 #173：jm_dantian Level=8 MaxLevel=180
// CurFillValue=12602 TotalFillValue=26400 Quality=1 WuXing=3；没进度的行省
// CurFillValue）。开通形（引导 / GM 开通）不带这一列——那一形 MaxLevel 另跟单帧。
func TestJingMaiLoginViewRowColumns(t *testing.T) {
	// 档目录没登记：MaxLevel 取缺省 180；特殊经脉项 216 验证列值走
	// JingMaiMaxLevelOf。
	resetJingMaiMaxLevel(t, nil, map[string]int32{"jm_zuyangming": 216})
	trained := rolestate.Meridian{ConfigID: "jm_dantian", VarPropNo: 141008, StaticData: 41, Level: 8, Fill: 12602, Total: 26400, Quality: 1, WuXing: 3}
	frames, err := JingMaiViewFrames(rolestate.RoleState{JingMai: []rolestate.Meridian{trained, rolestate.GuideMeridians[1], rolestate.GuideMeridians[15]}})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		"ConfigID=jm_dantian ItemType=1003 VarPropNo=141008 StaticData=41 Level=8 MaxLevel=180 CurFillValue=12602 TotalFillValue=26400 Quality=1 WuXing=3",
		"ConfigID=jm_zuyangming ItemType=1003 VarPropNo=111001 StaticData=11 Level=1 MaxLevel=216 TotalFillValue=10528 Quality=6 WuXing=5",
		"ConfigID=jm_yangqiao_wei ItemType=1003 VarPropNo=142001 StaticData=42 Level=1 MaxLevel=180 TotalFillValue=15800",
	}
	for i, w := range want {
		if got := viewRowColumns(t, frames[i+1]); got != w {
			t.Errorf("登录行 %d:\n got: %s\nwant: %s", i+1, got, w)
		}
	}
	// 开通形：有进度时 CurFillValue 在 TotalFillValue 之前，没有 MaxLevel。
	grant, err := JingMaiRowFrame(0, trained)
	if err != nil {
		t.Fatal(err)
	}
	if got, w := viewRowColumns(t, grant),
		"ConfigID=jm_dantian ItemType=1003 VarPropNo=141008 StaticData=41 Level=8 CurFillValue=12602 TotalFillValue=26400 Quality=1 WuXing=3"; got != w {
		t.Errorf("开通形（有进度）:\n got: %s\nwant: %s", got, w)
	}
	// 没进度的开通行（官服建号-04 引导簇 8 列）：省 CurFillValue，没有 MaxLevel。
	fresh, err := JingMaiRowFrame(0, rolestate.GuideMeridians[0])
	if err != nil {
		t.Fatal(err)
	}
	if got, w := viewRowColumns(t, fresh),
		"ConfigID=jm_dantian ItemType=1003 VarPropNo=141001 StaticData=41 Level=1 TotalFillValue=20100 Quality=1 WuXing=3"; got != w {
		t.Errorf("开通形（无进度）:\n got: %s\nwant: %s", got, w)
	}
}

// TestJingMaiRowsRestoreFrames 行集复位：同经脉的行内容变了＝预清＋登录形整行；
// 没变的不发；多出的旧行从后往前删；缺的行按开通形补（行 → MaxLevel 帧）。
func TestJingMaiRowsRestoreFrames(t *testing.T) {
	resetJingMaiMaxLevel(t, nil, map[string]int32{})
	a3 := rolestate.Meridian{ConfigID: "jm_a", StaticData: 1, VarPropNo: 1001, Level: 3, Fill: 77, Total: 900, Quality: 2}
	a1 := rolestate.Meridian{ConfigID: "jm_a", StaticData: 1, VarPropNo: 1001, Level: 1, Total: 300, Quality: 2}
	b1 := rolestate.Meridian{ConfigID: "jm_b", StaticData: 2, VarPropNo: 2001, Level: 1, Total: 60}
	c1 := rolestate.Meridian{ConfigID: "jm_c", StaticData: 3, VarPropNo: 3001, Level: 1, Total: 70}
	d1 := rolestate.Meridian{ConfigID: "jm_d", StaticData: 4, VarPropNo: 4001, Level: 1, Total: 80}
	// 十六脉里第 2 条修过（9 周天带进度），末尾多一条 GM 开的。
	dirty := append([]rolestate.Meridian(nil), rolestate.GuideMeridians...)
	dirty[1] = rolestate.Meridian{ConfigID: "jm_zuyangming", VarPropNo: 111009, StaticData: 11, Level: 9, Fill: 55, Total: 108100, Quality: 6, WuXing: 5}
	dirty = append(dirty, a1)
	for _, tc := range []struct {
		name           string
		before, target []rolestate.Meridian
		want           string
	}{
		{
			name:   "行 1 内容变了、行 2 没变、行 3 换经脉",
			before: []rolestate.Meridian{a3, b1, c1}, target: []rolestate.Meridian{a1, b1, d1},
			want: "del45/1 | row45/1[ConfigID=jm_a ItemType=1003 VarPropNo=1001 StaticData=1 Level=1 MaxLevel=180 TotalFillValue=300 Quality=2] | " +
				"del45/3 | row45/3[ConfigID=jm_d ItemType=1003 VarPropNo=4001 StaticData=4 Level=1 TotalFillValue=80] | V45/3{MaxLevel=180}",
		},
		{
			name:   "完全一样：零帧",
			before: []rolestate.Meridian{a1, b1}, target: []rolestate.Meridian{a1, b1}, want: "",
		},
		{
			name:   "补行：前缀不动，新行按开通形",
			before: []rolestate.Meridian{a1}, target: []rolestate.Meridian{a1, b1},
			want: "row45/2[ConfigID=jm_b ItemType=1003 VarPropNo=2001 StaticData=2 Level=1 TotalFillValue=60] | V45/2{MaxLevel=180}",
		},
		{
			name:   "删行：多出的旧行从后往前删",
			before: []rolestate.Meridian{a1, b1, c1}, target: []rolestate.Meridian{a1},
			want:   "del45/3 | del45/2",
		},
		{
			name:   "十六脉里第 2 条修过、末尾多一条",
			before: dirty, target: rolestate.GuideMeridians,
			want: "del45/2 | row45/2[ConfigID=jm_zuyangming ItemType=1003 VarPropNo=111001 StaticData=11 Level=1 MaxLevel=180 TotalFillValue=10528 Quality=6 WuXing=5] | del45/17",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			frames, err := JingMaiRowsRestoreFrames(tc.before, tc.target)
			if err != nil {
				t.Fatal(err)
			}
			if got := strings.Join(restoreText(t, frames), " | "); got != tc.want {
				t.Fatalf("帧序:\n got: %s\nwant: %s", got, tc.want)
			}
		})
	}
	// 空集到十六脉：每脉开通形行 → MaxLevel 帧，共 32 帧。
	frames, err := JingMaiRowsRestoreFrames(nil, rolestate.GuideMeridians)
	if err != nil {
		t.Fatal(err)
	}
	if len(frames) != 2*len(rolestate.GuideMeridians) {
		t.Fatalf("帧数 = %d, want 32", len(frames))
	}
	text := restoreText(t, frames)
	if want := "row45/1[ConfigID=jm_dantian ItemType=1003 VarPropNo=141001 StaticData=41 Level=1 TotalFillValue=20100 Quality=1 WuXing=3]"; text[0] != want || text[1] != "V45/1{MaxLevel=180}" {
		t.Fatalf("首脉两帧 = %q / %q, want %s + V45/1{MaxLevel=180}", text[0], text[1], want)
	}
	if want := "row45/16[ConfigID=jm_yangqiao_wei ItemType=1003 VarPropNo=142001 StaticData=42 Level=1 TotalFillValue=15800]"; text[30] != want || text[31] != "V45/16{MaxLevel=180}" {
		t.Fatalf("末脉两帧 = %q / %q, want %s + V45/16{MaxLevel=180}", text[30], text[31], want)
	}
}

// TestJingMaiXueWeiRowsRemoveFrames View44 穴位行删除：从后往前；零穴位零帧。
func TestJingMaiXueWeiRowsRemoveFrames(t *testing.T) {
	frames := JingMaiXueWeiRowsRemoveFrames(3)
	if got := strings.Join(restoreText(t, frames), " | "); got != "del44/3 | del44/2 | del44/1" {
		t.Fatalf("穴位行删除 = %s", got)
	}
	if frames := JingMaiXueWeiRowsRemoveFrames(0); len(frames) != 0 {
		t.Fatalf("零穴位应零帧，得 %d", len(frames))
	}
}
