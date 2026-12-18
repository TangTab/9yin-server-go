package fssoloworld

// companion_test.go 江湖伙伴（companion.go / companionteam.go；参考服 internal/bot 的口径，
// 用户裁决＝按参考服做独立实体、不用 AI 玩家）：进程级单例文档实体——成都回程点站着，同场景
// 玩家进场收它的玩家外形建档（0x28 Type=2）；445 名字对上立即入队（team_rec 行 1＋m395＋
// 人数 2，同图不自动跟随）；311 离队保留队；444 / 312 / 下线它回回程点；跟随按参考服的距离
// 阈值走 0x21 位移记录；带队换图跟着过去；档案可用 NINEYIN_COMPANION 覆盖；GM 读数与动作。

import (
	"encoding/binary"
	"io"
	"math"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode/utf16"

	"github.com/lizhanyin/9yin-server-go/internal/clientdata"
	"github.com/lizhanyin/9yin-server-go/internal/entergen"
)

// 内建档案的回程点：成都目录键与站位。
var companionScene = "city05_chengdu"

var companionHome = [4]float64{911.41376, 31.192, 535.3792, 1.742}

const companionName = "江湖伙伴·与子偕老"

// companionFixture 成都里的一个在线玩家（站在回程点正南 10 米）、可拨的战斗时钟、
// 发给它的帧。伙伴实体不在这里建——每条用例自己决定什么时候第一次碰它。
type companionFixture struct {
	s      *Server
	pl     *Player
	frames *[][]byte
	clock  *time.Time
}

func withCompanion(t *testing.T) *companionFixture {
	t.Helper()
	s := newNpcTestServer(t)
	pl := s.players.AddPlayer(51, 0, "")
	pl.State, pl.haveRoleState = PlOnline, true
	pl.roleState = *selectSeed([]string{"0"})
	pl.roleState.Scene = `ini\scene\city05_ChengDu`
	pl.roleState.Resource = "city05"
	pl.roleState.Position = [4]float64{companionHome[0], companionHome[1], companionHome[2] + 10, 0}
	pl.Name = "测试侠"
	pl.posSaveAt = time.Now().Add(time.Hour)
	pl.npcScene = companionScene
	pl.setWireIdent(wireIdent{objectID: 0x0E000201, ownerID: 0x2001})
	var frames [][]byte
	pl.outSink = &frames
	t.Cleanup(func() { pl.outSink = nil })
	prev := combatNow
	now := time.Unix(1_700_000_000, 0)
	combatNow = func() time.Time { return now }
	t.Cleanup(func() { combatNow = prev })
	return &companionFixture{s: s, pl: pl, frames: &frames, clock: &now}
}

// take 取走已捕获的帧并清空。
func (f *companionFixture) take() [][]byte {
	out := *f.frames
	*f.frames = nil
	return out
}

// tick 拨 n 拍（每拍 250ms）并推进战斗事件。
func (f *companionFixture) tick(n int) {
	for ; n > 0; n-- {
		*f.clock = f.clock.Add(companionStep)
		f.s.CombatPump()
	}
}

// say 发一条组队命令（宽串名字参数）。
func (f *companionFixture) say(t *testing.T, id int32, name string) {
	t.Helper()
	teamSend(t, f.s, f.pl, id, entergen.CustomWideString(name))
}

// companionRow 一帧 rec91 的 0x11 行：行号 / c0 名字 / c1 场景 / c3 队内位序。
type companionRow struct {
	row         uint16
	name, scene string
	pos         byte
}

// companionTeamRows 收 rec91 的 0x11 行（解行号 / 名字 / 场景 / c3）与 0x12 删行的行号（布局
// [11 t obj4 own4 rec2 行2 数2 列…]：c0 宽串 u32 长度（含 2B NUL）＋数据，随后 c1 窄串、
// c2 / c3 各一字节）。
func companionTeamRows(t *testing.T, sent [][]byte) (rows []companionRow, dels []uint16) {
	t.Helper()
	idx := uint16(clientdata.MustRecordIndexByName("team_rec"))
	for _, frame := range sent {
		if len(frame) < 14 || binary.LittleEndian.Uint16(frame[10:12]) != idx {
			continue
		}
		switch frame[0] {
		case 0x12:
			dels = append(dels, binary.LittleEndian.Uint16(frame[12:14]))
		case 0x11:
			if len(frame) < 24 {
				t.Fatalf("行帧太短: %x", frame)
			}
			nameLen := int(binary.LittleEndian.Uint32(frame[16:20]))
			off := 20 + nameLen // c0 宽串数据尾（长度含 2B NUL）
			if nameLen < 2 || off+4 > len(frame) {
				t.Fatalf("c0 宽串长度异常: %d（帧长 %d）", nameLen, len(frame))
			}
			units := make([]uint16, (nameLen-2)/2)
			for i := range units {
				units[i] = binary.LittleEndian.Uint16(frame[20+i*2:])
			}
			sceneLen := int(binary.LittleEndian.Uint32(frame[off : off+4]))
			if off+4+sceneLen+2 > len(frame) {
				t.Fatalf("c1 窄串长度异常: %d（帧长 %d）", sceneLen, len(frame))
			}
			rows = append(rows, companionRow{
				row:   binary.LittleEndian.Uint16(frame[12:14]),
				name:  string(utf16.Decode(units)),
				scene: strings.TrimRight(string(frame[off+4:off+4+sceneLen]), "\x00"),
				pos:   frame[off+4+sceneLen+1], // c2 ISFIGHTING 之后
			})
		}
	}
	return rows, dels
}

// companionMemberCount 发出的 TeamMemberCount（属性 359）终值；没发过＝-1。
func companionMemberCount(sent [][]byte) int32 {
	value := int32(-1)
	for _, frame := range sent {
		if len(frame) >= 18 && frame[0] == 0x10 && frame[1] == 0 &&
			binary.LittleEndian.Uint16(frame[10:12]) == 1 && binary.LittleEndian.Uint16(frame[12:14]) == 359 {
			value = int32(binary.LittleEndian.Uint32(frame[14:18]))
		}
	}
	return value
}

