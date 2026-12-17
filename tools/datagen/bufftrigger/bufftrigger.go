// Package bufftrigger 按状态描述与招式配置生成「事件触发表」。tools/datagen 的 bufftrigger
// 构建器：输入输出路径由统一入口解析后经 Options 传入，本包不做路径探测。
//
// 输入：
//
//	-client  客户端资源根的 text/chineses/string_buff_desc.idres（状态名 buf_<ID>=<名>、
//	         逐级描述 desc_buf_<ID>_<级>=<富文本>）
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
//	               挂那个状态；招式的同名状态（buf_<招式>）伤害行没点名的入表但关着——它是给
//	               目标还是给自己的，配置里看不出来，确认后在订正表里开。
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

// DescFile 状态描述（相对客户端资源根）。
const DescFile = "text/chineses/string_buff_desc.idres"

// needsState 没点名的状态、却要挂一个才成立的原因：族里只有一个候选状态时用它。
var needsState = map[string]bool{"挂哪个状态定不了": true}

// sameNameWhy 招式的同名状态没在伤害行里点名的：入表但关着。
const sameNameWhy = "招式的同名状态，伤害行没点名——是给目标还是给自己要确认"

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

// configRow 配置里招式 → 状态的一处。
type configRow struct {
	add      string
	addLevel int
	why      string // 非空 = 入表但关着
	source   string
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
			t := tables.Trigger{ID: skill, Level: level, Event: tables.EventHit, Enabled: r.why == "", Why: r.why, Chance: 100,
				Target: skilldesc.TargetVictim, Add: r.add, AddLevel: r.addLevel, Source: r.source}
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

// configRows 配置里招式一个等级 → 状态：伤害计算行带 buff 实参的；同名状态关着。
func configRows(skills *skilldata.Catalog, g *gen, skill string, level int) []configRow {
	def, err := skills.Definition(skill, level)
	if err != nil {
		return nil
	}
	var out []configRow
	seen := map[string]bool{}
	add := func(id string, addLevel int, why, source string) {
		if !g.known[id] || seen[id] || g.hitBuffs[skill+"|"+id] {
			return
		}
		seen[id] = true
		out = append(out, configRow{add: id, addLevel: addLevel, why: why, source: source})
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
			add(arg, addLevel, "", "config")
		}
	}
	// 同名状态：架招 / 被动技、不可见或没时长的不是挂在目标身上的状态。
	if def.EffectType != 3 && def.LaunchType == 0 && g.known["buf_"+skill] {
		if buff, err := skills.Buff("buf_"+skill, max(level, 1)); err == nil && buff.Visible && buff.LifeTimeMS > 0 {
			add("buf_"+skill, 0, sameNameWhy, "config-name")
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

// sameRows 各等级的行（不看等级）是否都一样。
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
	sb.WriteString("    Source     desc 状态描述 / config 伤害计算行 / config-name 同名状态（关着待确认）\n")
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
