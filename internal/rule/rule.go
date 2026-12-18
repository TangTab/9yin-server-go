// Package rule 规则表：把服务端写死的玩法参数（速度 / 距离 / 时长 / 冷却 / 上限 / 系数）
// 提到数据根 ini/rule/*.xml——官服同格式（<Object><Property ID=".." ..="/>），落位沿用
// 官服文件名（角色速度 RoleSpeed.xml、战斗 FightAttribute.xml、PK pk.xml、聊天 chat.xml、
// 邮件 post.xml），官服没有的按系统另起文件。
//
// 取值口是包级变量初始化里的一次调用：
//
//	var corpseKeep = rule.Duration("Npc", "CorpseKeep", "MS", 5*time.Second, "尸体停留")
//	var runSpeed = rule.Float32("RoleSpeed", "RunSpeed", "Value", 3.9, "跑步速度")
//
// def 是接线时写死的那个值：表缺席 / 缺行 / 缺列 / 坏值都回 def，所以接上规则表本身不改变
// 行为，表里写了才生效。文件名、ID、列名都不分大小写；时间在表里写毫秒；值后面可以跟
// `//` 注释（黑金表的写法）。数据根定位同 npcfeed.ResolveRoot 的候选序（NINEYIN_DATA_ROOT →
// 部署 Res → 仓内 testdata），取第一个带 ini/rule 的；进程内只装一次，不热重载。
//
// go test 编出的二进制不读候选序里的表（显式给了 NINEYIN_DATA_ROOT 的照读）：表里的取值是
// 给人调的，测试固定走代码缺省——改表不会让测试变红。
//
// 每次取值都登记进注册表：Audit 拿注册表跟表对账（代码要的键表里没有、表里的坏值、生成的
// 文件里多出来的键、表值与代码缺省不同的键），tools/rulegen 按注册表把缺的键补进 XML。
package rule

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/config"
	"github.com/lizhanyin/9yin-server-go/internal/mpq/res"
)

// GeneratedMark 生成的规则文件头注释里带的记号：带记号的文件与代码登记一一对应（Audit 报
// 多出来的键），没带的是官服原档（只认代码点名要的键）。
const GeneratedMark = "tools/rulegen"

// 类型（Entry.Kind）。
const (
	kindFloat    = "Float"
	kindFloat32  = "Float32"
	kindInt      = "Int"
	kindInt32    = "Int32"
	kindDuration = "Duration"
	kindFloats   = "Floats"
)

// Entry 一个规则键：代码怎么登记的、表里怎么答的。
type Entry struct {
	File, ID, Attr string // 代码里的写法（原样大小写）
	Kind           string
	Default        any // 代码缺省
	Value          any // 生效值
	Desc           string
	Found          bool   // 表里有这一格
	Bad            string // 表里的值解不动时的原文（空＝没坏）
}

// Key "File.xml: ID.Attr"（展示用）。
func (e Entry) Key() string { return e.File + ".xml: " + e.ID + "." + e.Attr }

// Report Audit 的对账结果。
type Report struct {
	Root     string   // 生效的 ini/rule 目录；空＝哪都没有规则表，全走缺省
	Files    []string // 读到的文件（相对 ini/rule）
	Entries  int      // 代码登记的键数
	Resolved int      // 取自表的键数
	Missing  []Entry  // 表里没有 → 走缺省
	Bad      []Entry  // 表里的值解不动 → 走缺省（Bad 是原文）
	Diff     []Entry  // 表值≠代码缺省：有意调过的，或接到了别处的旧表
	Stale    []string // 生成的文件里有、代码没登记的键（"Npc.xml: CorpseKeep.MS"）
	Broken   []string // 读不了 / 解不动 / 同名的文件
}

// Clean 对账干净（Diff 不算不干净：调过取值是正当的）。
func (r Report) Clean() bool { return len(r.Missing) == 0 && len(r.Bad) == 0 && len(r.Stale) == 0 }

// Summary 一行的头。
func (r Report) Summary() string {
	if r.Root == "" {
		return "规则表：没找到 ini/rule，全部走代码缺省（代码登记 " + strconv.Itoa(r.Entries) + " 个键）"
	}
	return "规则表 " + r.Root + "：" + strconv.Itoa(len(r.Files)) + " 个文件，代码登记 " +
		strconv.Itoa(r.Entries) + " 个键，取自表 " + strconv.Itoa(r.Resolved) + "，缺 " +
		strconv.Itoa(len(r.Missing)) + "，坏 " + strconv.Itoa(len(r.Bad)) + "，多余 " + strconv.Itoa(len(r.Stale)) +
		"，异于缺省 " + strconv.Itoa(len(r.Diff))
}

