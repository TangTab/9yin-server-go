package fssoloworld

// gmneigong.go 内功的 GM 面（面板「武学与修炼」的「赋予内功」）：
//
//	gm neigong <who> list                              读数：行号（= View43 行）/ 书 / 层 / 上限 /
//	                                                  阴阳太极 / 是不是运行内功
//	gm neigong <who> learn <configID|书名> [层数|max]   赋予一门内功
//
// 书取内功目录（neigongdata.Catalog.Books——面板「内功点数」页、AI 玩家内功下拉的同一份
// 清单；经脉开通心法 ng_jm_* 不算内功、不在内），按 configID（不分大小写）或显示名选，
// 重名的填 configID。层数空 / max＝满层，数字＝学到 min(数字, 满层)。口径同 gm skill
// learn 与 AI 玩家的 neigong= / nglevel=，区别只在落点：机器人是登录前改克隆档、不发帧，
// 这里是已经在线的真人——
//
//	没学的  建书行（层＝要的层、修炼上限＝满层；层需求与内力按逐层升上去的终态，
//	        botBookSetLevel）→ 学会簇（学书 applyBookLearn 同形）：View43 追加行 →
//	        m141 [书,"NeiGong"] → m1 [2,"9491",书] → 九阴志来历行 → m98 860
//	已学的  层没变不动；层变了 → 进度归零、层需求与内力按新层、修炼上限低于新层的抬上来、
//	        档行（五维 Add / 常驻 buff / 档点数）随层重取 → 行级增量（BookUpdateFrame）→
//	        升层那一簇的后半（pushBookLevelUp：怒气上限 / 行档位补充 / 面板族 / 运行书的
//	        常驻 buff 两帧）。降到起常驻 buff 的层以下时旧 buff 摘掉（书行 buff 位推空值、
//	        槽串推空串）；新手保护回来了还站在江湖模式的回和平。
//
// 两条路都跟着内功变化的统一收尾 neiGongChangedEvents（条件 / 经脉开穴 / 内功点数 /
// 实力点数 / 事件）。不发 OnLearnNeiGong（学书才发——gm skill learn 同口径）、不弹升层
// 通知（m1 8006 那一簇是「修炼成功」）；主修炼位就是这本书且在修的先停修（升级即停修）；
// 不改运行内功（学书同口径，换运行内功走客户端内功面板的 215）。只对在线玩家。

