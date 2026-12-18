// Package bufftrigger 按状态描述与招式配置生成「事件触发表」。tools/datagen 的 bufftrigger
// 构建器：输入输出路径由统一入口解析后经 Options 传入，本包不做路径探测。
//
// 输入：
//
//	-client  客户端资源根的 text/chineses/string_buff_desc.idres（状态名 buf_<ID>=<名>、
//	         逐级描述 desc_buf_<ID>_<级>=<富文本>）与 string_skill_desc.idres（招式描述
//	         desc_<招式>_<层>：同名状态行按它核条件，缺席时同名状态行全关着）
//	-data    服务端数据根（缺省同输出根）：ini/Skill 的技能 / buff 产物（tools/datagen skill）
//	-out     输出根的 ini/Skill/Skill_HitEffect.xml（命中控制表：已经由它挂上的状态不再挂一遍）
//
// 两类行：
//
//	Source=desc    载体是状态（内功 / 套路状态，逐级行带 EventProcess、文本里有触发句）。
//	               解析在 internal/skilldesc（buffdesc.go）：事件、几率、条件、冷却来自描述；
//	               挂哪个状态＝行首带色的效果名 / 引号里的状态名对族内（buf_<根>_…）状态的显示
//	               名，族里对不上再找全表唯一的同名状态；冷却状态＝族里的 _cd 状态（文本的秒数
//	               对得上它逐级行 LifeTime 的优先）；数值（时长、周期回复）都在那个状态的配置里，
//	               描述里的数只在没点名的直接回复（Heal / MP）上用。
//	Source=config  载体是招式：伤害计算行（damage_calculate 的 r 行）带 buff 实参的，命中的目标
//	               挂那个状态。
//	Source=config-name
//	               招式的同名状态（buf_<招式> 与族里数字尾缀的后续状态 buf_<招式>_01）伤害行没点名的：
//	               2026-12-18 裁决「增益给自身、负面给目标」。负面＝状态带 IsDamage（客户端状态栏
//	               分增益 / 负面用的就是它）、或状态自己的名字 / 描述写着对持有者有害的控制、减益；
//	               招式描述里引号点名这一状态的那一句写明给谁的，以它为准（全文里的对象词常是在说
//	               别的状态，不取；只写了一边又与状态的负面 / 增益相反的关着）。只开伤害技（有命中
//	               事件）；描述里有表达不了的条件、几率没给数值的照样关着；写「未招架 / 击破招架」
//	               的落 Cond，几率是数值的落 Chance；增益写「使用 / 施展后」的挂出招（cast），其余
//	               挂命中（hit）。见 sameNameRow。
//
// 伤害动作（解析器记成「附加 / 直接伤害没做」的行）：只有真是「事件一发生就对对手方造成一次
// 伤害」的才算（skilldesc.DamageAction；持续伤害、受到伤害增减、一段时间里才生效的改判原因）。
// 对得上伤害计算行的开着：Skill_DamageCalculate 带设计注释的行按载体的 ID / 显示名、等级找，
// 描述写了伤害系 / 点数 / 百分比的还要跟那一行对得上，行号写进 Calc、Lua 写兜底脚本——引擎按
// 招式命中的同一条结算算出伤害，交给脚本打出去（fssoloworld/bufftrigger.go）。对不上、或行上
// 还挂着状态的照样关着；注释点的是族里上一级的状态时由上一级接，下级关着写明（两个都接会
// 打两份）。
//
// 等级：各等级行都一样的落一行 Level=0；不同的逐级落行，每个等级先落一行 Event="*" 的标记
// （这一等级只认自己的行）。描述里没有触发词的（属性、被动、周期）只进审计表；判不出的
// （盾、附加伤害、计次、带条件、几率没给数值）照样入表但关着，Why 写明原因。
//
// 产物 ini/Skill/Buff_Trigger.xml；全量解析结果另落审计表 TSV。服务端只读产物与手维护订正
// （装载器 internal/bufftrigger，引擎 fssoloworld/bufftrigger.go）。
package bufftrigger

import (
	"bufio"
	"bytes"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	tables "github.com/lizhanyin/9yin-server-go/internal/bufftrigger"
	"github.com/lizhanyin/9yin-server-go/internal/hiteffect"
	"github.com/lizhanyin/9yin-server-go/internal/mpq/res"
	"github.com/lizhanyin/9yin-server-go/internal/skilldata"
	"github.com/lizhanyin/9yin-server-go/internal/skilldesc"
	"github.com/lizhanyin/9yin-server-go/tools/datagen/genutil"
	"golang.org/x/text/encoding/simplifiedchinese"
)

// Options 一次事件触发表构建的输入输出。
type Options struct {
	Client     string // 客户端资源根（含 text/chineses）
	Data       string // 服务端数据根（含 ini/Skill 产物）；空 = Out
	Out        string // 输出根：产物落 <out>/ini/Skill
	ReportPath string // 审计报告 JSON；空 = 不落
	AuditPath  string // 审计表 TSV（全量解析结果）；空 = 不落
	Verify     bool   // 生成后用服务端装载器回读校验
}

// 描述文件（相对客户端资源根）。
const (
	DescFile = "text/chineses/string_buff_desc.idres"
	// SkillDescFile 招式描述：同名状态行的条件闸用。
	SkillDescFile = "text/chineses/string_skill_desc.idres"
)

// needsState 没点名的状态、却要挂一个才成立的原因：族里只有一个候选状态时用它。
var needsState = map[string]bool{"挂哪个状态定不了": true}

type report struct {
	Input            string         `json:"input"`
	Data             string         `json:"data"`
	Out              string         `json:"out"`
	DescribedBuffs   int            `json:"described_buffs"`
	Carriers         int            `json:"carriers"`
	NotEventful      int            `json:"described_without_eventprocess"`
	CarriersWithRows int            `json:"carriers_with_rows"`
	SkillRows        int            `json:"skill_rows"`
	Rows             int            `json:"rows"`
	RowsEnabled      int            `json:"rows_enabled"`
	RowsDisabled     int            `json:"rows_disabled"`
	Why              map[string]int `json:"why"`
	NoEvent          map[string]int `json:"lines_without_trigger"`
	Lookups          map[string]int `json:"state_lookups"`
	Audit            string         `json:"audit,omitempty"`
	Verify           *verifyRpt     `json:"verify,omitempty"`
}

type verifyRpt struct {
	Rows     int      `json:"rows"`
	Failures []string `json:"failures,omitempty"`
}

// Run 生成事件触发表：落盘 + 报告 + 控制台摘要。
func Run(opt Options) error {
	if opt.Data == "" {
		opt.Data = opt.Out
	}
	descPath := filepath.Join(opt.Client, filepath.FromSlash(DescFile))
	raw, err := res.ReadFile(descPath)
	if err != nil {
		return fmt.Errorf("状态描述缺席 %s（-client 指定客户端资源解压根）: %w", descPath, err)
	}
	skills, err := skilldata.Load(opt.Data)
	if err != nil {
		return fmt.Errorf("技能 / buff 产物不可用 %s（-data 指定服务端数据根）: %w", opt.Data, err)
	}
	g := newGen(skills.BuffIDsWithPrefix(""))
	// 取值面留在这里，gen 里只留闭包（单测直接喂）。
	g.defOf = func(id string, level int) (skilldata.BuffDefinition, bool) {
		def, err := skills.Buff(id, level)
		return def, err == nil
	}
	g.eventful = func(id string, levels int) bool {
		for level := 1; level <= levels; level++ {
			if def, ok := g.defOf(id, level); ok && def.EventProcess != 0 {
				return true
			}
		}
		return false
	}
	g.config = func(yield func(string, int, []configRow)) {
		for _, skill := range skills.IDs() {
			def, err := skills.Definition(skill, 1)
			if err != nil || def.Levels < 1 {
				continue
			}
			for level := 1; level <= def.Levels; level++ {
				yield(skill, level, configRows(skills, g, skill, level))
			}
		}
	}
	// 命中控制表已经给这一招挂上的状态不再挂一遍。
	if hit, err := hiteffect.LoadProduct(opt.Data); err == nil {
		hit.Each(func(e hiteffect.Effect) bool {
			if e.Buff != "" {
				g.hitBuffs[e.Skill+"|"+e.Buff] = true
			}
			return true
		})
	}
	// 带注释的伤害计算行：事件触发的「伤害动作」按注释找自己那条（damageCalc）。
	comments := skills.DamageCalcComments()
	ids := make([]int, 0, len(comments))
	for id := range comments {
		ids = append(ids, id)
	}
	sort.Ints(ids)
	for _, id := range ids {
		if entries := skills.DamageCalculate(id); len(entries) > 0 {
			g.calcs = append(g.calcs, damageRef{calc: id, comment: comments[id], entry: entries[0]})
		}
	}
	g.parseText(raw)
	// 招式描述：同名状态行按它核条件。读不到时同名状态行全关着（条件没法核，宁可少一个效果）。
	if skillRaw, err := res.ReadFile(filepath.Join(opt.Client, filepath.FromSlash(SkillDescFile))); err == nil {
		g.skillDescs = parseSkillText(skillRaw)
	}

	outDir := filepath.Join(opt.Out, "ini", "Skill")
	out := filepath.Join(outDir, tables.TriggerFile)
	rows, stats := g.build()
	if err := genutil.WriteFile(out, render(rows)); err != nil {
		return err
	}
	rep := &report{Input: descPath, Data: opt.Data, Out: outDir, DescribedBuffs: len(g.descs),
		Carriers: stats.carriers, NotEventful: stats.notEventful, CarriersWithRows: stats.carriersWithRows,
		SkillRows: stats.skillRows, Why: stats.why, NoEvent: stats.noEvent, Lookups: stats.lookup}
	markers := 0
	for _, row := range rows {
		if row.Event == "*" {
			markers++
			continue
		}
		rep.Rows++
		if row.Enabled {
			rep.RowsEnabled++
		} else {
			rep.RowsDisabled++
		}
	}
	if opt.AuditPath != "" {
		if err := writeReport(opt.AuditPath, g.auditTSV()); err != nil {
			return err
		}
		rep.Audit = opt.AuditPath
	}
	if opt.Verify {
		rep.Verify = verify(opt.Out, rows, rep.Rows, markers)
		for _, failure := range rep.Verify.Failures {
			fmt.Fprintln(os.Stderr, "bufftrigger: verify 失败:", failure)
		}
		if n := len(rep.Verify.Failures); n > 0 {
			return fmt.Errorf("bufftrigger: verify 失败 %d 项", n)
		}
	}
	if opt.ReportPath != "" {
		blob, err := json.MarshalIndent(rep, "", "  ")
		if err != nil {
			return err
		}
		if err := writeReport(opt.ReportPath, append(blob, '\n')); err != nil {
			return err
		}
	}
	fmt.Printf("bufftrigger: 有描述的状态 %d 个，带事件包的载体 %d 个、入表 %d 个；招式行 %d；共 %d 行（生效 %d / 关着 %d / 等级标记 %d）→ %s\n",
		rep.DescribedBuffs, rep.Carriers, rep.CarriersWithRows, rep.SkillRows, rep.Rows, rep.RowsEnabled, rep.RowsDisabled, markers, out)
	printHistogram("关着", stats.why)
	printHistogram("不入表", stats.noEvent)
	printHistogram("状态落点", stats.lookup)
	if rep.Audit != "" {
		fmt.Printf("bufftrigger: 审计表 %s\n", rep.Audit)
	}
	if opt.ReportPath != "" {
		fmt.Printf("bufftrigger: 报告 %s\n", opt.ReportPath)
	}
	if rep.Verify != nil {
		fmt.Printf("bufftrigger: verify 通过（%d 行经 bufftrigger 回读一致）\n", rep.Verify.Rows)
	}
	return nil
}