// Lines 对账结果逐行：头一行 Summary，之后每个问题一行（启动日志 / tools/rulegen 共用）。
func (r Report) Lines() []string {
	out := []string{r.Summary()}
	for _, b := range r.Broken {
		out = append(out, "  [解不动] "+b)
	}
	for _, k := range r.Stale {
		out = append(out, "  [多余] "+k)
	}
	for _, e := range r.Bad {
		out = append(out, fmt.Sprintf("  [坏值] %s = %q（走缺省 %s）", e.Key(), e.Bad, FormatValue(e.Kind, e.Default)))
	}
	for _, e := range r.Missing {
		out = append(out, fmt.Sprintf("  [缺] %s = %s %s", e.Key(), FormatValue(e.Kind, e.Default), e.Desc))
	}
	for _, e := range r.Diff {
		out = append(out, fmt.Sprintf("  [异于缺省] %s = %s（代码缺省 %s）", e.Key(), FormatValue(e.Kind, e.Value), FormatValue(e.Kind, e.Default)))
	}
	return out
}

type fileTable struct {
	path      string                       // 相对 ini/rule
	generated bool                         // 带 GeneratedMark
	rows      map[string]map[string]string // 小写 ID → 小写列 → 原文
}

type state struct {
	root   string
	files  []string // 已读文件的相对路径（WalkDir 序）
	table  map[string]*fileTable
	broken []string
}

var (
	loadOnce sync.Once
	st       state
	regMu    sync.Mutex
	registry []*Entry
	byKey    = map[string]*Entry{}
)

// Float 取小数；表缺席 / 缺行 / 缺列 / 坏值回 def。
func Float(file, id, attr string, def float64, desc string) float64 {
	return register(kindFloat, file, id, attr, def, desc).Value.(float64)
}

// Float32 同 Float，单精度（帧里的 f32 属性用，免得调用处再转）。
func Float32(file, id, attr string, def float32, desc string) float32 {
	return register(kindFloat32, file, id, attr, def, desc).Value.(float32)
}

// Int 取整数。
func Int(file, id, attr string, def int, desc string) int {
	return register(kindInt, file, id, attr, def, desc).Value.(int)
}

// Int32 取 int32。
func Int32(file, id, attr string, def int32, desc string) int32 {
	return register(kindInt32, file, id, attr, def, desc).Value.(int32)
}

// Duration 取时长：表里写毫秒（可带小数）。
func Duration(file, id, attr string, def time.Duration, desc string) time.Duration {
	return register(kindDuration, file, id, attr, def, desc).Value.(time.Duration)
}

// Floats 取小数列表：表里逗号分隔。结果只读。
func Floats(file, id, attr string, def []float64, desc string) []float64 {
	return register(kindFloats, file, id, attr, def, desc).Value.([]float64)
}

// Entries 代码登记的全部键（登记序）。
func Entries() []Entry {
	loadOnce.Do(load)
	regMu.Lock()
	defer regMu.Unlock()
	out := make([]Entry, 0, len(registry))
	for _, e := range registry {
		out = append(out, *e)
	}
	return out
}

// FormatValue 一个值在表里的写法（规则文件里怎么写这个值）。
func FormatValue(kind string, v any) string {
	switch kind {
	case kindFloat:
		return strconv.FormatFloat(v.(float64), 'f', -1, 64)
	case kindFloat32:
		return strconv.FormatFloat(float64(v.(float32)), 'f', -1, 32)
	case kindInt:
		return strconv.Itoa(v.(int))
	case kindInt32:
		return strconv.FormatInt(int64(v.(int32)), 10)
	case kindDuration:
		return strconv.FormatFloat(float64(v.(time.Duration))/float64(time.Millisecond), 'f', -1, 64)
	case kindFloats:
		parts := make([]string, 0, len(v.([]float64)))
		for _, f := range v.([]float64) {
			parts = append(parts, strconv.FormatFloat(f, 'f', -1, 64))
		}
		return strings.Join(parts, ",")
	}
	return fmt.Sprint(v)
}

// Audit 对账：代码登记的键 ↔ 进程实际装的那份规则表。
func Audit() Report {
	loadOnce.Do(load)
	regMu.Lock()
	defer regMu.Unlock()
	return reconcile(st, registry)
}

// CheckDir 拿注册表对一个具体的 ini/rule 目录对账（仓内表的自检、tools/rulegen 用）——不看
// 进程实际装的是哪一份。目录不在回 Root 为空的报告（全是 Missing）。
func CheckDir(dir string) Report {
	loadOnce.Do(load)
	regMu.Lock()
	defer regMu.Unlock()
	s := state{table: map[string]*fileTable{}}
	if info, err := res.Stat(dir); err == nil && info.IsDir() {
		s = loadState(dir)
	}
	return reconcile(s, registry)
}

