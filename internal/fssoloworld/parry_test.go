package fssoloworld

// msg54 手动格挡双方言测试（参考端 820f79a 真机定版语义 + 2026-11-23
// 官方女号抓包 197 条全量复核）：0/1 直判（0=按下）；官服族令牌上报
//（基调=首条、按压=基调+K、长按重发零帧、轮换异值采纳）；
// 无变迁零帧；应答=官服七帧簇——按压与松开同一形态、不分战斗与否
//（2026-12-03 复核 资料\战斗 15 份抓包 + 2026-11-24 非战斗连按），全程不碰
// LogicState（旧撑持帧致「格挡瞬时进入战斗状态」）。

import (
	"encoding/binary"
	"fmt"
	"math"
	"strconv"
	"strings"
	"testing"

	"github.com/lizhanyin/9yin-server-go/internal/attrspace"
	"github.com/lizhanyin/9yin-server-go/internal/clientdata"
	"github.com/lizhanyin/9yin-server-go/internal/entergen"
)

func newParryTestServer(t *testing.T) (*Server, *Player, *[][]byte) {
	t.Helper()
	s := newNpcTestServer(t)
	pl := &Player{Conn1: 9, State: PlOnline}
	var frames [][]byte
	prev := clientSendObserver
	clientSendObserver = func(pl *Player, frame []byte) { frames = append(frames, frame) }
	t.Cleanup(func() { clientSendObserver = prev })
	return s, pl, &frames
}

func sendM54(s *Server, pl *Player, tag byte, value int64) {
	v := entergen.CustomInboundValue{Type: tag}
	if tag == 2 {
		v.Int32 = int32(value)
	} else {
		v.Int64 = value
	}
	s.handleParryState(pl, entergen.CustomInbound{Opcode: 0x0A, Values: []entergen.CustomInboundValue{
		{Type: 2, Int32: clientCustomParryState}, v,
	}})
}

// parryText 格挡应答簇 → 逐帧一项：「属性名=值」（i32 十进制、f32 三位小数、
// 串原样；槽串的对象号抹成 …）或「m169(挂|撤)」。混进别的帧即失败。
func parryText(t *testing.T, frames [][]byte) []string {
	t.Helper()
	add := append([]byte{0x02, 0x00, 0x00, 0x00, 0x00, 0x06, 0x0c, 0x00, 0x00, 0x00}, parryBuffName...)
	remove := append([]byte{0x02, 0x01, 0x00, 0x00, 0x00, 0x06, 0x0c, 0x00, 0x00, 0x00}, parryBuffName...)
	out := make([]string, 0, len(frames))
	for _, frame := range frames {
		one := [][]byte{frame}
		switch {
		case hasPropIdx(frame):
			idx := int(binary.LittleEndian.Uint16(frame[12:]))
			entry, ok := clientdata.PropertyByIndex(idx)
			if !ok || len(frame) < 18 {
				t.Fatalf("格挡簇属性帧解不出: % x", frame)
			}
			var value string
			switch entry.Type {
			case clientdata.WireInt32:
				value = strconv.FormatInt(int64(int32(binary.LittleEndian.Uint32(frame[14:]))), 10)
			case clientdata.WireFloat32:
				value = fmt.Sprintf("%.3f", math.Float32frombits(binary.LittleEndian.Uint32(frame[14:])))
			case clientdata.WireString:
				n := int(binary.LittleEndian.Uint32(frame[14:]))
				if n < 1 || 18+n-1 > len(frame) {
					t.Fatalf("槽串长度越界 n=%d: % x", n, frame)
				}
				value = string(frame[18 : 18+n-1])
				if strings.HasPrefix(value, "11CE,") {
					value = "11CE,…"
				}
			default:
				t.Fatalf("格挡簇属性 %s 的线型 %d 没处理: % x", entry.Name, entry.Type, frame)
			}
			out = append(out, entry.Name+"="+value)
		case frame[0] == 0x1E && frameContains(one, add):
			out = append(out, "m169(挂)")
		case frame[0] == 0x1E && frameContains(one, remove):
			out = append(out, "m169(撤)")
		default:
			t.Fatalf("格挡应答簇混入别的帧: % x", frame)
		}
	}
	return out
}

// assertParryCluster 清空捕获后执行 step，断言发出的帧逐项等于 want。
func assertParryCluster(t *testing.T, frames *[][]byte, step func(), want ...string) {
	t.Helper()
	*frames = nil
	step()
	if got := strings.Join(parryText(t, *frames), " "); got != strings.Join(want, " ") {
		t.Fatalf("应答簇 =\n  %s\nwant\n  %s", got, strings.Join(want, " "))
	}
}

