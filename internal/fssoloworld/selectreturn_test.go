package fssoloworld

// selectreturn_test.go 返回选择角色（C2S 305）：预检零应答、离场帧序、角色离场后
// 的连接对象、重选角再进场、选角页在途消息不受理、NPC 脱战。

import (
	"encoding/binary"
	"math"
	"regexp"
	"strings"
	"testing"
	"time"
	"unicode/utf16"

	"github.com/lizhanyin/9yin-server-go/internal/clientdata"
	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/proto"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

// c2sActivity C2S 0x0A 活动信封（21B 头 + 裸类型列表体），首值＝消息号——
// 客户端 custom_sender custom_checked_selectrole 的线路形态。
func c2sActivity(t *testing.T, id int32, values ...entergen.CustomValue) []byte {
	t.Helper()
	inner, err := entergen.CustomMessageFrame(id, values...)
	if err != nil {
		t.Fatal(err)
	}
	envelope := append([]byte{0x0A}, make([]byte, 20)...)
	return append(envelope, inner[1:]...)
}

var customFrameText = regexp.MustCompile(`^m\d+\(`)

// selectReturnSkeleton 离场帧骨架：只留自定义帧 / 0x25 / 0x1F / 0x04 与 LogicState、
// BufferInfo 属性位——摘 buff 带出的面板 diff 帧不进断言面。
func selectReturnSkeleton(frames [][]byte) []string {
	all := func(uint32, uint32) string { return "me" }
	out := []string{}
	for _, text := range framesText(all, frames) {
		switch {
		case customFrameText.MatchString(text), text == "op25", text == "op04",
			strings.HasPrefix(text, "loc("),
			strings.Contains(text, ":LogicState="), strings.Contains(text, ":BufferInfo"):
			out = append(out, text)
		}
	}
	return out
}

func sameStrings(got, want []string) bool {
	return strings.Join(got, "\x00") == strings.Join(want, "\x00")
}

// selectReturnChooseBody op04 选角载荷（真机 0x4B 定长：裸 UTF-16LE 名字 + NUL 填充）。
func selectReturnChooseBody(name string) []byte {
	body := make([]byte, 0x4B)
	for i, unit := range utf16.Encode([]rune(name)) {
		binary.LittleEndian.PutUint16(body[i*2:], unit)
	}
	return body
}

// selectReturnEnterReply 0x02 Load 回执 {client, serial, ok} + RST1 存档尾段。
func selectReturnEnterReply(t *testing.T, conn1, serial uint32, state rolestate.RoleState) []byte {
	t.Helper()
	rst1, err := rolestate.MarshalRoleState(state)
	if err != nil {
		t.Fatal(err)
	}
	p := make([]byte, 12)
	binary.LittleEndian.PutUint32(p[0:], conn1)
	binary.LittleEndian.PutUint32(p[4:], serial)
	binary.LittleEndian.PutUint32(p[8:], 1)
	p = binary.LittleEndian.AppendUint32(p, 0x31545352) // 'RST1'
	p = binary.LittleEndian.AppendUint32(p, uint32(len(rst1)))
	return append(p, rst1...)
}

// roleStateOfSave 0x04 存档载荷里 tag 3 的 role_state_json（buildSaveStore 的 TLV 段）。
func roleStateOfSave(t *testing.T, payload []byte) rolestate.RoleState {
	t.Helper()
	for off := 0xA0; off+8 <= len(payload); {
		tag := binary.LittleEndian.Uint32(payload[off:])
		size := int(binary.LittleEndian.Uint32(payload[off+4:]))
		off += 8
		if size < 0 || off+size > len(payload) {
			break
		}
		if tag == 3 {
			state, err := rolestate.UnmarshalRoleState(string(payload[off : off+size]))
			if err != nil {
				t.Fatalf("存档 JSON 解不出: %v", err)
			}
			return state
		}
		off += size
	}
	t.Fatal("存档载荷里没有 RST1 段")
	return rolestate.RoleState{}
}

func buffIDs(buffs []rolestate.ActiveBuff) string {
	out := make([]string, len(buffs))
	for i, ab := range buffs {
		out[i] = ab.ConfigID
	}
	return strings.Join(out, ",")
}

// newSelectReturnFixture 在线玩家，身上两条 buff：buf_weak 跨登录保留、buf_lock1
// 下线清（TestBuffClearFlagsAndDetach 同款挂法）。ident 取官服样本那一对（对象号与
// 序列号不同——写反了要能测出来）。
func newSelectReturnFixture(t *testing.T) (*Server, *Player, *combatFixture) {
	t.Helper()
	luaFixture(t, map[string]string{"define.lua": "", "buf/plain.lua": `require("define")`})
	f := newCombatFixture(t, 1, nil)
	s := f.s
	f.pl.setWireIdent(wireIdent{objectID: 0x0901C469, ownerID: 0x0093B4BD})
	s.markPanelSynced(f.pl)
	lua := s.combatLua().vm
	now := combatNow()
	for _, buff := range []combatBuff{
		{id: "buf_weak", caster: playerHandle(f.pl), level: 6, staticData: 1298, expireAt: now.Add(time.Hour)},
		{id: "buf_lock1", caster: playerHandle(f.pl), level: 1, staticData: 1, offLineClear: true, expireAt: now.Add(time.Hour)},
	} {
		if _, m169, _ := s.addBuff(playerHandle(f.pl), buff, time.Hour, 1, 0, nil, lua); m169 == nil {
			t.Fatalf("挂 %s 失败", buff.id)
		}
		buffText(f) // 取走挂载帧
	}
	return s, f.pl, f
}

// TestCheckedSelectRolePreCheckGetsNoReply 预检 [305,1] 不应答（官服口径：确认前零
// 应答，客户端等满 10 秒自己确认）；人还在场。
func TestCheckedSelectRolePreCheckGetsNoReply(t *testing.T) {
	s, pl, _ := newSelectReturnFixture(t)
	frames := captureFrames(t)
	if !s.clientActivity(pl, c2sActivity(t, 305, entergen.CustomInt(1))) {
		t.Fatal("305 预检被拒")
	}
	if len(*frames) != 0 {
		t.Fatalf("预检发了帧: %v", framesText(func(uint32, uint32) string { return "me" }, *frames))
	}
	if s.players.FindByConnect(pl.Conn1, pl.Conn2) != pl || pl.State != PlOnline || pl.retired.Load() || pl.atSelect {
		t.Fatalf("预检后人不在场了: state=%s retired=%t atSelect=%t", pl.State, pl.retired.Load(), pl.atSelect)
	}
	if got := buffIDs(pl.roleState.Buffs); got != "buf_weak,buf_lock1" {
		t.Fatalf("预检动了 buff: %v", got)
	}
}

// isLogicStateFrame 玩家对象的 0x10 单属性 LogicState 帧。
func isLogicStateFrame(frame []byte) bool {
	return len(frame) >= 15 && frame[0] == 0x10 && frame[1] == 0 &&
		binary.LittleEndian.Uint16(frame[10:]) == 1 &&
		binary.LittleEndian.Uint16(frame[12:]) == clientdata.MustPlayerProperty("LogicState").Index
}

// TestReturnToSelectLeaveFramesAndRetire 确认 [305,0]：离场帧骨架、角色存档、旧对象
// 出册后帧 / 存档一律丢、连接挂一个新的选角对象。
func TestReturnToSelectLeaveFramesAndRetire(t *testing.T) {
	s, pl, _ := newSelectReturnFixture(t)
	// 警戒态里点返回（客户端只拦战斗态）：战斗会话要先收束，再发 LogicState=0。
	st := &pl.combat
	st.mu.Lock()
	s.ensureLiveLocked(st, pl)
	st.live.logic, st.live.fightAt = logicWarning, combatNow()
	st.mu.Unlock()
	frames := captureFrames(t)
	logicAtFrame := int(-2) // LogicState 帧落地那一刻服务端自己的逻辑态
	collect := clientSendObserver
	clientSendObserver = func(got *Player, frame []byte) {
		if got == pl && isLogicStateFrame(frame) {
			st.mu.Lock()
			logicAtFrame = int(st.live.logic)
			st.mu.Unlock()
		}
		collect(got, frame)
	}
	var saved [][]byte
	prev := roleSaveObserver
	roleSaveObserver = func(payload []byte) { saved = append(saved, payload) }
	t.Cleanup(func() { roleSaveObserver = prev })

	if !s.clientActivity(pl, c2sActivity(t, 305, entergen.CustomInt(0))) {
		t.Fatal("305 确认被拒")
	}

	want := []string{
		"m176(i:1)",
		"me:LogicState=0",
		"m254()",
		"m251()",
		"m169(i:1,s:buf_lock1,me,me,s:,s:,i:T64,i:0)", // 下线清的摘掉（槽 4：buf_weak 先占了 3）
		"me:BufferInfo4=",
		"m176(i:1)",
		"op25",
		"loc(me,100.000,5.000,200.000,1.571)", // 存档位
		"op04",                                // 内网无 store 连接：清单请求发不出去，兜底直发 0x04（与登录链同一兜底）
	}
	if got := selectReturnSkeleton(*frames); !sameStrings(got, want) {
		t.Fatalf("离场帧骨架 =\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	// 兜底的无角清单：41B、0 角色、会话流水号＝连接键（官服删角后的空清单同为 41B）。
	var list []byte
	for _, frame := range *frames {
		if frame[0] == 0x04 {
			list = frame
		}
	}
	if len(list) != 0x29 || binary.LittleEndian.Uint32(list[0x25:]) != 0 ||
		binary.LittleEndian.Uint32(list[0x21:]) != pl.Conn2 {
		t.Errorf("无角清单 = % x", list)
	}
	// 0x25 / 0x1F 的线形对拍官服样本（入门2 606.298：`25 69 c4 01 09 bd b4 93 00` →
	// `1f 69 c4 01 09 bd b4 93 00` + 四个 f32）：对象号是这一场的 ident，坐标是存档位。
	id := pl.wireIdent()
	var unlink, loc []byte
	for _, frame := range *frames {
		switch frame[0] {
		case 0x25:
			unlink = frame
		case 0x1F:
			loc = frame
		}
	}
	if len(unlink) != 9 || binary.LittleEndian.Uint32(unlink[1:]) != id.objectID ||
		binary.LittleEndian.Uint32(unlink[5:]) != id.ownerID {
		t.Errorf("0x25 = % x, ident %08X/%08X", unlink, id.objectID, id.ownerID)
	}
	if len(loc) != 25 || binary.LittleEndian.Uint32(loc[1:]) != id.objectID ||
		binary.LittleEndian.Uint32(loc[5:]) != id.ownerID ||
		math.Float32frombits(binary.LittleEndian.Uint32(loc[9:])) != 100 ||
		math.Float32frombits(binary.LittleEndian.Uint32(loc[13:])) != 5 ||
		math.Float32frombits(binary.LittleEndian.Uint32(loc[17:])) != 200 ||
		math.Float32frombits(binary.LittleEndian.Uint32(loc[21:])) != float32(math.Pi/2) {
		t.Errorf("0x1F = % x", loc)
	}
	// LogicState=0 落地时服务端自己的逻辑态已经是常态（战斗会话先收束）。
	if logicAtFrame != int(logicNormal) {
		t.Errorf("LogicState 帧发出时服务端逻辑态 = %d, want %d", logicAtFrame, logicNormal)
	}

	// 存档：离场那一刻存一次；只留跨登录保留的 buff，位置是离场那一刻的。
	if len(saved) != 1 {
		t.Fatalf("存档次数 = %d, want 1", len(saved))
	}
	state := roleStateOfSave(t, saved[0])
	if got := buffIDs(state.Buffs); got != "buf_weak" {
		t.Errorf("存档的 buff = %v, want buf_weak（下线清的不进档）", got)
	}
	if state.Position != [4]float64{100, 5, 200, 1.5707963267948966} {
		t.Errorf("存档位 = %v", state.Position)
	}

	// 旧对象：出册、置 retired；此后它的帧和存档都不落。
	if !pl.retired.Load() {
		t.Error("旧对象没有置 retired")
	}
	if s.players.FindByConnect(pl.Conn1, pl.Conn2) == pl {
		t.Error("旧对象还在玩家表里")
	}
	*frames, saved = nil, nil
	stale, err := entergen.CustomMessageFrame(42)
	if err != nil {
		t.Fatal(err)
	}
	s.sendToClient(pl, stale)
	s.sendRoleSave(pl)
	if len(*frames) != 0 || len(saved) != 0 {
		t.Fatalf("旧对象的帧 / 存档没丢: frames=%v saves=%d",
			framesText(func(uint32, uint32) string { return "me" }, *frames), len(saved))
	}

	// 连接还在：同一个连接键上是一个干净的选角对象。
	np := s.players.FindByConnect(pl.Conn1, pl.Conn2)
	if np == nil || np == pl {
		t.Fatal("连接上没有新对象")
	}
	if !np.atSelect || np.retired.Load() || np.State != PlLogged || np.haveRoleState || np.Name != "" || np.Account != pl.Account {
		t.Errorf("选角对象 = atSelect=%t retired=%t state=%s role=%t name=%q account=%q",
			np.atSelect, np.retired.Load(), np.State, np.haveRoleState, np.Name, np.Account)
	}
	// 选角期间按连接键找人＝查不到（与断线同一结果），消息分发照旧认它。
	if s.playerByKey(persistKey(pl.Conn1, pl.Conn2)) != nil {
		t.Error("选角期间 playerByKey 还能查到人")
	}
	if s.players.FindByName(pl.Name) == pl {
		t.Error("旧对象还挂在名字索引上")
	}
}

// TestReturnToSelectReenter 退到选角后重选：选角页上的在途消息不受理、再确认无角色
// 可离；清单回执下行 0x04；op04 重选走首次登录那条链（clientChooseRole →
// storeLoadEnter），进场后连接键重新指到一个在场的玩家。
func TestReturnToSelectReenter(t *testing.T) {
	s, pl, f := newSelectReturnFixture(t)
	// 开着一个 NPC 菜单（按连接号挂着）时退到选角：菜单要清掉。
	npcMenuMu.Lock()
	npcMenuState[pl.Conn1] = &npcActiveMenu{objectID: f.monster.spawn.ObjectID, ownerID: f.monster.spawn.OwnerID, at: time.Now()}
	npcMenuMu.Unlock()
	frames := captureFrames(t)
	s.handleCheckedSelectRole(pl, customMsg(305, customInt(0)))
	np := s.players.FindByConnect(pl.Conn1, pl.Conn2)
	if np == nil || np == pl {
		t.Fatal("没有换成选角对象")
	}
	npcMenuMu.Lock()
	_, menuLeft := npcMenuState[pl.Conn1]
	npcMenuMu.Unlock()
	if menuLeft {
		t.Error("退到选角后 NPC 菜单还挂着")
	}
	*frames = nil

	// 在途的 819（平时当场回 111）与再确认：都零帧、还是同一个对象。819 走三条路——
	// 经网关入口、直接调 clientActivity、直接调 dispatchCustom / clientCustom（后两条
	// 绕过前面的闸，各有一道）。
	s.clientActivity(np, c2sActivity(t, 819))
	s.dispatchCustom(np, customMsg(819))
	custom0x1E, err := entergen.CustomMessageFrame(819)
	if err != nil {
		t.Fatal(err)
	}
	s.clientCustom(np, custom0x1E)
	entry819 := binary.LittleEndian.AppendUint32(nil, pl.Conn1)
	entry819 = binary.LittleEndian.AppendUint32(entry819, pl.Conn2)
	if !s.ProcessEntryMsg(0, 3, append(entry819, c2sActivity(t, 819)...)) {
		t.Fatal("经网关入口的 819 被拒")
	}
	s.handleCheckedSelectRole(np, customMsg(305, customInt(0)))
	// 迟到的 op09（切图加载中途退的）：没有角色可就绪，不能落进无档的 golden 回放。
	ready := binary.LittleEndian.AppendUint32(nil, pl.Conn1)
	ready = binary.LittleEndian.AppendUint32(ready, pl.Conn2)
	ready = append(ready, 0x09)
	if !s.ProcessEntryMsg(0, 3, ready) {
		t.Fatal("op09 被拒")
	}
	if len(*frames) != 0 {
		t.Fatalf("选角页上的消息发了帧: %v", framesText(func(uint32, uint32) string { return "me" }, *frames))
	}
	if s.players.FindByConnect(pl.Conn1, pl.Conn2) != np || np.State != PlLogged {
		t.Fatalf("选角对象被动了: %p state=%s", np, np.State)
	}

	// 清单回执 → 0x04 角色清单（客户端收到它切回选角页）。
	if !s.storeRolesList(0, rolesListPayload(t, pl.Conn1, pl.Conn2, "测试号", nil)) {
		t.Fatal("storeRolesList")
	}
	if len(*frames) != 1 || (*frames)[0][0] != 0x04 {
		t.Fatalf("清单帧 = %v", opOf(*frames))
	}
	vl, err := proto.DecodeVarList((*frames)[0][0x29:])
	if err != nil || vl == nil || len(vl.Values) != 6 || vl.Values[2].Text != "测试号" {
		t.Fatalf("0x04 角色行 err=%v", err)
	}

	// 重选。
	s.names.Add("测试号", "uid-测试号", false)
	*frames = nil
	if !s.clientChooseRole(np, selectReturnChooseBody("测试号")) {
		t.Fatal("重选被拒")
	}
	if np.State != PlChoosing || np.atSelect {
		t.Fatalf("重选后 state=%s atSelect=%t", np.State, np.atSelect)
	}
	if s.players.FindByName("测试号") != np || s.playerByKey(persistKey(pl.Conn1, pl.Conn2)) != np {
		t.Error("重选后连接键 / 名字没有指到新对象")
	}
	// 读档回执 → 进场。
	state, err := rolestate.BuildRoleState(rolestate.DefaultBook, 1, "", 0)
	if err != nil {
		t.Fatal(err)
	}
	if !s.storeLoadEnter(0, selectReturnEnterReply(t, pl.Conn1, pl.Conn2, state)) {
		t.Fatal("storeLoadEnter")
	}
	if np.State != PlOnline || !np.haveRoleState || len(*frames) == 0 || (*frames)[0][0] != 0x09 {
		t.Fatalf("重进后 state=%s frames=%v", np.State, opOf(*frames))
	}
	// 进场后活动消息恢复受理。
	*frames = nil
	s.clientActivity(np, c2sActivity(t, 819))
	if len(*frames) == 0 || !strings.HasPrefix(framesText(func(uint32, uint32) string { return "me" }, *frames)[0], "m111(") {
		t.Fatalf("重进后 819 没有应答: %v", opOf(*frames))
	}
}

// TestReturnToSelectIgnoredWhenKicked 有档但不在场（场景踢人 PlWaitBreak：连接还在、
// 正被拆）时确认不受理——同一个对象、零帧。
func TestReturnToSelectIgnoredWhenKicked(t *testing.T) {
	s, pl, _ := newSelectReturnFixture(t)
	frames := captureFrames(t)
	s.players.SetPlayerState(pl, PlWaitBreak)
	s.handleCheckedSelectRole(pl, customMsg(305, customInt(0)))
	if s.players.FindByConnect(pl.Conn1, pl.Conn2) != pl || pl.retired.Load() || pl.atSelect {
		t.Errorf("被踢的玩家被动了: retired=%t atSelect=%t", pl.retired.Load(), pl.atSelect)
	}
	if len(*frames) != 0 {
		t.Fatalf("被踢的玩家发了帧: %v", framesText(func(uint32, uint32) string { return "me" }, *frames))
	}
}

// TestReturnToSelectForgetsNPCTarget 还记着玩家的 NPC 脱战：断线靠连接键失效，
// 退到选角键还在——离场这一拍显式清（否则人重进同一场景，旧目标重新有效）。
func TestReturnToSelectForgetsNPCTarget(t *testing.T) {
	s, pl, f := newSelectReturnFixture(t)
	key := persistKey(pl.Conn1, pl.Conn2)
	s.npcWake(f.monster, key)
	f.take()
	f.monster.mu.Lock()
	target, logic, wakeDue := f.monster.target, f.monster.logic, f.monster.wakeDue
	f.monster.mu.Unlock()
	if target != key || logic != logicFighting || wakeDue {
		t.Fatalf("前置：怪物 target=%#x logic=%d wakeDue=%t", target, logic, wakeDue)
	}
	s.handleCheckedSelectRole(pl, customMsg(305, customInt(0)))
	f.monster.mu.Lock()
	target, logic, wakeDue = f.monster.target, f.monster.logic, f.monster.wakeDue
	f.monster.mu.Unlock()
	if target != 0 || logic != logicNormal || wakeDue {
		t.Fatalf("退到选角后怪物仍记着人: target=%#x logic=%d wakeDue=%t", target, logic, wakeDue)
	}
}

// TestReturnToSelectIgnoresLateMotion 选角页上的在途位移。67B 位移包（停步 / 起跳 /
// 腾空上报）在 clientActivity 里先于 dispatchCustom 处理：两道闸（网关入口的 op
// 白名单、clientActivity 入口）都得挡住，不然空中态 / 朝向镜像与视口位置会落到选角
// 对象上，重选后被带进新会话（第一拍按「人在空中」算）。官服离场簇开始后这条连接上
// 的活动消息一概不应答。
func TestReturnToSelectIgnoresLateMotion(t *testing.T) {
	s, pl, _ := newSelectReturnFixture(t)
	frames := captureFrames(t)
	s.handleCheckedSelectRole(pl, customMsg(305, customInt(0)))
	np := s.players.FindByConnect(pl.Conn1, pl.Conn2)
	if np == nil || np == pl {
		t.Fatal("没有换成选角对象")
	}
	*frames = nil
	var saved [][]byte
	prev := roleSaveObserver
	roleSaveObserver = func(payload []byte) { saved = append(saved, payload) }
	t.Cleanup(func() { roleSaveObserver = prev })

	// 经网关入口的形态：{conn1, conn2, op, 帧体}。
	entryForm := func(frame []byte) []byte {
		payload := binary.LittleEndian.AppendUint32(nil, pl.Conn1)
		payload = binary.LittleEndian.AppendUint32(payload, pl.Conn2)
		return append(append(payload, frame[0]), frame[1:]...)
	}
	for _, frame := range [][]byte{
		motionPacketOf(4, 300, 5, 400, 1),  // 停步
		motionPacketOf(6, 301, 9, 401, 2),  // 起跳
		motionPacketOf(8, 302, 12, 402, 3), // 腾空
	} {
		if !s.ProcessEntryMsg(0, 3, entryForm(frame)) {
			t.Fatal("经网关入口的位移包被拒")
		}
		if !s.clientActivity(np, frame) {
			t.Fatal("位移包被拒")
		}
	}
	if len(*frames) != 0 || len(saved) != 0 {
		t.Fatalf("选角页上的位移发了帧 / 存了档: frames=%v saves=%d",
			framesText(func(uint32, uint32) string { return "me" }, *frames), len(saved))
	}
	np.npcMu.Lock()
	pos := np.npcPos
	np.npcMu.Unlock()
	if pos != [4]float64{} || np.move.known || np.move.airborne || np.move.face != 0 ||
		np.roleState.Position != [4]float64{} {
		t.Errorf("在途位移落到了选角对象上: npcPos=%v move=%+v rolePos=%v",
			pos, np.move, np.roleState.Position)
	}
}

// TestReturnToSelectThenDisconnect 停在选角页上断线：与登录后没选角就断线同一条路——
// 连接对象出册，角色不再存第二次档（退到选角那一刻存过了）。
func TestReturnToSelectThenDisconnect(t *testing.T) {
	s, pl, _ := newSelectReturnFixture(t)
	frames := captureFrames(t)
	var saved [][]byte
	prev := roleSaveObserver
	roleSaveObserver = func(payload []byte) { saved = append(saved, payload) }
	t.Cleanup(func() { roleSaveObserver = prev })
	s.handleCheckedSelectRole(pl, customMsg(305, customInt(0)))
	if np := s.players.FindByConnect(pl.Conn1, pl.Conn2); np == nil || np == pl {
		t.Fatal("没有换成选角对象")
	}
	if len(saved) != 1 {
		t.Fatalf("退到选角时存档次数 = %d, want 1", len(saved))
	}
	*frames, saved = nil, nil
	closed := binary.LittleEndian.AppendUint32(nil, pl.Conn1)
	closed = binary.LittleEndian.AppendUint32(closed, pl.Conn2)
	if !s.entryClientClosed(0, closed) {
		t.Fatal("entryClientClosed 被拒")
	}
	if s.players.FindByConnect(pl.Conn1, pl.Conn2) != nil {
		t.Error("断线后连接对象还在玩家表里")
	}
	if len(*frames) != 0 || len(saved) != 0 {
		t.Fatalf("选角页上断线发了帧 / 存了档: frames=%v saves=%d",
			framesText(func(uint32, uint32) string { return "me" }, *frames), len(saved))
	}
}
