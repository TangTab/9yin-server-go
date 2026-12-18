package bufftrigger

import (
	"sort"
	"strings"
	"testing"

	"github.com/lizhanyin/9yin-server-go/internal/skilldata"
)

// samename_test.go 同名状态行（sameNameRow）：裁决「增益给自身、负面给目标」的对象判法、依据哪一句、
// 条件闸与事件。

// sameFixture 一个招式世界（伤害技各带同名状态族）：
//
//	CS_t_a  破甲        负面（IsDamage）；描述引号点名「给其添加」，带「未招架」
//	CS_t_b  凝神        增益；描述点名「施展后自身获得」；后续 _01 破绽 是负面、点名「给目标添加」；
//	                    _cd / _mark 是专用状态，不算
//	CS_t_c  束手        IsDamage 没标、自己的描述写着「无法使用招式」的负面；描述没点名，全文「使其」
//	CS_t_d  流水        增益；描述只写了给对方（说的是别的状态）→ 两可，关着
//	CS_t_e  破甲（重）  描述是指到 CS_t_a 那条的引用
//	CS_t_f  流水        描述是占位（值等于键）→ 没有描述，按性质开
//	CS_t_g  （没有根）  _2 破甲 点名开着；_10 流水 没点名的增益后续状态关着
//	CS_t_h  风煞        负面；描述没加引号、名字后头跟「状态」，另有一句是别的效果的「若」
//	CS_t_i  悬腕        增益；名字后头「：」接着状态自己的说明，里头的 70% 不是挂它的几率
//	CS_t_j  击倒        负面；「若目标未招架」只关招架 → Cond
//	CS_t_k  神猴腾空    负面；点名的两句里另一句有「为自己最大气血值」（不是给自己挂）
//	CS_t_l  击退        负面；没点名的后续状态 _1，自己的描述是「被攻击时」的 → 不开
//	CS_t_m  伞           非玩家武学（zf_）→ 不开
func sameFixture(t *testing.T) (*gen, map[string]fakeBuff) {
	t.Helper()
	g, defs := fixture(t)
	world := map[string]fakeBuff{
		"buf_CS_t_a":      {life: 5000, visible: true, harm: true},
		"buf_CS_t_b":      {life: 5000, visible: true},
		"buf_CS_t_b_01":   {life: 3000, visible: true, harm: true},
		"buf_CS_t_b_cd":   {visible: true},
		"buf_CS_t_b_mark": {life: 3000, visible: true, harm: true},
		"buf_CS_t_c":      {life: 5000, visible: true},
		"buf_CS_t_d":      {life: 5000, visible: true},
		"buf_CS_t_e":      {life: 5000, visible: true, harm: true},
		"buf_CS_t_f":      {life: 5000, visible: true},
		"buf_CS_t_g_2":    {life: 5000, visible: true, harm: true},
		"buf_CS_t_g_10":   {life: 5000, visible: true},
		"buf_CS_t_h":      {life: 5000, visible: true, harm: true},
		"buf_CS_t_i":      {life: 60000, visible: true},
		"buf_CS_t_j":      {life: 2000, visible: true, harm: true},
		"buf_CS_t_k":      {life: 4000, visible: true},
		"buf_CS_t_l":      {life: 1000, visible: true, harm: true},
		"buf_CS_t_l_1":    {life: 3000, visible: true, harm: true},
		"buf_zf_t_m":      {life: 3000, visible: true},
	}
	names := map[string]string{"buf_CS_t_a": "破甲", "buf_CS_t_b": "凝神", "buf_CS_t_b_01": "破绽", "buf_CS_t_b_cd": "凝神调息",
		"buf_CS_t_b_mark": "凝神·记号", "buf_CS_t_c": "束手", "buf_CS_t_d": "流水", "buf_CS_t_e": "破甲（重）", "buf_CS_t_f": "流水",
		"buf_CS_t_g_2": "破甲", "buf_CS_t_g_10": "流水", "buf_CS_t_h": "风煞", "buf_CS_t_i": "悬腕", "buf_CS_t_j": "击倒",
		"buf_CS_t_k": "神猴腾空", "buf_CS_t_l": "击退", "buf_CS_t_l_1": "形消", "buf_zf_t_m": "鸡飞狗跳"}
	for id, def := range world {
		defs[id], g.known[id], g.names[id] = def, true, names[id]
		g.ids = append(g.ids, id)
	}
	sort.Strings(g.ids)
	g.descs["buf_CS_t_c"] = map[int]string{1: "束手无法使用招式"}
	g.descs["buf_CS_t_b_mark"] = map[int]string{1: "被攻击时使攻击者减速"}
	g.descs["buf_CS_t_l_1"] = map[int]string{1: "形消已被【神灭形消】震晕"}
	g.descs["buf_zf_t_m"] = map[int]string{1: "鸡飞狗跳降低250点防御和3%命中"}
	g.skillDescs = parseSkillText([]byte(strings.Join([]string{
		"desc_CS_t_a_1=对目标造成{@0:伤害包}；<br>命中未招架的目标时，给其添加“破甲”状态。",
		"desc_cs_t_b_1=每次施展招式后，自身获得“凝神”状态；命中时给目标添加“破绽”状态",
		"desc_CS_t_c_1=对目标造成伤害，并使其封招2秒",
		"desc_CS_t_d_1=对目标造成伤害，使目标进入“冰封”状态5秒",
		"desc_CS_t_e_1=desc_CS_t_a_1",
		"desc_CS_t_f_1=desc_CS_t_f_1",
		"desc_CS_t_g_1=对目标造成伤害，并给敌人添加“破甲”状态",
		"desc_CS_t_h_1=横扫前方目标造成伤害包。命中未招架目标，为其添加5秒的风煞状态：持续时间内自身闪避率降低10%。若目标处于眩晕或倒地的状态，则额外缴械3秒",
		"desc_CS_t_i_1=对周围敌方造成伤害包同时进入“悬腕”状态：60秒内使用【伐墨谱】招式有70%概率为自身叠加一层“伐墨”",
		"desc_CS_t_j_1=对目标造成伤害包，若目标未招架，则将其击倒",
		"desc_CS_t_k_1=上钩爆拳，对目标造成伤害包并添加“神猴腾空”状态；招式4秒内可对存在“神猴腾空”状态的玩家目标再次施展，飞身冲蹬（上限为自己最大气血值的10%）并击飞",
		"desc_CS_t_l_1=对周围敌人造成伤害包；招式施展过程中，可震晕妄图攻击自身的敌人",
		"desc_zf_t_m_1=单体降低敌人250点防御和3%命中，持续15s",
		"desc_CS_t_b_sky_1=",
	}, "\n")))
	return g, defs
}

