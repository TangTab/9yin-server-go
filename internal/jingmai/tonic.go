// tonic.go 服用珍宝（奇珍）。规则与数据见 internal/jingmaidata/tonic.go；这里
// 只做状态变更：
//
//	一次服用（count 件）＝每件对各属性滚一次：roll ∈ [1, 该档该属性的值]
//	  碎银档：已获得效果 = roll（随机替换，可能降低）
//	  银子档：已获得效果 = max(原值, roll)（只替换为更好的）
//
// 官服样本（完整引导-女 t=640.68）：新号对丹田服用雪莲子（碎银）→
// plug_record 行 ("StaAdd", 4, "qizhen_0101")。随机分布数据里没有，按
// [1, 最大档值] 均匀取整——待真机对拍。
package jingmai

import (
	"errors"
	"math/rand"

	"github.com/lizhanyin/9yin-server-go/internal/jingmaidata"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

// 珍宝规则错误。
var (
	ErrTonicUnknown = errors.New("jingmai: 没有这件珍宝")
	ErrTonicCount   = errors.New("jingmai: 珍宝数量须为正")
	ErrTonicStage   = errors.New("jingmai: 当前条件下没有可用的珍宝效果档")
	ErrTonicCond    = errors.New("jingmai: 不满足这件珍宝的使用条件")
)

// TonicResult 一次服用的结果。
type TonicResult struct {
	Tonic *jingmaidata.Tonic
	// MaxStep 本次服用的最大档。
	MaxStep int32
	// Values 服用后各属性的已获得效果。
	Values map[string]int64
	// Rolls 本次各属性最后一次滚出的值。
	Rolls map[string]int64
	// Changed 是否改变了已获得效果。
	Changed bool
}

// TonicValue 经脉行上某条珍宝记录的当前值（没有记录 ok=false）。
func TonicValue(st *rolestate.RoleState, jingmai, prop string) (int64, bool) {
	for i := range st.JingMaiState.Tonics {
		rec := &st.JingMaiState.Tonics[i]
		if rec.JingMai == jingmai && rec.Prop == prop {
			return rec.Value, true
		}
	}
	return 0, false
}

// CheckTonic 服用前的预检：珍宝存在、经脉已开通、使用条件满足、当前条件下
// 有可用档。返回珍宝定义与本次的最大档。宿主先预检再扣钱扣件，最后才
// UseTonic（内部同样预检）。
func (s *System) CheckTonic(st *rolestate.RoleState, item, tier string) (*jingmaidata.Tonic, int32, error) {
	t, ok := s.cat().Tonic(item)
	if !ok {
		return nil, 0, ErrTonicUnknown
	}
	if Row(st, t.JingMai) == nil {
		return t, 0, ErrNotOpen
	}
	view := s.View(st)
	for _, cond := range t.UseCondition {
		if !s.cat().Satisfied(view, cond) {
			return t, 0, ErrTonicCond
		}
	}
	step, ok := s.cat().TonicMaxStep(view, t.JingMai, item, tier)
	if !ok {
		return t, 0, ErrTonicStage
	}
	return t, step, nil
}

// UseTonic 对珍宝绑定的经脉服用 count 件。预检不过不改变任何状态：经脉未
// 开通 ErrNotOpen；使用条件不满足 ErrTonicCond；当前条件下没有可用档
// ErrTonicStage。
func (s *System) UseTonic(st *rolestate.RoleState, item, tier string, count int) (TonicResult, error) {
	t, step, err := s.CheckTonic(st, item, tier)
	if err != nil {
		return TonicResult{}, err
	}
	if count <= 0 {
		return TonicResult{}, ErrTonicCount
	}
	out := TonicResult{Tonic: t, MaxStep: step, Values: map[string]int64{}, Rolls: map[string]int64{}}
	keepBetter := tier != jingmaidata.TierSuiYin
	for use := 0; use < count; use++ {
		for _, prop := range t.Props {
			maxVal, ok := s.cat().StepValue(step, prop)
			if !ok || maxVal < 1 {
				continue
			}
			roll := 1 + s.int63n(int64(maxVal))
			cur, _ := TonicValue(st, t.JingMai, prop)
			next := roll
			if keepBetter && cur > next {
				next = cur
			}
			out.Rolls[prop] = roll
			out.Values[prop] = next
			if next != cur {
				out.Changed = true
			}
			setTonicRecord(st, t.JingMai, prop, next, item)
		}
	}
	return out, nil
}

func setTonicRecord(st *rolestate.RoleState, jingmai, prop string, value int64, item string) {
	js := &st.JingMaiState
	for i := range js.Tonics {
		rec := &js.Tonics[i]
		if rec.JingMai == jingmai && rec.Prop == prop {
			rec.Value, rec.Item = value, item
			return
		}
	}
	js.Tonics = append(js.Tonics, rolestate.TonicRecord{JingMai: jingmai, Prop: prop, Value: value, Item: item})
}

func (s *System) int63n(n int64) int64 {
	if n <= 1 {
		return 0
	}
	if s != nil && s.Rand != nil {
		return s.Rand(n)
	}
	return rand.Int63n(n)
}
