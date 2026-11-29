package modifypack

// realdata_test.go 真实 share 树对拍：数据根取 env NINEYIN_DATA_ROOT，否则
// 仓内 testdata；没有 share/modifypack/proppack.ini 时跳过。锚点包取自设计书
// §2.2 的审计样本，逐行断言装载器对真实数据的口径（逐槽百分比、公式引用、
// 值表达式、行级条件、空 mode、残行）。断言用「包含这些行」而不是全等——
// 部署根与客户端树的版本可能不同。

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/lizhanyin/9yin-server-go/internal/mpq/res"
)

func realRoot(t *testing.T) string {
	t.Helper()
	root := strings.TrimSpace(os.Getenv("NINEYIN_DATA_ROOT"))
	if root == "" {
		root = filepath.Join("..", "..", "testdata")
	}
	probe := filepath.Join(root, "share", "modifypack", "proppack.ini")
	if _, err := res.Stat(probe); err != nil {
		t.Skipf("数据根没有 share/modifypack/proppack.ini（%v）；设 NINEYIN_DATA_ROOT 指向带 share 的数据根", err)
	}
	return root
}

// rowKey 行的可读键：属性=值/mode[，缺省 mode][，条件]；值表达式写成
// 属性=(原文)/mode。
func rowKey(r Row) string {
	value := fmt.Sprintf("%g", r.Value)
	if r.Expr != nil {
		value = "(" + r.Expr.Text + ")"
	}
	s := r.Prop + "=" + value + "/" + r.Mode.String()
	if r.ModeDefaulted {
		s += "/defaulted"
	}
	if r.Cond != "" {
		s += "/cond=" + r.Cond
	}
	return s
}

type anchor struct {
	id       string
	category string
	belong   string
	comment  string // Comment 的前缀
	minRows  int
	has      []string // 必须包含的行
}

func TestRealPropPackAnchors(t *testing.T) {
	set, err := Load(realRoot(t))
	if err != nil {
		t.Fatal(err)
	}
	st := set.Stats
	skipped := map[string]int{}
	for reason, n := range st.Skipped[Prop] {
		skipped[reason] = n
	}
	t.Logf("数据根 %s：proppack 节 %d 行 %d（百分比 %d 公式 %d 表达式 %d 缺省 mode %d 带条件 %d）；丢弃 %v；其它键 %d；重复节 %d；缺席 %v",
		set.Source, st.Packs[Prop], st.Rows[Prop], st.Percent[Prop], st.Formula[Prop], st.Expr[Prop], st.ModeDefaulted[Prop], st.Cond[Prop],
		skipped, st.OtherKeys[Prop], st.DuplicateSections[Prop], set.Missing)

	anchors := []anchor{
		{id: "54001", category: "2", has: []string{ // 经脉 1 级包
			"MaxParryAdd=147/add", "MinMagicDefAdd=5/add", "SpiAdd=2/add", "StaAdd=2/add", "MaxHPAdd=85/add", "MaxMPAdd=20/add"}},
		{id: "96742", belong: "12", has: []string{ // mode 1 成对写：基础槽与加成槽各 −10%
			"MaxHPAdd=-10/percent", "MaxHP=-10/percent"}},
		{id: "22209", category: "2", comment: "内功威力提高", has: []string{ // mode 2 公式引用
			"ShotPowerAdd=38459/formula", "MeleePowerAdd=38459/formula", "MagicPowerAdd=38459/formula", "MaxHPAdd=38462/formula"}},
		{id: "14884", minRows: 9, comment: "镇派兵器", has: []string{ // 行级条件
			"MaxHPAdd=1500/add/cond=121225"}},
		{id: "13047", category: "6", has: []string{"MinMeleeDamage=14/add", "MaxMeleeDamage=14/add"}}, // 武器包：直接写 X 名
		{id: "1511", belong: "3", comment: "外功与内功防御提升80%", has: []string{"PhyDefAdd=80/percent", "MinMagicDefAdd=80/percent"}},
		{id: "6346", has: []string{"RunSpeedAdd=-60/percent", "MountRunSpeedAdd=-60/percent"}},
		{id: "6301", category: "1", has: []string{"CantMove=1/add"}}, // 布尔控制行
		{id: "6364", has: []string{"CantMove=1/add", "CantUseSkill=1/add", "CantUseItem=1/add"}},
		{id: "96557", has: []string{ // 空 mode 与表外的 X 名
			"PhyVaProb=2.5/add", "MagicVaProb=2.5/add", "PhyVaDamage=7/add", "MagicVaDamage=7/add/defaulted"}},
		{id: "6701", category: "2", comment: "生命上限提高2%", has: []string{"MaxHPAdd=2/percent"}},
		{id: "29389", has: []string{ // 值表达式：按五维总量的比例给加成
			"StrAdd=(Str$+StrAdd$*0.08)/add", "DexAdd=(Dex$+DexAdd$*0.08)/add", "IngAdd=(Ing$+IngAdd$*0.08)/add"}},
		{id: "35432", has: []string{ // 残行 ",60,1=" 应被忽略，只剩三条完整行
			"MagicPowerAdd=60/percent", "MeleePowerAdd=60/percent", "ShotPowerAdd=60/percent"}},
	}
	for _, a := range anchors {
		pack, ok := set.Prop(a.id)
		if !ok {
			t.Logf("锚点包 %s 不在这份数据里，跳过", a.id)
			continue
		}
		have := map[string]bool{}
		for _, row := range pack.Rows {
			have[rowKey(row)] = true
		}
		for _, want := range a.has {
			if !have[want] {
				t.Errorf("包 %s 缺行 %s（实际 %v）", a.id, want, pack.Rows)
			}
		}
		if a.category != "" && pack.Category != a.category {
			t.Errorf("包 %s PackCategory=%q，应为 %q", a.id, pack.Category, a.category)
		}
		if a.belong != "" && pack.BelongCategory != a.belong {
			t.Errorf("包 %s BelongCategory=%q，应为 %q", a.id, pack.BelongCategory, a.belong)
		}
		if a.comment != "" && !strings.HasPrefix(pack.Comment, a.comment) {
			t.Errorf("包 %s Comment=%q，应以前缀 %q 开头", a.id, pack.Comment, a.comment)
		}
		if len(pack.Rows) < a.minRows {
			t.Errorf("包 %s 只有 %d 行，应不少于 %d", a.id, len(pack.Rows), a.minRows)
		}
	}

	// 全表解析质量：真实表应同时有四种行形态，丢弃的只剩空值之类的极少行。
	if st.Formula[Prop] == 0 || st.Percent[Prop] == 0 || st.Cond[Prop] == 0 || st.Expr[Prop] < 500 {
		t.Errorf("真实表应有公式 / 百分比 / 条件 / 表达式行：%d / %d / %d / %d",
			st.Formula[Prop], st.Percent[Prop], st.Cond[Prop], st.Expr[Prop])
	}
	dropped := 0
	for _, n := range st.Skipped[Prop] {
		dropped += n
	}
	if dropped > 100 {
		t.Errorf("proppack 丢弃行 %d，偏多：%v 样本 %v", dropped, skipped, st.Samples)
	}
	if st.OtherKeys[Prop] > 400 {
		t.Errorf("proppack 其它键 %d 行，偏多（残行应在两百行以内）", st.OtherKeys[Prop])
	}
	for _, sample := range st.Samples {
		t.Logf("丢弃样本: %s", sample)
	}
}

