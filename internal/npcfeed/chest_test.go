package npcfeed

// chest_test.go 野外宝箱摆放：随机项按 amount 选点（候选点多取 amount 个、少则
// 圆内补、amount=0 不出场、确定性）；假数据根目录合成（只收 BoxNpc 模板行、
// 活动态与任务触发的刷新器被闸、静态档里的宝箱行同样打标、宝箱接在怪物族之后
// 续分对象号）；姑苏真档里有官服抓包那只镀银宝箱。

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

func TestPickChestSpots(t *testing.T) {
	row := func(no, amount string, x, z float64) Placement {
		attrs := map[string]string{"File": "gathernpc_creator.xml", "id": "BOX", "No": no, "CreatorNo": "K1",
			"Random": "1", "amount": amount, "refreshtime": "600000", "radius": "4", "ay": "-1"}
		return Placement{ID: "BOX", File: attrs["File"], X: x, Y: 3, Z: z, AY: -1, Attrs: attrs}
	}
	candidates := func(amount string) []Placement {
		out := make([]Placement, 0, 5)
		for k := 0; k < 5; k++ {
			out = append(out, row(fmt.Sprintf("K1:1:%d", k+1), amount, float64(100+k), 200))
		}
		return out
	}

	// 候选点多于 amount：恰取 amount 个、都是候选点之一、按文档序、两次相同。
	got := pickChestSpots(candidates("2"))
	if len(got) != 2 {
		t.Fatalf("选出 %d 个，应为 2", len(got))
	}
	var nos []float64
	for _, p := range got {
		nos = append(nos, p.X)
		if p.X < 100 || p.X > 104 || p.Z != 200 || p.Y != 3 || p.AY != -1 {
			t.Errorf("选出的点不是候选点之一: %+v", p)
		}
	}
	if !slices.IsSorted(nos) || nos[0] == nos[1] {
		t.Errorf("选点应按文档序且互不相同，得 %v", nos)
	}
	again := pickChestSpots(candidates("2"))
	for k := range got {
		if got[k].X != again[k].X {
			t.Fatalf("选点不确定：第 %d 个两次不同（%v / %v）", k+1, got[k].X, again[k].X)
		}
	}
	// 候选点等于 amount：全上。
	if n := len(pickChestSpots(candidates("5"))); n != 5 {
		t.Errorf("候选点等于 amount 选出 %d 个，应为 5", n)
	}
	// amount=0 / 空组不出场。
	if n := len(pickChestSpots(candidates("0"))); n != 0 {
		t.Errorf("amount=0 选出 %d 个，应为 0", n)
	}
	if n := len(pickChestSpots(nil)); n != 0 {
		t.Errorf("空组选出 %d 个", n)
	}

	// 候选点少于 amount：候选点全上，缺的落在候选点中心＋radius 圆内（No 续编）。
	sparse := []Placement{row("K1:1:1", "4", 100, 200), row("K1:1:2", "4", 104, 200)}
	got = pickChestSpots(sparse)
	if len(got) != 4 {
		t.Fatalf("候选点 2、amount 4 选出 %d 个，应为 4", len(got))
	}
	for k, p := range got {
		if k < 2 {
			if p.X != sparse[k].X {
				t.Errorf("候选点 %d 被改写: %+v", k+1, p)
			}
			continue
		}
		if d := math.Hypot(p.X-102, p.Z-200); d > 4+1e-9 {
			t.Errorf("补点 %d 离候选点中心 %.3f，超出 radius: %+v", k+1, d, p)
		}
		if p.Y != 3 || p.Attrs["No"] != fmt.Sprintf("K1:1:%d", k+1) || p.Attrs["amount"] != "4" {
			t.Errorf("补点 %d 字段异常: %+v", k+1, p)
		}
	}
	if got[2].X == got[3].X && got[2].Z == got[3].Z {
		t.Error("两个补点应有区分")
	}
	// 改写补点的属性表不污染候选点（属性表逐实例克隆）。
	if sparse[0].Attrs["No"] != "K1:1:1" {
		t.Errorf("候选点的属性表被补点改写: %v", sparse[0].Attrs)
	}
}

