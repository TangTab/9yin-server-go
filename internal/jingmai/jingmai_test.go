package jingmai

// jingmai_test.go 经脉系统单测（夹具数据根）。
//
// 夹具：三条经脉 jm_a（StaticData 1，9 层）/ jm_b（2，4 层）/ jm_a_ni（21），
// 属性包、逐层曲线（第 3 层要穴 xw_1001、第 6 层要内功 ng_x 到 5 层）、开穴
// 规则、条件公式（与 / 或 / 括号 / 属性比较 / 珍宝记录 / 无法求值的 Func）、
// 珍宝两件与两档上限表、真气配额表。

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/attrdef"
	"github.com/lizhanyin/9yin-server-go/internal/fivedim"
	"github.com/lizhanyin/9yin-server-go/internal/jingmaidata"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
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

// fixtureFiles 夹具数据根的全部文件。
func fixtureFiles() map[string]string {
	levels := "r=1,100,43,\nr=2,150,43,\nr=3,200,43,10\nr=4,250,43,\nr=5,300,43,\nr=6,350,43,11\nr=7,400,43,\nr=8,450,43,17\nr=9,500,43,\n"
	varprop, packs := "", ""
	for lv := 1; lv <= 9; lv++ {
		varprop += "[" + itoa(101000+lv) + "]\nLevel=" + itoa(lv) + "\n@PropModifyPackRec=" + itoa(99+lv) + "\n"
		packs += "[" + itoa(99+lv) + "]\nr=,MaxHPAdd," + itoa(10*lv) + ",0\nr=,StaAdd," + itoa(2*lv) + ",0\n"
	}
	for lv := 1; lv <= 4; lv++ {
		varprop += "[" + itoa(102000+lv) + "]\nLevel=" + itoa(lv) + "\n@PropModifyPackRec=" + itoa(199+lv) + "\n"
		packs += "[" + itoa(199+lv) + "]\nr=,MaxHPAdd," + itoa(30*lv) + ",0\nr=,MaxParryAdd,5,0\n"
	}
	return map[string]string{
		"share/skill/jingmai/jingmai.ini": "[jm_a]\nItemType=1003\nName=甲经\nStaticData=1\nscript=JingMai\n" +
			"[jm_b]\nItemType=1003\nName=乙经\nStaticData=2\nscript=JingMai\n" +
			"[jm_a_ni]\nItemType=1003\nName=甲经逆\nStaticData=21\nscript=JingMai\n",
		"share/skill/jingmai/jingmai_static.ini":         "[1]\nMinVarPropNo=101001\nMaxVarPropNo=101009\n[2]\nMinVarPropNo=102001\nMaxVarPropNo=102004\n[21]\nMinVarPropNo=121001\nMaxVarPropNo=121004\n",
		"share/skill/jingmai/jingmai_varprop.ini":        varprop,
		"share/skill/jingmai/jingmai_convert.ini":        "[Convert]\njm_a=jm_a_ni\n",
		"share/skill/jingmai/jingmai_active_exclude.ini": "[exclude]\njm_b=jm_a_ni\n",
		"share/faculty/wuxuelevelinfo.ini":               "[jm_a]\n" + levels + "[jm_b]\nr=1,60,43,\nr=2,70,43,\nr=3,80,43,\nr=4,90,43,\n",
		"share/skill/xuewei/xuewei.ini":                  "[xw_1001]\nItemType=1004\nName=穴一\nStaticData=1\nscript=XueWei\n[xw_1002]\nItemType=1004\nName=穴二\nStaticData=2\nscript=XueWei\n",
		"share/skill/xuewei/xuewei_activerule.ini":       "[ng_x]\nr=5;xw_1001\nr=8;xw_1002\nr=9;xw_1001/2/10\n[ng_y]\nr=9;xw_1002/2/18\n",
		"share/modifypack/proppack.ini":                  packs + " // 珍宝用的档值不在这里\n",
		"share/rule/condition.ini": "[10]\nType=3\nName=XueWeiContainer\nPara1=xw_1001\nPara2=Level\nmin=1\n" +
			"[11]\nType=3\nName=NeiGongContainer\nPara1=ng_x\nPara2=Level\nmin=5\n" +
			"[12]\nType=1\nName=jmActCount\nPara1===\nmin=3\n" +
			"[13]\nType=25\nName=JingMaiContainer\nPara1=jm_a\nPara2=plug_record\nPara3=StaAdd\nmin=5\n" +
			"[14]\nType=19\nName=Func\nPara1=222\n" +
			"[15]\nType=3\nName=ToolBox\nPara1=yaopin\nmin=1\n" +
			"[16]\nType=1\nName=CurJingMai\nPara1===\nmin=jm_a\n" +
			"[17]\nType=3\nName=XueWeiContainer\nPara1=xw_1001\nPara2=RonghuiLevel\nmin=2\n" +
			"[18]\nType=3\nName=XueWeiContainer\nPara1=xw_1002\nPara2=Level\nmin=1\n",
		"share/rule/condition_formula.ini":              "[20]\nFormula=10&11\n[21]\nFormula=(10|11)&12\n[22]\nFormula=10&14\n[23]\nFormula=10|14\n[24]\nFormula=10&15\n[25]\nFormula=(10&12)|14\n[26]\nFormula=16\n",
		"share/skill/jingmai/tonic_step.ini":            "[1]\nStaAdd=1\nMaxHPAdd=10\n[3]\nStaAdd=3\nMaxHPAdd=30\n[5]\nStaAdd=5\nMaxHPAdd=50\nMaxParryAdd=7\n",
		"share/skill/jingmai/tonic_suiyin_max_info.ini": "[jm_a]\n// 格式说明\n// r=1001,8\nr=0,1,q_t1\nr=10,3,q_t1\nr=20,5,q_t1\nTonicList=q_t1\n[jm_b]\nr=0,3,q_t2\nr=10,5,q_t2\n",
		"share/skill/jingmai/tonic_yinzi_max_info.ini":  "[jm_a]\nr=0,3,q_t1\nr=13,5,q_t1\n[jm_b]\nr=0,3,q_t2\nr=22,5,q_t2\n",
		"share/item/tool_item.ini": "[other]\nscript=ToolItem\nName=别的道具\nUseCondition=10\n" +
			"[q_t1]\nscript=Tonic\nName=测试珍宝\njingmai=jm_a\npropadd=StaAdd\nuseprice=10000\nUseCondition=21\nToolUseEffect=qizhen_t1\n" +
			"[q_t2]\nscript=Tonic\nName=乙经珍宝\njingmai=jm_b\npropadd=MaxHPAdd, MaxParryAdd\nuseprice=20000\n",
		"share/skill/jingmai/zhenqi.ini": "[power_zhenqi]\n0=1000\n1=500\n2=600\n[zhenqi_modify]\ndamage_ratio=0.1\nvip_ratio=5\n",
	}
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b []byte
	for n > 0 {
		b = append([]byte{byte('0' + n%10)}, b...)
		n /= 10
	}
	return string(b)
}