// companionRecs 发给这个对象号的全部单条 0x21 位移记录（解全字段）。
func companionRecs(t *testing.T, sent [][]byte, id wireIdent) []presenceRec {
	t.Helper()
	var out []presenceRec
	for _, frame := range sent {
		if len(frame) == 47 && frame[0] == 0x21 {
			out = append(out, presenceEntry(t, frame, id))
		}
	}
	return out
}

func companionGM(t *testing.T, f *companionFixture, args ...string) string {
	t.Helper()
	client, server := net.Pipe()
	defer client.Close()
	done := make(chan string, 1)
	go func() {
		out, _ := io.ReadAll(client)
		done <- string(out)
	}()
	f.s.gmCompanionCommand(server, f.pl, "tester", append([]string{"companion", "tester"}, args...))
	server.Close()
	return <-done
}

// ---- 投影 ----

// 回程点场景解析不出＝伙伴缺席：不建实体、445 / 311 / 进场都零帧零队、GM 报缺席。
func TestCompanionAbsent(t *testing.T) {
	f := withCompanion(t)
	prev := companionSceneDir
	companionSceneDir = func(*Server, string, string) string { return "" }
	t.Cleanup(func() { companionSceneDir = prev })
	if c := f.s.companionOf(); c != nil {
		t.Fatalf("档案场景解析不出应缺席: %+v", c)
	}
	f.s.presenceEnter(f.pl)
	f.say(t, 445, companionName)
	f.say(t, 311, companionName)
	if f.pl.team != nil || len(f.take()) != 0 {
		t.Fatalf("缺席时不建队、零帧: team=%v", f.pl.team)
	}
	if out := companionGM(t, f); !strings.Contains(out, "伙伴缺席") {
		t.Fatalf("GM 应报缺席: %q", out)
	}
}

// 进场：同场景玩家收一份玩家外形建档（对象号取自场景分配器、位置＝回程点、穿档案里的
// 衣裤鞋——发的是模型路径、PKMode=2、Type=2）；别的场景收不到；同场景后进来的也收；离场摘观看关系。
func TestCompanionEnterBuild(t *testing.T) {
	f := withCompanion(t)
	s := f.s
	if s.companion != nil {
		t.Fatal("没人碰过伙伴时不应建实体")
	}
	s.presenceEnter(f.pl) // 真实入口（互见进场顺带）
	c := s.companionOf()
	if c == nil || !c.inScene(companionScene) || c.pos != companionHome || c.status != companionIdle {
		t.Fatalf("伙伴应在回程点: %+v", c)
	}
	if c.ident == (wireIdent{}) || c.hp != 1000 || c.mp != 1000 {
		t.Fatalf("对象号 / 血蓝: %+v", c.ident)
	}
	got := presenceBuildsOf(f.take(), c.ident)
	if len(got) != 1 {
		t.Fatalf("进场应收一份伙伴建档，得 %d 份", len(got))
	}
	home := [4]float32{float32(companionHome[0]), float32(companionHome[1]), float32(companionHome[2]), float32(companionHome[3])}
	props := presenceBuild(t, got[0], c.ident, home)
	for name, want := range map[string]string{
		"Name": companionName, "Type": "2", "PKMode": "2",
		"Cloth": `obj\char\b_jianghu037\b_cloth037`, "Pants": `obj\char\b_jianghu037\b_pants037`,
		"Shoes": `obj\char\b_jianghu037\b_shoes037`,
	} {
		if props[name] != want {
			t.Errorf("建档 %s=%q want %q（%v）", name, props[name], want, props)
		}
	}
	// 别的场景：收不到。
	far := presenceJoin(s, 52, "far", wireIdent{objectID: 0x0E000202, ownerID: 0x2002}, [4]float64{1, 0, 1, 0})
	far.outSink = f.frames
	s.companionEnter(far)
	if got := presenceBuildsOf(f.take(), c.ident); len(got) != 0 || len(c.watchers) != 1 {
		t.Fatalf("别的场景不应收建档: %d 份 观看者 %d", len(got), len(c.watchers))
	}
	far.outSink = nil
	// 同场景后进来的也收；先来的不用再收。
	mate := presenceJoin(s, 53, "mate", wireIdent{objectID: 0x0E000203, ownerID: 0x2003}, [4]float64{2, 0, 2, 0})
	mate.npcScene = companionScene
	var mateFrames [][]byte
	mate.outSink = &mateFrames
	s.companionEnter(mate)
	if got := presenceBuildsOf(mateFrames, c.ident); len(got) != 1 || len(f.take()) != 0 || len(c.watchers) != 2 {
		t.Fatalf("后来的应收一份、先来的不重发: %d 份 观看者 %d", len(got), len(c.watchers))
	}
	// 离场：只摘观看关系，不发 0x0E（切图的 0x0C 清对象）。
	s.presenceLeave(f.pl)
	if _, has := c.watchers[presenceKey(f.pl)]; has || len(c.watchers) != 1 {
		t.Fatalf("离场应摘观看关系: %d", len(c.watchers))
	}
	if got := companionRecs(t, f.take(), c.ident); len(got) != 0 {
		t.Fatalf("离场不应发位移记录: %+v", got)
	}
	for _, frame := range mateFrames {
		if presenceRemoved(frame, c.ident) {
			t.Fatal("离场不应拆别人的对象")
		}
	}
	// 重复进场幂等：再收一份建档，观看者不重复。
	s.companionEnter(f.pl)
	if got := presenceBuildsOf(f.take(), c.ident); len(got) != 1 || len(c.watchers) != 2 {
		t.Fatalf("重复进场应再收一份: %d 份 观看者 %d", len(got), len(c.watchers))
	}
}

// ---- 445 / 311 ----

