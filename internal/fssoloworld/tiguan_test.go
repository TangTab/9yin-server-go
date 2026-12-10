package fssoloworld

// tiguan_test.go 踢馆（tiguan.go；参考服自推口径）：865/6 INIT → 轮盘 → 压轮盘开打（馆主名
// 提示、怪现生成、限时行）→ 击杀记进度 → 成功出结果（拜服箱、离馆限时）→ 60 秒自动离馆；
// 结算失败 / 主动离馆 / 超时 / 10 秒兜底压轮盘 / 快递拜服 / 868；入口 NPC 菜单；GM；击杀咽喉点
// 不动尸体、出结果推到下一拍；奖励箱发不出可补发。

import (
	"bytes"
	"encoding/binary"
	"io"
	"math"
	"net"
	"strings"
	"testing"
	"time"
	"unicode/utf16"

	"github.com/lizhanyin/9yin-server-go/internal/clientdata"
	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/npcfeed"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
	"github.com/lizhanyin/9yin-server-go/internal/tiguandata"
)

// tiguanTestCatalog 合成的一座馆（ConfigID 用真数据里有的馆主 / 小怪 / 拜服箱）。
func tiguanTestCatalog() *tiguandata.Catalog {
	square := []tiguandata.BorderPoint{{X: 1195, Y: 88, Z: 645}, {X: 1205, Y: 88, Z: 645},
		{X: 1205, Y: 88, Z: 655}, {X: 1195, Y: 88, Z: 655}}
	return &tiguandata.Catalog{
		Guans: map[int]*tiguandata.Guan{1: {
			ID: 1, SceneID: 17, BossList: []string{"bosstg01001"}, ChallengeGroups: []int{1, 2},
			ChallengeConditions: map[int]int{1: 1, 2: 2}, AwardID: 1,
			TransOut: [4]float32{1165, 81, 697, 3.1},
		}},
		Awards:     map[int]*tiguandata.Award{1: {ID: 1, BaiFu: "box_tgcbjl_guj09"}},
		Conditions: map[int][]tiguandata.Condition{},
		Order:      []int{1},
		Entrances:  map[string]*tiguandata.Entrance{"tgnpc001": {ConfigID: "tgnpc001", GuanID: 1, MenuID: "menu-1", TitleID: "title-1", ChallengeID: "challenge-1", JoinID: "join-1"}},
		Exits:      map[string]*tiguandata.Exit{"tgnpc002": {ConfigID: "tgnpc002", SettleID: "settle-1", LeaveID: "leave-1"}},
		Borders:    tiguandata.Borders{1: square},
	}
}

func withTiguan(t *testing.T) *companionFixture {
	t.Helper()
	f := withCompanion(t)
	f.pl.npcVisible = map[uint32]bool{}
	f.s.tiguanCat = tiguanTestCatalog()
	f.s.tiguanCat.Conditions[1] = []tiguandata.Condition{
		{Type: 0, Identifier: "bosstg01001", Need: 1, Must: true},
		{Type: 0, Identifier: "montg01006", Need: 10},
	}
	pick := tiguanPick
	tiguanPick = func(groups []int) int { return groups[0] }
	t.Cleanup(func() { tiguanPick = pick })
	return f
}

// say 发一条整型参数的自定义消息。
func (f *companionFixture) ints(t *testing.T, id int32, args ...int32) {
	t.Helper()
	values := make([]entergen.CustomValue, 0, len(args))
	for _, a := range args {
		values = append(values, entergen.CustomInt(a))
	}
	teamSend(t, f.s, f.pl, id, values...)
}

// tiguan287 解出的 287 各帧的值序列（去掉消息号；对象值解成 obj|own<<32）：
// [4,步骤,馆,入口对象(,组)] 与 [0,结果]。
func tiguan287(t *testing.T, sent [][]byte) [][]int64 {
	t.Helper()
	var out [][]int64
	for _, msg := range entryCustomFrames(sent, 287) {
		var row []int64
		for _, v := range msg.Values[1:] {
			if v.Type == 8 {
				row = append(row, int64(binary.LittleEndian.Uint64(v.Raw[:])))
				continue
			}
			n, _ := v.ExactInt32()
			row = append(row, int64(n))
		}
		out = append(out, row)
	}
	return out
}

