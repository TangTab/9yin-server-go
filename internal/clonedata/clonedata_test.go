package clonedata

// clonedata_test.go 数据层 M2：合成树钉装载与门槛语义（含 A18 不回落 /
// A19 候选生效 / 空表容缺 / Source 必填拒绝）；真档（客户端树 clone001 /
// clone003 / clonezone001）用 NINEYIN_CLONE_LIVE_ROOT 指过去跑齐备度钉值。
//
// 合成树布局（share 直读形态）：
//
//	share/clone/{cloneinfo,clonecolset,clonecolinfo}.ini   GBK
//	share/rule/{door_data,timelimit}.ini                   GBK
//	share/creator/npc_creator/<dir>/attacknpc.xml          UTF-8 摆放
//	share/creator/mappath/<dir>_001.ini                    GBK 路线
//	ini/Scene/clone_boss_spawn.xml                         UTF-8 补位表
//	share/npc/npcconfig/...                                模板树（npcfeed share 源）
//	ini/Npc/NpcConfig/...                                  模板树（xml 源也行）

import (
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// writeCloneTree 建一棵最小合成树。
func writeCloneTree(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	mkdir := func(rel string) string {
		dir := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		return dir
	}
	write := func(rel, content string) {
		path := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	cloneDir := mkdir("share/clone")
	ruleDir := mkdir("share/rule")
	scDir := mkdir("share/creator/npc_creator/testdun")
	mkdir("share/creator/mappath")
	mkdir("share/npc/npcconfig")
	mkdir("ini/Npc")
	// LoadStore 战斗行回落源（空档即可——合成树只用到模板表）。
	write(filepath.ToSlash("ini/Npc/NpcTemplate.xml"), "<root/>")

	// 模板树（npcfeed share 源：share/npc/npcconfig/<table>.txt，三行头 TAB）。
	// BossD2＝BossD1 的同名兄弟（已摆放），供 suggest 同名匹配；boss 单表在
	// clonenpc 子目录（clonedata.bossAttrsOf 直读该表）。
	mkdir("share/npc/npcconfig/clonenpc")
	write(filepath.ToSlash("share/npc/npcconfig/clonenpc/bossnpc.txt"),
		"NPC编号\tini注释名称\nSTRING\tSTRING\nID\tName\n"+
			"BossA1\t测试甲\nBossB1\t测试乙\nBossC1\t测试丙\nBossD1\t测试丁\nBossD2\t测试丁\n")

	// 摆放：BossA1 静态在 (10,5,20)；BossD1 的同名兄弟 BossD2 摆在 (70,5,80)；
	// EventNpcX（备注含「测试丙」）——锚点对象（会被 eligible 闸拦，锚点解析仍要能取）。
	write("share/creator/npc_creator/testdun/attacknpc.xml", `
<root>
  <staticcreator>
    <item No="A" x="10" y="5" z="20" ay="1.5" id="BossA1" RefreshTime="-1.0"/>
    <item No="B" x="70" y="5" z="80" ay="0" id="BossD2" RefreshTime="-1.0"/>
  </staticcreator>
</root>`)
	write("share/creator/npc_creator/testdun/funcnpc.xml", `
<root>
  <staticcreator>
    <item No="C" x="30" y="6" z="40" ay="2" id="EventNpcX" desc="测试丙动画" CloneMode="3" CloneMode2="4"/>
  </staticcreator>
</root>`)

	// 路线：testdun_010 首点 (100, 7, 200)。
	write("share/creator/mappath/testdun_001.ini", "[testdun_010]\r\nr=1,100.0,7.0,200.0,0,0,stand,nil,run,nil,0,\r\nr=2,110.0,7.0,210.0,0,0,stand,nil,run,nil,0,\r\n")

	// 三张 clone 表。
	write(filepath.ToSlash("share/clone/cloneinfo.ini"),
		"[ini\\scene\\testdun]\r\nDesc=测试禁地\r\nEasyPowerLevel=11\r\nDifficultPowerLevel=26\r\nHellPowerLevel=200\r\n")
	write(filepath.ToSlash("share/clone/clonecolset.ini"),
		"[ini\\scene\\testdun]\r\nLevel_1_col=1,2,3\r\nLevel_2_col=4,5\r\n")
	write(filepath.ToSlash("share/clone/clonecolinfo.ini"),
		"[1]\r\ncol_boss=BossA1\r\nboss_drop=PackA,4/PackA,3\r\n"+
			"[2]\r\ncol_boss=BossB1\r\n"+
			"[3]\r\ncol_boss=BossC1\r\n"+
			"[4]\r\ncol_boss=BossD1\r\n"+
			"[5]\r\ncol_boss=\r\n")
	// 门：[1001] → testdun 落点 (1,2,3,朝向 4)；[1000] 指向别的场景。
	write(filepath.ToSlash("share/rule/door_data.ini"),
		"[1000]\r\nTargetScene=ini\\scene\\other\r\nTargetX=9\r\nTargetY=9\r\nTargetZ=9\r\nTargetOrient=0\r\n"+
			"[1001]\r\nTargetScene=ini\\scene\\testdun\r\nTargetX=1.5\r\nTargetY=2.5\r\nTargetZ=3.5\r\nTargetOrient=4.25\r\n")
	write(filepath.ToSlash("share/rule/timelimit.ini"),
		"[testdun_timelimit]\r\nDest_Title=16498\r\nTimer=14400\r\nTag=1\r\n")

	_ = cloneDir
	_ = ruleDir
	_ = scDir
	return root
}

// writeFillFile 补位表（Scene=testdun）。
func writeFillFile(t *testing.T, root, content string) {
	t.Helper()
	path := filepath.Join(root, "ini", "Scene", "clone_boss_spawn.xml")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	ResetCache()
}

func TestLoadDefinitionsAndGate(t *testing.T) {
	root := writeCloneTree(t)
	t.Setenv("NINEYIN_DATA_ROOT", root)
	ResetCache()
	c := Of(root)
	def := c.ByDir("testdun")
	if def == nil {
		t.Fatal("ByDir(testdun) 未命中")
	}
	if def.Config != `ini\scene\testdun` || def.Desc != "测试禁地" {
		t.Errorf("定义字段: %+v", def)
	}
	if def.Entry == nil || def.Entry.DoorSection != 1001 || def.Entry.Pos != [4]float64{1.5, 2.5, 3.5, 4.25} {
		t.Errorf("入口门落点: %+v", def.Entry)
	}
	if def.Limit == nil || def.Limit.Timer != 14400 || def.Limit.Title != 16498 {
		t.Errorf("倒计时: %+v", def.Limit)
	}
	if len(def.Levels[1].Cols) != 3 || len(def.Levels[2].Cols) != 2 {
		t.Fatalf("关链: %+v %+v", def.Levels[1].Cols, def.Levels[2].Cols)
	}
	if def.Levels[1].Cols[0].Boss != "BossA1" || def.Levels[1].Cols[0].BossDrop != "PackA,4" {
		t.Errorf("关 1: %+v", def.Levels[1].Cols[0])
	}
	if !c.IsCloneScene(`ini\scene\testdun`) || c.IsCloneScene(`ini\scene\other`) {
		t.Error("IsCloneScene 判定")
	}

	// 门槛（无补位表）：档 1 关 1 Boss 在摆放、关 2/3 无来处 → 不开放且报第一处。
	if ok, why := c.LevelOpen(def, 1); ok || !strings.Contains(why, "BossB1") {
		t.Errorf("档 1 应因 BossB1 无来处不开放: ok=%t why=%s", ok, why)
	}
	// 档 3：cloneinfo 200 → 未开放。
	if ok, why := c.LevelOpen(def, 3); ok || !strings.Contains(why, "200") {
		t.Errorf("档 3 应判未开放(200): ok=%t why=%s", ok, why)
	}
	// 关 5 关链没写 Boss。
	writeFillFile(t, root, `<rows>
  <row Scene="testdun" Boss="BossB1" Level="" Pos="path=testdun_010" Source="候选：路线首点"/>
</rows>`)
	c = Of(root)
	if ok, why := c.LevelOpen(c.ByDir("testdun"), 1); ok || !strings.Contains(why, "BossC1") {
		t.Errorf("补位 BossB1 后应轮到 BossC1: ok=%t why=%s", ok, why)
	}
	// A19：待确认（Confirm 空）同样生效——补齐后开放。
	writeFillFile(t, root, `<rows>
  <row Scene="testdun" Boss="BossB1" Level="" Pos="path=testdun_010" Source="候选：路线首点"/>
  <row Scene="testdun" Boss="BossC1" Level="" Pos="anchor=EventNpcX" Confirm="待确认" Source="参考仓绑定"/>
</rows>`)
	c = Of(root)
	if ok, why := c.LevelOpen(c.ByDir("testdun"), 1); !ok || why != "" {
		t.Errorf("A19 待确认行应生效: ok=%t why=%s", ok, why)
	}
	// 档 2：关 4 的 BossD1 无补位 → 不开放（先于关 5 的「没写 Boss」暴露）。
	if ok, why := c.LevelOpen(c.ByDir("testdun"), 2); ok || !strings.Contains(why, "BossD1") {
		t.Errorf("档 2 应因 BossD1 无来处不开放: ok=%t why=%s", ok, why)
	}
	// Source 缺失的行拒绝。
	writeFillFile(t, root, `<rows>
  <row Scene="testdun" Boss="BossB1" Level="" Pos="path=testdun_010"/>
</rows>`)
	c = Of(root)
	if row := c.FillRow("testdun", "BossB1", 1); row != nil {
		t.Errorf("无 Source 的行应被拒绝: %+v", row)
	}
}

func TestResolvePosFourForms(t *testing.T) {
	root := writeCloneTree(t)
	t.Setenv("NINEYIN_DATA_ROOT", root)
	ResetCache()
	c := Of(root)

	pos, ok := c.ResolvePos("testdun", "12.5, 6.25, -30, 1.75")
	if !ok || pos.X != 12.5 || pos.Y != 6.25 || pos.Z != -30 || pos.Orient != 1.75 {
		t.Errorf("显式坐标: %+v ok=%t", pos, ok)
	}
	pos, ok = c.ResolvePos("testdun", "path=testdun_010")
	if !ok || pos.X != 100 || pos.Y != 7 || pos.Z != 200 {
		t.Errorf("路线首点: %+v ok=%t", pos, ok)
	}
	pos, ok = c.ResolvePos("testdun", "path=testdun_010#2")
	if !ok || pos.X != 110 || pos.Z != 210 {
		t.Errorf("路线第 2 点: %+v ok=%t", pos, ok)
	}
	if _, ok = c.ResolvePos("testdun", "path=testdun_missing"); ok {
		t.Error("缺路线应解析失败")
	}
	// anchor：EventNpcX 只有 CloneMode=3/4 行（闸拦不发），锚点仍要取到坐标。
	pos, ok = c.ResolvePos("testdun", "anchor=EventNpcX")
	if !ok || pos.X != 30 || pos.Y != 6 || pos.Z != 40 || pos.Orient != 2 {
		t.Errorf("anchor 取坐标（不按难度过滤）: %+v ok=%t", pos, ok)
	}
	pos, ok = c.ResolvePos("testdun", "anchor=EventNpcX,1,0,-1,3.25")
	if !ok || pos.X != 31 || pos.Z != 39 || pos.Orient != 3.25 {
		t.Errorf("anchor+偏移: %+v ok=%t", pos, ok)
	}
	pos, ok = c.ResolvePos("testdun", "near=BossD2")
	if !ok || pos.X != 70 || pos.Z != 80 {
		t.Errorf("near 质心: %+v ok=%t", pos, ok)
	}
	if _, ok = c.ResolvePos("testdun", "near=Nothing"); ok {
		t.Error("near 无摆放应失败")
	}
}

func TestSuggestCandidates(t *testing.T) {
	root := writeCloneTree(t)
	t.Setenv("NINEYIN_DATA_ROOT", root)
	ResetCache()
	c := Of(root)
	// BossD1（测试丁）有同名兄弟 BossD2 已摆放 → 同名兄弟；
	// BossB1 / BossC1 无兄弟：B1 模板无 PathID / CallHelpID → 无候选；
	// C1（测试丙）备注同名 EventNpcX。
	cands := c.Suggest("testdun")
	byBoss := map[string]Candidate{}
	for _, cand := range cands {
		byBoss[cand.Boss] = cand
	}
	if len(byBoss) != 2 {
		t.Fatalf("候选应覆盖 2 个 Boss（D1、C1）: %+v", cands)
	}
	if d := byBoss["BossD1"]; d.Kind != "同名兄弟" || d.Pos.X != 70 {
		t.Errorf("BossD1 应命中同名兄弟: %+v", d)
	}
	if cc := byBoss["BossC1"]; cc.Kind != "备注同名" || !strings.Contains(cc.Detail, "测试丙") {
		t.Errorf("BossC1 应命中备注同名: %+v", cc)
	}
}

// TestLiveCatalog 真档钉值（客户端树 / 部署根）：NINEYIN_CLONE_LIVE_ROOT
// 指到 resources 时跑；缺席跳过。
func TestLiveCatalog(t *testing.T) {
	root := os.Getenv("NINEYIN_CLONE_LIVE_ROOT")
	if root == "" {
		t.Skip("NINEYIN_CLONE_LIVE_ROOT 未指（客户端资源树）")
	}
	t.Setenv("NINEYIN_DATA_ROOT", root)
	ResetCache()
	c := Of(root)
	if len(c.Definitions()) != 48 {
		t.Errorf("cloneinfo 节数 = %d, want 48", len(c.Definitions()))
	}
	// 蝙蝠洞：档 1 开放；档 2 关链在但 cloneinfo Difficult=200 → 数据判未开放。
	zone := c.ByDir("clonezone001")
	if zone == nil || zone.Entry == nil {
		t.Fatalf("蝙蝠洞定义或缺门: %+v", zone)
	}
	if ok, why := c.LevelOpen(zone, 1); !ok || why != "" {
		t.Errorf("蝙蝠洞档 1 应开放: %t %s", ok, why)
	}
	if ok, why := c.LevelOpen(zone, 2); ok || !strings.Contains(why, "200") {
		t.Errorf("蝙蝠洞档 2 应判未开放(200): %t %s", ok, why)
	}
	if zone.Limit != nil {
		t.Errorf("蝙蝠洞没有整本倒计时: %+v", zone.Limit)
	}
	// 暮色之村：普通档 5 关里 3 个 Boss 无摆放、无补位 → 不开放且报 BossClone003001。
	dusk := c.ByDir("clone003")
	if ok, why := c.LevelOpen(dusk, 1); ok || !strings.Contains(why, "BossClone003001") {
		t.Errorf("暮色之村档 1 无补位应不开放: %t %s", ok, why)
	}
	// 补一条参考仓绑定（宇文绝动画）后仍差 001/002 → 报 BossClone003001；
	// 再补 001/002 两条路线首点 → 开放（A19 生效语义）。
	if _, ok := c.ResolvePos("clone003", "anchor=EventNpcClone003006"); !ok {
		t.Fatal("锚点 EventNpcClone003006 取不到坐标")
	}
	if pos, ok := c.ResolvePos("clone003", "path=clone003_010"); !ok || math.Abs(pos.X-138.171) > 0.01 || math.Abs(pos.Z+94.963) > 0.01 {
		t.Errorf("clone003_010 首点: %+v ok=%t", pos, ok)
	}
	// 孔雀山庄普通 4 关全在摆放 → 开放（门槛 536>0）。
	peacock := c.ByDir("clone001")
	if ok, why := c.LevelOpen(peacock, 1); !ok || why != "" {
		t.Errorf("孔雀山庄普通应开放: %t %s", ok, why)
	}
	// 青云堡：缺 003/004/006/008 → 不开放；suggest 出至少 1 个候选。
	fort := c.ByDir("clone021")
	if ok, why := c.LevelOpen(fort, 1); ok || !strings.Contains(why, "bossclone021003") {
		t.Errorf("青云堡档 1 应不开放: %t %s", ok, why)
	}
	if cands := c.Suggest("clone021"); len(cands) == 0 {
		t.Error("青云堡应至少有 1 个候选锚点")
	} else {
		t.Logf("青云堡候选: %d 个（首个 %s ← %s %s）", len(cands), cands[0].Boss, cands[0].Kind, cands[0].Detail)
	}
}