func printHistogram(title string, hist map[string]int) {
	keys := make([]string, 0, len(hist))
	for key := range hist {
		keys = append(keys, key)
	}
	sort.Slice(keys, func(i, j int) bool {
		if hist[keys[i]] != hist[keys[j]] {
			return hist[keys[i]] > hist[keys[j]]
		}
		return keys[i] < keys[j]
	})
	for _, key := range keys {
		fmt.Printf("  %-8s %-40s %6d\n", title, key, hist[key])
	}
}

func writeReport(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, data, 0o644)
}

// verify 用服务端装载器回读产物（不并订正表）：行数对得上，生成的每行（含等级标记）都在。
func verify(root string, rows []tables.Trigger, want, markers int) *verifyRpt {
	v := &verifyRpt{}
	cat, err := tables.LoadProduct(root)
	if err != nil {
		v.Failures = append(v.Failures, err.Error())
		return v
	}
	gotMarkers := map[string]bool{} // 等级标记不进取行面，按（载体, 等级）记
	cat.Each(func(t tables.Trigger) bool {
		if t.Event == "*" {
			gotMarkers[t.ID+"\x00"+strconv.Itoa(t.Level)] = true
		} else {
			v.Rows++
		}
		return true
	})
	if v.Rows != want || len(gotMarkers) != markers {
		v.Failures = append(v.Failures, fmt.Sprintf("回读 %d 行 / %d 标记 != 期望 %d / %d", v.Rows, len(gotMarkers), want, markers))
	}
	// 逐行回读：同一载体同一等级有几行同键的（都是直接回复、没有状态）按出现次序对。
	used := map[string]map[int]bool{}
	for _, row := range rows {
		slot := row.ID + "\x00" + strconv.Itoa(row.Level)
		if row.Event == "*" {
			if !gotMarkers[slot] {
				v.Failures = append(v.Failures, fmt.Sprintf("标记 %s L%d 回读缺席", row.ID, row.Level))
			}
			continue
		}
		merged := cat.All(row.ID, max(row.Level, 1))
		if used[slot] == nil {
			used[slot] = map[int]bool{}
		}
		at := -1
		for i, got := range merged {
			if !used[slot][i] && sameRow(got, row) {
				at = i
				break
			}
		}
		if at < 0 {
			if len(v.Failures) < 8 {
				v.Failures = append(v.Failures, fmt.Sprintf("行 %s L%d %s 回读缺席或不符", row.ID, row.Level, row.Event))
			} else {
				v.Failures = append(v.Failures, "…")
			}
			continue
		}
		used[slot][at] = true
	}
	return v
}

// sameRow 两行除等级序号（装载器按文件次序给的 ord）外是否相同。
func sameRow(a, b tables.Trigger) bool {
	a.ResetOrd()
	b.ResetOrd()
	return a == b
}

// configRow 配置里招式 → 状态的一处。target / event / chance 零值 = 伤害行的缺省（受击者、命中、100）。
type configRow struct {
	add      string
	addLevel int
	why      string // 非空 = 入表但关着
	source   string
	target   string
	event    string
	cond     string
	chance   int
	word     string // 依据：状态名
	clause   string // 依据：招式描述里管它的那一句
}

type buildStats struct {
	carriers, notEventful, carriersWithRows, skillRows int
	why, noEvent, lookup                               map[string]int
}

type auditLine struct {
	carrier string
	level   int
	t       skilldesc.BuffTrigger
	row     tables.Trigger
}

// gen 一次构建的全部取值面。
type gen struct {
	ids      []string        // 全部 buff（字典序）
	known    map[string]bool // 全部 buff
	names    map[string]string
	byName   map[string][]string // 显示名 → buff
	descs    map[string]map[int]string
	hitBuffs map[string]bool // 命中控制表已经挂上的（技能|buff）
	// 取值面（Run 里接真实数据根；单测直接喂）。
	defOf    func(id string, level int) (skilldata.BuffDefinition, bool)
	eventful func(id string, levels int) bool // 逐级行带 EventProcess
	config   func(yield func(skill string, level int, rows []configRow))
	familyOf map[string][]string
	calcs    []damageRef // 带设计注释的伤害计算行（行号升序；Run 里接真实数据根，单测直接喂）
	audit    []auditLine
	// 同名状态行（sameNameRow）：招式描述（键小写；nil = 文案表没读到）与数字尾缀状态的族。
	skillDescs map[string]map[int]string
	numeric    map[string][]string // 去掉数字尾缀的 ID → 带尾缀的 ID（尾缀的数升序）；首次用时建
}

func newGen(ids []string) *gen {
	g := &gen{ids: ids, known: map[string]bool{}, names: map[string]string{}, byName: map[string][]string{},
		descs: map[string]map[int]string{}, hitBuffs: map[string]bool{}, familyOf: map[string][]string{}}
	for _, id := range ids {
		g.known[id] = true
	}
	return g
}

// parseText 读状态名与逐级描述。键 desc_<buff>_<级>[_<尾缀>]：取最长的已知 buff ID 当前缀
// （desc_buf_ng_wd_003_1_0 是 buf_ng_wd_003_1 的 0 级，不是 buf_ng_wd_003 的 1 级）。值等于
// 键名的是占位。
func (g *gen) parseText(raw []byte) {
	sc := bufio.NewScanner(bytes.NewReader(toUTF8(raw)))
	sc.Buffer(make([]byte, 1<<20), 1<<20)
	for sc.Scan() {
		key, text, ok := strings.Cut(sc.Text(), "=")
		if !ok || text == key {
			continue
		}
		if g.known[key] {
			g.names[key] = text
			continue
		}
		rest, ok := strings.CutPrefix(key, "desc_")
		if !ok {
			continue
		}
		for n := len(rest); n > 0; n-- {
			if rest[n-1] != '_' || !g.known[rest[:n-1]] {
				continue
			}
			level, tail, _ := strings.Cut(rest[n:], "_")
			if _, err := strconv.Atoi(level); err != nil || (tail != "" && tail != "0") {
				break
			}
			lv, _ := strconv.Atoi(level)
			if g.descs[rest[:n-1]] == nil {
				g.descs[rest[:n-1]] = map[int]string{}
			}
			g.descs[rest[:n-1]][lv] = text
			break
		}
	}
	for id, name := range g.names {
		g.byName[name] = append(g.byName[name], id)
	}
	for name := range g.byName {
		sort.Strings(g.byName[name])
	}
}

// build 全部载体 → 产物行（状态字典序，再接配置来的招式行）。
func (g *gen) build() ([]tables.Trigger, buildStats) {
	stats := buildStats{why: map[string]int{}, noEvent: map[string]int{}, lookup: map[string]int{}}
	carriers := make([]string, 0, len(g.descs))
	for id := range g.descs {
		carriers = append(carriers, id)
	}
	sort.Strings(carriers)
	var out []tables.Trigger
	for _, id := range carriers {
		top := 0
		perLevel := map[int][]tables.Trigger{}
		for level, text := range g.descs[id] {
			if level == 0 { // 0 级是总述（各等级相同的数在这里没写，冷却也不写）
				continue
			}
			perLevel[level] = g.carrierRows(id, level, text, &stats)
			top = max(top, level)
		}
		if len(perLevel) == 0 {
			continue
		}
		if !g.eventful(id, top) {
			stats.notEventful++
			continue
		}
		stats.carriers++
		rows := collapse(id, perLevel, top)
		if len(rows) > 0 {
			stats.carriersWithRows++
		}
		out = append(out, rows...)
	}
	skillLevels := map[string]map[int][]tables.Trigger{}
	g.config(func(skill string, level int, rows []configRow) {
		if len(rows) == 0 {
			return
		}
		if skillLevels[skill] == nil {
			skillLevels[skill] = map[int][]tables.Trigger{}
		}
		for _, r := range rows {
			t := tables.Trigger{ID: skill, Level: level, Event: r.event, Enabled: r.why == "", Why: r.why, Chance: r.chance,
				Cond: r.cond, Target: r.target, Add: r.add, AddLevel: r.addLevel, Source: r.source, Word: r.word, Clause: r.clause}
			if t.Event == "" { // 伤害行的缺省：命中、挂给受击者
				t.Event = tables.EventHit
			}
			if t.Chance == 0 {
				t.Chance = 100
			}
			if t.Target == "" {
				t.Target = skilldesc.TargetVictim
			}
			skillLevels[skill][level] = append(skillLevels[skill][level], t)
			stats.skillRows++
			if r.why != "" {
				stats.why["关："+r.why]++
			}
		}
	})
	skills := make([]string, 0, len(skillLevels))
	for skill := range skillLevels {
		skills = append(skills, skill)
	}
	sort.Strings(skills)
	for _, skill := range skills {
		top := 0
		for level := range skillLevels[skill] {
			top = max(top, level)
		}
		out = append(out, collapse(skill, skillLevels[skill], top)...)
	}
	return out, stats
}

// carrierRows 一个载体一个等级的描述 → 产物行。没有触发词的只进审计。
func (g *gen) carrierRows(carrier string, level int, text string, stats *buildStats) []tables.Trigger {
	var out []tables.Trigger
	for _, t := range skilldesc.ParseBuffTriggers(text, g.names[carrier]) {
		if t.Event == "" {
			stats.noEvent[t.Why]++
			g.audit = append(g.audit, auditLine{carrier, level, t, tables.Trigger{}})
			continue
		}
		row := g.row(carrier, level, t, stats)
		g.audit = append(g.audit, auditLine{carrier, level, t, row})
		out = append(out, row)
	}
	return out
}