// tiguanProp 单属性帧里某属性的值（int32 线型；没发过 ok=false）。
func tiguanProp(sent [][]byte, index uint16) (int32, bool) {
	for _, frame := range sent {
		if len(frame) >= 18 && frame[0] == 0x10 && binary.LittleEndian.Uint16(frame[10:12]) == 1 &&
			binary.LittleEndian.Uint16(frame[12:14]) == index {
			return int32(binary.LittleEndian.Uint32(frame[14:18])), true
		}
	}
	return 0, false
}

// tiguanCaptainIs TeamCaptain 属性帧里带的是不是这个名字（宽串按 UTF-16LE 字节找）。
func tiguanCaptainIs(sent [][]byte, name string) bool {
	var want []byte
	for _, unit := range utf16.Encode([]rune(name)) {
		want = binary.LittleEndian.AppendUint16(want, unit)
	}
	for _, frame := range sent {
		if len(frame) >= 18 && frame[0] == 0x10 && binary.LittleEndian.Uint16(frame[10:12]) == 1 &&
			binary.LittleEndian.Uint16(frame[12:14]) == 353 && bytes.Contains(frame[14:], want) {
			return true
		}
	}
	return false
}

// tiguanTimer 限时表行（全局域 target=2）的加 / 删帧数。
func tiguanTimer(t *testing.T, sent [][]byte) (adds, dels, shows int) {
	t.Helper()
	idx := uint16(clientdata.MustRecordIndexByName("Time_Limit_Form_Rec"))
	for _, frame := range sent {
		if len(frame) >= 14 && frame[1] == 2 && binary.LittleEndian.Uint16(frame[10:12]) == idx {
			if frame[0] == 0x11 {
				adds++
			} else if frame[0] == 0x12 {
				dels++
			}
		}
	}
	return adds, dels, len(entryCustomFrames(sent, 250))
}

// tiguanBuilds 本局现生成的怪的建档帧数。
func tiguanBuilds(t *testing.T, sent [][]byte, f *companionFixture, ids []uint32) int {
	t.Helper()
	n := 0
	for _, id := range ids {
		spawn, ok := f.s.dynamic.spawnOf(companionScene, id)
		if !ok {
			continue
		}
		n += len(presenceBuildsOf(sent, wireIdent{objectID: id, ownerID: spawn.OwnerID}))
	}
	return n
}

func tiguanGM(t *testing.T, f *companionFixture, args ...string) string {
	t.Helper()
	client, server := net.Pipe()
	defer client.Close()
	done := make(chan string, 1)
	go func() {
		out, _ := io.ReadAll(client)
		done <- string(out)
	}()
	f.s.gmTiguanCommand(server, f.pl, "tester", append([]string{"tiguan", "tester"}, args...))
	server.Close()
	return <-done
}

// 开到打斗中（INIT → 轮盘 → 压轮盘）。
func tiguanToFight(t *testing.T, f *companionFixture) *tiguanSession {
	t.Helper()
	f.ints(t, 865, 6, 1)
	f.ints(t, 865, 4, 0)
	f.ints(t, 865, 4, 1)
	f.take()
	ss := f.pl.tiguan
	if ss == nil || ss.phase != tiguanFight {
		t.Fatalf("应已在打斗中: %+v", ss)
	}
	return ss
}

