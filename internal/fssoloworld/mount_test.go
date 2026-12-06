package fssoloworld

// mount_test.go 新坐骑回归（设计书 docs/combat/坐骑系统模型设计书.md §七~§九；
// 官服帧序取证：资料\初始账号登陆-任务-入门 8032 线）。夹具模式沿用
// qinggong_test.go（技能三层树）与 itemuse_test.go（NINEYIN_ITEM_XML 微型产物）。

import (
	"bytes"
	"encoding/binary"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

// ---- 夹具 ----

// mountRideSkillsXML 注入 SkillNormal.xml 的五个骑术对象行（StaticData 用
// 真实号：21515 / 73 / 25 / 1558 / 836——冷却类别与官服一致）。
const mountRideSkillsXML = "" +
	"\t<Property ID=\"riding_start\" script=\"SkillNormal\" StaticData=\"21515\" ItemType=\"1000\" QTypeID=\"2\" Skill_Use_Limit=\"673\"/>\n" +
	"\t<Property ID=\"riding_dismount\" script=\"SkillNormal\" StaticData=\"73\" ItemType=\"1000\" QTypeID=\"2\"/>\n" +
	"\t<Property ID=\"riding_jiben\" script=\"SkillNormal\" StaticData=\"25\" ItemType=\"1000\" QTypeID=\"2\"/>\n" +
	"\t<Property ID=\"riding_chongci\" script=\"SkillNormal\" StaticData=\"1558\" ItemType=\"1000\" QTypeID=\"2\"/>\n" +
	"\t<Property ID=\"riding_chongfeng\" script=\"SkillNormal\" StaticData=\"836\" ItemType=\"1000\" QTypeID=\"2\"/>\n"

// mountShareTables 坐骑 share 表与 buff 族产物。
var mountShareTables = map[string]string{
	"share/ride/new_ride.ini": strings.Join([]string{
		"[9513]\nMountType=4\nConditionID=122041\nMountName=new_MOUNT_6_009\nSpeedQuality=10.5\nJumpQuality=7\nSwimQuality=7\nFallQuality=18\nMultiRide=1\nRideBuffer=buf_riding_01\nRideSkillID=riding_dismount,riding_jiben,riding_chongci,riding_chongfeng\ntype=cy\n",
		"[9584]\nMountType=16\nMountName=new_MOUNT_3_001\nSpeedQuality=9.6\nJumpQuality=5\nSwimQuality=5\nFallQuality=15\nRideBuffer=buf_riding_01\nRideSkillID=riding_dismount\ntype=zl\n",
		"[9568]\nMountType=1\nMountName=new_MOUNT_9_001\nSpeedQuality=6\nJumpQuality=3\nSwimQuality=3\nFallQuality=8\nRideBuffer=buf_riding_01\nRideSkillID=riding_dismount\ntype=ht\n",
	}, ""),
	"share/ride/new_ride_chest.ini": "[9568]\nMountItem=chest_wheel\nCollectItem=key_wheel\n" +
		// 9584 的 MountItem 指向非坐骑道具（money_bag）——护栏用例的坏配置。
		"[9584]\nMountItem=money_bag\nCollectItem=key_wheel\n",
	// 骑乘 / 冲刺 / 禁骑 buff 族（Buffer 对象行 → buff_static → 生命期行；
	// StaticData 用真实号 149 / 521 / 7793 / 12842）。
	"ini/Skill/Buff_New/Buffer.xml": "" +
		"<?xml version=\"1.0\" encoding=\"utf-8\"?>\n<Object>\n" +
		"\t<Property ID=\"buf_riding_01\" StaticData=\"149\"/>\n" +
		"\t<Property ID=\"buf_riding_spurt01\" StaticData=\"521\"/>\n" +
		"\t<Property ID=\"buf_riding_spurt03\" StaticData=\"7793\"/>\n" +
		"\t<Property ID=\"buff_forbid_ride\" StaticData=\"12842\"/>\n" +
		"</Object>\n",
	"ini/Skill/buff_static.xml": "" +
		"<?xml version=\"1.0\" encoding=\"utf-8\"?>\n<Object>\n" +
		"\t<Property ID=\"149\" Category=\"1\" MinVarPropNo=\"149\" MaxVarPropNo=\"149\"/>\n" +
		"\t<Property ID=\"521\" Category=\"1\" MinVarPropNo=\"521\" MaxVarPropNo=\"521\"/>\n" +
		"\t<Property ID=\"7793\" Category=\"1\" MinVarPropNo=\"7793\" MaxVarPropNo=\"7793\"/>\n" +
		"\t<Property ID=\"12842\" Category=\"1\" MinVarPropNo=\"12842\" MaxVarPropNo=\"12842\"/>\n" +
		"</Object>\n",
	"ini/Skill/Buff_VarProp/Buffer.xml": "" +
		"<?xml version=\"1.0\" encoding=\"utf-8\"?>\n<Object>\n" +
		"\t<Property ID=\"149\"/>\n" +
		"\t<Property ID=\"521\" LifeTime=\"10000\"/>\n" +
		"\t<Property ID=\"7793\" LifeTime=\"10000\"/>\n" +
		"\t<Property ID=\"12842\" LifeTime=\"3000\"/>\n" +
		"</Object>\n",
}

// writeMountWorldTree 技能三层夹具（拷 skilldata/testdata/Skill 后注入骑术）＋
// 坐骑 share 表。
func writeMountWorldTree(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	src := filepath.Join("..", "skilldata", "testdata", "Skill")
	err := filepath.WalkDir(src, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		text := string(data)
		switch filepath.ToSlash(rel) {
		case "Skill_New/SkillNormal.xml":
			text = strings.Replace(text, "</Object>", mountRideSkillsXML+"</Object>", 1)
		case "skill_static.xml":
			text = strings.Replace(text, "</Object>",
				"\t<Property ID=\"21515\" MinVarPropNo=\"430281\" MaxVarPropNo=\"430281\" CoolDownCategory=\"15140\" TargetType=\"8\" TaoLu=\"tl_default\" NoLimit=\"1\" CanAirUse=\"1\" UsingCanMove=\"1\" IsDamage=\"0\"/>\n"+
					"\t<Property ID=\"73\" MinVarPropNo=\"1441\" MaxVarPropNo=\"1441\" CoolDownCategory=\"2088\" TargetType=\"2\" TaoLu=\"riding\" IsDamage=\"0\"/>\n"+
					"\t<Property ID=\"25\" MinVarPropNo=\"481\" MaxVarPropNo=\"481\" CoolDownCategory=\"2737\" TargetType=\"2\" TaoLu=\"riding\" IsDamage=\"0\"/>\n"+
					"\t<Property ID=\"1558\" MinVarPropNo=\"31141\" MaxVarPropNo=\"31141\" CoolDownCategory=\"3261\" TargetType=\"2\" TaoLu=\"riding\" IsDamage=\"0\"/>\n"+
					"\t<Property ID=\"836\" MinVarPropNo=\"16701\" MaxVarPropNo=\"16701\" CoolDownCategory=\"3465\" TargetType=\"2\" TaoLu=\"riding\" IsDamage=\"0\"/>\n"+
					"</Object>", 1)
		case "Skill_VarProp/SkillNormal.xml":
			text = strings.Replace(text, "</Object>",
				"\t<Property ID=\"430281\" CoolDownTime=\"20000\"/>\n"+
					"\t<Property ID=\"1441\"/>\n"+
					"\t<Property ID=\"481\" CoolDownTime=\"60000\"/>\n"+
					"\t<Property ID=\"31141\" CoolDownTime=\"3000\"/>\n"+
					"\t<Property ID=\"16701\" CoolDownTime=\"180000\"/>\n"+
					"</Object>", 1)
		}
		dst := filepath.Join(root, "ini", "Skill", rel)
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			return err
		}
		return os.WriteFile(dst, []byte(text), 0o644)
	})
	if err != nil {
		t.Fatalf("拷技能夹具: %v", err)
	}
	for rel, content := range mountShareTables {
		dst := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(dst, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

// writeMountItemTree 物品微型产物（NINEYIN_ITEM_XML）。
func writeMountItemTree(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	write := func(name, body string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("path_config.xml", `<Object><Property ID="1" Type="ItemUse" Path="ItemUse.xml"/></Object>`)
	write("ItemUse.xml", `<Object>
	<Property ID="mount_7d" script="Mount" ItemType="200" ViewID="1" Name="绝地（7天）" IsNewRideItem="1" ArtPack="9513" ValidTime="7" ValidType="2" MountType="4" CoolDownCategory="24044" CoolDownTime="20000" MaxAmount="1"/>
	<Property ID="mount_perm" script="Mount" ItemType="200" ViewID="1" Name="永久坐骑" IsNewRideItem="1" ArtPack="9584" MountType="16" CoolDownCategory="24044" CoolDownTime="20000" MaxAmount="1"/>
	<Property ID="chest_wheel" script="Mount" ItemType="200" ViewID="1" Name="玄机仙轮" IsNewRideItem="1" ArtPack="9568" ValidTime="30" ValidType="2" MountType="1" CoolDownCategory="24044" CoolDownTime="20000" MaxAmount="1"/>
	<Property ID="key_wheel" script="ToolItem" ItemType="1200" ViewID="1" Name="玄机仙轮钥匙"/>
	<Property ID="mount_old" script="Mount" ItemType="200" ViewID="1" Name="旧式坐骑" ArtPack="9500"/>
	<Property ID="money_bag" script="CapitalItem" ItemType="37" ViewID="1" Name="钱袋" FuncPack="1" CapitalType="1" CapitalValue="500" CoolDownCategory="24001" CoolDownTime="1000" MaxAmount="1"/>
</Object>`)
	write("item_func_static.xml", `<Object><Property ID="1" PrepareTime="1000"/></Object>`)
	t.Setenv("NINEYIN_ITEM_XML", dir)
	resetItemCatalog()
	return dir
}

// mountResetCatalogs 坐骑 / 技能目录都是进程级缓存：换数据根要强制重装。
func mountResetCatalogs() {
	mountCatalogOnce = sync.Once{}
	mountCatalogSet = nil
	cardResetSkillCatalog()
}

// newMountFixture 已学骑术精通的男号（riding_start Level 1）。
func newMountFixture(t *testing.T) (*Server, *Player, *qgFakeTimers) {
	t.Helper()
	t.Setenv("NINEYIN_DATA_ROOT", writeMountWorldTree(t))
	writeMountItemTree(t)
	mountResetCatalogs()
	t.Cleanup(mountResetCatalogs)
	s := newNpcTestServer(t)
	pl := s.players.AddPlayer(9, 0, "")
	pl.State, pl.haveRoleState, pl.entryReady = PlOnline, true, true
	pl.roleState.Sex = 1
	pl.roleState.Skills = []rolestate.StarterSkill{{ConfigID: "riding_start", Level: 1}}
	if s.mountCatalogOf() == nil {
		t.Fatal("坐骑目录应从夹具装载")
	}
	if s.skillCatalog() == nil {
		t.Fatal("技能目录应从夹具装载（冷却行依赖它）")
	}
	timers := &qgFakeTimers{}
	timers.install(t)
	return s, pl, timers
}

// mountCapture 帧捕获（take 取走累积帧；只记本夹具玩家）。
type mountCapture struct{ out *[][]byte }

func mountCaptureOf(t *testing.T) *mountCapture {
	t.Helper()
	var frames [][]byte
	prev := clientSendObserver
	clientSendObserver = func(pl *Player, frame []byte) { frames = append(frames, frame) }
	t.Cleanup(func() { clientSendObserver = prev })
	return &mountCapture{out: &frames}
}

func (c *mountCapture) take() [][]byte {
	frames := *c.out
	*c.out = nil
	return frames
}

// ---- 小工具 ----

// mountCustomIDs 帧序里的 0x1E 自定义消息号（按帧序）。
func mountCustomIDs(t *testing.T, frames [][]byte) []int32 {
	t.Helper()
	var ids []int32
	for _, frame := range frames {
		if len(frame) < 7 || frame[0] != 0x1E {
			continue
		}
		if count := binary.LittleEndian.Uint16(frame[1:]); count < 1 {
			continue
		}
		// 首值＝消息号（类型标签在 [3]：2=i32 / 3=i64，值在 [4]）。
		if len(frame) < 8 || (frame[3] != 2 && frame[3] != 3) {
			continue
		}
		ids = append(ids, int32(binary.LittleEndian.Uint32(frame[4:])))
	}
	return ids
}

// mountHasCustom 帧序里是否有某个自定义消息号。
func mountHasCustom(t *testing.T, frames [][]byte, id int32) bool {
	t.Helper()
	for _, got := range mountCustomIDs(t, frames) {
		if got == id {
			return true
		}
	}
	return false
}

// mountOwned 激活一头并勾选（直接落档：跳过 31/266 流程的上马用例前置）。
func mountOwned(s *Server, pl *Player, art int32, days int32, selected bool) {
	rolestate.MountInsertOwned(&pl.roleState, rolestate.OwnedMount{ArtPack: art, DaysLeft: days, Selected: selected})
	_ = s
}

// rideMsg m961 / m266 的消息构造。
func rideMsg(id int32, values ...entergen.CustomInboundValue) entergen.CustomInbound {
	return customMsg(id, values...)
}

// rideCastMsg m211 短式 10 值。
func rideCastMsg(skill string) entergen.CustomInbound {
	return entergen.CustomInbound{Values: []entergen.CustomInboundValue{
		customInt(211), customStr(skill),
		customDouble(496.7), customDouble(24.1), customDouble(871.4), customDouble(-1.07),
		customDouble(0), customDouble(0), customDouble(0), customStr(""),
	}}
}

// ---- 激活 · 勾选 · 宝箱 ----

// 右键坐骑道具只回 m240（不读条不扣件）；两次右击同形；确认后 0x11 行＋
// m1 提示＋扣件 0x19（官服 438.060 / 444.929 / 447.673）。
func TestMountItemUseAndConfirmActivation(t *testing.T) {
	s, pl, _ := newMountFixture(t)
	frames := mountCaptureOf(t)
	st := &pl.roleState
	st.BagItems = []rolestate.BagItem{
		{Slot: 13, ConfigID: "mount_7d", ItemType: 200, ViewID: 1, Amount: 1, MaxAmount: 1, Seq: 1},
	}
	s.dispatchCustom(pl, useMsg(2, 13, 1))
	if got := mountCustomIDs(t, frames.take()); len(got) != 1 || got[0] != 240 {
		t.Fatalf("首次右击应只回 m240，得 %v", got)
	}
	s.dispatchCustom(pl, useMsg(2, 13, 1))
	if got := mountCustomIDs(t, frames.take()); len(got) != 1 || got[0] != 240 {
		t.Fatalf("二次右击应仍只回 m240，得 %v", got)
	}
	if len(st.BagItems) != 1 {
		t.Fatalf("确认前不应扣件：%+v", st.BagItems)
	}
	// 确认激活。
	s.dispatchCustom(pl, rideMsg(266, customInt(1)))
	confirm := frames.take()
	if len(confirm) < 3 || confirm[0][0] != 0x11 || confirm[1][0] != 0x1E {
		t.Fatalf("确认帧序应 0x11 行 → m1 提示 → 扣件：% x", opOf(confirm))
	}
	if binary.LittleEndian.Uint16(confirm[0][10:]) != entergen.RecordNewRide {
		t.Fatalf("0x11 不是 NewRideRec：%d", binary.LittleEndian.Uint16(confirm[0][10:]))
	}
	if !mountHasCustom(t, confirm, 1) || !bytes.Contains(confirm[1], []byte(rideTipGained)) {
		t.Fatalf("缺激活提示 m1：% x", confirm[1])
	}
	if len(st.BagItems) != 0 {
		t.Fatalf("确认后道具应被消耗：%+v", st.BagItems)
	}
	if len(st.Mounts) != 1 || st.Mounts[0].ArtPack != 9513 || st.Mounts[0].DaysLeft != 7 {
		t.Fatalf("激活后存档 %+v", st.Mounts)
	}
	// 已拥有同号再确认：零应答（A2；pending 已清）。
	s.dispatchCustom(pl, rideMsg(266, customInt(1)))
	if got := frames.take(); len(got) != 0 {
		t.Fatalf("无 pending 的 266[1] 应零应答，得 %d 帧", len(got))
	}
}

// 勾选 / 取消：0x13 单格 col3（官服 454.141 → 454.178；第三值是线上浮点）。
func TestMountSelectToggle(t *testing.T) {
	s, pl, _ := newMountFixture(t)
	frames := mountCaptureOf(t)
	st := &pl.roleState
	rolestate.MountInsertOwned(st, rolestate.OwnedMount{ArtPack: 9513, DaysLeft: 7})
	// 未拥有：零应答。
	s.dispatchCustom(pl, rideMsg(266, customInt(2), customInt(9100), customDouble(1)))
	if got := frames.take(); len(got) != 0 {
		t.Fatalf("未拥有的勾选应零应答，得 %d 帧", len(got))
	}
	s.dispatchCustom(pl, rideMsg(266, customInt(2), customInt(9513), customDouble(1)))
	grid := frames.take()
	if len(grid) != 1 || grid[0][0] != 0x13 {
		t.Fatalf("勾选应单帧 0x13：% x", opOf(grid))
	}
	if binary.LittleEndian.Uint16(grid[0][10:]) != entergen.RecordNewRide ||
		binary.LittleEndian.Uint16(grid[0][14:]) != 0 || grid[0][16] != 3 || grid[0][17] != 1 {
		t.Fatalf("勾选格应为 row0 col3=1：% x", grid[0][10:])
	}
	if !st.Mounts[0].Selected {
		t.Fatal("存档勾选位应置位")
	}
	s.dispatchCustom(pl, rideMsg(266, customInt(2), customInt(9513), customInt(0)))
	grid = frames.take()
	if len(grid) != 1 || grid[0][17] != 0 {
		t.Fatalf("取消勾选格应为 col3=0：% x", grid[0][10:])
	}
	if st.Mounts[0].Selected {
		t.Fatal("存档勾选位应清零")
	}
}

// 宝箱激活（A4）：扣 CollectItem、落行、提示；无钥匙零应答。
func TestMountChestActivate(t *testing.T) {
	s, pl, _ := newMountFixture(t)
	frames := mountCaptureOf(t)
	st := &pl.roleState
	// 没有钥匙：零应答。
	s.dispatchCustom(pl, rideMsg(266, customInt(3), customInt(9568)))
	if got := frames.take(); len(got) != 0 {
		t.Fatalf("无钥匙的宝箱激活应零应答，得 %d 帧", len(got))
	}
	st.BagItems = []rolestate.BagItem{
		{Slot: 7, ConfigID: "key_wheel", ItemType: 1200, ViewID: 1, Amount: 2, MaxAmount: 9, Seq: 1},
	}
	s.dispatchCustom(pl, rideMsg(266, customInt(3), customInt(9568)))
	got := frames.take()
	if len(got) < 3 || got[0][0] != 0x11 || !mountHasCustom(t, got, 1) {
		t.Fatalf("宝箱激活帧序异常：% x", opOf(got))
	}
	if len(st.BagItems) != 1 || st.BagItems[0].Amount != 1 {
		t.Fatalf("钥匙应只扣 1 件：%+v", st.BagItems)
	}
	if len(st.Mounts) != 1 || st.Mounts[0].ArtPack != 9568 || st.Mounts[0].DaysLeft != 30 {
		t.Fatalf("宝箱激活后存档 %+v", st.Mounts)
	}
}

// 宝箱表的 MountItem 指向非坐骑道具（mountItemOf 回 nil 的护栏；2026-12-04
// 审查补——真实树宝箱表可能指着旧配置，直解引用会挂事件循环）。
func TestMountChestBadMountItem(t *testing.T) {
	s, pl, _ := newMountFixture(t)
	frames := mountCaptureOf(t)
	st := &pl.roleState
	st.BagItems = []rolestate.BagItem{
		{Slot: 7, ConfigID: "key_wheel", ItemType: 1200, ViewID: 1, Amount: 1, MaxAmount: 9, Seq: 1},
	}
	s.dispatchCustom(pl, rideMsg(266, customInt(3), customInt(9584)))
	if got := frames.take(); len(got) != 0 {
		t.Fatalf("MountItem 非坐骑道具应零应答，得 %d 帧", len(got))
	}
	if len(st.BagItems) != 1 || st.BagItems[0].Amount != 1 {
		t.Fatalf("坏配置不应扣件：%+v", st.BagItems)
	}
	if len(st.Mounts) != 0 {
		t.Fatalf("坏配置不应落行：%+v", st.Mounts)
	}
}

// 过期未结算的行不吞激活：266[1] 判「已拥有」前先结算时效（2026-12-04 审查补）。
func TestMountConfirmAfterExpiry(t *testing.T) {
	s, pl, _ := newMountFixture(t)
	frames := mountCaptureOf(t)
	st := &pl.roleState
	st.BagItems = []rolestate.BagItem{
		{Slot: 13, ConfigID: "mount_7d", ItemType: 200, ViewID: 1, Amount: 1, MaxAmount: 1, Seq: 1},
	}
	today := rolestate.OLEDayOf(time.Now())
	rolestate.MountInsertOwned(st, rolestate.OwnedMount{ArtPack: 9513, DaysLeft: 1, ActivatedDay: today - 3})
	s.dispatchCustom(pl, useMsg(2, 13, 1))
	frames.take() // m240
	s.dispatchCustom(pl, rideMsg(266, customInt(1)))
	confirm := frames.take()
	dels, adds := 0, 0
	for _, f := range confirm {
		// 只数 NewRideRec 的行帧（尾部的 0x11/0x13 是 24044 道具冷却行）。
		switch f[0] {
		case 0x12:
			if binary.LittleEndian.Uint16(f[10:]) == entergen.RecordNewRide {
				dels++
			}
		case 0x11:
			if binary.LittleEndian.Uint16(f[10:]) == entergen.RecordNewRide {
				adds++
			}
		}
	}
	if dels != 1 || adds != 1 {
		t.Fatalf("过期行应先 0x12 删再 0x11 新行，得 删 %d / 增 %d：% x", dels, adds, opOf(confirm))
	}
	if len(st.BagItems) != 0 {
		t.Fatalf("确认后道具应被消耗：%+v", st.BagItems)
	}
	if len(st.Mounts) != 1 || st.Mounts[0].ArtPack != 9513 || st.Mounts[0].DaysLeft != 7 || st.Mounts[0].ActivatedDay != 0 {
		t.Fatalf("过期重激活后存档 %+v", st.Mounts)
	}
}

// ---- 上马 · 下马 ----

// 闸门链：未学骑术零应答（官服 68.547）；无勾选坐骑 m1[condition003]＋m707[9032]
// （403.584）；受理簇（CurSkillID → CanNoLimit → 冷却行 → m20，2074.809）；
// 1750ms 后上马帧组（457.464 的序：CurSkillID="" → CanNoLimit=0 → NewRideID →
// Mount → 槽串 → m169 → 四速 → 三覆盖 → m239 → 首骑两格 0x13）；骑乘中再按
// 9032（A7）。
func TestRideStartLifecycle(t *testing.T) {
	s, pl, timers := newMountFixture(t)
	frames := mountCaptureOf(t)
	st := &pl.roleState
	// 未学骑术：零应答。
	pl.roleState.Skills = nil
	s.dispatchCustom(pl, rideMsg(266, customInt(4)))
	if got := frames.take(); len(got) != 0 {
		t.Fatalf("未学骑术应零应答，得 %d 帧", len(got))
	}
	pl.roleState.Skills = []rolestate.StarterSkill{{ConfigID: "riding_start", Level: 1}}
	// 有骑术没勾选坐骑：m1[2,condition003] + m707[9032]。
	s.dispatchCustom(pl, rideMsg(266, customInt(4)))
	reject := frames.take()
	if !mountHasCustom(t, reject, 1) || !mountHasCustom(t, reject, 707) ||
		!bytes.Contains(reject[0], []byte(rideTipNoMount)) {
		t.Fatalf("无坐骑拒绝簇异常：% x", opOf(reject))
	}
	// 勾选后受理。
	mountOwned(s, pl, 9513, 7, true)
	s.dispatchCustom(pl, rideMsg(266, customInt(4)))
	accept := frames.take()
	if _, id, ok := qgaProp(t, accept, "CurSkillID"); !ok || id != "riding_start" {
		t.Fatalf("受理簇缺 CurSkillID：% x", opOf(accept))
	}
	if _, can, ok := qgaProp(t, accept, "CurSkillCanNoLimit"); !ok || can != "1" {
		t.Fatalf("受理簇缺 CurSkillCanNoLimit=1")
	}
	if !mountHasCustom(t, accept, 20) {
		t.Fatalf("受理簇缺 m20（CS_single_mz2）")
	}
	if !bytes.Contains(accept[len(accept)-1], []byte("CS_single_mz2")) {
		t.Fatalf("m20 动作名异常：% x", accept[len(accept)-1])
	}
	if !pl.ride.casting {
		t.Fatal("受理后应处于 casting 窗")
	}
	// 受理窗内再按：出招中 9033。
	s.dispatchCustom(pl, rideMsg(266, customInt(4)))
	busy := frames.take()
	if !mountHasCustom(t, busy, 707) || !bytes.Contains(busy[0], binary.LittleEndian.AppendUint32(nil, 9033)) {
		t.Fatalf("受理窗内再按应 9033：% x", opOf(busy))
	}
	// 1750ms 到点：上马帧组。
	timers.fire()
	group := frames.take()
	order := []string{"CurSkillID", "CurSkillCanNoLimit", "NewRideID", "CurRiderType", "Mount"}
	last := -1
	for _, name := range order {
		at, _, ok := qgaProp(t, group, name)
		if !ok {
			t.Fatalf("上马帧组缺 %s：% x", name, opOf(group))
		}
		if at <= last {
			t.Fatalf("上马帧组 %s 顺序错位（at=%d last=%d）", name, at, last)
		}
		last = at
	}
	if _, mv, _ := qgaProp(t, group, "MoveSpeed"); mv != "10.5" {
		t.Fatalf("骑乘 MoveSpeed 应 10.5，得 %s", mv)
	}
	if _, jump, _ := qgaProp(t, group, "JumpSpeed"); jump != "7" {
		t.Fatalf("骑乘 JumpSpeed 应 7，得 %s", jump)
	}
	if _, fall, _ := qgaProp(t, group, "DropHeightPub"); fall != "18" {
		t.Fatalf("骑乘 DropHeightPub 应 18，得 %s", fall)
	}
	if !mountHasCustom(t, group, 239) {
		t.Fatal("上马帧组缺 m239")
	}
	if !mountHasCustom(t, group, 169) {
		t.Fatal("上马帧组缺 m169（buf_riding_01 挂）")
	}
	if !s.qgHasBuff(pl, buffRiding01) {
		t.Fatal("战斗列表应有 buf_riding_01")
	}
	if !pl.ride.mounted || !s.playerRiding(pl) || pl.ride.casting {
		t.Fatalf("上马后会话态异常 mounted=%v casting=%v", pl.ride.mounted, pl.ride.casting)
	}
	// 首次骑上：col1 收一天、col2 写激活日（两帧 0x13）。
	if st.Mounts[0].DaysLeft != 6 {
		t.Fatalf("首骑应把天数收成 6，得 %d", st.Mounts[0].DaysLeft)
	}
	today := rolestate.OLEDayOf(time.Now())
	if st.Mounts[0].ActivatedDay != today {
		t.Fatalf("首骑应写激活日 %v，得 %v", today, st.Mounts[0].ActivatedDay)
	}
	grids := 0
	for _, frame := range group {
		if len(frame) >= 16 && frame[0] == 0x13 &&
			binary.LittleEndian.Uint16(frame[10:]) == entergen.RecordNewRide {
			grids++
		}
	}
	if grids != 2 {
		t.Fatalf("首骑应有 col1/col2 两帧 0x13，得 %d", grids)
	}
	// 骑乘中再按坐骑键：9032（A7）。
	s.dispatchCustom(pl, rideMsg(266, customInt(4)))
	again := frames.take()
	if !mountHasCustom(t, again, 707) || !bytes.Contains(again[0], binary.LittleEndian.AppendUint32(nil, 9032)) {
		t.Fatalf("骑乘中再按应 9032：% x", opOf(again))
	}
}

// m211 'riding_start' 与坐骑键同一条链（官服 455.708 受理簇逐帧相同）。
func TestRide211RoutesToStartRequest(t *testing.T) {
	s, pl, timers := newMountFixture(t)
	frames := mountCaptureOf(t)
	mountOwned(s, pl, 9513, 7, true)
	s.handleSkillCast(pl, rideCastMsg("riding_start"))
	accept := frames.take()
	if _, id, ok := qgaProp(t, accept, "CurSkillID"); !ok || id != "riding_start" {
		t.Fatalf("m211 上马应走同一受理簇：% x", opOf(accept))
	}
	timers.fire()
	group := frames.take()
	if !mountHasCustom(t, group, 239) || !pl.ride.mounted {
		t.Fatalf("m211 上马帧组异常 mounted=%v", pl.ride.mounted)
	}
}

// 下马技（官服 2083.590）：CurSkillID → CurSkillTarget=self → m205 →
// CurSkillID="" → 下马帧组（Mount="" → m169 摘 → 槽串清 → 四速 0 → 三基值 →
// m242 → NewRideID=0 → m242）→ CurSkillTarget=0。
func TestRideDismountSkill(t *testing.T) {
	s, pl, timers := newMountFixture(t)
	frames := mountCaptureOf(t)
	mountOwned(s, pl, 9513, 6, true)
	s.rideStartRequest(pl)
	frames.take()
	timers.fire()
	frames.take() // 上马帧组
	s.dispatchCustom(pl, rideMsg(961, customStr("riding_dismount")))
	got := frames.take()
	if _, id, ok := qgaProp(t, got, "CurSkillID"); !ok || id != "riding_dismount" {
		t.Fatalf("下马技缺 CurSkillID：% x", opOf(got))
	}
	if !mountHasCustom(t, got, 205) || !mountHasCustom(t, got, 169) ||
		!mountHasCustom(t, got, 242) || mountHasCustom(t, got, 239) {
		t.Fatalf("下马技帧序异常（应有 m205/m169 摘/m242×2，无 m239）：%v", mountCustomIDs(t, got))
	}
	if _, mv, _ := qgaProp(t, got, "MoveSpeed"); mv != "3.9" {
		t.Fatalf("下马应回基值 MoveSpeed 3.9，得 %s", mv)
	}
	if _, cur, _ := qgaProp(t, got, "NewRideID"); cur != "0" {
		t.Fatalf("下马应 NewRideID=0，得 %s", cur)
	}
	if pl.ride.mounted || s.qgHasBuff(pl, buffRiding01) {
		t.Fatal("下马后应退出骑乘态并摘 buff")
	}
}

// ---- 骑术 ----

// jiben：冷却行＋m205＋spurt01 挂（官服 2102.915；A6 不改速度）。
func TestRideSkillJiben(t *testing.T) {
	s, pl, timers := newMountFixture(t)
	frames := mountCaptureOf(t)
	mountOwned(s, pl, 9513, 6, true)
	s.rideStartRequest(pl)
	frames.take()
	timers.fire()
	frames.take()
	s.dispatchCustom(pl, rideMsg(961, customStr("riding_jiben")))
	got := frames.take()
	if !mountHasCustom(t, got, 205) || !mountHasCustom(t, got, 169) {
		t.Fatalf("jiben 应有 m205 与 m169 挂：%v", mountCustomIDs(t, got))
	}
	if !s.qgHasBuff(pl, buffRidingSpurt01) {
		t.Fatal("jiben 应挂 buf_riding_spurt01")
	}
	// A6：不改 MountRunSpeedAdd / MoveSpeed（数值无数据来源）。
	for _, name := range []string{"MountRunSpeedAdd", "MoveSpeed"} {
		if _, _, ok := qgaProp(t, got, name); ok {
			t.Fatalf("A6 建议面：jiben 不应改 %s", name)
		}
	}
	// 收招清 CurSkillID：取末帧（首帧是受理时的 riding_jiben）。
	lastCur := ""
	for _, frame := range got {
		if len(frame) >= 12 && frame[0] == 0x10 {
			if _, cur, ok := qgaProp(t, [][]byte{frame}, "CurSkillID"); ok {
				lastCur = cur
			}
		}
	}
	if lastCur != "" {
		t.Fatalf("jiben 收招后 CurSkillID 应清空，得 %q", lastCur)
	}
}

// chongci：通用形（m205 收，无 buff）；chongfeng：起手 1.3 秒（State/
// CantMove/LogicState）后收＋spurt03；冷却中再按 m1[2,9009]（官服 2109.612）。
func TestRideSkillChongciAndChongfeng(t *testing.T) {
	s, pl, timers := newMountFixture(t)
	frames := mountCaptureOf(t)
	mountOwned(s, pl, 9513, 6, true)
	s.rideStartRequest(pl)
	frames.take()
	timers.fire()
	frames.take()
	// 冲刺：无 buff、无状态帧。
	s.dispatchCustom(pl, rideMsg(961, customStr("riding_chongci")))
	got := frames.take()
	if !mountHasCustom(t, got, 205) || mountHasCustom(t, got, 169) {
		t.Fatalf("chongci 应只有 m205：%v", mountCustomIDs(t, got))
	}
	// 冷却 3 秒内再按：m1[2,9009]。
	s.dispatchCustom(pl, rideMsg(961, customStr("riding_chongci")))
	if cd := frames.take(); !bytes.Contains(cd[0], []byte("9009")) {
		t.Fatalf("冷却中再按应 m1[2,9009]：% x", cd[0])
	}
	// 冲锋：起手簇带 State/CantMove/LogicState。
	s.dispatchCustom(pl, rideMsg(961, customStr("riding_chongfeng")))
	stage := frames.take()
	if _, state, ok := qgaProp(t, stage, "State"); !ok || state != "ride_endlong" {
		t.Fatalf("冲锋起手应 State=ride_endlong：% x", opOf(stage))
	}
	if _, cant, ok := qgaProp(t, stage, "CantMove"); !ok || cant != "1" {
		t.Fatal("冲锋起手应 CantMove=1")
	}
	if mountHasCustom(t, stage, 205) {
		t.Fatal("冲锋起手段不应有 m205")
	}
	// 起手中再按（出招中）：m1[2,9009]。
	s.dispatchCustom(pl, rideMsg(961, customStr("riding_chongfeng")))
	if busy := frames.take(); !bytes.Contains(busy[0], []byte("9009")) {
		t.Fatalf("起手中再按应 9009：% x", busy[0])
	}
	// 1.3 秒收：CantMove=0 → m205 → State="" → spurt03 挂。
	timers.fire()
	fin := frames.take()
	if !mountHasCustom(t, fin, 205) || !mountHasCustom(t, fin, 169) {
		t.Fatalf("冲锋收段应有 m205 与 m169：%v", mountCustomIDs(t, fin))
	}
	if _, cant, _ := qgaProp(t, fin, "CantMove"); cant != "0" {
		t.Fatal("冲锋收段应 CantMove=0")
	}
	if !s.qgHasBuff(pl, buffRidingSpurt03) {
		t.Fatal("冲锋收段应挂 buf_riding_spurt03")
	}
	pl.combat.mu.Lock()
	locked := pl.combat.locked
	pl.combat.mu.Unlock()
	if locked {
		t.Fatal("冲锋收段应解除锁定")
	}
}

// 不在坐骑骑术清单里的技能 / 未骑乘：零应答。
func TestRideSkillGates(t *testing.T) {
	s, pl, timers := newMountFixture(t)
	frames := mountCaptureOf(t)
	mountOwned(s, pl, 9584, 6, true) // 9584 只有 riding_dismount
	s.rideStartRequest(pl)
	frames.take()
	timers.fire()
	frames.take()
	s.dispatchCustom(pl, rideMsg(961, customStr("riding_jiben")))
	if got := frames.take(); len(got) != 0 {
		t.Fatalf("不在骑术清单的技能应零应答，得 %d 帧", len(got))
	}
	s.dispatchCustom(pl, rideMsg(961, customStr("riding_dismount")))
	frames.take() // 下马
	s.dispatchCustom(pl, rideMsg(961, customStr("riding_dismount")))
	if got := frames.take(); len(got) != 0 {
		t.Fatalf("未骑乘的 961 应零应答，得 %d 帧", len(got))
	}
}

// ---- 强制下马 ----

// 骑乘中使用道具：先发下马帧组再走受理（官服 716.764 → 716.802）。
func TestItemUseDismountsFirst(t *testing.T) {
	s, pl, timers := newMountFixture(t)
	frames := mountCaptureOf(t)
	st := &pl.roleState
	st.BagItems = []rolestate.BagItem{
		{Slot: 4, ConfigID: "money_bag", ItemType: 37, ViewID: 1, Amount: 1, MaxAmount: 1, Seq: 1},
	}
	mountOwned(s, pl, 9513, 6, true)
	s.rideStartRequest(pl)
	frames.take()
	timers.fire()
	frames.take()
	s.dispatchCustom(pl, useMsg(2, 4, 1))
	got := frames.take()
	if len(got) == 0 || !mountHasCustom(t, got[:len(got)-2], 242) {
		t.Fatalf("用道具应先发下马帧组（含 m242）：% x", opOf(got))
	}
	if pl.ride.mounted {
		t.Fatal("用道具后应已下马")
	}
	if !mountHasCustom(t, got, 25) {
		t.Fatal("下马后应继续钱袋读条 m25")
	}
}

// 骑着的坐骑过期（A1）：先下马帧组、再 0x12 删行、其后行整行重发。
func TestRideExpiryDismounts(t *testing.T) {
	s, pl, _ := newMountFixture(t)
	rolestate.MountInsertOwned(&pl.roleState, rolestate.OwnedMount{ArtPack: 9513, DaysLeft: 1, ActivatedDay: rolestate.OLEDayOf(time.Now().AddDate(0, 0, -3)), Selected: true})
	rolestate.MountInsertOwned(&pl.roleState, rolestate.OwnedMount{ArtPack: 9584, DaysLeft: 30, ActivatedDay: rolestate.OLEDayOf(time.Now().AddDate(0, 0, -1)), Selected: true})
	pl.ride.mounted = true
	pl.ride.artPack = 9513
	got := s.settleMountExpiry(pl)
	if len(got) == 0 {
		t.Fatal("过期行应产生帧")
	}
	if !mountHasCustom(t, got, 242) {
		t.Fatal("骑着的坐骑过期应先发下马帧组（含 m242）")
	}
	if pl.ride.mounted {
		t.Fatal("过期后应已下马")
	}
	st := &pl.roleState
	if len(st.Mounts) != 1 || st.Mounts[0].ArtPack != 9584 {
		t.Fatalf("过期行应删掉 9513：%+v", st.Mounts)
	}
	if st.Mounts[0].DaysLeft != 29 {
		t.Fatalf("9584 应按天收成 29，得 %d", st.Mounts[0].DaysLeft)
	}
	// 0x12 删行帧存在。
	dels := 0
	for _, frame := range got {
		if len(frame) == 14 && frame[0] == 0x12 &&
			binary.LittleEndian.Uint16(frame[10:]) == entergen.RecordNewRide {
			dels++
		}
	}
	if dels != 1 {
		t.Fatalf("应有 1 帧 0x12，得 %d", dels)
	}
}

// 切图重入（A3）：m239 ×2 → 禁骑 buff → 提示 11617；3 秒到期 → 摘禁骑 → 下马。
func TestRideReentryForbid(t *testing.T) {
	s, pl, timers := newMountFixture(t)
	frames := mountCaptureOf(t)
	mountOwned(s, pl, 9513, 6, true)
	s.rideStartRequest(pl)
	frames.take()
	timers.fire()
	frames.take()
	s.rideReentryForbid(pl)
	forbid := frames.take()
	m239 := 0
	for _, id := range mountCustomIDs(t, forbid) {
		if id == 239 {
			m239++
		}
	}
	if m239 != 2 {
		t.Fatalf("就绪后应 m239 ×2，得 %d", m239)
	}
	if !bytes.Contains(forbid[2], []byte(rideTipForbidZone)) && !mountHasCustom(t, forbid, 1) {
		t.Fatal("缺 11617 提示")
	}
	if !s.qgHasBuff(pl, buffForbidRide) {
		t.Fatal("应挂 buff_forbid_ride")
	}
	timers.fire() // 3 秒到期
	gone := frames.take()
	if !mountHasCustom(t, gone, 169) || !mountHasCustom(t, gone, 242) {
		t.Fatalf("到期应摘禁骑并下马：%v", mountCustomIDs(t, gone))
	}
	if pl.ride.mounted {
		t.Fatal("到期后应已下马")
	}
}

// 禁骑 3 秒窗内先下马再按坐骑键：m707[9032]，不进受理簇（2026-12-04 审查补。
// 窗内仍骑着的再按由 mounted→9032 闸门管；这道闸管的是「窗内主动下马后再上」
// ——不拦会顶掉 3 秒禁骑语义）。
func TestRideStartForbidWindow(t *testing.T) {
	s, pl, timers := newMountFixture(t)
	frames := mountCaptureOf(t)
	mountOwned(s, pl, 9513, 7, true)
	s.rideStartRequest(pl)
	frames.take()
	timers.fire() // 1750ms 帧组
	frames.take()
	s.rideReentryForbid(pl)
	frames.take() // 禁骑簇（此时仍骑乘）
	// 窗内主动下马（下马技无冷却）。
	s.dispatchCustom(pl, rideMsg(961, customStr("riding_dismount")))
	frames.take()
	if pl.ride.mounted {
		t.Fatal("前置：下马技应已下马")
	}
	s.dispatchCustom(pl, rideMsg(266, customInt(4)))
	reject := frames.take()
	if !mountHasCustom(t, reject, 707) {
		t.Fatalf("禁骑窗内应 m707 拒绝：% x", opOf(reject))
	}
	for _, f := range reject {
		if f[0] == 0x10 {
			t.Fatalf("禁骑窗内不应有受理属性帧：% x", f)
		}
	}
	timers.fire() // 禁骑到期（未骑，只清窗）
	if pl.ride.mounted {
		t.Fatal("禁骑窗内不应完成上马")
	}
}

// ---- 互斥与 0x0D ----

// 骑乘中大轻功 216 链动作不受理（A10）。
func TestQingGongIgnoredWhileRiding(t *testing.T) {
	s, pl, timers := newMountFixture(t)
	frames := mountCaptureOf(t)
	mountOwned(s, pl, 9513, 6, true)
	s.rideStartRequest(pl)
	frames.take()
	timers.fire()
	frames.take()
	s.handleQingGongAction(pl, customMsg(216, customStr("qinggong_8"), customInt(0)))
	if got := frames.take(); len(got) != 0 {
		t.Fatalf("骑乘中 216 应零应答，得 %d 帧", len(got))
	}
}

// rideContextOf：骑乘中 0x0D 覆盖非空、值取目录；不骑乘 nil。
func TestRideContextForZeroD(t *testing.T) {
	s, pl, _ := newMountFixture(t)
	if got := s.rideContextOf(pl); got != nil {
		t.Fatalf("不骑乘应 nil，得 %+v", got)
	}
	pl.ride.mounted = true
	pl.ride.artPack = 9513
	got := s.rideContextOf(pl)
	if got == nil {
		t.Fatal("骑乘中应非 nil")
	}
	if got.NewRideID != 9513 || got.CurRiderType != 4 || got.Speed != 10.5 || got.Jump != 7 || got.Fall != 18 {
		t.Fatalf("0x0D 覆盖值异常：%+v", got)
	}
}