// row 一处触发 → 产物行：定挂哪个状态、冷却状态；定不了的关着写原因。
func (g *gen) row(carrier string, level int, t skilldesc.BuffTrigger, stats *buildStats) tables.Trigger {
	row := tables.Trigger{ID: carrier, Level: level, Event: t.Event, Enabled: true, Cond: t.Cond, Target: skilldesc.TargetSelf,
		Chance: max(t.Chance, 0), Heal: t.Heal, MP: t.MP, CDMS: t.CDMS, Count: t.Count, Source: "desc", Word: t.State, Clause: t.Clause}
	if t.Target == skilldesc.TargetAttacker {
		row.Target = skilldesc.TargetAttacker // hit 的对手方是受击者
		if t.Event == "hit" {
			row.Target = skilldesc.TargetVictim
		}
	}
	why := t.Why
	switch {
	case t.State != "":
		var w string
		row.Add, w = g.resolveState(carrier, t.State, t.Quoted, level)
		why = joinWhy(why, w)
	case needsState[why] && t.Heal == "" && t.MP == "" && stateWanted(t.Clause):
		// 没点名、也没有直接的数：族里只有一个候选状态时就是它。
		if id := g.soleState(carrier, level); id != "" {
			row.Add = id
			why = ""
			stats.lookup["族内唯一候选状态"]++
		}
	}
	if t.CondState != "" {
		// 「若自身存在“X”」：条件点名的状态对成 buff:<状态号>；对不上的按原文关着。
		if id, w := g.resolveState(carrier, t.CondState, true, level); w == "" {
			if row.Cond == "" {
				row.Cond = tables.CondBuff + id
			} else {
				row.Cond += "," + tables.CondBuff + id
			}
		} else {
			why = joinWhy(why, "带条件：自身存在“"+t.CondState+"”")
		}
	}
	if row.Add != "" && why == "" {
		// 挂得上的才开：引擎不挂没有时长、又不叠层的状态（挂上就是永久的），开着只是每次事件留一行痕。
		if def, ok := g.defOf(row.Add, max(row.AddLevel, level)); ok && def.LifeTimeMS == 0 && def.OverlayCount == 0 {
			why = "状态没有时长、也不叠层，挂不上"
		}
	}
	if t.CDMS > 0 {
		row.CD = g.cdOf(carrier, level, t.CDMS)
	}
	if head := damageHead(why); head != "" {
		why = replaceHead(why, g.damageRow(&row, carrier, level, t, stats))
	}
	row.Why, row.Enabled = why, why == ""
	if !row.Enabled {
		stats.why["关："+why]++
	}
	return row
}

var (
	addVerbRe  = regexp.MustCompile(`添加|获得|赋予|施加|陷入|激发|进入|成为|一层|[一二两四五六七八九十\d]+层`)
	propVerbRe = regexp.MustCompile(`提高|提升|增加|降低|减少|增强|削弱`)
	durationRe = regexp.MustCompile(`[一二两四五六七八九十\d]+\s*秒`)
)

// stateWanted 这一句读着像在挂一个状态：有挂状态的动词，或是「N 秒内提高…」这种带时长的
// 属性变化。只说属性变化、又没时长的（「攻击时降低目标内功防御」「增加 5% 消耗」）不定。
func stateWanted(clause string) bool {
	return addVerbRe.MatchString(clause) || (propVerbRe.MatchString(clause) && durationRe.MatchString(clause))
}

func joinWhy(a, b string) string {
	switch {
	case a == "":
		return b
	case b == "":
		return a
	}
	return a + "；" + b
}

// family 状态的族：根（buf_ng_wd_003）自己和 buf_ng_wd_003_… 全部（字典序）。载体自己就是
// 根的（buf_CS_wd_tjj04）族是它的 _01 这类后续状态。
func (g *gen) family(id string) []string {
	if ids, ok := g.familyOf[id]; ok {
		return ids
	}
	root := id
	for {
		i := strings.LastIndex(root, "_")
		if i < 0 || !g.known[root[:i]] {
			break
		}
		root = root[:i]
	}
	ids := []string{root}
	for _, other := range g.ids {
		if len(other) > len(root) && strings.HasPrefix(other, root) && other[len(root)] == '_' {
			ids = append(ids, other)
		}
	}
	g.familyOf[id] = ids
	return ids
}

func isCD(id string) bool { return strings.Contains(id, "_cd") }

// lookupFamily 找状态用的族：自己的族；会心版（mind_buf_…）的载体没有自己的后续状态，借
// 本体（去掉 mind_）那一族的。
func (g *gen) lookupFamily(carrier string) []string {
	ids := append([]string(nil), g.family(carrier)...)
	if twin, ok := strings.CutPrefix(carrier, "mind_"); ok && g.known[twin] {
		seen := map[string]bool{}
		for _, id := range ids {
			seen[id] = true
		}
		for _, id := range g.family(twin) {
			if !seen[id] {
				ids = append(ids, id)
			}
		}
	}
	return ids
}

var subNameRe = regexp.MustCompile(`^\s*<font[^>]*>\s*([^<]{1,16}?)\s*[：:]?\s*</font>`)

// orderOf 行首带色的子效果名在这一级描述里的次序 ↔ 族里没单独起名的状态（没有显示名、或
// 就叫载体自己的名字）按 ID 的次序；两边个数一样才配（太极神功的「化气」「引劲」↔ _01 / _02）。
func (g *gen) orderOf(carrier string, level int) map[string]string {
	text := g.descs[carrier][level]
	title := g.names[carrier]
	var names, cands []string
	for _, line := range brRe.Split(text, -1) {
		if m := subNameRe.FindStringSubmatch(line); m != nil && m[1] != title {
			names = append(names, strings.TrimRight(m[1], "：:"))
		}
	}
	named := map[string]bool{}
	for _, member := range g.family(carrier) {
		if member == carrier || isCD(member) {
			continue
		}
		if name := g.names[member]; name == "" || name == title {
			cands = append(cands, member) // 没单独起名的
		} else {
			named[name] = true // 族里按显示名就对得上的（太极为道），不占次序
		}
	}
	var unnamed []string
	for _, name := range names {
		if !named[name] {
			unnamed = append(unnamed, name)
		}
	}
	names = unnamed
	if len(names) == 0 || len(names) != len(cands) {
		return nil
	}
	out := map[string]string{}
	for i, name := range names {
		out[name] = cands[i]
	}
	return out
}

// resolveState 点名的效果名 → 状态：族内按显示名（冷却状态不算）；行首带色的子效果名再按
// 次序配族里没起名的状态；引号里的状态名族里没有时对全表唯一的同名状态。都对不上返回原因。
func (g *gen) resolveState(carrier, name string, quoted bool, level int) (id, why string) {
	var hits []string
	selfHit := false // 点名只对上载体自己的：常驻的被动机不是挂上去的状态
	for _, member := range g.lookupFamily(carrier) {
		if g.names[member] != name || isCD(member) {
			continue
		}
		if carrierSelf(carrier, member) {
			selfHit = true
			continue
		}
		hits = append(hits, member)
	}
	if len(hits) == 1 {
		return hits[0], ""
	}
	if len(hits) > 1 {
		return "", "「" + name + "」在族里对上几个状态"
	}
	if !quoted {
		if id := g.orderOf(carrier, level)[name]; id != "" {
			return id, ""
		}
		return "", "「" + name + "」对不上族里的状态"
	}
	// 族里对不上：全表唯一的同名状态（冷却状态不是挂上去的效果）。
	var global []string
	for _, id := range g.byName[name] {
		if !isCD(id) && !carrierSelf(carrier, id) {
			global = append(global, id)
		}
	}
	switch {
	case len(global) == 1:
		return global[0], ""
	case len(global) > 1:
		return "", "「" + name + "」重名，对不上是哪个状态"
	}
	if selfHit {
		return "", "「" + name + "」只对上载体自己（常驻的被动机不是挂上去的状态）"
	}
	return "", "「" + name + "」对不上状态"
}

// carrierSelf id 是不是载体自己（或它的 mind_ 孪生：同一个被动机的两个写法）。描述里点名
// 的名字常常就是载体自己的显示名（「招架成功后，自身获得“五岳排山惊天势”状态」），挂上去
// 的状态是族里同名的那个，不是载体。
func carrierSelf(carrier, id string) bool {
	return strings.TrimPrefix(id, "mind_") == strings.TrimPrefix(carrier, "mind_")
}

// soleState 族里（除自己）可见、有时长、不是冷却状态的候选；只有一个才是它。
func (g *gen) soleState(carrier string, level int) string {
	var hits []string
	for _, member := range g.family(carrier) {
		if member == carrier || isCD(member) {
			continue
		}
		if def, ok := g.defOf(member, level); ok && def.Visible && def.LifeTimeMS > 0 {
			hits = append(hits, member)
		}
	}
	if len(hits) == 1 {
		return hits[0]
	}
	return ""
}

// cdOf 冷却状态：族里的 _cd 状态里，逐级 LifeTime 与描述的秒数对得上的优先（上清无极功
// 的 200 秒是「丹气过盛」、15 秒是「金丹回气」）；对不上而只有一个的用它；时长都由它带，
// 对不上时按 CDMS 记。
func (g *gen) cdOf(carrier string, level, cdms int) string {
	var cands []string
	for _, member := range g.family(carrier) {
		if isCD(member) {
			cands = append(cands, member)
		}
	}
	if len(cands) == 0 {
		return ""
	}
	if len(cands) == 1 {
		return cands[0]
	}
	for _, id := range cands {
		if def, ok := g.defOf(id, level); ok && def.LifeTimeMS == cdms {
			return id
		}
	}
	return ""
}

// ---- 伤害动作 ----

const (
	// whyNoCalc 是伤害动作、但对不上伤害计算行。
	whyNoCalc = "伤害计算行对不上"
	// whyStateDamage 行上挂着状态：伤害归那个状态带；一行里又挂状态又结算，表不表达。
	whyStateDamage = "带着状态：伤害由那个状态带（又挂状态又结算，表不表达）"
	// whyNamedOther 伤害计算行点名的码是族里上一级的状态，由它接（两个都接，同时在身打两份）。
	whyNamedOther = "伤害计算行点的是族里上一级的状态，由它接（两个都接会打两份）"
)

// damageRef 一条带设计注释的伤害计算行（Skill_DamageCalculate 的 r 列第一条：公式号、伤害系、实参）。
type damageRef struct {
	calc    int
	comment string
	entry   skilldata.DamageEntry
}

// damageHead 关行原因的头一段是解析器那两句「伤害没做」时的那一句；空 = 不是。
func damageHead(why string) string {
	head, _, _ := strings.Cut(why, "；")
	if head == "附加伤害没做" || head == "直接造成伤害没做" {
		return head
	}
	return ""
}

// replaceHead 把「；」连起来原因的头一段换成 head。
func replaceHead(why, head string) string {
	_, rest, _ := strings.Cut(why, "；")
	if head == "" {
		return rest
	}
	if rest == "" {
		return head
	}
	return head + "；" + rest
}

// damageRow 解析器记成「附加 / 直接伤害没做」的行怎么落：
//   - 不是「事件一发生就对对手方造成一次伤害」的（持续伤害、受到伤害增减、一段时间里才生效…）
//     改判，原因换成那一种（skilldesc.DamageAction）；
//   - 是的：行上挂着状态的不接（伤害归那个状态带）；其余按伤害计算行的注释找自己那条——
//     对上了写 Calc 与兜底脚本、去掉这条原因（别的关行原因照留），对不上换成「伤害计算行对不上」。
func (g *gen) damageRow(row *tables.Trigger, carrier string, level int, t skilldesc.BuffTrigger, stats *buildStats) string {
	spec, why := skilldesc.DamageAction(t)
	if why != "" {
		stats.lookup["伤害行改判："+why]++
		return why
	}
	if row.Add != "" {
		return whyStateDamage
	}
	calc, other := g.damageCalc(carrier, level, spec)
	if calc > 0 {
		// 伤害打给对手方：hit 是受击者，被打 / 招架住的是攻击者（句子里没点名的也照此写明）。
		row.Calc, row.Lua, row.Target = calc, tables.ExtraDamageLua, skilldesc.TargetVictim
		if t.Event != tables.EventHit {
			row.Target = skilldesc.TargetAttacker
		}
		stats.lookup["伤害计算行（按注释对上）"]++
		return ""
	}
	if other {
		return whyNamedOther
	}
	return whyNoCalc
}

