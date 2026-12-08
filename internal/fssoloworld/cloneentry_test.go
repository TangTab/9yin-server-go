package fssoloworld

// cloneentry_test.go M4 客户端入口（cloneentry.go）：CloneDoor 点击 → 214
// 菜单（cnt 按 A7＝人数）；C2S 112 校验链（NPC 授权边界／档开放／实力）→
// 215 关菜单 → 进本；C2S 84-4 列表进入 / 84-5 离开（不在场内零应答）；
// 倒计时行（重入簇尾首推＋stage_main 重推替换＋通关撤行）与 m2 时间同步。

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/clientdata"
	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/npcfeed"
)

// writeEntryTree 在 writeProgressTree（progdun 关链＋补位）之上补入口面：
// scenes.ini[29]＝progdun（CloneDoorNpc00029 尾号 → 配置）、世界场景摆一只
// 入口门（模板 script=CloneDoor）、progdun 倒计时节、clonescenedesc 表
// （MaxPlayers1=2，钉 A7 读取链；缺席路径另测）。
func writeEntryTree(t *testing.T) string {
	t.Helper()
	root := writeProgressTree(t)
	write := func(rel, content string) {
		t.Helper()
		path := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("ini/scenes.ini", "[29]\nConfig=ini\\scene\\progdun\n")
	write("share/creator/npc_creator/born03_yanyuzhuang/funcnpc.xml", `
<root>
  <staticcreator>
    <item No="D" x="101" y="5" z="201" ay="0" id="CloneDoorNpc00029"/>
  </staticcreator>
</root>`)
	write("share/npc/npcconfig/clonenpc/bossnpc.txt",
		"NPC编号\tini注释名称\t脚本\t战斗编号\t模型\nSTRING\tSTRING\tSTRING\tSTRING\tSTRING\n"+
			"ID\tName\tscript\tFightID\tResource\n"+
			"PBOSS1\t关一王\tBossNpc\tC1\tnpc\\p1\nFB1\t补位王一\tBossNpc\tC1\tnpc\\f1\nFB2\t补位王二\tBossNpc\tC1\tnpc\\f2\n"+
			"CloneDoorNpc00029\t入口门\tCloneDoor\t\tnpc\\door29\n")
	write("share/rule/timelimit.ini", "[progdun_timelimit]\nDest_Title=16498\nTimer=600\nTag=1\n")
	write("ini/ui/clonescene/clonescenedesc.ini",
		"[1]\nConfigID=ini\\scene\\progdun\nMaxPlayers1=2\n")
	return root
}

// entryFixture 玩家站在带入口门的世界场景（实力 20，过 EasyPowerLevel=11）。
func entryFixture(t *testing.T) (*Server, *Player, npcfeed.Spawn) {
	return entryFixtureTree(t, nil)
}

// entryFixtureTree entryFixture 的可扩展形态：extra 在建服前往合成根补文件
// （奖励表的 item 目录 / item_boxes 等）。
func entryFixtureTree(t *testing.T, extra func(root string)) (*Server, *Player, npcfeed.Spawn) {
	t.Helper()
	root := writeEntryTree(t)
	if extra != nil {
		extra(root)
	}
	s := newNpcTestServer(t)
	pl := s.players.AddPlayer(41, 0, "")
	pl.State, pl.haveRoleState = PlOnline, true
	pl.roleState.Scene = `ini\scene\born03_yanyuzhuang`
	pl.roleState.Resource = "born03_yanyuzhuang"
	pl.roleState.Position = [4]float64{100, 5, 200, 1.5}
	pl.roleState.JingMaiState.PowerLevel = 20
	catalog := s.sceneNPCCatalog(pl.roleState.Resource)
	pl.npcMu.Lock()
	pl.npcScene, pl.npcVisible = catalog.dir, map[uint32]bool{}
	pl.npcMu.Unlock()
	prevGap := sceneSwitchGap
	sceneSwitchGap = 5 * time.Millisecond
	t.Cleanup(func() { sceneSwitchGap = prevGap })
	// 进本读条同步调短（官服 3 秒；读条到点才建实例切图）。
	prevFlow := cloneFlowDuration
	cloneFlowDuration = 5 * time.Millisecond
	t.Cleanup(func() { cloneFlowDuration = prevFlow })
	door := progSpawn(t, catalog, "CloneDoorNpc00029")
	return s, pl, door
}

// waitCloneEnter 等读条到点（m26 → cloneEnterResume → 建实例）。
func waitCloneEnter(t *testing.T, s *Server, pl *Player) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if pl.cloneInst != nil {
			return
		}
		time.Sleep(2 * time.Millisecond)
	}
	t.Fatal("进本读条到点后仍未建实例")
}