// fixed 固定时钟（2026-11-23 本地零点后）。
var fixed = time.Date(2026, 11, 23, 12, 0, 0, 0, time.Local)

func newSystem(t *testing.T) *System {
	t.Helper()
	cat, err := jingmaidata.Load(writeTree(t, fixtureFiles()))
	if err != nil {
		t.Fatalf("装载夹具目录: %v", err)
	}
	now := fixed
	return &System{Cat: cat, Now: func() time.Time { return now }}
}

func (s *System) setNow(t time.Time) {
	base := t
	s.Now = func() time.Time { return base }
}

func newState() *rolestate.RoleState {
	return &rolestate.RoleState{Str: 3, Dex: 3, Ing: 3, Spi: 3, Sta: 3,
		NeiGong: []rolestate.NeiGongBook{{ConfigID: "ng_x", Level: 1, StrAdd: 2}}}
}

// opened 开通了三条夹具经脉的状态。
func openedState(t *testing.T, s *System) *rolestate.RoleState {
	t.Helper()
	st := newState()
	for _, id := range []string{"jm_a", "jm_b", "jm_a_ni"} {
		if _, err := s.Open(st, id); err != nil {
			t.Fatalf("开通 %s: %v", id, err)
		}
	}
	return st
}

func TestOpen(t *testing.T) {
	s := newSystem(t)
	st := newState()
	added, err := s.Open(st, "jm_a")
	if err != nil || !added {
		t.Fatalf("开通 jm_a: %v %v", added, err)
	}
	row := Row(st, "jm_a")
	if row == nil || row.Level != 1 || row.StaticData != 1 || row.VarPropNo != 101001 || row.Total != 100 {
		t.Fatalf("开通后的行异常: %+v", row)
	}
	if added, _ := s.Open(st, "jm_a"); added || len(st.JingMai) != 1 {
		t.Fatalf("重复开通应不动: %v %d", added, len(st.JingMai))
	}
	// 目录里有经脉但没这一条 → ErrUnknown；没有目录 → ErrNoCatalog（审查 LOW：
	// 此前两者混报 ErrNoCatalog）。
	if _, err := s.Open(st, "jm_none"); !errors.Is(err, ErrUnknown) {
		t.Fatalf("未知经脉应报 ErrUnknown: %v", err)
	}
	if _, err := (*System)(nil).Open(st, "jm_a"); !errors.Is(err, ErrNoCatalog) {
		t.Fatalf("没有目录应报 ErrNoCatalog: %v", err)
	}
	if RowIndex(st, "jm_a") != 1 || RowIndex(st, "jm_b") != 0 {
		t.Fatal("行号异常")
	}
}