// 一局走完：INIT → 轮盘 → 开打 → 杀馆主成功 → 自动离馆。
func TestTiguanFlow(t *testing.T) {
	f := withTiguan(t)
	s, pl := f.s, f.pl
	// 865/6 馆 1：CurGuanID / TeamCaptain ＋ INIT。
	f.ints(t, 865, 6, 1)
	ss := pl.tiguan
	if ss == nil || ss.phase != tiguanReady || ss.guan.ID != 1 || ss.entrance != pl.wireIdent() {
		t.Fatalf("865/6 应开一局: %+v", ss)
	}
	sent := f.take()
	if v, ok := tiguanProp(sent, 57); !ok || v != 1 {
		t.Errorf("CurGuanID = %d ok=%v, want 1", v, ok)
	}
	if _, ok := tiguanProp(sent, 353); !ok {
		t.Error("缺 TeamCaptain 属性帧")
	}
	id := pl.wireIdent()
	if got := tiguan287(t, sent); len(got) != 1 || got[0][0] != 4 || got[0][1] != 0 || got[0][2] != 1 ||
		got[0][3] != int64(id.objectID)|int64(id.ownerID)<<32 {
		t.Errorf("INIT = %v", got)
	}
	// 865/4 0：开轮盘。
	f.ints(t, 865, 4, 0)
	if ss.phase != tiguanRoulette || ss.group != 1 {
		t.Fatalf("轮盘应开着、选中组 1: %s %d", ss.phase, ss.group)
	}
	if got := tiguan287(t, f.take()); len(got) != 1 || got[0][1] != 1 {
		t.Errorf("START = %v", got)
	}
	// 865/4 1：压轮盘 → STOP 带组号、馆主名提示、怪现生成（馆主站馆界重心 + 小怪两只）、限时行。
	f.ints(t, 865, 4, 1)
	sent = f.take()
	if ss.phase != tiguanFight || ss.timerRow != tiguanFightRow {
		t.Fatalf("应已在打斗中: %s 限时行 %q", ss.phase, ss.timerRow)
	}
	if got := tiguan287(t, sent); len(got) != 1 || got[0][1] != 2 || got[0][4] != 1 {
		t.Errorf("STOP = %v", got)
	}
	tips := entryCustomFrames(sent, 1)
	if len(tips) != 1 || tips[0].Values[1].Int32 != 2 || tips[0].Values[2].Text != "ui_tiguan_npcname_bosstg01001" {
		t.Errorf("应一条馆主名提示 m1[2,…]: %+v", tips)
	}
	if len(ss.spawns) != 3 || tiguanBuilds(t, sent, f, ss.spawns) != 3 {
		t.Fatalf("应现生成馆主 1 只 + 小怪 2 只并各发建档: %d 只 建档 %d", len(ss.spawns), tiguanBuilds(t, sent, f, ss.spawns))
	}
	boss, _ := s.dynamic.spawnOf(companionScene, ss.spawns[0])
	if boss.X != 1200 || boss.Z != 650 || boss.Y != 88 { // 高度取馆界顶点的，不是出馆落点的 81
		t.Errorf("馆主应站馆界重心: %v", boss)
	}
	trash, _ := s.dynamic.spawnOf(companionScene, ss.spawns[1])
	if math.Abs(float64(trash.X-1200)) > 5.01 || math.Hypot(float64(trash.X-1200), float64(trash.Z-650)) < 4.99 {
		t.Errorf("小怪应围着重心 5 米: %v", trash)
	}
	if adds, dels, shows := tiguanTimer(t, sent); adds != 1 || dels != 0 || shows != 1 {
		t.Errorf("限时行：加 %d 删 %d 刷新 %d", adds, dels, shows)
	}
	// 杀小怪：只记进度。
	s.tiguanKill(pl, ss, "montg01006", false)
	if ss.score != tiguanScoreTrash || ss.phase != tiguanFight || len(f.take()) != 0 {
		t.Fatalf("杀小怪不该出结果: 积分 %d 阶段 %s", ss.score, ss.phase)
	}
	s.tiguanKill(pl, ss, "bosstg01001x", false) // 不完全相等的 ConfigID 不算
	if ss.score != tiguanScoreTrash {
		t.Fatalf("前缀相同的 ConfigID 不该算: 积分 %d", ss.score)
	}
	// 杀馆主（不分大小写）：成功——撤打斗限时行、怪清掉、[287,0,0]、离馆限时行。
	s.tiguanKill(pl, ss, "Bosstg01001", false)
	sent = f.take()
	if ss.phase != tiguanDone || ss.result != tiguanResultOK || ss.score != tiguanScoreTrash+tiguanScoreBoss ||
		len(ss.award) != 0 {
		t.Fatalf("应成功出结果: %+v", ss)
	}
	if n := bagCountOf(pl, "box_tgcbjl_guj09"); n != 1 { // 拜服奖励箱是 tool_item 里的箱子道具：入包
		t.Errorf("拜服奖励箱应入包 1 件: %d", n)
	}
	if got := tiguan287(t, sent); len(got) != 1 || got[0][0] != 0 || got[0][1] != 0 {
		t.Errorf("结果 = %v", got)
	}
	if adds, dels, shows := tiguanTimer(t, sent); adds != 1 || dels != 1 || shows != 2 {
		t.Errorf("离馆限时行：加 %d 删 %d 刷新 %d", adds, dels, shows)
	}
	if ss.timerRow != tiguanLeaveRow {
		t.Errorf("限时行应换成离馆行: %q", ss.timerRow)
	}
	for _, objectID := range []uint32{boss.ObjectID, trash.ObjectID} {
		if _, ok := s.dynamic.spawnOf(companionScene, objectID); ok {
			t.Errorf("怪 %X 没清掉", objectID)
		}
	}
	if v, ok := tiguanProp(sent, 57); ok {
		t.Errorf("出结果不该动 CurGuanID: %d", v)
	}
	// 60 秒后自动离馆：撤行、属性复位、传送到出馆落点。
	f.tick(240)
	sent = f.take()
	if pl.tiguan != nil {
		t.Fatal("60 秒后应自动离馆")
	}
	if adds, dels, shows := tiguanTimer(t, sent); adds != 0 || dels != 1 || shows != 1 {
		t.Errorf("离馆：限时行加 %d 删 %d 刷新 %d", adds, dels, shows)
	}
	if v, ok := tiguanProp(sent, 57); !ok || v != 0 {
		t.Errorf("离馆 CurGuanID = %d ok=%v", v, ok)
	}
	if _, ok := tiguanProp(sent, 353); !ok {
		t.Error("离馆缺 TeamCaptain 复位帧")
	}
	if pos := pl.roleState.Position; pos[0] != 1165 || pos[1] != 81 || pos[2] != 697 || math.Abs(pos[3]-3.1) > 1e-6 {
		t.Errorf("应传送到出馆落点: %v", pl.roleState.Position)
	}
	moved := false
	for _, frame := range sent {
		if len(frame) == 25 && frame[0] == 0x1F { // 落位帧挂的是玩家自己的对象号（不是 1/1）
			moved = binary.LittleEndian.Uint32(frame[1:5]) == id.objectID &&
				binary.LittleEndian.Uint32(frame[5:9]) == id.ownerID
		}
	}
	if !moved {
		t.Error("离馆应发挂本人对象号的同图传送 0x1F")
	}
}