// entryCapture 抓发给客户端的帧（快照读取，观察持续到测试结束）。
func entryCapture(t *testing.T) func() [][]byte {
	t.Helper()
	var sent [][]byte
	clientSendObserver = func(_ *Player, frame []byte) { sent = append(sent, frame) }
	t.Cleanup(func() { clientSendObserver = nil })
	return func() [][]byte {
		return append([][]byte(nil), sent...)
	}
}

// entryCustomFrames 从帧流里挑出指定号的 0x1E 自定义帧（解码形态）。
func entryCustomFrames(sent [][]byte, id int32) []entergen.CustomInbound {
	var out []entergen.CustomInbound
	for _, frame := range sent {
		if len(frame) == 0 || frame[0] != 0x1E {
			continue
		}
		msg, err := entergen.ParseCustomMessage(frame)
		if err != nil || len(msg.Values) == 0 || msg.Values[0].Type != 2 || msg.Values[0].Int32 != id {
			continue
		}
		out = append(out, msg)
	}
	return out
}

// entryRecordFrames 数指定记录的全域（target=2）0x11/0x12 帧数。
func entryRecordFrames(sent [][]byte, opcode byte, recordIndex uint16) int {
	n := 0
	for _, frame := range sent {
		if len(frame) < 14 || frame[0] != opcode || frame[1] != 2 {
			continue
		}
		if binary.LittleEndian.Uint16(frame[10:12]) == recordIndex {
			n++
		}
	}
	return n
}

func TestCloneDoorMenuAndEntry(t *testing.T) {
	s, pl, door := entryFixture(t)
	dump := entryCapture(t)
	// 点门：弹 214 菜单（档 1 开——cnt=clonescenedesc MaxPlayers1=2；档 2-4
	// 关链缺席 cnt=0）。
	if !s.cloneDoorMenu(pl, door) {
		t.Fatal("cloneDoorMenu 未消费点击")
	}
	menus := entryCustomFrames(dump(), 214)
	if len(menus) != 1 {
		t.Fatalf("应推一帧 214: %d", len(menus))
	}
	menu := menus[0]
	if menu.Values[1].Type != 8 || menu.Values[1].Raw != doorIdent(door) {
		t.Errorf("214 npcid 应是门的 PERSISTID")
	}
	if menu.Values[2].Text != `ini\scene\progdun` {
		t.Errorf("214 配置串: %q", menu.Values[2].Text)
	}
	want := []int32{2, 1, 0, 2, 0, 3, 0, 4}
	for i, v := range want {
		if got := menu.Values[3+i].Int32; got != v {
			t.Errorf("214 cnt/fun[%d]=%d want %d", i, got, v)
		}
	}
	// 选档 112：m25 读条 → m26 → 215 关菜单（112 菜单路径）→ 切图；读条
	// 到点建实例（官服形，cloneFlowDuration 已调短）。
	frame, err := entergen.CustomMessageFrame(112,
		entergen.CustomObject(door.ObjectID, door.OwnerID), entergen.CustomInt(1))
	if err != nil {
		t.Fatal(err)
	}
	if !s.clientCustom(pl, frame) {
		t.Fatal("112 被拒")
	}
	if pl.cloneInst != nil {
		t.Fatal("读条未到点不应先建实例")
	}
	if got := entryCustomFrames(dump(), 25); len(got) != 1 {
		t.Fatalf("应推一帧 m25 读条: %d", len(got))
	} else {
		if v := got[0].Values[1].Int32; v != 3000 {
			t.Errorf("m25 首参应 3000: %d", v)
		}
		if got[0].Values[2].Text != "flow_prepare" || got[0].Values[3].Text != "transclone_flow" {
			t.Errorf("m25 读条名: %q/%q", got[0].Values[2].Text, got[0].Values[3].Text)
		}
	}
	// 读条在途再点进本：拒（不重复 m25、不重复扣次）。
	before := len(dump())
	if !s.clientCustom(pl, frame) {
		t.Fatal("读条在途的二次 112 被误拒为协议错误")
	}
	if len(dump()) != before {
		t.Error("读条在途的二次进本应零应答")
	}
	waitCloneEnter(t, s, pl)
	inst := pl.cloneInst
	if got := entryCustomFrames(dump(), 26); len(got) != 1 {
		t.Errorf("读条到点应发一帧 m26: %d", len(got))
	}
	if got := entryCustomFrames(dump(), 215); len(got) != 1 {
		t.Errorf("应推一帧 215 关菜单: %d", len(got))
	}
	if pending := waitSwitchReady(t, s, pl); pending != nil {
		s.reentryReady(pl, pending)
	}
	if inst.timerRow != true {
		t.Error("进场簇应已推倒计时行")
	}
	sent := dump()
	// m2 时间同步（就绪信息簇首帧；倒计时的时间基准）。
	if got := entryCustomFrames(sent, 2); len(got) == 0 {
		t.Error("就绪簇应带 m2 custom_asyn_time")
	} else if got[0].Values[1].Int64 <= 11644473600000 {
		t.Errorf("m2 应是 FILETIME 毫秒: %d", got[0].Values[1].Int64)
	}
	// 倒计时行（全局域 target=2 的 0x11 记录 362）：进场簇单推一次、
	// 不配 250（官服形，暮色抓包差异 6）。
	idx := uint16(clientdata.MustRecordIndexByName("Time_Limit_Form_Rec"))
	if n := entryRecordFrames(sent, 0x11, idx); n != 1 {
		t.Errorf("倒计时行应推一次: %d", n)
	}
	if got := entryCustomFrames(sent, 250); len(got) != 0 {
		t.Errorf("进场不应配 250: %d", len(got))
	}
	// 0x0B 七属性官服形（Name/MaxVisuals=100/ConfigID/Resource/ID/SourceID/
	// Level）。
	if err := assertCloneEntryFrameShape(sent); err != nil {
		t.Error(err)
	}
	// 0x0F 五属性重推（就绪簇尾、记录行族之后）。
	if n := countCloneScenePropFrames(sent, 5); n != 1 {
		t.Errorf("0x0F 五属性重推应一次: %d", n)
	}
	// 进本收尾簇：m254 / m251 在 0x0C 之前。
	if got := entryCustomFrames(sent, 254); len(got) != 1 {
		t.Errorf("进本收尾簇应带 m254: %d", len(got))
	}
	if got := entryCustomFrames(sent, 251); len(got) != 1 {
		t.Errorf("进本收尾簇应带 m251: %d", len(got))
	}
	// 离开（84-5）：撤行、回锚点、销毁实例。
	leave, err := entergen.CustomMessageFrame(84, entergen.CustomInt(5))
	if err != nil {
		t.Fatal(err)
	}
	if !s.clientCustom(pl, leave) {
		t.Fatal("84-5 被拒")
	}
	if pl.cloneInst != nil {
		t.Error("84-5 后实例应销毁")
	}
	if n := entryRecordFrames(dump(), 0x12, idx); n != 1 {
		t.Errorf("离开应撤倒计时行: %d", n)
	}
	waitSwitchQuiet(t, s, pl)
}