func TestCultivateAndActivate(t *testing.T) {
	s := newSystem(t)
	st := openedState(t, s)
	if _, err := s.SetCultivating(st, "jm_none"); !errors.Is(err, ErrNotOpen) {
		t.Fatalf("未开通的经脉不应可修炼: %v", err)
	}
	changed, err := s.SetCultivating(st, "jm_b")
	if err != nil || !changed || st.JingMaiState.Cur != "jm_b" || st.JingMaiState.Last != "jm_b" {
		t.Fatalf("设修炼位异常: %v %v %+v", changed, err, st.JingMaiState)
	}
	// 首次开修自动激活。
	if !IsActive(st, "jm_b") || len(st.JingMaiState.Active) != 1 {
		t.Fatalf("首次开修应自动激活: %v", st.JingMaiState.Active)
	}
	// 停修：Cur 清空、Last 保留。
	if changed, _ := s.SetCultivating(st, ""); !changed || st.JingMaiState.Cur != "" || st.JingMaiState.Last != "jm_b" {
		t.Fatalf("停修异常: %v %+v", changed, st.JingMaiState)
	}
	if changed, _ := s.SetCultivating(st, ""); changed {
		t.Fatal("重复停修应无变化")
	}
	// 再开修另一条不自动激活（已有激活的）。
	s.SetCultivating(st, "jm_a")
	if IsActive(st, "jm_a") {
		t.Fatal("已有激活经脉时开修不应再自动激活")
	}
	// 激活：条数上限 3；互斥（jm_b 与 jm_a_ni 互斥——夹具里 jm_b 排斥 jm_a_ni）。
	if err := s.Activate(st, "jm_a"); err != nil {
		t.Fatalf("激活 jm_a: %v", err)
	}
	if err := s.Activate(st, "jm_a"); err != nil || len(st.JingMaiState.Active) != 2 {
		t.Fatalf("重复激活应不动: %v %v", err, st.JingMaiState.Active)
	}
	if err := s.Activate(st, "jm_none"); !errors.Is(err, ErrNotOpen) {
		t.Fatalf("未开通不应可激活: %v", err)
	}
	// 激活 jm_a_ni 会把互斥的 jm_b 摘掉（腾出条数）。
	if err := s.Activate(st, "jm_a_ni"); err != nil {
		t.Fatalf("激活互斥经脉: %v", err)
	}
	if IsActive(st, "jm_b") || !IsActive(st, "jm_a_ni") || len(st.JingMaiState.Active) != 2 {
		t.Fatalf("互斥激活后的激活集异常: %v", st.JingMaiState.Active)
	}
	// 条数上限：夹具只有三条经脉，用 ActLimit=1 验证。
	st.JingMaiState.ActLimit = 1
	if err := s.Activate(st, "jm_b"); !errors.Is(err, ErrActLimit) {
		t.Fatalf("条数已满应报 ErrActLimit: %v（激活集 %v）", err, st.JingMaiState.Active)
	}
	if !s.Deactivate(st, "jm_a") || s.Deactivate(st, "jm_a") {
		t.Fatal("取消激活异常")
	}
	// 上限 1、已激活 jm_a_ni：激活互斥的 jm_b 先摘掉它（腾出条数）→ 受理；
	// 再激活不相斥的 jm_a 才因条数已满被拒。
	if err := s.Activate(st, "jm_b"); err != nil || len(st.JingMaiState.Active) != 1 || !IsActive(st, "jm_b") {
		t.Fatalf("互斥激活应腾出条数: %v %v", err, st.JingMaiState.Active)
	}
	if err := s.Activate(st, "jm_a"); !errors.Is(err, ErrActLimit) {
		t.Fatalf("上限 1 时已有一条，再激活不相斥的应拒: %v %v", err, st.JingMaiState.Active)
	}
	if ActLimitOf(st) != 1 {
		t.Fatal("ActLimitOf 异常")
	}
	st.JingMaiState.ActLimit = 99
	if ActLimitOf(st) != ActLimitMax {
		t.Fatal("条数上限应封顶 9")
	}
	st.JingMaiState.ActLimit = 0
	if ActLimitOf(st) != ActLimitDefault {
		t.Fatal("条数上限缺省应为 3")
	}
	if TotalLevel(st) != 3 {
		t.Fatalf("经脉总等级 = %d，应为 3", TotalLevel(st))
	}
}

