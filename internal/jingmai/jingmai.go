// Package jingmai 玩家经脉系统：状态存 rolestate（JingMai 行集 + JingMaiState），
// 本包是规则本体（纯逻辑，不碰帧与网络），宿主 fssoloworld 负责 C2S / 计时 /
// 下发。目录（经脉、逐层曲线、穴位、珍宝、条件）在 internal/jingmaidata。
//
// 规则（2026-11-29 客户端数据 + 官服抓包逐帧；参考端 2433
// jingmai_progress.go 的基础玩法按本客户端的数据规则重建）：
//
//   - **开通 ≠ 激活**：引导开通的经脉只进 View45 行集；只有激活（玩家发
//     C2S 161，写入 active_jingmai_rec）的经脉才给属性。官服「完整引导-女」
//     t=566.9：激活足太阳经筋后推的六个加成位逐值等于 proppack[58001]。
//   - 可同时激活 jmActCount 条（官方初始 3）；阴跷 ↔ 阴跷·隐等互斥。
//   - 修炼：同一时间修一条（C2S 150）。真气进当前修炼的经脉，攒够
//     wuxuelevelinfo 该层的量升下一层；每层的过关条件（正经第 9/36/72/108/
//     144/180 层各要一个穴位打通）不满足就停在那一层。客户端按同一规则算
//     「当前可修到第几层」（form_wuxue_util.get_maxlevel_by_conditions）。
//   - 穴位：内功修到 xuewei_activerule 规定的层自动打通。
//   - 每日真气配额按实力等级查 zhenqi.ini power_zhenqi（官服新号 PowerLevel=1
//     → ZQPLValue=89040）；丹药追加的额度、累积额度另计。
//   - 珍宝（奇珍，C2S 160）：花药引钱随机滚出一条「已获得效果」，记在经脉行
//     的 plug_record；碎银档随机替换（可能降低），银子档只替换为更好的；能到
//     的最大档按已打通的穴位逐级解锁。珍宝效果随经脉激活才生效（官服样本：
//     丹田未激活时滚出 StaAdd 4，玩家五维加成位没变）。
//
// 真气的逐次折算（官服每次 ZhenQiDayValue +1、进度 +1 或 +2）与珍宝随机的
// 分布，数据里没有公式：前者按 wuxuelevelinfo 的速度（43 真气/分）入账，
// 后者按 [1, 最大档值] 均匀取整——两处都是待真机对拍的假设。
package jingmai

