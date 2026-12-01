package fssoloworld

// itembook.go msg31 内功书学习（2433 线 item_skill_book.go useSkillBook 的
// case "neigong" 同源）：学习包目标落在内功目录（neigong.ini QName）时——
//
//	未学      → 建书：1 层、修炼上限＝书行 SkillMaxLevel（缺则 AddMaxLevel，
//	            夹到目录满层；varprop 档行随 refreshNeiGongBooks 重取）；
//	已学      → 书的上限更高才抬修炼上限，否则无生效目标。
//
// 门槛：书行 UseCondition → rule/condition.ini Type 3 NeiGongContainer
// （Para1=内功、Para2=MaxLevel、min/max=修炼上限区间）——「逐篇解锁」的官方
// 编码（第 13 篇 min=64＝先用前序篇章把上限抬到 64）。只接这一种；门派
// （Type 1）/九阴志时代（Type 19）等放行（本服未接门派与时代系统）。门槛
// 不过 → 不读条、不扣件、零应答（m1 文案按文本表键查，这两条条件的
// desc 键客户端没有，发不出可见提示）。
//
// 传承心法（SkillScroll 的 AddLevel 直升层）未接：按 AddMaxLevel 只抬上限。
//
// 帧序（官服建号-04 再战江湖学坐忘功 #455..#459 同形，去掉引导专用的
// m371）：View43 追加行 → m141 [内功,"NeiGong"] → m1 [2,"9491",内功]；抬
// 上限走行级增量 0x10（已存在行号裸 0x18 不触发客户端 updateitem，
// entergen.BookUpdateFrame 注）。新书的 varprop 点数会改三才等级/实力点数
// （并可能满足开穴规则）——jingMaiOnNeiGongChanged + syncPowerLevel 在受理
// 时跑，帧并入读条尾段（itemuse.go collectFrames）。五维只有运行内功计入
// （fivedim.neiGongOf），学非运行书不动面板。

