// offlineavatar_test.go 离线化身 M3/M4：选活落位、建档广播、站位循环、
// 单向互见、接管 flush、延时激活。
package fssoloworld

import (
	"bytes"
	"encoding/binary"
	"strings"
	"testing"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/offlinedata"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

// newShadow 化身构造（绕过 store 查档——建档与循环不依赖回执路径）。
func newShadow(t *testing.T, s *Server, name string) *Player {
	t.Helper()
	state, err := rolestate.BuildRoleState(rolestate.DefaultBook, 1, "", 0)
	if err != nil {
		t.Fatalf("build role state: %v", err)
	}
	state.Resource = "born04"
	state.Scene = `ini\scene\scene_born04`
	state.Offline = &rolestate.OfflineState{CycleStartUnix: time.Now().Unix()}
	shadow := &Player{
		Conn1: offlineSynthClientBase + 9000, Conn2: 0,
		Account: "acc", Name: name, State: PlShadow,
		roleState: state, haveRoleState: true,
	}
	return shadow
}

// putWatcher 场景里放一个在线观看者（presence.scene 直接构造）。
func putWatcher(t *testing.T, s *Server, conn uint32, scene string) *Player {
	t.Helper()
	pl := newTaskTestPlayer(t, conn)
	s.players.mu.Lock()
	s.players.byKey[persistKey(conn, 1)] = pl
	s.players.order = append(s.players.order, pl)
	s.players.mu.Unlock()
	t.Cleanup(func() { s.players.RemovePlayer(conn, 1) })
	pl.npcMu.Lock()
	pl.npcScene = scene
	pl.npcMu.Unlock()
	presenceMu.Lock()
	pl.presence.scene = scene
	presenceMu.Unlock()
	return pl
}

func TestShadowArmAndBroadcast(t *testing.T) {
	s := newNpcTestServer(t)
	if s.offlineCatalogOf() == nil {
		t.Fatal("离线目录缺席")
	}
	shadow := newShadow(t, s, "影子一号")
	if !s.shadowArmJob(shadow) {
		t.Fatal("born04 应可选活")
	}
	s.offline.shadows[shadow.Name] = shadow
	t.Cleanup(func() { delete(s.offline.shadows, shadow.Name) })
	off := shadow.roleState.Offline
	if off.JobID != "LX_001_001" {
		t.Fatalf("唯一可开打工 = %s", off.JobID)
	}
	shadow.npcMu.Lock()
	scene := shadow.npcScene
	shadow.npcMu.Unlock()
	if scene != "born04" || len(shadow.offlineSh.stations) != 6 {
		t.Fatalf("scene=%s 站位数=%d", scene, len(shadow.offlineSh.stations))
	}
	if shadow.roleState.Position[0] < 429.8 || shadow.roleState.Position[0] > 429.9 {
		t.Fatalf("落位 = %v", shadow.roleState.Position)
	}
	// 在场观看者收到 0x28 建档帧，含打工号与 LogicState=106（offline_util 判据）。
	watcher := putWatcher(t, s, 210, "born04")
	sink := &guideSink{}
	prev := clientSendObserver
	clientSendObserver = sink.add
	t.Cleanup(func() { clientSendObserver = prev })
	s.shadowCollectWatchers(shadow)
	s.shadowBroadcastBuild(shadow)
	var build []byte
	for _, f := range sink.framesOf(t) {
		if f[0] == 0x28 {
			build = f
			break
		}
	}
	if build == nil {
		t.Fatal("观看者未收到 0x28 建档帧")
	}
	if !bytes.Contains(build, []byte("LX_001_001")) {
		t.Fatal("建档帧应含打工号")
	}
	if _, ok := shadow.offlineSh.watchers[presenceKey(watcher)]; !ok {
		t.Fatal("观看者应登记")
	}
	// 化身不进 WorldPlayers（修炼 tick 碰不到）：按名查不到、快照无它。
	if p := s.players.FindByName("影子一号"); p != nil {
		t.Fatal("化身不应进 WorldPlayers")
	}
	// 后进场的玩家也收到建档（offlineShadowsEnter）。
	late := putWatcher(t, s, 211, "born04")
	sink2 := &guideSink{}
	clientSendObserver = sink2.add
	s.offlineShadowsEnter(late)
	saw := false
	for _, f := range sink2.framesOf(t) {
		if f[0] == 0x28 && bytes.Contains(f, []byte("LX_001_001")) {
			saw = true
		}
	}
	if !saw {
		t.Fatal("后进场玩家应收到化身建档帧")
	}
	// 异场景玩家收不到。
	other := putWatcher(t, s, 212, "city01")
	sink3 := &guideSink{}
	clientSendObserver = sink3.add
	s.offlineShadowsEnter(other)
	for _, f := range sink3.framesOf(t) {
		if f[0] == 0x28 {
			t.Fatal("异场景玩家不应收到化身建档帧")
		}
	}
}

func TestShadowTickStationLoop(t *testing.T) {
	s := newNpcTestServer(t)
	shadow := newShadow(t, s, "影子二号")
	if !s.shadowArmJob(shadow) {
		t.Fatal("选活失败")
	}
	putWatcher(t, s, 220, "born04")
	sink := &guideSink{}
	prev := clientSendObserver
	clientSendObserver = sink.add
	t.Cleanup(func() { clientSendObserver = prev })
	s.shadowCollectWatchers(shadow)
	s.shadowBroadcastBuild(shadow)
	sink.reset()

	start := time.Now()
	sh := shadow.offlineSh
	// 停留 20 秒到点 → 行走（0x21）。
	s.shadowTick(shadow, start.Add(21*time.Second))
	if !sh.walking {
		t.Fatal("停留到点应转行走")
	}
	sawWalk := false
	for _, f := range sink.framesOf(t) {
		if f[0] == 0x21 {
			sawWalk = true
		}
	}
	if !sawWalk {
		t.Fatal("行走应广播 0x21")
	}
	// 到达时刻 → 停帧 + 动作帧（0x10 State=offact147）。
	arrive := sh.nextAt.Add(time.Second)
	s.shadowTick(shadow, arrive)
	if sh.walking {
		t.Fatal("到达应转停留")
	}
	sawStop, sawAction := false, false
	for _, f := range sink.framesOf(t) {
		if f[0] == 0x21 {
			sawStop = true
		}
		if f[0] == 0x10 && bytes.Contains(f, []byte("offact147")) {
			sawAction = true
		}
	}
	if !sawStop || !sawAction {
		t.Fatalf("到达应停帧+动作: stop=%v action=%v", sawStop, sawAction)
	}
	// 站位游标推进且写回存档位。
	if sh.idx != 1 || shadow.roleState.Offline.StationIdx != 1 {
		t.Fatalf("游标 = %d/%d", sh.idx, shadow.roleState.Offline.StationIdx)
	}
	// 奖励点：5 分钟步进。
	off := shadow.roleState.Offline
	off.PointAt = start.Add(-offlinePointStep).Unix()
	s.shadowAccrue(shadow, off, start.Add(time.Second))
	if off.Points == 0 {
		t.Fatal("奖励点应累积")
	}
}

func TestOfflineScheduleActivateAndTakeover(t *testing.T) {
	s, pl, _ := newOfflineTestPlayer(t, 230, "born04")
	pl.Name = "下线人甲"
	s.playerLeave(pl)
	if len(s.offline.queue) != 1 {
		t.Fatalf("延时队列 = %d", len(s.offline.queue))
	}
	// 发不出去（测试 inner 缺席）不留 pending。
	s.offlineActivate("下线人甲")
	if len(s.offline.pending) != 0 {
		t.Fatalf("发送失败应清理 pending: %d", len(s.offline.pending))
	}
	// 直接构造回执：化身登场。
	rst1, err := rolestate.MarshalRoleState(pl.roleState)
	if err != nil {
		t.Fatal(err)
	}
	rest := makeStoreReply(t, rst1, "acc01")
	id := offlineSynthClientBase + offlineMailCounter.Add(1)
	s.offline.pending[id] = &offlineAct{name: "下线人甲"}
	putWatcher(t, s, 231, "born04")
	s.offlineSpawn(id, rest)
	if _, ok := s.offline.shadows["下线人甲"]; !ok {
		t.Fatal("化身应登场")
	}
	// 接管：flush 存档（observer 抓到 0x04 载荷）＋拆对象。
	saved := make(chan []byte, 1)
	prevObs := roleSaveObserver
	roleSaveObserver = func(payload []byte) { saved <- payload }
	t.Cleanup(func() { roleSaveObserver = prevObs })
	s.offlineTakeover("下线人甲")
	select {
	case payload := <-saved:
		// 角色名在载荷里是宽串；断 RST1 JSON 带化身写过的离线档。
		if !bytes.Contains(payload, []byte(`"jobId":"LX_001_001"`)) {
			t.Fatal("存档载荷应带离线档（jobId）")
		}
	case <-time.After(time.Second):
		t.Fatal("接管应 flush 化身存档")
	}
	if _, ok := s.offline.shadows["下线人甲"]; ok {
		t.Fatal("接管后化身应下场")
	}
}

func TestOfflineSpawnRejectsOnline(t *testing.T) {
	s, pl, _ := newOfflineTestPlayer(t, 232, "born04")
	s.players.SetupPlayerName(pl.Conn1, 1, "在线人乙")
	pl.Name = "在线人乙"
	rst1, _ := rolestate.MarshalRoleState(pl.roleState)
	id := offlineSynthClientBase + offlineMailCounter.Add(1)
	s.offline.pending[id] = &offlineAct{name: "在线人乙"}
	s.offlineSpawn(id, makeStoreReply(t, rst1, "acc02"))
	if len(s.offline.shadows) != 0 {
		t.Fatal("已在线的玩家不应建化身")
	}
}

// makeStoreReply 构造 0x02 回执尾段：宽串 para + RST1 + ACC1（storeLoadEnter
// 的 parseRST1/parseACC1 扫描布局）。
func makeStoreReply(t *testing.T, rst1, account string) []byte {
	t.Helper()
	var buf bytes.Buffer
	// para 宽串（UTF-16LE + NUL）——parseRST1 从偏移扫描，占位即可。
	buf.Write([]byte{0, 0})
	magic := uint32(0x31545352) // 'RST1'
	var head [8]byte
	binary.LittleEndian.PutUint32(head[0:], magic)
	binary.LittleEndian.PutUint32(head[4:], uint32(len(rst1)))
	buf.Write(head[:])
	buf.WriteString(rst1)
	var ahead [8]byte
	binary.LittleEndian.PutUint32(ahead[0:], 0x31434341) // 'ACC1'
	binary.LittleEndian.PutUint32(ahead[4:], uint32(len(account)))
	buf.Write(ahead[:])
	buf.WriteString(account)
	return buf.Bytes()
}

func TestOfflineTickDelayRespected(t *testing.T) {
	s, pl, _ := newOfflineTestPlayer(t, 233, "born04")
	pl.Name = "延时人丙"
	s.playerLeave(pl)
	now := time.Now()
	s.offlineTick(now) // 未到延时：不激活
	if len(s.offline.pending) != 0 || len(s.offline.shadows) != 0 {
		t.Fatal("延时未到不应激活")
	}
	if len(s.offline.queue) != 1 {
		t.Fatal("队列项不应被消费")
	}
	_ = strings.TrimSpace("")
}

// TestOfflineRNGPickBounded 崩溃回归（2026-12-07 线上 shadowArmJob
// index out of range [-15]）：offlineRNG 返回 uint64，高位置位时先 int() 再 %
// 会得到负下标。修前约半数种子越界，2000 个种子必现。
func TestOfflineRNGPickBounded(t *testing.T) {
	pool := []string{"job_a", "job_b", "job_c", "job_d", "job_e", "job_f", "job_g", "job_h",
		"job_i", "job_j", "job_k", "job_l", "job_m", "job_n", "job_o", "job_p", "job_q"}
	for seed := int64(0); seed < 2000; seed++ {
		if idx := offlineRNGPick(pool, len(pool), seed); idx < 0 || idx >= len(pool) {
			t.Fatalf("offlineRNGPick seed=%d idx=%d 越界", seed, idx)
		}
	}
	jobs := make([]offlinedata.Job, len(pool))
	for i, id := range pool {
		jobs[i] = offlinedata.Job{ID: id}
	}
	for seed := int64(0); seed < 2000; seed++ {
		if idx := offlineRNGIndex(jobs, len(jobs), seed); idx < 0 || idx >= len(jobs) {
			t.Fatalf("offlineRNGIndex seed=%d idx=%d 越界", seed, idx)
		}
	}
	if idx := offlineRNGPick(pool, 0, 1); idx != 0 {
		t.Fatalf("n=0 应回 0，得到 %d", idx)
	}
}
