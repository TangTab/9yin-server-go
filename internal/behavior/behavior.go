// Package behavior 极小行为树（docs/combat/行为树系统设计书.md）：零依赖、代码
// 定义树。AI 玩家（fssoloworld/bot.go）在用；NPC 战斗决策接同一套（设计书 P2）。
//
// 语义：
//   - 组合节点是反应式的：每拍从第一个子节点重走，前面的条件叶每拍复检。子节点
//     返回 Running 只表示「动作还在进行」，不再表示「跳过前面的条件」。
//   - 抢占即停：排在前面的分支一成立，在跑的分支当拍让位——组合节点收掉自己
//     上一个在跑的子节点（Haltable.Halt），组合和装饰节点把自己的在跑子节点往下
//     收，一直传到叶子。
//   - Halt 只回收资源（计时、占用），不撤意图：意图是保持型的，由下一拍在跑的
//     叶子重新声明（收步也一样——站定叶自己会收）。
//   - 钟由宿主给：Tree.Tick(bb, now) 的 now 装饰器才看（宿主传 combatNow，测试
//     可拨），包内不碰 time.Now。
//   - 一次性动作写成「确保型」（已经有了就成功）——反应式组合下，前面的子节点
//     每拍都会重走。
//
// shortcut: 节点状态（冷却、在跑的下标）存在节点自身，每个智能体各建一棵树、
// 定义不共享；上千个同时醒着的战斗体再拆成「共享定义＋逐个运行态」。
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

// Tree 一个智能体的树：根节点＋拍序号。Tick 把自己当上下文传下去——叶子取
// Now / Seq，组合节点经 halt 收子节点。
type Tree[B any] struct {
	root Node[B]
	Now  time.Time // 本拍时刻（宿主给）
	Seq  uint64    // 拍序号，从 1 起
}

// New 建一棵树（每个智能体各建一份）。
func New[B any](root Node[B]) *Tree[B] { return &Tree[B]{root: root} }

// Tick 走一拍。
func (t *Tree[B]) Tick(bb B, now time.Time) Status {
	t.Now, t.Seq = now, t.Seq+1
	return t.root.Tick(t, bb)
}

// halt 收一个节点：有要收的东西（Haltable）才调它的 Halt。
func (t *Tree[B]) halt(n Node[B], bb B) {
	if h, ok := n.(Haltable[B]); ok {
		h.Halt(t, bb)
	}
}

// Node 行为树节点。B 是黑板类型（宿主自定）。
type Node[B any] interface {
	Tick(c *Tree[B], bb B) Status
}

// Haltable 有在跑的子节点或计时的节点：被抢占时上级调它的 Halt。宿主自己写的
// 叶子要收资源，实现它即可。
type Haltable[B any] interface {
	Halt(c *Tree[B], bb B)
}

// ---- 组合（反应式） ----

// Sequence 每拍从第一个子节点重走，全成功才成功；子节点 Running 则本拍 Running，
// 下拍仍从第一个子节点重走（前面的条件每拍复检）；任一子 Failure 即 Failure。
type Sequence[B any] struct {
	nodes   []Node[B]
	running int // 上一拍在跑的子节点下标；-1＝没有
}

// Seq 构造 Sequence。
func Seq[B any](nodes ...Node[B]) *Sequence[B] { return &Sequence[B]{nodes: nodes, running: -1} }

// Tick 一拍。
func (s *Sequence[B]) Tick(t *Tree[B], bb B) Status {
	for i, n := range s.nodes {
		st := n.Tick(t, bb)
		if st == Success && i < s.running {
			continue // 在跑的兄弟在后面：它前面的条件都还成立
		}
		if i < s.running {
			t.halt(s.nodes[s.running], bb) // 走不到它了：当拍让位
		}
		s.running = -1
		switch st {
		case Running:
			s.running = i
			return Running
		case Failure:
			return Failure
		}
	}
	return Success
}

// Halt 收掉在跑的子节点。
func (s *Sequence[B]) Halt(t *Tree[B], bb B) {
	if s.running >= 0 {
		i := s.running
		s.running = -1
		t.halt(s.nodes[i], bb)
	}
}

// Selector 每拍从第一个子节点重试，第一个成功的即成功；子节点 Running 则本拍
// Running，下拍仍从第一个子节点重试（排在前面的分支一成立就抢占）；全部 Failure
// 才 Failure。
type Selector[B any] struct {
	nodes   []Node[B]
	running int
}

// Sel 构造 Selector。
func Sel[B any](nodes ...Node[B]) *Selector[B] { return &Selector[B]{nodes: nodes, running: -1} }

