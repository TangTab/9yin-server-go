package fssoloworld

// neigonguse_test.go C2S 215 运行内功切换单测：未学书拒收、换书帧序
//（MaxSP 专帧 → 资源批 → 战斗面板单帧族 → m169 新书 buff）、状态落点。

import (
	"encoding/binary"
	"testing"

	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

// TestUseNeiGongRejectsUnlearned 未学书拒收：零应答、CurNeiGong 不动。
func TestUseNeiGongRejectsUnlearned(t *testing.T) {
	s, pl := newCustomTestServer(t)
	frames := captureFrames(t)
	before := pl.roleState.CurNeiGong
	s.dispatchCustom(pl, customMsg(215, customStr("ng_sl_001")))
	if extra := *frames; len(extra) != 0 || pl.roleState.CurNeiGong != before {
		t.Fatalf("未学书应拒收: frames=%d cur=%q want %q", len(extra), pl.roleState.CurNeiGong, before)
	}
}

// TestUseNeiGongSwitchFrames 换书帧序（2433 线 case 215 定版）：
// MaxSP 单属性专帧（先刷分母）→ 资源批（CurNeiGong/五行/FacultyName/
// BufferInfo4）→ 战斗面板单帧族 → m169 两值帧（书带 BuffID 时）。
func TestUseNeiGongSwitchFrames(t *testing.T) {
	s, pl := newCustomTestServer(t)
	resetNeiGongCatalog()
	t.Cleanup(resetNeiGongCatalog)
	st := &pl.roleState
	st.NeiGong = append(st.NeiGong, rolestate.NeiGongBook{
		ConfigID: "ng_wd_003", StaticData: 5459, ItemType: 1100,
		Level: 1, MaxLevel: 36, Total: 200, Power: 0, MaxPower: 100,
		BuffID: "buf_ng_wd_003_1", BuffLevel: 1,
		StrAdd: 3, IngAdd: 2, MaxMPAdd: 50,
	})
	// 战斗面板单帧族只推五维加成位（裁决 Q9）：书档 StrAdd=3 就是 StrAdd 帧的值
	//（基础位在 0x0D，不随换书重推）。
	wantStrAdd := make([]byte, 4)
	binary.LittleEndian.PutUint32(wantStrAdd, 3)
	frames := captureFrames(t)
	s.dispatchCustom(pl, customMsg(215, customStr("ng_wd_003")))
	got := *frames
	if st.CurNeiGong != "ng_wd_003" {
		t.Fatalf("CurNeiGong=%q, want ng_wd_003", st.CurNeiGong)
	}
	// MaxSP 专帧 1 ＋ 当前血蓝怒 5（HPRatio/HP/MPRatio/MP/SP）＋ 资源批 1 ＋ 面板加成位
	// 9（五维 5＋资源四件）＋ 推导位 12（MaxHP/MaxMP、威力/命中/闪避/暴击值、
	// VaDef/MinMagicDef）＋ m169 1。
	if len(got) != 1+5+1+9+12+1 {
		t.Fatalf("换书帧数=%d, want 29: ops=% x", len(got), opOf(got))
	}
	// 1. MaxSP 专帧：单属性 0x10，值 = 50 + 三内 60 = 110 (0x6E)。
	if got[0][0] != 0x10 || !frameContains([][]byte{got[0]}, mustHex(t, "6e000000")) {
		t.Fatalf("MaxSP 专帧异常: % x", got[0])
	}
	// 1.5 当前血蓝怒（当前值保留不回满；没进过战斗的会话按进场口径建生存态）。
	for i := 1; i <= 5; i++ {
		if got[i][0] != 0x10 || len(decodePropertyFrame(got[i], 10)) != 1 {
			t.Fatalf("当前血蓝怒第 %d 帧非单属性 0x10: %x", i, got[i])
		}
	}
	// 2. 资源批：多属性 0x10 携 CurNeiGong 新书 ID。
	if got[6][0] != 0x10 || !frameContains([][]byte{got[6]}, []byte("ng_wd_003")) {
		t.Fatalf("资源批未携新书 ID: % x", got[6])
	}
	// 3. 战斗面板 9 帧加成位（五维 5＋资源四件）+ 12 帧推导位（单属性 0x10）。
	for i := 7; i <= 15; i++ {
		if got[i][0] != 0x10 {
			t.Fatalf("战斗面板第 %d 帧非 0x10: % x", i-7, got[i])
		}
	}
	// 面板族应含书五维加成位（StrAdd=3；官服运行内功后推的就是 StrAdd）。
	if !frameContains(got[7:16], wantStrAdd) {
		t.Fatalf("战斗面板族未见书五维加成位（StrAdd=3）: %x", got[7:16])
	}
	// 推导位随书五维变：MaxHP = 70 + 2×(3+3) + 7×3 = 103（书无资源分量，推导在
	// X 位）；加成位 MaxHPAdd = 0。
	var maxHP float64
	for _, f := range got[16:28] {
		if v, ok := decodePropertyFrame(f, 10)["MaxHP"]; ok {
			maxHP = v
		}
	}
	if maxHP != 103 {
		t.Fatalf("推导位族 MaxHP = %v, want 103: %x", maxHP, got[16:28])
	}
	// 4. m169 两值帧：0x1E 首值 169 + "buf_ng_wd_003_1"。
	if got[28][0] != 0x1E || binary.LittleEndian.Uint32(got[28][4:]) != 169 ||
		!frameContains([][]byte{got[28]}, []byte("buf_ng_wd_003_1")) {
		t.Fatalf("m169 新书 buff 帧异常: % x", got[28])
	}
}