func sameBuff(g *gen, id string) skilldata.BuffDefinition {
	def, ok := g.defOf(id, 1)
	if !ok {
		panic("fixture 缺 " + id)
	}
	return def
}

// 族 = 根（有才列）+ 数字尾缀成员（尾缀的数升序）；_cd / _mark 这类专用状态不算。
func TestSameNameIDs(t *testing.T) {
	g, _ := sameFixture(t)
	if got := strings.Join(g.sameNameIDs("CS_t_b"), ","); got != "buf_CS_t_b,buf_CS_t_b_01" {
		t.Fatalf("CS_t_b 的族: %s", got)
	}
	if got := strings.Join(g.sameNameIDs("CS_t_g"), ","); got != "buf_CS_t_g_2,buf_CS_t_g_10" {
		t.Fatalf("没有根的、按尾缀的数排: %s", got)
	}
	if got := g.sameNameIDs("CS_t_zzz"); len(got) != 0 {
		t.Fatalf("没有同名状态的招式: %v", got)
	}
}

func TestSameNameRow(t *testing.T) {
	g, _ := sameFixture(t)
	hit := skilldata.Definition{IsDamage: 1}
	a := g.sameNameRow("CS_t_a", 1, hit, "buf_CS_t_a", sameBuff(g, "buf_CS_t_a"), false)
	if a.why != "" || a.target != "victim" || a.event != "hit" || a.cond != "unparried" || a.chance != 100 || a.source != "config-name" ||
		a.word != "破甲" || a.clause != "命中未招架的目标时，给其添加“破甲”" {
		t.Fatalf("负面 → 目标；点名句写「给其添加」也是对方；句里的「未招架」落 Cond: %+v", a)
	}
	b := g.sameNameRow("CS_t_b", 1, hit, "buf_CS_t_b", sameBuff(g, "buf_CS_t_b"), false)
	if b.why != "" || b.target != "self" || b.event != "cast" || b.cond != "" || b.word != "凝神" ||
		b.clause != "每次施展招式后，自身获得“凝神”" {
		t.Fatalf("增益 → 自身；点名的那一句只提施展、没提命中 → 出招挂: %+v", b)
	}
	twin := g.sameNameRow("CS_t_b", 1, hit, "buf_CS_t_b_01", sameBuff(g, "buf_CS_t_b_01"), false)
	if twin.why != "" || twin.target != "victim" || twin.event != "hit" || twin.cond != "" || twin.word != "破绽" ||
		twin.clause != "命中时给目标添加“破绽”" {
		t.Fatalf("增益招式的负面后续状态 → 目标，命中挂: %+v", twin)
	}
	c := g.sameNameRow("CS_t_c", 1, hit, "buf_CS_t_c", sameBuff(g, "buf_CS_t_c"), false)
	if c.why != "" || c.target != "victim" || c.event != "hit" || c.cond != "" {
		t.Fatalf("IsDamage 没标、自己的描述写着无法使用招式的也是负面 → 目标；全文写「使其」与它一致: %+v", c)
	}
	d := g.sameNameRow("CS_t_d", 1, hit, "buf_CS_t_d", sameBuff(g, "buf_CS_t_d"), false)
	if d.why != "招式的同名状态：全文只写了给对方，状态又是自身——给谁两可" || d.target != "self" {
		t.Fatalf("全文只写了给对方、状态是增益：两可，关着: %+v", d)
	}
	e := g.sameNameRow("CS_t_e", 1, hit, "buf_CS_t_e", sameBuff(g, "buf_CS_t_e"), false)
	if e.why != "" || e.target != "victim" || e.cond != "unparried" || e.clause != "命中未招架的目标时，给其添加“破甲”" {
		t.Fatalf("描述是引用的跟过去；名字带括号注记的按核对外: %+v", e)
	}
	f := g.sameNameRow("CS_t_f", 1, hit, "buf_CS_t_f", sameBuff(g, "buf_CS_t_f"), false)
	if f.why != whySameNoText || f.target != "self" || f.event != "hit" {
		t.Fatalf("没有描述的没法核条件 → 关着写明原因（对象照性质判）: %+v", f)
	}
	g2 := g.sameNameRow("CS_t_g", 1, hit, "buf_CS_t_g_2", sameBuff(g, "buf_CS_t_g_2"), false)
	g10 := g.sameNameRow("CS_t_g", 1, hit, "buf_CS_t_g_10", sameBuff(g, "buf_CS_t_g_10"), false)
	if g2.target != "victim" || g2.why != "" || g10.why != whySameTwin {
		t.Fatalf("没有根的族：点名的负面成员开着，没点名的增益成员关着: %+v / %+v", g2, g10)
	}
	h := g.sameNameRow("CS_t_h", 1, hit, "buf_CS_t_h", sameBuff(g, "buf_CS_t_h"), false)
	if h.why != "" || h.target != "victim" || h.event != "hit" || h.cond != "unparried" || h.chance != 100 ||
		h.clause != "命中未招架目标，为其添加5秒的风煞状态" {
		t.Fatalf("没加引号、名字后头跟「状态」的也算点名；只看点名的那一句（别的效果的「若」不关它）；「：」后头的说明截掉: %+v", h)
	}
	i := g.sameNameRow("CS_t_i", 1, hit, "buf_CS_t_i", sameBuff(g, "buf_CS_t_i"), false)
	if i.why != "" || i.target != "self" || i.chance != 100 || i.event != "cast" || i.clause != "对周围敌方造成伤害包同时进入“悬腕”" {
		t.Fatalf("名字后头「：」接着状态自己的说明：里头的 70%% 不是挂它的几率；只提进入、没提命中 → 出招挂: %+v", i)
	}
	j := g.sameNameRow("CS_t_j", 1, hit, "buf_CS_t_j", sameBuff(g, "buf_CS_t_j"), false)
	if j.why != "" || j.target != "victim" || j.cond != "unparried" {
		t.Fatalf("「若目标未招架」只关招架 → Cond=unparried: %+v", j)
	}
	k := g.sameNameRow("CS_t_k", 1, hit, "buf_CS_t_k", sameBuff(g, "buf_CS_t_k"), false)
	if k.why != "" || k.target != "victim" {
		t.Fatalf("点名的两句里另一句的「为自己最大气血值」不是给自己挂（没跟挂的动词）→ 点名句写的是给对方: %+v", k)
	}
	l := g.sameNameRow("CS_t_l", 1, hit, "buf_CS_t_l_1", sameBuff(g, "buf_CS_t_l_1"), false)
	if l.why != whySameTwin {
		t.Fatalf("没点名的负面后续状态、自己的描述是「已被…震晕」的 → 不开: %+v", l)
	}

	// 非玩家武学：不开，写明原因（对象照判）。
	m := g.sameNameRow("zf_t_m", 1, hit, "buf_zf_t_m", sameBuff(g, "buf_zf_t_m"), false)
	if m.why != whySameFamily || m.target != "victim" {
		t.Fatalf("阵法技: %+v", m)
	}
	// 非伤害技：没有命中事件，关着写明原因（对象照判）。
	if row := g.sameNameRow("CS_t_b", 1, skilldata.Definition{}, "buf_CS_t_b", sameBuff(g, "buf_CS_t_b"), false); row.why != whySameNoHit || row.target != "self" {
		t.Fatalf("非伤害技: %+v", row)
	}
	// 文案表没读到：条件没法核，全关着。
	saved := g.skillDescs
	g.skillDescs = nil
	if row := g.sameNameRow("CS_t_a", 1, hit, "buf_CS_t_a", sameBuff(g, "buf_CS_t_a"), false); row.why != whySameNoText || row.target != "victim" {
		t.Fatalf("文案表缺席: %+v", row)
	}
	g.skillDescs = saved

	// 点名句里两边都写了的以性质为准。
	g.names["buf_CS_t_n"], g.known["buf_CS_t_n"] = "冰心", true
	g.skillDescs["cs_t_n"] = map[int]string{1: "命中时使命中目标获得“冰心”，同时自身攻击提高10%"}
	n := g.sameNameRow("CS_t_n", 1, hit, "buf_CS_t_n", skilldata.BuffDefinition{Visible: true, LifeTimeMS: 5000, IsDamage: true}, false)
	if n.why != "" || n.target != "victim" || n.event != "hit" {
		t.Fatalf("点名句两边都写 → 性质（负面 → 目标）: %+v", n)
	}
	// 与根 / 别的成员同名的后续状态：同一个状态的分档 / 分段，不开（哪怕描述里点了名）。
	if row := g.sameNameRow("CS_t_b", 1, hit, "buf_CS_t_b_01", sameBuff(g, "buf_CS_t_b_01"), true); row.why != whySameStage {
		t.Fatalf("分档 / 分段的后续状态: %+v", row)
	}
}