var (
	// 等级写法：「等级1」「Lv1 / L1」「…伤害1」「1级」。小写 l 单独带数字不算（注释尾巴上的招式码
	// 「-wx_jh_xl06」）。
	dcLevelRe   = regexp.MustCompile(`(?:等级|[Ll][Vv]|L|伤害)[\s:：-]*(\d{1,2})(?:[^0-9]|$)|(\d{1,2})\s*级`)
	dcNotHurtRe = regexp.MustCompile(`回血|回蓝|回复|恢复|治疗|怒气|修为|经验|吸蓝|减伤|减免|护盾|耐力|耐久|防御|内防|命中|轻功`)
)

// damageCalc 这一行走哪条伤害计算行：官服的链（EventProcess 行 → 伤害计算行号）拿不到，
// 只有伤害计算行的设计注释点得名——注释里有载体的 ID（自己的、族里上一级的）或显示名；
// 注释写了等级的要等于载体等级；描述写了伤害系 / 点数 / 百分比的，还要跟那一行的伤害系 /
// 实参对得上。同一等级恰有一条才算，其次注释没写等级的恰有一条才算；都没有、或有几条返回 0。
// 对不上、且有伤害计算行点的是族里上一级的状态时 other 为真（whyNamedOther）。
func (g *gen) damageCalc(carrier string, level int, spec skilldesc.DamageSpec) (calc int, other bool) {
	var leveled, plain []int
	for _, ref := range g.calcs {
		byID, ok, namedOther := g.damageNamed(ref.comment, carrier)
		other = other || namedOther
		// 只按显示名对上的要描述里有伤害系 / 点数 / 百分比可核（两个字的显示名太容易撞）。
		if !ok || !byID && !spec.Checkable() || !damageAgrees(ref, spec) {
			continue
		}
		switch commentLevel(ref.comment) {
		case level:
			leveled = append(leveled, ref.calc)
		case 0:
			plain = append(plain, ref.calc)
		}
	}
	if len(leveled) == 1 {
		return leveled[0], false
	}
	if len(leveled) == 0 && len(plain) == 1 {
		return plain[0], false
	}
	return 0, other
}

// damageNamed 伤害计算行的注释点没点名这个载体：按 ID（byID）或显示名。注释点名的码若是
// 表里别的状态（族里上一级 buf_xxx 自己就是状态），那是它的，不算到这个载体头上——两个都接，
// 同时在身就打两份；namedOther 为真说明有这样的码被跳过了。
func (g *gen) damageNamed(comment, carrier string) (byID, ok, namedOther bool) {
	codes := damageCodes(carrier)
	own := min(2, len(codes)) // 自己的两种写法；其后是族里上一级的
	for _, code := range codes[:own] {
		if tokenIn(comment, code) {
			return true, true, false
		}
	}
	for _, code := range codes[own:] {
		if tokenIn(comment, code) {
			if g.known["buf_"+strings.TrimPrefix(code, "buf_")] || g.known["mind_buf_"+strings.TrimPrefix(code, "buf_")] {
				namedOther = true
			} else {
				return true, true, false
			}
		}
	}
	for _, code := range codes {
		if name := g.names[code]; len([]rune(name)) >= 2 && strings.Contains(comment, name) {
			return false, true, false
		}
	}
	return false, false, namedOther
}

// damageCodes 载体在伤害计算行的注释里可能出现的写法，长在前：自己的 ID、去掉 mind_ 的、族里
// 上一级的 ID（buf_ng_bh_001_01 → buf_ng_bh_001）；带 buf_ / buff_ 前缀的另给去掉前缀的写法
// （招式的状态 buf_CS_x_y_01 → CS_x_y）。再往上就只剩门派那种两段的短码，不要。
func damageCodes(carrier string) []string {
	var out []string
	for c := strings.TrimPrefix(carrier, "mind_"); ; {
		out = append(out, c)
		switch {
		case strings.HasPrefix(c, "buf_"):
			out = append(out, c[4:])
		case strings.HasPrefix(c, "buff_"):
			out = append(out, c[5:])
		}
		i := strings.LastIndex(c, "_")
		need := 2
		if strings.HasPrefix(c, "buf_") || strings.HasPrefix(c, "buff_") {
			need = 3
		}
		if i < 0 || strings.Count(c[:i], "_") < need {
			return out
		}
		c = c[:i]
	}
}

// tokenIn code 在 s 里作为一个完整的记号出现（前后不是字母数字下划线）。
func tokenIn(s, code string) bool {
	for at := 0; ; {
		i := strings.Index(s[at:], code)
		if i < 0 {
			return false
		}
		i += at
		if (i == 0 || !isWordByte(s[i-1])) && (i+len(code) == len(s) || !isWordByte(s[i+len(code)])) {
			return true
		}
		at = i + 1
	}
}

func isWordByte(b byte) bool {
	return b == '_' || b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z' || b >= '0' && b <= '9'
}

// commentLevel 注释里的等级（「等级1」「1级」「Lv1」「…伤害1」）；没写是 0。说的是回血、
// 怒气这类不是伤害的，等级当 -1（不取）。
func commentLevel(comment string) int {
	if dcNotHurtRe.MatchString(comment) && !strings.Contains(comment, "伤害") {
		return -1
	}
	m := dcLevelRe.FindStringSubmatch(comment)
	if m == nil {
		return 0
	}
	if m[2] != "" {
		m[1] = m[2]
	}
	level, _ := strconv.Atoi(m[1])
	return level
}

// damageAgrees 描述里的伤害系 / 点数 / 百分比跟伤害计算行对得上（没写的不核）。
func damageAgrees(ref damageRef, spec skilldesc.DamageSpec) bool {
	if spec.Type >= 0 && spec.Type != ref.entry.DamageType {
		return false
	}
	if spec.Points == "" && spec.Percent == "" {
		return true
	}
	for _, arg := range ref.entry.Args[:min(3, len(ref.entry.Args))] {
		if a, err1 := strconv.ParseFloat(arg, 64); err1 == nil {
			if b, err2 := strconv.ParseFloat(spec.Points, 64); err2 == nil && a == b {
				return true
			}
			if b, err2 := strconv.ParseFloat(spec.Percent, 64); err2 == nil && a == b/100 { // 「N%…伤害」对实参的小数
				return true
			}
		}
	}
	return false
}

// configRows 配置里招式一个等级 → 状态：伤害计算行带 buff 实参的；同名状态族（sameNameRow）。
func configRows(skills *skilldata.Catalog, g *gen, skill string, level int) []configRow {
	def, err := skills.Definition(skill, level)
	if err != nil {
		return nil
	}
	var out []configRow
	seen := map[string]bool{}
	add := func(row configRow) {
		if !g.known[row.add] || seen[row.add] || g.hitBuffs[skill+"|"+row.add] {
			return
		}
		seen[row.add] = true
		out = append(out, row)
	}
	for _, e := range skills.DamageCalculate(def.DamageCalculate) {
		for i, arg := range e.Args {
			if !strings.HasPrefix(arg, "buf_") {
				continue
			}
			addLevel := 0
			if i+1 < len(e.Args) {
				addLevel, _ = strconv.Atoi(e.Args[i+1])
			}
			add(configRow{add: arg, addLevel: addLevel, source: "config"})
		}
	}
	// 同名状态：架招 / 被动技的不算；族员可见、有时长的才是挂在身上的状态。
	if def.EffectType == 3 || def.LaunchType != 0 || !g.known["buf_"+skill] {
		return out
	}
	ids := g.sameNameIDs(skill)
	if def.IsDamage != 1 { // 非伤害技没有命中事件：只留根那一行关着写明原因，不铺族
		ids = ids[:1]
	}
	// 分档 / 分段：后续状态与根同名又同性质（负面 / 增益），或自己的描述去掉数字后与别的成员一样
	// （wx_ 一族的「化解内力毒瓶 _02…_04」「阳关三叠（减速） _01…_09」）——同一个状态的好几档，不是另一种效果。
	root := "buf_" + skill
	rootNegative := g.harmfulState(root)
	if rb, err := skills.Buff(root, max(level, 1)); err == nil {
		rootNegative = rb.IsDamage || rootNegative
	}
	keys := map[string]int{}
	for _, id := range ids {
		if key := g.descKey(id); key != "" {
			keys[key]++
		}
	}
	for _, id := range ids {
		buff, err := skills.Buff(id, max(level, 1))
		if err != nil || !buff.Visible || buff.LifeTimeMS <= 0 {
			continue
		}
		negative := buff.IsDamage || g.harmfulState(id)
		staged := id != root && (g.names[id] != "" && g.names[id] == g.names[root] && negative == rootNegative || keys[g.descKey(id)] >= 2)
		add(g.sameNameRow(skill, level, def, id, buff, staged))
	}
	return out
}

// ---- 同名状态 ----

// 同名状态行关着的原因。头一段都是「招式的同名状态」——待裁决清单（tools/skilltext/
// bufftrigger_pending_doc.py）按它归节。
const (
	whySameNoHit    = "招式的同名状态：非伤害技，没有命中事件可挂（以自己为目标的由出招即挂）"
	whySameFamily   = "招式的同名状态：不是玩家武学（CS_ / wx_ / wuji_ 以外的技能族），给谁没核"
	whySameNoText   = "招式的同名状态：招式描述缺席，条件没法核"
	whySameTwin     = "招式的同名状态：族里的后续状态，描述里没点名、也没写它的效果——是哪一招、哪一拍挂的说不准"
	whySameStage    = "招式的同名状态：后续状态与根同名同性质、或与别的成员描述相同——同一个状态的分档 / 分段，不是另一种效果"
	whySameChance   = "招式的同名状态：描述写了几率没给数值"
	whySameChance2  = "招式的同名状态：几处几率写的数不一样"
	whySameParry    = "招式的同名状态：招架条件两可"
	whySameParry0   = "招式的同名状态：带条件：招架"
	whySameCond     = "招式的同名状态：带条件："
	whySameCondSelf = "招式的同名状态：带条件：招架 / 暴击写的是对目标的效果，自身这一份带不带这个条件没写"
	whySameSide     = "招式的同名状态：全文只写了给%s，状态又是%s——给谁两可"
)

// sameClauseMax 行上依据原文留的字数。
const sameClauseMax = 160

