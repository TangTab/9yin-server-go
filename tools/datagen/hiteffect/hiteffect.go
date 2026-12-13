// Package hiteffect 按招式描述生成命中控制效果表。tools/datagen 的 hiteffect 构建器：
// 输入输出路径由统一入口解析后经 Options 传入，本包不做路径探测。
//
// 输入：
//
//	-client  客户端资源根的 text/chineses/string_skill_desc.idres（招式描述，
//	         desc_<技能>_<等级>=<富文本>）
//	-data    服务端数据根（缺省同输出根）：ini/Skill 的技能 / buff 产物
//	         （tools/datagen skill）与 share/modifypack/proppack.ini（buff 的属性行）
//	-out     输出根的 ini/Skill/ControlKind.xml：控制种类（词表、兜底时长、兜底 buff）
//
// 规则：
//
//	描述里的控制效果（internal/skilldesc）只有无条件的才 Enabled=1；带条件、提了几率
//	没给数值的照样入表但关着，Cond 写明原因。免疫 / 自身 / 解除 / 日后触发 / 改别的招
//	不是命中效果，只进审计表。
//	载体 buff：招式族 buff（buf_<技能>、buf_<去掉 wuji_ / skill_ 的技能名>，及其 _NN /
//	_hide 变体）的属性行盖得住这一种类、带的都在这一种类的属性位之内的，用真 buff
//	（盖得最多的优先）；没有就用种类表的兜底 Buff。
//	时长：真 buff 自带的生命期 → 描述写的秒数（「短暂」取 BriefMS）→ 种类缺省，超上限截。
//	等级：各等级效果相同的落一行 Level=0；不同的逐级落行，没有效果的等级落一行
//	Kind="*" 的标记（挡住向低等级回落）。
//
// 产物 ini/Skill/Skill_HitEffect.xml（一行一处控制）；全量解析结果另落审计表 TSV。
// 服务端只读产物与手维护订正（装载器 internal/hiteffect）。
package hiteffect

import (
	"bufio"
	"bytes"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/lizhanyin/9yin-server-go/internal/buffdata"
	tables "github.com/lizhanyin/9yin-server-go/internal/hiteffect"
	"github.com/lizhanyin/9yin-server-go/internal/modifypack"
	"github.com/lizhanyin/9yin-server-go/internal/mpq/res"
	"github.com/lizhanyin/9yin-server-go/internal/skilldata"
	"github.com/lizhanyin/9yin-server-go/internal/skilldesc"
	"github.com/lizhanyin/9yin-server-go/tools/datagen/genutil"
	"golang.org/x/text/encoding/simplifiedchinese"
)

// Options 一次命中控制效果构建的输入输出。
type Options struct {
	Client     string // 客户端资源根（含 text/chineses）
	Data       string // 服务端数据根（含 ini/Skill 产物、share/modifypack）；空 = Out
	Out        string // 输出根：产物落 <out>/ini/Skill
	ReportPath string // 审计报告 JSON；空 = 不落
	AuditPath  string // 审计表 TSV（全量解析结果）；空 = 不落
	Verify     bool   // 生成后用服务端装载器回读校验
}

// DescFile 招式描述（相对客户端资源根）。
const DescFile = "text/chineses/string_skill_desc.idres"

// coverageMin 属性位多的种类（击晕六位）要被盖住的比例：免得「定身 + 封招」「定身 +
// 禁轻功」这类两位的也被当成击晕的载体。
const coverageMin = 0.6

var (
	descKeyRe = regexp.MustCompile(`^(.+)_([0-9]+)$`) // 键去掉 desc_ 之后的形态
	buffIDRe  = regexp.MustCompile(`<Property\s+ID="([^"]+)"`)
)

type report struct {
	Input            string         `json:"input"`
	Data             string         `json:"data"`
	Out              string         `json:"out"`
	Kinds            int            `json:"kinds"`
	SkillsWithDesc   int            `json:"skills_with_desc"`
	SkillsWithEffect int            `json:"skills_with_effect"`
	Rows             int            `json:"rows"`
	RowsEnabled      int            `json:"rows_enabled"`
	RowsDisabled     int            `json:"rows_disabled"`
	FamilyBuffs      int            `json:"rows_with_family_buff"`
	FallbackBuffs    int            `json:"rows_with_fallback_buff"`
	FamilyStats      map[string]int `json:"family_buff_lookups"`
	Why              map[string]int `json:"why"`
	Audit            string         `json:"audit,omitempty"`
	Verify           *verifyRpt     `json:"verify,omitempty"`
}

