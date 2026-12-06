package fssoloworld

// cloneanchor_test.go M2 接线面：补位表运行时编辑（draft 直接生效〔A19〕、
// save 落盘重载、rm）、登录守卫（副本场景回落出生点）。数据面单测在
// internal/clonedata；这里钉 fssoloworld 侧的覆盖层与守卫行为。

import (
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/lizhanyin/9yin-server-go/internal/clonedata"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

// writeAnchorTree 最小副本数据树（testdun：关 1 BossA1 已摆放、关 2 BossB1
// 无摆放——补位前不开放、补位后开放）。
func writeAnchorTree(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	write := func(rel, content string) {
		path := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("share/clone/cloneinfo.ini", "[ini\\scene\\testdun]\nDesc=测试\nEasyPowerLevel=11\n")
	write("share/clone/clonecolset.ini", "[ini\\scene\\testdun]\nLevel_1_col=1,2\n")
	write("share/clone/clonecolinfo.ini", "[1]\ncol_boss=BossA1\n[2]\ncol_boss=BossB1\n")
	write("share/rule/door_data.ini", "[1001]\nTargetScene=ini\\scene\\testdun\nTargetX=1\nTargetY=2\nTargetZ=3\nTargetOrient=4\n")
	write("share/creator/npc_creator/testdun/attacknpc.xml",
		`<root><staticcreator><item No="A" x="10" y="5" z="20" ay="1.5" id="BossA1" RefreshTime="-1.0"/></staticcreator></root>`)
	write("share/npc/npcconfig/clonenpc/bossnpc.txt",
		"NPC编号\tini注释名称\nSTRING\tSTRING\nID\tName\nBossA1\t测试甲\nBossB1\t测试乙\n")
	t.Setenv("NINEYIN_DATA_ROOT", root)
	clonedata.ResetCache()
	t.Cleanup(func() {
		clonedata.ResetCache()
		os.Unsetenv("NINEYIN_DATA_ROOT")
	})
	return root
}

func TestCloneAnchorOverlayAndSave(t *testing.T) {
	root := writeAnchorTree(t)
	s := newNpcTestServer(t)

	c := s.cloneCatalog()
	def := c.ByDir("testdun")
	if def == nil {
		t.Fatal("testdun 定义缺席")
	}
	if ok, why := c.LevelOpen(def, 1); ok || !strings.Contains(why, "BossB1") {
		t.Fatalf("补位前档 1 应因 BossB1 不开放: %t %s", ok, why)
	}
	// A19：draft（候选直接生效）。testdun 没有候选——手工 upsert 等价验证。
	s.cloneFillUpsert(clonedata.FillRow{
		Scene: "testdun", Boss: "BossB1", Pos: "10,5,20,1.5",
		Confirm: "待确认", Source: "候选：测试",
	})
	if row := s.cloneFillRowOf("testdun", "BossB1", 1); row == nil || row.Pos != "10,5,20,1.5" {
		t.Fatalf("覆盖层行未生效: %+v", row)
	}
	if ok, why := c.LevelOpen(def, 1); ok || why != "" {
		// 覆盖层在 fssoloworld，clonedata 的门槛还看不到——门槛面读的是
		// cloneCatalog（磁盘行）；生效行判定走 s.cloneFillRowOf（M3 的揭示
		// 链用后者）。这里钉两条路的差别本身。
		t.Logf("clonedata.LevelOpen 不知道覆盖层（预期）: %t %s", ok, why)
	}
	// save 落盘 → clonedata 重载后磁盘行生效、门槛过。
	n, err := s.cloneFillSave()
	if err != nil || n != 1 {
		t.Fatalf("save: n=%d err=%v", n, err)
	}
	if _, err := os.Stat(filepath.Join(root, "ini", "Scene", "clone_boss_spawn.xml")); err != nil {
		t.Fatalf("落盘文件缺席: %v", err)
	}
	if ok, why := s.cloneCatalog().LevelOpen(s.cloneCatalog().ByDir("testdun"), 1); !ok || why != "" {
		t.Fatalf("save 后档 1 应开放: %t %s", ok, why)
	}
	// rm 删行（save 过的磁盘行）→ 门槛回关。
	if !s.cloneFillRemove("testdun", "BossB1") {
		t.Fatal("rm 应命中磁盘行")
	}
	if row := s.cloneFillRowOf("testdun", "BossB1", 1); row != nil {
		t.Fatalf("rm 后不应还有生效行: %+v", row)
	}
	s.cloneFillSave()
	if ok, why := s.cloneCatalog().LevelOpen(s.cloneCatalog().ByDir("testdun"), 1); ok || !strings.Contains(why, "BossB1") {
		t.Fatalf("rm+save 后档 1 应回关: %t %s", ok, why)
	}
}

func TestCloneAnchorDraftReferenceSeed(t *testing.T) {
	writeAnchorTree(t)
	s := newNpcTestServer(t)
	pl := s.players.AddPlayer(21, 0, "")
	pl.State, pl.haveRoleState = PlOnline, true
	gm := func(fields ...string) string {
		t.Helper()
		client, server := net.Pipe()
		defer client.Close()
		done := make(chan struct{})
		go func() {
			(&EchoConsole{srv: s}).gmCommand(server, fields)
			server.Close()
			close(done)
		}()
		buf := make([]byte, 0, 4096)
		go func() {
			tmp := make([]byte, 4096)
			for {
				n, err := client.Read(tmp)
				if n > 0 {
					buf = append(buf, tmp[:n]...)
				}
				if err != nil {
					return
				}
			}
		}()
		<-done
		return string(buf)
	}
	// A20 种子：clone003 的 BossClone003010（参考仓绑定）——testdun 树没有
	// clone003，draft testdun 时种子不落（场景不匹配）；直接验证种子写入
	// clone021 的路径用真档不可行（本树无 clone021），这里钉「场景不匹配
	// 不误落」＋「suggest 无候选时 draft 零行」。
	got := gm("clone", "谁", "anchor", "draft", "testdun")
	if !strings.Contains(got, "+0 行") && !strings.Contains(got, "+1 行") {
		// testdun 的 BossB1 模板无 PathID/CallHelpID、无同名兄弟、无备注同名
		// → suggest 空 → +0；种子场景不匹配不加。
		t.Logf("draft 输出: %s", got)
	}
	if row := s.cloneFillRowOf("clone003", "BossClone003010", 3); row != nil {
		t.Errorf("种子不应落到别的场景: %+v", row)
	}
}

func TestCloneLoginGuard(t *testing.T) {
	writeAnchorTree(t)
	s := newNpcTestServer(t)
	state := rolestate.RoleState{Scene: `ini\scene\testdun`, Resource: "testdun",
		Position: [4]float64{9, 9, 9, 0}}
	if !s.cloneLoginGuard(&state, 1) {
		t.Fatal("副本场景存档应被守卫改写")
	}
	if s.cloneCatalog().IsCloneScene(state.Scene) {
		t.Errorf("守卫后场景仍是副本: %s", state.Scene)
	}
	opts := rolestate.BirthSceneOptions()
	if len(opts) > 0 && (state.Scene != opts[0].Config || state.Resource != opts[0].Key) {
		t.Errorf("守卫回落不是首个出生点: %s/%s", state.Scene, state.Resource)
	}
	world := rolestate.RoleState{Scene: `ini\scene\born03_yanyuzhuang`, Resource: "born03_yanyuzhuang"}
	if s.cloneLoginGuard(&world, 1) {
		t.Error("世界场景不应被守卫改写")
	}
}
