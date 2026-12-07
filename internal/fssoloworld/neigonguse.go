package fssoloworld

// neigonguse.go C2S 215 运行内功切换（2433 线 player_progress.go case 215
// 定版）：校验已学 → 换 st.CurNeiGong → 帧序 MaxSP 专帧（先刷分母）→
// 换书资源重推（钳新上限后的 HPRatio/HP/MP/SP 当前值——高换低=新低值、
// 低换高=旧值，不回满）→ 资源批（CurNeiGong/五行/FacultyName/BufferInfo4
// 动态——旧书 buff 图标随批刷新消失）→ 战斗面板单属性逐帧
//（CombatAttributeValues 同一取值面）→ m169 两值帧挂新书可见 buff（buff
// 栏图标只由 m169 驱动）→ sendRoleSave。取数面 internal/neigongdata
//（客户端设计态 share 树直读）。

import (
	"fmt"
	"net"
	"strconv"
	"strings"
	"sync"

	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/neigongdata"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

var (
	neiGongCatalogMu     sync.Mutex
	neiGongCatalogTried  string
	neiGongCatalogCached *neigongdata.Catalog
)

// neiGongCatalogOf 内功目录（进程级缓存，skillCatalog 同款数据根锚定；
// 全缺返回 nil——调用方按缺目录降级：五行 0、BufferInfo4 空）。
func (s *Server) neiGongCatalogOf() *neigongdata.Catalog {
	roots := skillDataRoots()
	key := strings.Join(roots, "\x00")
	neiGongCatalogMu.Lock()
	defer neiGongCatalogMu.Unlock()
	if key == neiGongCatalogTried {
		return neiGongCatalogCached
	}
	neiGongCatalogTried, neiGongCatalogCached = key, nil
	for _, root := range roots {
		catalog, err := neigongdata.Load(root)
		if err == nil {
			neiGongCatalogCached = catalog
			s.trace("neigong catalog loaded from %s（%d 行五行表）", root, catalog.Count())
			break
		}
	}
	if neiGongCatalogCached == nil {
		s.trace("neigong catalog unavailable（候选根 %v）：五行/BufferInfo4 降级", roots)
	}
	// 运行内功的直接资源加成改由目录现算（entergen/panel.go）；目录缺席则回退
	// 书档里的存档值。
	setNeiGongResourceSource(s, neiGongCatalogCached)
	return neiGongCatalogCached
}

// neiGongCatalogLoaded 已装载的内功目录（不触发装载）。持 combatState.mu 的路径上用它
// （清槽帧改写 buffpanel.go）：neiGongCatalogOf 每次都要探一遍数据根，没装载时还要读盘
// ＋登记属性包取值面，这些不进那把锁。登录装载时就已就位；没装载＝没有运行书 buff 可写。
func neiGongCatalogLoaded() *neigongdata.Catalog {
	neiGongCatalogMu.Lock()
	defer neiGongCatalogMu.Unlock()
	return neiGongCatalogCached
}

// resetNeiGongCatalog 清目录缓存（测试缝）——连带撤销资源加成取值面。
func resetNeiGongCatalog() {
	neiGongCatalogMu.Lock()
	neiGongCatalogTried, neiGongCatalogCached = "", nil
	neiGongCatalogMu.Unlock()
	entergen.SetNeiGongResources(nil)
	registerAttrSources(nil, nil)
}

// setNeiGongResourceSource 给统一面板登记「运行内功直接资源加成」的取值面：按书
// 的 StaticData 与当前层查档行（neigongdata.VarPropRow 已把 @PropModifyPackRec
// 的直加行合进 MaxHPAdd / MaxMPAdd / MaxParryAdd / MinMagicDefAdd）。catalog 为
// nil＝撤销（面板回退书档里的存档值）。书的 StaticData 缺席时按目录的书行补查。
//
// 不存档、每次现算：坐忘功每层的气血 / 内力直接加成写在它的属性包里（L1 40/10、
// L6 130/20），此前只读书档快照而快照仅在为 0 时补一次，升到 6 级仍发 1 级的 40
// （2026-11-29 真机）。
func setNeiGongResourceSource(s *Server, catalog *neigongdata.Catalog) {
	if catalog == nil {
		entergen.SetNeiGongResources(nil)
		registerAttrSources(nil, nil)
		return
	}
	registerAttrSources(s, catalog)
	entergen.SetNeiGongResources(func(book rolestate.NeiGongBook) (entergen.ResourceAdds, bool) {
		row, ok := catalog.VarPropRow(int32(book.StaticData), int32(book.Level))
		if !ok && book.StaticData == 0 {
			if meta, found := catalog.BookMetaOf(book.ConfigID); found {
				row, ok = catalog.VarPropRow(meta.StaticData, int32(book.Level))
			}
		}
		if !ok {
			return entergen.ResourceAdds{}, false
		}
		return entergen.ResourceAdds{
			MaxHPAdd:       row.MaxHPAdd,
			MaxMPAdd:       row.MaxMPAdd,
			MaxParryAdd:    row.MaxParryAdd,
			MinMagicDefAdd: row.MinMagicDefAdd,
		}, true
	})
}

// equipBookOf 已学书中按 ConfigID 取书（nil=未学）。
func equipBookOf(st *rolestate.RoleState, configID string) *rolestate.NeiGongBook {
	for i := range st.NeiGong {
		if st.NeiGong[i].ConfigID == configID {
			return &st.NeiGong[i]
		}
	}
	return nil
}

// runningBookOf 运行内功书（CurNeiGong 匹配；缺席/未设回退首本——
// entergen vitalBook 同口径；无书 nil）。
func runningBookOf(st *rolestate.RoleState) *rolestate.NeiGongBook {
	if book := equipBookOf(st, st.CurNeiGong); book != nil {
		return book
	}
	if len(st.NeiGong) > 0 {
		return &st.NeiGong[0]
	}
	return nil
}

// derefBookOrZero 书指针安全取值（nil=零书——系数推导的无书形态）。
func derefBookOrZero(book *rolestate.NeiGongBook) rolestate.NeiGongBook {
	if book == nil {
		return rolestate.NeiGongBook{}
	}
	return *book
}

// refreshNeiGongBooks 按目录刷新全部书的 varprop 效果（2433 线
// restoreFaculty → refreshAllModernEffects 口径）：五维 Add 与
// BuffID/BuffLevel 随（StaticData, Level）档行重取，档缺保持存档值
// （StarterSet 兜底）；BuffStaticData 空时从 buff_new.ini 补。登录装载
// （storeLoadEnter）与 215 换书共调。返回是否有变化（登录侧触发存档）。
func refreshNeiGongBooks(catalog *neigongdata.Catalog, st *rolestate.RoleState) bool {
	if catalog == nil {
		return false
	}
	changed := false
	for i := range st.NeiGong {
		book := &st.NeiGong[i]
		// 五行随目录补（内修面板按 FacultyName QueryProp("WuXing")——
		// 0 值查表失败面板整列退原始键显示；不依赖 varprop 档行）。
		if book.WuXing == 0 {
			if w := catalog.WuXingOf(book.ConfigID); w != 0 {
				book.WuXing, changed = int(w), true
			}
		}
		row, ok := catalog.VarPropRow(int32(book.StaticData), int32(book.Level))
		if !ok {
			continue
		}
		changed = applyVarPropRow(book, row, catalog) || changed
	}
	return changed
}

// applyVarPropRow 档行落到书（facultyLevelUpLoop 升级同口径）：五维/
// buff 全量重取；档点数与档号（View43 书行 NeiGongLevel / VarPropNo）重取；
// 资源 Add（MaxHP/MaxMP/MaxParry/MinMagicDef）按档行**回写**——下发取值另有
// 取值面按当前层现算（setNeiGongResourceSource），这里只是让存档跟数据一致，
// 只在目录缺席时才会被当回落值用到。此前「仅补零」（非零快照不覆盖）：1 级
// 补进档的 40 升到 6 级也不刷新。返回是否有变化。
func applyVarPropRow(book *rolestate.NeiGongBook, row neigongdata.VarProp, catalog *neigongdata.Catalog) bool {
	changed := false
	if book.StrAdd != int(row.StrAdd) || book.StaAdd != int(row.StaAdd) ||
		book.DexAdd != int(row.DexAdd) || book.IngAdd != int(row.IngAdd) ||
		book.SpiAdd != int(row.SpiAdd) {
		changed = true
	}
	book.StrAdd, book.StaAdd, book.DexAdd = int(row.StrAdd), int(row.StaAdd), int(row.DexAdd)
	book.IngAdd, book.SpiAdd = int(row.IngAdd), int(row.SpiAdd)
	if book.NeiGongLevel != int(row.NeiGongLevel) {
		book.NeiGongLevel, changed = int(row.NeiGongLevel), true
	}
	if catalog != nil {
		if no, ok := catalog.VarPropNoOf(int32(book.StaticData), int32(book.Level)); ok && book.VarPropNo != int(no) {
			book.VarPropNo, changed = int(no), true
		}
	}
	if row.BufferID != "" {
		if book.BuffID != row.BufferID || book.BuffLevel != int(row.BufferLevel) {
			changed = true
		}
		book.BuffID, book.BuffLevel = row.BufferID, int(row.BufferLevel)
	}
	// 资源 Add 按档行回写（档行 proppack 合成面）。
	if book.MaxHPAdd != int(row.MaxHPAdd) {
		book.MaxHPAdd, changed = int(row.MaxHPAdd), true
	}
	if book.MaxMPAdd != int(row.MaxMPAdd) {
		book.MaxMPAdd, changed = int(row.MaxMPAdd), true
	}
	if book.MaxParryAdd != int(row.MaxParryAdd) {
		book.MaxParryAdd, changed = int(row.MaxParryAdd), true
	}
	if book.MinMagicDefAdd != int(row.MinMagicDefAdd) {
		book.MinMagicDefAdd, changed = int(row.MinMagicDefAdd), true
	}
	// BuffStaticData 随当前 BuffID 重取（换 buff 档后旧静态位是脏值——
	// StarterSet 兜底静态位对应建号 buff，不是档行 buff）。
	if book.BuffID != "" && catalog != nil {
		if static, ok := catalog.BuffStaticData(book.BuffID); ok && int(static) != book.BuffStaticData {
			book.BuffStaticData, changed = int(static), true
		}
	}
	return changed
}

// handleUseNeiGong C2S 215 运行内功切换（文件头帧序）。
func (s *Server) handleUseNeiGong(pl *Player, message entergen.CustomInbound) {
	if !s.requireRoleState(pl, clientCustomUseNeiGong) {
		return
	}
	if len(message.Values) < 2 || message.Values[1].Type != 6 || strings.TrimSpace(message.Values[1].Text) == "" {
		s.trace("neigong use: 215 需要 ConfigID string client=%d", pl.Conn1)
		return
	}
	configID := strings.TrimSpace(message.Values[1].Text)
	st := &pl.roleState
	book := equipBookOf(st, configID)
	if book == nil {
		s.trace("neigong use: 未学内功 %s 拒收 client=%d", configID, pl.Conn1)
		return
	}
	catalog := s.neiGongCatalogOf()
	previous := st.CurNeiGong
	st.CurNeiGong = configID
	id := pl.entergenIdentity()
	// 0. 书 varprop 档随目录重取（Add/BuffID 与登录刷新同源——书升级
	//    只在 facultyLevelUpLoop 内重取，换书前可能还是 StarterSet 兜底值）。
	refreshNeiGongBooks(catalog, st)
	// 战斗权威跟新书（2433 equipNeiGong → SetDerivedMaxima 口径）：上限随统一
	// 面板重取（entergen DerivedMax*——X 位 + XAdd 位），面板缓存作废重建；当前
	// 血/蓝/怒**保留现值钳进新上限**（高值换低值=新低值为准；低值换高值=旧值
	// 不变，不回满——2433 equipNeiGong 怒气钳制同口径）。
	combat := &pl.combat
	combat.mu.Lock()
	pl.panel = nil
	curHP, curMaxHP, curMP := s.syncVitalsLocked(pl, combat)
	var curSP int
	if maxSP := int(entergen.RageCapOf(configID)); maxSP > 0 {
		combat.live.maxSP = maxSP
		combat.live.sp = clampInt(combat.live.sp, 0, maxSP)
	}
	curSP = combat.live.sp
	combat.mu.Unlock()

	// 1. MaxSP 专帧：换书改怒气有效上限，先刷分母再发资源批。
	if frame, err := playerPropertyFrame(pl,
		entergen.NamedProperty("MaxSP", entergen.Int32Value(entergen.RageCapOf(configID)))); err == nil {
		s.sendToClient(pl, frame)
	} else {
		s.trace("neigong use: MaxSP 专帧编码失败: %v", err)
	}

	// 1.5 换书资源重推：钳进新上限后的当前血/蓝/怒按单属性帧下发（比例按新
	// 上限现算——低换高时 <100；当前值保留不回满）。
	b := &frameBuilder{ident: pl.wireIdent()}
	b.prop("HPRatio", entergen.Int32Value(hpRatio(curHP, curMaxHP)))
	b.prop("HP", entergen.Int32Value(int32(curHP)))
	b.prop("MPRatio", entergen.Int32Value(mpRatio(curMP, playerMaxMP(pl))))
	b.prop("MP", entergen.Int32Value(int32(curMP)))
	b.prop("SP", entergen.Int32Value(int32(curSP)))
	for _, frame := range b.frames {
		s.sendToClient(pl, frame)
	}

	// 2. 资源批：CurNeiGong/五行/FacultyName + BufferInfo4 动态合成
	//（旧书 buff 图标随批刷新消失，新书静态位就位）。FacultyName＝主修炼位的
	// 服务端真值（登录批同口径：没选修炼武学时回退运行书）——换运行内功不改主修炼位，
	// 此前这里一律跟着新书发，主修炼位选的是别的书、或选的是招式（facultyskill.go）
	// 时，客户端修炼面板显示的就不是内修结算 / 丹药灌注落的那个。
	facultyName := st.FacultyName
	if facultyName == "" {
		facultyName = configID
	}
	props := []entergen.IndexedProperty{
		entergen.NamedProperty("CurNeiGong", entergen.StringValue(configID)),
		entergen.NamedProperty("FacultyName", entergen.StringValue(facultyName)),
		entergen.NamedProperty("CurNeiGongWuXing", entergen.Int32Value(catalog.WuXingOf(configID))),
	}
	buffInfo4 := equipBuffInfo4(catalog, id, book)
	props = append(props, entergen.NamedProperty("BufferInfo4", entergen.StringValue(buffInfo4)))
	if frame, err := playerPropertyFrame(pl, props...); err == nil {
		s.sendToClient(pl, frame)
	} else {
		s.trace("neigong use: 资源批编码失败: %v", err)
	}
	// 运行内功有 buff 起槽 4 归它：换书前占在里面的通用 buff 挪到第一个空槽，
	// 槽串帧跟在资源批后头（buffpanel.go claimBuffSlot4）。
	if book.BuffID != "" {
		if moved := s.claimBuffSlot4(pl); moved != nil {
			s.sendToClient(pl, moved)
		}
	}

	// 3. 战斗面板单属性逐帧：只推相对客户端认定面板变化的位（加成位段在前、
	// 推导位段在后——官服运行内功后推的就是变化的位：StrAdd=2、MaxHP=122 等，
	// 取证文档 §7.2；paneldelta.go）。
	s.sendFrames(pl, s.panelDeltaFrames(pl, false))

	// 4. m169 两值帧：登记新书可见 buff（图标只由此帧驱动）。
	if book.BuffID != "" {
		if frame, err := entergen.EquipBuffFrame(id, book.BuffID); err == nil {
			s.sendToClient(pl, frame)
		} else {
			s.trace("neigong use: m169 buff 帧编码失败 %s: %v", book.BuffID, err)
		}
	}
	s.sendRoleSave(pl)
	s.trace("neigong use: 运行内功 %s → %s（五行 %d）client=%d",
		previous, configID, catalog.WuXingOf(configID), pl.Conn1)
}

// equipBuffInfo4 装备书的 BufferInfo4 槽串（无 buff/缺 StaticData 空串）。
func equipBuffInfo4(catalog *neigongdata.Catalog, id entergen.Identity, book *rolestate.NeiGongBook) string {
	if book == nil || book.BuffID == "" || catalog == nil {
		return ""
	}
	static, ok := catalog.BuffStaticData(book.BuffID)
	if !ok {
		return ""
	}
	return entergen.BufferInfo4CSV(id, static, int32(book.BuffLevel))
}

// ---- GM：内功点数计算器 ----

// ngPointBelongLabel BelongType → 显示名（docs/combat/内功点数计算.md：
// ng_mp_yg 阳 / ng_mp_yr 阴 / ng_mp_tj 太极 / ng_jh 江湖；未列举的键
// 原样显示，空＝未收录）。
func ngPointBelongLabel(belong string) string {
	switch belong {
	case "ng_mp_yg":
		return "阳"
	case "ng_mp_yr":
		return "阴"
	case "ng_mp_tj":
		return "太极"
	case "ng_jh":
		return "江湖"
	case "":
		return "-"
	}
	return belong
}

// gmNeiGongPointCommand gm ngpoint <who> [configID [level]]：内功点数
// （江湖实力称号轴）计算器——docs/combat/内功点数计算.md 取证定式：
// 单门点数＝varprop[MinVarPropNo+Level-1].NeiGongLevel，总点数＝Σ 已学。
// 无 configID＝逐书行＋汇总（内功等级＝单倍 Σ；三才等级＝下发的
// YinLevel/YangLevel/TaijiLevel，按内功 nWuXing 归阵、江湖内功按
// NINEYIN_JIANGHU_DOUBLE 开关翻倍——与 neigongdata.AggregatePoints 同源）；
// 带 configID＝单门计算（未学可查，level 缺省＝当前层/1，附满层点）。
func (s *Server) gmNeiGongPointCommand(nc net.Conn, pl *Player, who string, fields []string) {
	catalog := s.neiGongCatalogOf()
	if catalog == nil {
		fmt.Fprintf(nc, ">gm ngpoint %s: 没有内功目录（数据根缺 share/skill/neigong）\r", who)
		return
	}
	st := &pl.roleState
	if len(fields) >= 3 {
		gmNeiGongPointOne(nc, catalog, st, who, strings.TrimSpace(fields[2]), fields[3:])
		return
	}
	if len(st.NeiGong) == 0 {
		fmt.Fprintf(nc, ">gm ngpoint %s: 未学任何内功（总点数 0）\r", who)
		return
	}
	// 逐书行：单门点数（钳到数据满层）＋内功自身的阴阳太极（nWuXing）＋
	// 是否按开关翻倍。经脉开通心法不算内功：不出逐书行、不入总，汇总行
	// 报一声有几门。
	mode := jianghuDouble()
	agg := catalog.AggregatePoints(learnedOf(st), mode)
	opened := 0
	for i := range st.NeiGong {
		book := &st.NeiGong[i]
		if neigongdata.IsJingMaiOpenBook(book.ConfigID) {
			opened++
			continue
		}
		static := int32(book.StaticData)
		name := ""
		if meta, ok := catalog.BookMetaOf(book.ConfigID); ok {
			name = meta.Name
			if static == 0 {
				static = meta.StaticData
			}
		}
		maxLevel := int(catalog.MaxLevelOf(static))
		point, ok := catalog.PointOf(static, int32(book.Level))
		pointText := "？（varprop 档缺）"
		if ok {
			pointText = strconv.Itoa(int(point))
		}
		doubled := ""
		if ok && catalog.IsJianghuDouble(mode, book.ConfigID, static) {
			doubled = " ×2"
		}
		head := book.ConfigID
		if name != "" {
			head += " " + name
		}
		fmt.Fprintf(nc, ">%s L%d/%d %s %s%s", head, book.Level, maxLevel, ngCampLabel(catalog.WuXingOf(book.ConfigID)), pointText, doubled)
	}
	openedNote := ""
	if opened > 0 {
		openedNote = fmt.Sprintf("；另有经脉开通心法 %d 门，不计", opened)
	}
	fmt.Fprintf(nc, ">gm ngpoint %s: 内功等级 %d（单倍 Σ）；三才等级（下发值，江湖×2=%s）阴 %d + 阳 %d + 太极 %d（未归类 %d；翻倍 %d 门）%s",
		who, agg.Total, mode, agg.Yin, agg.Yang, agg.Taiji, agg.Unattributed, agg.Doubled, openedNote)
}

// ngCampLabel nWuXing → 阴 / 阳 / 太极（0＝未收录）。
func ngCampLabel(wuXing int32) string {
	switch wuXing {
	case neigongdata.WuXingTaiji:
		return "太极"
	case neigongdata.WuXingYinRou:
		return "阴"
	case neigongdata.WuXingYangGang:
		return "阳"
	}
	return "-"
}

// gmNeiGongPointOne 单门点数计算：level 缺省＝当前层（未学 1）；满层点
// 与所查层不同才附注。档缺/越界回 ？ 行。
func gmNeiGongPointOne(nc net.Conn, catalog *neigongdata.Catalog, st *rolestate.RoleState, who, configID string, rest []string) {
	if neigongdata.IsJingMaiOpenBook(configID) {
		fmt.Fprintf(nc, ">gm ngpoint %s: %s 是经脉开通心法，不算内功、不计点\r", who, configID)
		return
	}
	book := equipBookOf(st, configID)
	name := ""
	static, level := int32(0), 1
	if book != nil {
		static, level = int32(book.StaticData), book.Level
		if level < 1 {
			level = 1
		}
	}
	if meta, ok := catalog.BookMetaOf(configID); ok {
		name = meta.Name
		if static == 0 {
			static = meta.StaticData
		}
	}
	if static == 0 {
		fmt.Fprintf(nc, ">gm ngpoint %s: %s 目录缺行（neigong.ini 无 QName/StaticData）\r", who, configID)
		return
	}
	if len(rest) > 0 {
		if v, err := strconv.Atoi(strings.TrimSpace(rest[0])); err == nil && v >= 1 {
			level = v
		}
	}
	belong := catalog.BelongTypeOf(static)
	maxLevel := int(catalog.MaxLevelOf(static))
	head := configID
	if name != "" {
		head += " " + name
	}
	point, ok := catalog.NeiGongPoint(static, int32(level))
	if !ok {
		fmt.Fprintf(nc, ">gm ngpoint %s: %s L%d/%d %s = ？（varprop 档缺/越界）\r",
			who, head, level, maxLevel, ngPointBelongLabel(belong))
		return
	}
	fullText := ""
	if full, fullOK := catalog.NeiGongPoint(static, int32(maxLevel)); fullOK && full != point {
		fullText = fmt.Sprintf("（满层 L%d = %d）", maxLevel, full)
	}
	fmt.Fprintf(nc, ">gm ngpoint %s: %s L%d/%d %s = %d 分%s\r",
		who, head, level, maxLevel, ngPointBelongLabel(belong), point, fullText)
}