var (
	numTailRe = regexp.MustCompile(`^(.+)_([0-9]+)$`)
	// 点名：引号里的名字与状态名（去间隔号、括号注记）相同，或（≥3 字的状态名）是引号里那个的开头；
	// 或没加引号、后面跟着「状态 / 效果」的（「为其添加5秒的风煞状态」）。
	stateQuoteRe = regexp.MustCompile(`[“‘"『]([^”’"』]{1,24})[”’"』]`)
	stateCoreRe  = regexp.MustCompile(`[·\s]|（[^）]*）|\([^)]*\)`)
	sentenceRe   = regexp.MustCompile(`[。；;\n]`)
	// 点名的那一小句里，名字前头的挂状态动词（主语是出招的人：「进入鸣刀状态」）；这一句里的主语词。
	stateVerbRe    = regexp.MustCompile(`(进入|获得|添加|叠加|染上|附上)[^，。；、：]{0,6}$`)
	stateSubjectRe = regexp.MustCompile(`自身|自己|目标|敌人|敌方|对方`)
	// 对象词（只看名字所在的那一小句）。给对方的：带「给其 / 为目标 / 使敌人」的、或「目标 / 敌人」后头
	// 紧跟着挂的动词、或隔着一个伤害短语（「对身前敌人造成伤害包并添加」）——中间隔了「时 / 后 / 则」的不算
	// （「命中敌人时可获得一层“云愁”」：敌人是被打的，获得的是自己）；给自己的：自身获得、给自身添加
	// （「根据自身星图状态层数添加」的自身是数量的依据，先去掉）。
	sideOtherRe = regexp.MustCompile(`(?:给|为|使|令|让)[^，。；、：]{0,10}(?:其|目标|敌人|敌方|对方)|(?:目标|敌人|敌方|对方)(?:将|会|立即|随即)?(?:获得|添加|进入|陷入)|(?:目标|敌人|敌方|对方)[^，。；、：时后则]{0,12}(?:获得|添加|陷入)`)
	sideSelfRe  = regexp.MustCompile(`(?:自身|自己)[^，。；、：]{0,6}(?:获得|添加|进入|叠加)|(?:给|为)(?:自身|自己)(?:添加|赋予|获得|施加|挂|加上)`)
	sideBasisRe = regexp.MustCompile(`(根据|按照|依照|按|以|用|凭借|借助|通过)(?:自身|自己)`)
	// 几率与招架条件：引擎有的（Cond / Chance）。「N%几率 / 概率」，或「18%的眩晕」这种带效果词的。
	chanceWordRe = regexp.MustCompile(`几率|概率|可能|机会`)
	chanceNumRe  = regexp.MustCompile(`([0-9]{1,3})\s*[%％]\s*的?\s*(?:几率|概率|机会|可能)`)
	chanceNum2Re = regexp.MustCompile(`([0-9]{1,3})\s*[%％]\s*的(?:眩晕|定身|封招|昏迷|减速|致盲|流血|中毒|内伤|外伤|僵直|击倒|击飞|封穴|麻痹|冰冻|沉默|缴械)`)
	unparriedRe  = regexp.MustCompile(`未招架|未格挡|没有招架|不招架|未及招架|来不及招架|未被招架|未被格挡|非招架|未处于招架|没招架`)
	// 被招架住的那一击（「妄图招架之敌」）。「击破 / 破防」是招架被打掉那一下，引擎判不了——见 sameConds「破防」。
	parriedRe  = regexp.MustCompile(`招架成功|格挡成功|招架住|妄图招架|招架之敌`)
	parryAnyRe = regexp.MustCompile(`招架|格挡`)
	// 不算招架条件的：「无视招架」、招架忽视这类属性名。
	parryIgnoreRe = regexp.MustCompile(`无视[^，。；、]{0,4}(?:招架|格挡)|(?:外功|内功)?(?:招架|化解|格挡)(?:忽视|耐力|值|力)`)
	critRe        = regexp.MustCompile(`(?:暴击|会心)(?:时|后|，|则)`)
	// 「如果 / 假如 / 一旦 …，」都是条件；「若 …，」要是句首或标点后头的、后头不是诗的动词（「若见诸相」）
	// 才是；只关招架的（若目标未招架 → 落 Cond）不算别的条件。
	ifRe          = regexp.MustCompile(`(如果|假如|一旦|若)([^，。；：则]{1,20})(?:，|则|：)`)
	ifPoemRe      = regexp.MustCompile(`^(?:见|隐|现|显|乎|干|同|似|如|即)`)
	ifParryOnlyRe = regexp.MustCompile(`^(?:目标|敌人|敌方|对方)?(?:命中|击中)?(?:未招架|未格挡|未被招架|未被格挡|未及招架|招架)[^，。；]{0,6}$|^(?:成功)?(?:击破|破防|破招|破除|打破)[^，。；]{0,8}$`)
	// 增益的事件：提了命中（或招架、暴击这类命中才有的）挂命中；只提使用 / 施展 / 进入的挂出招。
	sameHitRe  = regexp.MustCompile(`命中|击中|打中|破防|击破|招架|格挡|暴击|会心`)
	sameCastRe = regexp.MustCompile(`使用|施展|施放|出招|释放|发动|进入`)
)

// sameConds 引擎表达不了的条件：依据里命中一个就关着，原因写是哪一个（括号里是原文）。
var sameConds = []struct {
	word string
	re   *regexp.Regexp
}{
	{"当…时", regexp.MustCompile(`当[^，。；、]{1,16}(?:时|后)`)},
	{"背后", regexp.MustCompile(`背后|身后|背面`)},
	{"计次/叠层", regexp.MustCompile(`每[一二两三四五六七八九十\d]+次|第[一二三四五六七八九十\d]+次|[一二两三四五六七八九十\d]+次(?:后|以上|以下)|(?:命中|击中)[^，。；]{0,8}[0-9]+\s*次|连击|连招|叠(?:加)?(?:到|满|至)|满[一二两三四五六七八九十\d]+层`)},
	{"消耗/需要", regexp.MustCompile(`消耗[一二两三四五六七八九十\d]+层|消耗“|消耗自身|消耗一[层张]|消耗全部|消耗所有|需要[^，。；]{0,12}(?:才|方|可|层|状态)|必须|习得|学会|激活`)},
	{"目标带着别的状态", regexp.MustCompile(`目标(?:处于|带有|身上有|存在|已)|已(?:处于|存在|有)|身上(?:带有|存在)|不存在|被[^，。；、]{1,6}的(?:目标|敌人)|(?:存在|处于|带有|身带)[^，。；、]{0,10}(?:“[^”]{1,12}”[^，。；、]{0,6}|状态|效果)[^，。；、]{0,4}的?(?:目标|敌人)|(?:自身|自己)(?:存在|处于|带有|身带|拥有)|”[^，。；、\p{Han}]{0,2}(?:状态|效果)?下`)},
	{"目标姿态", regexp.MustCompile(`(?:倒地|浮空|空中|眩晕|冰冻|昏迷|定身|起身|受控)[^，。；、]{0,6}(?:目标|敌人)|命中(?:空中|倒地|浮空)|对(?:空中|倒地|浮空)[^，。；、]{0,4}(?:目标|敌人)`)},
	{"对手动作才触发", regexp.MustCompile(`(?:被打|受击|受到攻击|被攻击|被打断|被击|被闪避)[^，。；、]{0,12}(?:时|后|则)|闪避后|被招架|格挡后|(?:目标|敌人|敌方)[^，。；、]{0,8}(?:出招|施展|使用|移动|攻击)[^，。；、]{0,10}(?:时|后|则)`)},
	{"气血阈值", regexp.MustCompile(`低于|高于|不足|超过`)},
	{"限定对象/场合", regexp.MustCompile(`仅对|只对|无效|不生效|仅限|禁地|副本|战场|心魔`)},
	{"时序", regexp.MustCompile(`第一击|最后一击|收招|结束后|持续期间|蓄力|引导|再次施展|再次使用|重复施展|依次`)},
	{"移除才触发", regexp.MustCompile(`移除成功|成功(?:移除|清除|驱散|解除)`)},
	// 引擎的 parried 是「这一击被招架住了」，判不了招架是不是被这一击打掉的（命中控制层对同样的写法也是关着的）。
	{"破防", regexp.MustCompile(`击破|破防|破招|破守|破除[^，。；]{0,4}招架|破敌招架|破其招架|打破[^，。；]{0,4}招架|挑碎[^，。；]{0,4}招架`)},
}

var (
	// 状态对持有者有害的写法：名字就是控制 / 减益，或自己的描述开头是控制、带掉血 / 流失 / 减速 /
	// 降属性。说的是反制攻击者、下一招附带、无法被控制、降的是自己受到的伤害的不是（那些是增益）。
	stateHarmNameRe = regexp.MustCompile(`减速|定身|封招|眩晕|昏迷|中毒|流血|撕裂|束缚|缴械|灼烧|烧伤|冰冻|麻痹|沉默|虚弱|破甲|碎甲|迟钝|迟缓|缠身|冰封|霜冻|致盲|失明`)
	// 「受到的伤害提高 / 增加」单列：带「受到的」的其余写法多是减伤的增益。
	stateHarmTakenRe = regexp.MustCompile(`受[^，。；]{0,6}伤害(?:增加|提高|提升)`)
	stateHarmRe      = regexp.MustCompile(`^[^，。；]{0,14}(?:定身|封招|缴械|眩晕|昏迷|沉默|冰冻|麻痹|睡眠|击倒|倒地|禁轻功|无法使用轻功|缠住|无法行动|无法移动|无法使用|无法出招|不可使用|不能使用|不能移动)` +
		`|掉血|流失|按键混乱|停止回复|减速|迟钝|迟缓` +
		`|(?:降低|减少|下降|削弱)[^，。；]{0,14}(?:防御|命中|攻击力|闪避|移动速度|招式伤害|气血|内力|回复|抗性)` +
		`|(?:命中率|闪避率|闪避|攻击力|防御力|外功防御|内功防御|移动速度|回复速率|恢复速率|招式伤害|攻击速度)[^，。；]{0,4}(?:降低|减少|下降)` +
		`|内力消耗(?:提高|增加|提升)|怒气消耗(?:提高|增加|提升)`)
	stateHarmNotRe = regexp.MustCompile(`攻击者|使目标|下一招|下次|下一击|附带|无法被|不能被|不会被|会被|将被|免疫|失效|抵御|抵挡|受到的|所受的|被攻击时|受到攻击时|反弹`)
	// 明确的害处（掉血 / 流失 / 停止回复），写着「提高 / 增加」也是负面（「气血和内力停止回复」）。
	stateStrongHarmRe = regexp.MustCompile(`掉血|流失|停止回复`)
	// 同时写着好处的（「降低200气血上限，使招式伤害提高20%」）是带代价的自身增益。
	stateBenefitRe = regexp.MustCompile(`提升|提高|增加|回复|免疫|减免`)
	// 「不再获得“X”状态」「清除“X”」：这一句不是在挂它。
	stateNegateRe = regexp.MustCompile(`不再|清除|移除|失去|无法获得|不能获得|不会获得`)
	// 几率与招架条件只看整段描述：红字（激活后才有的那一段）也是条件闸的依据。
)

// playerFamily 玩家武学的技能族（门派 CS_ / 江湖 wx_ / 无忌 wuji_）：别族的（阵法、副本、NPC、测试…）
// 状态的 IsDamage 标得乱，给谁没核，不开。
func playerFamily(skill string) bool {
	return strings.HasPrefix(skill, "CS_") || strings.HasPrefix(skill, "wx_") || strings.HasPrefix(skill, "wuji_")
}

// sameNameIDs 招式的同名状态族里当「招式挂的状态」看的：buf_<招式>（有才列）与数字尾缀的后续状态
// buf_<招式>_01 / _1（按尾缀的数排）。_cd / _mark / _hide / _sky 这类专用状态不算。
func (g *gen) sameNameIDs(skill string) []string {
	root := "buf_" + skill
	ids := append([]string(nil), g.numericTails()[root]...)
	if g.known[root] {
		ids = append([]string{root}, ids...)
	}
	return ids
}