func TestRealAllKinds(t *testing.T) {
	root := realRoot(t)
	set, err := Load(root, Prop, NpcInit, Skill, Buff, Equip)
	if err != nil {
		t.Fatal(err)
	}
	st := set.Stats
	t.Logf("proppack_fornpcinit 节 %d；skillpack 节 %d 行 %d；buffpack 节 %d 行 %d；equippack 节 %d 行 %d；缺席 %v",
		st.Packs[NpcInit], st.Packs[Skill], st.Rows[Skill], st.Packs[Buff], st.Rows[Buff], st.Packs[Equip], st.Rows[Equip], set.Missing)

	if pack, ok := set.Pack(NpcInit, "1"); ok { // NPC 实力包全是加成槽行
		have := map[string]bool{}
		for _, row := range pack.Rows {
			have[rowKey(row)] = true
		}
		for _, want := range []string{"PhyHitAdd=200/add", "AIPhyDefAdd=3000/add", "MaxHPAdd=50000/add", "PhyDefAdd=2000/add", "VaDefAdd=300/add"} {
			if !have[want] {
				t.Errorf("NPC 实力包 1 缺行 %s", want)
			}
		}
	}
	if pack, ok := set.Pack(Skill, "6311"); ok { // 技能参数包：目标位是技能 ID
		if pack.Rows[0].Target != "CS_wd_tjq08" || rowKey(pack.Rows[0]) != "PhyDamageMul=0.35/add" {
			t.Errorf("skillpack 6311 首行异常: %+v", pack.Rows[0])
		}
	}
	if pack, ok := set.Pack(Buff, "4"); ok {
		if pack.Rows[0].Target != "buf_qg_climb" || pack.Rows[0].Sub != "0" || pack.Rows[0].Prop != "CCQGP" {
			t.Errorf("buffpack 4 首行异常: %+v", pack.Rows[0])
		}
	}
	if pack, ok := set.Pack(Equip, "1"); ok {
		if pack.Rows[0].Target != "Weapon" || pack.Rows[0].Sub != "101" || pack.Rows[0].Prop != "MinMeleeDamage" {
			t.Errorf("equippack 1 首行异常: %+v", pack.Rows[0])
		}
	}
	for kind := Prop; kind < kindCount; kind++ {
		dropped := 0
		for _, n := range st.Skipped[kind] {
			dropped += n
		}
		if total := st.Rows[kind] + dropped; total > 0 && dropped*20 > total {
			t.Errorf("%s 丢弃行 %d / %d 超过 5%%：%v", kind, dropped, total, st.Skipped[kind])
		}
	}
}