func TestCapAndOpenRules(t *testing.T) {
	s := newSystem(t)
	st := openedState(t, s)
	if got := s.Cap(st, "jm_a"); got != 3 {
		t.Fatalf("没开穴时手少阴式上限 = %d，应为 3（第 3 层要穴）", got)
	}
	if got := s.Cap(st, "jm_b"); got != 4 {
		t.Fatalf("无门槛经脉上限 = %d，应为 4", got)
	}
	if got := s.Cap(st, "jm_none"); got != 0 {
		t.Fatal("未开通经脉上限应为 0")
	}
	// 内功 ng_x 1 层：不开穴；升到 5 层自动开 xw_1001 → 上限到 6（第 6 层要
	// 内功 5 层，已满足 → 9）。ng_x 8 层再开 xw_1002。
	if opened := s.ApplyOpenRules(st); len(opened) != 0 {
		t.Fatalf("内功 1 层不应开穴: %v", opened)
	}
	st.NeiGong[0].Level = 5
	opened := s.ApplyOpenRules(st)
	if len(opened) != 1 || opened[0] != "xw_1001" || !HasXueWei(st, "xw_1001") {
		t.Fatalf("内功 5 层应开 xw_1001: %v", opened)
	}
	if opened := s.ApplyOpenRules(st); len(opened) != 0 {
		t.Fatalf("开穴规则只增不减、幂等: %v", opened)
	}
	if got := s.Cap(st, "jm_a"); got != 8 {
		t.Fatalf("开穴＋内功 5 层后上限 = %d，应为 8（第 8 层要融汇 2 段）", got)
	}
	st.NeiGong[0].Level = 4
	if got := s.Cap(st, "jm_a"); got != 6 {
		t.Fatalf("内功退到 4 层后上限 = %d，应为 6（穴位不收回）", got)
	}
	// ng_x 9 层：8 层行补开 xw_1002，9 层行把已打通的 xw_1001 升融汇 2 段
	//（前置＝该穴已开）→ 上限 9。只升不降，再退层也不收回。
	st.NeiGong[0].Level = 9
	if opened := s.ApplyOpenRules(st); len(opened) != 1 || opened[0] != "xw_1002" {
		t.Fatalf("9 层应补开 xw_1002: %v", opened)
	}
	if RonghuiOf(st, "xw_1001") != 2 || !s.View(st).Satisfied("17") {
		t.Fatalf("xw_1001 融汇 = %d，应为 2", RonghuiOf(st, "xw_1001"))
	}
	if got := s.Cap(st, "jm_a"); got != 9 {
		t.Fatalf("融汇 2 段后上限 = %d，应为 9", got)
	}
	st.NeiGong[0].Level = 5
	if got := s.Cap(st, "jm_a"); got != 9 {
		t.Fatalf("内功退到 5 层后上限 = %d，应为 9（融汇不收回）", got)
	}
	if opened, _ := s.OpenXueWei(st, "xw_1002", "xw_no", "xw_1002"); len(opened) != 0 {
		t.Fatalf("已打通穴位重复开应跳过: %v", opened)
	}
	if _, err := s.OpenXueWei(st, "xw_no"); !errors.Is(err, ErrUnknown) {
		t.Fatalf("未知穴位应报 ErrUnknown: %v", err)
	}
}

// TestRonghuiGuardUnopened 融汇段只对已打通的穴位生效：ng_y 9 层的融汇行
// 指向 xw_1002，未打通时不升段；打通后再应用才升。
func TestRonghuiGuardUnopened(t *testing.T) {
	s := newSystem(t)
	st := newState()
	st.NeiGong = []rolestate.NeiGongBook{{ConfigID: "ng_y", Level: 9}}
	s.ApplyOpenRules(st)
	if RonghuiOf(st, "xw_1002") != 0 {
		t.Fatalf("穴位未打通不应升融汇: %d", RonghuiOf(st, "xw_1002"))
	}
	if _, err := s.OpenXueWei(st, "xw_1002"); err != nil {
		t.Fatalf("开穴: %v", err)
	}
	s.ApplyOpenRules(st)
	if RonghuiOf(st, "xw_1002") != 2 {
		t.Fatalf("开穴后应升融汇 2 段: %d", RonghuiOf(st, "xw_1002"))
	}
	s.ApplyOpenRules(st) // 幂等
	if RonghuiOf(st, "xw_1002") != 2 {
		t.Fatalf("融汇升段应幂等: %d", RonghuiOf(st, "xw_1002"))
	}
}