import (
	"path/filepath"
	"strconv"
	"strings"
	"sync"

	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/fskit"
	"github.com/lizhanyin/9yin-server-go/internal/itemdata"
	"github.com/lizhanyin/9yin-server-go/internal/mpq/res"
	"github.com/lizhanyin/9yin-server-go/internal/neigongdata"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

const (
	// bookItemType View43 书行 ItemType（neigong.ini ItemType；建号书行同值）。
	bookItemType = 1002
	// bookBasePower / bookNaturalTotalBase 新书的内力与首层修炼度基线（2433
	// 线 learnOrRaiseBook 同值；Total 优先取 wuxuelevelinfo 曲线，缺行才回落）。
	bookBasePower        = 120
	bookNaturalTotalBase = 700
)

// bookLearn 内功书的一个生效目标（预检产物）。
type bookLearn struct {
	configID string
	cap      int  // 本次落定的修炼上限
	raised   bool // false=新学（View43 追加行）；true=已学抬上限（行级增量）
}

// planBookLearn 内功书目标预检：门槛 → 新学或抬上限。已至上限 / 目录不
// 收录 / 书行没写上限都无从生效 → false。
func (s *Server) planBookLearn(pl *Player, def *itemdata.Definition, id string) (bookLearn, bool) {
	st := &pl.roleState
	if !s.bookGatePass(pl, def, id) {
		return bookLearn{}, false
	}
	cap := def.Int("SkillMaxLevel")
	if cap <= 0 {
		cap = def.Int("AddMaxLevel")
	}
	// 上限夹到目录满层（varprop 档区间行数）：新书与抬上限同口径（2433 线
	// neigongCap）。
	if catalog := s.neiGongCatalogOf(); catalog != nil {
		if meta, ok := catalog.BookMetaOf(id); ok {
			if full := int(catalog.MaxLevelOf(meta.StaticData)); full > 0 && cap > full {
				cap = full
			}
		}
	}
	if book := equipBookOf(st, id); book != nil {
		if cap <= book.MaxLevel {
			return bookLearn{}, false // 已至上限
		}
		return bookLearn{configID: id, cap: cap, raised: true}, true
	}
	if cap <= 0 {
		cap = 1 // 书行没写上限：学会 1 层（2433 线同口径）
	}
	return bookLearn{configID: id, cap: cap}, true
}

// applyBookLearn 内功书落账 + 效果帧（帧序见文件头）。
func (s *Server) applyBookLearn(pl *Player, learn bookLearn, b *frameBuilder) {
	st := &pl.roleState
	catalog := s.neiGongCatalogOf()
	if learn.raised {
		for i := range st.NeiGong {
			if st.NeiGong[i].ConfigID != learn.configID {
				continue
			}
			st.NeiGong[i].MaxLevel = learn.cap
			if frame, err := entergen.BookUpdateFrame(uint16(i+1), st.NeiGong[i], bookNeiGongLevel(catalog, &st.NeiGong[i])); err == nil {
				b.frames = append(b.frames, frame)
			} else {
				s.trace("item use: 内功行增量帧编码失败 %s: %v", learn.configID, err)
			}
			s.trace("item use: 内功 %s 修炼上限 → %d client=%d", learn.configID, learn.cap, pl.Conn1)
			return
		}
		return
	}
	book := rolestate.NeiGongBook{
		ConfigID: learn.configID, ItemType: bookItemType, Level: 1, MaxLevel: learn.cap,
		Total: bookNaturalTotalBase, Power: bookBasePower, MaxPower: bookBasePower,
	}
	if catalog != nil {
		if meta, ok := catalog.BookMetaOf(learn.configID); ok {
			book.StaticData = int(meta.StaticData)
		}
		book.WuXing = int(catalog.WuXingOf(learn.configID))
		if total, ok := catalog.LevelTotal(learn.configID, 1); ok {
			book.Total = int(total)
		}
	}
	st.NeiGong = append(st.NeiGong, book)
	// 五维 Add / buff / 档点数随（StaticData, 1）档行重取（再战江湖学坐忘功
	// 同口径）。
	refreshNeiGongBooks(catalog, st)
	row, err := entergen.NeiGongRowFrame(len(st.NeiGong)-1, st.NeiGong[len(st.NeiGong)-1])
	if err != nil {
		s.trace("item use: 内功行帧编码失败 %s: %v", learn.configID, err)
	} else {
		b.frames = append(b.frames, row)
	}
	b.custom(141, entergen.CustomString(learn.configID), entergen.CustomString("NeiGong"))
	b.custom(1, entergen.CustomInt(2), entergen.CustomString(tipsLearnedSkill), entergen.CustomString(learn.configID))
	s.trace("item use: 学会内功 %s（L1/%d）client=%d", learn.configID, learn.cap, pl.Conn1)
}

// bookNeiGongLevel 书当前层的档点数（View43 书行 NeiGongLevel；档缺 0＝省列）。
func bookNeiGongLevel(catalog *neigongdata.Catalog, book *rolestate.NeiGongBook) int32 {
	if row, ok := catalog.VarPropRow(int32(book.StaticData), int32(book.Level)); ok {
		return row.NeiGongLevel
	}
	return 0
}

// ---- 门槛 ----

// 门槛种类（condition.ini 的 Type/Name）。
const (
	gateCap             = 1 // Type 3 NeiGongContainer：内功修炼上限区间
	gateLearnedQingGong = 2 // Type 4 QingGongRec：须已学会某轻功类别
)

// bookGate 一条书门槛：
//   - gateCap 内功修炼上限（Type 3 NeiGongContainer：Para1=内功 ConfigID、
//     Para2=MaxLevel、min/max=上限区间；Not=1 取反）；
//   - gateLearnedQingGong 轻功记录（Type 4 QingGongRec：Para2=须已学会的轻功
//     类别；官服建号-05-轻功2.pcapng +219.266：没学 qinggong_4 时用
//     book_qinggong_5 → 单帧 m1[1,"desc_condition_6422"]，不读条不扣件）。
//
// desc＝条件表 Desc 列的文案键。
type bookGate struct {
	kind    int
	target  string
	min     int
	max     int
	hasMax  bool
	not     bool
	require string
	desc    string
}

// allows 修炼上限 cap 是否落在门槛区间（两端含；缺 max 不设上界；Not 取反）。
func (g bookGate) allows(cap int) bool {
	pass := cap >= g.min && (!g.hasMax || cap <= g.max)
	if g.not {
		pass = !pass
	}
	return pass
}

var (
	bookGateMu     sync.Mutex
	bookGateTried  string
	bookGateLoaded bool
	bookGateCached map[string]bookGate
)

// bookGateOf 书门槛行（按数据根缓存；条件表只读一次）。ok=false：数据根
// 没有 condition.ini，或这条条件不是本链能判的两类 → 放行。
func bookGateOf(cond int) (bookGate, bool) {
	roots := skillDataRoots()
	key := strings.Join(roots, "\x00")
	bookGateMu.Lock()
	defer bookGateMu.Unlock()
	if key != bookGateTried {
		bookGateTried, bookGateLoaded, bookGateCached = key, false, nil
		for _, root := range roots {
			raw, err := res.ReadFile(filepath.Join(root, "share", "rule", "condition.ini"))
			if err != nil {
				continue
			}
			bookGateCached, bookGateLoaded = parseBookGates(raw), true
			break
		}
	}
	gate, ok := bookGateCached[strconv.Itoa(cond)]
	return gate, ok
}

// resetBookGates 清门槛表缓存（测试缝）。
func resetBookGates() {
	bookGateMu.Lock()
	bookGateTried, bookGateLoaded, bookGateCached = "", false, nil
	bookGateMu.Unlock()
}

// condRow condition.ini 一节的原文（Type/Name/Para1/Para2/min/max/Not/Desc）。
type condRow struct{ typ, name, para1, para2, min, max, not, desc string }

// parseBookGates condition.ini → 本链能判的两类门槛：Type 3 NeiGongContainer
// 且 Para2=MaxLevel（内功上限区间）、Type 4 QingGongRec（须已学会某轻功
// 类别）。其余类型不收＝放行。
func parseBookGates(raw []byte) map[string]bookGate {
	gates := map[string]bookGate{}
	id := ""
	var row condRow
	flush := func() {
		if id == "" {
			return
		}
		switch {
		case row.typ == "3" && row.name == "NeiGongContainer" && strings.EqualFold(row.para2, "MaxLevel"):
			gate := bookGate{
				kind: gateCap, target: strings.TrimSpace(row.para1), min: gateInt(row.min),
				hasMax: strings.TrimSpace(row.max) != "", not: strings.TrimSpace(row.not) == "1",
				desc: strings.TrimSpace(row.desc),
			}
			gate.max = gateInt(row.max)
			gates[id] = gate
		case row.typ == "4" && row.name == "QingGongRec":
			gates[id] = bookGate{
				kind: gateLearnedQingGong, require: strings.TrimSpace(row.para2), desc: strings.TrimSpace(row.desc),
			}
		}
	}
	_ = fskit.ParseItems(raw, func(section, key, value string) error {
		if section != id {
			flush()
			id, row = section, condRow{}
		}
		value = strings.TrimSpace(value)
		switch key {
		case "Type":
			row.typ = value
		case "Name":
			row.name = value
		case "Para1":
			row.para1 = value
		case "Para2":
			row.para2 = value
		case "min":
			row.min = value
		case "max":
			row.max = value
		case "Not":
			row.not = value
		case "Desc":
			row.desc = value
		}
		return nil
	})
	flush()
	return gates
}

func gateInt(value string) int {
	n, err := strconv.Atoi(strings.TrimSpace(value))
	if err != nil {
		return 0
	}
	return n
}

// bookGateCheck 书门槛判定：过＝(true, "")；不过＝(false, 条件表 Desc 列的
// 文案键，可空）。条件号先取物品行 UseCondition，没有再取学习包行的
// ConditionID（轻功书的门槛写在那里）。
//
//   - Type 3 内功修炼上限区间（2433 线 checkSkillBookGate 的 Type 3 面）：
//     目标内功的当前修炼上限须落在 [min, max]（缺 max 不设上界；未学＝0）。
//     不过时调用方沿用零应答——官服内功书不过门槛的应答没有样本。
//   - Type 4 轻功记录：须已学会 Para2 的轻功类别。官服不过时回单帧
//     m1[1, Desc]（建号-05-轻功2.pcapng +219.266）。
//
// 无条件号 / 条件表缺席 / 其它类型 → 放行。
func (s *Server) bookGateCheck(pl *Player, def *itemdata.Definition, target string) (bool, string) {
	cond := def.Int("UseCondition")
	if cond <= 0 {
		cond = def.LearnCondition()
	}
	if cond <= 0 {
		return true, ""
	}
	gate, ok := bookGateOf(cond)
	if !ok {
		return true, ""
	}
	if gate.kind == gateLearnedQingGong {
		if qingGongKnown(&pl.roleState, gate.require) {
			return true, ""
		}
		s.trace("item use: %s 门槛 %d 未满足：需先学会轻功 %s client=%d", target, cond, gate.require, pl.Conn1)
		return false, gate.desc
	}
	if gate.target == "" {
		gate.target = target
	}
	cap := 0
	if book := equipBookOf(&pl.roleState, gate.target); book != nil {
		cap = book.MaxLevel
	}
	if gate.allows(cap) {
		return true, ""
	}
	upper := "不设上界"
	if gate.hasMax {
		upper = strconv.Itoa(gate.max)
	}
	s.trace("item use: 内功 %s 门槛 %d 未满足：修炼上限需在 [%d, %s]，当前 %d client=%d",
		gate.target, cond, gate.min, upper, cap, pl.Conn1)
	return false, ""
}

// bookGatePass 门槛是否通过（只要判定的调用方用）。
func (s *Server) bookGatePass(pl *Player, def *itemdata.Definition, target string) bool {
	pass, _ := s.bookGateCheck(pl, def, target)
	return pass
}