// assertCloneEntryFrameShape 找 0x0B 帧并按官服七属性断言（progdun 合成根：
// 属性数 7、MaxVisuals=100、ID＝2000+实例号、SourceID＝29（合成根只有
// [29] 一个变体节）、Level=1——「下标 u16 + 值」按字节序搜，避开逐属性
// 解析线型宽度）。
func assertCloneEntryFrameShape(sent [][]byte) error {
	for _, frame := range sent {
		if len(frame) < 15 || frame[0] != 0x0B {
			continue
		}
		if got := binary.LittleEndian.Uint16(frame[13:15]); got != 7 {
			return fmt.Errorf("0x0B 属性数应 7: %d", got)
		}
		// MaxVisuals(1468)=100：BC 05 64 00。
		if !bytes.Contains(frame, []byte{0xBC, 0x05, 0x64, 0x00}) {
			return fmt.Errorf("0x0B 缺 MaxVisuals=100")
		}
		// SourceID(1470)=29：BE 05 1D 00。
		if !bytes.Contains(frame, []byte{0xBE, 0x05, 0x1D, 0x00}) {
			return fmt.Errorf("0x0B 缺 SourceID=29")
		}
		// Level(1472)=1：C0 05 01。
		if !bytes.Contains(frame, []byte{0xC0, 0x05, 0x01}) {
			return fmt.Errorf("0x0B 缺 Level=1")
		}
		// ID(1469)=i32 2000+实例号（首实例 2001）：BD 05 D1 07 00 00。
		if !bytes.Contains(frame, []byte{0xBD, 0x05, 0xD1, 0x07, 0x00, 0x00}) {
			return fmt.Errorf("0x0B 缺 ID=2001")
		}
		return nil
	}
	return fmt.Errorf("没有 0x0B 帧")
}

// countCloneScenePropFrames 数指定属性数的 0x0F 帧个数。
func countCloneScenePropFrames(sent [][]byte, want uint16) int {
	n := 0
	for _, frame := range sent {
		if len(frame) < 3 || frame[0] != 0x0F {
			continue
		}
		if binary.LittleEndian.Uint16(frame[1:3]) == want {
			n++
		}
	}
	return n
}