// 445：名字对不上 / 伙伴不在同图 → 零帧零队；对上 → 没队先建队，伙伴立即入队（行 1
// 13 列、m395 带状态、人数 2），同图不自动跟随；重复 445 幂等。
func TestCompanionInvite(t *testing.T) {
	f := withCompanion(t)
	s, pl := f.s, f.pl
	c := s.companionOf()
	s.companionEnter(pl)
	f.take()
	// 名字对不上。
	f.say(t, 445, "路人甲")
	if pl.team != nil || len(f.take()) != 0 {
		t.Fatalf("名字对不上不应建队: team=%v", pl.team)
	}
	// 伙伴不在邀请人的场景。
	pl.npcScene = presenceScene
	f.say(t, 445, companionName)
	if pl.team != nil || len(f.take()) != 0 {
		t.Fatalf("不同图不应入队: team=%v", pl.team)
	}
	pl.npcScene = companionScene
	// 对上。
	f.say(t, 445, companionName)
	sent := f.take()
	if pl.team == nil || !pl.team.companion || c.team != pl {
		t.Fatalf("应建队并让伙伴入队: %+v", pl.team)
	}
	if c.status != companionIdle || c.leader != nil || c.moving {
		t.Errorf("同图进队不自动跟随: 状态 %s 队长 %v", c.status, c.leader)
	}
	rows, dels := companionTeamRows(t, sent)
	wantRows := []companionRow{
		{row: 0, name: "测试侠", scene: ""}, // 队长行的 c1 是建队后 0x13 补写的
		{row: 1, name: companionName, scene: `ini\scene\city05_ChengDu`, pos: 1},
	}
	if len(dels) != 0 || len(rows) != len(wantRows) {
		t.Fatalf("rec91 行 = %+v 删 = %v, want %+v", rows, dels, wantRows)
	}
	for i, want := range wantRows {
		if rows[i] != want {
			t.Errorf("行 %d = %+v, want %+v", i, rows[i], want)
		}
	}
	if got := companionMemberCount(sent); got != 2 {
		t.Errorf("TeamMemberCount 终值 = %d, want 2", got)
	}
	joins := entryCustomFrames(sent, 395)
	if len(joins) != 2 { // 队长（建队簇）＋伙伴
		t.Fatalf("m395 应两条: %d", len(joins))
	}
	last := joins[len(joins)-1].Values
	if last[1].Int32 != 0 || last[2].Text != companionName || last[3].Float32 != float32(companionHome[0]) ||
		last[4].Float32 != float32(companionHome[2]) || last[5].Int32 != 100 || last[6].Int32 != 100 || last[7].Float32 != 0 {
		t.Errorf("伙伴的 m395: %+v", last)
	}
	if got := entryCustomFrames(sent, 396); len(got) != 1 { // 只有建队簇里队长那一条
		t.Errorf("入队不应给伙伴推 m396（m395 已带状态）: %d 条", len(got))
	}
	// 幂等：再发一次零帧。
	f.say(t, 445, companionName)
	if got := f.take(); len(got) != 0 || !pl.team.companion {
		t.Fatalf("重复 445 应幂等: %d 帧", len(got))
	}
}

// 311：名字对不上零帧；对上 → 行删 → m396 删 → 人数 1，队保留，伙伴留在原地。
func TestCompanionKickout(t *testing.T) {
	f := withCompanion(t)
	s, pl := f.s, f.pl
	c := s.companionOf()
	s.companionEnter(pl)
	f.say(t, 445, companionName)
	f.take()
	f.say(t, 311, "路人甲")
	if len(f.take()) != 0 || !pl.team.companion {
		t.Fatal("名字对不上不应踢人")
	}
	f.say(t, 311, companionName)
	sent := f.take()
	rows, dels := companionTeamRows(t, sent)
	if len(rows) != 0 || len(dels) != 1 || dels[0] != 1 {
		t.Fatalf("应只删行 1: %+v %v", rows, dels)
	}
	leaves := entryCustomFrames(sent, 396)
	if len(leaves) != 1 || leaves[0].Values[1].Int32 != 3 || leaves[0].Values[2].Text != companionName {
		t.Fatalf("应一条 m396 [3, 伙伴名]: %+v", leaves)
	}
	if got := companionMemberCount(sent); got != 1 {
		t.Errorf("TeamMemberCount 终值 = %d, want 1", got)
	}
	if pl.team == nil || pl.team.companion || c.team != nil || c.pos != companionHome {
		t.Errorf("队应保留、伙伴离队留在原地: 队 %v 在队标记 %v 伙伴的队 %v", pl.team != nil,
			pl.team != nil && pl.team.companion, c.team)
	}
}

// gm companion home 在队里发：走 311 同一条离队簇（行删 → m396 删 → 人数 1），队保留、
// 队标摘掉，伙伴回回程点；同一支队之后还请得进（只清伙伴这头的链接会留下队标）。
func TestCompanionHomeWhileTeamed(t *testing.T) {
	f := withCompanion(t)
	s, pl := f.s, f.pl
	c := s.companionOf()
	s.companionEnter(pl)
	f.say(t, 445, companionName)
	f.take()
	if out := companionGM(t, f, "home"); !strings.Contains(out, "回回程点") {
		t.Fatalf("home: %q", out)
	}
	sent := f.take()
	rows, dels := companionTeamRows(t, sent)
	if len(rows) != 0 || len(dels) != 1 || dels[0] != 1 {
		t.Fatalf("应只删行 1: %+v %v", rows, dels)
	}
	if got := companionMemberCount(sent); got != 1 {
		t.Errorf("TeamMemberCount 终值 = %d, want 1", got)
	}
	if pl.team == nil || pl.team.companion || c.team != nil || c.status != companionIdle ||
		!c.inScene(companionScene) || c.pos != companionHome {
		t.Fatalf("应离队（队保留）并回回程点: 有队 %v 队标 %v 伙伴的队 %v 状态 %s 坐标 %v",
			pl.team != nil, pl.team != nil && pl.team.companion, c.team, c.status, c.pos)
	}
	f.say(t, 445, companionName)
	sent = f.take()
	if got := companionMemberCount(sent); got != 2 || !pl.team.companion || c.team != pl {
		t.Fatalf("队标摘干净后同一支队应能再请进队: 人数 %d 队标 %v 伙伴的队 %v",
			got, pl.team != nil && pl.team.companion, c.team)
	}
}