// 结算：打斗中按进度判失败、已出结果的重开结果窗；主动离馆 [865,7]。
func TestTiguanSettleAndLeave(t *testing.T) {
	f := withTiguan(t)
	pl := f.pl
	ss := tiguanToFight(t, f)
	f.s.tiguanSettle(pl)
	sent := f.take()
	if ss.phase != tiguanDone || ss.result != tiguanResultFail || len(ss.award) != 0 {
		t.Fatalf("没杀馆主结算应失败: %+v", ss)
	}
	if got := tiguan287(t, sent); len(got) != 1 || got[0][1] != 1 {
		t.Errorf("结果 = %v", got)
	}
	f.s.tiguanSettle(pl)
	if got := tiguan287(t, f.take()); len(got) != 1 || got[0][1] != 1 {
		t.Errorf("再结算应重开结果窗: %v", got)
	}
	// 局中建了队：离馆收尾复位 CurGuanID，TeamCaptain 留给队伍（不清空），队还在。
	f.ints(t, 310)
	f.take()
	f.ints(t, 865, 7)
	sent = f.take()
	if pl.tiguan != nil {
		t.Fatal("865/7 应离馆")
	}
	if v, ok := tiguanProp(sent, 57); !ok || v != 0 {
		t.Errorf("离馆 CurGuanID = %d", v)
	}
	if pl.team == nil || !tiguanCaptainIs(sent, pl.Name) {
		t.Errorf("局中建的队：离馆后 TeamCaptain 应还是队长名 %q（有队 %v）", pl.Name, pl.team != nil)
	}
	f.ints(t, 444) // 收掉队，后面的段落从无队起步
	f.take()
	f.ints(t, 865, 7) // 不在馆里：零帧
	if got := f.take(); len(got) != 0 {
		t.Errorf("不在馆里离馆应零帧: %x", opOf(got))
	}
	// 不在馆的那座场景：865/6 不理（怪按馆界重心现生成在挑战者跟前，别处开就是凭空刷怪）。
	f.pl.npcScene = presenceScene
	f.ints(t, 865, 6, 1)
	if ss := pl.tiguan; ss != nil || len(f.take()) != 0 {
		t.Fatalf("不在馆的场景里不该开馆: %+v", ss)
	}
	f.pl.npcScene = companionScene
	// 重新开一局会把上一局（轮盘中）收掉。
	f.ints(t, 865, 6, 1)
	f.ints(t, 865, 4, 0)
	f.ints(t, 865, 6, 1)
	if ss := pl.tiguan; ss == nil || ss.phase != tiguanReady || ss.group != 0 {
		t.Fatalf("重开应回到 INIT: %+v", ss)
	}
	// 轮盘没开就压：不理；没有馆 9。
	f.ints(t, 865, 4, 1)
	if ss := pl.tiguan; ss.phase != tiguanReady {
		t.Fatalf("轮盘没开就压不该进打斗: %s", ss.phase)
	}
	f.ints(t, 865, 6, 9)
	if ss := pl.tiguan; ss == nil || ss.guan.ID != 1 {
		t.Fatalf("不存在的馆不该顶掉当前这局: %+v", ss)
	}
}