// numericTails 全部 buff 里带数字尾缀的，按去掉尾缀的 ID 归族（首次用时建一遍）。
func (g *gen) numericTails() map[string][]string {
	if g.numeric == nil {
		g.numeric = map[string][]string{}
		for _, id := range g.ids {
			if m := numTailRe.FindStringSubmatch(id); m != nil {
				g.numeric[m[1]] = append(g.numeric[m[1]], id)
			}
		}
		for _, ids := range g.numeric {
			sort.SliceStable(ids, func(i, j int) bool { return tailNum(ids[i]) < tailNum(ids[j]) })
		}
	}
	return g.numeric
}

// tailNum ID 最后一段的数字（_2 排在 _10 前）；不是数字是 0。
func tailNum(id string) int {
	n, _ := strconv.Atoi(id[strings.LastIndexByte(id, '_')+1:])
	return n
}

// sameNameRow 伤害技挂自己同名状态族一员的行（族员可见、有时长）。裁决（2026-12-18）：增益给
// 自身、负面给目标。只开玩家武学（playerFamily）。
//
//	负面  状态带 IsDamage（客户端状态栏分增益 / 负面用的就是它），或状态对持有者明显有害
//	      （harmfulState：IsDamage 没标的封招、定身这类不少；同时写着好处的——「降低200气血上限，使
//	      招式伤害提高20%」——是带代价的自身增益，不算）。
//	对象  招式描述里点名这一状态的句子（引号里的，或「风煞状态」这种名字后跟状态的）写明给谁的
//	      （「给其添加」「自身获得」）以它为准；全文的对象词不取——招式一句话里常有给对方、给自己
//	      的两个状态，说的多半不是它。全文只写了一边、又与状态的负面 / 增益相反的关着（两可）。
//	      「命中敌人时可获得」的敌人、「根据自身星图状态层数添加」的自身，都不是获得者。
//	条件  依据（点名时只到名字为止：后头是状态自己的说明；没点名的用全文）里有表达不了的条件、
//	      几率没给数值的关着；写「未招架」的落 Cond=unparried，「妄图招架之敌」落 parried，「暴击时」落
//	      crit，几率是数值的落 Chance。「击破 / 破防」是招架被打掉那一下，引擎的 parried 是「这一击被
//	      招架住了」，判不了——关着。自身状态，招架 / 暴击条件要描述里系在自身上的才取（condTiedToSelf：
//	      「命中未招架敌人自身可获得…」「若目标未招架，则为自身添加…」）；「招式可击飞未招架目标」说的
//	      是对目标的效果——没点名的关着，点了名的不带这个条件（「击倒未招架的敌人，并且给自身添加“因
//	      果定”」）。
//	族员  根（buf_<招式>）是这一招自己的状态。数字尾缀的后续状态：与根同名又同性质、或与别的成员
//	      描述相同的是同一个状态的分档 / 分段（wx_ 一族的「化解内力毒瓶 _02…_04」「阳关三叠（减速）
//	      _01…_09」），关着；其余的要描述里点了名（名字与根不同：「凌虚（敌）」「逆转七星」）、或招式
//	      描述里写到了它的效果（twinEvidence：「锋霜影雪 _01」「星落九霄 _01」「漫天风雪（减速） _01」——
//	      显示名就是招式名、或描述只点了根的名）才同根开着——没点名的常是别的招、别的拍挂的（风月
//	      无边、形消、野球拳·壹），关着。
//	事件  负面挂命中；增益有一句只提使用 / 施展 / 出招 / 进入、没提命中的挂出招（cast），其余挂命中。
func (g *gen) sameNameRow(skill string, level int, def skilldata.Definition, buffID string, buff skilldata.BuffDefinition, staged bool) configRow {
	row := configRow{add: buffID, source: "config-name", word: g.names[buffID], chance: 100, event: tables.EventHit,
		target: skilldesc.TargetSelf}
	root := buffID == "buf_"+skill
	if buff.IsDamage || g.harmfulState(buffID) {
		row.target = skilldesc.TargetVictim
	}
	switch {
	case def.IsDamage != 1:
		row.why = whySameNoHit
		return row
	case !playerFamily(skill):
		row.why = whySameFamily
		return row
	case staged:
		row.why = whySameStage
		return row
	}
	text := g.skillText(skill, level)
	if text == "" {
		row.why = whySameNoText
		return row
	}
	scan, side, named := stateScan(text, g.names[buffID])
	switch {
	case named && side != "":
		row.target = side
	case named:
	case !root && !g.twinEvidence(text, buffID):
		row.why = whySameTwin
		return row
	case side != "" && side != row.target:
		row.why = fmt.Sprintf(whySameSide, sideName(side), sideName(row.target))
		return row
	}
	row.clause = clipRunes(scan, sameClauseMax)
	row.cond, row.chance, row.why = sameNameGate(scan)
	if row.target == skilldesc.TargetSelf && (row.cond != "" || row.why == whySameParry || row.why == whySameParry0) && !condTiedToSelf(scan) {
		if named { // 招架写的是同一句里别的效果（「击倒未招架的敌人，并且给自身添加“因果定”」）：这一份不带条件
			row.cond, row.why = "", ""
		} else {
			row.why = whySameCondSelf
		}
	}
	if row.why != "" {
		return row
	}
	if row.target == skilldesc.TargetSelf && row.cond == "" && castSentence(scan) {
		row.event = tables.EventCast
	}
	return row
}

// castSentence 依据里有一句提了使用 / 施展 / 出招 / 进入、这一句又没提命中的（负面挂命中，只给自身状态用）：
// 锋霜影雪的根「每次使用招式后，提升自身冲锋速度和距离」，同文另一句的「招式命中目标后」说的是 _01。
func castSentence(scan string) bool {
	for _, s := range sentenceRe.Split(scan, -1) {
		if sameCastRe.MatchString(s) && !sameHitRe.MatchString(s) {
			return true
		}
	}
	return false
}

// descKey 状态的描述去掉数字、空白与自己的名字：同一个状态的几档写的只是数不同（「每3秒减少12点内力」
// /「每3秒减少25点内力」），去了数就一样。
func (g *gen) descKey(id string) string {
	text := oneLine(skilldesc.Normalize(firstDesc(g.descs[id])))
	text = strings.ReplaceAll(text, stateName(g.names[id]), "")
	return strings.Map(func(r rune) rune {
		if r >= '0' && r <= '9' || r == '%' || r == '.' || r == ' ' || r == '％' {
			return -1
		}
		return r
	}, text)
}

// twinEvidence 招式描述写到了这一后续状态的效果，才算点名：状态自己的描述去掉名字，与招式描述有两个以上
// 不是通用词（genericGrams）的相同二字组（「自动冲锋速度和距离降低」对「降低目标冲锋速度和距离」；「移动
// 速度大幅下降，速度随时间慢慢恢复」对「大幅下降其移动速度（速度随时间慢慢恢复）」）。后续状态的显示名常
// 就是招式名、或招式描述只点了根的名（锋霜影雪 _01、星落九霄 _01、漫天风雪（减速） _01），点不到它的名，
// 只能看效果对不对得上；通用词（自身、伤害、无法…）对得上的不算（风月无边、天各一方）。
func (g *gen) twinEvidence(text, buffID string) bool {
	desc := strings.ReplaceAll(oneLine(skilldesc.Normalize(firstDesc(g.descs[buffID]))), stateName(g.names[buffID]), "")
	if utf8.RuneCountInString(desc) < 2 {
		return false
	}
	body := bigrams(clipRunes(oneLine(skilldesc.Normalize(text)), 400))
	shared := 0
	for gram := range bigrams(desc) {
		if !genericGrams[gram] && body[gram] {
			shared++
		}
	}
	return shared >= 2
}

// genericGrams 通用词的二字组：招式描述里到处都是，对得上不算证据。
var genericGrams = gramSet("自身 自己 目标 敌人 敌方 对方 伤害 招式 造成 获得 添加 移动 速度 状态 效果 持续 降低 减少 提升 提高 命中 施展 使用 出招 无法 " +
	"击退 击飞 击倒 定身 封招 内力 气血 攻击 防御 恢复 时间 大幅 小幅 同时 周围 范围 进入 叠加 之后 以后 每秒 秒内 层数")

func gramSet(words string) map[string]bool {
	out := map[string]bool{}
	for _, w := range strings.Fields(words) {
		out[w] = true
	}
	return out
}

var (
	clauseSplitRe = regexp.MustCompile(`[，、：；;。:]`)
	// 自身上的一份：自身获得 / 为自身添加 / 使自身…提升。
	selfTiedRe = regexp.MustCompile(`(?:自身|自己)[^，。；、：]{0,6}(?:获得|添加|叠加|进入|提升|提高|增加|变为|成为)|(?:为|使|给|令|让)(?:自身|自己)`)
	condWordRe = regexp.MustCompile(`招架|格挡|击破|破防|破招|暴击|会心`)
	// 条件的小句是个话头（「命中未招架目标时：自身添加3层“缓劲”」——管到句尾）；并列的小句（同时、
	// 并且）是另一个效果。话头后头直接是「获得 / 添加」的，主语就是出招的人（「命中未招架敌方时，获得
	// 一层开锋」）。
	condHeadRe = regexp.MustCompile(`(?:时|后)$`)
	gainLeadRe = regexp.MustCompile(`^(?:则|便|就|会|可)*(?:获得|添加|进入|叠加|得到)`)
	parallelRe = regexp.MustCompile(`^(?:同时|并且|并|且|也|而且|亦)`)
)

// condTiedToSelf 依据里的招架 / 暴击条件是不是系在自身这一份上的：
//
//	同一小句   「命中未招架敌人自身可获得人遥海深状态」「破防成功为自己添加‘凝心慌’」
//	紧跟在后   「若目标未招架，则为自身添加一层星图状态」「每次命中未招架目标，自身叠加1层“金针”」
//	           ——后一小句是并列的（同时、并且）不算；
//	话头       「命中未招架目标时：自身添加3层“缓劲”」「命中未招架敌方时，获得一层开锋」——带条件词的
//	           小句以「时 / 后」收尾，后头那一小句写了自身、或直接是获得 / 添加。
//
// 「招式可击飞未招架目标」「击倒未招架的敌人，并且给自身添加“因果定”」的招架说的是对目标的效果，不算。
func condTiedToSelf(scan string) bool {
	parts := clauseSplitRe.Split(parryIgnoreRe.ReplaceAllString(scan, ""), -1)
	for i, part := range parts {
		if !condWordRe.MatchString(part) {
			continue
		}
		if selfTiedRe.MatchString(part) {
			return true
		}
		if i+1 >= len(parts) {
			continue
		}
		if next := parts[i+1]; !parallelRe.MatchString(next) && selfTiedRe.MatchString(next) {
			return true
		}
		if condHeadRe.MatchString(part) {
			if gainLeadRe.MatchString(parts[i+1]) {
				return true
			}
			for _, after := range parts[i+1:] {
				if selfTiedRe.MatchString(after) {
					return true
				}
			}
		}
	}
	return false
}