// 入队并把伙伴带走（9 拍走到队长身边：第一拍只发行走记录）：供回程点 / 队伍状态用例起步。
func companionAttachedAway(t *testing.T) *companionFixture {
	t.Helper()
	f := withCompanion(t)
	s := f.s
	s.companionEnter(f.pl)
	f.say(t, 445, companionName)
	f.take()
	if !s.companionFollow(f.pl) {
		t.Fatal("同图应能带它走")
	}
	f.tick(9)
	c := s.companion
	if c.moving || c.pos == companionHome || c.status != companionFollowing {
		t.Fatalf("伙伴应已走到队长身边: 移动 %v 坐标 %v 状态 %s", c.moving, c.pos, c.status)
	}
	f.take()
	return f
}

// 队没了（444 解散 / 312 退队 / 下线自散）：在队里的伙伴停跟随、回回程点——同图不拆
// 对象、一条停止记录落到回程点，之后不再有心跳（帧不发、心跳也停）。
func TestCompanionReleaseHome(t *testing.T) {
	for _, c := range []struct {
		name string
		lose func(f *companionFixture, t *testing.T)
	}{
		{"444 解散", func(f *companionFixture, t *testing.T) { f.ints(t, 444) }},
		{"312 退队", func(f *companionFixture, t *testing.T) { f.say(t, 312, "") }},
		{"下线自散", func(f *companionFixture, _ *testing.T) { f.s.playerLeave(f.pl) }},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := companionAttachedAway(t)
			c0 := f.s.companion
			c.lose(f, t)
			sent := f.take()
			recs := companionRecs(t, sent, c0.ident)
			if len(recs) != 1 || recs[0].flags != presenceStopFlags ||
				recs[0].dest != [4]float32{float32(companionHome[0]), float32(companionHome[1]), float32(companionHome[2]), float32(companionHome[3])} {
				t.Fatalf("同图回程点应只发一条落位停止记录: %x %+v", opOf(sent), recs)
			}
			if !c0.inScene(companionScene) || c0.pos != companionHome || c0.status != companionIdle ||
				c0.leader != nil || c0.team != nil || f.pl.team != nil || len(f.s.teams) != 0 {
				t.Errorf("伙伴应回回程点、队应没了（队伍表也清）: 场景 %q 坐标 %v 状态 %s 在队 %v 队 %v 队伍表 %d",
					c0.scene, c0.pos, c0.status, c0.team, f.pl.team, len(f.s.teams))
			}
			f.tick(1)
			if c0.pulseOn {
				t.Error("队没了心跳应停")
			}
			f.tick(6)
			if got := f.take(); len(got) != 0 {
				t.Fatalf("回程点站着不应再发帧: %x", opOf(got))
			}
		})
	}
}

// 下线的公共段（playerLeave）收队伍：退到选角（memberLeaveGame 那条路，不是断线）之后
// 队伍表里不留死队、伙伴的链接不留死对象、心跳停；同号重登后还请得进队。
func TestCompanionLeaveChain(t *testing.T) {
	f := companionAttachedAway(t)
	s, pl := f.s, f.pl
	c := s.companion
	s.playerLeave(pl) // memberLeaveGame / entryClientIllegal / 批量下线都走这里
	f.take()
	if c.team != nil || pl.team != nil || len(s.teams) != 0 || c.status != companionIdle {
		t.Fatalf("下线应收队、摘链接: 伙伴的队 %v 队 %v 队伍表 %d 状态 %s", c.team, pl.team, len(s.teams), c.status)
	}
	f.tick(2)
	if c.pulseOn {
		t.Error("下线后不该再有伙伴心跳")
	}
	// 同号重登：新的 Player 对象，队请得进。
	again := s.players.AddPlayer(51, 0, "")
	again.State, again.haveRoleState = PlOnline, true
	again.roleState = *selectSeed([]string{"0"})
	again.roleState.Scene = `ini\scene\city05_ChengDu`
	again.roleState.Resource = "city05"
	again.roleState.Position = [4]float64{companionHome[0], companionHome[1], companionHome[2] + 10, 0}
	again.Name = "测试侠"
	again.npcScene = companionScene
	again.setWireIdent(pl.wireIdent())
	s.companionEnter(again)
	teamSend(t, s, again, 445, entergen.CustomWideString(companionName))
	if c.team != again || again.team == nil || !again.team.companion {
		t.Fatalf("重登后应请得进队: 伙伴的队 %v 队 %v", c.team != again, again.team != nil && again.team.companion)
	}
}

// 没在队里、GM 带着走（或带着走的人不是队长）时带队的人下线：伙伴停下、暂停、心跳停——
// 下线的 Player 对象 State 不回退，光看 State 会一直当队长还在（幽灵跟随）。
func TestCompanionLeaderGone(t *testing.T) {
	f := withCompanion(t)
	s := f.s
	c := s.companionOf()
	s.companionEnter(f.pl)
	s.companionFollow(f.pl)
	f.tick(1)
	if !c.moving || c.status != companionFollowing {
		t.Fatalf("应在跟着走: 移动 %v 状态 %s", c.moving, c.status)
	}
	f.take()
	s.playerLeave(f.pl)
	f.tick(1)
	if c.status != companionPaused || c.moving {
		t.Fatalf("带队的人下线应停下、暂停: 状态 %s 移动 %v", c.status, c.moving)
	}
	f.tick(1)
	if c.pulseOn {
		t.Error("暂停后没人带队，心跳应停")
	}
	// 带队的人已不在观看表里：停步记录没有收件人，零帧。
	if got := f.take(); len(got) != 0 {
		t.Fatalf("带队的人下线后不该再有帧: %x", opOf(got))
	}
}

