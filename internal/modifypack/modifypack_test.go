package modifypack

// modifypack_test.go 修改包装载单测：夹具 share 树覆盖五种包的列位、
// 源表脏行口径（+/% 值、空 mode、多打的逗号、裸行、重复节、带批注的
// mode、条件位占位）与缺席降级。

import (
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/text/encoding/simplifiedchinese"
)

func writeTree(t *testing.T, files map[string]string) string {
	t.Helper()
	root := t.TempDir()
	for name, body := range files {
		path := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

func gbk(t *testing.T, s string) string {
	t.Helper()
	out, err := simplifiedchinese.GBK.NewEncoder().Bytes([]byte(s))
	if err != nil {
		t.Fatal(err)
	}
	return string(out)
}

func rowOf(t *testing.T, pack *Pack, prop string) Row {
	t.Helper()
	for _, row := range pack.Rows {
		if row.Prop == prop {
			return row
		}
	}
	t.Fatalf("包 %s 无属性行 %s（共 %d 行）", pack.ID, prop, len(pack.Rows))
	return Row{}
}

func TestLoadPropPacks(t *testing.T) {
	root := writeTree(t, map[string]string{
		// GBK 文本：Comment 走编码自适应。
		"share/modifypack/proppack.ini": gbk(t, "[54001]\n"+
			"PackCategory=2\n"+
			"r=,MaxParryAdd,147,0\n"+
			"r=,MinMagicDefAdd,5,0\n"+
			"r=,SpiAdd,2,0\n"+
			"r=,StaAdd,2,0\n"+
			"r=,MaxHPAdd,85,0\n"+
			"r=,MaxMPAdd,20,0\n"+
			"Comment=招架耐力提高147,内功防御提高5\n"+
			"[96742]\n"+
			"BelongCategory=12\n"+
			"r=,MaxHPAdd,-10,1,\n"+
			"r=,MaxHP,-10,1,\n"+
			"Comment=血量减少10%\n"+
			"[22209]\n"+
			"PackCategory=2\n"+
			"r=,ShotPowerAdd,38459,2,\n"+
			"r=,MaxHPAdd,38462,2,\n"+
			"Comment=内功威力提高180\n"+
			"[14884]\n"+
			"r=,MaxHPAdd,1500,0,121225\n"+
			"r=,MaxHPAdd,2500,0,0\n"+
			"r=,MaxHPAdd,3000,0,\n"+
			"[9797]\n"+
			"comment=lower case\n"+
			"[noheader]\n"+
			"r=,StrAdd,2,0\n"),
	})
	set, err := Load(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(set.Missing) != 1 || set.Missing[0] != NpcInit {
		t.Fatalf("缺省种类应只报 NpcInit 缺席，got %v", set.Missing)
	}

	meridian, ok := set.Prop("54001")
	if !ok {
		t.Fatal("缺包 54001")
	}
	if meridian.Kind != Prop || meridian.Category != "2" || len(meridian.Rows) != 6 {
		t.Fatalf("54001 头部异常: %+v", meridian)
	}
	if meridian.Comment != "招架耐力提高147,内功防御提高5" {
		t.Fatalf("GBK Comment 解码错: %q", meridian.Comment)
	}
	if row := rowOf(t, meridian, "MaxParryAdd"); row.Value != 147 || row.Mode != ModeAdd || row.Cond != "" || row.ModeDefaulted {
		t.Fatalf("MaxParryAdd 行异常: %+v", row)
	}
	if row := rowOf(t, meridian, "MinMagicDefAdd"); row.Value != 5 || row.Ord != 1 {
		t.Fatalf("MinMagicDefAdd 行异常: %+v", row)
	}

	// mode 1 逐槽百分比：基础槽与加成槽成对各写一行。
	pair, _ := set.Prop("96742")
	if len(pair.Rows) != 2 || pair.BelongCategory != "12" {
		t.Fatalf("96742 异常: %+v", pair)
	}
	for _, prop := range []string{"MaxHPAdd", "MaxHP"} {
		if row := rowOf(t, pair, prop); row.Mode != ModePercent || row.Value != -10 || row.Cond != "" {
			t.Fatalf("96742 %s 行异常: %+v", prop, row)
		}
	}

	// mode 2：值位是公式行 ID。
	formula, _ := set.Prop("22209")
	if row := rowOf(t, formula, "ShotPowerAdd"); row.Mode != ModeFormula || row.Value != 38459 {
		t.Fatalf("22209 ShotPowerAdd 异常: %+v", row)
	}
	if row := rowOf(t, formula, "MaxHPAdd"); row.Mode != ModeFormula || row.Value != 38462 {
		t.Fatalf("22209 MaxHPAdd 异常: %+v", row)
	}

	// 条件位：实值保留，占位 0 与空位归一为空。
	cond, _ := set.Prop("14884")
	if rows := cond.Rows; len(rows) != 3 || rows[0].Cond != "121225" || rows[1].Cond != "" || rows[2].Cond != "" {
		t.Fatalf("14884 条件位异常: %+v", rows)
	}

	if pack, _ := set.Prop("9797"); pack.Comment != "lower case" {
		t.Fatalf("小写 comment 键应照收: %q", pack.Comment)
	}

	stats := set.Stats
	if stats.Packs[Prop] != 6 || stats.Rows[Prop] != 14 {
		t.Fatalf("统计异常: 包 %d 行 %d", stats.Packs[Prop], stats.Rows[Prop])
	}
	if stats.Percent[Prop] != 2 || stats.Formula[Prop] != 2 || stats.Cond[Prop] != 1 {
		t.Fatalf("mode/条件统计异常: %+v", stats)
	}
	if len(stats.Samples) != 0 {
		t.Fatalf("干净夹具不应有丢弃样本: %v", stats.Samples)
	}
}

func TestDirtyRows(t *testing.T) {
	root := writeTree(t, map[string]string{
		"share/modifypack/proppack.ini": "[dirty]\n" +
			"r=,RunSpeedAdd,+30,1\n" +
			"r=,RunSpeedAdd,+30%,1\n" +
			"r=,MagicPowerAdd,-20%,1\n" +
			"r=,CantUseSkill,1,\n" +
			"r=,MaxHP,40,0（装备用）\n" +
			"r=,PhyDefAdd,,0,\n" +
			"r=,QingGongConsumeMul,-0.3,,\n" +
			"r=,,StrAdd,3,0\n" +
			"r=,,,,840\n" +
			"红杏含笑麻痹效果\n" +
			"r=,WalkSpeedAdd,0.5,0\n" +
			"r=,CoolDownTimeMul,abc,0\n" +
			"r=,StrAdd,1,7\n" +
			"r=,PhyDefAdd,PhyDef$+PhyDefAdd$*-0.1,0\n" +
			"r=,MaxMPAdd,1+2,0\n",
	})
	set, err := Load(root)
	if err != nil {
		t.Fatal(err)
	}
	pack, _ := set.Prop("dirty")
	if len(pack.Rows) != 10 {
		t.Fatalf("应解析成功 10 行，got %d: %+v", len(pack.Rows), pack.Rows)
	}
	if row := rowOf(t, pack, "RunSpeedAdd"); row.Value != 30 || row.Mode != ModePercent {
		t.Fatalf("带 + 号与 %% 号的值应清洗为 30: %+v", row)
	}
	if row := rowOf(t, pack, "CantUseSkill"); !row.ModeDefaulted || row.Mode != ModeAdd {
		t.Fatalf("空 mode 应按直加并打标: %+v", row)
	}
	if row := rowOf(t, pack, "MaxHP"); row.Value != 40 || row.Mode != ModeAdd || row.ModeDefaulted {
		t.Fatalf("带批注的 mode 应取前导数字: %+v", row)
	}
	if row := rowOf(t, pack, "QingGongConsumeMul"); row.Value != -0.3 || row.Cond != "" {
		t.Fatalf("QingGongConsumeMul 异常: %+v", row)
	}
	if row := rowOf(t, pack, "StrAdd"); row.Value != 3 {
		t.Fatalf("多打的前导逗号应剥掉: %+v", row)
	}
	if row := rowOf(t, pack, "PhyDefAdd"); row.Expr == nil || row.Expr.Text != "PhyDef$+PhyDefAdd$*-0.1" || row.Value != 0 {
		t.Fatalf("值表达式应保留已解析形式: %+v", row)
	}
	if got := rowOf(t, pack, "PhyDefAdd").Expr.Eval(func(name string) float64 { return 10 }); got != -2 {
		t.Fatalf("表达式应顺序求值（(10+10)×−0.1 应 −2）: %v", got)
	}
	if row := rowOf(t, pack, "MaxMPAdd"); row.Expr != nil || row.Value != 3 {
		t.Fatalf("纯数字算式应算成常量: %+v", row)
	}
	if set.Stats.Expr[Prop] != 1 {
		t.Fatalf("表达式行统计应 1: %d", set.Stats.Expr[Prop])
	}

	// 丢弃：值空 1、值非数 1、字段不足 1；mode 越界 1。
	skipped := set.Stats.Skipped[Prop]
	if skipped["value"] != 2 || skipped["short"] != 1 || skipped["mode"] != 1 {
		t.Fatalf("丢弃统计异常: %v 样本 %v", skipped, set.Stats.Samples)
	}
	if set.Stats.OtherKeys[Prop] != 1 {
		t.Fatalf("裸行应计入 OtherKeys: %d", set.Stats.OtherKeys[Prop])
	}
	if set.Stats.ModeDefaulted[Prop] != 2 {
		t.Fatalf("缺省 mode 行数应 2: %d", set.Stats.ModeDefaulted[Prop])
	}
}

func TestDuplicateSectionKeepsFirst(t *testing.T) {
	root := writeTree(t, map[string]string{
		"share/modifypack/proppack.ini": "[dup]\nr=,StrAdd,1,0\n[dup]\nr=,StrAdd,2,0\n",
	})
	set, err := Load(root)
	if err != nil {
		t.Fatal(err)
	}
	pack, _ := set.Prop("dup")
	if len(pack.Rows) != 1 || pack.Rows[0].Value != 1 {
		t.Fatalf("重复节应首见为准: %+v", pack.Rows)
	}
	if set.Stats.DuplicateSections[Prop] != 1 || set.Stats.Packs[Prop] != 1 {
		t.Fatalf("重复节统计异常: %+v", set.Stats)
	}
}

func TestOtherKindColumns(t *testing.T) {
	root := writeTree(t, map[string]string{
		"share/modifypack/proppack.ini":            "[1]\nr=,MaxHPAdd,10,0\n",
		"share/modifypack/proppack_fornpcinit.ini": "[1]\nr=,PhyHitAdd,200,0,,\nr=,PhyDefAdd,2000,0\n",
		"share/modifypack/skillpack.ini": "[6311]\nPackCategory=5\nr=CS_wd_tjq08,PhyDamageMul,0.35,0\nr=CS_wd_tjq08,StiDamageMul,0.35,0\n" +
			"Comment=太极拳的开太极威力增加3.5成\n[2]\nr=mp_sl_04_02,Consume,1,0\n[3]\nr=CS_x,SomeName,some_text,0\nr=CS_x,,x,0\n",
		"share/modifypack/buffpack.ini":       "[4]\nPackCategory=1\nComment=爬墙消耗减1\nr=buf_qg_climb,0,CCQGP,1,0\n",
		"share/modifypack/equippack.ini":      "[1]\nr=Weapon,101,,MinMeleeDamage,1,0\nr=Weapon,101,,MaxMeleeDamage,1,0\nComment=使用刀类武器时武器攻击力提升1点\n",
		"share/modifypack/does-not-exist.ini": "",
	})
	set, err := Load(root, Prop, NpcInit, Skill, Buff, Equip, Skill)
	if err != nil {
		t.Fatal(err)
	}
	if len(set.Missing) != 0 {
		t.Fatalf("五种包都在，不应有缺席: %v", set.Missing)
	}
	if got := set.Count(Skill); got != 3 {
		t.Fatalf("skillpack 节数 %d", got)
	}
	// 技能包的参数值可以是字符串：原文留在 Raw，不当表达式也不丢弃；
	// 参数名为空的行丢弃。
	if pack, _ := set.Pack(Skill, "3"); len(pack.Rows) != 1 || pack.Rows[0].Raw != "some_text" || pack.Rows[0].Expr != nil || pack.Rows[0].Value != 0 {
		t.Fatalf("skillpack 字符串参数值异常: %+v", pack.Rows)
	}
	if set.Stats.Skipped[Skill]["prop"] != 1 {
		t.Fatalf("参数名为空的行应丢弃: %v", set.Stats.Skipped[Skill])
	}
	npc, _ := set.Pack(NpcInit, "1")
	if len(npc.Rows) != 2 || npc.Rows[0].Value != 200 || npc.Rows[0].Cond != "" {
		t.Fatalf("NPC 实力包行异常: %+v", npc.Rows)
	}
	skill, _ := set.Pack(Skill, "6311")
	row := skill.Rows[0]
	if row.Target != "CS_wd_tjq08" || row.Prop != "PhyDamageMul" || row.Value != 0.35 || row.Mode != ModeAdd || row.Ord != 0 {
		t.Fatalf("skillpack 列位异常: %+v", row)
	}
	buff, _ := set.Pack(Buff, "4")
	if row := buff.Rows[0]; row.Target != "buf_qg_climb" || row.Sub != "0" || row.Prop != "CCQGP" || row.Value != 1 {
		t.Fatalf("buffpack 列位异常: %+v", row)
	}
	equip, _ := set.Pack(Equip, "1")
	if row := equip.Rows[0]; row.Target != "Weapon" || row.Sub != "101" || row.Scope != "" || row.Prop != "MinMeleeDamage" || row.Value != 1 {
		t.Fatalf("equippack 列位异常: %+v", row)
	}
}

func TestLoadRequiresProppack(t *testing.T) {
	root := writeTree(t, map[string]string{
		"share/modifypack/buffpack.ini": "[4]\nr=buf_qg_climb,0,CCQGP,1,0\n",
	})
	if _, err := Load(root); err == nil {
		t.Fatal("proppack.ini 缺席应报错")
	}
	if _, err := Load("dir-does-not-exist", Prop, Buff); err == nil {
		t.Fatal("数据根不存在应报错")
	}
	var set *Set
	if _, ok := set.Prop("1"); ok {
		t.Fatal("nil Set 应安全返回 false")
	}
	if set.Count(Prop) != 0 {
		t.Fatal("nil Set 访问器应零值")
	}
	if pack, ok := set.Pack(Prop, "1"); ok || pack != nil {
		t.Fatal("nil Set 不应取到包")
	}
	if _, ok := set.Pack(Kind(9), "1"); ok {
		t.Fatal("越界种类不应取到包")
	}
}

func TestParseHelpers(t *testing.T) {
	if v, ok := parseValue(" 12.5 "); !ok || v != 12.5 {
		t.Fatalf("parseValue 12.5: %v %v", v, ok)
	}
	for _, bad := range []string{"", "%", "+", "abc", "1e999"} {
		if _, ok := parseValue(bad); ok {
			t.Fatalf("parseValue(%q) 应失败", bad)
		}
	}
	if mode, empty, ok := parseMode(""); !ok || !empty || mode != ModeAdd {
		t.Fatalf("空 mode: %v %v %v", mode, empty, ok)
	}
	if mode, empty, ok := parseMode("2"); !ok || empty || mode != ModeFormula {
		t.Fatalf("mode 2: %v %v %v", mode, empty, ok)
	}
	for _, bad := range []string{"3", "12", "x", "（装备用）"} {
		if _, _, ok := parseMode(bad); ok {
			t.Fatalf("parseMode(%q) 应失败", bad)
		}
	}
	if condOf(" 0 ") != "" || condOf("") != "" || condOf("121225") != "121225" {
		t.Fatal("condOf 归一异常")
	}
	if Prop.File() != "proppack.ini" || Kind(-1).File() != "" || Kind(99).File() != "" {
		t.Fatal("Kind.File 异常")
	}
	if Mode(9).String() != "Mode(9)" || Kind(9).String() != "Kind(9)" {
		t.Fatal("越界 String 应兜底")
	}
}
