package fssoloworld

// neigonguse_test.go C2S 215 运行内功切换单测：未学书拒收、换书帧序
//（MaxSP 专帧 → 资源批 → 战斗面板单帧族 → m169 新书 buff）、状态落点。

import (
	"encoding/binary"
	"strings"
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
// MaxSP 单属性专帧（先刷分母）→ 当前血蓝怒 → 资源批（CurNeiGong/五行/
// FacultyName/BufferInfo4）→ 相对客户端认定面板变化的面板位（加成位段在前、
// 推导位段在后）→ m169 两值帧（书带 BuffID 时）。
//
// 面板位只推变化的位（paneldelta.go；官服运行内功后推的就是 StrAdd=2、
// MaxHP=122 这些变化的位，取证文档 §7.2）：无加成的首本 → ng_wd_003（StrAdd 3、
// IngAdd 2、MaxMPAdd 50）——五维加成 3 / 2，MaxMP 40＋4×5＋3＝63，臂力 6、内息
// 5、外功暴击值 6；身法 / 罡气没变，命中 / 闪避 / 内功命中 / 内功暴击值 /
// VaDef / MinMagicDef 不重推。
func TestUseNeiGongSwitchFrames(t *testing.T) {
	s, pl := newCustomTestServer(t)
	resetNeiGongCatalog()
	t.Cleanup(resetNeiGongCatalog)
	st := &pl.roleState
	// 首本无加成、正在运行（运行书未设时回退首本——不设 CurNeiGong 的话基线就
	// 已经是目标书的面板，换书前后没有变化）；目标书 ng_wd_003。
	st.NeiGong = append(st.NeiGong,
		rolestate.NeiGongBook{ConfigID: "ng_wd_001", StaticData: 5458, ItemType: 1100, Level: 1, MaxLevel: 36},
		rolestate.NeiGongBook{
			ConfigID: "ng_wd_003", StaticData: 5459, ItemType: 1100,
			Level: 1, MaxLevel: 36, Total: 200, Power: 0, MaxPower: 100,
			BuffID: "buf_ng_wd_003_1", BuffLevel: 1,
			StrAdd: 3, IngAdd: 2, MaxMPAdd: 50,
		})
	st.CurNeiGong = "ng_wd_001"
	// 客户端认定的面板＝登录整推后的（运行首本，无加成）。
	s.markPanelSynced(pl)
	frames := captureFrames(t)
	s.dispatchCustom(pl, customMsg(215, customStr("ng_wd_003")))
	got := *frames
	if st.CurNeiGong != "ng_wd_003" {
		t.Fatalf("CurNeiGong=%q, want ng_wd_003", st.CurNeiGong)
	}
	// MaxSP 专帧 1 ＋ 当前血蓝怒 5（HPRatio/HP/MPRatio/MP/SP）＋ 资源批 1 ＋ 面板位
	// 8（加成位段 3＋推导位段 5）＋ m169 1。
	if len(got) != 1+5+1+8+1 {
		t.Fatalf("换书帧数=%d, want 16: ops=% x", len(got), opOf(got))
	}
	// 1. MaxSP 专帧：单属性 0x10，值 = 50 + 三内 60 = 110 (0x6E)。
	if got[0][0] != 0x10 || !frameContains([][]byte{got[0]}, mustHex(t, "6e000000")) {
		t.Fatalf("MaxSP 专帧异常: %x", got[0])
	}
	// 1.5 当前血蓝怒（当前值保留不回满；没进过战斗的会话按进场口径建生存态）。
	for i := 1; i <= 5; i++ {
		if got[i][0] != 0x10 || len(decodePropertyFrame(got[i], 10)) != 1 {
			t.Fatalf("当前血蓝怒第 %d 帧非单属性 0x10: %x", i, got[i])
		}
	}
	// 2. 资源批：多属性 0x10 携 CurNeiGong 新书 ID。
	if got[6][0] != 0x10 || !frameContains([][]byte{got[6]}, []byte("ng_wd_003")) {
		t.Fatalf("资源批未携新书 ID: %x", got[6])
	}
	// 3. 面板位：加成位段（五维 Add → 固定加成位）→ 推导位段，只有变化的位。
	assertJM(t, got[7:10], "P[1/1]{StrAdd=3} | P[1/1]{IngAdd=2} | P[1/1]{MaxMPAdd=50}")
	assertJM(t, got[10:15], "P[1/1]{MaxHP=103} | P[1/1]{MaxMP=63} | P[1/1]{MeleePower=6} | P[1/1]{MagicPower=5} | P[1/1]{PhyVa=6}")
	// 4. m169 两值帧：0x1E 首值 169 + "buf_ng_wd_003_1"。
	if got[15][0] != 0x1E || binary.LittleEndian.Uint32(got[15][4:]) != 169 ||
		!frameContains([][]byte{got[15]}, []byte("buf_ng_wd_003_1")) {
		t.Fatalf("m169 新书 buff 帧异常: %x", got[15])
	}
	// 推完基线就是新书这一份：同样的状态再推一次零帧。
	*frames = nil
	s.sendFrames(pl, s.panelDeltaFrames(pl, false))
	if len(*frames) != 0 {
		t.Fatalf("没有变化却推了 %d 帧: %s", len(*frames), strings.Join(jmText(t, *frames), " | "))
	}
}