func TestSameNameGate(t *testing.T) {
	cases := []struct {
		scan, cond, why string
		chance          int
	}{
		{"攻击时有几率使目标减速", "", whySameChance, 0},
		{"攻击时有30%的几率使目标减速", "", "", 30},
		{"攻击时有30%几率使目标减速，20%几率附加内伤", "", whySameChance2, 0},
		{"击破敌人招架时，自身获得“狂乱”效果", "", whySameCond + "破防（击破）", 0},
		{"命中未招架的目标，为其添加“破甲”状态", "unparried", "", 100},
		{"命中未招架的目标时击破其招架，添加“破甲”状态", "", whySameCond + "破防（击破）", 0},
		{"妄图招架之敌，会被气劲“震伤”", "parried", "", 100},
		{"对招架中的目标添加“破甲”状态", "", whySameParry0, 0},
		{"暴击时，给目标添加“破甲”状态", "crit", "", 100},
		{"若目标处于“冰冻”状态，则给其添加“破甲”状态", "", whySameCond + "若/如果（若目标处于“冰冻”状态）", 0},
		{"对目标造成伤害包，若目标未招架，则将其击倒", "unparried", "", 100},
		{"若目标未招架且未处于知音难觅状态下，则将其击倒", "", whySameCond + "若/如果（若目标未招架且未处于知音难觅状态下）", 0},
		{"若见诸相非空相 目标为敌人，造成伤害包并使其昏迷3秒", "", "", 100},
		{"当自身气血低于50%时，给目标添加“破甲”状态", "", whySameCond + "当…时（当自身气血低于50%时）", 0},
		{"从背后攻击时给目标添加“破甲”状态", "", whySameCond + "背后（背后）", 0},
		{"每3次命中给目标添加一层“破甲”", "", whySameCond + "计次/叠层（每3次）", 0},
		{"自身获得4层“血饮”状态", "", "", 100},
		{"受到攻击时使攻击者获得“破甲”状态", "", whySameCond + "对手动作才触发（受到攻击时）", 0},
		{"只能在禁地中使用，给目标添加“破甲”状态", "", whySameCond + "限定对象/场合（禁地）", 0},
		{"对存在“烟雨”状态的敌人，使其尝试施展轻功会被眩晕", "", whySameCond + "目标带着别的状态（存在“烟雨”状态的敌人）", 0},
		{"（施展此招式需要10点怒气，每攻击一次消耗10点怒气）给目标添加“破甲”状态", "", "", 100},
		{"此效果需要与巫莎琪对话方可生效，给目标添加“破甲”状态", "", whySameCond + "消耗/需要（需要与巫莎琪对话方可）", 0},
		{"（无视招架添加定身状态）", "", "", 100},
		{"提升15%外功招架忽视，给目标添加“破甲”状态", "", "", 100},
		{"此招式只能在地面使用且出招时无法移动，给目标添加“破甲”状态", "", "", 100},
		{"目标每次使用招式都有18%的眩晕2秒", "", "", 18},
		{"有5%失败几率", "", whySameChance, 0},
		{"静若处子，动若脱兔，给目标添加“破甲”状态", "", "", 100},
		{"若4秒内舞剑状态未被打破，则使周围敌人眩晕1秒，同时根据自身舞剑层数获得潜能爆发", "", whySameCond + "若/如果（若4秒内舞剑状态未被打破）", 0},
		{"“坠魔”状态下使用招式时使自身进入“疯魔乱舞”", "", whySameCond + "目标带着别的状态（”状态下）", 0},
	}
	for _, c := range cases {
		cond, chance, why := sameNameGate(c.scan)
		if cond != c.cond || chance != c.chance || why != c.why {
			t.Errorf("%q → (%q, %d, %q)，应为 (%q, %d, %q)", c.scan, cond, chance, why, c.cond, c.chance, c.why)
		}
	}
}

