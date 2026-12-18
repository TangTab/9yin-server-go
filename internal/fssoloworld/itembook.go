package fssoloworld

// itembook.go msg31 内功书学习（2433 线 item_skill_book.go useSkillBook 的
// case "neigong" 同源）：学习包目标落在内功目录（neigong.ini QName）时——
//
//	未学      → 建书：1 层、修炼上限＝书的生效上限（varprop 档行随
//	            refreshNeiGongBooks 重取）；
//	已学      → 书把上限抬得更高才抬修炼上限，否则无生效目标。
//
// 生效上限与页序 / 篇序（bookorder.go，内功 / 武学共用 bookTargetCap）：页
// （SkillPage，及 ItemType 2017 的书页）每页 +1 层、须按序；篇（SkillBook）写了
// 条件号而条件表缺节的按档位兜底，完全没写条件的不限顺序；声明不了上限的书
// 学会 1 层（2433 线同口径）。
//
// 门槛：书行 UseCondition → rule/condition.ini Type 3 Container（Para1=目标、
// Para2=MaxLevel、min/max=修炼上限区间；内功 NeiGongContainer 取书行 MaxLevel、
// 武学 SkillContainer 取技能行 MaxLevel）——「逐页 / 逐篇解锁」的官方编码（第
// 13 篇 min=64＝先用前序篇章把上限抬到 64）。官方门槛行在表里时顺序以它为准；
// 写了条件号但表里缺这一节的按 bookTiered 兜底；门派（Type 1）/九阴志时代
// （Type 19）等本链判不了的类型放行（本服未接门派与时代系统）。门槛不过 →
// 不读条、不扣件、零应答（m1 文案按文本表键查，这类条件的 desc 键客户端
// 没有，发不出可见提示）。
//
// 传承心法（SkillScroll 的 AddLevel 直升层）未接：按 AddMaxLevel 只抬上限。
//
// 帧序（官服建号-04 再战江湖学坐忘功 #455..#459 同形，去掉引导专用的
// m371）：View43 追加行 → m141 [内功,"NeiGong"] → m1 [2,"9491",内功] → 九阴志
// 来历行 → m98 [860]（2026-12-01 初始账号登陆-任务-入门3 #8263..#8268；wuxuenote.go）；抬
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
	"github.com/lizhanyin/9yin-server-go/internal/rule"
)

const (
	// bookItemType View43 书行 ItemType（neigong.ini ItemType；建号书行同值）。
	bookItemType = 1002
)

var (
	// bookBasePower / bookNaturalTotalBase 新书的内力与首层修炼度基线（2433
	// 线 learnOrRaiseBook 同值；Total 优先取 wuxuelevelinfo 曲线，缺行才回落）。
	bookBasePower        = rule.Int("Faculty", "BookBasePower", "Value", 120, "新书的内力基线")
	bookNaturalTotalBase = rule.Int("Faculty", "BookNaturalTotalBase", "Value", 700, "新书首层修炼度基线（曲线缺行时回落）")
)

// bookLearn 内功书的一个生效目标（预检产物）。
type bookLearn struct {
	configID string
	cap      int  // 本次落定的修炼上限
	raised   bool // false=新学（View43 追加行）；true=已学抬上限（行级增量）
}

// bookTargetCap 学书目标的生效上限与顺序预检（内功 / 招式共用）：
//
//	门槛（bookGateCheck）→ 声明上限夹到目录满层 full（>0 才夹）→ 页序 / 篇序
//	（bookorder.go allows；整本摇值书只管新学）。
//
// ok=false：门槛不过（deny＝文案键，可空）、顺序不对或不抬上限。顺序只在声明了
// 上限时判；声明不了（返回 cap=0）交调用方按旧口径处置。
func (s *Server) bookTargetCap(pl *Player, def *itemdata.Definition, target string, full, current int) (cap int, deny string, ok bool) {
	if pass, desc := s.bookGateCheck(pl, def, target); !pass {
		return 0, desc, false
	}
	order := s.bookOrderOf()
	declared, rolled := order.declaredCap(def)
	cap = declared
	if full > 0 && cap > full {
		cap = full
	}
	if cap <= 0 {
		return 0, "", true
	}
	if rolled {
		if current > 0 {
			s.trace("item use: %s（%s）整本摇值书只管新学，%s 已学（上限 %d）client=%d", def.ID(), def.Script(), target, current, pl.Conn1)
			return 0, "", false
		}
		s.trace("item use: %s（%s）摇值上限 %d（%s）client=%d", def.ID(), def.Script(), cap, target, pl.Conn1)
		return cap, "", true
	}
	// 不生效的原因分三种落 trace（拒收对客户端都是零应答——官服没有这类应答的样本）：
	// 书上限不高于当前上限 / 页跳页 / 篇没到上一篇档。目标是学习包定的，不是玩家正开着的
	// 招式——真机排障先看这一行的目标与两个上限。
	if reason := order.reject(target, isSkillPageItem(def), s.bookTiered(def), declared, cap, current); reason != "" {
		s.trace("item use: %s（%s）对 %s %s client=%d", def.ID(), def.Script(), target, reason, pl.Conn1)
		return 0, "", false
	}
	return cap, "", true
}

