package fssoloworld

import (
	"sync/atomic"
	"testing"
	"time"
)

// materializePlayer 在线、有档、还没进过场景视口的测试玩家。
func materializePlayer(s *Server, conn uint32) *Player {
	pl := s.players.AddPlayer(conn, 1, "tester")
	s.players.SetPlayerState(pl, PlOnline)
	pl.haveRoleState = true
	pl.roleState.Resource = "born03"
	return pl
}

// materialized 物化落地没（sceneNPCEnter 落地才有场景键）。
func materialized(pl *Player) bool {
	pl.npcMu.Lock()
	defer pl.npcMu.Unlock()
	return pl.npcScene != ""
}

// waitMaterialized 等物化落地，上限内没等到返回 false。
func waitMaterialized(pl *Player, limit time.Duration) bool {
	deadline := time.Now().Add(limit)
	for !materialized(pl) && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	return materialized(pl)
}

// pendingOf 这个连接的物化挂账（nil＝没有）。
func pendingOf(pl *Player) *npcPending {
	npcPendingMu.Lock()
	defer npcPendingMu.Unlock()
	return npcPendingSet[pl.Conn1]
}

func TestMaterializeOnActivity(t *testing.T) {
	s := newNpcTestServer(t)
	t.Setenv("NINEYIN_NPC_DEFER_MS", "0") // 下限关掉：首条活动消息一到就发
	pl := materializePlayer(s, 9)
	s.npcMaterializeArm(pl)
	s.npcMaterializeOnActivity(pl) // 首触
	if p := pendingOf(pl); p != nil {
		t.Fatalf("挂账未清: conn %d 仍在待物化集", pl.Conn1)
	}
	if !materialized(pl) {
		t.Fatal("首条活动消息到了、下限为 0：应已物化")
	}
	// 二触幂等（不应重发——以 trace 观察为准，此处只验证不炸）。
	s.npcMaterializeOnActivity(pl)
	time.Sleep(100 * time.Millisecond)
}

// 官服口径：首批 NPC 在 ClientReady 后 1.04–1.10 秒才建，不跟着头几条活动消息
// 走——屏障到了也不发，下限到了才发（这里把下限调短）。
func TestMaterializeWaitsOfficialDelay(t *testing.T) {
	s := newNpcTestServer(t)
	t.Setenv("NINEYIN_NPC_DEFER_MS", "400")
	pl := materializePlayer(s, 19)
	armed := time.Now()
	s.npcMaterializeArm(pl)
	s.npcMaterializeOnActivity(pl)
	if materialized(pl) {
		t.Fatal("首条活动消息一到就物化了（官服是 ClientReady 后约 1.06 秒）")
	}
	if p := pendingOf(pl); p == nil || !p.timer {
		t.Fatal("屏障过了、下限没到：账应还在并排好到点的定时器")
	}
	if !waitMaterialized(pl, 3*time.Second) {
		t.Fatal("下限到了没物化")
	}
	if early := 350*time.Millisecond - time.Since(armed); early > 0 {
		t.Fatalf("比下限早物化了 %s", early)
	}
	if p := pendingOf(pl); p != nil {
		t.Fatalf("物化后账应撤: conn %d 仍在待物化集", pl.Conn1)
	}
}

// 下限没到人就下线：到点不再物化（已移除的玩家物化会在别人屏幕上留下拆不掉的对象）。
func TestMaterializeDelayLogoutBeforeDue(t *testing.T) {
	s := newNpcTestServer(t)
	t.Setenv("NINEYIN_NPC_DEFER_MS", "300")
	pl := materializePlayer(s, 29)
	s.npcMaterializeArm(pl)
	s.npcMaterializeOnActivity(pl)
	s.playerLeave(pl)
	time.Sleep(600 * time.Millisecond)
	if materialized(pl) {
		t.Fatal("下线后到点仍物化了")
	}
	if p := pendingOf(pl); p != nil {
		t.Fatalf("下线应撤账: conn %d 仍在待物化集", pl.Conn1)
	}
}