// 10 秒不压轮盘服务端兜底压；30 分钟到超时；868 压轮盘。
func TestTiguanTimers(t *testing.T) {
	f := withTiguan(t)
	pl := f.pl
	f.ints(t, 865, 6, 1)
	f.ints(t, 865, 4, 0)
	f.take()
	f.tick(39)
	if ss := pl.tiguan; ss.phase != tiguanRoulette {
		t.Fatalf("9.75 秒还不该兜底压: %s", ss.phase)
	}
	f.tick(1)
	ss := pl.tiguan
	sent := f.take()
	if ss.phase != tiguanFight {
		t.Fatalf("10 秒应兜底压轮盘开打: %s", ss.phase)
	}
	if got := tiguan287(t, sent); len(got) != 1 || got[0][1] != 2 {
		t.Errorf("兜底压应发 STOP: %v", got)
	}
	f.tick(240 * 60) // 30 分钟
	sent = f.take()
	if ss.phase != tiguanDone || ss.result != tiguanResultTimeout {
		t.Fatalf("30 分钟应超时: %+v", ss)
	}
	if got := tiguan287(t, sent); len(got) != 1 || got[0][1] != 2 {
		t.Errorf("结果 = %v", got)
	}
	f.tick(240) // 离馆限时到点
	if pl.tiguan != nil {
		t.Fatal("超时后 60 秒应自动离馆")
	}
	f.take()
	// 868/1 压轮盘。
	f.ints(t, 865, 6, 1)
	f.ints(t, 865, 4, 0)
	f.take()
	f.ints(t, 868, 1)
	if got := tiguan287(t, f.take()); len(got) != 1 || got[0][1] != 2 {
		t.Errorf("868/1 应压轮盘: %v", got)
	}
	if ss := pl.tiguan; ss.phase != tiguanFight {
		t.Fatalf("868 后应开打: %s", ss.phase)
	}
	// 切图 / 下线：会话作废。
	f.s.tiguanAbort(pl)
	f.take()
	if pl.tiguan != nil {
		t.Fatal("切图应作废")
	}
	f.ints(t, 865, 6, 1)
	f.take()
	f.s.tiguanDrop(pl)
	if pl.tiguan != nil || len(f.take()) != 0 {
		t.Fatal("下线应静默作废")
	}
}

// 快递拜服 865/8：开馆直接成功。
func TestTiguanFast(t *testing.T) {
	f := withTiguan(t)
	f.ints(t, 865, 8, 1)
	ss := f.pl.tiguan
	sent := f.take()
	if ss == nil || ss.phase != tiguanDone || ss.result != tiguanResultOK || len(ss.award) != 0 {
		t.Fatalf("快递拜服应直接成功: %+v", ss)
	}
	if got := tiguan287(t, sent); len(got) != 2 || got[0][1] != 0 || got[1][1] != 0 {
		t.Errorf("应 INIT 后紧接成功结果: %v", got)
	}
	if _, dels, _ := tiguanTimer(t, sent); dels != 0 {
		t.Error("没挂过打斗限时行不该撤")
	}
	if _, ok := tiguanProp(sent, 57); !ok {
		t.Error("缺 CurGuanID")
	}
	// 馆号不对：开不成，也不拿上一局（已出结果）来强转——不能重复领奖。
	f.ints(t, 865, 8, 9)
	if got := f.take(); len(got) != 0 || bagCountOf(f.pl, "box_tgcbjl_guj09") != 1 || ss.phase != tiguanDone {
		t.Errorf("坏馆号的快递拜服不该动上一局: 帧 %x 箱 %d 阶段 %s", opOf(got), bagCountOf(f.pl, "box_tgcbjl_guj09"), ss.phase)
	}
}

