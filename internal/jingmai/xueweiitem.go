// xueweiitem.go 穴位道具的规则（「灵枢遗策·<穴名>」/「穴位-<穴名>N」，目录
// jingmaidata.XueWeiItem）：右键使用 → 目标穴位状态对得上 → 使用条件全满足 →
// 修为够扣 → 扣修为、打通穴位或升融汇重。
//
// 预检顺序（任一步不过即拒，不动状态）：
//
//	道具在目录里、目标穴位也在目录里
//	开穴件：穴位未打通；升重件：穴位已打通且融汇重恰为 ModifyLevel−1（只升不降、
//	        不能跳重——阳维的链是 1→2→3→4 串行的）
//	UseCondition 逐条满足（经脉开通 / 到层、前置穴位的融汇重…；无法求值的条件按
//	                    不满足）
//	修为余额 ≥ CostFac
//
// 状态检查排在条件前面：条件位是权威闸门，但「已打通 / 没打通」这两种最常见的
// 拒因由状态给出更具体的错误（宿主据此回「此穴位已开通」而不是笼统的条件不满足）；
// 阳维那 24 件的条件本身也是这两个状态的改写（未打通 / 恰 N−1 重），两种顺序判定
// 结果一致。没写条件的行（普通开穴件 240 件里 87 件：十二正经 / 丹田 / 经筋）全靠
// 状态检查把关。
//
// 落账（UseXueWeiItem）：修为 −CostFac；开穴件把穴位接进 JingMaiState.XueWei
// （View44 追加行、武技点上限随之长）；升重件写 JingMaiState.XueWeiRonghui。
package jingmai

import (
	"errors"

	"github.com/lizhanyin/9yin-server-go/internal/jingmaidata"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

// 穴位道具的规则错误（宿主按类型回提示：errors.As / errors.Is）。
var (
	ErrXueWeiItemUnknown = errors.New("jingmai: 经脉目录里没有这件穴位道具（或它的目标穴位）")
	ErrXueWeiOpened      = errors.New("jingmai: 穴位已打通")
	ErrXueWeiNotOpen     = errors.New("jingmai: 穴位未打通，不能升融汇重")
	ErrXueWeiLevel       = errors.New("jingmai: 穴位融汇重与道具不符")
	ErrNoFaculty         = errors.New("jingmai: 修为不足")
)

// CondError 使用条件不满足：ID＝第一个不满足的条件号。
type CondError struct{ ID string }

func (e *CondError) Error() string { return "jingmai: 使用条件 " + e.ID + " 不满足" }

// XueWeiItemUse 一次穴位道具使用的预检 / 落账结果。
type XueWeiItemUse struct {
	// Item 道具定义。
	Item *jingmaidata.XueWeiItem
	// Open 本次打通穴位。
	Open bool
	// Raise 升到的融汇重（升重件；0＝本次不升）。
	Raise int32
	// Cost 扣掉的修为。
	Cost int64
}

// CheckXueWeiItem 预检一件穴位道具现在能不能用（不动状态）。能用于给出落账后
// 的样子（开哪一穴 / 升到第几重 / 扣多少修为）。
func (s *System) CheckXueWeiItem(st *rolestate.RoleState, id string) (XueWeiItemUse, error) {
	item, ok := s.cat().XueWeiItem(id)
	if !ok {
		return XueWeiItemUse{}, ErrXueWeiItemUnknown
	}
	if _, known := s.cat().Acupoint(item.XueWei); !known {
		return XueWeiItemUse{}, ErrXueWeiItemUnknown
	}
	use := XueWeiItemUse{Item: item, Cost: item.CostFac}
	if item.ModifyType == jingmaidata.XueWeiItemRaise {
		if !HasXueWei(st, item.XueWei) {
			return XueWeiItemUse{}, ErrXueWeiNotOpen
		}
		if RonghuiLevelOf(st, item.XueWei) != item.ModifyLevel-1 {
			return XueWeiItemUse{}, ErrXueWeiLevel
		}
		use.Raise = item.ModifyLevel
	} else {
		if HasXueWei(st, item.XueWei) {
			return XueWeiItemUse{}, ErrXueWeiOpened
		}
		use.Open = true
	}
	view := s.View(st)
	for _, cond := range item.UseCondition {
		if !view.Satisfied(cond) {
			return XueWeiItemUse{}, &CondError{ID: cond}
		}
	}
	if int64(st.Faculty) < use.Cost {
		return XueWeiItemUse{}, ErrNoFaculty
	}
	return use, nil
}

// UseXueWeiItem 穴位道具落账：扣修为，打通穴位 / 升融汇重。预检不过原样返回
// 错误、不动状态。
func (s *System) UseXueWeiItem(st *rolestate.RoleState, id string) (XueWeiItemUse, error) {
	use, err := s.CheckXueWeiItem(st, id)
	if err != nil {
		return use, err
	}
	st.Faculty -= int32(use.Cost)
	if !use.Open {
		if st.JingMaiState.XueWeiRonghui == nil {
			st.JingMaiState.XueWeiRonghui = map[string]int32{}
		}
		st.JingMaiState.XueWeiRonghui[use.Item.XueWei] = use.Raise
		return use, nil
	}
	st.JingMaiState.XueWei = append(st.JingMaiState.XueWei, use.Item.XueWei)
	return use, nil
}