// 下限没到同一连接重新进场：旧账的定时器到点不动新账——新的一笔按它自己的下限走。
func TestMaterializeDelayRearmOnSameConn(t *testing.T) {
	s := newNpcTestServer(t)
	t.Setenv("NINEYIN_NPC_DEFER_MS", "1000")
	pl := materializePlayer(s, 59)
	s.npcMaterializeArm(pl)
	s.npcMaterializeOnActivity(pl) // 旧账的定时器：挂账后 1.0 秒
	time.Sleep(600 * time.Millisecond)
	rearmed := time.Now()
	s.npcMaterializeArm(pl) // 重新进场：下限从现在起再算 1.0 秒
	s.npcMaterializeOnActivity(pl)
	// 旧定时器到点（距第一次挂账 1.0 秒＝距重新挂账约 0.4 秒）之后再看：新账的下限
	//（距重新挂账 1.0 秒）还没到。
	time.Sleep(time.Until(rearmed.Add(550 * time.Millisecond)))
	if materialized(pl) {
		t.Fatal("旧账的定时器到点把重新进场的新账提前发了")
	}
	if p := pendingOf(pl); p == nil || !p.notBefore.After(rearmed.Add(500*time.Millisecond)) {
		t.Fatal("重新挂账应换一笔新的（下限从重新挂账起算）")
	}
	if !waitMaterialized(pl, 3*time.Second) {
		t.Fatal("新账下限到了没物化")
	}
	if early := 800*time.Millisecond - time.Since(rearmed); early > 0 {
		t.Fatalf("新账比自己的下限早物化了 %s", early)
	}
}

// 下限只管真人：AI 玩家没有客户端要等，挂账即可发。
func TestMaterializeDelayNotForBots(t *testing.T) {
	s := newNpcTestServer(t)
	t.Setenv("NINEYIN_NPC_DEFER_MS", "600")
	human := materializePlayer(s, 39)
	s.npcMaterializeArm(human)
	if p := pendingOf(human); p == nil || time.Until(p.notBefore) < 500*time.Millisecond {
		t.Fatal("真人的账应把物化压到 ClientReady 后约 600 毫秒")
	}
	bot := materializePlayer(s, 49)
	bot.bot = &botState{}
	s.npcMaterializeArm(bot)
	if p := pendingOf(bot); p == nil || time.Until(p.notBefore) > 0 {
		t.Fatal("AI 玩家的账不该压")
	}
}

// 缺省下限＝官服口径；写坏的值回落缺省。
func TestMaterializeDelayDefault(t *testing.T) {
	t.Setenv("NINEYIN_NPC_DEFER_MS", "")
	if got := npcMaterializeDelay(); got != 1060*time.Millisecond {
		t.Fatalf("缺省下限 = %s，要 1060ms", got)
	}
	for _, bad := range []string{"-5", "abc"} {
		t.Setenv("NINEYIN_NPC_DEFER_MS", bad)
		if got := npcMaterializeDelay(); got != 1060*time.Millisecond {
			t.Fatalf("下限 %q 应回落缺省，得到 %s", bad, got)
		}
	}
	t.Setenv("NINEYIN_NPC_DEFER_MS", " 250 ")
	if got := npcMaterializeDelay(); got != 250*time.Millisecond {
		t.Fatalf("下限 250 应得 250ms，得到 %s", got)
	}
}

// TestStopCancelsRealTimers 真实时钟定时器的回调拿着 Server 和玩家（30s 物化兜底、
// 选靶看门狗）：停服不撤销，整台 Server 连同 Lua 宿主（约 80MB）被钉到到点，世界包
// 测试内存随之堆高（server.go afterReal）。
func TestStopCancelsRealTimers(t *testing.T) {
	s := newNpcTestServer(t)
	s.npcMaterializeArm(materializePlayer(s, 59))
	var fired atomic.Bool
	s.afterReal(20*time.Millisecond, func() { fired.Store(true) })
	s.Stop()
	if n := len(s.realTimers); n != 0 {
		t.Fatalf("停服后仍有 %d 个在途真实时钟定时器：回调拿着 Server，整台被钉到到点", n)
	}
	time.Sleep(60 * time.Millisecond)
	if fired.Load() {
		t.Fatal("停服后真实时钟定时器仍到点")
	}
}
