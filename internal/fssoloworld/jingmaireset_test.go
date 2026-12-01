package fssoloworld

// jingmaireset_test.go gm jingmai reset（jingMaiReset）：脏状态（开通 / 修炼 /
// 激活 / 周天 / 穴位 / 珍宝 / 真气 / 武技点 / 实力钉住）复位到建号态后的存档与
// 客户端同步帧序；重复复位零多余帧；十六脉前缀的原地整行重发。

import (
	"encoding/binary"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

// jmResetText jmText 的 0x19 带视图号与行号（jmText 把 0x19 一律记 bag-）。
func jmResetText(t *testing.T, frames [][]byte) []string {
	t.Helper()
	out := make([]string, 0, len(frames))
	for _, frame := range frames {
		if len(frame) == 5 && frame[0] == 0x19 {
			le16 := func(off int) int { return int(binary.LittleEndian.Uint16(frame[off:])) }
			out = append(out, fmt.Sprintf("del%d/%d", le16(1), le16(3)))
			continue
		}
		out = append(out, jmText(t, [][]byte{frame})...)
	}
	return out
}

// guideRowsAdded 夹具经脉（jm_a / jm_b）复位到十六脉：前缀对不上 → 旧行从后往前
// 删，十六脉按开通形补（行 → MaxLevel 帧）。MaxLevel 按经脉号查夹具档目录：
// 手少阴 / 手厥阴的经脉号 1 / 2 与夹具 jm_a / jm_b 撞号（9 档 / 1 档），其余
// 十四条目录里没有 → 缺省 180（真实数据里十六脉是 216 / 180，见
// entergen.TestJingMaiMaxLevelGuideMeridiansOfficial）。
const guideRowsAdded = "del45/2 | del45/1 | " +
	"row45/1 | V45/1{MaxLevel=180} | row45/2 | V45/2{MaxLevel=180} | row45/3 | V45/3{MaxLevel=180} | " +
	"row45/4 | V45/4{MaxLevel=180} | row45/5 | V45/5{MaxLevel=180} | row45/6 | V45/6{MaxLevel=180} | " +
	"row45/7 | V45/7{MaxLevel=180} | row45/8 | V45/8{MaxLevel=180} | row45/9 | V45/9{MaxLevel=180} | " +
	"row45/10 | V45/10{MaxLevel=180} | row45/11 | V45/11{MaxLevel=180} | row45/12 | V45/12{MaxLevel=9} | " +
	"row45/13 | V45/13{MaxLevel=1} | row45/14 | V45/14{MaxLevel=180} | row45/15 | V45/15{MaxLevel=180} | " +
	"row45/16 | V45/16{MaxLevel=180}"

const resetProps = "P[1/1]{CurJingMai=,LastJingMai=,JingMaiTotalLevel=16,jmActCount=3," +
	"ZhenQiDayValue=0,ZQPLValue=100000,ZQActlValue=0,ZQUnUsedValue=0}"

func TestJingMaiHostReset(t *testing.T) {
	f := withJingMaiHost(t)
	s, pl := f.s, f.pl
	st := &pl.roleState
	js := &st.JingMaiState

	// 脏状态：开通两条 → 修炼 jm_a（自动激活）→ 激活 jm_b → jm_a 直设 5 周天 →
	// 开穴 → 花武技点 → 服用珍宝（记录 StaAdd 1）→ 真气入账 10 → 钉住实力 1 级。
	jingMaiGM(t, s, pl, "open", "all")
	s.dispatchCustom(pl, cultivateMessage(1, "jm_a"))
	s.dispatchCustom(pl, activeMessage(1, "jm_b"))
	f.take()
	jingMaiGM(t, s, pl, "level", "jm_a", "5")
	jingMaiGM(t, s, pl, "xuewei", "xw_1001")
	jingMaiGM(t, s, pl, "wujispent", "1")
	sys := s.jingMaiSystemOf()
	sys.Rand = func(n int64) int64 { return 0 }
	t.Cleanup(func() { sys.Rand = nil })
	if got := jingMaiGM(t, s, pl, "tonic", "q_t1", "suiyin", "1", "give"); !strings.Contains(got, "→ StaAdd=1(q_t1)") {
		t.Fatalf("tonic 回执 = %q", got)
	}
	jingMaiGM(t, s, pl, "zhenqi", "10")
	jingMaiGM(t, s, pl, "power", "1")
	f.take()
	pl.jingMai.credit, pl.jingMai.cappedNoted = 3.5, true
	if got := jingMaiGM(t, s, pl, "info"); !strings.Contains(got, "cur=jm_a active=[jm_a,jm_b]/3 totalLevel=6 zhenqi=today 10/89050 last 89040 extra 10 bank 0 xuewei=1 tonics=1 wuji=1/2 ") {
		t.Fatalf("复位前 info = %q", got)
	}

	// 复位。帧序：珍宝记录行删净 → 已激活表删净 → View45 行集对齐 → View44 穴位
	// 行删净 → 武技点两项归零 → 八件套 → 今日剩余（89040 → 100000）→ 实力两件
	//（钉住的 1 级 → 推导的 0 级，称号同档）→ 加成位（StaAdd 11 / MaxHPAdd 80 /
	// MaxParryAdd 5 归零：MaxHP 77 → 0、VaDef 5 → 0）→ 当前血蓝。
	got := jingMaiGM(t, s, pl, "reset")
	if !strings.Contains(got, ">gm jingmai reset tester: 已复位到建号态（再战江湖十六脉 1 周天）——经脉 2→16 条、总等级 6→16、"+
		"穴位 1→0、激活 2→0、珍宝记录 1→0、武技点 2→0；实力 0 级；客户端视图已同步\r") {
		t.Fatalf("reset 回执 = %q", got)
	}
	text := strings.Join(jmResetText(t, f.take()), " | ")
	want := "rec-[45/1 419 行0] | rec-[1/1 162 行1] | rec-[1/1 162 行0] | " + guideRowsAdded +
		" | del44/1 | P[1/1]{MaxWuJiPoint=0} | P[1/1]{WuJiPoint=0} | " + resetProps +
		" | P[1/1]{ZhenQiDayLast=100000} | P[1/1]{PowerLevel=0} | P[1/1]{LevelTitle=title001} | " +
		"P[1/1]{MaxHP=0} | P[1/1]{VaDef=0} | P[1/1]{StaAdd=0} | P[1/1]{MaxHPAdd=0} | P[1/1]{MaxParryAdd=0}"
	if !strings.HasPrefix(text, want+" | ") {
		t.Fatalf("复位帧序:\n got: %s\nwant 前缀: %s", text, want)
	}
	// 收尾是当前血蓝：夹具是白板，去掉经脉加成后推导上限为 0——生存态上限只在
	// 推导值 > 0 时才改（vitalsync.go），沿用复位前的 157（StaAdd 11×7 ＋ MaxHPAdd
	// 80），当前血保留 24（15%）。
	if tail := text[len(want)+3:]; tail != vitalsText(15, 24, 100, 55) {
		t.Fatalf("收尾当前血蓝 = %q, want %s", tail, vitalsText(15, 24, 100, 55))
	}

	// 存档＝建号态：十六脉官服行原样（不与 GuideMeridians 共用底层数组）、
	// JingMaiState 只剩日切写进的日期；会话态清零、实力钉住解除。
	if len(st.JingMai) != len(rolestate.GuideMeridians) || &st.JingMai[0] == &rolestate.GuideMeridians[0] {
		t.Fatalf("行集 = %d 条 / 共用底层数组 %v", len(st.JingMai), &st.JingMai[0] == &rolestate.GuideMeridians[0])
	}
	for i := range st.JingMai {
		if st.JingMai[i] != rolestate.GuideMeridians[i] {
			t.Fatalf("行 %d = %+v, want %+v", i+1, st.JingMai[i], rolestate.GuideMeridians[i])
		}
	}
	if want := (rolestate.JingMaiState{ZhenQiDay: time.Now().Format("2006-01-02")}); !reflect.DeepEqual(*js, want) {
		t.Fatalf("JingMaiState = %+v, want %+v", *js, want)
	}
	if pl.jingMai.credit != 0 || pl.jingMai.cappedNoted || pl.jingMai.powerPinned {
		t.Fatalf("会话态没收清: credit=%v cappedNoted=%v powerPinned=%v", pl.jingMai.credit, pl.jingMai.cappedNoted, pl.jingMai.powerPinned)
	}
	if got := jingMaiGM(t, s, pl, "info"); !strings.Contains(got, "cur= active=[]/3 totalLevel=16 zhenqi=today 0/100000 last 100000 extra 0 bank 0 xuewei=0 tonics=0 wuji=0/0 bonus=") {
		t.Fatalf("复位后 info = %q", got)
	}

	// 重复复位：行集没变、没有记录与穴位 → 只推八件套。
	jingMaiGM(t, s, pl, "reset")
	if text := strings.Join(jmResetText(t, f.take()), " | "); text != resetProps {
		t.Fatalf("重复复位帧序 = %q, want %q", text, resetProps)
	}

	// 十六脉前缀的原地路径：第 2 条修到 9 周天带进度、末尾多一条 GM 开的（总等级
	// 15＋9＋1＝25）→ 行 2 预清＋登录形整行（Level=1、MaxLevel=180、进度列省）、
	// 行 17 删；没有记录 / 穴位 / 加成，其余只有八件套。
	dirty := append([]rolestate.Meridian(nil), rolestate.GuideMeridians...)
	dirty[1] = rolestate.Meridian{ConfigID: "jm_zuyangming", VarPropNo: 111009, StaticData: 11, Level: 9, Fill: 55, Total: 108100, Quality: 6, WuXing: 5}
	dirty = append(dirty, rolestate.Meridian{ConfigID: "jm_a", StaticData: 1, VarPropNo: 101001, Level: 1, Total: 100})
	st.JingMai = dirty
	got = jingMaiGM(t, s, pl, "reset")
	if !strings.Contains(got, "经脉 17→16 条、总等级 25→16、穴位 0→0、激活 0→0、珍宝记录 0→0、武技点 0→0；") {
		t.Fatalf("原地路径回执 = %q", got)
	}
	if text := strings.Join(jmResetText(t, f.take()), " | "); text != "del45/2 | row45/2 | del45/17 | "+resetProps {
		t.Fatalf("原地路径帧序 = %q", text)
	}
}
