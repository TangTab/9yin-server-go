// offline_test.go 离线江湖 M2：退出应答 819 → 111（裁决 A1 照官服）。
// 夹具＝仓根 testdata 的离线表节选（born04 可离线 / scene03 无站位不可离线）。
package fssoloworld

import (
	"encoding/binary"
	"testing"

	"github.com/lizhanyin/9yin-server-go/internal/entergen"
)

// newOfflineTestPlayer 可离线场景（born04＝场景 1）里的在线玩家 + 收帧池。
func newOfflineTestPlayer(t *testing.T, conn uint32, resource string) (*Server, *Player, *guideSink) {
	t.Helper()
	s := newNpcTestServer(t)
	pl := newTaskTestPlayer(t, conn)
	s.players.mu.Lock()
	s.players.byKey[persistKey(conn, 1)] = pl
	s.players.order = append(s.players.order, pl)
	s.players.mu.Unlock()
	t.Cleanup(func() { s.players.RemovePlayer(conn, 1) })
	pl.roleState.Resource = resource
	pl.roleState.Scene = `ini\scene\scene_` + resource
	pl.npcMu.Lock()
	pl.npcScene = resource
	pl.npcMu.Unlock()
	sink := &guideSink{}
	prev := clientSendObserver
	clientSendObserver = sink.add
	t.Cleanup(func() { clientSendObserver = prev })
	if s.offlineCatalogOf() == nil {
		t.Fatal("离线目录缺席（testdata 夹具未铺）")
	}
	return s, pl, sink
}

// ask819 直调处理器（事件循环上的同步路径——不构造 wire 帧）。
func ask819(s *Server, pl *Player) {
	s.handleAskOpenDaily(pl)
}

// framesOf 收帧池原始帧拷贝。
func (g *guideSink) framesOf(t *testing.T) [][]byte {
	t.Helper()
	g.mu.Lock()
	defer g.mu.Unlock()
	return append([][]byte(nil), g.frames...)
}

// customVal 测试侧的 0x1E 单值。
type customVal struct {
	kind byte
	i32  int32
	text string
}

// find111 收帧池里第一条 111 的参数（0 基含 m 号）。
func find111(t *testing.T, sink *guideSink) []customVal {
	return findOfflineCustom(t, sink, serverCustomShowOfflineDaily)
}

// findOfflineCustom 收帧池里第一条指定 m 号的参数（0 基含 m 号；与
// treasure_test 的 findCustom 不同物）。
func findOfflineCustom(t *testing.T, sink *guideSink, msgID int32) []customVal {
	t.Helper()
	for _, frame := range sink.framesOf(t) {
		values, ok := decodeCustomFrame(frame)
		if !ok || len(values) == 0 || values[0].kind != 2 || values[0].i32 != msgID {
			continue
		}
		return values
	}
	return nil
}

func TestAskOpenDailyEligible(t *testing.T) {
	s, pl, sink := newOfflineTestPlayer(t, 91, "born04")
	ask819(s, pl)
	values := find111(t, sink)
	if values == nil {
		t.Fatal("可离线场景应应答 111")
	}
	if len(values) != 13 {
		t.Fatalf("111 参数数 = %d（客户端读 12 个）", len(values))
	}
	date := values[1].i32
	if date <= 46000 {
		t.Fatalf("date = %d（应＝今天零点 TDateTime 整数，46362 一带）", date)
	}
	if values[2].i32 != 0 {
		t.Fatalf("type = %d（应 0＝显示）", values[2].i32)
	}
	idCnt := int(values[8].i32)
	if idCnt < 1 || idCnt > 4 {
		t.Fatalf("idCnt = %d（JobCnt=4、可开只有 1 份时 1..4）", idCnt)
	}
	if values[9].i32 != 1 {
		t.Fatalf("sceneID = %d（应 born04＝1）", values[9].i32)
	}
	// 候选落在离线档里，job 号非 0。
	off := pl.roleState.Offline
	if off == nil || len(off.Candidates) != idCnt {
		t.Fatalf("候选 = %+v idCnt=%d", off, idCnt)
	}
	catalog := s.offlineCatalogOf()
	for _, id := range off.Candidates {
		job, ok := catalog.Job(id)
		if !ok || job.SceneID != 1 || !catalog.Ready(job) {
			t.Fatalf("候选 %s 不是场景 1 的可开打工", id)
		}
	}
	// 周期行建立 + 332 行帧已推。
	if off.CycleStartUnix == 0 || off.CycleEndUnix <= off.CycleStartUnix {
		t.Fatalf("周期 = %d..%d", off.CycleStartUnix, off.CycleEndUnix)
	}
	saw332 := false
	for _, frame := range sink.framesOf(t) {
		if len(frame) > 12 && frame[0] == 0x11 && binary.LittleEndian.Uint16(frame[10:]) == entergen.RecordOffLineJobLog {
			saw332 = true
		}
	}
	if !saw332 {
		t.Fatal("新周期应推 332 行帧")
	}
}