// 官服族状态上报（我方 B 线登录的真机形态）：恒 1=基调闲时上报零帧；
// 按压=基调+K（官服女号抓包六纪元同差 0x11D5DA29）。
func TestParryStateReportBaseline(t *testing.T) {
	s, pl, frames := newParryTestServer(t)
	sendM54(s, pl, 3, 1)
	sendM54(s, pl, 3, 1)
	sendM54(s, pl, 3, 1)
	if len(*frames) != 0 {
		t.Fatalf("基调上报应零帧（回帧自激成洪流），实发 %d 帧", len(*frames))
	}
	if pl.parrying {
		t.Error("基调上报不应进入格挡态")
	}
	// 按压 = 基调+K：官服七帧簇。
	sendM54(s, pl, 3, 1+parryTokenDelta)
	if len(*frames) != 7 {
		t.Fatalf("按下应发 7 帧簇，实发 %d", len(*frames))
	}
	if !hasPropIdx((*frames)[0]) {
		t.Fatalf("簇首应 MoveSpeed 0x10: % x", (*frames)[0])
	}
	if !pl.parrying {
		t.Error("按下后应进入格挡态")
	}
	// 长按重发按压令牌（官服抓包 E3 纪元 11s 长按 9 连发）：零帧。
	sendM54(s, pl, 3, 1+parryTokenDelta)
	if len(*frames) != 7 || !pl.parrying {
		t.Fatalf("长按重发应零帧: frames=%d parrying=%t", len(*frames), pl.parrying)
	}
	// 回基调 = 松开：再发 7 帧簇；松开重发零帧。
	sendM54(s, pl, 3, 1)
	if len(*frames) != 14 {
		t.Fatalf("松开应再发 7 帧，实发 %d 帧", len(*frames))
	}
	if pl.parrying {
		t.Error("松开后应退出格挡态")
	}
	sendM54(s, pl, 3, 1)
	if len(*frames) != 14 {
		t.Fatalf("松开重发应零帧，实发 %d 帧", len(*frames))
	}
	// 官服按压簇不含 LogicState：撑持帧会让客户端瞬时进入战斗
	// 状态（2026-11-24 真机），按下/松开全程不得下发该属性。
	logic := uint16(clientdata.MustPlayerProperty("LogicState").Index)
	for _, frame := range *frames {
		for _, idx := range framePropIndexes(frame) {
			if idx == logic {
				t.Fatalf("格挡应答不得带 LogicState: % x", frame)
			}
		}
	}
}

// fork 二值方言兼容：值域 {0,1} 直判（0=按下），与基调锁存值无关。
func TestParryBinaryDialect(t *testing.T) {
	s, pl, frames := newParryTestServer(t)
	sendM54(s, pl, 2, 1) // 基线采集（闲时）
	sendM54(s, pl, 2, 0) // 0=按下（异值）
	if !pl.parrying || len(*frames) != 7 {
		t.Fatalf("0=按下应受理: parrying=%t frames=%d", pl.parrying, len(*frames))
	}
	sendM54(s, pl, 2, 1) // 回基调=松开
	if pl.parrying || len(*frames) != 14 {
		t.Fatalf("回基调应松开: parrying=%t frames=%d", pl.parrying, len(*frames))
	}
	sendM54(s, pl, 2, 1) // 重复基调：零帧
	if len(*frames) != 14 {
		t.Fatalf("重复基调应零帧，实发 %d 帧", len(*frames))
	}
	// 基调先锁 0 的反判防护：首报即 0（按下态上报）按二值方言直判按下。
	s2, pl2, frames2 := newParryTestServer(t)
	sendM54(s2, pl2, 2, 0) // 首报 0：锚定空闲 1、直判按下（7 帧簇）
	if !pl2.parrying || len(*frames2) != 7 {
		t.Fatalf("首报 0 应判按下: parrying=%t frames=%d", pl2.parrying, len(*frames2))
	}
	sendM54(s2, pl2, 2, 0) // 仍 0：无变迁零帧
	if !pl2.parrying || len(*frames2) != 7 {
		t.Fatalf("持续按下应零帧: parrying=%t frames=%d", pl2.parrying, len(*frames2))
	}
	sendM54(s2, pl2, 2, 1) // 1=松开
	if pl2.parrying || len(*frames2) != 14 {
		t.Fatalf("1 应松开: parrying=%t frames=%d", pl2.parrying, len(*frames2))
	}
}