// ---- 跟随 ----

// 跟随一程：队长在 10 米外 → 起跑（4.5）奔向连线上离队长 1.5 的点，中途不重发记录，
// 到点发停止记录，停在 1.5 处不再动。
func TestCompanionFollowRun(t *testing.T) {
	f := withCompanion(t)
	c := f.s.companionOf()
	f.s.companionEnter(f.pl)
	f.take()
	if !f.s.companionFollow(f.pl) {
		t.Fatal("同图应能带它走")
	}
	if got := f.take(); len(got) != 0 || c.status != companionFollowing || c.leader != f.pl || !c.pulseOn {
		t.Fatalf("带它走只置状态、不立即发帧: %x", opOf(got))
	}
	f.tick(1)
	recs := companionRecs(t, f.take(), c.ident)
	if len(recs) != 1 || recs[0].speed != 4.5 || recs[0].flags != presenceWalkFlags {
		t.Fatalf("第一拍应起跑: %+v", recs)
	}
	want := [4]float32{float32(companionHome[0]), float32(companionHome[1]), float32(companionHome[2] + 10 - companionStopDist), 0}
	if recs[0].dest != want {
		t.Errorf("目的地 = %v, want %v", recs[0].dest, want)
	}
	if c.pos[0] != companionHome[0] || c.pos[1] != companionHome[1] || c.pos[2] != companionHome[2] {
		t.Errorf("第一拍只发记录不挪位（朝向转到前进方向）: %v", c.pos)
	}
	if c.pos[3] != 0 {
		t.Errorf("朝向应转到前进方向（正南＝0）: %v", c.pos)
	}
	// 中途每拍挪 1.125 米，不重发。
	f.tick(7)
	if got := f.take(); len(got) != 0 || math.Abs(c.pos[2]-(companionHome[2]+7*1.125)) > 1e-9 {
		t.Fatalf("7 拍应挪 7.875 米且零帧: 帧 %x 坐标 %v", opOf(got), c.pos)
	}
	// 第 8 拍到点：停止记录。
	f.tick(1)
	recs = companionRecs(t, f.take(), c.ident)
	if len(recs) != 1 || recs[0].speed != 0 || recs[0].flags != presenceStopFlags || c.moving {
		t.Fatalf("到点应收一条停止记录: %+v 移动 %v", recs, c.moving)
	}
	if math.Abs(c.pos[2]-float64(want[2])) > 1e-4 || c.pos[0] != companionHome[0] {
		t.Errorf("停在离队长 1.5 处: %v", c.pos)
	}
	// 站定后心跳继续（还在跟），但零帧。
	f.tick(4)
	if got := f.take(); len(got) != 0 {
		t.Fatalf("站定不应发帧: %x", opOf(got))
	}
}

// 走 / 跑切换、原地等 / 接着跟、公共图高差过大暂停、私密本传送、队长离场暂停。
func TestCompanionFollowRules(t *testing.T) {
	f := withCompanion(t)
	c := f.s.companionOf()
	f.s.companionEnter(f.pl)
	f.s.companionFollow(f.pl)
	// 队长 4 米外：不足起跑距离 → 走（1.8）。
	f.pl.roleState.Position = [4]float64{companionHome[0], companionHome[1], companionHome[2] + 4, 0}
	f.tick(1)
	if recs := companionRecs(t, f.take(), c.ident); len(recs) != 1 || recs[0].speed != float32(companionWalkSpeed) {
		t.Fatalf("4 米应走: %+v", recs)
	}
	// 队长跑远：够跑 → 改跑（4.5），目的地跟着挪。
	f.pl.roleState.Position = [4]float64{companionHome[0], companionHome[1], companionHome[2] + 10, 0}
	f.tick(1)
	recs := companionRecs(t, f.take(), c.ident)
	if len(recs) != 1 || recs[0].speed != float32(companionRunSpeed) {
		t.Fatalf("远到 10 米应改跑: %+v", recs)
	}
	if math.Abs(float64(recs[0].dest[2])-(companionHome[2]+10-1.5)) > 1e-4 {
		t.Errorf("目的地应跟着挪到离队长 1.5: %v", recs[0].dest)
	}
	// 队长瞬移到 40 米外：原地等；走着的先收一条停止记录。
	f.pl.roleState.Position = [4]float64{companionHome[0], companionHome[1], companionHome[2] + 40, 0}
	f.tick(1)
	if c.status != companionWaiting || c.moving {
		t.Fatalf("超过 30 米应原地等: %s 移动 %v", c.status, c.moving)
	}
	if recs := companionRecs(t, f.take(), c.ident); len(recs) != 1 || recs[0].flags != presenceStopFlags {
		t.Fatalf("走着时要先停: %+v", recs)
	}
	// 35 米外还等；19 米外接着跟。
	f.pl.roleState.Position = [4]float64{companionHome[0], companionHome[1], companionHome[2] + 35, 0}
	f.tick(1)
	if c.status != companionWaiting || len(f.take()) != 0 {
		t.Fatalf("35 米外应接着等: %s", c.status)
	}
	f.pl.roleState.Position = [4]float64{companionHome[0], companionHome[1], companionHome[2] + 19, 0}
	f.tick(1)
	if c.status != companionFollowing || len(companionRecs(t, f.take(), c.ident)) != 1 {
		t.Fatalf("19 米外应接着跟: %s", c.status)
	}
	// 队长腾空（高差 3 米，公共图）：先站着等，宽限内落地就接着跟（本仓加的宽限——
	// 位移上报连腾空的 Y 一起收，参考服一拍就停）。
	f.pl.roleState.Position = [4]float64{companionHome[0], companionHome[1] + 3, companionHome[2] + 6, 0}
	f.tick(8)
	if c.status != companionFollowing || c.moving {
		t.Fatalf("高差 2 秒内不该停跟随: %s 移动 %v", c.status, c.moving)
	}
	f.take()
	f.pl.roleState.Position[1] = companionHome[1] // 落地
	f.tick(1)
	if c.status != companionFollowing || !c.riseAt.IsZero() {
		t.Fatalf("落地后应接着跟: %s 宽限起点 %v", c.status, c.riseAt)
	}
	f.take()
	// 一直够不着（高差持续超限）：第 9 拍起停跟随，要重新带；心跳停。
	f.pl.roleState.Position = [4]float64{companionHome[0], companionHome[1] + 3, companionHome[2] + 6, 0}
	f.tick(9)
	if c.status != companionPaused || c.moving || c.pulseOn {
		t.Fatalf("高差持续过大应停跟随并停心跳: %s 移动 %v 心跳 %v", c.status, c.moving, c.pulseOn)
	}
	f.take()
	// 私密本里够不着：直接传送到队长身后 2 米（同场景不拆对象，一条停止记录）。
	f.pl.cloneInst = &cloneInstance{}
	t.Cleanup(func() { f.pl.cloneInst = nil })
	if !f.s.companionFollow(f.pl) {
		t.Fatal("重新带")
	}
	f.tick(1)
	behind := companionBehind(f.pl, companionDropBehind)
	if c.status != companionFollowing || c.pos != behind {
		t.Fatalf("私密本里应传送到队长身后: %s %v want %v", c.status, c.pos, behind)
	}
	sent := f.take()
	if recs := companionRecs(t, sent, c.ident); len(recs) != 1 || recs[0].flags != presenceStopFlags || len(sent) != 1 {
		t.Fatalf("同场景传送应只发一条停止记录: %x", opOf(sent))
	}
	// 队长切图走了（没人带队换图）：暂停、心跳停。
	f.pl.npcScene = presenceScene
	f.tick(1)
	if c.status != companionPaused || c.pulseOn {
		t.Fatalf("队长离场应暂停: %s 心跳 %v", c.status, c.pulseOn)
	}
	if f.s.companionFollow(f.pl) {
		t.Fatal("不同图带不了")
	}
}