// 状态自己的名字 / 描述里的有害写法：是负面（IsDamage 没标的封招、定身这类）；反制攻击者、下一招附带、
// 无法被控制、降的是自己受到的伤害 / 怒气消耗的不算。
func TestHarmfulState(t *testing.T) {
	g, _ := sameFixture(t)
	cases := map[string]struct {
		name string
		desc string
		want bool
	}{
		"buf_h1":  {"阳关三叠（减速）", "", true},
		"buf_h2":  {"焚花烬草", "焚花烬草每秒掉血，且每3秒眩晕1秒", true},
		"buf_h3":  {"霸王临世", "霸王临世不能被击飞，击退，击倒", false},
		"buf_h4":  {"心猿意马", "心猿意马被攻击时，使攻击者减速1秒", false},
		"buf_h5":  {"追星赶月", "下一招攻击附带4秒减速效果", false},
		"buf_h6":  {"开锋", "开锋怒气消耗降低5点", false},
		"buf_h7":  {"赤目焚情", "不可使用招式，按键混乱", true},
		"buf_h8":  {"金钟罩", "金钟罩受到的所有伤害降低30%", false},
		"buf_h9":  {"束缚", "被蛛丝缠住，无法行动", true},
		"buf_h10": {"乱尘", "流失内力", true},
		"buf_h11": {"鸡飞狗跳", "鸡飞狗跳降低250点防御和3%命中", true},
		"buf_h12": {"走火入魔", "每3秒减少25点内力", true},
		"buf_h13": {"癫狂", "攻击自身的敌人会被缴械3秒", false},
		"buf_h14": {"铁布衫", "减少自身受到的伤害20%", false},
		"buf_h15": {"秉烛西窗", "秉烛西窗破除所有防御并且受到的伤害提高15%", true},
	}
	for id, c := range cases {
		g.names[id] = c.name
		if c.desc != "" {
			g.descs[id] = map[int]string{1: c.desc}
		}
		if got := g.harmfulState(id); got != c.want {
			t.Errorf("%s（%s｜%s）harmful=%v，应为 %v", id, c.name, c.desc, got, c.want)
		}
	}
}