// 官服族基调轮换（2026-11-23 官方女号抓包：令牌按副本切景轮换、14 分钟
// 8 纪元）：既非基调也非基调+K 的异值=新纪元基调，采纳零帧并复位；
// 新纪元按压=新基调+K。
func TestParryBaselineRotation(t *testing.T) {
	s, pl, frames := newParryTestServer(t)
	sendM54(s, pl, 3, 1)          // 纪元 A 基调采集
	sendM54(s, pl, 3, 5226499786) // 切景轮换：异值非 K 形 → 采纳，零帧
	if pl.parrying || len(*frames) != 0 {
		t.Fatalf("轮换异值应采纳零帧: parrying=%t frames=%d", pl.parrying, len(*frames))
	}
	if pl.parryBaseline != 5226499786 {
		t.Fatalf("基调应更新为 5226499786，实为 %d", pl.parryBaseline)
	}
	sendM54(s, pl, 3, 5226499786) // 新基调心跳：零帧
	if len(*frames) != 0 {
		t.Fatalf("新基调心跳应零帧，实发 %d 帧", len(*frames))
	}
	// 新纪元按压（基调+0x11D5DA29）→ 长按重发零帧 → 松开回新基调。
	sendM54(s, pl, 3, 5525727475)
	if !pl.parrying || len(*frames) != 7 {
		t.Fatalf("新纪元按压应受理: parrying=%t frames=%d", pl.parrying, len(*frames))
	}
	sendM54(s, pl, 3, 5525727475) // 长按重发：零帧
	if len(*frames) != 7 {
		t.Fatalf("长按重发应零帧，实发 %d 帧", len(*frames))
	}
	sendM54(s, pl, 3, 5226499786)
	if pl.parrying || len(*frames) != 14 {
		t.Fatalf("回新基调应松开: parrying=%t frames=%d", pl.parrying, len(*frames))
	}
	// 轮换发生在格挡中：新基调采纳并复位（推松开帧）。
	sendM54(s, pl, 3, 5525727475) // 再按压（新基调+K）
	if !pl.parrying || len(*frames) != 21 {
		t.Fatalf("再按压应受理: parrying=%t frames=%d", pl.parrying, len(*frames))
	}
	sendM54(s, pl, 3, 4667437540) // 持按中切景轮换：采纳 + 复位
	if pl.parrying || len(*frames) != 28 {
		t.Fatalf("持按轮换应采纳并复位: parrying=%t frames=%d", pl.parrying, len(*frames))
	}
}

func hasPropIdx(frame []byte) bool { return len(frame) >= 14 && frame[0] == 0x10 }

// framePropIndexes 0x10 属性帧的属性号列表（[idx u16][值]…，值宽按
// 官方属性表线型走）。
func framePropIndexes(frame []byte) []uint16 {
	if !hasPropIdx(frame) {
		return nil
	}
	count := int(binary.LittleEndian.Uint16(frame[10:]))
	body := frame[12:]
	var out []uint16
	for i := 0; i < count; i++ {
		if len(body) < 2 {
			break
		}
		idx := int(binary.LittleEndian.Uint16(body))
		entry, ok := clientdata.PropertyByIndex(idx)
		if !ok {
			break
		}
		out = append(out, uint16(idx))
		var width int
		switch entry.Type {
		case clientdata.WireByte:
			width = 1
		case clientdata.WireWord:
			width = 2
		case clientdata.WireInt32, clientdata.WireFloat32:
			width = 4
		case clientdata.WireInt64, clientdata.WireObject:
			width = 8
		default:
			return out // 串型值宽不固定，格挡应答帧用不到
		}
		body = body[2+width:]
	}
	return out
}

func TestParryValueTotalFallback(t *testing.T) {
	s, pl, _ := newParryTestServer(t)
	if got := s.parryValueTotal(pl); got != 72 {
		t.Fatalf("无存档回退招架值 = %d, want 72", got)
	}
	_ = binary.LittleEndian
}