// ---- 带队换图 ----

// switchToSuzhou 队长带着队切到姑苏（真实切图流：0x0C → 间隙 → 重入簇）。
func switchToSuzhou(t *testing.T, f *companionFixture) {
	t.Helper()
	s, pl := f.s, f.pl
	prevGap := sceneSwitchGap
	sceneSwitchGap = 5 * time.Millisecond
	t.Cleanup(func() { sceneSwitchGap = prevGap })
	dest := sceneDestination{Config: `ini\scene\city02_SuZhou`, Resource: "city02_SuZhou",
		Position: [4]float64{327, 3.7, 759, 1.5}}
	if err := s.transferPlayer(pl, dest, "test"); err != nil {
		t.Fatal(err)
	}
	if pending := waitSwitchReady(t, s, pl); pending != nil {
		s.reentryReady(pl, pending)
	}
}

// 在队切场景：伙伴跟着过去——新场景重新取号建档在队长身后 2 米（旧对象随 0x0C 清，
// 不发 0x0E）、队伍保留（行 0＋行 1＋m395＋人数 2）、自动开始跟随；之后解散：队长收
// 旧对象的 0x0E，伙伴回成都（队长不在成都，不收它的重新建档）。
func TestCompanionSceneChange(t *testing.T) {
	f := withCompanion(t)
	s, pl := f.s, f.pl
	s.companionEnter(pl)
	f.say(t, 445, companionName)
	f.take()
	c := s.companion
	old := c.ident
	switchToSuzhou(t, f)
	sent := f.take()
	if !c.inScene(playerScene(pl)) || c.status != companionFollowing || c.leader != pl || c.team != pl {
		t.Fatalf("伙伴应跟到新场景并开始跟随: 场景 %q（玩家 %q）状态 %s", c.scene, playerScene(pl), c.status)
	}
	there := c.ident
	if there == old || c.identScene != c.scene {
		t.Errorf("新场景应重新取号: 旧 %08X 新 %08X", old.objectID, there.objectID)
	}
	want := companionBehind(pl, companionDropBehind)
	if c.pos != want {
		t.Errorf("应落在队长身后: %v want %v", c.pos, want)
	}
	built := presenceBuildsOf(sent, there)
	if len(built) != 1 || len(presenceBuildsOf(sent, old)) != 0 {
		t.Fatalf("应收新对象建档一份、旧对象不再建: 新 %d 旧 %d", len(built), len(presenceBuildsOf(sent, old)))
	}
	presenceBuild(t, built[0], there, [4]float32{float32(want[0]), float32(want[1]), float32(want[2]), float32(want[3])})
	for _, frame := range sent {
		if presenceRemoved(frame, old) {
			t.Fatal("切图的 0x0C 已清对象，不应再给队长发旧对象的 0x0E")
		}
	}
	rows, dels := companionTeamRows(t, sent)
	wantRows := []companionRow{
		{row: 0, name: "测试侠", scene: `ini\scene\city02_SuZhou`},
		{row: 1, name: companionName, scene: `ini\scene\city02_SuZhou`, pos: 1},
	}
	if len(dels) != 0 || len(rows) != len(wantRows) {
		t.Fatalf("切图后应重推两行: %+v 删 %v", rows, dels)
	}
	for i, w := range wantRows {
		if rows[i] != w {
			t.Errorf("行 %d = %+v, want %+v", i, rows[i], w)
		}
	}
	if got := companionMemberCount(sent); got != 2 {
		t.Errorf("TeamMemberCount 终值 = %d, want 2", got)
	}
	joins := entryCustomFrames(sent, 395)
	if len(joins) != 1 || joins[0].Values[2].Text != companionName {
		t.Errorf("应重推伙伴的 m395: %+v", joins)
	}
	// 重入后的第一拍队伍状态：行 1 / m395 刚带过的两名成员状态不原样再推一遍 m396。
	f.tick(1)
	if got := entryCustomFrames(f.take(), 396); len(got) != 0 {
		t.Errorf("重入后不该原样再推 m396: %+v", got)
	}
	// 跟着走：队长走远，行走记录发给队长。
	pl.roleState.Position = [4]float64{327, 3.7, 769, 0}
	f.tick(1)
	if recs := companionRecs(t, f.take(), there); len(recs) != 1 {
		t.Fatalf("带队换图后应自动跟随: %+v", recs)
	}
	// 解散：伙伴回成都——队长（在姑苏）收它这个对象的 0x0E，不收成都那边的重新建档。
	f.ints(t, 444)
	sent = f.take()
	removed := 0
	for _, frame := range sent {
		if presenceRemoved(frame, there) {
			removed++
		}
	}
	if removed != 1 || len(presenceBuildsOf(sent, c.ident)) != 0 || !c.inScene(companionScene) || c.pos != companionHome {
		t.Errorf("解散应拆姑苏的对象、伙伴回成都: 拆 %d 帧 %x 场景 %q 坐标 %v", removed, opOf(sent), c.scene, c.pos)
	}
}

