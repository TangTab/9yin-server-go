package fssoloworld

// serialize.go 玩家状态的串行化：把事件循环之外的协程要做的、会碰玩家状态
// （roleState / jingMai / 面板缓存等）的工作投回 reactor 事件循环。
//
// 为什么是投递而不是互斥锁（2026-11-29 用户裁决「加锁」后的落地形态）：
// roleContext 在持有 combat.mu 时被调（ensureLiveLocked、npcResolveHit、
// combatTick、jingMaiBonusChanged 等 8 条路径），sendRoleSave 有 47 处调用且
// 在 taskMu 段内被调——新的 stateMu 必须是最外层锁，而 combat.mu →
// roleContext 这条既有序列会直接倒序死锁，handler 层加锁又会自死锁
// （handleJingMaiActive → jingMaiBonusChanged → playerMaxMP → playerPanel →
// roleContext）。reactor 的设计本就是「单线程派发、业务侧免锁」，投回去等价
// 于「每玩家一把大锁」而没有锁序问题。
//
// 事件循环没启动（测试基建的 ManualTick server）时就地执行——与 Start 不启
// ticker 同一口径，否则测试里直接调 handler 与投递后的回调会并行。

import (
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/reactor"
)

// onEventLoop 在事件循环上执行 fn；事件循环没在跑（未启动 / 已停）就地执行。
// 返回是否投递（false＝就地执行了）。nil 安全。
func (s *Server) onEventLoop(fn func()) bool {
	if fn == nil {
		return false
	}
	if r := s.reactorOf(); r != nil && r.Running() {
		r.Post(fn)
		return true
	}
	fn()
	return false
}

// reactorOf server 的 reactor（可能为 nil：测试基建 / 未 Start）。
func (s *Server) reactorOf() *reactor.Reactor {
	if s == nil {
		return nil
	}
	return s.r
}

// onEventLoopSync 在事件循环上执行 fn 并等它返回（echo 维护口的 GM 命令用：
// 命令体把应答同步写回连接，投递后必须等它跑完）。等待上限 timeout：事件
// 循环卡住时不能把维护口一起拖死——超时只记日志返回（fn 仍会在事件循环上
// 跑完，只是调用方不再等）。事件循环没在跑就地执行。返回是否等到了完成。
func (s *Server) onEventLoopSync(timeout time.Duration, fn func()) bool {
	if fn == nil {
		return false
	}
	r := s.reactorOf()
	if r == nil || !r.Running() {
		fn()
		return true
	}
	done := make(chan struct{})
	r.Post(func() {
		defer close(done)
		fn()
	})
	select {
	case <-done:
		return true
	case <-time.After(timeout):
		s.trace("serialize: 事件循环 %s 内未执行完投递的维护命令（仍在队列里）", timeout)
		return false
	}
}