// writeChestRoot 假数据根（XML 产物方言，行带 File 溯源）：
//
//	gathernpc_creator.xml  K1：镀银宝箱 amount=2、候选点 4 个（取 2）
//	                       K2：采集物 MineNpc（不是宝箱，不收）
//	                       K3：宝箱但带 SubSceneNo（活动态，被闸）
//	                       K4：无摆点宝箱带 TaskSubId（任务触发，展开前整组丢）
//	                       K5：无摆点宝箱 amount=2（圆内落 2 个）
//	boxnpc_creator.xml     B1：宝箱 refreshtime=-1（不刷新）
//	gathernpc.xml          S2：静态档里的宝箱行（RefreshTime）
//	attacknpc_creator.xml C9：一只怪
func writeChestRoot(t *testing.T) string {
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
	write("ini/Npc/NpcConfig/tpl.xml", `<?xml version="1.0" encoding="utf-8"?>
<Root><Object>
  <Property ID="SHOP" Resource="npc/shop" script="CommonNpc"/>
  <Property ID="BOX" Resource="npc/itemnpc588" script="BoxNpc" NpcType="161" DestroyTime1="3" WorldDropID="drop_x"/>
  <Property ID="MINE" Resource="npc/mine" script="MineNpc"/>
  <Property ID="MOB" Resource="npc/mob" script="AttackNpc" FightID="1"/>
</Object></Root>`)
	write("ini/Npc/NpcTemplate.xml", `<Root><Object>
  <Property ID="1" MaxLife="500" Level="5"/>
</Object></Root>`)
	k1 := ""
	for x := 101; x <= 104; x++ {
		k1 += fmt.Sprintf(`  <Property File="gathernpc_creator.xml" No="K1:1:%d" CreatorNo="K1" Random="1" x="%d" y="3" z="200" ay="-1" radius="4" id="BOX" amount="2" refreshtime="600000"/>
`, x-100, x)
	}
	write("ini/Scene/born10_test/npc_creator.xml", fmt.Sprintf(`<?xml version="1.0" encoding="utf-8"?>
<Root><Object>
  <Property File="commonnpc.xml" No="S1" id="SHOP" x="0" y="0" z="0" ay="0"/>
  <Property File="gathernpc.xml" No="S2" id="BOX" x="0" y="0" z="1" ay="0" RefreshTime="60000"/>
  <Property File="attacknpc_creator.xml" No="C9:1" CreatorNo="C9" Random="1" x="300" y="2" z="300" radius="5" id="MOB" amount="1" refreshtime="30000"/>
%s  <Property File="gathernpc_creator.xml" No="K2:1:1" CreatorNo="K2" Random="1" x="90" y="3" z="200" ay="0" radius="4" id="MINE" amount="1" refreshtime="300000"/>
  <Property File="gathernpc_creator.xml" No="K3:1:1" CreatorNo="K3" Random="1" x="80" y="3" z="200" ay="0" radius="4" SubSceneNo="8000" id="BOX" amount="1" refreshtime="300000"/>
  <Property File="gathernpc_creator.xml" No="K4:1" CreatorNo="K4" Random="1" x="400" y="1" z="400" radius="6" TaskSubId="519" id="BOX" amount="2" refreshtime="300000"/>
  <Property File="gathernpc_creator.xml" No="K5:1" CreatorNo="K5" Random="1" x="500" y="1" z="500" radius="6" id="BOX" amount="2" refreshtime="5000"/>
  <Property File="boxnpc_creator.xml" No="B1:1:1" CreatorNo="B1" Random="1" x="600" y="1" z="600" ay="-1" radius="1" id="BOX" amount="1" refreshtime="-1"/>
</Object></Root>`, k1))
	return root
}