func TestAskOpenDailyIneligible(t *testing.T) {
	s, pl, sink := newOfflineTestPlayer(t, 92, "scene03")
	ask819(s, pl)
	values := find111(t, sink)
	if values == nil {
		t.Fatal("不可离线也应答 111（date=0）")
	}
	if values[1].i32 != 0 {
		t.Fatalf("date = %d（应 0）", values[1].i32)
	}
	if int(values[8].i32) != 0 {
		t.Fatalf("idCnt = %d（应 0）", values[8].i32)
	}
}

func TestAskOpenDailyInClone(t *testing.T) {
	s, pl, sink := newOfflineTestPlayer(t, 93, "born04")
	pl.cloneInst = &cloneInstance{}
	ask819(s, pl)
	if values := find111(t, sink); values == nil || values[1].i32 != 0 {
		t.Fatalf("副本里应回 date=0: %v", values)
	}
}

func TestAskOpenDailyDisabled(t *testing.T) {
	t.Setenv("NINEYIN_OFFLINE", "off")
	s, pl, sink := newOfflineTestPlayer(t, 94, "born04")
	ask819(s, pl)
	if values := find111(t, sink); values == nil || values[1].i32 != 0 {
		t.Fatalf("开关关停应回 date=0: %v", values)
	}
}

func TestAskOpenDailyIdempotent(t *testing.T) {
	s, pl, sink := newOfflineTestPlayer(t, 95, "born04")
	ask819(s, pl)
	first := find111(t, sink)
	if first == nil {
		t.Fatal("首次应答缺席")
	}
	cycle := pl.roleState.Offline.CycleStartUnix
	saw332 := 0
	for _, frame := range sink.framesOf(t) {
		if len(frame) > 12 && frame[0] == 0x11 && binary.LittleEndian.Uint16(frame[10:]) == entergen.RecordOffLineJobLog {
			saw332++
		}
	}
	// 取消退出后再按（真机线路里同一会话可连发）：再应答一次，周期行不重建。
	ask819(s, pl)
	second := find111(t, sink)
	if second == nil {
		t.Fatal("第二次 819 也应应答")
	}
	if pl.roleState.Offline.CycleStartUnix != cycle {
		t.Fatal("同日重复 819 不应重建周期")
	}
	saw332After := 0
	for _, frame := range sink.framesOf(t) {
		if len(frame) > 12 && frame[0] == 0x11 && binary.LittleEndian.Uint16(frame[10:]) == entergen.RecordOffLineJobLog {
			saw332After++
		}
	}
	if saw332After != saw332 {
		t.Fatalf("332 行帧重复推: %d → %d", saw332, saw332After)
	}
}

// decodeCustomFrame 解 op 0x1E 自定义帧（测试侧；m 值在 values[0]）。
func decodeCustomFrame(frame []byte) ([]customVal, bool) {
	if len(frame) < 4 || frame[0] != 0x1E {
		return nil, false
	}
	count := int(binary.LittleEndian.Uint16(frame[1:]))
	off := 3
	out := make([]customVal, 0, count)
	for i := 0; i < count && off < len(frame); i++ {
		kind := frame[off]
		off++
		switch kind {
		case 2: // int32
			if off+4 > len(frame) {
				return nil, false
			}
			out = append(out, customVal{kind: 2, i32: int32(binary.LittleEndian.Uint32(frame[off:]))})
			off += 4
		case 3: // int64
			if off+8 > len(frame) {
				return nil, false
			}
			out = append(out, customVal{kind: 3, i32: int32(binary.LittleEndian.Uint64(frame[off:]))})
			off += 8
			case 6: // 窄串（u32 长度前缀含结尾 NUL——CustomMessageFrame 同形）
				if off+4 > len(frame) {
					return nil, false
				}
				n := int(binary.LittleEndian.Uint32(frame[off:]))
				off += 4
				if n < 1 || off+n > len(frame) {
					return nil, false
				}
				out = append(out, customVal{kind: 6, text: string(frame[off : off+n-1])})
				off += n
		default:
			return nil, false // 本用例只读 int / 串
		}
	}
	return out, true
}
