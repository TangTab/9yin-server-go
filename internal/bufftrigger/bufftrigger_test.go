package bufftrigger

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// writeTables 在临时目录里铺表（空串的文件不写），返回数据根。
func writeTables(t *testing.T, product, override string) string {
	t.Helper()
	root := t.TempDir()
	dir := filepath.Join(root, "ini", "Skill")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, text := range map[string]string{TriggerFile: product, OverrideFile: override} {
		if text == "" {
			continue
		}
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

func mustLoad(t *testing.T, product, override string) *Catalog {
	t.Helper()
	cat, err := Load(writeTables(t, product, override))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	return cat
}

const sample = `<Object>
  <Property ID="buf_ng_a" Event="behit" Chance="10" Add="buf_ng_a_01" CD="buf_ng_a_cd" Source="desc" Clause="被攻击有10%的几率激发真气"/>
  <Property ID="buf_ng_a" Event="behit" Add="buf_ng_a_02" Source="desc" Clause="另一部分冲击周围目标"/>
  <Property ID="buf_ng_a" Event="hit" Cond="mp&lt;40" Chance="12" MP="2%max" CD="buf_ng_a_cd2" Source="desc"/>
  <Property ID="buf_ng_a" Level="3" Event="hit" Cond="mp&lt;40" Chance="20" MP="2%max" Source="desc"/>
  <Property ID="buf_ng_b" Level="2" Event="*" Enabled="0"/>
  <Property ID="buf_ng_b" Event="cast" Heal="30" CDMS="4000" Source="desc"/>
  <Property ID="CS_x01" Event="hit" Target="victim" Add="buf_CS_x01" AddLevel="6" Source="desc"/>
</Object>
`

func TestLoadAndQuery(t *testing.T) {
	cat := mustLoad(t, sample, "")
	if total, overrides, missing := cat.Count(); total != 7 || overrides != 0 || missing {
		t.Fatalf("Count = %d/%d/%t", total, overrides, missing)
	}
	if got := strings.Join(cat.IDs(), ","); got != "CS_x01,buf_ng_a,buf_ng_b" {
		t.Fatalf("IDs = %s", got)
	}
	// 同一事件两行（挂不同的状态）都在。
	rows := cat.For("buf_ng_a", 1, EventBeHit)
	if len(rows) != 2 || rows[0].Add != "buf_ng_a_01" || rows[1].Add != "buf_ng_a_02" {
		t.Fatalf("behit 行 = %+v", rows)
	}
	if rows[0].Chance != 10 || rows[0].CD != "buf_ng_a_cd" || rows[0].Target != "self" || rows[0].Source != "desc" {
		t.Fatalf("行 0 = %+v", rows[0])
	}
	// 等级回落：1 级拿全等级行，3 级拿 3 级的行。
	if got := cat.For("buf_ng_a", 1, EventHit); len(got) != 1 || got[0].Chance != 12 || got[0].Cond != "mp<40" || got[0].MP != "2%max" {
		t.Fatalf("1 级 hit = %+v", got)
	}
	// 逐级行只在自己的等级上生效（同 hiteffect）：3 级 20%，别的等级都是全等级行。
	if got := cat.For("buf_ng_a", 3, EventHit); len(got) != 1 || got[0].Chance != 20 || got[0].Level != 3 {
		t.Fatalf("3 级 hit = %+v", got)
	}
	if got := cat.For("buf_ng_a", 5, EventHit); len(got) != 1 || got[0].Chance != 12 {
		t.Fatalf("5 级 hit = %+v", got)
	}
	// 标记行：这一等级只认自己的行——2 级没有 cast，1 级与 3 级有。
	if got := cat.For("buf_ng_b", 2, EventCast); len(got) != 0 {
		t.Fatalf("2 级不该有 cast 行: %+v", got)
	}
	if got := cat.For("buf_ng_b", 1, EventCast); len(got) != 1 || got[0].Heal != "30" || got[0].CDMS != 4000 {
		t.Fatalf("1 级 cast = %+v", got)
	}
	if got := cat.For("buf_ng_b", 3, EventCast); len(got) != 1 {
		t.Fatalf("3 级应回落到全等级行: %+v", got)
	}
	// 招式载体：作用对象与等级跟行上写的。
	if got := cat.For("CS_x01", 1, EventHit); len(got) != 1 || got[0].Target != "victim" || got[0].AddLevel != 6 || got[0].Level != 0 {
		t.Fatalf("CS_x01 = %+v", got)
	}
	if cat.Has("buf_none") || cat.For("buf_ng_a", 1, EventParry) != nil {
		t.Fatal("没有行的载体不该枚举到行")
	}
	if n := len(cat.All("buf_ng_a", 1)); n != 3 { // 两条 behit + 一条 hit；标记行不进取行面
		t.Fatalf("All = %d 行", n)
	}
}

func TestOverrideWins(t *testing.T) {
	override := `<Object>
  <Property ID="buf_ng_a" Event="behit" Add="buf_ng_a_01" Enabled="0" Why="几率对不上抓包"/>
  <Property ID="buf_ng_a" Event="hit" Chance="33" Cond="mp&lt;40" MP="3%max"/>
  <Property ID="buf_ng_a" Event="parry" Add="buf_ng_a_03" Why=""/>
  <Property ID="buf_ng_b" Event="*" Enabled="0"/>
  <Property ID="CS_x01" Event="hit" Target="victim" Add="buf_CS_x01" Lua="bufftrigger/cs_x01.lua"/>
</Object>
`
	cat := mustLoad(t, sample, override)
	if total, overrides, _ := cat.Count(); total != 6 || overrides != 5 {
		t.Fatalf("Count = %d/%d", total, overrides)
	}
	// 同键（事件、对象、状态）的生成行被顶掉：关着的那条 behit 不进生效面。
	rows := cat.For("buf_ng_a", 1, EventBeHit)
	if len(rows) != 1 || rows[0].Add != "buf_ng_a_02" {
		t.Fatalf("behit 生效行 = %+v", rows)
	}
	all := cat.All("buf_ng_a", 1)
	var disabled Trigger
	for _, r := range all {
		if r.Event == EventBeHit && r.Add == "buf_ng_a_01" {
			disabled = r
		}
	}
	if disabled.Enabled || disabled.Why != "几率对不上抓包" || disabled.Source != "manual" {
		t.Fatalf("订正的关行 = %+v", disabled)
	}
	// 全等级的订正顶掉同键的逐级行（各自保留等级）：3 级的 hit 也是 33%。
	for _, level := range []int{1, 5} {
		if got := cat.For("buf_ng_a", level, EventHit); len(got) != 1 || got[0].Chance != 33 || got[0].MP != "3%max" || got[0].Level != 0 {
			t.Fatalf("%d 级 hit = %+v", level, got)
		}
	}
	// 订正多出来的是加行。
	if got := cat.For("buf_ng_a", 1, EventParry); len(got) != 1 || got[0].Add != "buf_ng_a_03" {
		t.Fatalf("parry 加行 = %+v", got)
	}
	// 整批关：该载体的行全没了（标记行也清）。
	if cat.Has("buf_ng_b") {
		t.Fatalf("buf_ng_b 应被整批关掉: %+v", cat.All("buf_ng_b", 1))
	}
	// 同键（事件、对象、状态）改指向脚本：行还在，引擎按 Lua 走。
	if got := cat.For("CS_x01", 1, EventHit); len(got) != 1 || got[0].Lua != "bufftrigger/cs_x01.lua" || got[0].Add != "buf_CS_x01" {
		t.Fatalf("CS_x01 = %+v", got)
	}
}

func TestParseErrors(t *testing.T) {
	cases := map[string]string{
		"缺 ID":       `<Property Event="hit" Add="buf_a"/>`,
		"Event 不认识":  `<Property ID="buf_a" Event="tick" Add="buf_b"/>`,
		"Target 不认识": `<Property ID="buf_a" Event="hit" Target="enemy" Add="buf_b"/>`,
		"Cond 不认识":   `<Property ID="buf_a" Event="hit" Cond="hp>30" Add="buf_b"/>`,
		"比例不是数":      `<Property ID="buf_a" Event="hit" Cond="hp&lt;x" Add="buf_b"/>`,
		"Heal 写法":    `<Property ID="buf_a" Event="hit" Heal="30%"/>`,
		"关着没写原因":     `<Property ID="buf_a" Event="hit" Add="buf_b" Enabled="0"/>`,
		"标记不能开":      `<Property ID="buf_a" Level="2" Event="*" Enabled="1"/>`,
		"Chance 负数":  `<Property ID="buf_a" Event="hit" Chance="-1" Add="buf_b"/>`,
		"Level 非整数":  `<Property ID="buf_a" Event="hit" Level="x" Add="buf_b"/>`,
		"Calc 非整数":   `<Property ID="buf_a" Event="hit" Lua="bufftrigger/x.lua" Calc="3198a"/>`,
		"伤害系越界":      `<Property ID="buf_a" Event="behit" Cond="dmg:5" Heal="10"/>`,
		"伤害系不是数":     `<Property ID="buf_a" Event="behit" Cond="dmg:刚" Heal="10"/>`,
		"状态条件没写状态":   `<Property ID="buf_a" Event="behit" Cond="buff:" Heal="10"/>`,
		"Count 负数":   `<Property ID="buf_a" Event="behit" Count="-3" Heal="10"/>`,
	}
	for name, row := range cases {
		cat, err := Load(writeTables(t, "<Object>"+row+"</Object>", ""))
		if err == nil {
			t.Errorf("%s：应当报错，得到 %+v", name, cat)
			continue
		}
		if name != "缺 ID" && !strings.Contains(err.Error(), "载体 buf_a") {
			t.Errorf("%s：错误里要带载体 ID: %v", name, err)
		}
	}
}

func TestMissingProductIsNotEmptyError(t *testing.T) {
	cat, err := Load(t.TempDir())
	if err != nil {
		t.Fatalf("没有产物的数据根不算错: %v", err)
	}
	if total, _, missing := cat.Count(); total != 0 || !missing {
		t.Fatalf("Count = %d，missing=%t", total, missing)
	}
	empty := mustLoad(t, "", `<Object><Property ID="buf_a" Event="cast" Heal="5"/></Object>`)
	if _, _, missing := empty.Count(); !missing {
		t.Fatal("只有订正表时 ProductMissing 应为真")
	}
	if got := empty.For("buf_a", 1, EventCast); len(got) != 1 {
		t.Fatalf("订正行应生效: %+v", got)
	}
}

// 新列：伤害系与自身状态两个条件词、计次。
func TestDmgBuffCondAndCount(t *testing.T) {
	cat := mustLoad(t, `<Object><Property ID="buf_a" Event="behit" Cond="dmg:1,buff:buf_x" Count="3" Heal="10"/></Object>`, "")
	row := cat.For("buf_a", 1, EventBeHit)[0]
	if row.Count != 3 || row.CondList()[0] != CondDmg+"1" || row.CondList()[1] != CondBuff+"buf_x" {
		t.Errorf("伤害系 / 状态条件与计次没读出来: %+v", row)
	}
}

func TestChanceDefaultAndZero(t *testing.T) {
	cat := mustLoad(t, `<Object>
  <Property ID="buf_a" Event="hit" Add="buf_b"/>
  <Property ID="buf_c" Event="hit" Add="buf_d" Chance="0" Enabled="0" Why="几率没给数值"/>
</Object>`, "")
	if rows := cat.All("buf_a", 1); len(rows) != 1 || rows[0].Chance != 100 {
		t.Fatalf("没写 Chance 应是 100: %+v", rows)
	}
	if rows := cat.All("buf_c", 1); len(rows) != 1 || rows[0].Chance != 0 || rows[0].Enabled {
		t.Fatalf("显式 0 要保留: %+v", rows)
	}
	if got := cat.For("buf_c", 1, EventHit); got != nil {
		t.Fatalf("关着的行不进生效面: %+v", got)
	}
}

// 逐级标记挡回落：低等级有行、这一等级只有标记 → 这一级没有行（不回落低等级），取行面里也
// 没有标记本身；同事件同对象、挂不同状态的两行各留各的（行键带状态）。
func TestMarkerBlocksFallbackAndKeyHasState(t *testing.T) {
	cat := mustLoad(t, `<Object>
	  <Property ID="buf_m" Level="1" Event="hit" Add="buf_x"/>
	  <Property ID="buf_m" Level="2" Event="*" Enabled="0"/>
	  <Property ID="buf_k" Event="hit" Add="buf_x"/>
	  <Property ID="buf_k" Event="hit" Add="buf_y"/>
	</Object>`, "")
	if rows := cat.For("buf_m", 2, EventHit); len(rows) != 0 {
		t.Fatalf("这一等级只有标记：不该回落到 1 级的行: %+v", rows)
	}
	for _, r := range cat.All("buf_m", 2) {
		if r.Event == "*" {
			t.Fatalf("标记不是行，不进取行面: %+v", r)
		}
	}
	if rows := cat.For("buf_m", 1, EventHit); len(rows) != 1 || rows[0].Add != "buf_x" {
		t.Fatalf("1 级照常: %+v", rows)
	}
	rows := cat.For("buf_k", 1, EventHit)
	if len(rows) != 2 || rows[0].Add != "buf_x" || rows[1].Add != "buf_y" {
		t.Fatalf("同事件同对象、挂不同状态的两行都要在: %+v", rows)
	}
	// 订正只顶同键的那一行：同事件同对象、挂另一个状态的行不受影响（行键带状态）。
	cat = mustLoad(t, `<Object>
	  <Property ID="buf_k" Event="hit" Add="buf_x"/>
	  <Property ID="buf_k" Event="hit" Add="buf_y"/>
	</Object>`, `<Object><Property ID="buf_k" Event="hit" Add="buf_y" Enabled="0" Why="关"/></Object>`)
	if rows := cat.For("buf_k", 1, EventHit); len(rows) != 1 || rows[0].Add != "buf_x" {
		t.Fatalf("订正只该关掉挂 buf_y 的那一行: %+v", rows)
	}
}

// 订正表对得上配置来的产物行（Source=config）：同键的「关」顶掉它，不是并排多一行。
func TestOverrideOnConfigRow(t *testing.T) {
	cat := mustLoad(t, `<Object>
	  <Property ID="CS_a" Event="hit" Target="victim" Add="buf_x" Source="config"/>
	  <Property ID="CS_b" Event="hit" Target="victim" Add="buf_x"/>
	  <Property ID="CS_b" Event="hit" Target="victim" Add="buf_y" Source="config"/>
	</Object>`, `<Object>
	  <Property ID="CS_a" Event="hit" Target="victim" Add="buf_x" Enabled="0" Why="关"/>
	  <Property ID="CS_b" Event="hit" Target="victim" Add="buf_y" Enabled="0" Why="关"/>
	</Object>`)
	if rows := cat.For("CS_a", 1, EventHit); len(rows) != 0 {
		t.Fatalf("订正表关了，配置来的产物行还在生效: %+v", rows)
	}
	if rows := cat.For("CS_b", 1, EventHit); len(rows) != 1 || rows[0].Add != "buf_x" {
		t.Fatalf("只该关掉 buf_y 那一行: %+v", rows)
	}
}

// 按等级整批关（Event="*" Level=N）：这一档没有触发，也不回落低档——标记留着。
func TestOverrideLevelWildcardKeepsMarker(t *testing.T) {
	cat := mustLoad(t, `<Object>
	  <Property ID="buf_m" Level="1" Event="hit" Add="buf_x"/>
	  <Property ID="buf_m" Level="2" Event="*" Enabled="0"/>
	  <Property ID="buf_m" Level="2" Event="hit" Add="buf_y"/>
	</Object>`, `<Object><Property ID="buf_m" Level="2" Event="*" Enabled="0" Why="2 档整批关"/></Object>`)
	if rows := cat.For("buf_m", 2, EventHit); len(rows) != 0 {
		t.Fatalf("2 档整批关了，不该回落出 1 档的行: %+v", rows)
	}
	if rows := cat.For("buf_m", 1, EventHit); len(rows) != 1 || rows[0].Add != "buf_x" {
		t.Fatalf("1 档照常: %+v", rows)
	}
}

// 给逐级的载体加行、没写等级：有标记的每一档各落一行（全等级行在有标记的档被挡掉），高出
// 描述过的等级才是那一行全等级行。
func TestOverrideLevelZeroAddOnPerLevelCarrier(t *testing.T) {
	cat := mustLoad(t, `<Object>
	  <Property ID="buf_m" Level="1" Event="*" Enabled="0"/>
	  <Property ID="buf_m" Level="1" Event="hit" Add="buf_a"/>
	  <Property ID="buf_m" Level="2" Event="*" Enabled="0"/>
	  <Property ID="buf_m" Level="2" Event="hit" Add="buf_a"/>
	</Object>`, `<Object><Property ID="buf_m" Event="hit" Add="buf_b" Source="manual"/></Object>`)
	for _, level := range []int{1, 2} {
		rows := cat.For("buf_m", level, EventHit)
		if len(rows) != 2 || rows[0].Add != "buf_a" || rows[1].Add != "buf_b" || rows[1].Level != level {
			t.Fatalf("等级 %d：加行 buf_b 应落成这一档的行: %+v", level, rows)
		}
	}
	if rows := cat.For("buf_m", 3, EventHit); len(rows) != 2 || rows[1].Level != 0 {
		t.Fatalf("等级 3（描述没到）：回落 2 档的 buf_a ＋ 全等级的 buf_b: %+v", rows)
	}
}

// 同键的几行按先后各对各的：产物里同事件、同对象、同状态的两行（条件不同），订正表里同键的两行
// 顶掉第一、第二行——不是第二行并排多出来、产物那一行还开着。
func TestOverrideRowsPairByOrder(t *testing.T) {
	cat := mustLoad(t, `<Object>
	  <Property ID="buf_m" Event="behit" Cond="hp&lt;30" Chance="10" Add="buf_x"/>
	  <Property ID="buf_m" Event="behit" Cond="hp&lt;50" Chance="20" Add="buf_x"/>
	</Object>`, `<Object>
	  <Property ID="buf_m" Event="behit" Cond="hp&lt;30" Add="buf_x" Enabled="0" Why="关"/>
	  <Property ID="buf_m" Event="behit" Cond="hp&lt;50" Add="buf_x" Chance="25"/>
	</Object>`)
	if rows := cat.For("buf_m", 1, EventBeHit); len(rows) != 1 || rows[0].Cond != "hp<50" || rows[0].Chance != 25 {
		t.Fatalf("两条订正各顶各的: %+v", rows)
	}
	if all := cat.All("buf_m", 1); len(all) != 2 || all[0].Enabled || !all[1].Enabled {
		t.Fatalf("取行面里只有两行订正（一行关、一行开）: %+v", all)
	}
}

// 装载出错不哑火：产物 / 订正表写坏了，Load 回错；LoadDefault 的目录是空的、LoadErr 拿得到那句错。
// 没有订正表、产物好好的时候 LoadErr 是空。
func TestLoadErrReported(t *testing.T) {
	root := writeTables(t,
		`<Object><Property ID="buf_a" Event="hit" Add="buf_b"/></Object>`,
		`<Object><Property ID="buf_a" Event="hit" Cond="nope" Enabled="0"/></Object>`)
	t.Setenv("NINEYIN_DATA_ROOT", root)
	Reset()
	defer Reset()
	if cat := LoadDefault(); cat.Has("buf_a") {
		t.Fatal("装载出错时目录应当是空的（带着半张表更难查）")
	}
	if err := LoadErr(); err == nil || !strings.Contains(err.Error(), "Cond") {
		t.Fatalf("LoadErr 应当带着那句装载错: %v", err)
	}

	root = writeTables(t, `<Object><Property ID="buf_a" Event="hit" Add="buf_b"/></Object>`, "")
	t.Setenv("NINEYIN_DATA_ROOT", root)
	Reset()
	cat := LoadDefault()
	if !cat.Has("buf_a") || LoadErr() != nil {
		t.Fatalf("表好了之后重读应当有行、没有错: has=%v err=%v", cat.Has("buf_a"), LoadErr())
	}
}

// 伤害动作行：Calc 指伤害计算行、Lua 指兜底脚本——两列都进取行面；订正表里同键的行照样顶替
// （要开产物里关着的伤害行，订正行得把 Calc / Lua 一起写上：这里有的以这里为准）。
func TestCalcDamageRow(t *testing.T) {
	cat := mustLoad(t, `<Object>
  <Property ID="buf_d" Level="1" Event="hit" Enabled="0" Why="几率没给数值" Lua="bufftrigger/extra_damage.lua" Calc="33613" Source="desc"/>
  <Property ID="buf_d" Level="2" Event="hit" Enabled="0" Why="几率没给数值" Lua="bufftrigger/extra_damage.lua" Calc="33614" Source="desc"/>
</Object>`, "")
	if rows := cat.For("buf_d", 1, EventHit); len(rows) != 0 {
		t.Fatalf("关着的伤害行不在取行面: %+v", rows)
	}
	for level, calc := range map[int]int{1: 33613, 2: 33614} {
		if all := cat.All("buf_d", level); len(all) != 1 || all[0].Calc != calc || all[0].Lua != "bufftrigger/extra_damage.lua" {
			t.Fatalf("%d 级的 Calc / Lua 没读进来: %+v", level, all)
		}
	}

	cat = mustLoad(t, `<Object>
  <Property ID="buf_d" Level="1" Event="hit" Enabled="0" Why="几率没给数值" Lua="bufftrigger/extra_damage.lua" Calc="33613"/>
</Object>`, `<Object><Property ID="buf_d" Level="1" Event="hit" Chance="30" Lua="bufftrigger/extra_damage.lua" Calc="33613"/></Object>`)
	if rows := cat.For("buf_d", 1, EventHit); len(rows) != 1 || rows[0].Chance != 30 || rows[0].Calc != 33613 {
		t.Fatalf("订正开行后 Calc / Lua 以订正为准: %+v", rows)
	}
}
