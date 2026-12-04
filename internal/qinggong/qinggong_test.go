package qinggong

// qinggong_test.go 合成 GBK 树装载 + 部署根核对（NINEYIN_QINGGONG_ROOT）。

import (
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/text/encoding/simplifiedchinese"
)

const sampleDefine = `
[qinggong_9]
Name=轻身术
Type=9
Consume=10
CanDelete=1

[qinggong_20]
Name=高阶轻功：大跳
Type=20
Consume=25
Para1=23
BufferID=buf_DHadd_2rd

[qinggong_21]
Name=一段冲刺
Type=21
Consume=25
Para1=15
Para2=30

[qinggong_24]
Name=滑翔
Type=24
Consume=5
Para1=5
BufferID=buf_qg_gliding

[qinggong_25]
Name=急降
Type=25
Consume=15
Para1=30
Para2=40
BufferID=buf_qg_dive
`

const sampleSkill = `
[QG_JH_gj_001]
script=QGSkill
StaticData=1073
ItemType=1005
QTypeID=5
Name=百鸟凌云

[QG_JH_gjskill_001]
script=QGSkill
StaticData=7001
ItemType=1005
QTypeID=5
Name=秘策·云行九霄

[QG_JH_04_001]
script=QGSkill
StaticData=4001
ItemType=1005
QTypeID=5
Name=云龙折

[QG_SL_001]
script=QGSkill
StaticData=4001
ItemType=1005
QTypeID=5
Name=门派轻功
`

const sampleStatic = `
[1073]
MinVarPropNo=107301
MaxVarPropNo=107301
QingGongName=qinggong_gaojie
QingGongType=21

[7001]
MinVarPropNo=700101
MaxVarPropNo=700105
QingGongName=qinggong_gaojie
QingGongType=20

[4001]
MinVarPropNo=400101
MaxVarPropNo=400105
QingGongName=qinggong_4
QingGongType=4
`

const sampleProp = `
[107301]
Level=1
UpgradeExp=0

[700101]
Level=1
UpgradeExp=100
@PropModifyPackRec=32661
[700102]
Level=2
UpgradeExp=200
[700103]
Level=3
UpgradeExp=300
[700104]
Level=4
UpgradeExp=400
[700105]
Level=5
UpgradeExp=0
Consumedec=7
`

const sampleRush = `
[QG]
QG_JH_gj_001=qgskill_gj_air_rush_1_typ1
QG_JH_gj_003=qgskill_gj_air_rush_1_typ3

[QG_TYPE]
QG_JH_gj_001=1
QG_JH_gj_003=3

[QG_SKILL]
r=qgskill_gj_air_rush_1_typ1
r=qgskill_gj_air_rush_2_typ1
r=qgskill_gj_air_rush_3_typ1
`

const sampleActiveRule = `
[ng_shaolin]
r=QG_EM_001,QG_JH_02_001,QG_JH_04_001
`

const samplePageIndex = `
[qinggong_type_5]
r=qinggong_gaojie;QG_JH_gj_001;QG_JH_gj_002;QG_JH_gj_003;QG_JH_gj_004;QG_JH_gj_006;QG_JH_gjskill_001
`