// planBookLearn 内功书目标预检：门槛 → 上限 → 页序 / 篇序 → 新学或抬上限。上限
// 夹到目录满层（varprop 档区间行数：新书与抬上限同口径，2433 线 neigongCap）。
// 已至上限 / 不按序 / 声明不了上限的已学书都无从生效 → false。
func (s *Server) planBookLearn(pl *Player, def *itemdata.Definition, id string) (bookLearn, bool) {
	st := &pl.roleState
	full := 0
	if catalog := s.neiGongCatalogOf(); catalog != nil {
		if meta, ok := catalog.BookMetaOf(id); ok {
			full = int(catalog.MaxLevelOf(meta.StaticData))
		}
	}
	var current int
	raised := false
	if book := equipBookOf(st, id); book != nil {
		current, raised = book.MaxLevel, true
	}
	cap, _, ok := s.bookTargetCap(pl, def, id, full, current)
	if !ok {
		return bookLearn{}, false
	}
	if cap <= 0 {
		if raised {
			return bookLearn{}, false // 声明不了上限：已学无生效目标
		}
		cap = 1 // 书行没写上限：学会 1 层（2433 线同口径）
	}
	return bookLearn{configID: id, cap: cap, raised: raised}, true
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
	s.neiGongLearnNotice(pl, learn.configID, b)
	s.trace("item use: 学会内功 %s（L1/%d）client=%d", learn.configID, learn.cap, pl.Conn1)
}

// neiGongLearnNotice 学会一本新书的提示帧 m141 [书,"NeiGong"] → m1 [2,"9491",书] 与九阴志
// 来历行 → m98 860（官服学内功书 #8266..#8268 同位；wuxuenote.go）：学书与 gm neigong
// learn 共用，帧并入 b（排在新书行帧之后）。
func (s *Server) neiGongLearnNotice(pl *Player, configID string, b *frameBuilder) {
	b.custom(141, entergen.CustomString(configID), entergen.CustomString("NeiGong"))
	b.custom(1, entergen.CustomInt(2), entergen.CustomString(tipsLearnedSkill), entergen.CustomString(configID))
	s.noteWuxueLearned(pl, wuxueNoteNeiGong, configID, b)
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
	gateOther           = 0 // 条件表有这一节、但不是本链能判的类型（门派 / 帮会 / 时代…）：放行
	gateCap             = 1 // Type 3 Container：目标修炼上限区间（内功 NeiGongContainer / 武学 SkillContainer）
	gateLearnedQingGong = 2 // Type 4 QingGongRec：须已学会某轻功类别
)

// bookContainerNames 上限类门槛的容器名：内功书行 / 武学技能行 / 轻功实例的 MaxLevel
// （轻功页书「通天步法02…05」的官方顺序编码：QingGongContainer min=max=N-1）。阵法
// （ZhenFaContainer，Para2=Level）的容器未接，不收。
var bookContainerNames = map[string]bool{"NeiGongContainer": true, "SkillContainer": true, "QingGongContainer": true}