// 入口 NPC：主对话多「挑战」行 → 选择窗（标题 / 挑战 / 加入 / 离开）→ 挑战开馆。
func TestTiguanNpcMenu(t *testing.T) {
	f := withTiguan(t)
	s, pl := f.s, f.pl
	var entry npcfeed.Spawn
	for _, spawn := range s.sceneNPCCatalog(companionScene).spawns {
		if strings.EqualFold(spawn.ConfigID, "tgnpc001") {
			entry = spawn
			break
		}
	}
	if entry.ObjectID == 0 {
		t.Skip("测试数据根的成都里没有入口 NPC tgnpc001")
	}
	s.handleNPCObjectRequest(pl, npcObjectRequest{Sequence: 1, ObjectID: entry.ObjectID, OwnerID: entry.OwnerID})
	sent := f.take()
	row := -1
	for _, frame := range entryCustomFrames(sent, 6) {
		if frame.Values[1].Int32 == tiguanTalkOpen {
			row = int(frame.Values[1].Int32)
			if frame.Values[2].Text != "menu-1" {
				t.Errorf("「挑战」行文案 = %q, want menu-1", frame.Values[2].Text)
			}
		}
	}
	if row != int(tiguanTalkOpen) {
		t.Fatalf("主对话应多一行「挑战」[878000000]（得 %d）", row)
	}
	selectRow := func(funcID int32) {
		t.Helper()
		s.handleNPCObjectRequest(pl, npcObjectRequest{Sequence: 2, ObjectID: entry.ObjectID, OwnerID: entry.OwnerID, FuncID: funcID})
	}
	// 「挑战」→ 收主窗（m8×2）＋ 选择窗。
	selectRow(tiguanTalkOpen)
	sent = f.take()
	if n := len(entryCustomFrames(sent, 8)); n != 2 {
		t.Fatalf("应收主窗 m8×2: %d", n)
	}
	titles, items := entryCustomFrames(sent, 5), entryCustomFrames(sent, 6)
	if len(titles) != 1 || titles[0].Values[1].Text != "title-1" {
		t.Errorf("选择窗标题: %+v", titles)
	}
	var got []int64
	for _, item := range items {
		got = append(got, int64(item.Values[1].Int32))
	}
	if len(got) != 3 || got[0] != int64(tiguanTalkChallenge) || got[1] != int64(tiguanTalkJoin) || got[2] != 600000000 ||
		items[0].Values[2].Text != "challenge-1" || items[1].Values[2].Text != "join-1" {
		t.Errorf("选择窗选项: %v %+v", got, items)
	}
	if len(entryCustomFrames(sent, 7)) != 1 {
		t.Error("选择窗缺 m7 end")
	}
	// 「挑战」→ 收窗 ＋ 开馆（入口 NPC 的对象号进 287）。
	selectRow(tiguanTalkChallenge)
	sent = f.take()
	ss := pl.tiguan
	if ss == nil || ss.phase != tiguanReady {
		t.Fatalf("选择「挑战」应开馆: %+v", ss)
	}
	if ss.entrance != (wireIdent{objectID: entry.ObjectID, ownerID: entry.OwnerID}) {
		t.Errorf("287 里应带入口 NPC: %+v", ss.entrance)
	}
	if got := tiguan287(t, sent); len(got) != 1 || got[0][1] != 0 {
		t.Errorf("INIT = %v", got)
	}
	if n := len(entryCustomFrames(sent, 8)); n != 2 {
		t.Errorf("应收选择窗 m8×2: %d", n)
	}
	// 出口 NPC：有一局进行中才给「结算 / 离开」。
	if rows := s.tiguanMenuServices(pl, "TGNPC002"); len(rows) != 2 || rows[0].funcID != tiguanTalkSettle ||
		rows[0].textID != "settle-1" || rows[1].funcID != tiguanTalkLeave {
		t.Errorf("出口行: %+v", rows)
	}
	s.tiguanLeave(pl)
	f.take()
	if rows := s.tiguanMenuServices(pl, "tgnpc002"); len(rows) != 0 {
		t.Errorf("不在馆里出口不该有行: %+v", rows)
	}
	if rows := s.tiguanMenuServices(pl, "worldnpc00016"); len(rows) != 0 {
		t.Errorf("别的 NPC 不该有踢馆行: %+v", rows)
	}
	// mark 不落进火浣台兑换行段（落进去会被 treasureMenuFuncID 当成第几条兑换行）。
	if _, ok := treasureMenuFuncID(npcMarkTiguan); ok {
		t.Errorf("踢馆 mark %#x 撞上火浣台 mark 族", npcMarkTiguan)
	}
}