// bigrams 相邻两个字（只算汉字）。
func bigrams(s string) map[string]bool {
	runes := []rune(s)
	out := map[string]bool{}
	for i := 0; i+1 < len(runes); i++ {
		if unicode.Is(unicode.Han, runes[i]) && unicode.Is(unicode.Han, runes[i+1]) {
			out[string(runes[i:i+2])] = true
		}
	}
	return out
}

// harmfulState 状态是不是对持有者明显有害的负面（IsDamage 没标的那部分）。
func (g *gen) harmfulState(id string) bool {
	if stateHarmNameRe.MatchString(g.names[id]) {
		return true
	}
	text := oneLine(skilldesc.Normalize(firstDesc(g.descs[id])))
	if text == "" {
		return false
	}
	if stateHarmTakenRe.MatchString(text) {
		return true
	}
	if !stateHarmRe.MatchString(text) {
		return false
	}
	if stateBenefitRe.MatchString(text) && !stateStrongHarmRe.MatchString(text) {
		return false // 同时写着好处的（「降低200气血上限，使招式伤害提高20%」）是带代价的自身增益
	}
	return !stateHarmNotRe.MatchString(text)
}

// firstDesc 状态的描述取一条（各层措辞一样）：1 层，其次 0 层，其次最低的一层。
func firstDesc(per map[int]string) string {
	if text := per[1]; text != "" {
		return text
	}
	if text := per[0]; text != "" {
		return text
	}
	levels := make([]int, 0, len(per))
	for level := range per {
		levels = append(levels, level)
	}
	sort.Ints(levels)
	for _, level := range levels {
		if text := per[level]; text != "" {
			return text
		}
	}
	return ""
}

// stateName 显示名里用来对引号的核：去掉间隔号、空白与括号里的注记（血·饮 → 血饮；阳关三叠（减速）→
// 阳关三叠）。
func stateName(name string) string { return stateCoreRe.ReplaceAllString(name, "") }

// stateScan 招式描述里管这一状态的依据与它写明的对象。点名的句子：引号里写着它的名字；或没加引号、
// 名字后头跟着「状态 / 效果」（「为其添加5秒的风煞状态」）、或名字前头紧挨着挂的动词（「给其添加孽：」）。
// 依据只取到名字为止（后头是状态自己的说明，里头的几率 / 条件不是挂它的），对象只看名字所在的那一小句
// （sideOf）。写「不再获得 / 清除」它的句子不算点名。一句或多句（用「；」接起来）；各句的对象一致才取，
// 否则 ""。没点名的用全文、对象看全文（named 为假）。
func stateScan(text, name string) (scan, side string, named bool) {
	plain := skilldesc.Normalize(text)
	core := stateName(name)
	type mention struct{ text, side string }
	var hits []mention
	if core != "" {
		tail, lead := stateTailRe(core), stateLeadRe(core)
		for _, sentence := range sentenceRe.Split(plain, -1) {
			sentence = strings.Trim(sentence, "。；; \t")
			var found []mention
			add := func(at, nameEnd int) {
				from := strings.LastIndexAny(sentence[:at], "，,") + 1
				m := mention{sentence[:nameEnd], sideOf(sentence[:at], sentence[from:at], at-from)}
				if !stateNegateRe.MatchString(m.text[from:]) { // 「不再获得“X”状态」不是在挂它
					found = append(found, m)
				}
			}
			for _, m := range stateQuoteRe.FindAllStringSubmatchIndex(sentence, -1) {
				if quoted := stateName(sentence[m[2]:m[3]]); quoted == core || len([]rune(core)) >= 3 && strings.HasPrefix(quoted, core) {
					add(m[2], m[1])
					break
				}
			}
			if len(found) == 0 {
				for _, m := range tail.FindAllStringIndex(sentence, -1) {
					add(m[0], m[1])
				}
			}
			if len(found) == 0 {
				for _, m := range lead.FindAllStringIndex(sentence, -1) {
					at := m[0] + strings.Index(sentence[m[0]:m[1]], core)
					add(at, at+len(core))
				}
			}
			hits = append(hits, found...)
		}
	}
	if len(hits) == 0 {
		return plain, sideWords(plain), false
	}
	var texts []string
	for _, m := range hits {
		texts = append(texts, m.text)
		if m.side == "" {
			continue
		}
		if side == "" {
			side = m.side
		} else if side != m.side {
			side = "!"
		}
	}
	if side == "!" {
		side = ""
	}
	return strings.Join(texts, "；"), side, true
}

// sideOf 名字（prefix 是到名字为止的这一句，sub 是名字所在的那一小句，nameStart 是名字在 sub 里的
// 起点）写明给谁的：小句里带对象词的按对象词；没带、名字前头是挂的动词的，主语是这一句里名字前头
// 最近的那个（「若目标未招架，则额外添加1层移山填海」给目标）；「进入 … 状态」是出招的人自己进入。
// 时间句里的主语词不算（「命中未招架敌方时，获得一层开锋」：敌方是被打的）。都说不上的 ""（「添加"啄目
// 争珠"」没写给谁——按状态的负面 / 增益）。
func sideOf(prefix, sub string, nameStart int) string {
	if side := sideWords(sub); side != "" {
		return side
	}
	before := sub[:nameStart]
	verb := stateVerbRe.FindStringSubmatch(before)
	if verb == nil {
		return ""
	}
	if verb[1] == "进入" {
		return skilldesc.TargetSelf
	}
	prefix = sideBasisRe.ReplaceAllString(prefix, "$1")
	subjects := stateSubjectRe.FindAllStringIndex(prefix, -1)
	if len(subjects) == 0 {
		return ""
	}
	last := subjects[len(subjects)-1]
	if !strings.ContainsAny(prefix[last[0]:last[1]], "目标敌对") {
		return skilldesc.TargetSelf
	}
	seg := prefix[last[1]:]
	if at := strings.IndexAny(seg, "，,"); at >= 0 {
		seg = seg[:at]
	}
	if strings.ContainsAny(seg, "时后") {
		return "" // 时间句里的对手是被打的（「命中未招架敌方时，获得一层开锋」），不是获得者
	}
	return skilldesc.TargetVictim
}

var stateReCache = map[string][2]*regexp.Regexp{}

// stateTailRe / stateLeadRe 没加引号的点名：「风煞状态」「噬阳状态」；「给其添加孽：」「并造成内伤」
// （名字前头紧挨着挂的动词，后头是标点或句尾）。
func stateTailRe(core string) *regexp.Regexp {
	if re := stateReCache[core]; re[0] != nil {
		return re[0]
	}
	tail := regexp.MustCompile(regexp.QuoteMeta(core) + `(?:状态|效果)`)
	lead := regexp.MustCompile(`(?:添加|获得|进入|叠加|赋予|施加|附加|陷入|染上)[^，。；、：]{0,4}` + regexp.QuoteMeta(core) + `(?:[:：，,。；;）)]|$)`)
	stateReCache[core] = [2]*regexp.Regexp{tail, lead}
	return tail
}

func stateLeadRe(core string) *regexp.Regexp {
	stateTailRe(core)
	return stateReCache[core][1]
}

// sideWords 依据里写明的对象：只写了给对方（给其 / 使其 / 为目标添加、敌人获得…）是 victim，只写了给
// 自己（自身获得、给自身添加）是 self；都写了或都没写是 ""。「根据 / 以 / 用 + 自身」里的自身是数量
// 的依据，先去掉（「根据自身星图状态层数添加对应层数的截江状态」）。
func sideWords(scan string) string {
	scan = sideBasisRe.ReplaceAllString(scan, "$1")
	other, self := sideOtherRe.MatchString(scan), sideSelfRe.MatchString(scan)
	switch {
	case other && !self:
		return skilldesc.TargetVictim
	case self && !other:
		return skilldesc.TargetSelf
	}
	return ""
}

// ifBoundary 「若」前头是句首或标点（「静若处子」「心若止水」这种比方里的不是）。
func ifBoundary(before string) bool {
	if before == "" {
		return true
	}
	r, _ := utf8.DecodeLastRuneInString(before)
	return strings.ContainsRune("，。；：、（）()！？—\n\t ", r)
}

// sideName 对象的中文名（关行原因里用）。
func sideName(side string) string {
	if side == skilldesc.TargetSelf {
		return "自身"
	}
	return "对方"
}

// sameNameGate 依据里的几率与条件 → 行上的 Cond / Chance；表达不了的返回关行原因。
func sameNameGate(scan string) (cond string, chance int, why string) {
	chance = 100
	if chanceWordRe.MatchString(scan) || chanceNum2Re.MatchString(scan) {
		var nums []string
		for _, m := range chanceNumRe.FindAllStringSubmatch(scan, -1) {
			nums = append(nums, m[1])
		}
		for _, m := range chanceNum2Re.FindAllStringSubmatch(scan, -1) {
			nums = append(nums, m[1])
		}
		switch {
		case len(nums) == 0:
			return "", 0, whySameChance
		case len(nums) > 1 && nums[0] != nums[1]:
			return "", 0, whySameChance2
		}
		chance, _ = strconv.Atoi(nums[0])
	}
	scan = parryIgnoreRe.ReplaceAllString(scan, "")
	for _, m := range ifRe.FindAllStringSubmatchIndex(scan, -1) {
		word, cond := scan[m[2]:m[3]], scan[m[4]:m[5]]
		// 「若」前头不是标点 / 句首的、「若见诸相」这种后头跟着诗的动词的，是比方不是条件；
		// 「若目标未招架」只关招架，下面按招架词落 Cond。
		if word == "若" && (!ifBoundary(scan[:m[0]]) || ifPoemRe.MatchString(cond)) || ifParryOnlyRe.MatchString(cond) {
			continue
		}
		return "", 0, whySameCond + "若/如果（" + word + cond + "）"
	}
	for _, c := range sameConds {
		if hit := c.re.FindString(scan); hit != "" {
			return "", 0, whySameCond + c.word + "（" + hit + "）"
		}
	}
	unparried, parried := unparriedRe.MatchString(scan), parriedRe.MatchString(scan)
	switch {
	case unparried && parried:
		return "", 0, whySameParry
	case unparried:
		cond = tables.CondUnparried
	case parried:
		cond = tables.CondParried
	case parryAnyRe.MatchString(scan):
		return "", 0, whySameParry0
	case critRe.MatchString(scan):
		cond = tables.CondCrit
	}
	return cond, chance, ""
}

// clipRunes 只留前 n 个字（后头还有的加省略号），压成一行。
func clipRunes(s string, n int) string {
	runes := []rune(oneLine(s))
	if len(runes) <= n {
		return string(runes)
	}
	return string(runes[:n]) + "…"
}