// bookGate 一条书门槛：
//   - gateCap 修炼上限（Type 3 Container：Para1=目标 ConfigID、Para2=MaxLevel、
//     min/max=上限区间；Not=1 取反）；
//   - gateLearnedQingGong 轻功记录（Type 4 QingGongRec：Para2=须已学会的轻功
//     类别；官服建号-05-轻功2.pcapng +219.266：没学 qinggong_4 时用
//     book_qinggong_5 → 单帧 m1[1,"desc_condition_6422"]，不读条不扣件）；
//   - gateOther 本链判不了的类型：只表示「这本书有官方门槛行」。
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
// 没有 condition.ini，或这一节不在表里 → 门槛放行；写了条件号的由 bookTiered
// 转页序 / 篇序兜底。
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

// parseBookGates condition.ini → 门槛表：Type 3 Container 且 Para2=MaxLevel（上限
// 区间）、Type 4 QingGongRec（须已学会某轻功类别）；其余在表里的节记 gateOther
// （放行，但这本书算有官方门槛行）。表里没有的条件号查不到。
func parseBookGates(raw []byte) map[string]bookGate {
	gates := map[string]bookGate{}
	id := ""
	var row condRow
	flush := func() {
		if id == "" {
			return
		}
		switch {
		case row.typ == "3" && bookContainerNames[strings.TrimSpace(row.name)] && strings.EqualFold(row.para2, "MaxLevel"):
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
		default:
			gates[id] = bookGate{kind: gateOther}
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
//   - Type 3 修炼上限区间（2433 线 checkSkillBookGate 的 Type 3 面）：目标当前
//     修炼上限须落在 [min, max]（缺 max 不设上界；未学＝0）。目标按 Para1 取
//     （缺省取本次的目标）：内功＝书行 MaxLevel，招式＝技能行 MaxLevel。不过时
//     调用方沿用零应答——官服书不过这类门槛的应答没有样本。
//   - Type 4 轻功记录：须已学会 Para2 的轻功类别。官服不过时回单帧
//     m1[1, Desc]（建号-05-轻功2.pcapng +219.266）。
//
// 无条件号 / 条件表缺席或缺这一节 / 其它类型 → 放行。
func (s *Server) bookGateCheck(pl *Player, def *itemdata.Definition, target string) (bool, string) {
	cond := bookCondOf(def)
	if cond <= 0 {
		return true, ""
	}
	gate, ok := bookGateOf(cond)
	if !ok || gate.kind == gateOther {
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
	cap := s.containerCapOf(&pl.roleState, gate.target)
	if gate.allows(cap) {
		return true, ""
	}
	upper := "不设上界"
	if gate.hasMax {
		upper = strconv.Itoa(gate.max)
	}
	s.trace("item use: %s 门槛 %d 未满足：修炼上限需在 [%d, %s]，当前 %d client=%d",
		gate.target, cond, gate.min, upper, cap, pl.Conn1)
	return false, ""
}

// bookTiered 这本书要不要按档位兜底（bookorder.go allows 的 tiered）：写了条件号
// （物品行 UseCondition 或学习包行 ConditionID）但 condition.ini 里没有这一节——
// 设计上有限制、数据缺（部署根非页书 571 行：高阶篇 42、梵心降魔 6/7 一类
// 380…）。官方门槛行在表里的以它为准；完全没写条件的书官方不限顺序（入门篇、
// 奇遇 / 活动手卷 / notfc 一类 1,400 余行），不套篇序——入门篇是首学书，未学
// 必须能用。
func (s *Server) bookTiered(def *itemdata.Definition) bool {
	cond := bookCondOf(def)
	if cond <= 0 {
		return false
	}
	_, present := bookGateOf(cond)
	return !present
}

// bookCondOf 书的条件号：物品行 UseCondition，没有再取学习包行 ConditionID。
func bookCondOf(def *itemdata.Definition) int {
	if cond := def.Int("UseCondition"); cond > 0 {
		return cond
	}
	return def.LearnCondition()
}

// containerCapOf 目标当前的修炼上限（Container 门槛的判定值）：内功取书行 MaxLevel，
// 招式取技能行 MaxLevel，轻功实例取存档上限（没记＝目录静态满层；未学 0）。
func (s *Server) containerCapOf(st *rolestate.RoleState, configID string) int {
	if book := equipBookOf(st, configID); book != nil {
		return book.MaxLevel
	}
	for i := range st.Skills {
		if st.Skills[i].ConfigID == configID {
			return st.Skills[i].MaxLevel
		}
	}
	if qgLearned(st, configID) {
		return int(qingGongMaxOf(st, configID))
	}
	return 0
}