// 311 踢的是带着自己走的伙伴：停跟随（不能踢了还跟着踢它的人）；跟着队换过图的送回
// 回程点，不撂在别人的图里——队长收它那个对象的 0x0E；队保留，之后姑苏的 445 请不到它。
func TestCompanionKickoutAwayFromHome(t *testing.T) {
	f := withCompanion(t)
	s, pl := f.s, f.pl
	s.companionEnter(pl)
	f.say(t, 445, companionName)
	f.take()
	switchToSuzhou(t, f)
	f.take()
	c := s.companion
	there := c.ident
	if c.status != companionFollowing || c.leader != pl {
		t.Fatalf("换图后应在跟着队长: %s 队长 %v", c.status, c.leader == pl)
	}
	f.say(t, 311, companionName)
	sent := f.take()
	if c.leader != nil || c.status != companionIdle || !c.inScene(companionScene) || c.pos != companionHome {
		t.Fatalf("311 应停跟随并送回成都: 队长 %v 状态 %s 场景 %q 坐标 %v", c.leader, c.status, c.scene, c.pos)
	}
	if pl.team == nil || pl.team.companion {
		t.Errorf("队应保留、队标摘掉: 有队 %v 队标 %v", pl.team != nil, pl.team != nil && pl.team.companion)
	}
	if _, dels := companionTeamRows(t, sent); len(dels) != 1 || dels[0] != 1 {
		t.Errorf("应删行 1: %v", dels)
	}
	removed := 0
	for _, frame := range sent {
		if presenceRemoved(frame, there) {
			removed++
		}
	}
	if removed != 1 || len(presenceBuildsOf(sent, c.ident)) != 0 {
		t.Errorf("队长（在姑苏）应收旧对象的 0x0E、不收成都的建档: 拆 %d 帧 %x", removed, opOf(sent))
	}
	f.say(t, 445, companionName) // 伙伴在成都：姑苏请不到
	if got := f.take(); len(got) != 0 || c.team != nil {
		t.Errorf("不同图不应再入队: 帧 %x", opOf(got))
	}
}

// 同图跟着走时被 311：停跟随、留在原地（本来就在回程点的场景里，不传送）；队保留。
func TestCompanionKickoutWhileFollowing(t *testing.T) {
	f := companionAttachedAway(t)
	s, pl := f.s, f.pl
	c := s.companion
	pos := c.pos
	f.say(t, 311, companionName)
	f.take()
	if c.leader != nil || c.status != companionIdle || c.pos != pos || c.team != nil {
		t.Fatalf("311 应停跟随、留在原地: 队长 %v 状态 %s 坐标 %v（原 %v）在队 %v", c.leader, c.status, c.pos, pos, c.team)
	}
	if pl.team == nil || pl.team.companion {
		t.Errorf("队应保留、队标摘掉: 有队 %v 队标 %v", pl.team != nil, pl.team != nil && pl.team.companion)
	}
	f.tick(6)
	if c.pulseOn {
		t.Error("不在队里也不跟随，心跳应停")
	}
	if got := f.take(); len(got) != 0 {
		t.Errorf("站定不该再发帧: %x", opOf(got))
	}
}

// 队长切图在途（位置已是新场景的落点、场景还没换；进私密本时 cloneInst 已先挂上）：
// 伙伴原地等它换完，不照新坐标在旧图里走 / 传送。
func TestCompanionLeaderSwitchInFlight(t *testing.T) {
	f := withCompanion(t)
	s := f.s
	c := s.companionOf()
	s.companionEnter(f.pl)
	f.take()
	s.companionFollow(f.pl)
	f.pl.cloneInst = &cloneInstance{} // 进本：切图前就挂上了
	t.Cleanup(func() { f.pl.cloneInst = nil })
	f.pl.sceneSwitchMu.Lock()
	f.pl.sceneSwitch = &sceneSwitchState{}
	f.pl.sceneSwitchMu.Unlock()
	f.pl.roleState.Position = [4]float64{60, 5, 58, 0}
	f.tick(3)
	if c.pos != companionHome || c.moving || c.status != companionFollowing {
		t.Fatalf("切图在途伙伴应原地等: 坐标 %v 移动 %v 状态 %s", c.pos, c.moving, c.status)
	}
	if got := f.take(); len(got) != 0 {
		t.Fatalf("切图在途不该发位移记录: %x", opOf(got))
	}
	// 换完了（测试里队长场景没动）：私密本规则照常——传送到队长身后。
	f.pl.sceneSwitchMu.Lock()
	f.pl.sceneSwitch = nil
	f.pl.sceneSwitchMu.Unlock()
	f.tick(1)
	if c.pos != companionBehind(f.pl, companionDropBehind) {
		t.Fatalf("切图完应落到队长身后: %v want %v", c.pos, companionBehind(f.pl, companionDropBehind))
	}
	f.take()
}