type verifyRpt struct {
	Rows      int      `json:"rows"`
	Overrides int      `json:"overrides,omitempty"` // 并订正表之后来自订正表的行数
	Failures  []string `json:"failures,omitempty"`
}

// Run 生成命中控制效果表：落盘 + 报告 + 控制台摘要。
func Run(opt Options) error {
	if opt.Data == "" {
		opt.Data = opt.Out
	}
	kinds, err := tables.LoadKinds(opt.Out) // 只读种类表：旧产物可能正要被重写
	if err != nil {
		return err
	}
	matcher, err := skilldesc.NewMatcher(kinds.Vocab())
	if err != nil {
		return err
	}
	descPath := filepath.Join(opt.Client, filepath.FromSlash(DescFile))
	raw, err := res.ReadFile(descPath)
	if err != nil {
		return fmt.Errorf("招式描述缺席 %s（-client 指定客户端资源解压根）: %w", descPath, err)
	}
	skills, err := skilldata.Load(opt.Data)
	if err != nil {
		return fmt.Errorf("技能 / buff 产物不可用 %s（-data 指定服务端数据根）: %w", opt.Data, err)
	}
	buffIDs, err := buffIndex(opt.Data)
	if err != nil {
		return err
	}
	buffs, err := buffdata.Load(opt.Data)
	if err != nil {
		return fmt.Errorf("buff 表不可用 %s: %w", opt.Data, err)
	}
	packs, err := modifypack.Load(opt.Data, modifypack.Prop)
	if err != nil {
		return err
	}
	g := newGen(kinds, skills.IDs(), buffIDs)
	// buff 的属性行与生命期：取值面留在这里，gen 里只留闭包（单测直接喂）。
	g.propsOf = func(id string) map[string]bool { return buffControlProps(buffs, packs, id) }
	g.lifeOf = func(id string) int {
		def, err := skills.Buff(id, 1)
		if err != nil {
			return 0
		}
		return def.LifeTimeMS
	}
	g.parseDescriptions(raw)

	outDir := filepath.Join(opt.Out, "ini", "Skill")
	out := filepath.Join(outDir, tables.EffectFile)
	rows, stats := g.build(matcher)
	if err := genutil.WriteFile(out, render(rows)); err != nil {
		return err
	}
	rep := &report{Input: descPath, Data: opt.Data, Out: outDir, Kinds: len(kinds.Kinds()),
		SkillsWithDesc: len(g.desc), SkillsWithEffect: stats.skills, Why: stats.why,
		FamilyBuffs: stats.family, FallbackBuffs: stats.fallback, FamilyStats: stats.lookup}
	for _, row := range rows {
		if row.Kind == "*" {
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
		if err := writeReport(opt.AuditPath, g.audit(matcher)); err != nil {
			return err
		}
		rep.Audit = opt.AuditPath
	}
	if opt.Verify {
		rep.Verify = verify(opt.Out, rows, rep.Rows)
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
	fmt.Printf("hiteffect: %d 个种类；描述 %d 招，带命中控制 %d 招 → %d 行（生效 %d / 关着 %d；招式族 buff %d / 兜底 buff %d）→ %s\n",
		rep.Kinds, rep.SkillsWithDesc, rep.SkillsWithEffect, rep.Rows, rep.RowsEnabled, rep.RowsDisabled,
		rep.FamilyBuffs, rep.FallbackBuffs, out)
	reasons := make([]string, 0, len(stats.why))
	for why := range stats.why {
		reasons = append(reasons, why)
	}
	sort.Slice(reasons, func(i, j int) bool {
		if stats.why[reasons[i]] != stats.why[reasons[j]] {
			return stats.why[reasons[i]] > stats.why[reasons[j]]
		}
		return reasons[i] < reasons[j]
	})
	for _, why := range reasons {
		fmt.Printf("  %-10s %6d\n", why, stats.why[why])
	}
	lookups := make([]string, 0, len(stats.lookup))
	for name := range stats.lookup {
		lookups = append(lookups, name)
	}
	sort.Slice(lookups, func(i, j int) bool {
		if stats.lookup[lookups[i]] != stats.lookup[lookups[j]] {
			return stats.lookup[lookups[i]] > stats.lookup[lookups[j]]
		}
		return lookups[i] < lookups[j]
	})
	for _, name := range lookups {
		fmt.Printf("  载体 %-22s %6d\n", name, stats.lookup[name])
	}
	if rep.Audit != "" {
		fmt.Printf("hiteffect: 审计表 %s\n", rep.Audit)
	}
	if opt.ReportPath != "" {
		fmt.Printf("hiteffect: 报告 %s\n", opt.ReportPath)
	}
	if rep.Verify != nil {
		for _, failure := range rep.Verify.Failures {
			fmt.Fprintln(os.Stderr, "hiteffect: verify 失败:", failure)
		}
		if len(rep.Verify.Failures) > 0 {
			return fmt.Errorf("hiteffect: verify 失败 %d 项", len(rep.Verify.Failures))
		}
		fmt.Printf("hiteffect: verify 通过（%d 行经 hiteffect 回读一致；订正表 %d 行）\n", rep.Verify.Rows, rep.Verify.Overrides)
	}
	return nil
}

func writeReport(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, data, 0o644)
}

// verify 用服务端装载器回读产物：生成的行一条不少、逐行字段都要对得上。回读的是不并
// 订正表的产物——订正会顶掉同键的生成行、把某招整批关掉，并表之后的行数对不上是订正
// 的结果，不是产物坏了；另按服务端的装法并一遍订正表，只数订正行、把关订正表自己。
func verify(root string, rows []tables.Effect, want int) *verifyRpt {
	v := &verifyRpt{}
	cat, err := tables.LoadProduct(root)
	if err != nil {
		v.Failures = append(v.Failures, err.Error())
		return v
	}
	cat.Each(func(e tables.Effect) bool {
		if e.Kind != "*" {
			v.Rows++
		}
		return true
	})
	if v.Rows != want {
		v.Failures = append(v.Failures, fmt.Sprintf("回读生成行 %d != 期望 %d", v.Rows, want))
	}
	// 逐行回读：同键（等级、种类、拍、对象）有几行的（对象不同、载体状态不同）按出现
	// 次序一对一对。
	mismatches := 0
	used := map[string]map[int]bool{} // （技能, 等级）→ 回读行里已对上的下标
	for _, row := range rows {
		if row.Kind == "*" { // 标记行不进取行面（只挡回落）
			continue
		}
		slot := fmt.Sprintf("%s|%d", row.Skill, row.Level)
		merged := cat.All(row.Skill, max(row.Level, 1))
		if used[slot] == nil {
			used[slot] = map[int]bool{}
		}
		at := -1
		for i, e := range merged {
			if !used[slot][i] && e.Level == row.Level && e.Kind == row.Kind && e.Beat == row.Beat && e.Target == row.Target {
				at = i
				break
			}
		}
		if at < 0 {
			if mismatches++; mismatches <= 8 {
				v.Failures = append(v.Failures, fmt.Sprintf("行 %s L%d %s 回读缺席", row.Skill, row.Level, row.Kind))
			}
			continue
		}
		used[slot][at] = true
		got := merged[at]
		if got.Source != "desc" || got.Enabled != row.Enabled || got.DurMS != row.DurMS || got.Buff != row.Buff || got.Chance != row.Chance {
			if mismatches++; mismatches <= 8 {
				v.Failures = append(v.Failures, fmt.Sprintf("行 %s L%d %s 回读 %q %d/%d/%q/%t != 期望 %d/%d/%q/%t",
					row.Skill, row.Level, row.Kind, got.Source, got.DurMS, got.Chance, got.Buff, got.Enabled,
					row.DurMS, row.Chance, row.Buff, row.Enabled))
			}
		}
	}
	merged, err := tables.Load(root)
	if err != nil {
		v.Failures = append(v.Failures, "并订正表: "+err.Error())
		return v
	}
	_, v.Overrides, _ = merged.Count()
	return v
}

// buffIndex ini/Skill/Buff_New 下全部 buff 的 ConfigID（字典序）。
func buffIndex(data string) ([]string, error) {
	dir := filepath.Join(data, "ini", "Skill", "Buff_New")
	entries, err := res.ReadDir(dir)
	if err != nil {
		return nil, fmt.Errorf("buff 对象行目录缺席 %s: %w", dir, err)
	}
	seen := map[string]bool{}
	for _, entry := range entries {
		if entry.IsDir() || !strings.EqualFold(filepath.Ext(entry.Name()), ".xml") {
			continue
		}
		raw, err := res.ReadFile(filepath.Join(dir, entry.Name()))
		if err != nil {
			continue
		}
		for _, m := range buffIDRe.FindAllStringSubmatch(string(raw), -1) {
			seen[m[1]] = true
		}
	}
	out := make([]string, 0, len(seen))
	for id := range seen {
		out = append(out, id)
	}
	sort.Strings(out)
	return out, nil
}

// gen 一次构建的全部取值面。
type gen struct {
	kinds   *tables.Catalog
	known   map[string]bool // 技能对象行的 ConfigID
	buffIDs []string        // 全部 buff（字典序）
	// propsOf buff 属性行置位的 Cant* 属性；lifeOf buff 生命期（毫秒，0 = 没定）。Run 里
	// 接真实数据根，单测直接喂。
	propsOf  func(string) map[string]bool
	lifeOf   func(string) int
	props    map[string]map[string]bool // controlProps 的缓存
	desc     map[string]map[int]string  // 技能 → 等级（0 = 不分等级）→ 描述原文
	familyOf map[string][]string        // 技能 → 招式族 buff（缓存）
}

// newGen 一次构建的取值面（描述由 parseDescriptions 读入）。
func newGen(kinds *tables.Catalog, known, buffIDs []string) *gen {
	g := &gen{kinds: kinds, known: map[string]bool{}, buffIDs: buffIDs, props: map[string]map[string]bool{},
		desc: map[string]map[int]string{}, familyOf: map[string][]string{}}
	for _, id := range known {
		g.known[id] = true
	}
	return g
}

// parseDescriptions 读招式描述。键 desc_<技能>_<等级>：技能 ID 自己带数字尾的
// （CS_jh_sfj01_1）在技能对象行里查得到，整个当技能、不分等级。
func (g *gen) parseDescriptions(raw []byte) {
	g.desc = map[string]map[int]string{}
	sc := bufio.NewScanner(bytes.NewReader(toUTF8(raw)))
	sc.Buffer(make([]byte, 1<<20), 1<<20)
	for sc.Scan() {
		key, text, ok := strings.Cut(sc.Text(), "=")
		if !ok || !strings.HasPrefix(key, "desc_") {
			continue
		}
		name := strings.TrimPrefix(key, "desc_")
		skill, level := name, 0
		if !g.known[name] {
			if m := descKeyRe.FindStringSubmatch(name); m != nil {
				skill = m[1]
				level, _ = strconv.Atoi(m[2])
			}
		}
		if g.desc[skill] == nil {
			g.desc[skill] = map[int]string{}
		}
		g.desc[skill][level] = text
	}
}

type buildStats struct {
	why              map[string]int
	skills           int // 带命中控制入表的技能数
	family, fallback int // 载体是招式族 buff / 种类兜底 buff 的行数
	// lookup 找招式族 buff 的落点（审计用）：没有族内 buff / 族内 buff 的属性行带了
	// 种类之外的位 / 盖得不够 / 用上了。
	lookup map[string]int
}

// build 全部技能 → 产物行（技能字典序、等级升序）。
func (g *gen) build(m *skilldesc.Matcher) ([]tables.Effect, buildStats) {
	stats := buildStats{why: map[string]int{}, lookup: map[string]int{}}
	skills := make([]string, 0, len(g.desc))
	for skill := range g.desc {
		skills = append(skills, skill)
	}
	sort.Strings(skills)
	var out []tables.Effect
	for _, skill := range skills {
		levels := make([]int, 0, len(g.desc[skill]))
		for level := range g.desc[skill] {
			levels = append(levels, level)
		}
		sort.Ints(levels)
		perLevel := map[int][]tables.Effect{}
		withRows := false
		for _, level := range levels {
			// 判语分布按技能计（各等级描述多半相同，逐级数会虚高）：只记首等级。
			rows := g.rows(skill, m.Parse(g.desc[skill][level]), &stats, level == levels[0])
			perLevel[level] = rows
			withRows = withRows || len(rows) > 0
		}
		if !withRows {
			continue
		}
		stats.skills++
		switch {
		case len(levels) == 1 && levels[0] == 0:
			out = append(out, perLevel[0]...) // 不分等级的描述
		case sameRows(perLevel, levels):
			for _, row := range perLevel[levels[0]] {
				row.Level = 0
				out = append(out, row)
			}
		default:
			// 逐级落行；没有效果的等级落一行标记，挡住向低等级回落。
			for level := 1; level <= levels[len(levels)-1]; level++ {
				rows := perLevel[level]
				if len(rows) == 0 {
					out = append(out, tables.Effect{Skill: skill, Level: level, Kind: "*", Source: "desc"})
					continue
				}
				for _, row := range rows {
					row.Level = level
					out = append(out, row)
				}
			}
		}
	}
	return out, stats
}

// sameRows 各等级的行（不看等级与依据原文）是否都一样。
func sameRows(perLevel map[int][]tables.Effect, levels []int) bool {
	first := perLevel[levels[0]]
	for _, level := range levels[1:] {
		rows := perLevel[level]
		if len(rows) != len(first) {
			return false
		}
		for i := range rows {
			a, b := rows[i], first[i]
			a.Level, b.Level, a.Clause, b.Clause = 0, 0, "", ""
			if !reflect.DeepEqual(a, b) { // Effect 带切片，不能直接比
				return false
			}
		}
	}
	return true
}

// rows 一招一个等级的描述 → 产物行。只有命中效果入表：无条件的开着；带条件、几率
// 没给数值的关着写明原因。其余判语只记进统计（全量明细在审计表）。
func (g *gen) rows(skill string, effects []skilldesc.Effect, stats *buildStats, tally bool) []tables.Effect {
	var out []tables.Effect
	for _, e := range effects {
		why := e.Why
		if i := strings.IndexByte(why, ':'); i >= 0 {
			why = why[:i]
		}
		kind, known := g.kinds.Kind(e.Kind)
		if !known || !kind.Enabled {
			continue
		}
		if tally { // 判语分布按技能计：只记首等级
			stats.why[whyOrOK(why)]++
		}
		if why != "" && why != "cond" && why != "chance" {
			continue
		}
		row := tables.Effect{Skill: skill, Kind: e.Kind, Enabled: why == "", DelayMS: e.DelayMS, Chance: max(e.Chance, 0),
			Target: e.Target, Beat: e.Beat, Unparried: e.Unparried, IgnoreParry: e.IgnoreParry,
			Word: e.Word, Clause: e.Clause, Source: "desc"}
		switch why {
		case "cond":
			row.Cond = "带条件：" + strings.TrimPrefix(e.Why, "cond:")
		case "chance":
			row.Cond = "几率没给数值"
		}
		// 时长：真 buff 自带的生命期 → 描述写的秒数 → 种类缺省（超上限截）。
		life := 0
		carrier, outcome := g.carrier(skill, kind)
		stats.lookup[outcome]++
		if carrier != "" {
			row.Buff, life = carrier, g.buffLife(carrier)
			stats.family++
		} else {
			stats.fallback++
		}
		row.DurMS = kind.Duration(e.DurMS, e.Brief)
		if life > 0 {
			if kind.MaxMS > 0 {
				life = min(life, kind.MaxMS)
			}
			row.DurMS = life
		}
		// 位移的种类（击退 / 击飞 / 拉近）：描述写了「击退目标3米」的按它覆写距离，没写用种类缺省。
		if kind.Move.Kind != "" && e.Dist > 0 {
			row.Move.Dist = e.Dist
		}
		out = append(out, row)
	}
	return out
}

func whyOrOK(why string) string {
	if why == "" {
		return "生效"
	}
	return why
}

// carrier 招式族里给这一种类当载体的 buff（没有返回空串）与这次找法的落点：属性行
// 盖得住这一种类（盖住的比例不低于 coverageMin；种类只有三个以内属性位时要全盖）、
// 带的都在这一种类的属性位之内。同族里盖得最多的优先，并列取名字短的。
func (g *gen) carrier(skill string, kind tables.Kind) (string, string) {
	if len(kind.Props) == 0 {
		return "", "种类没有属性位"
	}
	family := g.family(skill)
	if len(family) == 0 {
		return "", "没有招式族 buff"
	}
	best, bestRatio := "", 0.0
	inside, covered, full := false, false, false
	for _, id := range family {
		got := g.controlProps(id)
		rowInside, rowCovered := true, 0
		for prop := range got {
			rowInside = rowInside && contains(kind.Props, prop)
		}
		for _, prop := range kind.Props {
			if got[prop] {
				rowCovered++
			}
		}
		ratio := float64(rowCovered) / float64(len(kind.Props))
		inside, covered, full = inside || rowInside, covered || rowCovered > 0, full || (len(kind.Props) <= 3 || ratio >= coverageMin)
		if !rowInside || rowCovered == 0 || ratio < coverageMin && len(kind.Props) > 3 ||
			ratio < bestRatio || (ratio == bestRatio && best != "" && len(best) <= len(id)) {
			continue
		}
		best, bestRatio = id, ratio
	}
	if best != "" {
		return best, "用上招式族 buff"
	}
	switch {
	case !covered:
		return "", "招式族 buff 没有控制属性行"
	case !full:
		return "", "招式族 buff 盖得不够"
	case !inside:
		return "", "招式族 buff 带了种类之外的属性位"
	}
	return "", "招式族 buff 没有控制属性行"
}

// family 招式族 buff 的 ConfigID：buf_<技能>、buf_<去掉 wuji_ / skill_ 的技能名>，及其
// _NN / _hide 这类后缀变体（前缀之后必须是结尾或下划线，buf_x 不认 buf_xy）。
func (g *gen) family(skill string) []string {
	if ids, ok := g.familyOf[skill]; ok {
		return ids
	}
	g.familyOf[skill] = nil
	ids := g.familyScan(skill)
	g.familyOf[skill] = ids
	return ids
}

func (g *gen) familyScan(skill string) []string {
	bases := []string{skill}
	for _, prefix := range []string{"wuji_", "skill_"} {
		if trimmed := strings.TrimPrefix(skill, prefix); trimmed != skill {
			bases = append(bases, trimmed)
		}
	}
	var out []string
	for _, base := range bases {
		prefix := "buf_" + base
		for _, id := range g.buffIDs {
			if strings.HasPrefix(id, prefix) && (len(id) == len(prefix) || id[len(prefix)] == '_') {
				out = append(out, id)
			}
		}
	}
	return out
}

// controlProps buff 两层属性包里置位的 Cant* 属性。
func (g *gen) controlProps(id string) map[string]bool {
	if props, ok := g.props[id]; ok {
		return props
	}
	props := g.propsOf(id)
	if props == nil {
		props = map[string]bool{}
	}
	g.props[id] = props
	return props
}

// buffControlProps buff 两层属性包（定义层 + 等级层）里置位的 Cant* 属性。
func buffControlProps(buffs *buffdata.Catalog, packs *modifypack.Set, id string) map[string]bool {
	props := map[string]bool{}
	def, lvl, ok := buffs.Packs(id, 1)
	if !ok {
		return props
	}
	seen := map[string]bool{}
	for _, group := range [2][]string{def, lvl} {
		for _, pid := range group {
			if pid == "" || seen[pid] {
				continue
			}
			seen[pid] = true
			pack, found := packs.Prop(pid)
			if !found {
				continue
			}
			for _, row := range pack.Rows {
				if strings.HasPrefix(row.Prop, "Cant") && row.Value > 0 {
					props[row.Prop] = true
				}
			}
		}
	}
	return props
}

func (g *gen) buffLife(id string) int { return g.lifeOf(id) }

// audit 全量解析结果（含不入表的判语）→ TSV，技能字典序、等级升序。
func (g *gen) audit(m *skilldesc.Matcher) []byte {
	skills := make([]string, 0, len(g.desc))
	for skill := range g.desc {
		skills = append(skills, skill)
	}
	sort.Strings(skills)
	var sb strings.Builder
	sb.WriteString("skill\tlevel\tkind\tword\twhy\tdur_ms\tchance\ttarget\tbeat\tstate\tunparried\tignore_parry\tbuff\tclause\n")
	for _, skill := range skills {
		levels := make([]int, 0, len(g.desc[skill]))
		for level := range g.desc[skill] {
			levels = append(levels, level)
		}
		sort.Ints(levels)
		for _, level := range levels {
			for _, e := range m.Parse(g.desc[skill][level]) {
				buff := ""
				if kind, ok := g.kinds.Kind(e.Kind); ok {
					buff, _ = g.carrier(skill, kind)
				}
				fmt.Fprintf(&sb, "%s\t%d\t%s\t%s\t%s\t%d\t%d\t%s\t%s\t%s\t%t\t%t\t%s\t%s\n", skill, level, e.Kind, e.Word,
					whyOrOK(e.Why), e.DurMS, e.Chance, e.Target, e.Beat, e.State, e.Unparried, e.IgnoreParry,
					buff, oneLine(e.Clause))
			}
		}
	}
	return []byte(sb.String())
}

func render(rows []tables.Effect) []byte {
	var sb strings.Builder
	sb.WriteString(xmlHeader())
	sb.WriteString("<!--命中控制效果（tools/datagen hiteffect 的产物：按招式描述解析，勿手改；订正写 HitEffect_Override.xml）。\n")
	sb.WriteString("    ID Level   技能与等级（0 = 全部等级）\n")
	sb.WriteString("    Kind       控制种类（ControlKind.xml）；Kind=\"*\" Enabled=\"0\" = 这一等级没有效果（挡住向低等级回落）\n")
	sb.WriteString("    Enabled    1 生效 / 0 关着（Cond 写原因）\n")
	sb.WriteString("    DurMS      受控时长（毫秒）；DelayMS 延迟；Chance 几率（百分比，缺省 100）\n")
	sb.WriteString("    Target     victim 受击者（缺省）/ attacker 出招的人；Beat 空 = 缺省拍 / all 每击 / last 最后一击 / 数字 = 第几击\n")
	sb.WriteString("    Unparried  只对没招架住的生效；IgnoreParry 招架中也生效\n")
	sb.WriteString("    Dist       位移距离（米）：描述写了「击退 / 击飞 N 米」「牵引至周围 N 米区域内」的才有，\n")
	sb.WriteString("               「周围 / 范围内 / 内 N 米」是作用范围、不算；其余位移参数取种类缺省；拉近恒按「停在离攻击者这么远」算\n")
	sb.WriteString("    Buff       载体 buff（空 = 种类兜底）；Word Clause 依据原文\n-->\n")
	sb.WriteString("<Object>\n")
	for _, e := range rows {
		if e.Kind == "*" {
			fmt.Fprintf(&sb, "\t<Property ID=%q Level=\"%d\" Kind=\"*\" Enabled=\"0\" Source=\"desc\"/>\n", e.Skill, e.Level)
			continue
		}
		enabled := "0"
		if e.Enabled {
			enabled = "1"
		}
		fmt.Fprintf(&sb, "\t<Property ID=%q Level=\"%d\" Kind=%q Enabled=\"%s\" DurMS=\"%d\"", e.Skill, e.Level, e.Kind, enabled, e.DurMS)
		if e.DelayMS != 0 {
			fmt.Fprintf(&sb, " DelayMS=\"%d\"", e.DelayMS)
		}
		if e.Chance != 100 {
			fmt.Fprintf(&sb, " Chance=\"%d\"", e.Chance)
		}
		if e.Target != skilldesc.TargetVictim {
			fmt.Fprintf(&sb, " Target=%q", e.Target)
		}
		if e.Beat != "" {
			fmt.Fprintf(&sb, " Beat=%q", e.Beat)
		}
		if e.Unparried {
			sb.WriteString(` Unparried="1"`)
		}
		if e.IgnoreParry {
			sb.WriteString(` IgnoreParry="1"`)
		}
		if e.Move.Dist != 0 {
			fmt.Fprintf(&sb, ` Dist="%g"`, e.Move.Dist)
		}
		if e.Buff != "" {
			sb.WriteString(` Buff="` + escape(e.Buff) + `"`)
		}
		if e.Cond != "" {
			sb.WriteString(` Cond="` + escape(e.Cond) + `"`)
		}
		sb.WriteString(` Source="` + e.Source + `" Word="` + escape(e.Word) + `" Clause="` + escape(e.Clause) + `"/>` + "\n")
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

func contains(list []string, want string) bool {
	for _, item := range list {
		if item == want {
			return true
		}
	}
	return false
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
