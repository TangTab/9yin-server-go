package fssoloworld

// neigongresources_test.go 运行内功的直接资源加成（气血 / 内力 / 招架耐力 / 内功
// 防御上限，非五维衍生）按**当前层**现算、不依赖存档快照。
//
// 2026-11-29 真机：6 级坐忘功的人物数据批仍发 MaxHPAdd=40 / MaxMPAdd=10——那是
// 1 级档的值。成因：书的资源加成只在为 0 时从档行补一次（applyVarPropRow「仅
// 补零」），之后升级不刷新；下发又只读书档。现在下发取值走目录现算
//（setNeiGongResourceSource），刷新书档时把存档同步成现算值。

import (
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

// withNeiGongResourceHost 夹具：内功目录锚到临时数据根（ng_res_001，
// StaticData 9，1~6 级；每层一个属性包：气血 40/50/70/90/110/130，内力 10/10/
// 10/15/20/20，6 级另带招架耐力 30、内功防御 4——坐忘功真实数据的形状）。
func withNeiGongResourceHost(t *testing.T) (*Server, *Player) {
	t.Helper()
	root := t.TempDir()
	varprop, packs := "", ""
	for lv, hp := range map[int]int{1: 40, 2: 50, 3: 70, 4: 90, 5: 110, 6: 130} {
		varprop += "[" + strconv.Itoa(300+lv) + "]\nLevel=" + strconv.Itoa(lv) + "\nStrAdd=" + strconv.Itoa(lv+1) +
			"\nStaAdd=" + strconv.Itoa(lv+2) + "\n@PropModifyPackRec=" + strconv.Itoa(900+lv) + "\n"
		extra := ""
		if lv == 6 {
			extra = "r=,MaxParryAdd,30,0\nr=,MinMagicDefAdd,4,0\n"
		}
		packs += "[" + strconv.Itoa(900+lv) + "]\nr=,MaxHPAdd," + strconv.Itoa(hp) + ",0\nr=,MaxMPAdd," +
			strconv.Itoa(map[int]int{1: 10, 2: 10, 3: 10, 4: 15, 5: 20, 6: 20}[lv]) + ",0\n" + extra
	}
	files := map[string]string{
		"share/faculty/wuxuebaseinfo.ini":         "[ng_res_001]\nnWuXing=6\n",
		"share/faculty/wuxuelevelinfo.ini":        "[ng_res_001]\nr=1,200,\nr=2,200,\nr=3,200,\n",
		"share/skill/neigong/neigong_static.ini":  "[9]\nMinVarPropNo=301\nMaxVarPropNo=306\n",
		"share/skill/neigong/neigong_varprop.ini": varprop,
		"share/modifypack/proppack.ini":           packs,
	}
	for name, body := range files {
		path := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("NINEYIN_DATA_ROOT", root)
	resetNeiGongCatalog()
	t.Cleanup(resetNeiGongCatalog)
	s, pl := newCustomTestServer(t)
	pl.State = PlOnline // facultyTick 按在线玩家表驱动
	if s.neiGongCatalogOf() == nil {
		t.Fatal("夹具内功目录装载失败")
	}
	return s, pl
}

// panelAdd 玩家运行书的某加成位取值。
func panelAdd(st *rolestate.RoleState, name string) int32 {
	book := derefBookOrZero(runningBookOf(st))
	return entergen.PanelOf(*st, book).Add(name)
}

// propFrameValue 下行帧里某单属性帧的值（没发过 ok=false）。
func propFrameValue(frames [][]byte, name string) (float64, bool) {
	for _, frame := range frames {
		if len(frame) == 0 || frame[0] != 0x10 {
			continue
		}
		if v, ok := decodePropertyFrame(frame, 10)[name]; ok {
			return v, true
		}
	}
	return 0, false
}

// TestRunningBookResourceAddsFollowLevel 运行内功的直接资源加成按当前层现算：
// 存档快照停在 1 级的 6 级书，面板与 215 换书帧都发 6 级档的值；登录刷新把存档
// 同步成现算值；普通内修升层后同样跟着走。
func TestRunningBookResourceAddsFollowLevel(t *testing.T) {
	s, pl := withNeiGongResourceHost(t)
	st := &pl.roleState
	book := rolestate.NeiGongBook{ConfigID: "ng_res_001", StaticData: 9, ItemType: 1002,
		Level: 6, MaxLevel: 6, Total: 200, MaxHPAdd: 40, MaxMPAdd: 10} // 快照是 1 级档的值
	st.NeiGong = []rolestate.NeiGongBook{book}
	st.CurNeiGong = book.ConfigID

	for name, want := range map[string]int32{"MaxHPAdd": 130, "MaxMPAdd": 20, "MaxParryAdd": 30, "MinMagicDefAdd": 4} {
		if got := panelAdd(st, name); got != want {
			t.Fatalf("6 级书的 %s = %d，要 %d（按当前层现算，不是快照的 1 级值）", name, got, want)
		}
	}
	// 总上限跟现算的加成位：书档还没刷新（五维加成 0）时 X 位 70＋2×3＋7×3＝97，
	// 加现算的 130。
	if hp := int(entergen.DerivedMaxHP(*st, st.NeiGong[0])); hp != 97+130 {
		t.Fatalf("总血上限 = %d，要 227", hp)
	}

	// 登录刷新：存档里的快照被档行回写（存档跟数据一致），并报变化以便存档。
	if !refreshNeiGongBooks(s.neiGongCatalogOf(), st) {
		t.Fatal("6 级书的快照 40/10 与档行 130/20 不一致，刷新应报变化")
	}
	if b := &st.NeiGong[0]; b.MaxHPAdd != 130 || b.MaxMPAdd != 20 || b.MaxParryAdd != 30 || b.MinMagicDefAdd != 4 {
		t.Fatalf("刷新后存档资源加成 = %d/%d/%d/%d，要 130/20/30/4", b.MaxHPAdd, b.MaxMPAdd, b.MaxParryAdd, b.MinMagicDefAdd)
	}
	if refreshNeiGongBooks(s.neiGongCatalogOf(), st) {
		t.Fatal("二刷应幂等")
	}
	// 刷新后五维加成来自档行（6 级 7/8）：X 位 70＋2×10＋7×11＝167，总上限 297。
	if b := &st.NeiGong[0]; b.StrAdd != 7 || b.StaAdd != 8 {
		t.Fatalf("刷新后五维加成 = %d/%d，要 7/8", b.StrAdd, b.StaAdd)
	}
	if hp := int(entergen.DerivedMaxHP(*st, st.NeiGong[0])); hp != 167+130 {
		t.Fatalf("刷新后总血上限 = %d，要 297", hp)
	}

	// 215 换书：加成位单帧带现算值（资源四件齐全，含 MinMagicDefAdd）。这个会话
	// 没经过登录整推（客户端一无所知），非 0 的位全推。
	frames := captureFrames(t)
	s.dispatchCustom(pl, customMsg(215, customStr("ng_res_001")))
	got := *frames
	for name, want := range map[string]float64{"MaxHPAdd": 130, "MaxMPAdd": 20, "MaxParryAdd": 30, "MinMagicDefAdd": 4} {
		if v, ok := propFrameValue(got, name); !ok || v != want {
			t.Errorf("换书帧 %s = %v（发了 %v），要 %v", name, v, ok, want)
		}
	}

	// 普通内修升层：5 级（气血 110）攒满升到 6 级，升级面板重推的加成位是 6 级值。
	low := rolestate.NeiGongBook{ConfigID: "ng_res_001", StaticData: 9, ItemType: 1002,
		Level: 5, MaxLevel: 6, Total: 200, Fill: 200, MaxHPAdd: 110, MaxMPAdd: 20}
	st.NeiGong = []rolestate.NeiGongBook{low}
	st.Faculty, st.FacultyName, st.FacultyState, st.FacultyStyle = 1000, low.ConfigID, facultyStateConvert, facultyStyleNormal
	st.FacultyFillSpeed, st.FacultyLastAdvance = normalFacultyFillPerMinute, time.Now().Add(-time.Minute)
	s.markPanelSynced(pl) // 客户端认定的面板＝5 级这一份（MaxHPAdd 110）
	*frames = nil
	s.facultyTick()
	if b := &st.NeiGong[0]; b.Level != 6 || b.MaxHPAdd != 130 {
		t.Fatalf("升层后书 = L%d MaxHPAdd=%d，要 L6 / 130", b.Level, b.MaxHPAdd)
	}
	// 升级只推变化的位：MaxHPAdd 110 → 130（MaxMPAdd 20 不变，不推）。
	if v, ok := propFrameValue(*frames, "MaxHPAdd"); !ok || v != 130 {
		t.Fatalf("升级面板 MaxHPAdd = %v（发了 %v），要 130", v, ok)
	}
	if v, ok := propFrameValue(*frames, "MaxMPAdd"); ok {
		t.Fatalf("升级不该重推没变的 MaxMPAdd（发了 %v）", v)
	}

	// 目录缺席（取值面撤销）：回退存档值——刷新过就是现算值。
	resetNeiGongCatalog()
	if got := panelAdd(st, "MaxHPAdd"); got != 130 {
		t.Fatalf("无目录时应回退存档值 130: MaxHPAdd = %d", got)
	}
}