// writeTree 落一棵合成数据根（GBK 编码——真实树是 GBK，顺带核转码链）。
func writeTree(t *testing.T, withIndex bool) string {
	t.Helper()
	root := t.TempDir()
	files := map[string]string{
		filepath.Join("share", "skill", "qinggong", "qgdefine.ini"):      sampleDefine,
		filepath.Join("share", "skill", "qinggong", "qgskill.ini"):       sampleSkill,
		filepath.Join("share", "skill", "qinggong", "qgskillstatic.ini"): sampleStatic,
		filepath.Join("share", "skill", "qinggong", "qgskillprop.ini"):   sampleProp,
		filepath.Join("share", "skill", "qinggong", "gj_qg_skill.ini"):   sampleRush,
		filepath.Join("share", "skill", "qinggong", "qgactiverule.ini"):  sampleActiveRule,
		filepath.Join("share", "faculty", "wuxuelevelinfo.ini"):          "[QG_JH_gjskill_001]\nr=1,79600,172\nr=2,90000,172\n",
		filepath.Join("share", "faculty", "wuxuebaseinfo.ini"):           "[QG_JH_04_001]\nAveragequality=2\nnFacultyType=3\nnQuality=2\nnWuXing=5\n",
	}
	if withIndex {
		files[filepath.Join("ini", "ui", "wuxue", "qinggong_type.ini")] = samplePageIndex
	}
	for rel, text := range files {
		path := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		encoded, err := simplifiedchinese.GB18030.NewEncoder().Bytes([]byte(text))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, encoded, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

func TestLoadDefine(t *testing.T) {
	c, err := Load(writeTree(t, false))
	if err != nil {
		t.Fatal(err)
	}
	def, ok := c.Lookup("qinggong_20")
	if !ok || def.Consume != 25 || def.Type != 20 || def.Para1 != 23 || def.BufferID != "buf_DHadd_2rd" {
		t.Fatalf("qinggong_20 = %+v", def)
	}
	if def, _ := c.Lookup("qinggong_9"); !def.CanDelete {
		t.Fatal("qinggong_9 应 CanDelete=1")
	}
	if _, ok := ActionNumber("qinggong_24"); !ok {
		t.Fatal("ActionNumber(qinggong_24)")
	}
	if _, ok := ActionNumber("qinggong_x"); ok {
		t.Fatal("ActionNumber(qinggong_x) 应失败")
	}
}

func TestRushSkillNames(t *testing.T) {
	if name := RushSkillName(2, 7); name != "qgskill_gj_air_rush_2_typ7" {
		t.Fatalf("RushSkillName = %q", name)
	}
	seg, typ, ok := ParseRushSkill("qgskill_gj_air_rush_1_typ7")
	if !ok || seg != 1 || typ != 7 {
		t.Fatalf("ParseRushSkill = %d,%d,%v", seg, typ, ok)
	}
	if _, _, ok := ParseRushSkill("qgskill_gj_air_rush_4_typ1"); ok {
		t.Fatal("4 段不在受理面")
	}
	if got := RewriteRushSegment("qgskill_gj_air_rush_1_typ7", 3); got != "qgskill_gj_air_rush_3_typ7" {
		t.Fatalf("RewriteRushSegment = %q", got)
	}
}

func TestLoadAllFallback(t *testing.T) {
	// 无页索引：收录面回落——门派前缀整批剔除，QG_JH_04_001 靠 qgactiverule
	// 行收录，QG_JH_gj_001 / gjskill_001 靠 qinggong_gaojie 类别收录。
	set, err := LoadAll(writeTree(t, false))
	if err != nil {
		t.Fatal(err)
	}
	if set.Index != nil {
		t.Fatal("无页索引时 Index 应为 nil")
	}
	for _, id := range []string{"QG_JH_gj_001", "QG_JH_gjskill_001", "QG_JH_04_001"} {
		if _, ok := set.Skill(id); !ok {
			t.Fatalf("%s 应被收录", id)
		}
	}
	if _, ok := set.Skill("QG_SL_001"); ok {
		t.Fatal("门派前缀应被剔除")
	}
	if typ, ok := set.TypOf("QG_JH_gj_003"); !ok || typ != 3 {
		t.Fatalf("TypOf(QG_JH_gj_003) = %d,%v", typ, ok)
	}
	if name := set.RushSkillOf("QG_JH_gj_003", 2); name != "qgskill_gj_air_rush_2_typ3" {
		t.Fatalf("RushSkillOf = %q", name)
	}
	if name := set.RushSkillOf("QG_JH_gj_006", 1); name != "qgskill_gj_air_rush_1_typ1" {
		t.Fatalf("未知套路应回落 typ1，got %q", name)
	}
}

func TestLoadAllWithIndex(t *testing.T) {
	// 有页索引：只留索引收录的技能（页内 gj_003 在索引里，但 QG_JH_04_001
	// 不在高阶页 → 被剔；qgactiverule 收录面让位）。
	set, err := LoadAll(writeTree(t, true))
	if err != nil {
		t.Fatal(err)
	}
	if set.Index == nil || len(set.Index.SkillsByCategory("qinggong_gaojie")) != 6 {
		t.Fatalf("高阶页 = %v", set.Index.SkillsByCategory("qinggong_gaojie"))
	}
	for _, id := range []string{"QG_JH_gj_001", "QG_JH_gjskill_001"} {
		if _, ok := set.Skill(id); !ok {
			t.Fatalf("%s 应保留", id)
		}
	}
	if _, ok := set.Skill("QG_JH_04_001"); ok {
		t.Fatal("页索引收录面应剔掉不在页里的技能")
	}
}

func TestSkillLevels(t *testing.T) {
	set, err := LoadAll(writeTree(t, false))
	if err != nil {
		t.Fatal(err)
	}
	skill, ok := set.Skill("QG_JH_gjskill_001")
	if !ok {
		t.Fatal("gjskill_001 应在目录")
	}
	if skill.Level != 1 || skill.MaxLevel != 5 || skill.QingGongType != 20 {
		t.Fatalf("gjskill_001 层信息 = %+v", skill)
	}
	if skill.UpgradeExpAt(1) != 79600 {
		t.Fatalf("wuxuelevelinfo 应覆盖 UpgradeExp，got %d", skill.UpgradeExpAt(1))
	}
	if skill.VarPropNoAt(3) != 700103 {
		t.Fatalf("VarPropNoAt(3) = %d", skill.VarPropNoAt(3))
	}
	if got := set.SkillLevelOf("QG_JH_gjskill_001", 0); got != 1 {
		t.Fatalf("缺省层 = %d, want 1", got)
	}
	if got := set.SkillLevelOf("QG_JH_gjskill_001", 4); got != 4 {
		t.Fatalf("存档层 = %d, want 4", got)
	}
}

// TestViewColumns View46 行的三列来源：Consumedec 取该层 qgskillprop 行、Quality /
// WuXing 取 wuxuebaseinfo 的节；大轻功本体判定。
func TestViewColumns(t *testing.T) {
	set, err := LoadAll(writeTree(t, false))
	if err != nil {
		t.Fatal(err)
	}
	gjskill := mustSkill(t, set, "QG_JH_gjskill_001")
	if got := gjskill.ModifyPacksAt(5).ConsumeDec; got != 7 {
		t.Fatalf("gjskill_001 五层 Consumedec = %d, want 7", got)
	}
	if got := gjskill.ModifyPacksAt(1).ConsumeDec; got != 0 {
		t.Fatalf("gjskill_001 一层 Consumedec = %d, want 0（该层行没有）", got)
	}
	if gjskill.Quality != 0 || gjskill.WuXing != 0 {
		t.Fatalf("wuxuebaseinfo 没有节的实例两列应 0: %d/%d", gjskill.Quality, gjskill.WuXing)
	}
	passive := mustSkill(t, set, "QG_JH_04_001")
	if passive.Quality != 2 || passive.WuXing != 5 {
		t.Fatalf("QG_JH_04_001 Quality/WuXing = %d/%d, want 2/5", passive.Quality, passive.WuXing)
	}
	flight := mustSkill(t, set, "QG_JH_gj_001")
	if !flight.IsHighFlight() || flight.QingGongType != HighFlightType {
		t.Fatalf("gj_001 应是大轻功本体: %+v", flight)
	}
	if gjskill.IsHighFlight() || passive.IsHighFlight() {
		t.Fatal("秘策 / 被动不是大轻功本体")
	}
	if flight.ModifyPacksAt(1).ConsumeDec != 0 {
		t.Fatal("大轻功本体层行没有 Consumedec")
	}
}

// mustSkill 目录里没有该技能时测试失败。
func mustSkill(t *testing.T, set *Set, id string) Skill {
	t.Helper()
	skill, ok := set.Skill(id)
	if !ok {
		t.Fatalf("%s 不在目录", id)
	}
	return skill
}

// TestLoadRealRoot 部署根核对（NINEYIN_QINGGONG_ROOT 缺根 skip）：
// gj_001 单层 Type 21、gjskill_001 五层 Type 20、高阶动作消耗值；View46 行三列
// 对官服大号登录帧上的值（#2067..#2071）。
func TestLoadRealRoot(t *testing.T) {
	root := os.Getenv("NINEYIN_QINGGONG_ROOT")
	if root == "" {
		t.Skip("NINEYIN_QINGGONG_ROOT 未设置")
	}
	set, err := LoadAll(root)
	if err != nil {
		t.Fatal(err)
	}
	gj, ok := set.Skill("QG_JH_gj_001")
	if !ok {
		t.Fatal("QG_JH_gj_001 应在目录")
	}
	if gj.QingGongType != 21 || gj.MaxLevel != 1 || gj.QingGongName != "qinggong_gaojie" {
		t.Fatalf("QG_JH_gj_001 = %+v", gj)
	}
	gjskill, ok := set.Skill("QG_JH_gjskill_001")
	if !ok {
		t.Fatal("QG_JH_gjskill_001 应在目录")
	}
	if gjskill.QingGongType != 20 || gjskill.MaxLevel != 5 {
		t.Fatalf("QG_JH_gjskill_001 = %+v", gjskill)
	}
	for id, want := range map[string]int32{"qinggong_20": 25, "qinggong_21": 25, "qinggong_24": 5, "qinggong_25": 15} {
		def, ok := set.Actions.Lookup(id)
		if !ok || def.Consume != want {
			t.Fatalf("%s Consume = %d (found=%t), want %d", id, def.Consume, ok, want)
		}
	}
	if typ, ok := set.TypOf("QG_JH_gj_001"); !ok || typ != 1 {
		t.Fatalf("TypOf(QG_JH_gj_001) = %d,%v", typ, ok)
	}
	// View46 行三列对官服大号登录帧（大号登陆.pcapng #2067..#2071）：四个江湖被动
	// 五层的 Consumedec、品阶 / 五行；蝶恋花一行没有这三列。
	for id, want := range map[string]int32{"QG_JH_03_001": 2, "QG_JH_04_001": 7, "QG_JH_05_001": 9, "QG_JH_06_001": 5} {
		skill := mustSkill(t, set, id)
		if skill.MaxLevel != 5 || skill.ModifyPacksAt(5).ConsumeDec != want || skill.Quality != 2 || skill.WuXing != 5 {
			t.Fatalf("%s = 五层 Consumedec %d Quality %d WuXing %d MaxLevel %d, want %d/2/5/5",
				id, skill.ModifyPacksAt(5).ConsumeDec, skill.Quality, skill.WuXing, skill.MaxLevel, want)
		}
	}
	gj002 := mustSkill(t, set, "QG_JH_gj_002")
	if gj002.MaxLevel != 1 || gj002.VarPropNoAt(1) != 107401 || gj002.StaticData != 1074 || gj002.ItemType != 1005 ||
		gj002.ModifyPacksAt(1).ConsumeDec != 0 || gj002.Quality != 0 || gj002.WuXing != 0 || !gj002.IsHighFlight() {
		t.Fatalf("QG_JH_gj_002 = %+v", gj002)
	}
}
