package fssoloworld

// npc_test.go 场景 NPC 帧族测试（构建产物在仓根 testdata/ini，cwd 探测
// ../../testdata 命中；npcfeed 数据根同链）。

import (
	"encoding/binary"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/bufftrigger"
	"github.com/lizhanyin/9yin-server-go/internal/npcfeed"
	"github.com/lizhanyin/9yin-server-go/internal/reactor"
)

func newNpcTestServer(t *testing.T) *Server {
	t.Helper()
	// 用例结束后丢弃迟到的日志：各类定时器会比用例活得久，整套用例跑过
	// 数秒后回调再 t.Logf 即 panic（选靶看门狗另在 newNpcTestServerLogf
	// 里调长，免得迟到的 m26 落进别的用例）。
	var mu sync.Mutex
	done := false
	t.Cleanup(func() {
		mu.Lock()
		done = true
		mu.Unlock()
	})
	return newNpcTestServerLogf(t, func(format string, args ...any) {
		mu.Lock()
		defer mu.Unlock()
		if !done {
			t.Logf(format, args...)
		}
	})
}

// newNpcTestServerLogf 同 newNpcTestServer，trace 输出自定（断言日志用）。
func newNpcTestServerLogf(t *testing.T, logf func(format string, args ...any)) *Server {
	t.Helper()
	// 选靶看门狗调长：见 npcSelectWatchdog（迟到的 m26 不能记到后面的用例
	// 名下；要测看门狗的用例自己调短）。
	watchdog := npcSelectWatchdog
	npcSelectWatchdog = time.Hour
	t.Cleanup(func() { npcSelectWatchdog = watchdog })
	cfg := DefaultConfig()
	cfg.InnerAddr = "127.0.0.1"
	cfg.InnerPort = 0
	cfg.BroadPort = 0
	cfg.EchoAddr = ""
	s := New(Options{Config: cfg, ManualTick: true, Logf: logf})
	// 用例收尾停服：进过副本的用例会给实例起 120 秒的 CloneUseTime 心跳
	//（cloneforms.go），不停服它就一直重排、往后面用例的帧捕获里发 0x0F
	//（TestUseBuffItemReadBar / TestStoreLoadEnterDialectClean 等偶发多一帧
	// 就是它）。Stop 里 cloneStopTimers 撤销；其余定时器同理。
	t.Cleanup(s.Stop)
	// 交互链测试要 sendToClient（走 inner 广播）：挂无监听内网链
	//（零连接 → SendToAllEntry 空转安全）。
	s.r = reactor.New()
	s.inner = NewInnerLink(s.r, InnerEvents{}, "npc-test", logf)
	// 触发器 chance 条件的掷点在测试里确定化：缺省永不命中——缺省配置（仓内
	// trigger_default.xml）的「顿悟」规则会往学书尾段随机追加帧，断言精确帧序的
	// 用例会随机红。要测概率分支的用例自己改 triggerRoll。
	roll := triggerRoll
	triggerRoll = func(n int) int { return n - 1 }
	t.Cleanup(func() { triggerRoll = roll })
	// 内功 / 招式的事件触发表（bufftrigger.go）：既有用例不装按描述生成的产物——它们断言
	// 的是抓包帧序。要验产物的用例自己换（bufftrigger_test.go 的 withTriggers / fullTriggers）。
	triggers := triggersOverride
	triggersOverride = bufftrigger.Empty()
	t.Cleanup(func() { triggersOverride = triggers })
	return s
}

func TestSceneNPCFramesBorn03(t *testing.T) {
	s := newNpcTestServer(t)
	frames := s.sceneNPCFrames("born03", [4]float64{482.5, 13.7, 1008, 1.56})
	if len(frames) == 0 {
		t.Fatal("born03 NPC 帧族为空（真档缺席或装载失败——见日志）")
	}
	// 缺省 0x28-only（dual 双发实证挤爆 RoleUserData 池，勿回缺省）。
	// born03=scenes.ini [3] → 官服形态 obj 段 0x03（无条件唯一形态）。
	for i, f := range frames {
		if f[0] != 0x28 || f[1] != 0x46 {
			t.Fatalf("帧 %d 形态异常 op=%#x（缺省应 0x28 mode=0x46）", i, f[0])
		}
		if seg := binary.LittleEndian.Uint32(f[10:14]); seg>>24 != 0x03 {
			t.Fatalf("帧 %d objectID 段异常 %x", i, seg)
		}
	}
	// 进程缓存：二次调用同规模。
	again := s.sceneNPCFrames("born03", [4]float64{482.5, 13.7, 1008, 1.56})
	if len(again) != len(frames) {
		t.Errorf("缓存未命中（二次装载规模 %d ≠ %d）", len(again), len(frames))
	}
	// dual 显式开启：双发成对（0x0D 在前、0x28 在后）。
	t.Setenv("NINEYIN_NPC_FORM", "dual")
	dual := s.sceneNPCFrames("born03", [4]float64{482.5, 13.7, 1008, 1.56})
	if len(dual) != len(frames)*2 {
		t.Fatalf("dual 帧数 = %d, want %d", len(dual), len(frames)*2)
	}
	for i := 0; i+1 < len(dual); i += 2 {
		if dual[i][0] != 0x0D || dual[i+1][0] != 0x28 {
			t.Fatalf("dual 帧 %d 形态异常 %#x/%#x", i, dual[i][0], dual[i+1][0])
		}
	}
}

func TestSceneNPCFramesRadiusLimit(t *testing.T) {
	s := newNpcTestServer(t)
	t.Setenv("NINEYIN_NPC_RADIUS", "50")
	t.Setenv("NINEYIN_NPC_LIMIT", "5")
	frames := s.sceneNPCFrames("born03", [4]float64{482.5, 13.7, 1008, 1.56})
	// 双发：每条 NPC 两帧（0x0D+0x28）。
	if len(frames) == 0 || len(frames) > 10 {
		t.Fatalf("半径 50/上限 5 过滤后帧数 = %d（双发上限 10）", len(frames))
	}
}

func TestSceneNPCPushOff(t *testing.T) {
	s := newNpcTestServer(t)
	t.Setenv("NINEYIN_NPC_PUSH", "off")
	if got := s.sceneNPCFrames("born03", [4]float64{482, 13, 1008, 1}); got != nil {
		t.Fatalf("PUSH=off 应静默，得 %d 帧", len(got))
	}
}

func TestNpcEnvHelpers(t *testing.T) {
	t.Setenv("NINEYIN_NPC_0X28", "off")
	if npcForm() != npcfeed.Form0DOnly {
		t.Error("NINEYIN_NPC_0X28=off 应切裸 0x0D")
	}
	t.Setenv("NINEYIN_NPC_FORM", "0x28")
	if npcForm() != npcfeed.Form0x28Only {
		t.Error("NINEYIN_NPC_FORM=0x28 应切仅 0x28")
	}
	os.Unsetenv("NINEYIN_NPC_0X28")
	os.Unsetenv("NINEYIN_NPC_FORM")
	if npcForm() != npcfeed.Form0x28Only {
		t.Error("缺省应 0x28-only（dual 双发挤爆池，勿回缺省）")
	}
	if npcRadius() != 0 || npcLimit() != 0 {
		t.Error("缺省半径/上限应为 0（全量）")
	}
}