import (
	"errors"
	"fmt"
	"sync/atomic"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/jingmaidata"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

// 可激活经脉条数：官方初始 3，丹药逐级加到 9（jmitem_actadd_03..08）。
const (
	ActLimitDefault int32 = 3
	ActLimitMax     int32 = 9
)

// 开通任意一条经脉到这几层后才能动用真气累积额度（ui_jingmai_holdvalue：
// 「任意一条经脉达到 5 周天时才能开启真气累积」）。
const bankUnlockLevel int = 5

// 规则错误。
var (
	ErrNoCatalog = errors.New("jingmai: 没有经脉目录")
	ErrUnknown   = errors.New("jingmai: 经脉目录里没有这条经脉")
	ErrNotOpen   = errors.New("jingmai: 经脉未开通")
	ErrActLimit  = errors.New("jingmai: 可激活的经脉条数已满")
)

// System 经脉系统：目录 + 时钟 + 随机源。
type System struct {
	// Cat 经脉目录（nil＝没有经脉数据：一切只读查询降级，写入报 ErrNoCatalog）。
	Cat *jingmaidata.Catalog
	// Now 时钟（真气日切用）；nil 取 time.Now。
	Now func() time.Time
	// Rand 随机源：返回 [0, n) 的整数；nil 用全局源。
	Rand func(n int64) int64
	// points 分阵营内功点数提供者（跷脉 / 隐脉公式的 YinLevel / YangLevel /
	// TaijiLevel）。nil＝没有内功目录，公式行按 0 点求值（只剩截距 P1）。
	// 用 atomic.Pointer 存放，便于 SetPointsProvider 与并发读。
	points atomic.Pointer[PointsProvider]
}

// PointsProvider 按玩家已学内功算分阵营点数（宿主接 neigongdata 目录）。
type PointsProvider func(st *rolestate.RoleState) CampPoints

// CampPoints 分阵营内功点数（经脉公式 YinLevel / YangLevel / TaijiLevel）。
type CampPoints struct {
	Yin, Yang, Taiji float64
}

var defaultSystem atomic.Pointer[System]

// New 按目录建一套经脉系统。
func New(cat *jingmaidata.Catalog) *System { return &System{Cat: cat} }

// SetPointsProvider 登记分阵营内功点数提供者（nil＝撤销）。
func (s *System) SetPointsProvider(p PointsProvider) {
	if s == nil {
		return
	}
	if p == nil {
		s.points.Store(nil)
		return
	}
	s.points.Store(&p)
}

// CampPointsOf 玩家的分阵营内功点数（没有提供者全 0）。
func (s *System) CampPointsOf(st *rolestate.RoleState) CampPoints {
	if s == nil {
		return CampPoints{}
	}
	if p := s.points.Load(); p != nil {
		return (*p)(st)
	}
	return CampPoints{}
}

// SetDefault 登记进程级缺省经脉系统（宿主装载目录后调用；nil＝撤销）。
func SetDefault(sys *System) {
	if sys == nil {
		defaultSystem.Store(nil)
		return
	}
	defaultSystem.Store(sys)
}

// Default 进程级缺省经脉系统（未登记为 nil）。
func Default() *System { return defaultSystem.Load() }

func (s *System) cat() *jingmaidata.Catalog {
	if s == nil {
		return nil
	}
	return s.Cat
}

func (s *System) now() time.Time {
	if s == nil || s.Now == nil {
		return time.Now()
	}
	return s.Now()
}

// View 玩家经脉状态的条件求值面（jingmaidata.CondView）。
type View struct {
	sys *System
	st  *rolestate.RoleState
}

// View 取玩家状态的条件求值面。
func (s *System) View(st *rolestate.RoleState) *View { return &View{sys: s, st: st} }

// Satisfied 条件是否满足。
func (v *View) Satisfied(id string) bool {
	return v.sys.cat().Satisfied(v, id)
}

// XueWei 穴位已打通时 Level=1；RonghuiLevel（融汇段）取开穴规则 86 层行
// 升上去的档（跷脉第 180 层门槛要求 >= 2 → 放行 181-225 层）。已打通而没升
// 过段的穴位 RonghuiLevel=1（官服大号 View44 行：新冲开的穴位都带
// RonghuiLevel=1；门槛里也有 RonghuiLevel>=1 的写法），不是 0。
func (v *View) XueWei(id, prop string) (float64, bool) {
	if !HasXueWei(v.st, id) {
		return 0, false
	}
	if prop == "RonghuiLevel" {
		return float64(RonghuiLevelOf(v.st, id)), true
	}
	return 1, true
}

func (v *View) NeiGong(id string) (float64, bool) {
	for i := range v.st.NeiGong {
		if v.st.NeiGong[i].ConfigID == id {
			return float64(v.st.NeiGong[i].Level), true
		}
	}
	return 0, false
}

func (v *View) JingMai(id string) (float64, bool) {
	if row := Row(v.st, id); row != nil {
		return float64(row.Level), true
	}
	return 0, false
}

// PlayerProp 玩家的经脉属性（jmActCount / CurJingMai / LastJingMai /
// JingMaiTotalLevel）。
func (v *View) PlayerProp(name string) (string, bool) {
	switch name {
	case "jmActCount":
		return fmt.Sprint(ActLimitOf(v.st)), true
	case "CurJingMai":
		return v.st.JingMaiState.Cur, true
	case "LastJingMai":
		return v.st.JingMaiState.Last, true
	case "JingMaiTotalLevel":
		return fmt.Sprint(TotalLevel(v.st)), true
	}
	return "", false
}

func (v *View) PlugValue(jingmai, prop string) (float64, bool) {
	for i := range v.st.JingMaiState.Tonics {
		rec := &v.st.JingMaiState.Tonics[i]
		if rec.JingMai == jingmai && rec.Prop == prop {
			return float64(rec.Value), true
		}
	}
	return 0, false
}

// ---- 行集（View45）----

// Row 已开通经脉的行（未开通 nil）。
func Row(st *rolestate.RoleState, id string) *rolestate.Meridian {
	for i := range st.JingMai {
		if st.JingMai[i].ConfigID == id {
			return &st.JingMai[i]
		}
	}
	return nil
}

// RowIndex 经脉在 View45 里的行号（1 起；未开通 0）。
func RowIndex(st *rolestate.RoleState, id string) int {
	for i := range st.JingMai {
		if st.JingMai[i].ConfigID == id {
			return i + 1
		}
	}
	return 0
}

// IsActive 经脉是否已激活（在 active_jingmai_rec 里）。
func IsActive(st *rolestate.RoleState, id string) bool {
	return contains(st.JingMaiState.Active, id)
}

// TotalLevel 经脉总等级（玩家属性 JingMaiTotalLevel＝已开通各脉周天之和；官服
// 新号开通 14 脉全 1 层时为 14）。
func TotalLevel(st *rolestate.RoleState) int32 {
	var total int32
	for i := range st.JingMai {
		total += int32(st.JingMai[i].Level)
	}
	return total
}

// ActLimitOf 可同时激活的经脉条数（缺省 3，封顶 9）。
func ActLimitOf(st *rolestate.RoleState) int32 {
	limit := st.JingMaiState.ActLimit
	if limit <= 0 {
		limit = ActLimitDefault
	}
	if limit > ActLimitMax {
		limit = ActLimitMax
	}
	return limit
}

// HasXueWei 穴位是否已打通。
func HasXueWei(st *rolestate.RoleState, id string) bool {
	return contains(st.JingMaiState.XueWei, id)
}

func contains(list []string, id string) bool {
	for _, v := range list {
		if v == id {
			return true
		}
	}
	return false
}

// ApplyLevelRow 把层数落到存档行：Level/VarPropNo/Total 与经脉 buff 位
// （BufferID/BufferCondition/BufferLevel——该层档行带才写，否则清空）随层
// 重取，开通、升层与 GM 直设共用（镜像内功 applyVarPropRow）。
func (s *System) ApplyLevelRow(row *rolestate.Meridian, m *jingmaidata.Meridian, level int32) {
	row.Level = int(level)
	row.VarPropNo = int(jingmaidata.VarPropNoOf(m.StaticData, level))
	row.Total = int(m.LevelOf(level).Total)
	row.BufferID, row.BufferLevel, row.BufferCondition = s.cat().BufferOf(m.StaticData, level)
}

// RefreshBufferRows 按目录重取全部已开通经脉行的 buff 位。buff 位 2026-12-04
// 才开始随层写，此前存的档里没有——登录装载时补齐（镜像 refreshNeiGongBooks）。
// 只动这三个字段；Level ≤ 0 的旧行按 1 层（与 Accrue 同口径）。返回是否有改动。
func (s *System) RefreshBufferRows(st *rolestate.RoleState) bool {
	cat := s.cat()
	changed := false
	for i := range st.JingMai {
		row := &st.JingMai[i]
		level := int32(row.Level)
		if level < 1 {
			level = 1
		}
		id, buffLevel, condition := cat.BufferOf(int32(row.StaticData), level)
		if row.BufferID != id || row.BufferLevel != buffLevel || row.BufferCondition != condition {
			row.BufferID, row.BufferLevel, row.BufferCondition = id, buffLevel, condition
			changed = true
		}
	}
	return changed
}

// Open 开通经脉（1 层；已开通不动）。返回是否新开通。
func (s *System) Open(st *rolestate.RoleState, id string) (bool, error) {
	if s.cat() == nil {
		return false, ErrNoCatalog
	}
	m, ok := s.cat().Meridian(id)
	if !ok {
		return false, ErrUnknown
	}
	if Row(st, id) != nil {
		return false, nil
	}
	row := rolestate.Meridian{ConfigID: id, StaticData: int(m.StaticData)}
	s.ApplyLevelRow(&row, m, 1)
	st.JingMai = append(st.JingMai, row)
	return true, nil
}

// SetCultivating 设修炼经脉（""＝停修）。未开通的经脉拒收（ErrNotOpen）。
// 首次开修且一条都没激活时自动把这条激活（参考服语义：active_jingmai_rec 的
// 行与 CurJingMai 同源；激活条数已满则不占位）。返回修炼位是否变化。
func (s *System) SetCultivating(st *rolestate.RoleState, id string) (bool, error) {
	js := &st.JingMaiState
	if id != "" && Row(st, id) == nil {
		return false, ErrNotOpen
	}
	changed := js.Cur != id
	if id != "" {
		js.Cur, js.Last = id, id
		if changed && len(js.Active) == 0 && int32(len(js.Active)) < ActLimitOf(st) {
			_ = s.Activate(st, id)
		}
	} else {
		js.Cur = ""
	}
	return changed, nil
}

// Activate 激活经脉：未开通 ErrNotOpen；互斥的经脉先摘掉；条数已满
// ErrActLimit。已激活不动。
func (s *System) Activate(st *rolestate.RoleState, id string) error {
	if Row(st, id) == nil {
		return ErrNotOpen
	}
	js := &st.JingMaiState
	if m, ok := s.cat().Meridian(id); ok {
		for _, excluded := range m.Excludes {
			if IsActive(st, excluded) {
				s.Deactivate(st, excluded)
			}
		}
	}
	if IsActive(st, id) {
		return nil
	}
	if int32(len(js.Active)) >= ActLimitOf(st) {
		return ErrActLimit
	}
	js.Active = append(js.Active, id)
	return nil
}

// Deactivate 取消激活；返回是否有变化。
func (s *System) Deactivate(st *rolestate.RoleState, id string) bool {
	js := &st.JingMaiState
	for i, v := range js.Active {
		if v == id {
			js.Active = append(js.Active[:i], js.Active[i+1:]...)
			return true
		}
	}
	return false
}

// Cap 当前能修到第几层：从 1 层起逐层看过关条件，第一个不满足的那一层就是
// 上限（能到这一层，过不去）。没有目录按已开通行的层数。
func (s *System) Cap(st *rolestate.RoleState, id string) int32 {
	row := Row(st, id)
	m, ok := s.cat().Meridian(id)
	if row == nil || !ok {
		return 0
	}
	view := s.View(st)
	for _, lv := range m.Levels {
		if !s.cat().Satisfied(view, lv.Gate) {
			return lv.Level
		}
	}
	return m.MaxLevel
}

// ApplyOpenRules 按已学内功的层数打通穴位（xuewei_activerule：内功修到第 N
// 层开某穴；融汇段行把已打通的穴位升段，如江湖内功 86 层→照海/申脉融汇 2
// 段→跷脉过 180 层门槛到 225）。只增不减；返回本次新打通的穴位 ID（升段
// 不加 View44 行，不在此列）。
//
// 两遍扫描：先按全部内功开穴，再按全部内功升段。单遍会受书序影响——融汇行
// 只对已打通的穴位生效，而 15 门带 86 层融汇行的江湖内功里有 11 门并不自己
// 开照海/申脉；若它们排在开穴的那门前面（如 [混元 L86, 五行 L74] 里五行刚
// 升到 75），单遍会在穴还没开时跳过升段。
func (s *System) ApplyOpenRules(st *rolestate.RoleState) []string {
	opened, _ := s.applyOpenRules(st)
	return opened
}

// ApplyOpenRulesDetailed ApplyOpenRules 的完整结果：新打通的穴位、本次升段
// 的穴位（宿主据此刷新可修上限 / 存档）。
func (s *System) ApplyOpenRulesDetailed(st *rolestate.RoleState) (opened, raised []string) {
	return s.applyOpenRules(st)
}

func (s *System) applyOpenRules(st *rolestate.RoleState) (opened, raised []string) {
	cat := s.cat()
	if cat == nil {
		return nil, nil
	}
	// 第一遍：普通开穴。
	for i := range st.NeiGong {
		book := &st.NeiGong[i]
		for _, rule := range cat.OpenRules(book.ConfigID) {
			if rule.Ronghui > 0 || int32(book.Level) < rule.Level || HasXueWei(st, rule.XueWei) {
				continue
			}
			if _, known := cat.Acupoint(rule.XueWei); !known {
				continue
			}
			st.JingMaiState.XueWei = append(st.JingMaiState.XueWei, rule.XueWei)
			opened = append(opened, rule.XueWei)
		}
	}
	// 第二遍：融汇升段（只对已打通的穴位、只升不降、验数据侧前置条件）。
	view := s.View(st)
	for i := range st.NeiGong {
		book := &st.NeiGong[i]
		for _, rule := range cat.OpenRules(book.ConfigID) {
			if rule.Ronghui <= 0 || int32(book.Level) < rule.Level {
				continue
			}
			if !HasXueWei(st, rule.XueWei) || RonghuiOf(st, rule.XueWei) >= rule.Ronghui {
				continue
			}
			if !view.Satisfied(rule.Cond) {
				continue
			}
			if st.JingMaiState.XueWeiRonghui == nil {
				st.JingMaiState.XueWeiRonghui = map[string]int32{}
			}
			st.JingMaiState.XueWeiRonghui[rule.XueWei] = rule.Ronghui
			raised = append(raised, rule.XueWei)
		}
	}
	return opened, raised
}

// RonghuiOf 穴位融汇段（0＝未升段；存档原值）。
func RonghuiOf(st *rolestate.RoleState, id string) int32 {
	return st.JingMaiState.XueWeiRonghui[id]
}

// RonghuiLevelOf 穴位的融汇等级（下发与条件求值口径）：已打通至少 1，升过段
// 取存档段；未打通 0。
func RonghuiLevelOf(st *rolestate.RoleState, id string) int32 {
	if !HasXueWei(st, id) {
		return 0
	}
	if level := RonghuiOf(st, id); level > 1 {
		return level
	}
	return 1
}

// WuJiPoints 玩家的武技点：max＝已冲开各穴的奖励之和（wuji.ini [xuewei_wuji]，
// 官服口径 MaxWuJiPoint），cur＝还没花掉的（WuJiPoint＝max − WuJiSpent，不为负）。
// 没有登记经脉系统按 0。
func WuJiPoints(st *rolestate.RoleState) (max, cur int32) {
	sys := Default()
	if sys == nil || st == nil {
		return 0, 0
	}
	seen := map[string]bool{}
	for _, id := range st.JingMaiState.XueWei {
		if seen[id] {
			continue
		}
		seen[id] = true
		max += sys.cat().WuJiPointOf(id)
	}
	cur = max - st.JingMaiState.WuJiSpent
	if cur < 0 {
		cur = 0
	}
	return max, cur
}

// WuJiPointsOf 按指定经脉系统取武技点（夹具 / 测试用；nil 系统全 0）。
func (s *System) WuJiPointsOf(st *rolestate.RoleState) (max, cur int32) {
	if s == nil || st == nil {
		return 0, 0
	}
	seen := map[string]bool{}
	for _, id := range st.JingMaiState.XueWei {
		if seen[id] {
			continue
		}
		seen[id] = true
		max += s.cat().WuJiPointOf(id)
	}
	cur = max - st.JingMaiState.WuJiSpent
	if cur < 0 {
		cur = 0
	}
	return max, cur
}

// OpenXueWei 直接打通穴位（GM / 道具）；目录里没有的穴位 ErrUnknown。返回
// 本次新打通的穴位 ID。
func (s *System) OpenXueWei(st *rolestate.RoleState, ids ...string) ([]string, error) {
	var opened []string
	var unknown error
	for _, id := range ids {
		if _, ok := s.cat().Acupoint(id); !ok {
			unknown = ErrUnknown
			continue
		}
		if HasXueWei(st, id) {
			continue
		}
		st.JingMaiState.XueWei = append(st.JingMaiState.XueWei, id)
		opened = append(opened, id)
	}
	return opened, unknown
}