// 点名：引号里的名字去掉间隔号 / 括号注记后对；只取点名的句子；对象词只认单边的；没点名的对象看全文。
func TestStateScanAndSide(t *testing.T) {
	if stateName("血·饮") != "血饮" || stateName("阳关三叠（减速）") != "阳关三叠" || stateName("凝神·记号（友）") != "凝神记号" {
		t.Fatalf("核对不上: %q %q", stateName("血·饮"), stateName("阳关三叠（减速）"))
	}
	text := "<font color=\"#FF3030\">饮其血</font>，血斩前方敌人造成{@0:伤害包}；<br>击破敌人招架时，自身获得4层<font color=\"#FFAE00\">“血饮”</font>状态：本套路招式攻击时附带吸血效果。伤害目标则清除1层状态"
	scan, side, named := stateScan(text, "血·饮")
	if !named || side != "self" || scan != "击破敌人招架时，自身获得4层“血饮”" {
		t.Fatalf("点名句: named=%v side=%q %q", named, side, scan)
	}
	if scan, side, named := stateScan("对目标造成伤害，使其减速", "破甲"); named || side != "victim" || scan != "对目标造成伤害，使其减速" {
		t.Fatalf("没点名的用全文: named=%v side=%q %q", named, side, scan)
	}
	if scan, side, named := stateScan("令敌人进入“寂灭”之境，持续6秒。处于“寂灭”之境的敌人每次被攻击，提升攻击者1%伤害", "寂灭"); !named ||
		side != "victim" || scan != "令敌人进入“寂灭”；处于“寂灭”" {
		t.Fatalf("点名两句都取: named=%v side=%q %q", named, side, scan)
	}
	if scan, side, named := stateScan("收刀进入鸣刀状态同时对周围敌人造成伤害包，如果周围敌人未招架，则刀气共鸣，使其无法招架2秒", "鸣刀"); !named ||
		scan != "收刀进入鸣刀状态" {
		t.Fatalf("没加引号的点名: named=%v side=%q %q", named, side, scan)
	} else if side != "self" {
		t.Fatalf("「进入鸣刀状态」主语是出招的人；后面小句的「使其无法招架」是在说别的状态 → self，得 %q", side)
	}
	if _, side, named := stateScan("剑气激荡，简落一击对身前目标造成伤害包；同时给目标添加“云心”：令目标减速。", "云心"); !named || side != "victim" {
		t.Fatalf("引号点名: named=%v side=%q", named, side)
	}
	for scan, want := range map[string]string{
		"击破敌人招架时，给其添加“秉烛西窗”状态":  "victim",
		"为未及招架敌人添加“回浪连拍”状态":     "victim",
		"对身前敌人造成伤害包并添加“潇潇雨歇”状态": "victim",
		"击破敌人招架时：为自身添加3层“缓劲”状态": "self",
		"同时给自己添加“风波胜雪”状态":       "self",
		"并使命中目标减速，同时自身获得“风行”状态": "", // 两边都写了：不取
		"上限为自己最大气血值的10%":        "", // 「为自己」后头没跟挂的动词
		"对目标造成伤害":               "",
	} {
		if got := sideWords(scan); got != want {
			t.Errorf("sideWords(%q) = %q，应为 %q", scan, got, want)
		}
	}
}