func TestAccrue(t *testing.T) {
	s := newSystem(t)
	st := openedState(t, s)
	st.JingMaiState.PowerLevel = 0 // 配额 1000，够升级用
	s.SetCultivating(st, "jm_a")   // 自动激活

	// 没有修炼位不入账。
	st.JingMaiState.Cur = ""
	if got := s.Accrue(st, 10); got.Applied != 0 {
		t.Fatal("没有修炼位不应入账")
	}
	s.SetCultivating(st, "jm_a")

	// 攒够 100 升到 2 层，进度清零，行上的档号与所需量跟着变。
	got := s.Accrue(st, 100)
	if got.Applied != 100 || !got.Leveled || got.Level != 2 || got.Fill != 0 || got.Total != 150 {
		t.Fatalf("升 2 层异常: %+v", got)
	}
	if row := Row(st, "jm_a"); row.Level != 2 || row.VarPropNo != 101002 || row.Total != 150 {
		t.Fatalf("升级后的行异常: %+v", row)
	}
	// 400 点：2 层要 150 → 3 层要 200 但穴位没开 → 停在 3 层、进度停在 200。
	// 「满层不再吸纳」（2026-11-29 裁决）：多出的 50 退回今日配额——本次
	// 实入 350，今日已得 100+350=450。
	got = s.Accrue(st, 400)
	if !got.Leveled || got.Level != 3 || got.Fill != 200 || !got.Capped || got.Total != 200 {
		t.Fatalf("被门槛挡住时应停在 3 层: %+v", got)
	}
	if got.Applied != 350 || got.FromBank != 0 || got.QuotaLeft != 550 {
		t.Fatalf("被门槛挡住时多出的 50 应退回: %+v", got)
	}
	// 已卡门再入账：零吸纳、不扣配额。
	if got := s.Accrue(st, 50); got.Leveled || !got.Capped || got.Applied != 0 {
		t.Fatalf("门槛未开时继续入账应零吸纳: %+v", got)
	}
	if got := s.Props(st).DayValue; got != 450 {
		t.Fatalf("卡门入账不应扣配额：今日已得 = %d，要 450", got)
	}
	// 开穴后：1 点即过第 3 层。
	s.OpenXueWei(st, "xw_1001")
	got = s.Accrue(st, 1)
	if !got.Leveled || got.Level != 4 || got.Fill != 1 {
		t.Fatalf("开穴后应升 4 层: %+v", got)
	}
	// 今日配额：已得 451，配额 1000，剩余 549。
	props := s.Props(st)
	if props.DayValue != 451 || props.DayLast != 549 || props.PLValue != 1000 || props.ActValue != 0 {
		t.Fatalf("真气属性异常: %+v", props)
	}
	// 今日配额用尽：不入账（直接把已得设满，不依赖前面扣了多少）。
	st.JingMaiState.PowerLevel = 1 // 配额 500
	st.JingMaiState.ZhenQiGain = 500
	if props := s.Props(st); props.DayLast != 0 || props.PLValue != 500 {
		t.Fatalf("配额用尽时剩余应为 0: %+v", props)
	}
	if got := s.Accrue(st, 10); got.Applied != 0 {
		t.Fatalf("今日配额用尽后不应入账: %+v", got)
	}
	// 丹药追加 60：配额 500 已用满，只剩 60 可用。
	s.AddExtra(st, 60)
	if got := s.Accrue(st, 70); got.Applied != 60 || got.FromBank != 0 || got.QuotaLeft != 0 {
		t.Fatalf("应只入账丹药追加的 60: %+v", got)
	}
	// 累积额度要先有一条经脉 5 周天。
	s.AddBank(st, 50)
	if got := s.Accrue(st, 10); got.Applied != 0 {
		t.Fatalf("没有经脉到 5 周天时不应动用累积额度: %+v", got)
	}
	Row(st, "jm_a").Level = 5
	if got := s.Accrue(st, 10); got.Applied != 10 || got.FromBank != 10 || got.Leveled {
		t.Fatalf("应动用累积额度: %+v", got)
	}
	if props := s.Props(st); props.UnUsedValue != 40 {
		t.Fatalf("累积额度 = %d，应为 40", props.UnUsedValue)
	}
	// 从累积额度取的真气撞上门：退回累积额度，不丢。第 8 层要融汇 2 段
	//（条件 17，没开），差 1 点：10 点里只吸纳 1、退 9 进累积额度。
	Row(st, "jm_a").Level, Row(st, "jm_a").Fill = 8, 449 // 第 8 层需 450
	if got := s.Accrue(st, 10); got.Applied != 1 || got.FromBank != 1 || !got.Capped || got.Level != 8 || got.Fill != 450 {
		t.Fatalf("卡门差 1 点：只吸纳 1、退 9 = %+v", got)
	}
	// 累积额度 50 − 取 10 − 取 10 ＋ 退 9 = 39。
	if props := s.Props(st); props.UnUsedValue != 39 {
		t.Fatalf("退回应进累积额度：UnUsedValue = %d，要 39", props.UnUsedValue)
	}
	// 日切：换一天后今日已得与丹药追加清零，累积额度保留。
	s.setNow(fixed.Add(24 * time.Hour))
	props = s.Props(st)
	if props.DayValue != 0 || props.ActValue != 0 || props.DayLast != 500 || props.UnUsedValue != 39 {
		t.Fatalf("日切后真气属性异常: %+v", props)
	}
	if props.Cur != "jm_a" || props.Last != "jm_a" || props.ActLimit != 3 || props.TotalLevel != 10 { // jm_a 8 + jm_b 1 + jm_a_ni 1
		t.Fatalf("修炼位与条数属性异常: %+v", props)
	}
	if props.DayTime != 46350 {
		t.Fatalf("日期序列 = %d，应为 46350（2026-11-24；官服 11-23 为 46349）", props.DayTime)
	}
	// 已在数据满层：零吸纳、不扣额度。
	Row(st, "jm_a").Level, Row(st, "jm_a").Fill = 9, 0
	before := s.Props(st)
	got = s.Accrue(st, 10)
	if got.Applied != 0 || got.Leveled || got.Level != 9 || got.Fill != 0 || !got.Capped {
		t.Fatalf("数据满层应零吸纳: %+v", got)
	}
	if after := s.Props(st); after.DayValue != before.DayValue || after.UnUsedValue != before.UnUsedValue {
		t.Fatalf("满层入账不应扣额度: 前 %+v 后 %+v", before, after)
	}
	// 负数 / 零入账不动。
	if got := s.Accrue(st, 0); got.Applied != 0 {
		t.Fatal("零入账应无变化")
	}
	if got := (*System)(nil).Accrue(st, 10); got.Applied != 0 {
		t.Fatal("没有目录不应入账")
	}
}