// 新号面板（RunSpeed 3.9、RunSpeedAdd 0、ParryUpSpeedAdd 0）下的官服簇：槽 1/2 是
// 写死串（6747 / 1E37），格挡 buff 落第一个空闲槽 3。
const (
	parryPressCombat = "MoveSpeed=1.170 RunSpeedAdd=-2.730 InParry=1 ParryUpSpeedAdd=-1 BufferInfo3=11CE,… m169(挂) InManualParry=1"
	parryPressIdle   = "MoveSpeed=1.170 RunSpeedAdd=-2.730 InParry=1 ParryUpSpeedAdd=-3 BufferInfo3=11CE,… m169(挂) InManualParry=1"
	parryRelease     = "m169(撤) BufferInfo3= InParry=0 MoveSpeed=3.900 RunSpeedAdd=0.000 ParryUpSpeedAdd=0 InManualParry=0"
)

// TestParryCombatCluster 战斗上下文官服簇序（资料\战斗 各包 LogicState=1 的按压、
// 2026-11-24 抓包 20:55 的松开）：按压 = MoveSpeed → RunSpeedAdd → InParry →
// ParryUpSpeedAdd（战斗档）→ BufferInfoN 槽串 → m169(0,"BuffInParry") →
// InManualParry；松开 = m169(1) 簇首 → BufferInfoN 清空 → InParry=0 → MoveSpeed →
// RunSpeedAdd → ParryUpSpeedAdd → InManualParry=0。
func TestParryCombatCluster(t *testing.T) {
	s, pl, frames := newParryTestServer(t)
	pl.Name = "格挡侠"
	// 战斗上下文：live.ready + logicFighting；格挡值给正数——≤ 0 进不了格挡（parryvalue.go）。
	setParryLive(pl, logicFighting, 67)
	sendM54(s, pl, 3, 1) // 基调采集（零帧）
	assertParryCluster(t, frames, func() { sendM54(s, pl, 3, 1+parryTokenDelta) }, parryPressCombat)
	// m169 的名字对 = 角色名；槽串登记在战斗态的槽表上。
	m169 := (*frames)[5]
	if !frameContains([][]byte{m169}, []byte("格挡侠")) {
		t.Fatalf("m169 挂帧应带角色名: % x", m169)
	}
	if !frameContains([][]byte{(*frames)[4]}, []byte("11CE,")) {
		t.Fatalf("槽串帧应携 11CE 前缀: % x", (*frames)[4])
	}
	if slot, _ := pl.combat.buffSlots[3]; slot != parryBuffName || pl.parrySlot != 3 {
		t.Fatalf("架中应占槽 3: buffSlots=%v parrySlot=%d", pl.combat.buffSlots, pl.parrySlot)
	}
	assertParryCluster(t, frames, func() { sendM54(s, pl, 3, 1) }, parryRelease)
	if _, taken := pl.combat.buffSlots[3]; taken || pl.parrySlot != 0 {
		t.Fatalf("松开应释放槽 3: buffSlots=%v parrySlot=%d", pl.combat.buffSlots, pl.parrySlot)
	}
}

// TestParryNonCombatCluster 非战斗官服簇序（2026-11-24 抓包 20:55:18–22 连按 7 次、
// LogicState 全程 0）：与战斗簇同一形态，只差 ParryUpSpeedAdd 走非战斗档 −3。
// 旧「非战斗四帧、无减速族无槽串」是对那份抓包的误读；3c79507 的「只置
// InManualParry」更曾致勾选后按压不举架（真机 58845 会话）。
func TestParryNonCombatCluster(t *testing.T) {
	s, pl, frames := newParryTestServer(t)
	sendM54(s, pl, 3, 1) // 基调采集（零帧）
	assertParryCluster(t, frames, func() { sendM54(s, pl, 3, 1+parryTokenDelta) }, parryPressIdle)
	assertParryCluster(t, frames, func() { sendM54(s, pl, 3, 1) }, parryRelease)
}

