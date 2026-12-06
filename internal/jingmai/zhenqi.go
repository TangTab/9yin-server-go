// zhenqi.go 真气：每日配额、入账、升层。
//
// 玩家身上一组真气属性（官服帧逐值核对，完整引导-女 t=602.674 起）：
//
//	ZQPLValue      实力等级的每日配额（zhenqi.ini power_zhenqi；PowerLevel=1 → 89040）
//	ZQActValue     丹药追加的今日额度（汇络丹一类）
//	ZhenQiDayValue 今日已得
//	ZhenQiDayLast  今日剩余（89040 → 89038 → 89037…）
//	ZQUnUsedValue  累积额度（今日配额用尽后动用；ui_jingmai_holdvalue）
//	ZhenQiDayTime  当日日期（Excel 日期序列，换日清零的依据）
//
// 客户端显示「{ZhenQiDayValue}/{ZQPLValue+ZQActValue}」（form_wuxue_jingmai_
// infomation.on_zhenqi_dayvalue_change）。
package jingmai

import (
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/jingmaidata"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

// Props 玩家的经脉属性（官服随 View45 行推的那一组）。
type Props struct {
	Cur, Last   string // CurJingMai / LastJingMai
	TotalLevel  int32  // JingMaiTotalLevel
	ActLimit    int32  // jmActCount
	DayValue    int64  // ZhenQiDayValue
	PLValue     int64  // ZQPLValue
	ActValue    int64  // ZQActValue
	UnUsedValue int64  // ZQUnUsedValue
	DayLast     int64  // ZhenQiDayLast
	DayTime     int64  // ZhenQiDayTime
}

// excelDayOffset Unix 零点（1970-01-01）的 Excel 日期序列（1900 日期系统的
// 错觉已折算：1899-12-30 起算 → 25569）。
const excelDayOffset = 25569

// PropsOf 取玩家的经脉属性（先做日切）。没有登记经脉系统时按存档原值。
func PropsOf(st *rolestate.RoleState) Props {
	return Default().Props(st)
}

// Props 取玩家的经脉属性（先做日切：换日清零今日已得与丹药追加额度）。
func (s *System) Props(st *rolestate.RoleState) Props {
	s.ensureDay(st)
	js := &st.JingMaiState
	quota := int64(s.cat().ZhenQiOf().QuotaFor(js.PowerLevel))
	last := quota + js.ZhenQiExtra - js.ZhenQiGain
	if last < 0 {
		last = 0
	}
	return Props{
		Cur: js.Cur, Last: js.Last, TotalLevel: TotalLevel(st), ActLimit: ActLimitOf(st),
		DayValue: js.ZhenQiGain, PLValue: quota, ActValue: js.ZhenQiExtra,
		UnUsedValue: js.ZhenQiBank, DayLast: last, DayTime: s.daySerial(),
	}
}

// daySerial 当日的 Excel 日期序列（按日历日期算，不受时区偏移影响：官服
// 2026-11-23 的帧值是 46349）。
func (s *System) daySerial() int64 {
	y, m, d := s.now().Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC).Unix()/86400 + excelDayOffset
}

// ensureDay 日切：真气计数所属日期不是今天 → 今日已得与丹药追加额度清零。
func (s *System) ensureDay(st *rolestate.RoleState) {
	today := s.now().Format("2006-01-02")
	js := &st.JingMaiState
	if js.ZhenQiDay == today {
		return
	}
	js.ZhenQiDay, js.ZhenQiGain, js.ZhenQiExtra = today, 0, 0
}

// bankUnlocked 是否已开启真气累积（任意一条经脉修到 5 周天）。
func bankUnlocked(st *rolestate.RoleState) bool {
	for i := range st.JingMai {
		if st.JingMai[i].Level >= bankUnlockLevel {
			return true
		}
	}
	return false
}

// AddExtra 丹药追加今日真气额度（汇络丹一类）。
func (s *System) AddExtra(st *rolestate.RoleState, n int64) {
	if n <= 0 {
		return
	}
	s.ensureDay(st)
	st.JingMaiState.ZhenQiExtra += n
}

// AddBank 提升真气累积额度（通穴丹一类）。
func (s *System) AddBank(st *rolestate.RoleState, n int64) {
	if n <= 0 {
		return
	}
	st.JingMaiState.ZhenQiBank += n
}

// Accrual 一次真气入账的结果。
type Accrual struct {
	// Meridian 入账的经脉（没有修炼位或没入账为空）。
	Meridian string
	// Applied / FromBank 实际进入进度的真气、其中取自累积额度的部分。
	Applied, FromBank int64
	// Level / Fill / Total 入账后的周天、当前周天进度、升下一层所需真气。
	Level, Fill, Total int32
	// Leveled 是否升了层。
	Leveled bool
	// Capped 是否已修到当前上限（被过关条件挡住，或已是数据满层）。
	Capped bool
	// QuotaLeft 入账后的今日剩余配额（不含丹药追加与累积）。
	QuotaLeft int64
}

// Accrue 真气进当前修炼的经脉：先花今日配额（实力等级配额＋丹药追加），用尽
// 后动用累积额度（需已有一条经脉到 5 周天）；攒够该层的量就升层，过关条件
// 不满足则停在这一层（进度停在该层所需量上）。
//
// 已修到当前上限（数据满层，或进度已满但穴位没开）时**不吸纳也不扣**：
// 配额、丹药追加、累积额度都原样留着（2026-11-29 用户裁决「满层不再吸纳」；
// 此前是照扣——与函数注释矛盾）。
func (s *System) Accrue(st *rolestate.RoleState, amount int64) Accrual {
	return s.accrue(st, amount, false)
}

