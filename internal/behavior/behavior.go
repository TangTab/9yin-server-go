// Package behavior 极小行为树（docs/combat/AI玩家设计书.md §4.7）：零依赖、
// 代码定义树。挂 AI 玩家（fssoloworld/bot.go）的决策拍上用。
//
// 语义：
//   - Success / Failure 即时；
//   - Running＝本拍已发出消息、在等结果——记忆式组合节点下拍从该子节点续跑，
//     不是每拍从头重试（动作叶重发消息会刷屏）。
//
// 用法上的一条硬约束（fssoloworld/bot.go 踩过）：**续跑不会再经过前面的条件
// 叶**。高频拍（200ms）的树上，一段动作返回 Running 期间，它前面的「队长走了
// / 血量见底 / 目标拉远」全部不复检。要么动作叶自己每拍复核完成条件（自终止），
// 要么干脆不让动作返回 Running、把树当「每拍从根重判的检查表」用——AI 玩家的
// 两棵树用的是后者。
//
// 装饰器（Cooldown / Timeout）走墙钟 time.Now，不走宿主的战斗时钟：需要拨钟
// 测试的树别用它们（AI 玩家在自己的会话态里按 combatNow 记时刻）。
//
// 约束：Tick 全部在事件循环上调用；叶只读黑板、最多发一两条消息。
package behavior

import "time"

// Status 一拍的结果。
type Status uint8

const (
	Success Status = iota
	Failure
	Running
)

// Node 行为树节点。B 是黑板类型（宿主自定）。
type Node[B any] interface {
	Tick(bb B) Status
}

// ---- 组合 ----

// Sequence 依次全成功才成功；子 Running 则本拍 Running、下拍从该子续跑；
// 任一子 Failure 即整体 Failure（游标复位）。
type Sequence[B any] struct {
	nodes  []Node[B]
	cursor int
}

// Seq 构造 Sequence。
func Seq[B any](nodes ...Node[B]) *Sequence[B] { return &Sequence[B]{nodes: nodes} }

// Tick 一拍。
func (s *Sequence[B]) Tick(bb B) Status {
	for s.cursor < len(s.nodes) {
		switch s.nodes[s.cursor].Tick(bb) {
		case Running:
			return Running
		case Failure:
			s.cursor = 0
			return Failure
		}
		s.cursor++
	}
	s.cursor = 0
	return Success
}

// Selector 依次试，第一个成功的即成功；子 Running 则本拍 Running、下拍从该
// 子续跑（子最终 Failure 后继续试后面的兄弟）；全部 Failure 才 Failure。
type Selector[B any] struct {
	nodes  []Node[B]
	cursor int
}

// Sel 构造 Selector。
func Sel[B any](nodes ...Node[B]) *Selector[B] { return &Selector[B]{nodes: nodes} }

// Tick 一拍。
func (s *Selector[B]) Tick(bb B) Status {
	for s.cursor < len(s.nodes) {
		switch s.nodes[s.cursor].Tick(bb) {
		case Running:
			return Running
		case Failure:
			s.cursor++
		default:
			s.cursor = 0
			return Success
		}
	}
	s.cursor = 0
	return Failure
}

// ---- 装饰 ----

// Cooldown 门闸：距上次子节点 Success 不足 d 时整体 Failure（不 Tick 子节点）。
type Cooldown[B any] struct {
	d    time.Duration
	node Node[B]
	last time.Time
}

// Cool 构造 Cooldown。
func Cool[B any](d time.Duration, node Node[B]) *Cooldown[B] {
	return &Cooldown[B]{d: d, node: node}
}

// Tick 一拍。
func (c *Cooldown[B]) Tick(bb B) Status {
	now := time.Now()
	if !c.last.IsZero() && now.Sub(c.last) < c.d {
		return Failure
	}
	st := c.node.Tick(bb)
	if st == Success {
		c.last = now
	}
	return st
}

// Timeout 子节点累计 Running 超过 d → Failure（计时复位）；子落定即透传并复位。
type Timeout[B any] struct {
	d     time.Duration
	node  Node[B]
	begin time.Time
}

// Within 构造 Timeout。
func Within[B any](d time.Duration, node Node[B]) *Timeout[B] {
	return &Timeout[B]{d: d, node: node}
}

// Tick 一拍。
func (t *Timeout[B]) Tick(bb B) Status {
	if t.begin.IsZero() {
		t.begin = time.Now()
	}
	if time.Since(t.begin) >= t.d {
		t.begin = time.Time{}
		return Failure
	}
	st := t.node.Tick(bb)
	if st != Running {
		t.begin = time.Time{}
	}
	return st
}

// Retry 子 Failure 时当拍重试，至多追加 n 次；Running / Success 透传。
type Retry[B any] struct {
	n    int
	node Node[B]
}

// Retrying 构造 Retry。
func Retrying[B any](n int, node Node[B]) *Retry[B] { return &Retry[B]{n: n, node: node} }

// Tick 一拍。
func (r *Retry[B]) Tick(bb B) Status {
	st := r.node.Tick(bb)
	for extra := 0; st == Failure && extra < r.n; extra++ {
		st = r.node.Tick(bb)
	}
	return st
}

// Inverter 翻转 Success / Failure；Running 透传。
type Inverter[B any] struct{ node Node[B] }

// Not 构造 Inverter。
func Not[B any](node Node[B]) *Inverter[B] { return &Inverter[B]{node: node} }

// Tick 一拍。
func (i *Inverter[B]) Tick(bb B) Status {
	switch i.node.Tick(bb) {
	case Success:
		return Failure
	case Failure:
		return Success
	}
	return Running
}

// ---- 叶 ----

// Cond 条件叶（纯读）。
type Cond[B any] func(bb B) bool

// Tick 一拍。
func (f Cond[B]) Tick(bb B) Status {
	if f(bb) {
		return Success
	}
	return Failure
}

// If 构造条件叶（泛型函数类型的转换要显式实例化，包一层推断）。
func If[B any](f func(B) bool) Node[B] { return Cond[B](f) }

// Act 动作叶：返回 Running 表示已发消息、等结果。
type Act[B any] func(bb B) Status

// Tick 一拍。
func (f Act[B]) Tick(bb B) Status { return f(bb) }

// Do 构造动作叶。
func Do[B any](f func(B) Status) Node[B] { return Act[B](f) }