// 击杀咽喉点走真死亡簇：进度当场记、出结果推到下一拍——那一栈里馆主还在生成掉落、
// 清尸刚排上。在那儿注销对象，清尸回调就作废了（尸体永远留在客户端上）、掉落挂到
// 已注销的战斗体上。出结果时只清还活着的，尸体到点照清。
func TestTiguanKillHookKeepsCorpses(t *testing.T) {
	f := withTiguan(t)
	s, pl := f.s, f.pl
	ss := tiguanToFight(t, f)
	f.take()
	spawnOf := func(i int) npcfeed.Spawn {
		spawn, _ := s.dynamic.spawnOf(companionScene, ss.spawns[i])
		return spawn
	}
	boss, trash, other := spawnOf(0), spawnOf(1), spawnOf(2)
	kill := func(fighter *npcFighter, by *Player) {
		fighter.mu.Lock()
		killNpcLocked(fighter, combatNow())
		fighter.hp = 0
		fighter.mu.Unlock()
		s.afterNpcDeath(fighter, by)
	}
	fighter := func(spawn npcfeed.Spawn) *npcFighter { return s.fighterFor(companionScene, spawn) }
	keepOf := func(fighter *npcFighter) time.Duration {
		fighter.mu.Lock()
		defer fighter.mu.Unlock()
		keep := npcCorpseKeep(fighter)
		if fighter.loot != nil {
			keep = max(keep, npcCorpseLootKeep(fighter))
		}
		return keep
	}
	removed := func(sent [][]byte, spawn npcfeed.Spawn) bool {
		want := entergen.SceneRemoveObjectFrame(spawn.ObjectID, spawn.OwnerID)
		for _, frame := range sent {
			if bytes.Equal(frame, want) {
				return true
			}
		}
		return false
	}
	// 先杀一只小怪（清尸已排），再杀馆主——馆主这一杀的击杀者是空的（攻击者不是玩家的
	// 伤害结算）：按生成者记，不然必须行永远补不上。
	trashF, bossF := fighter(trash), fighter(boss)
	kill(trashF, pl)
	f.take()
	kill(bossF, nil)
	sent := f.take()
	if ss.phase != tiguanFight || len(tiguan287(t, sent)) != 0 || ss.conds[0].current != 1 {
		t.Fatalf("击杀簇里只记进度、不出结果: 阶段 %s 进度 %+v", ss.phase, ss.conds)
	}
	if s.existingFighter(companionScene, boss.ObjectID) != bossF || removed(sent, boss) {
		t.Error("馆主还在死亡簇里：战斗体不能注销、不发移除帧")
	}
	// 下一拍出结果：还活着的那只小怪发移除帧注销；两具尸体连同战斗体留给清尸流程。
	f.tick(1)
	sent = f.take()
	if ss.phase != tiguanDone || ss.result != tiguanResultOK {
		t.Fatalf("下一拍应成功出结果: %s %d", ss.phase, ss.result)
	}
	if _, ok := s.dynamic.spawnOf(companionScene, other.ObjectID); !removed(sent, other) || ok {
		t.Error("活着的小怪应发移除帧并注销")
	}
	for _, corpse := range []struct {
		spawn   npcfeed.Spawn
		fighter *npcFighter
	}{{trash, trashF}, {boss, bossF}} {
		if removed(sent, corpse.spawn) || s.existingFighter(companionScene, corpse.spawn.ObjectID) != corpse.fighter {
			t.Errorf("尸体 %X 不该在出结果时动", corpse.spawn.ObjectID)
		}
	}
	// 清尸到点：两具尸体的移除帧照发（提前注销会让它们永远留在客户端上），随后注销。
	f.tick(int(max(keepOf(trashF), keepOf(bossF))/companionStep) + 1)
	sent = f.take()
	for _, spawn := range []npcfeed.Spawn{trash, boss} {
		if !removed(sent, spawn) {
			t.Errorf("尸体 %X 到点应清", spawn.ObjectID)
		}
		if _, ok := s.dynamic.spawnOf(companionScene, spawn.ObjectID); ok {
			t.Errorf("尸体 %X 清过应注销", spawn.ObjectID)
		}
	}
}