// parseSkillText 招式描述：键 desc_<招式>_<层>（键不分大小写：表里 CS_ / cs_ 混写），值是另一个键名
// 的跟过去（最多三跳），值等于键的是占位。→ 招式（小写）→ 各层描述。
func parseSkillText(raw []byte) map[string]map[int]string {
	values := map[string]string{}
	sc := bufio.NewScanner(bytes.NewReader(toUTF8(raw)))
	sc.Buffer(make([]byte, 1<<20), 1<<20)
	for sc.Scan() {
		key, text, ok := strings.Cut(sc.Text(), "=")
		if !ok {
			continue
		}
		values[strings.ToLower(strings.TrimSpace(key))] = strings.TrimSpace(text)
	}
	out := map[string]map[int]string{}
	for key, text := range values {
		rest, ok := strings.CutPrefix(key, "desc_")
		if !ok {
			continue
		}
		text = derefKey(values, key, text)
		if text == "" || text == key || strings.HasPrefix(text, "desc_") {
			continue
		}
		i := strings.LastIndexByte(rest, '_')
		if i < 0 {
			continue
		}
		level, err := strconv.Atoi(rest[i+1:])
		if err != nil || level < 1 {
			continue
		}
		skill := rest[:i]
		if out[skill] == nil {
			out[skill] = map[int]string{}
		}
		out[skill][level] = text
	}
	return out
}

// derefKey 值是另一个键名的（指到那条描述）跟过去，最多三跳；跟不到的留原值。
func derefKey(values map[string]string, key, text string) string {
	for hop := 0; hop < 3 && strings.HasPrefix(text, "desc_") && text != key; hop++ {
		next, ok := values[strings.ToLower(text)]
		if !ok || next == text {
			break
		}
		key, text = strings.ToLower(text), next
	}
	return text
}

// skillText 招式某一层的描述（富文本原文）。先本层，再 1 层，再最低的一层；变体（_sky / _hide /
// _npc）自己没有的用本招的。没有 = ""。
func (g *gen) skillText(skill string, level int) string {
	for _, id := range skillTextIDs(skill) {
		per := g.skillDescs[id]
		levels := []int{level, 1}
		for l := range per {
			levels = append(levels, l)
		}
		sort.Ints(levels[2:])
		for _, l := range levels {
			if text := per[l]; text != "" {
				return text
			}
		}
	}
	return ""
}

// skillTextIDs 招式在文案表里的键（小写）：自己，再去掉变体尾缀的本招。
func skillTextIDs(skill string) []string {
	id := strings.ToLower(skill)
	out := []string{id}
	for _, suffix := range []string{"_sky", "_hide", "_npc"} {
		if base, ok := strings.CutSuffix(id, suffix); ok {
			out = append(out, base)
		}
	}
	return out
}

// collapse 各等级的行都一样 → 一行 Level=0；不一样的逐级落行，每个等级先落一行 Event="*"
// 的标记（装载器见标记就只认本等级的行，低等级的行不再往上回落）。
func collapse(id string, perLevel map[int][]tables.Trigger, top int) []tables.Trigger {
	levels := make([]int, 0, len(perLevel))
	for level := range perLevel {
		levels = append(levels, level)
	}
	sort.Ints(levels)
	if sameRows(perLevel, levels) {
		var out []tables.Trigger
		for _, row := range perLevel[levels[0]] {
			row.Level = 0
			out = append(out, row)
		}
		return out
	}
	var out []tables.Trigger
	for level := 1; level <= top; level++ {
		out = append(out, tables.Trigger{ID: id, Level: level, Event: "*", Enabled: false, Source: "desc"})
		for _, row := range perLevel[level] {
			row.Level = level
			out = append(out, row)
		}
	}
	return out
}

// sameRows 各等级的行（不看等级）是否都一样。招式行（config / config-name）连依据原文 Word / Clause
// 也不看：各层描述里的数变了（「提升9点」/「提升14点」）、行上其余都一样，合成一行全等级。
func sameRows(perLevel map[int][]tables.Trigger, levels []int) bool {
	first := perLevel[levels[0]]
	for _, level := range levels[1:] {
		rows := perLevel[level]
		if len(rows) != len(first) {
			return false
		}
		for i := range rows {
			a, b := rows[i], first[i]
			a.Level, b.Level = 0, 0
			if a.Source != "desc" {
				a.Word, b.Word = "", ""
				a.Clause, b.Clause = "", ""
			}
			if a != b {
				return false
			}
		}
	}
	return true
}

// auditTSV 全量解析结果（含不入表的行）→ TSV，载体字典序、等级升序。
func (g *gen) auditTSV() []byte {
	var sb strings.Builder
	sb.WriteString("carrier\tlevel\tevent\tchance\tcond\tcond_raw\tcd_ms\tstate\tadd\tcd\ttarget\theal\tmp\twhy\tclause\tcalc\trow_why\n")
	for _, a := range g.audit {
		t, row := a.t, a.row
		fmt.Fprintf(&sb, "%s\t%d\t%s\t%d\t%s\t%s\t%d\t%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\t%d\t%s\n", a.carrier, a.level, t.Event, t.Chance,
			t.Cond, oneLine(t.CondRaw), t.CDMS, t.State, row.Add, row.CD, row.Target, row.Heal, row.MP, oneLine(t.Why), oneLine(t.Clause),
			row.Calc, oneLine(row.Why))
	}
	return []byte(sb.String())
}

func render(rows []tables.Trigger) []byte {
	var sb strings.Builder
	sb.WriteString(xmlHeader())
	sb.WriteString("<!--内功 / 招式事件触发（tools/datagen bufftrigger 的产物：按状态描述与招式配置生成，勿手改；订正写 Buff_Trigger_Override.xml）。\n")
	sb.WriteString("    ID Level    载体与等级：状态（内功 / 套路状态）或招式；0 = 全部等级\n")
	sb.WriteString("    Event      hit 我打中 / behit 我被打中 / parry 我招架住 / dodge 我闪避开 / cast 我出招；\n")
	sb.WriteString("               Event=\"*\" Enabled=\"0\" = 等级标记（这一等级只认自己的行）\n")
	sb.WriteString("    Enabled    1 生效 / 0 关着（Why 写原因）；Chance 几率（百分比，缺省 100；0 = 提了没给数值）\n")
	sb.WriteString("    Cond       机器条件，逗号分隔：hp<30 / mp<40 / mp>40 / unparried / parried / player / crit（我打人的那一击暴击）/\n")
	sb.WriteString("               dmg:N（这一招的伤害系：0 外功 1 刚 2 柔 3 阴 4 阳）/ buff:状态号（自身带着它）\n")
	sb.WriteString("    Target     self 自己（缺省）/ victim 受击者（hit 的对手方）/ attacker 攻击者\n")
	sb.WriteString("    Add        挂的状态（AddLevel 0 = 跟载体等级；DurMS 0 = 状态逐级行的时长）；一行只挂一个\n")
	sb.WriteString("    Heal MP    直接回复：N 点 / N%max / N%cur\n")
	sb.WriteString("    CD CDMS    冷却：CD 冷却状态（在身期间不再触发，时长取它逐级行的 LifeTime）；CDMS 引擎内冷却毫秒\n")
	sb.WriteString("    Count      满 N 次才执行（条件成立的事件每来一次计一次，执行后归零）；不写 = 每次都判\n")
	sb.WriteString("    Lua        兜底脚本（非空时不走上面的动作，调脚本的 on_trigger）\n")
	sb.WriteString("    Calc       伤害计算行（Skill_DamageCalculate 的行号）：引擎按招式命中的同一条结算，把伤害传给 on_trigger；\n")
	sb.WriteString("               对得上的是按伤害计算行的设计注释找的（tools/datagen bufftrigger 的 damageCalc）\n")
	sb.WriteString("    Source     desc 状态描述 / config 伤害计算行 / config-name 招式的同名状态（增益给自身、负面给目标；\n")
	sb.WriteString("               关着的写明条件，见 Why）\n")
	sb.WriteString("    Word Clause 依据原文\n-->\n")
	sb.WriteString("<Object>\n")
	for _, r := range rows {
		if r.Event == "*" {
			fmt.Fprintf(&sb, "\t<Property ID=%q Level=\"%d\" Event=\"*\" Enabled=\"0\" Source=\"desc\"/>\n", r.ID, r.Level)
			continue
		}
		enabled := "1"
		if !r.Enabled {
			enabled = "0"
		}
		fmt.Fprintf(&sb, "\t<Property ID=%q", r.ID)
		if r.Level != 0 {
			fmt.Fprintf(&sb, " Level=\"%d\"", r.Level)
		}
		fmt.Fprintf(&sb, " Event=%q Enabled=\"%s\"", r.Event, enabled)
		if r.Chance != 100 {
			fmt.Fprintf(&sb, " Chance=\"%d\"", r.Chance)
		}
		if r.Cond != "" {
			sb.WriteString(` Cond="` + escape(r.Cond) + `"`)
		}
		if r.Why != "" {
			sb.WriteString(` Why="` + escape(r.Why) + `"`)
		}
		if r.Target != skilldesc.TargetSelf {
			fmt.Fprintf(&sb, " Target=%q", r.Target)
		}
		if r.Add != "" {
			sb.WriteString(` Add="` + escape(r.Add) + `"`)
		}
		if r.AddLevel != 0 {
			fmt.Fprintf(&sb, " AddLevel=\"%d\"", r.AddLevel)
		}
		if r.DurMS != 0 {
			fmt.Fprintf(&sb, " DurMS=\"%d\"", r.DurMS)
		}
		if r.Heal != "" {
			sb.WriteString(` Heal="` + escape(r.Heal) + `"`)
		}
		if r.MP != "" {
			sb.WriteString(` MP="` + escape(r.MP) + `"`)
		}
		if r.CD != "" {
			sb.WriteString(` CD="` + escape(r.CD) + `"`)
		}
		if r.CDMS != 0 {
			fmt.Fprintf(&sb, " CDMS=\"%d\"", r.CDMS)
		}
		if r.Count != 0 {
			fmt.Fprintf(&sb, " Count=\"%d\"", r.Count)
		}
		if r.Lua != "" {
			sb.WriteString(` Lua="` + escape(r.Lua) + `"`)
		}
		if r.Calc != 0 {
			fmt.Fprintf(&sb, " Calc=\"%d\"", r.Calc)
		}
		fmt.Fprintf(&sb, " Source=%q Word=%q Clause=%q/>\n", r.Source, escape(r.Word), escape(r.Clause))
	}
	sb.WriteString("</Object>\n")
	return []byte(sb.String())
}

func xmlHeader() string { return "<?xml version=\"1.0\" encoding=\"utf-8\"?>\n" }

// escape 属性值转义（换行与制表符压成空格：产物一行一条）。
func escape(s string) string {
	var buf bytes.Buffer
	xml.EscapeText(&buf, []byte(oneLine(s)))
	return buf.String()
}

func oneLine(s string) string {
	return strings.Map(func(r rune) rune {
		if r == '\n' || r == '\r' || r == '\t' {
			return ' '
		}
		return r
	}, s)
}

// toUTF8 编码自适应：去 BOM，合法 UTF-8 直通，否则 GBK 转码。
func toUTF8(raw []byte) []byte {
	raw = bytes.TrimPrefix(raw, []byte{0xEF, 0xBB, 0xBF})
	if utf8.Valid(raw) {
		return raw
	}
	decoded, err := simplifiedchinese.GBK.NewDecoder().Bytes(raw)
	if err != nil {
		return raw
	}
	return decoded
}

// brRe 描述里的换行（每行一个效果）。
var brRe = regexp.MustCompile(`(?i)<br\s*/?>|\n`)