// doorIdent 门 PERSISTID 的 8B 原始形态（214 首参对照用）。
func doorIdent(spawn npcfeed.Spawn) [8]byte {
	var raw [8]byte
	raw[0] = byte(spawn.ObjectID)
	raw[1] = byte(spawn.ObjectID >> 8)
	raw[2] = byte(spawn.ObjectID >> 16)
	raw[3] = byte(spawn.ObjectID >> 24)
	raw[4] = byte(spawn.OwnerID)
	raw[5] = byte(spawn.OwnerID >> 8)
	raw[6] = byte(spawn.OwnerID >> 16)
	raw[7] = byte(spawn.OwnerID >> 24)
	return raw
}

func TestCloneEntryValidation(t *testing.T) {
	s, pl, door := entryFixture(t)
	dump := entryCapture(t)
	send := func(id int32, values ...entergen.CustomValue) {
		t.Helper()
		frame, err := entergen.CustomMessageFrame(id, values...)
		if err != nil {
			t.Fatal(err)
		}
		s.clientCustom(pl, frame)
	}
	// 不是门的对象：拒（授权边界）。
	send(112, entergen.CustomObject(0x0E000001, 0x1001), entergen.CustomInt(1))
	if pl.cloneInst != nil {
		t.Error("陌生对象不应进本")
	}
	// 门对、档不对（档 2 关链缺席）：拒、无 215。
	send(112, entergen.CustomObject(door.ObjectID, door.OwnerID), entergen.CustomInt(2))
	if pl.cloneInst != nil {
		t.Error("未开放档不应进本")
	}
	if got := entryCustomFrames(dump(), 215); len(got) != 0 {
		t.Errorf("拒绝路径不应关菜单: %d", len(got))
	}
	// 实力不够（5 < 11）：拒、回 m1 80276（参数形 [2, 文案号]——Values[0]
	// 是 messageID，别多塞）。
	pl.roleState.JingMaiState.PowerLevel = 5
	send(112, entergen.CustomObject(door.ObjectID, door.OwnerID), entergen.CustomInt(1))
	if pl.cloneInst != nil {
		t.Error("实力不够不应进本")
	}
	if got := entryCustomFrames(dump(), 1); len(got) == 0 {
		t.Error("实力拒绝应回 m1 提示")
	} else {
		tip := got[len(got)-1]
		if len(tip.Values) != 3 || tip.Values[1].Type != 2 || tip.Values[1].Int32 != 2 ||
			tip.Values[2].Type != 6 || tip.Values[2].Text != "80276" {
			t.Errorf("m1 参数应 [2,'80276']: %+v", tip.Values)
		}
	}
	pl.roleState.JingMaiState.PowerLevel = 20
	// 84-5 不在场内：零应答（无异常、无帧）。
	before := len(dump())
	send(84, entergen.CustomInt(5))
	if pl.cloneInst != nil || len(dump()) != before {
		t.Error("不在场内的 84-5 应零应答")
	}
	// 84-4 列表进入（配置串＋难度）→ 读条到点进本（官服 84 路径全程不发
	// 215——菜单路径才发）。
	send(84, entergen.CustomInt(4), entergen.CustomString(`ini\scene\progdun`), entergen.CustomInt(1))
	waitCloneEnter(t, s, pl)
	if got := entryCustomFrames(dump(), 215); len(got) != 0 {
		t.Errorf("84-4 路径不应关菜单: %d", len(got))
	}
	// 已在实例里再发 84-4：拒。
	send(84, entergen.CustomInt(4), entergen.CustomString(`ini\scene\progdun`), entergen.CustomInt(1))
	if insts := s.cloneInstancesOf(); len(insts) != 1 {
		t.Errorf("重复进入不应再建实例: %d", len(insts))
	}
	waitSwitchQuiet(t, s, pl)
}

// TestClonePassClearsTimer 通关撤倒计时行。
func TestClonePassClearsTimer(t *testing.T) {
	s, pl, _ := entryFixture(t)
	dump := entryCapture(t)
	dest, _ := s.cloneSceneDestination("progdun")
	if err := s.cloneEnter(pl, dest, 1, "test"); err != nil {
		t.Fatal(err)
	}
	inst := pl.cloneInst
	if pending := waitSwitchReady(t, s, pl); pending != nil {
		s.reentryReady(pl, pending)
	}
	if !inst.timerRow {
		t.Fatal("进场簇应已推倒计时行")
	}
	idx := uint16(clientdata.MustRecordIndexByName("Time_Limit_Form_Rec"))
	catalog := s.sceneNPCCatalog(inst.key)
	for _, boss := range []string{"PBOSS1", "FB1", "FB2"} {
		spawn := progSpawn(t, catalog, boss)
		progKill(s, s.fighterFor(inst.key, spawn))
	}
	if !inst.passed {
		t.Fatal("三关杀完应通关")
	}
	if inst.timerRow {
		t.Error("通关后倒计时行应撤")
	}
	if n := entryRecordFrames(dump(), 0x12, idx); n != 1 {
		t.Errorf("通关应撤倒计时行: %d", n)
	}
}