func TestBonusAndFive(t *testing.T) {
	s := newSystem(t)
	st := openedState(t, s)
	// 没激活：一分不给。
	if b := s.Bonus(st); b.Get("MaxHPAdd") != 0 || b.Applied != 0 || len(b.Names()) != 0 {
		t.Fatalf("没激活不该有加成: %+v %v", b, b.Names())
	}
	if five, stat := s.Five(st); five != (fivedim.Values{}) || stat.Applied != 0 {
		t.Fatalf("没激活不该有五维分量: %v %+v", five, stat)
	}
	Row(st, "jm_a").Level = 2
	s.Activate(st, "jm_a")
	s.Activate(st, "jm_b")
	b := s.Bonus(st)
	if b.Applied != 2 || b.Get("MaxHPAdd") != 50 || b.Get("StaAdd") != 4 || b.Get("MaxParryAdd") != 5 {
		t.Fatalf("加成异常: MaxHPAdd=%v StaAdd=%v MaxParryAdd=%v %+v", b.Get("MaxHPAdd"), b.Get("StaAdd"), b.Get("MaxParryAdd"), b)
	}
	// 协议表序：MaxParryAdd(479) < StaAdd(496) < MaxHPAdd(583)。
	if names := b.Names(); len(names) != 3 || names[0] != "MaxParryAdd" || names[1] != "StaAdd" || names[2] != "MaxHPAdd" {
		t.Fatalf("有加成的属性（协议表序）= %v", names)
	}
	five, stat := s.Five(st)
	if five.Int32(fivedim.Sta) != 4 || stat.Applied != 2 || stat.Missing != 0 || stat.Deferred != 0 {
		t.Fatalf("五维分量异常: %v %+v", five, stat)
	}
	// 珍宝记录随经脉激活才生效。
	setTonicRecord(st, "jm_a", "StaAdd", 5, "q_t1")
	setTonicRecord(st, "jm_a_ni", "MaxHPAdd", 99, "q_x")
	if got := s.Bonus(st).Get("StaAdd"); got != 9 {
		t.Fatalf("激活经脉的珍宝记录应计入: StaAdd=%v，应为 9", got)
	}
	if got := s.Bonus(st).Get("MaxHPAdd"); got != 50 {
		t.Fatalf("未激活经脉的珍宝记录不应计入: MaxHPAdd=%v", got)
	}
	if five, _ := s.Five(st); five.Int32(fivedim.Sta) != 9 {
		t.Fatalf("五维分量应含珍宝记录: %v", five)
	}
	// 取消激活后整条经脉（含珍宝）都不计。
	s.Deactivate(st, "jm_a")
	if got := s.Bonus(st).Get("StaAdd"); got != 0 {
		t.Fatalf("取消激活后不应再加: StaAdd=%v", got)
	}
	// 已激活但没开通的经脉计 Missing；重复激活项只算一次。
	st.JingMaiState.Active = []string{"jm_b", "jm_b", "jm_none", ""}
	if _, stat := s.Five(st); stat.Applied != 1 || stat.Missing != 1 {
		t.Fatalf("激活集去重与缺行计数异常: %+v", stat)
	}
	if b := s.Bonus(st); b.Applied != 1 || b.Missing != 1 {
		t.Fatalf("加成集计数异常: %+v", b)
	}
	// 包级入口（走缺省系统）与空系统。
	SetDefault(s)
	t.Cleanup(func() { SetDefault(nil) })
	if b := BonusOf(st); b.Get("MaxParryAdd") != 5 {
		t.Fatalf("包级 BonusOf 应走缺省系统: %v", b.Get("MaxParryAdd"))
	}
	var nilSys *System
	if b := nilSys.Bonus(st); b == nil || b.Applied != 0 {
		t.Fatal("nil 系统应返回空加成集")
	}
	var nilBonus *Bonus
	if nilBonus.Get("MaxHPAdd") != 0 || nilBonus.Names() != nil {
		nilBonus.Each(func(*attrdef.Def, float64) { t.Fatal("nil 加成集不应遍历") })
	}
}