// reset 清掉装好的表与注册表（测试缝：换数据根后强制重读）。
func reset() {
	loadOnce = sync.Once{}
	st = state{}
	regMu.Lock()
	registry, byKey = nil, map[string]*Entry{}
	regMu.Unlock()
}

// reconcile 拿注册表对一份表对账：缺 / 坏 / 取自表，外加生成的文件里多出来的键。
func reconcile(s state, entries []*Entry) Report {
	rep := Report{Root: s.root, Files: slices.Clone(s.files), Entries: len(entries), Broken: slices.Clone(s.broken)}
	claimed := map[string]bool{}
	for _, e := range entries {
		claimed[keyOf(e.File, e.ID, e.Attr)] = true
		h := s.lookup(e.Kind, e.File, e.ID, e.Attr, e.Default)
		c := *e // 报告里放副本：对别的目录对账不能动进程里的生效值
		c.Bad = h.bad
		switch {
		case !h.found:
			rep.Missing = append(rep.Missing, c)
		case h.bad != "":
			rep.Bad = append(rep.Bad, c)
		default:
			rep.Resolved++
			if v, d := FormatValue(e.Kind, h.value), FormatValue(e.Kind, e.Default); v != d {
				c.Value = h.value
				rep.Diff = append(rep.Diff, c)
			}
		}
	}
	rep.Stale = staleOf(s, claimed)
	return rep
}

func keyOf(file, id, attr string) string {
	return strings.ToLower(file) + "/" + strings.ToLower(id) + "." + strings.ToLower(attr)
}

func register(kind, file, id, attr string, def any, desc string) *Entry {
	loadOnce.Do(load)
	key := keyOf(file, id, attr)
	regMu.Lock()
	defer regMu.Unlock()
	if e := byKey[key]; e != nil {
		if e.Kind != kind || !sameDefault(kind, e.Default, def) {
			panic("rule: " + key + " 重复登记且类型或缺省不同")
		}
		return e
	}
	e := &Entry{File: file, ID: id, Attr: attr, Kind: kind, Default: def, Value: def, Desc: desc}
	if h := st.lookup(kind, file, id, attr, def); h.found {
		e.Found, e.Value, e.Bad = true, h.value, h.bad
	}
	registry = append(registry, e)
	byKey[key] = e
	return e
}

func sameDefault(kind string, a, b any) bool {
	if kind == kindFloats {
		return slices.Equal(a.([]float64), b.([]float64))
	}
	return a == b
}

// finite 表里的原文 → 有限小数（NaN / Inf 不收）。
func finite(text string) (float64, error) {
	f, err := strconv.ParseFloat(text, 64)
	if err == nil && (math.IsNaN(f) || math.IsInf(f, 0)) {
		err = errors.New("不是有限数")
	}
	return f, err
}

// parse 表里的原文 → 值。Float / Float32 都回 float64、Int / Int32 都回 int64，convert 再收窄。
func parse(kind, raw string) (any, error) {
	text := strings.TrimSpace(raw)
	if i := strings.Index(text, "//"); i >= 0 { // 黑金表把注释写在值后面："300 //攻击和平模式者杀气增加"
		text = strings.TrimSpace(text[:i])
	}
	if text == "" {
		return nil, errors.New("空值")
	}
	switch kind {
	case kindFloat, kindFloat32:
		return finite(text)
	case kindDuration:
		f, err := finite(text)
		if err != nil || math.Abs(f) >= 9.2e12 { // 毫秒；再大会溢出 time.Duration
			return nil, errors.New("不是有限数 / 超出时长范围")
		}
		return time.Duration(f * float64(time.Millisecond)), nil
	case kindFloats:
		var out []float64
		for _, cell := range strings.Split(text, ",") {
			f, err := finite(strings.TrimSpace(cell))
			if err != nil {
				return nil, err
			}
			out = append(out, f)
		}
		return out, nil
	}
	// Int / Int32：也认 "3.0"。
	n, err := strconv.ParseInt(text, 10, 64)
	if err != nil {
		f, ferr := finite(text)
		if ferr != nil || f != math.Trunc(f) || math.Abs(f) > 9.2e18 {
			return nil, errors.New("不是整数")
		}
		n = int64(f)
	}
	if kind == kindInt32 && (n < math.MinInt32 || n > math.MaxInt32) {
		return nil, errors.New("超出 int32 范围")
	}
	return n, nil
}

func convert(kind string, v any) any {
	switch kind {
	case kindFloat32:
		return float32(v.(float64))
	case kindInt:
		return int(v.(int64))
	case kindInt32:
		return int32(v.(int64))
	}
	return v
}