// 奖励箱发不出去（分类页满）不算给过：[865,5] 腾出格子后补发；发完再发零帧。
func TestTiguanAwardRetry(t *testing.T) {
	f := withTiguan(t)
	s, pl := f.s, f.pl
	st := &pl.roleState
	entry, ok := s.itemCatalogOf().Lookup("box_tgcbjl_guj09")
	if !ok {
		t.Skip("测试数据根的物品目录里没有拜服箱 box_tgcbjl_guj09")
	}
	for slot := 1; st.FreeBagSlots(entry.ViewID) > 0; slot++ { // 别的件把这一页占满
		st.BagItems = append(st.BagItems, rolestate.BagItem{
			Slot: slot, ConfigID: "bag-filler", ItemType: 1, ViewID: entry.ViewID,
			Seq: int64(slot), Amount: 1, MaxAmount: 1})
	}
	ss := tiguanToFight(t, f)
	f.take()
	s.tiguanKill(pl, ss, "bosstg01001", false)
	sent := f.take()
	if ss.phase != tiguanDone || bagCountOf(pl, "box_tgcbjl_guj09") != 0 || len(ss.award) != 1 {
		t.Fatalf("页满：成功但箱子没发出去、留着待补: 阶段 %s 箱 %d 待发 %v", ss.phase,
			bagCountOf(pl, "box_tgcbjl_guj09"), ss.award)
	}
	if got := tiguan287(t, sent); len(got) != 1 || got[0][1] != 0 {
		t.Errorf("结果照出: %v", got)
	}
	f.ints(t, 865, 5, 0, 1) // 还是满的
	f.take()
	if len(ss.award) != 1 || bagCountOf(pl, "box_tgcbjl_guj09") != 0 {
		t.Fatal("没腾出格子不该发")
	}
	st.BagItems = st.BagItems[:len(st.BagItems)-1]
	f.ints(t, 865, 5, 0, 1)
	sent = f.take()
	if bagCountOf(pl, "box_tgcbjl_guj09") != 1 || len(ss.award) != 0 || len(sent) == 0 {
		t.Fatalf("腾出格子应补发: 箱 %d 待发 %v 帧 %d", bagCountOf(pl, "box_tgcbjl_guj09"), ss.award, len(sent))
	}
	f.ints(t, 865, 5, 0, 1)
	if got := f.take(); len(got) != 0 {
		t.Errorf("发完了再发应零帧: %x", opOf(got))
	}
}

func TestGmTiguanCommand(t *testing.T) {
	f := withTiguan(t)
	if out := tiguanGM(t, f); !strings.Contains(out, "不在馆里") || !strings.Contains(out, "共 1 座馆") {
		t.Errorf("status: %q", out)
	}
	if out := tiguanGM(t, f, "list"); !strings.Contains(out, "馆 1") || !strings.Contains(out, "tgnpc001") {
		t.Errorf("list: %q", out)
	}
	if out := tiguanGM(t, f, "start", "9"); !strings.Contains(out, "没有馆 9") {
		t.Errorf("start 9: %q", out)
	}
	if out := tiguanGM(t, f, "start", "1"); !strings.Contains(out, "开馆 1") {
		t.Errorf("start: %q", out)
	}
	if out := tiguanGM(t, f, "status"); !strings.Contains(out, "阶段 0") {
		t.Errorf("status: %q", out)
	}
	if out := tiguanGM(t, f, "roll"); !strings.Contains(out, "阶段 1") {
		t.Errorf("roll: %q", out)
	}
	f.take()
	if out := tiguanGM(t, f, "stop"); !strings.Contains(out, "阶段 2") || !strings.Contains(out, "怪 3") {
		t.Errorf("stop: %q", out)
	}
	f.take()
	if out := tiguanGM(t, f, "kill", "bosstg01001"); !strings.Contains(out, "阶段 3") || !strings.Contains(out, "结果 0") {
		t.Errorf("kill: %q", out)
	}
	f.take()
	if out := tiguanGM(t, f, "leave"); !strings.Contains(out, "不在馆里") {
		t.Errorf("leave: %q", out)
	}
	if out := tiguanGM(t, f, "nonsense"); !strings.Contains(out, "usage") {
		t.Errorf("未知子动作: %q", out)
	}
}