func TestUseTonic(t *testing.T) {
	s := newSystem(t)
	st := openedState(t, s)
	st.JingMaiState.PowerLevel = 1
	// 使用条件 21 = (穴一已开 或 ng_x≥5) 且 jmActCount==3：没开穴 → 拒。
	if _, err := s.UseTonic(st, "q_t1", jingmaidata.TierSuiYin, 1); !errors.Is(err, ErrTonicCond) {
		t.Fatalf("使用条件不满足应拒: %v", err)
	}
	s.OpenXueWei(st, "xw_1001")
	if _, err := s.UseTonic(st, "q_none", jingmaidata.TierSuiYin, 1); !errors.Is(err, ErrTonicUnknown) {
		t.Fatalf("未知珍宝应拒: %v", err)
	}
	if _, err := s.UseTonic(st, "q_t1", jingmaidata.TierSuiYin, 0); !errors.Is(err, ErrTonicCount) {
		t.Fatalf("数量非正应拒: %v", err)
	}
	// 碎银档最大档 3（档值 StaAdd=3）：滚出上限。
	s.Rand = func(n int64) int64 { return n - 1 }
	res, err := s.UseTonic(st, "q_t1", jingmaidata.TierSuiYin, 1)
	if err != nil || res.MaxStep != 3 || res.Values["StaAdd"] != 3 || !res.Changed {
		t.Fatalf("碎银服用异常: %+v %v", res, err)
	}
	if v, ok := TonicValue(st, "jm_a", "StaAdd"); !ok || v != 3 {
		t.Fatalf("珍宝记录 = %d %v，应为 3", v, ok)
	}
	// 碎银：随机替换，可能降低。
	s.Rand = func(n int64) int64 { return 0 }
	res, _ = s.UseTonic(st, "q_t1", jingmaidata.TierSuiYin, 1)
	if res.Values["StaAdd"] != 1 || res.Rolls["StaAdd"] != 1 || !res.Changed {
		t.Fatalf("碎银档应随机替换为更低值: %+v", res)
	}
	// 银子档：只替换为更好的——现在 1，滚出 1，不变；记录值不加。
	res, _ = s.UseTonic(st, "q_t1", jingmaidata.TierYinZi, 1)
	if res.Values["StaAdd"] != 1 || res.Changed {
		t.Fatalf("银子档只替换为更好的: %+v", res)
	}
	// 银子档最大档：基础 3；珍宝记录 StaAdd≥5 才到 5（条件 13）。内功到 5 层
	//（条件 11∧穴一=条件 20）把碎银档也提到 5。
	s.Rand = func(n int64) int64 { return n - 1 }
	st.NeiGong[0].Level = 5
	res, _ = s.UseTonic(st, "q_t1", jingmaidata.TierSuiYin, 1)
	if res.MaxStep != 5 || res.Values["StaAdd"] != 5 {
		t.Fatalf("内功 5 层后碎银档应到 5: %+v", res)
	}
	res, _ = s.UseTonic(st, "q_t1", jingmaidata.TierYinZi, 2)
	if res.MaxStep != 5 || res.Values["StaAdd"] != 5 || res.Rolls["StaAdd"] != 5 {
		t.Fatalf("珍宝记录达标后银子档应到 5: %+v", res)
	}
	// 两件连服：每件滚一次，银子档取最好。
	rolls := []int64{0, 2}
	s.Rand = func(n int64) int64 { r := rolls[0]; rolls = rolls[1:]; return r }
	res, _ = s.UseTonic(st, "q_t1", jingmaidata.TierSuiYin, 2)
	if res.Rolls["StaAdd"] != 3 || res.Values["StaAdd"] != 3 {
		t.Fatalf("两件连服应各滚一次（后一次覆盖）: %+v", res)
	}
	// 多属性珍宝（乙经珍宝：气血、招架耐力）：银子档条件 22 含无法求值的 Func
	// → 只到基础档 3，该档没有招架耐力 → 只滚气血；碎银档穴一已开 → 第 5 档。
	s.Rand = func(n int64) int64 { return n - 1 }
	res, err = s.UseTonic(st, "q_t2", jingmaidata.TierYinZi, 1)
	if err != nil || res.MaxStep != 3 || res.Values["MaxHPAdd"] != 30 || len(res.Values) != 1 {
		t.Fatalf("银子档基础档的多属性珍宝异常: %+v %v", res, err)
	}
	res, err = s.UseTonic(st, "q_t2", jingmaidata.TierSuiYin, 1)
	if err != nil || res.MaxStep != 5 || res.Values["MaxHPAdd"] != 50 || res.Values["MaxParryAdd"] != 7 {
		t.Fatalf("碎银档第 5 档的多属性珍宝异常: %+v %v", res, err)
	}
	if rec, ok := TonicValue(st, "jm_b", "MaxParryAdd"); !ok || rec != 7 {
		t.Fatalf("珍宝记录读取异常: %d %v", rec, ok)
	}
	// 未开通经脉的珍宝：ErrNotOpen。
	if _, err := s.UseTonic(st, "q_t1", jingmaidata.TierSuiYin, 1); err != nil {
		t.Fatalf("jm_a 已开通不应报错: %v", err)
	}
	st.JingMai = nil
	if _, err := s.UseTonic(st, "q_t1", jingmaidata.TierSuiYin, 1); !errors.Is(err, ErrNotOpen) {
		t.Fatalf("经脉未开通应报 ErrNotOpen: %v", err)
	}
}

