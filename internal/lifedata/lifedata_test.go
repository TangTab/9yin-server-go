package lifedata

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// writeLife 建只含生活职业五张表的数据根。
func writeLife(t *testing.T, files map[string]string) string {
	t.Helper()
	root := t.TempDir()
	for name, text := range files {
		path := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

// TestLoadRootParsesTables 各张表落位：职业 / 大类归属 / 拜师组消耗与上限 / 钓鱼
// 档位回落 / 采集掉落（原表拼写 SepcialDrop、同名 r= 行逐条收）/ 升级需求与到级
// 奖励 / 采集点行（中文表头）。
func TestLoadRootParsesTables(t *testing.T) {
	root := writeLife(t, map[string]string{
		JobFile:          "\xEF\xBB\xBF//生活职业相关属性\n[config]\nGetExpPercent=2\n\n[sh_kg]\nmin=1\nmax=300\ntool=tool_kg_01\ntoolnum=1\nOrigin=sta_kg0101\nGivePoint=20\n\n[sh_yf]\nmin=1\nmax=300\ntool=tool_yf_01\ntoolnum=1\nOrigin=sta_yf0101\nGivePoint=20\n",
		JobTypeFile:      "//生活职业类型\n[0]\nTypeName=采集类\nJobType=0\nNoticeType=life_freshmanhelp_caiji\nStudyRepute=1\nr=sh_kg,505\nr=sh_yf,511\n\n[1]\nTypeName=制造类\nJobType=6\nr=sh_tj,509\n",
		StudyCastFile:    "[1]\ncast=10|0,2000|0,10000|0\njobname=sh_kg,sh_yf\nneedlevel=0\nstudynumlimit=5\n",
		FishingFile:      "//说明\n[0]\nBeginValue=10\nMaxValue=20\nError=3\nMinBeginTime=1\nMaxBeginTime=6\nPullRatio=80\nFishPower=1\n\n[2]\nBeginValue=12\nMaxValue=25\nError=4\nPullRatio=75\n",
		GatherDropFile:   "[//矿工]\n\n[fishnpc10076]\nCommonDrop=fish_10190\nSepcialDrop=fish_10197\n\n[kg_gather1]\nCommonDrop=kuangshi_1_1001,ore_1001\n\n[croppernpc10001]\nCommonDrop=cropper_40020\nToolLimitedID=66\n",
		LevelExpFile:     "[sh_kg]\nr=1200,,2753-2753,,11865,\nr=4080,,2754-2754,,11865,\nr=9840,,2755-2755,,11865,\n\n[sh_yf]\nr=1200,,2761-2761,,11865,\n",
		FacultyPrizeFile: "[1]\nFacultyID=1000\nJob=sh_kg\nLevel=1\n\n[19]\nFacultyID=1200\nJob=sh_kg\nLevel=2\n",
		OriginFile:       "[origin_id]\nsh_kg=1201;1202;1203\nsh_tj=1211;1212\n",
		GatherNodeFile:   "\xEF\xBB\xBFNPC编号\t对象类型\t名称\tNPC类型\t采集范围\t采集动作名\t刷新时间（ms）\t读条时间(ms)\t采集类型\t参数1\t参数2\t钓鱼难度\t掉落\t掉落物品\t最多可采集次数\t非vip采集次数\t体力\t消耗工具耐久\t工具限制ID（不填写表示没有限制）\nkuangshi_1001npc01\tMineNpc\t铁矿\t142\t2.5\tinteract006\t20000\t5000\t2\tsh_kg\t\t\t\t\t3\t1\t1\t10\t208\nfishnpc10076\tMineNpc\t白鲟群\t141\t20\tinteract006\t20000\t5000\t2\tsh_yf\t280\t15\tfishnpc10076\t\"fish_10190,fish_10197\"\t4\t2\t9\t100\t207\nGather_smzb_yq\tMineNpc\t勇气之剑\t109\t\t\t-1\t\t\t\t\t\t\t\t\n",
	})
	c := LoadRoot(root)
	if c == nil || c.Len() != 2 {
		t.Fatalf("职业个数 = %v", c)
	}
	job, ok := c.Job("SH_KG")
	if !ok || job.Tool != "tool_kg_01" || job.Origin != "sta_kg0101" || job.GivePoint != 20 || job.Max != 300 {
		t.Fatalf("sh_kg = %+v", job)
	}
	if ids := c.Jobs(); len(ids) != 2 || ids[0].ID != "sh_kg" || ids[1].ID != "sh_yf" {
		t.Errorf("职业节序异常: %+v", ids)
	}
	if jt, ok := c.JobTypeOf("sh_yf"); !ok || jt.Index != 0 || jt.TypeName != "采集类" || len(jt.Jobs) != 2 {
		t.Errorf("sh_yf 的大类 = %+v ok=%t", jt, ok)
	}
	if jt, ok := c.JobTypeOf("sh_tj"); !ok || jt.Index != 1 {
		t.Errorf("sh_tj 的大类 = %+v ok=%t", jt, ok)
	}
	if _, ok := c.JobTypeOf("sh_nope"); ok {
		t.Error("表外职业不该有大类")
	}
	group, ok := c.StudyGroupOf("sh_yf")
	if !ok || group.Index != 1 || group.StudyNumLimit != 5 || len(group.Jobs) != 2 {
		t.Fatalf("sh_yf 的拜师组 = %+v", group)
	}
	// 消耗按已学个数取档，超出取末档。
	for count, want := range map[int]int64{-1: 10, 0: 10, 1: 2000, 2: 10000, 9: 10000} {
		if got := group.Cost(count); got != want {
			t.Errorf("Cost(%d) = %d，应为 %d", count, got, want)
		}
	}
	if _, ok := c.StudyGroupOf("sh_tj"); ok {
		t.Error("sh_tj 不在拜师组表里")
	}
	f0, ok := c.Fishing(0)
	if !ok || f0.BeginValue != 10 || f0.MaxValue != 20 || f0.Error != 3 || f0.MinBeginTime != 1 || f0.MaxBeginTime != 6 || f0.PullRatio != 80 {
		t.Errorf("0 档 = %+v", f0)
	}
	if f2, _ := c.Fishing(2); f2.BeginValue != 12 || f2.Error != 4 || f2.MaxBeginTime != 0 {
		t.Errorf("2 档 = %+v", f2)
	}
	// 档位不在表里回落 0 档。
	if f9, ok := c.Fishing(9); !ok || f9.BeginValue != 10 {
		t.Errorf("9 档应回落 0 档: %+v ok=%t", f9, ok)
	}
	drop, ok := c.GatherDrop("FishNPC10076")
	if !ok || strings.Join(drop.Common, ",") != "fish_10190" || strings.Join(drop.Special, ",") != "fish_10197" || drop.ToolLimitedID != 0 {
		t.Errorf("鱼群掉落 = %+v", drop)
	}
	if drop, _ := c.GatherDrop("kg_gather1"); len(drop.Common) != 2 || drop.Common[1] != "ore_1001" {
		t.Errorf("多件掉落 = %+v", drop)
	}
	if drop, _ := c.GatherDrop("croppernpc10001"); drop.ToolLimitedID != 66 {
		t.Errorf("工具限制 = %+v", drop)
	}
	if _, ok := c.GatherDrop("//矿工"); ok {
		t.Error("注释节不该收")
	}
	// 缺档：空表不报错。
	if c := LoadRoot(t.TempDir()); c == nil || c.Len() != 0 {
		t.Errorf("空根 = %+v", c)
	}
	if LoadRoot("") != nil {
		t.Error("空根路径应返回 nil")
	}
	// 等级表：相邻累计值相减；表里没有的职业不能升级；到级奖励按（职业, 等级）取。
	if need := c.LevelNeed("sh_kg"); len(need) != 3 || need[0] != 1200 || need[1] != 2880 || need[2] != 5760 {
		t.Errorf("sh_kg 升级需求 = %v", need)
	}
	if need := c.LevelNeed("sh_yf"); len(need) != 1 || need[0] != 1200 {
		t.Errorf("sh_yf 升级需求 = %v", need)
	}
	if c.LevelNeed("sh_nope") != nil {
		t.Error("表外职业不该有升级需求")
	}
	if prize, ok := c.LevelPrize("SH_KG", 2); !ok || prize.Faculty != 1200 {
		t.Errorf("sh_kg 2 级奖励 = %+v ok=%t", prize, ok)
	}
	if _, ok := c.LevelPrize("sh_kg", 9); ok {
		t.Error("没配的等级不该有奖励")
	}
	if got := c.GatherExp(1200); got != 24 {
		t.Errorf("GetExpPercent=2 时一次采集熟练度 = %d（应 24）", got)
	}
	// 到级身份：按职业取各级身份号。
	if ids := c.Origins("sh_kg"); len(ids) != 3 || ids[0] != 1201 || ids[2] != 1203 {
		t.Errorf("矿工到级身份 = %v", ids)
	}
	if c.Origins("sh_yf") != nil {
		t.Error("表里没有的职业不该有到级身份")
	}
	// 采集点行：中文表头定位列、引号里的逗号清单拆开、活动采集物不算可采集。
	mine, ok := c.Node("Kuangshi_1001npc01")
	if !ok || mine.Script != "MineNpc" || mine.Name != "铁矿" || mine.NpcType != NodeTypeMine || mine.Range != 2.5 ||
		mine.Action != "interact006" || mine.RefreshMS != 20000 || mine.ChannelMS != 5000 || mine.Job != "sh_kg" ||
		mine.JobLevel != 0 || mine.MaxCount != 3 || mine.NonVIPCount != 1 || mine.NeedEne != 1 || mine.UseHardiness != 10 || mine.ToolLimitedID != 208 {
		t.Errorf("铁矿 = %+v", mine)
	}
	if !mine.Gatherable() {
		t.Error("矿脉应可采集")
	}
	fish, ok := c.Node("fishnpc10076")
	if !ok || !fish.Gatherable() || !fish.IsFishSchool() || fish.FishTier != 15 || fish.Job != "sh_yf" || fish.JobLevel != 280 ||
		strings.Join(fish.Drops, ",") != "fish_10190,fish_10197" || fish.WorldDropID != "fishnpc10076" || fish.Range != 20 {
		t.Errorf("白鲟群 = %+v", fish)
	}
	if event, ok := c.Node("gather_smzb_yq"); !ok || event.Gatherable() || event.RefreshMS != -1 {
		t.Errorf("活动采集物 = %+v", event)
	}
	if _, ok := c.Node("nope"); ok {
		t.Error("表外采集点不该有行")
	}
	// 单人可采次数：名俊吃满「最多可采集次数」，非名俊「非vip采集次数」，表里没给按 1。
	if mine.GatherLimit(false) != 1 || mine.GatherLimit(true) != 3 || fish.GatherLimit(false) != 2 || fish.GatherLimit(true) != 4 {
		t.Errorf("单人可采次数: 矿 %d/%d 鱼群 %d/%d", mine.GatherLimit(false), mine.GatherLimit(true), fish.GatherLimit(false), fish.GatherLimit(true))
	}
	if n := (GatherNode{}).GatherLimit(true); n != 1 {
		t.Errorf("表里没给次数应按 1，得 %d", n)
	}
	if text := job.ID; text != "sh_kg" {
		t.Errorf("职业 ID 被改写: %s", text)
	}
	if job.NameText() != "ui_KuangGong" {
		t.Errorf("矿工名字键 = %s", job.NameText())
	}
	if (Job{ID: "sh_nope"}).NameText() != "sh_nope" {
		t.Error("表外职业名字键应回原 ID")
	}
}

// TestCache 进程级缓存：同根只读一次、换根重读、测试面覆写与还原。
func TestCache(t *testing.T) {
	ResetCache()
	t.Cleanup(ResetCache)
	root := writeLife(t, map[string]string{JobFile: "[sh_kg]\nmin=1\nmax=300\n"})
	other := writeLife(t, map[string]string{JobFile: "[sh_kg]\nmin=1\nmax=300\n[sh_yf]\nmin=1\n"})
	if a, b := Cached(root), Cached(root); a != b || a.Len() != 1 {
		t.Fatalf("同根应同一张: %p %p len=%d", a, b, a.Len())
	}
	if c := Cached(other); c.Len() != 2 {
		t.Fatalf("换根应重读: len=%d", c.Len())
	}
	Override(&Catalog{jobs: map[string]Job{"x": {ID: "x"}}, jobOrder: []string{"x"}})
	c := Cached(root)
	x, _ := c.Job("x")
	if c.Len() != 1 || x.ID != "x" {
		t.Fatalf("覆写未生效: %+v", c)
	}
	Override(nil)
	if c := Cached(root); c.Len() != 1 || c.Root != root {
		t.Fatalf("还原后应回到缓存: %+v", c)
	}
}

// TestRealRoot 真数据根（NINEYIN_LIFE_TEST_ROOT，缺省跳过）：17 个职业、四大类、
// 5 个拜师组、钓鱼 16 档、采集掉落表、升级需求与采集点行；几个代表值。
func TestRealRoot(t *testing.T) {
	root := os.Getenv("NINEYIN_LIFE_TEST_ROOT")
	if root == "" {
		t.Skip("NINEYIN_LIFE_TEST_ROOT 未设置")
	}
	c := LoadRoot(root)
	if c.Len() != 17 {
		t.Fatalf("职业个数 = %d（应 17）", c.Len())
	}
	if len(c.JobTypes()) != 4 || len(c.fishing) != 16 || len(c.gather) < 1000 || len(c.groups) != 5 {
		t.Fatalf("大类 %d 钓鱼档 %d 掉落 %d 拜师组 %d", len(c.JobTypes()), len(c.fishing), len(c.gather), len(c.groups))
	}
	job, _ := c.Job("sh_kg")
	jt, _ := c.JobTypeOf("sh_kg")
	group, _ := c.StudyGroupOf("sh_kg")
	if job.Tool != "tool_kg_01" || jt.TypeName != "采集类" || group.StudyNumLimit != 5 || group.Cost(0) != 10 || group.Cost(4) != 105000 {
		t.Errorf("矿工: job=%+v type=%+v group=%+v", job, jt, group)
	}
	if group, _ := c.StudyGroupOf("sh_tj"); group.StudyNumLimit != 2 || group.Cost(1) != 200000 {
		t.Errorf("铁匠拜师组 = %+v", group)
	}
	if f, _ := c.Fishing(14); f.BeginValue != 40 || f.Error != 5 || f.PullRatio != 41 {
		t.Errorf("钓鱼 14 档 = %+v", f)
	}
	if d, ok := c.GatherDrop("fishnpc10076"); !ok || d.Common[0] != "fish_10190" || d.Special[0] != "fish_10197" {
		t.Errorf("鱼群掉落 = %+v ok=%t", d, ok)
	}
	// 等级表与采集点行：17 个职业都有升级需求；矿 / 树 / 草药 / 鱼群四类采集点的代表值。
	missing := 0
	for _, job := range c.Jobs() {
		if len(c.LevelNeed(job.ID)) == 0 {
			missing++
		}
	}
	if missing != 0 || len(c.nodes) < 440 {
		t.Errorf("升级需求缺 %d 个职业；采集点行 %d", missing, len(c.nodes))
	}
	if need := c.LevelNeed("sh_kg"); len(need) < 9 || need[0] != 1200 || need[1] != 2880 {
		t.Errorf("矿工升级需求 = %v", need)
	}
	mine, ok := c.Node("kuangshi_1001npc01")
	if !ok || mine.NpcType != NodeTypeMine || mine.Job != "sh_kg" || mine.ChannelMS != 5000 || mine.Range != 2.5 || mine.MaxCount != 3 {
		t.Errorf("铁矿 = %+v", mine)
	}
	fish, ok := c.Node("fishnpc10076")
	if !ok || !fish.IsFishSchool() || fish.FishTier != 15 || fish.JobLevel != 280 {
		t.Errorf("白鲟群 = %+v", fish)
	}
	if prize, ok := c.LevelPrize("sh_kg", 1); !ok || prize.Faculty != 1000 {
		t.Errorf("矿工 1 级奖励 = %+v ok=%t", prize, ok)
	}
	if ids := c.Origins("sh_kg"); len(ids) != 9 || ids[0] != 1201 || ids[8] != 1209 {
		t.Errorf("矿工到级身份 = %v", ids)
	}
}