// 各等级的依据原文不同（描述里的数变了）、行上其余都一样 → 仍合成一行全等级（依据取最低等级的）。
func TestCollapseIgnoresClause(t *testing.T) {
	g, _ := sameFixture(t)
	g.skillDescs["cs_t_p"] = map[int]string{1: "对目标造成100点伤害，并给目标添加“破甲”状态", 2: "对目标造成200点伤害，并给目标添加“破甲”状态"}
	g.names["buf_CS_t_p"], g.known["buf_CS_t_p"] = "破甲", true
	g.config = func(yield func(string, int, []configRow)) {
		yield("CS_t_p", 1, []configRow{{add: "buf_CS_t_p", source: "config-name", target: "victim", event: "hit", chance: 100, clause: "100"}})
		yield("CS_t_p", 2, []configRow{{add: "buf_CS_t_p", source: "config-name", target: "victim", event: "hit", chance: 100, clause: "200"}})
	}
	rows, _ := g.build()
	if p := rowsOf(rows, "CS_t_p"); len(p) != 1 || p[0].Level != 0 || p[0].Clause != "100" {
		t.Fatalf("依据原文不同不该拆成逐级: %+v", p)
	}
}

// 点名的细则：写「不再获得」它的句子不算点名；依据只到名字为止（后头「受击时承受额外伤害」是状态的
// 说明，不关它）；名字前头紧挨着挂的动词也算点名；条件闸只看没激活时的基础描述（红字是激活后才有的）。
func TestSameNameRowNamedDetails(t *testing.T) {
	g, defs := sameFixture(t)
	hit := skilldata.Definition{IsDamage: 1}
	add := func(id, name string, harm bool) {
		defs[id], g.known[id], g.names[id] = fakeBuff{life: 5000, visible: true, harm: harm}, true, name
		g.ids = append(g.ids, id)
	}
	text := func(skill, desc string) { g.skillDescs[skill] = map[int]string{1: desc} }

	add("buf_CS_t_o", "潇潇雨歇", true)
	text("cs_t_o", "对身前敌人造成伤害包并添加“潇潇雨歇”状态；招式变更为远程单体招式可击落空中未招架目标，不再获得“潇潇雨歇”状态，命中空中目标时为自身添加一层“雨柔”状态")
	if row := g.sameNameRow("CS_t_o", 1, hit, "buf_CS_t_o", sameBuff(g, "buf_CS_t_o"), false); row.why != "" || row.target != "victim" || row.cond != "" ||
		row.clause != "对身前敌人造成伤害包并添加“潇潇雨歇”" {
		t.Fatalf("「不再获得」的那句不算点名，空中目标那点不关它: %+v", row)
	}

	add("buf_wx_t_r", "万雷破空", true)
	text("wx_t_r", "对周围5米范围内的所有目标造成485点伤害,并造成\"万雷破空\"状态,每次受击时承受额外3点阳伤害,持续12秒")
	if row := g.sameNameRow("wx_t_r", 1, hit, "buf_wx_t_r", sameBuff(g, "buf_wx_t_r"), false); row.why != "" || row.target != "victim" {
		t.Fatalf("状态自己的说明里的「受击时」不关它: %+v", row)
	}

	add("buf_CS_t_s", "孽", true)
	text("cs_t_s", "招式命中未招架敌人，给其添加孽：持续10秒，叠加至3层后爆发，进入昏迷2秒")
	if row := g.sameNameRow("CS_t_s", 1, hit, "buf_CS_t_s", sameBuff(g, "buf_CS_t_s"), false); row.why != "" || row.target != "victim" || row.cond != "unparried" {
		t.Fatalf("名字前头紧挨着挂的动词也算点名；后头的「叠加至」不关它: %+v", row)
	}

	// 后续状态的显示名就是招式名、描述里点不到名：招式描述写到它的效果才开（twinEvidence）；效果对不上的关着。
	add("buf_CS_t_v", "裂帛", false)
	add("buf_CS_t_v_01", "裂帛", true)
	g.descs["buf_CS_t_v_01"] = map[int]string{1: "裂帛自动冲锋速度和距离降低"}
	add("buf_CS_t_v_02", "裂帛", true)
	g.descs["buf_CS_t_v_02"] = map[int]string{1: "裂帛被攻击时减少40%伤害"}
	text("cs_t_v", "裂帛：对目标造成伤害包； 蚀锋：招式命中目标后，降低目标冲锋速度和距离。")
	if row := g.sameNameRow("CS_t_v", 1, hit, "buf_CS_t_v_01", sameBuff(g, "buf_CS_t_v_01"), false); row.why != "" || row.target != "victim" || row.event != "hit" {
		t.Fatalf("招式描述写了它的效果 → 同根开着（负面 → 目标）: %+v", row)
	}
	if row := g.sameNameRow("CS_t_v", 1, hit, "buf_CS_t_v_02", sameBuff(g, "buf_CS_t_v_02"), false); row.why != whySameTwin {
		t.Fatalf("效果对不上 → 关着: %+v", row)
	}
	if g.twinEvidence("裂帛：对目标造成伤害包", "buf_CS_t_v_01") {
		t.Fatalf("只有招式名对得上（状态名就是招式名）、通用词（伤害）对得上不算证据")
	}
	// 与根不同名的后续状态：通用词（自身、伤害、无法）对得上也不算证据（风月无边那种）。
	add("buf_CS_t_w", "叱咤", false)
	add("buf_CS_t_w_2", "风月无边", false)
	g.descs["buf_CS_t_w_2"] = map[int]string{1: "风月无边被攻击时，减少40%伤害，减少的伤害恢复为自身气血"}
	text("cs_t_w", "风羞月晕，对目标造成伤害包； 同时自身获得“叱咤”状态：存在5秒，施展招式【叱咤风云】时，射程增加一倍，触发后清除。")
	if row := g.sameNameRow("CS_t_w", 1, hit, "buf_CS_t_w_2", sameBuff(g, "buf_CS_t_w_2"), false); row.why != whySameTwin {
		t.Fatalf("效果对不上 → 没点名，关着: %+v", row)
	}

	// 没点名的自身状态带招架条件：描述把条件系在自身上的才取，说的是对目标效果的关着。
	add("buf_CS_t_x", "加速", false)
	g.descs["buf_CS_t_x"] = map[int]string{1: "加速增加10%移动速度，持续5秒"}
	text("cs_t_x", "海水直下万里深，谁人不言此离苦。持剑挥扫前面敌人，对身前5米范围内敌人造成伤害包，命中未招架敌人自身可获得人遥海深状态，提升自身移动速度10%，持续5秒。")
	if row := g.sameNameRow("CS_t_x", 1, hit, "buf_CS_t_x", sameBuff(g, "buf_CS_t_x"), false); row.why != "" || row.target != "self" || row.cond != "unparried" {
		t.Fatalf("「命中未招架敌人自身可获得」条件系在自身上 → 带着条件开: %+v", row)
	}
	for _, s := range []string{
		"蛇伏于泥，终莫受施，斩击周围敌人造成伤害包； 招式可击飞未招架目标。",
		"提枪纵马，驾龙翻云。跃马舞枪，对周围5米范围内敌人造成伤害包，招式第1击撞退并击晕未招架的敌人，随后舞枪不断击飞未招架的敌人，施展该招式时自身黄霸体。",
		"马鸣风萧萧，云下乡土遥。四方舞扇，对周围6米范围内敌人造成伤害包； 招式可击倒未招架目标，且命中未招架目标后，变招为【风淡云闲】。",
	} {
		add("buf_CS_t_y", "人遥海深", false)
		text("cs_t_y", s)
		if row := g.sameNameRow("CS_t_y", 1, hit, "buf_CS_t_y", sameBuff(g, "buf_CS_t_y"), false); row.why != whySameCondSelf {
			t.Fatalf("招架条件说的是对目标的效果，自身这一份带不带没写 → 关着（%s）: %+v", s[:12], row)
		}
	}
	// 话头（「命中未招架目标时：」）管到句尾：跟着「自身添加」或直接「获得」的，条件系在自身上。
	add("buf_CS_t_y5", "缓劲", false)
	text("cs_t_y5", "挥刀劈砍，命中未招架目标时：自身添加3层“缓劲”")
	if row := g.sameNameRow("CS_t_y5", 1, hit, "buf_CS_t_y5", sameBuff(g, "buf_CS_t_y5"), false); row.why != "" || row.cond != "unparried" {
		t.Fatalf("话头「命中未招架目标时：」＋自身添加 → 带条件: %+v", row)
	}
	add("buf_CS_t_y6", "开锋", false)
	text("cs_t_y6", "横扫前方15米内敌方造成伤害包，命中未招架敌方时，获得一层开锋")
	if row := g.sameNameRow("CS_t_y6", 1, hit, "buf_CS_t_y6", sameBuff(g, "buf_CS_t_y6"), false); row.why != "" || row.target != "self" || row.cond != "unparried" {
		t.Fatalf("「命中未招架敌方时，获得一层开锋」：敌方是被打的、获得的是自己 → 给自身、带着条件: %+v", row)
	}
	// 点了名的：招架是同一句里别的效果的就不带这个条件。
	add("buf_CS_t_yy", "因果定", false)
	text("cs_t_yy", "对周身5米范围内敌人造成伤害包，击倒未招架的敌人，并且给自身添加“因果定”")
	if row := g.sameNameRow("CS_t_yy", 1, hit, "buf_CS_t_yy", sameBuff(g, "buf_CS_t_yy"), false); row.why != "" || row.target != "self" || row.cond != "" {
		t.Fatalf("「击倒未招架的敌人，并且给自身添加」→ 招架不是它的条件: %+v", row)
	}

	// 「击破 / 破防」是招架被打掉那一下，引擎判不了：关着写明（血·饮、暗劲这种）。
	add("buf_CS_t_yy2", "血饮", true)
	text("cs_t_yy2", "击破敌人招架时，自身获得4层“血饮”")
	if row := g.sameNameRow("CS_t_yy2", 1, hit, "buf_CS_t_yy2", sameBuff(g, "buf_CS_t_yy2"), false); row.why != whySameCond+"破防（击破）" {
		t.Fatalf("破防判不了 → 关着: %+v", row)
	}

	// 点名句没写给谁的（「添加"啄目争珠"」）按性质：IsDamage 的给目标。
	add("buf_wx_t_z", "啄目争珠", true)
	text("wx_t_z", "造成118点伤害,添加\"啄目争珠\"")
	if row := g.sameNameRow("wx_t_z", 1, hit, "buf_wx_t_z", sameBuff(g, "buf_wx_t_z"), false); row.why != "" || row.target != "victim" {
		t.Fatalf("点名句没写对象 → 不压过性质: %+v", row)
	}

	// 「命中敌人时可获得」：敌人是被打的，获得的是自己（云愁）。
	add("buf_CS_t_yc", "云愁", false)
	text("cs_t_yc", "翻身掠击，对前方敌人造成伤害包； 招式命中敌人时可获得一层“云愁”")
	if row := g.sameNameRow("CS_t_yc", 1, hit, "buf_CS_t_yc", sameBuff(g, "buf_CS_t_yc"), false); row.why != "" || row.target != "self" || row.cond != "" {
		t.Fatalf("「命中敌人时可获得一层“云愁”」→ 给自身、不带条件: %+v", row)
	}
	// 「根据自身星图状态层数添加」：自身是数量的依据，负面照给目标（截江）。
	add("buf_CS_t_jj", "截江", true)
	text("cs_t_jj", "对周围敌人造成伤害包，并根据自身星图状态层数添加对应层数的截江状态")
	if row := g.sameNameRow("CS_t_jj", 1, hit, "buf_CS_t_jj", sameBuff(g, "buf_CS_t_jj"), false); row.why != "" || row.target != "victim" {
		t.Fatalf("「根据自身…添加」不是给自己 → 按性质给目标: %+v", row)
	}
	// 没点名的自身状态，「每次使用招式后」挂出招：同文另一句的「命中目标后」说的是别的那一份（锋霜影雪的根）。
	add("buf_CS_t_ff", "裂帛", false)
	g.descs["buf_CS_t_ff"] = map[int]string{1: "裂帛提升冲锋速度和距离"}
	text("cs_t_ff", "冲锋招式，连环削刺对目标造成伤害包； 唯快不攻：每次使用招式后，提升自身冲锋速度和距离； 不攻自溃：招式命中目标后，降低目标冲锋速度和距离。")
	if row := g.sameNameRow("CS_t_ff", 1, hit, "buf_CS_t_ff", sameBuff(g, "buf_CS_t_ff"), false); row.why != "" || row.target != "self" || row.event != "cast" {
		t.Fatalf("「每次使用招式后」→ 出招挂: %+v", row)
	}
}