// roots 数据根候选（一律绝对路径——res 读不了带「..」的相对路径）：NINEYIN_DATA_ROOT 设了就
// 只认它；没设按 npcfeed.ResolveRoot 的候选序探（部署 Res → 裸 ini 布局 → 仓内 testdata）。
// go test 编出的二进制（<包>.test / .test.exe）不探候选：表里的取值是给人调的，测试固定走缺省。
func roots() []string {
	if v := strings.TrimSpace(os.Getenv("NINEYIN_DATA_ROOT")); v != "" {
		return []string{v}
	}
	if exe := os.Args[0]; strings.HasSuffix(exe, ".test") || strings.HasSuffix(exe, ".test.exe") {
		return nil
	}
	var out []string
	for _, rel := range []string{"Res", "../Res", "../../Res", ".", "..", "../..", "testdata", "../testdata", "../../testdata"} {
		if abs, err := filepath.Abs(rel); err == nil {
			out = append(out, abs)
		}
	}
	return out
}

// nameOf "Npc.xml" / "Activity/Activity.xml" → 小写文件名（不带扩展名）；目录不参与——官服
// ini/rule 里没有重名文件，同名的话后读到的那个不读。
func nameOf(path string) string {
	base := filepath.Base(path)
	return strings.ToLower(strings.TrimSuffix(base, filepath.Ext(base)))
}

func load() {
	for _, root := range roots() {
		dir := filepath.Join(root, "ini", "rule")
		if info, err := res.Stat(dir); err == nil && info.IsDir() {
			st = loadState(dir)
			return
		}
	}
}

// loadState 读一个 ini/rule 目录下的全部 *.xml（含子目录）。
func loadState(dir string) state {
	s := state{root: dir, table: map[string]*fileTable{}}
	seen := map[string]string{}
	_ = res.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		switch {
		case err != nil:
			s.broken = append(s.broken, path+": "+err.Error())
		case d.IsDir() || !strings.EqualFold(filepath.Ext(path), ".xml"):
		default:
			if rel, err := filepath.Rel(dir, path); err == nil {
				readRuleFile(&s, path, filepath.ToSlash(rel), seen)
			}
		}
		return nil
	})
	return s
}

// staleOf 生成的文件里有、代码没登记的键（"Npc.xml: corpsekeep.ms"）。
func staleOf(s state, claimed map[string]bool) []string {
	var out []string
	for _, path := range s.files {
		ft := s.table[nameOf(path)]
		if ft == nil || !ft.generated {
			continue
		}
		for id, cols := range ft.rows {
			for attr := range cols {
				if !claimed[nameOf(path)+"/"+id+"."+attr] {
					out = append(out, path+": "+id+"."+attr)
				}
			}
		}
	}
	slices.Sort(out)
	return out
}

// hit 这份表对一个键的答复：找到了就是生效值（解不动时 value 仍是缺省、bad 是原文）。
type hit struct {
	found bool
	value any
	bad   string
}

func (s *state) lookup(kind, file, id, attr string, def any) hit {
	h := hit{value: def}
	ft := s.table[strings.ToLower(file)]
	if ft == nil {
		return h
	}
	cols := ft.rows[strings.ToLower(id)]
	if cols == nil {
		return h
	}
	raw, ok := cols[strings.ToLower(attr)]
	if !ok {
		return h
	}
	h.found = true
	if v, err := parse(kind, raw); err == nil {
		h.value = convert(kind, v)
	} else if text := strings.TrimSpace(raw); text != "" {
		h.bad = text
	} else {
		h.bad = "(空)" // Entry.Bad 以空串表示没坏，空值的原文换个别的话说
	}
	return h
}

// readRuleFile 读一个规则文件进表；读不了 / 解不动 / 与别的文件同名的记进 broken。
func readRuleFile(s *state, path, rel string, seen map[string]string) {
	name := nameOf(rel)
	if prev, dup := seen[name]; dup {
		s.broken = append(s.broken, rel+": 与 "+prev+" 同名，不读")
		return
	}
	seen[name] = rel
	raw, err := res.ReadFile(path)
	if err != nil {
		s.broken = append(s.broken, rel+": "+err.Error())
		return
	}
	doc, err := config.ParseObject(raw)
	if err != nil {
		s.broken = append(s.broken, rel+": "+err.Error())
		return
	}
	ft := &fileTable{path: rel, generated: bytes.Contains(raw, []byte(GeneratedMark)),
		rows: map[string]map[string]string{}}
	for _, row := range doc.Rows {
		id := ""
		for k, v := range row {
			if strings.EqualFold(k, "ID") {
				id = strings.ToLower(strings.TrimSpace(v))
			}
		}
		if id == "" {
			continue
		}
		cols := ft.rows[id]
		if cols == nil {
			cols = map[string]string{}
			ft.rows[id] = cols
		}
		for k, v := range row {
			// desc 是给人看的说明列，不是键。
			if k := strings.ToLower(k); k != "id" && k != "desc" {
				cols[k] = v
			}
		}
	}
	s.table[name] = ft
	s.files = append(s.files, rel)
}