// AccrueFree 不占今日额度的真气入账（汇气丹「不消耗玩家真气上限」、紫宸丹（不关联
// 真气上限）一类——物品行 IsRelateValue≠1，luacultivation.go）：进度照加、升层照走，
// 今日已得 / 丹药追加 / 累积额度都不动；修到上限、被过关条件挡住的部分照文案
// 「未能吸纳的部分将损失掉」丢弃（没扣额度，也就没有可退的）。没有修炼位、已修到
// 上限时与 Accrue 同样零吸纳。
func (s *System) AccrueFree(st *rolestate.RoleState, amount int64) Accrual {
	return s.accrue(st, amount, true)
}

// accrue 入账的主体：free＝不占今日额度（AccrueFree），否则占（Accrue）。
func (s *System) accrue(st *rolestate.RoleState, amount int64, free bool) Accrual {
	s.ensureDay(st)
	js := &st.JingMaiState
	row := Row(st, js.Cur)
	m, ok := s.cat().Meridian(js.Cur)
	if row == nil || !ok || amount <= 0 {
		return Accrual{}
	}
	// 存档行 Level 可能缺省为 0（json omitempty）：与 levelOf/rowsOf 同口径钳到 1。
	level := int32(row.Level)
	if level < 1 {
		level = 1
	}
	fill := int64(row.Fill)
	quota := int64(s.cat().ZhenQiOf().QuotaFor(js.PowerLevel))
	left := quota + js.ZhenQiExtra - js.ZhenQiGain
	unlimited := len(s.cat().ZhenQiOf().Quota) == 0
	// 修到上限：不入账、不扣额度，进度钳在该层所需量上（满层为 0）。
	if capped, at := s.atCap(st, m, level, fill); capped {
		row.Fill = int(at)
		out := Accrual{Meridian: js.Cur, Level: level, Fill: int32(at), Total: int32(m.LevelOf(level).Total), Capped: true, QuotaLeft: max(left, 0)}
		return out
	}
	use := amount
	if !free && !unlimited {
		avail := left
		if avail < 0 {
			avail = 0
		}
		if bankUnlocked(st) {
			avail += js.ZhenQiBank
		}
		if use > avail {
			use = avail
		}
	}
	if use <= 0 {
		return Accrual{Meridian: js.Cur, Level: int32(row.Level), Fill: int32(row.Fill), QuotaLeft: max(left, 0)}
	}
	fromBank := int64(0)
	if !free {
		fromBank = use - min(use, max(left, 0))
		js.ZhenQiGain += use - fromBank
		js.ZhenQiBank -= fromBank
	}

	// 升层循环。进入进度的净增量＝(末进度−初进度)＋升层消耗的各层所需量；
	// 没进进度的部分（被门挡住、满层）：占额度的退回额度来源，不占的直接丢。
	before := fill
	fill += use
	out := Accrual{Meridian: js.Cur, Applied: use, FromBank: fromBank}
	view := s.View(st)
	var spent int64
	for {
		lv := m.LevelOf(level)
		if lv.Total <= 0 || level >= m.MaxLevel {
			// 数据满层或曲线缺这一层：不再吸纳。
			fill = 0
			out.Capped = level >= m.MaxLevel
			break
		}
		if fill < int64(lv.Total) {
			break
		}
		if !s.cat().Satisfied(view, lv.Gate) {
			fill = int64(lv.Total) // 攒够了但穴位没开：停在这一层
			out.Capped = true
			break
		}
		fill -= int64(lv.Total)
		spent += int64(lv.Total)
		level++
		out.Leveled = true
	}
	gained := (fill - before) + spent
	if free {
		out.Applied = max(gained, 0) // 没扣额度，也就没有可退的
	} else {
		s.refund(st, &out, use-gained)
	}
	row.Fill = int(fill)
	s.ApplyLevelRow(row, m, level)
	out.Level, out.Fill, out.Total = level, int32(fill), int32(row.Total)
	out.QuotaLeft = max(quota+js.ZhenQiExtra-js.ZhenQiGain, 0)
	return out
}

// refund 没进进度的真气退回：先退累积额度（最多本次取自累积的量），再退今日
// 已得；Applied / FromBank 相应减掉——银行是持久额度，优先保住。
func (s *System) refund(st *rolestate.RoleState, out *Accrual, n int64) {
	if n <= 0 {
		return
	}
	js := &st.JingMaiState
	if n > out.Applied {
		n = out.Applied
	}
	fromBank := min(n, out.FromBank)
	js.ZhenQiBank += fromBank
	js.ZhenQiGain -= n - fromBank
	out.FromBank -= fromBank
	out.Applied -= n
}

// atCap 这条经脉是否已修到当前上限：数据满层（或曲线缺行），或进度已攒够
// 这一层的量但过关条件不满足。at 是此时进度应停的量（满层 0、卡门＝该层
// 所需量）。
func (s *System) atCap(st *rolestate.RoleState, m *jingmaidata.Meridian, level int32, fill int64) (bool, int64) {
	lv := m.LevelOf(level)
	if lv.Total <= 0 || level >= m.MaxLevel {
		return true, 0
	}
	if fill >= int64(lv.Total) && !s.cat().Satisfied(s.View(st), lv.Gate) {
		return true, int64(lv.Total)
	}
	return false, 0
}