// 伙伴在别人的队里时，另一个人的 445 被拒——且不能凭空给邀请人多出一支队。
func TestCompanionInviteNoStrayTeam(t *testing.T) {
	f := withCompanion(t)
	s := f.s
	s.companionEnter(f.pl)
	f.say(t, 445, companionName)
	f.take()
	other := presenceJoin(s, 53, "mate", wireIdent{objectID: 0x0E000203, ownerID: 0x2003}, [4]float64{companionHome[0] + 2, companionHome[1], companionHome[2] + 2, 0})
	other.npcScene = companionScene
	var otherFrames [][]byte
	other.outSink = &otherFrames
	t.Cleanup(func() { other.outSink = nil })
	teamSend(t, s, other, 445, entergen.CustomWideString(companionName))
	if other.team != nil || len(otherFrames) != 0 || s.companion.team != f.pl {
		t.Fatalf("伙伴在别人队里：应拒且不建队: 队 %v 帧 %d 伙伴的队 %v", other.team != nil, len(otherFrames), s.companion.team == f.pl)
	}
}

// 在队时每秒一拍：队员的坐标变了才推 m396，没变不推。
func TestCompanionTeamTick(t *testing.T) {
	f := companionAttachedAway(t)
	f.tick(5) // 跨过两个每秒拍
	status := entryCustomFrames(f.take(), 396)
	if len(status) != 0 {
		t.Fatalf("站定后坐标没变，不应推 m396: %+v", status)
	}
	// 队长挪了：伙伴跟着挪——之后两人的状态各推一次以上。
	f.pl.roleState.Position = [4]float64{companionHome[0] + 8, companionHome[1], companionHome[2] + 20, 0}
	f.tick(16) // 4 秒：走到位并跨过到位后的第一个每秒拍
	status = entryCustomFrames(f.take(), 396)
	names := map[string]int{}
	for _, st := range status {
		names[st.Values[2].Text]++
	}
	if names["测试侠"] == 0 || names[companionName] == 0 {
		t.Fatalf("挪动后两人的 m396 都要有: %v", names)
	}
	last := status[len(status)-1].Values
	if last[2].Text != companionName || last[4].Float32 <= float32(companionHome[0]) || last[6].Float32 <= float32(companionHome[2]+10) {
		t.Fatalf("伙伴的 m396 坐标应是跟到的新位置: %+v", last)
	}
	f.tick(4) // 都站定：零 m396
	if got := entryCustomFrames(f.take(), 396); len(got) != 0 {
		t.Fatalf("站定后不应再推 m396: %+v", got)
	}
}

// ---- 档案覆盖 / GM ----

// NINEYIN_COMPANION 指的 bots.json 覆盖内建档案；读不出来退回内建。
func TestCompanionProfileOverride(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "bots.json")
	text := `{"bots":[{"key":"t","enabled":true,"id":9,"name":"小青","appearance":["0"],
		"scene":{"resource":"city05"},"position":{"X":100,"Y":5,"Z":200,"Orient":0.5},
		"combat":{"max_hp":120,"max_mp":80}}]}`
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("NINEYIN_COMPANION", path)
	f := withCompanion(t)
	c := f.s.companionOf()
	if c == nil || c.profile.Name != "小青" || c.profile.ID != 9 || c.hp != 120 || c.mp != 80 {
		t.Fatalf("应用文件档案: %+v", c.profile)
	}
	if c.home != companionScene || c.pos != [4]float64{100, 5, 200, 0.5} {
		t.Errorf("回程点: %q %v", c.home, c.pos)
	}
	// 读不出来：退回内建。
	bad := withCompanion(t)
	t.Setenv("NINEYIN_COMPANION", filepath.Join(dir, "none.json"))
	if c := bad.s.companionOf(); c == nil || c.profile.Name != companionName {
		t.Fatalf("读不出来应退回内建: %+v", c)
	}
}

func TestGmCompanionCommand(t *testing.T) {
	f := withCompanion(t)
	s, pl := f.s, f.pl
	s.companionEnter(pl)
	c := s.companion
	if out := companionGM(t, f); !strings.Contains(out, "状态 idle") || !strings.Contains(out, "队长 - 在队 -") {
		t.Errorf("status: %q", out)
	}
	if out := companionGM(t, f, "follow"); !strings.Contains(out, "开始跟随") {
		t.Errorf("follow: %q", out)
	}
	if out := companionGM(t, f); !strings.Contains(out, "状态 following") || !strings.Contains(out, "队长 测试侠") {
		t.Errorf("follow 后 status: %q", out)
	}
	if out := companionGM(t, f, "stop"); !strings.Contains(out, "停跟随") || !strings.Contains(out, "状态 idle") {
		t.Errorf("stop: %q", out)
	}
	if c.leader != nil {
		t.Error("stop 后应没有队长")
	}
	// 带走再送回：同图不拆对象，一条落位停止记录。
	s.companionFollow(pl)
	f.tick(9)
	f.take()
	if out := companionGM(t, f, "home"); !strings.Contains(out, "回回程点") {
		t.Errorf("home: %q", out)
	}
	sent := f.take()
	if c.pos != companionHome || c.status != companionIdle {
		t.Errorf("应回回程点: %v %s", c.pos, c.status)
	}
	if recs := companionRecs(t, sent, c.ident); len(recs) != 1 || recs[0].flags != presenceStopFlags {
		t.Errorf("同图回程点应只发一条落位停止记录: %x %+v", opOf(sent), recs)
	}
	// 不同图：带不了。
	pl.npcScene = presenceScene
	if out := companionGM(t, f, "follow"); !strings.Contains(out, "不在") {
		t.Errorf("不同图 follow: %q", out)
	}
	if out := companionGM(t, f, "nonsense"); !strings.Contains(out, "usage") {
		t.Errorf("未知子动作: %q", out)
	}
}