// TestParryReleaseAfterLeavingCombat 战斗中按下、脱战之后才松开（2026-12-03 真机会话
// 55887：s2c #3635 战斗七帧按下、持架 9 秒、LogicState 已变 2，#3914 松开只回了四帧
// ——MoveSpeed=1.17 / RunSpeedAdd=-2.73 / BufferInfo 的格挡槽串留在客户端，格挡态就此
// 永久保留）：松开簇必须与按下簇逐项对称，与松开那一刻的战斗状态无关。
func TestParryReleaseAfterLeavingCombat(t *testing.T) {
	s, pl, frames := newParryTestServer(t)
	setParryLive(pl, logicFighting, 72)
	sendM54(s, pl, 2, 1) // 基线采集（闲时）
	assertParryCluster(t, frames, func() { sendM54(s, pl, 2, 0) }, parryPressCombat)

	// 脱战：警戒态（LogicState=2）松开。
	setParryLive(pl, logicWarning, 72)
	assertParryCluster(t, frames, func() { sendM54(s, pl, 2, 1) }, parryRelease)

	// 非战斗按下 → 进战斗后松开：同样对称。
	assertParryCluster(t, frames, func() { sendM54(s, pl, 2, 0) }, parryPressIdle)
	setParryLive(pl, logicFighting, 72)
	assertParryCluster(t, frames, func() { sendM54(s, pl, 2, 1) }, parryRelease)

	// 回常态（LogicState=0）再按一次、松一次：槽重新分配、帧形不变。
	setParryLive(pl, logicNormal, 72)
	assertParryCluster(t, frames, func() { sendM54(s, pl, 2, 0) }, parryPressIdle)
	assertParryCluster(t, frames, func() { sendM54(s, pl, 2, 1) }, parryRelease)
}

// TestParryBuffSlotSkipsTaken 格挡 buff 落第一个空闲槽、松开只清自己的槽：槽 3 被别的
// buff 占着时落 4（官服 格挡.pcapng：槽 1/2/3 已占，格挡 buff 落 BufferInfo4）。
func TestParryBuffSlotSkipsTaken(t *testing.T) {
	s, pl, frames := newParryTestServer(t)
	st := &pl.combat
	st.mu.Lock()
	st.buffSlots = map[int]string{3: "buf_x"}
	st.mu.Unlock()
	assertParryCluster(t, frames, func() { sendM54(s, pl, 2, 0) },
		"MoveSpeed=1.170", "RunSpeedAdd=-2.730", "InParry=1", "ParryUpSpeedAdd=-3", "BufferInfo4=11CE,…",
		"m169(挂)", "InManualParry=1")
	assertParryCluster(t, frames, func() { sendM54(s, pl, 2, 1) },
		"m169(撤)", "BufferInfo4=", "InParry=0", "MoveSpeed=3.900", "RunSpeedAdd=0.000",
		"ParryUpSpeedAdd=0", "InManualParry=0")
	st.mu.Lock()
	defer st.mu.Unlock()
	if st.buffSlots[3] != "buf_x" || len(st.buffSlots) != 1 {
		t.Fatalf("松开只该释放槽 4: %v", st.buffSlots)
	}
}

// TestParryValuesFollowPanel 带加成的号按面板现值加减、松开回现值（官服 资料\战斗：
// 4.5/0.6/10 → 1.77/−2.13/−93 → 4.5/0.6/10；新号 3.9/0/0 → 1.17/−2.73/−3）。
// ParryUpSpeedAdd 的档差沿用新号两档（战斗 −1 / 非战斗 −3）。
func TestParryValuesFollowPanel(t *testing.T) {
	s, pl, _ := newParryTestServer(t)
	snap := attrspace.Compute(func(visit func(string, float64)) { visit("RunSpeed", 3.9) }, nil,
		attrspace.NewFuncSource(attrspace.SourceID{Kind: attrspace.KindBuff, Key: "speed"},
			func(out *attrspace.Mutations) {
				out.AddNamed("RunSpeedAdd", 0.6)
				out.AddNamed("ParryUpSpeedAdd", 10)
			}))
	pressMove, pressAdd := parrySpeeds(snap, true)
	idleMove, idleAdd := parrySpeeds(snap, false)
	if got := fmt.Sprintf("%.2f %.2f", pressMove, pressAdd); got != "1.77 -2.13" {
		t.Errorf("按压速度 = %s, want 1.77 -2.13", got)
	}
	if got := fmt.Sprintf("%.2f %.2f", idleMove, idleAdd); got != "4.50 0.60" {
		t.Errorf("松开速度 = %s, want 4.50 0.60", got)
	}
	setParryLive(pl, logicFighting, 72)
	if got := s.parryUpSpeedValue(pl, snap, true); got != 9 {
		t.Errorf("战斗档 ParryUpSpeedAdd = %d, want 10-1", got)
	}
	setParryLive(pl, logicNormal, 72)
	if got := s.parryUpSpeedValue(pl, snap, true); got != 7 {
		t.Errorf("非战斗档 ParryUpSpeedAdd = %d, want 10-3", got)
	}
	if got := s.parryUpSpeedValue(pl, snap, false); got != 10 {
		t.Errorf("松开 ParryUpSpeedAdd = %d, want 回面板现值 10", got)
	}
}