// Tick 一拍。
func (s *Selector[B]) Tick(t *Tree[B], bb B) Status {
	for i, n := range s.nodes {
		st := n.Tick(t, bb)
		if st == Failure && i < s.running {
			continue // 前面的分支都还不成立
		}
		if i < s.running {
			t.halt(s.nodes[s.running], bb) // 前面的分支成立了：在跑的那个让位
		}
		s.running = -1
		switch st {
		case Running:
			s.running = i
			return Running
		case Success:
			return Success
		}
	}
	return Failure
}

// Halt 收掉在跑的子节点。
func (s *Selector[B]) Halt(t *Tree[B], bb B) {
	if s.running >= 0 {
		i := s.running
		s.running = -1
		t.halt(s.nodes[i], bb)
	}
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
func (c *Cooldown[B]) Tick(t *Tree[B], bb B) Status {
	if !c.last.IsZero() && t.Now.Sub(c.last) < c.d {
		return Failure
	}
	st := c.node.Tick(t, bb)
	if st == Success {
		c.last = t.Now
	}
	return st
}

// Halt 转给在跑的子节点。
func (c *Cooldown[B]) Halt(t *Tree[B], bb B) { t.halt(c.node, bb) }

// Throttle 限频：子节点至多每 d 走一次，间隔内整体 Failure（不 Tick 子节点）。
type Throttle[B any] struct {
	d    time.Duration
	node Node[B]
	next time.Time // 最早下一次走子节点的时刻
}

// Every 构造 Throttle。
func Every[B any](d time.Duration, node Node[B]) *Throttle[B] {
	return &Throttle[B]{d: d, node: node}
}

// Tick 一拍。
func (x *Throttle[B]) Tick(t *Tree[B], bb B) Status {
	if t.Now.Before(x.next) {
		return Failure
	}
	x.next = t.Now.Add(x.d)
	return x.node.Tick(t, bb)
}

// Halt 转给在跑的子节点。
func (x *Throttle[B]) Halt(t *Tree[B], bb B) { t.halt(x.node, bb) }

// Timeout 子节点累计 Running 超过 d → Failure（收掉子节点）；子落定即透传并复位。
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
func (x *Timeout[B]) Tick(t *Tree[B], bb B) Status {
	if x.begin.IsZero() {
		x.begin = t.Now
	}
	if t.Now.Sub(x.begin) >= x.d {
		x.Halt(t, bb)
		return Failure
	}
	st := x.node.Tick(t, bb)
	if st != Running {
		x.begin = time.Time{}
	}
	return st
}

// Halt 被抢占或超时：计时作废，收掉子节点。
func (x *Timeout[B]) Halt(t *Tree[B], bb B) {
	x.begin = time.Time{}
	t.halt(x.node, bb)
}

// Retry 子 Failure 时当拍重试，至多追加 n 次；Running / Success 透传。
type Retry[B any] struct {
	n    int
	node Node[B]
}

// Retrying 构造 Retry。
func Retrying[B any](n int, node Node[B]) *Retry[B] { return &Retry[B]{n: n, node: node} }

// Tick 一拍。
func (r *Retry[B]) Tick(t *Tree[B], bb B) Status {
	st := r.node.Tick(t, bb)
	for extra := 0; st == Failure && extra < r.n; extra++ {
		st = r.node.Tick(t, bb)
	}
	return st
}

// Halt 转给在跑的子节点。
func (r *Retry[B]) Halt(t *Tree[B], bb B) { t.halt(r.node, bb) }

// Inverter 翻转 Success / Failure；Running 透传。
type Inverter[B any] struct{ node Node[B] }

// Not 构造 Inverter。
func Not[B any](node Node[B]) *Inverter[B] { return &Inverter[B]{node: node} }

// Tick 一拍。
func (i *Inverter[B]) Tick(t *Tree[B], bb B) Status {
	switch i.node.Tick(t, bb) {
	case Success:
		return Failure
	case Failure:
		return Success
	}
	return Running
}

// Halt 转给在跑的子节点。
func (i *Inverter[B]) Halt(t *Tree[B], bb B) { t.halt(i.node, bb) }

// ---- 叶 ----

// Cond 条件叶（纯读）。
type Cond[B any] func(bb B) bool

// Tick 一拍。
func (f Cond[B]) Tick(_ *Tree[B], bb B) Status {
	if f(bb) {
		return Success
	}
	return Failure
}

// If 构造条件叶（泛型函数类型的转换要显式实例化，包一层推断）。
func If[B any](f func(B) bool) Node[B] { return Cond[B](f) }

// Act 动作叶，当拍落定（Success / Failure）。要跨拍的动作由宿主写成实现 Node 的
// 结构体、返回 Running，要收尾再加 Haltable。
type Act[B any] func(bb B) Status

// Tick 一拍。
func (f Act[B]) Tick(_ *Tree[B], bb B) Status { return f(bb) }

// Do 构造动作叶。
func Do[B any](f func(B) Status) Node[B] { return Act[B](f) }