func TestNilAndDefaults(t *testing.T) {
	if Default() == nil {
		s := New(nil)
		SetDefault(s)
		if Default() != s {
			t.Fatal("登记后 Default 应是同一份系统")
		}
		SetDefault(nil)
		if Default() != nil {
			t.Fatal("撤销后 Default 应为 nil")
		}
	} else {
		t.Log("进程里已登记缺省经脉系统（宿主或别的用例），跳过缺省检查")
	}
	var s *System
	if _, err := s.Open(&rolestate.RoleState{}, "jm_a"); !errors.Is(err, ErrNoCatalog) {
		t.Fatalf("nil 系统开通应报 ErrNoCatalog: %v", err)
	}
	st := &rolestate.RoleState{JingMai: []rolestate.Meridian{{ConfigID: "jm_a", Level: 2}}}
	if Row(st, "jm_a") == nil || RowIndex(st, "jm_a") != 1 || TotalLevel(st) != 2 {
		t.Fatal("行查询异常")
	}
	if PropsOf(st).ActLimit != ActLimitDefault || PropsOf(st).TotalLevel != 2 {
		t.Fatal("包级属性入口异常")
	}
	view := (*System)(nil).View(st)
	if _, ok := view.XueWei("xw_1001", "Level"); ok {
		t.Fatal("没打通的穴位不应有等级")
	}
}