func TestChestCatalogSynthetic(t *testing.T) {
	root := writeChestRoot(t)
	t.Setenv("NINEYIN_DATA_ROOT", root)
	t.Setenv("NINEYIN_DATA_SOURCE", "xml")
	ResetStore()
	t.Cleanup(ResetStore)

	spawns, stats, alloc, err := BuildCatalogDirScene(root, "born10_test", 10)
	if err != nil {
		t.Fatalf("BuildCatalogDirScene: %v", err)
	}
	// 功能 NPC 与静态档宝箱排头（文件序、对象号不变——静态档的宝箱行此前就在
	// 目录里），怪接在后面，随机组宝箱再接在怪之后。K2（采集物）装载期就不收；
	// K3 活动态被闸；K4 任务触发在展开前整组丢。
	if len(spawns) != 8 || stats.Monsters != 1 || stats.Chests != 6 || stats.Resolved != 8 || stats.Skipped != 1 || stats.Placements != 9 {
		t.Fatalf("目录 = %d 条 stats=%+v，应为 8 条（NPC 1 + 静态宝箱 1 + 怪 1 + 随机组宝箱 5；闸拦 1：活动态宝箱）", len(spawns), stats)
	}
	if s := spawns[0]; s.Chest || s.Monster || s.ConfigID != "SHOP" || s.ObjectID != SceneObjectIDAt(10, 2) {
		t.Errorf("首条应为功能 NPC 且对象号不变，得 %+v", s.ObjectID)
	}
	if s := spawns[1]; !s.Chest || s.Monster || s.ConfigID != "BOX" || s.Refresh != time.Minute || s.ObjectID != SceneObjectIDAt(10, 7) {
		t.Errorf("静态档宝箱行异常: chest=%t refresh=%v obj=%X", s.Chest, s.Refresh, s.ObjectID)
	}
	if s := spawns[2]; !s.Monster || s.Chest || s.ConfigID != "MOB" || s.ObjectID != SceneObjectIDAt(10, 12) {
		t.Errorf("怪应接在 NPC 之后，得 chest=%t obj=%X", s.Chest, s.ObjectID)
	}
	for i, s := range spawns[3:] {
		if !s.Chest || s.Monster || s.ConfigID != "BOX" {
			t.Errorf("条 %d (%s) 应为随机组宝箱: chest=%t", i+3, s.ConfigID, s.Chest)
		}
		if want := SceneObjectIDAt(10, 17+5*i); s.ObjectID != want {
			t.Errorf("宝箱条 %d 对象号 = %X，应为 %X", i+1, s.ObjectID, want)
		}
	}
	if next, _, _ := alloc.Alloc(1); next != SceneObjectIDAt(10, 42) {
		t.Errorf("分配器续分起点 = %X，应为 %X", next, SceneObjectIDAt(10, 42))
	}
	// K1：4 个候选点取 2 个，10 分钟刷新，模板行带掉落包与消失时间。
	k1 := spawns[3:5]
	for _, s := range k1 {
		if s.X < 101 || s.X > 104 || s.Refresh != 10*time.Minute || !IsChestFile(s.File) {
			t.Errorf("K1 宝箱异常: %+v", s)
		}
	}
	if k1[0].X == k1[1].X {
		t.Errorf("K1 两个宝箱落在同一个候选点: %v / %v", k1[0].X, k1[1].X)
	}
	if k1[0].Template["WorldDropID"] != "drop_x" || k1[0].CorpseKeepDelay() != 3*time.Second {
		t.Errorf("宝箱模板层 / 尸体停留异常: %v keep=%v", k1[0].Template, k1[0].CorpseKeepDelay())
	}
	// K5：无摆点 amount=2 圆内落 2 个，5 秒刷新；B1：refreshtime=-1 → 不刷新。
	for _, s := range spawns[5:7] {
		if math.Hypot(float64(s.X)-500, float64(s.Z)-500) > 6 || s.Refresh != 5*time.Second {
			t.Errorf("K5 宝箱异常: %+v", s)
		}
	}
	if b1 := spawns[7]; b1.X != 600 || b1.Refresh != 0 {
		t.Errorf("B1 宝箱异常: %+v", b1)
	}
}

// TestChestCatalogSuzhouReal 姑苏真档：官服技能5 抓包里那只镀银宝箱（BoxNpc10006，
// 41.362 建档帧）出自本场景的 gathernpc_creator——它得进目录、带宝箱标记、接在
// 怪物族之后。
func TestChestCatalogSuzhouReal(t *testing.T) {
	root := testRoot(t)
	spawns, stats, err := BuildCatalogDir(root, "city02_suzhou")
	if err != nil {
		t.Fatalf("BuildCatalogDir: %v", err)
	}
	found, afterMonster := false, false
	for i, s := range spawns {
		if s.Monster {
			afterMonster = true
		}
		if s.ConfigID != "BoxNpc10006" {
			continue
		}
		found = true
		if !s.Chest || s.Monster || !IsChestFile(s.File) || !afterMonster {
			t.Errorf("条 %d BoxNpc10006 应是接在怪之后的随机组宝箱: chest=%t file=%s obj=%X", i, s.Chest, s.File, s.ObjectID)
		}
		if s.Template["WorldDropID"] == "" || s.Refresh <= 0 {
			t.Errorf("BoxNpc10006 模板 / 刷新间隔异常: drop=%q refresh=%v", s.Template["WorldDropID"], s.Refresh)
		}
	}
	if !found {
		t.Fatalf("姑苏目录里没有 BoxNpc10006（闸拦 / 白名单 / 选点？）stats=%+v", stats)
	}
	t.Logf("姑苏: 条目 %d 宝箱 %d 怪 %d 摆放 %d 闸拦 %d", len(spawns), stats.Chests, stats.Monsters, stats.Placements, stats.Skipped)
}