import (
	"fmt"
	"net"
	"strconv"
	"strings"

	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/neigongdata"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

// gmNeiGongCommand gm neigong <who> <list | learn <configID|书名> [层数|max]>。
func (s *Server) gmNeiGongCommand(nc net.Conn, pl *Player, who string, fields []string) {
	if len(fields) < 3 {
		fmt.Fprint(nc, ">usage: gm neigong <who> <list | learn <configID|书名> [层数|max]>\r")
		return
	}
	switch fields[2] {
	case "list":
		s.gmNeiGongList(nc, pl, who)
	case "learn":
		if len(fields) < 4 {
			fmt.Fprint(nc, ">usage: gm neigong <who> learn <configID|书名> [层数|max]\r")
			return
		}
		s.gmNeiGongLearn(nc, pl, who, fields[3], fields[4:])
	default:
		fmt.Fprintf(nc, ">gm neigong: unknown sub %q\r", fields[2])
	}
}

// gmNeiGongList 已学内功读数：每书一行 `[行号] configID 名 L层/M上限 阴|阳|太极|- 运行`。
// 行号＝View43 行；老行没记上限（MaxLevel 0）的按目录满层显示、不写回。
func (s *Server) gmNeiGongList(nc net.Conn, pl *Player, who string) {
	st := &pl.roleState
	catalog := s.neiGongCatalogOf()
	fmt.Fprintf(nc, ">gm neigong %s: 已学 %d 门（行号 = View43 行；L=层 M=上限；「运行」= 当前运行内功）\r", who, len(st.NeiGong))
	for i := range st.NeiGong {
		book := &st.NeiGong[i]
		running := ""
		if book.ConfigID != "" && book.ConfigID == st.CurNeiGong {
			running = " 运行"
		}
		fmt.Fprintf(nc, "> [%d] %s L%d/%d %s%s\r", i+1, gmNeiGongLabel(catalog, book.ConfigID),
			book.Level, gmNeiGongCap(catalog, book), ngCampLabel(catalog.WuXingOf(book.ConfigID)), running)
	}
}

// gmNeiGongLabel 读数里一本书的写法：显示名（configID）；目录里没有这一行（或没写名）只写 configID。
func gmNeiGongLabel(catalog *neigongdata.Catalog, configID string) string {
	name := ""
	if meta, ok := catalog.BookMetaOf(configID); ok {
		name = meta.Name
	}
	return gmNamedLabel(name, configID)
}

// gmNeiGongCap 书的修炼上限：存档行记了的就是它；没记的（旧档）按目录满层（档区间行数），
// 目录里也没有 0。
func gmNeiGongCap(catalog *neigongdata.Catalog, book *rolestate.NeiGongBook) int {
	if book.MaxLevel > 0 {
		return book.MaxLevel
	}
	return int(catalog.MaxLevelOf(int32(book.StaticData)))
}

// gmNeiGongResolve learn 的书入参 → 目录行：configID（先原样、再不分大小写）优先，再显示名
// （重名定不了，列出 configID 让调用方填）。
func gmNeiGongResolve(catalog *neigongdata.Catalog, want string) (neigongdata.BookEntry, error) {
	want = strings.TrimSpace(want)
	var hits []neigongdata.BookEntry
	for _, b := range catalog.Books() {
		if b.ConfigID == want || strings.EqualFold(b.ConfigID, want) {
			return b, nil
		}
		if b.Name != "" && b.Name == want {
			hits = append(hits, b)
		}
	}
	switch len(hits) {
	case 0:
		return neigongdata.BookEntry{}, fmt.Errorf("未知内功 %q（gm ngbooks 列全部内功）", want)
	case 1:
		return hits[0], nil
	}
	ids := make([]string, len(hits))
	for i, b := range hits {
		ids[i] = b.ConfigID
	}
	return neigongdata.BookEntry{}, fmt.Errorf("同名内功 %q 有 %d 门（%s），填 configID", want, len(hits), strings.Join(ids, " / "))
}

// gmNeiGongLearn gm neigong <who> learn <configID|书名> [层数|max]。
func (s *Server) gmNeiGongLearn(nc net.Conn, pl *Player, who, want string, rest []string) {
	if want == "" || len(rest) > 1 {
		fmt.Fprint(nc, ">usage: gm neigong <who> learn <configID|书名> [层数|max]\r")
		return
	}
	// 层数空 / max＝0（满层）；数字须 ≥ 1，超出满层的由 gmNeiGongApply 之前夹到满层。
	wanted := 0
	if len(rest) == 1 && !strings.EqualFold(rest[0], "max") {
		n, err := strconv.Atoi(rest[0])
		if err != nil || n < 1 {
			fmt.Fprint(nc, ">gm neigong: 层数须是 ≥ 1 的整数或 max（留空＝满层；超出满层的按满层）\r")
			return
		}
		wanted = n
	}
	catalog := s.neiGongCatalogOf()
	if catalog == nil {
		fmt.Fprint(nc, ">gm neigong: 没有内功目录（数据根缺 share/skill/neigong）\r")
		return
	}
	entry, err := gmNeiGongResolve(catalog, want)
	if err != nil {
		fmt.Fprintf(nc, ">gm neigong: %v\r", err)
		return
	}
	level := int(entry.MaxLevel)
	if wanted > 0 {
		level = min(wanted, level)
	}
	res := s.gmNeiGongApply(pl, entry, level)

	levelText := "满层"
	if wanted > 0 {
		levelText = strconv.Itoa(wanted) + " 层"
		if wanted > level {
			levelText += "，超出按满层"
		}
	}
	head := fmt.Sprintf("gm neigong %s: learn %s", who, gmNamedLabel(entry.Name, entry.ConfigID))
	if !res.learned && res.old == level {
		head += fmt.Sprintf("已是 L%d/M%d", level, res.cap)
	} else {
		verb, change := "新学", fmt.Sprintf("L%d", level)
		if !res.learned {
			verb, change = "改层", fmt.Sprintf("L%d→%d", res.old, level)
		}
		if s.sendRoleSave(pl) {
			head += fmt.Sprintf("%s %s/M%d（%s；已存档）", verb, change, res.cap, levelText)
		} else {
			head += fmt.Sprintf("%s %s/M%d（%s；存档未发：store 未连接）", verb, change, res.cap, levelText)
		}
		s.trace("gm neigong: %s learn %s %s L%d/M%d client=%d", who, entry.ConfigID, verb, level, res.cap, pl.Conn1)
	}
	fmt.Fprintf(nc, ">%s\r", head)
}

// gmNeiGongResult 一次 learn 的落定形态（回执用）。
type gmNeiGongResult struct {
	learned bool // 没学的建了行
	old     int  // 改层前的层（新学 / 已是＝落定的层）
	cap     int  // 落定后的修炼上限
}

// gmNeiGongApply 一门内功落到在线玩家的档上并下发（调用方在事件循环上、不持锁）：书与
// 层数已由调用方解析、夹好。帧序见文件头。
func (s *Server) gmNeiGongApply(pl *Player, entry neigongdata.BookEntry, level int) gmNeiGongResult {
	st := &pl.roleState
	catalog := s.neiGongCatalogOf()
	index := -1
	for i := range st.NeiGong {
		if st.NeiGong[i].ConfigID == entry.ConfigID {
			index = i
			break
		}
	}
	if index < 0 {
		// 行形同学书 applyBookLearn；层相关的（层 / 层需求 / 内力）由 botBookSetLevel 按要的层
		// 一次落成，修炼上限＝目录满层。
		book := rolestate.NeiGongBook{
			ConfigID: entry.ConfigID, ItemType: bookItemType, MaxLevel: int(entry.MaxLevel),
			StaticData: int(entry.StaticData), WuXing: int(catalog.WuXingOf(entry.ConfigID)),
		}
		s.botBookSetLevel(&book, level)
		st.NeiGong = append(st.NeiGong, book)
		// 五维 Add / buff / 档点数随（StaticData, 层）档行重取（学书同口径）。
		refreshNeiGongBooks(catalog, st)
		// 学书簇：View43 追加行 → 提示帧 → 九阴志来历行（applyBookLearn 同形）。
		notice := newFrameBuilder(pl)
		notice.add(entergen.NeiGongRowFrame(len(st.NeiGong)-1, st.NeiGong[len(st.NeiGong)-1]))
		s.neiGongLearnNotice(pl, entry.ConfigID, notice)
		if notice.err != nil {
			s.trace("gm neigong: 学书簇帧编码失败 %s: %v", entry.ConfigID, notice.err)
		}
		s.sendFrames(pl, notice.frames)
		s.neiGongChangedEvents(pl, nil)
		return gmNeiGongResult{learned: true, cap: int(entry.MaxLevel)}
	}

	book := &st.NeiGong[index]
	if book.Level == level {
		return gmNeiGongResult{old: level, cap: gmNeiGongCap(catalog, book)}
	}
	old := book.Level
	// 主修炼位就是这本书且在修：先停修（升级即停修）。帧序照升层拍——状态帧 → 退演武
	// 姿态 → m191 13/23，排在行帧之前；不弹「继续修炼 / 更换武功」窗。
	onFaculty := st.FacultyName == entry.ConfigID
	if onFaculty && st.FacultyState == facultyStateConvert {
		wasAct := st.FacultyStyle == facultyStyleAct
		facultyStop(st)
		s.sendFacultyState(pl)
		if wasAct {
			s.facultyPose(pl, false)
		}
		s.sendFacultyReset(pl)
	}
	prevBuffID, prevBuffLevel := book.BuffID, book.BuffLevel
	s.botBookSetLevel(book, level)
	// 档行随层重取（facultyLevelUp 同口径）。applyVarPropRow 只在档行带 buff 时才写：
	// 降到起常驻 buff 的层以下要先把旧 buff 摘掉，否则书行、槽串还挂着它。
	if row, ok := catalog.VarPropRow(int32(book.StaticData), int32(level)); ok {
		if row.BufferID == "" {
			book.BuffID, book.BuffLevel, book.BuffStaticData = "", 0, 0
		}
		applyVarPropRow(book, row, catalog)
	}
	buffChanged := book.BuffID != prevBuffID || book.BuffLevel != prevBuffLevel
	slot := uint16(index + 1)
	s.sendFacultyBookUpdate(pl, slot)
	s.pushBookLevelUp(pl, slot, buffChanged)
	if st.CurNeiGong == book.ConfigID && buffChanged && book.BuffID == "" {
		// 运行书降到没有常驻 buff 的层：槽串推空串，旧图标随批消失（215 换到没 buff 的书同形）。
		if frame, err := playerPropertyFrame(pl, entergen.NamedProperty("BufferInfo4", entergen.StringValue(""))); err == nil {
			s.sendToClient(pl, frame)
		} else {
			s.trace("gm neigong: BufferInfo4 帧编码失败 client=%d: %v", pl.Conn1, err)
		}
	}
	// 新手保护跟着层走（到门槛脱保护；降回门槛内、又没有别的书达标的回保护）。
	s.syncFreshManProtect(pl)
	// 保护回来了人还站在江湖模式：自己打得了别人、别人打不了他（保护中的目标 8551）——回和平。
	if pl.freshManProtect == 1 && entergen.PKModeOf(st) == pkModeJianghu {
		s.setPKMode(pl, 1, "gm neigong")
	}
	if onFaculty {
		s.sendFacultyProgress(pl) // 进度面按新层重推（CurLevel / CurFillValue / TotalFillValue）
	}
	return gmNeiGongResult{old: old, cap: book.MaxLevel}
}
