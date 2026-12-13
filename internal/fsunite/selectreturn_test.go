package fsunite

// selectreturn_test.go 真装配「返回选择角色」全链（C2S 305）：outer 口走真传输面，
// world↔store 同进程真 inner 互连——登录 → 建角 → 选角进场 → 就绪 → m305 [1]
// 预检零应答 → m305 [0] 确认：离场帧 + 0x04 角色清单（清单回执由 store 驱动，
// 存档 → 清单 → 重选读档走同一条 store 连接）→ op04 重选 → 再进场 → 就绪；
// 再退一次走官服同序的 删角 → 空清单 → 取世界信息 → 建同名新角 → 清单 → 选角进场。

import (
	"encoding/binary"
	"fmt"
	"testing"
	"time"
	"unicode/utf16"

	"github.com/lizhanyin/9yin-server-go/internal/auth"
	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/fssoloentry"
	"github.com/lizhanyin/9yin-server-go/internal/fssoloworld"
	fsnet "github.com/lizhanyin/9yin-server-go/internal/net"
	"github.com/lizhanyin/9yin-server-go/internal/proto"
)

// selectReturnCustom C2S 0x0A 活动信封（21B 头 + 裸类型列表体），首值＝消息号。
// 消息号恒正，编码不会失败。
func selectReturnCustom(id int32, values ...entergen.CustomValue) []byte {
	inner, _ := entergen.CustomMessageFrame(id, values...)
	envelope := append([]byte{0x0A}, make([]byte, 20)...)
	return append(envelope, inner[1:]...)
}

// selectReturnCustomID 0x1E 帧的首值（消息号）；不是自定义帧返回 0。
func selectReturnCustomID(frame []byte) int32 {
	message, err := entergen.ParseCustomMessage(frame)
	if err != nil || len(message.Values) == 0 || message.Values[0].Type != 2 {
		return 0
	}
	return message.Values[0].Int32
}

// TestUniteClientReturnToSelect 返回选择角色全链。
func TestUniteClientReturnToSelect(t *testing.T) {
	t.Setenv("NINEYIN_NPC_DEFER_MS", "100") // NPC 物化延迟加速
	cfg, err := ParseGameUniteINI([]byte(testINI))
	if err != nil {
		t.Fatal(err)
	}
	cfg.BroadPort = freeUDPPort(t)
	cfg.EchoPort = freeTCPPort(t)
	cfg.OuterPort = freeTCPPort(t)
	cfg.testPublicEcho = freeTCPPort(t)
	cfg.testStoreEcho = freeTCPPort(t)
	cfg.testEntryEcho = freeTCPPort(t)
	cfg.testAuctionEcho = freeTCPPort(t)
	cfg.testAuctionInner = freeTCPPort(t)
	logs := &logBuffer{}
	cfg.testLogMutex = fmt.Sprintf("mutex_fs_solo_log_test_%d", time.Now().UnixNano())
	u := Assemble(cfg, Options{
		License: &fssoloentry.License{
			Internal: true,
			Fields:   [8]uint32{fssoloentry.OfficialMagic1, fssoloentry.OfficialMagic2},
		},
		WorkDir: t.TempDir(),
		Scenes: []fssoloworld.SceneSpec{ // 场景装载链驱动 world Opened → entry 开闸
			{Index: 17, Member: 0, Script: "scene", Config: `ini\scene\born03_YanYuZhuang`},
		},
		Logf: logs.logf,
		Quit: func() {},
	})
	if err := u.Start(); err != nil {
		t.Fatalf("start: %v\nlogs:\n%s", err, logs)
	}
	defer u.Stop()
	w := u.World()
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) && !(w.Inner().GetConnected(4) && w.Inner().GetConnected(8) && w.State() == "Opened") {
		time.Sleep(50 * time.Millisecond)
	}
	if w.State() != "Opened" {
		t.Fatalf("world not opened (%s) logs: %s", w.State(), logs)
	}
	time.Sleep(500 * time.Millisecond) // 开服通知 → entry 开闸（异步）

	conn, err := fsnet.Dial(fmt.Sprintf("127.0.0.1:%d", cfg.OuterPort), fsnet.Options{})
	if err != nil {
		t.Fatalf("dial outer: %v", err)
	}
	defer conn.Close()

	// 单读协程 + 大缓冲：读超时后协程读到的帧留在通道里，下一次收得到（不会
	// 被别的协程截走）。
	type frame struct {
		b   []byte
		err error
	}
	frames := make(chan frame, 1<<16)
	go func() {
		for {
			b, err := conn.ReadMsg()
			frames <- frame{b, err}
			if err != nil {
				return
			}
		}
	}()
	next := func(timeout time.Duration) []byte {
		select {
		case r := <-frames:
			if r.err != nil {
				t.Fatalf("read: %v logs: %s", r.err, logs)
			}
			return r.b
		case <-time.After(timeout):
			return nil
		}
	}
	drain := func(idle time.Duration) [][]byte {
		var out [][]byte
		for {
			b := next(idle)
			if b == nil {
				return out
			}
			out = append(out, b)
		}
	}
	// entryProfile 一次进场稳定后收到的帧按 op 计数——重选进场后的场景推送（NPC 物化
	// 0x28、玩家外观 0x0D）要和首次进场一样，证明第二次进场是完整的进场。
	entryProfile := func(frames [][]byte) map[byte]int {
		counts := map[byte]int{}
		for _, b := range frames {
			counts[b[0]]++
		}
		return counts
	}
	must := func(want byte) []byte {
		t.Helper()
		b := next(8 * time.Second)
		if b == nil {
			t.Fatalf("read op %#x timeout\nlogs:\n%s", want, logs)
		}
		if b[0] != want {
			t.Fatalf("read op %#x, got %#x (%d bytes)", want, b[0], len(b))
		}
		return b
	}
	write := func(b []byte) {
		t.Helper()
		if err := conn.WriteMsg(b); err != nil {
			t.Fatalf("write op %#x: %v", b[0], err)
		}
	}
	// readyLikeClient 客户端就绪动作：首条活动消息（NPC 物化屏障）→ op09 → 活动。
	readyLikeClient := func() {
		write([]byte{0x0A})
		write([]byte{0x09})
		time.Sleep(200 * time.Millisecond)
		write([]byte{0x0A})
	}
	const account, roleName, roleName2 = "acct2", "赵六", "钱七"

	// ---- 登录 → 建角 → 选角进场 → 就绪 ----
	acctCt, pwCt := auth.EncryptFields(account, auth.ComputeLoginPassword("pw"))
	fld := func(slot []byte) []byte {
		b := make([]byte, 4)
		binary.LittleEndian.PutUint32(b, uint32(len(slot)))
		return append(b, slot...)
	}
	op2 := make([]byte, 25, 25+len(acctCt)+len(pwCt)+64)
	op2[0] = 0x02
	binary.LittleEndian.PutUint32(op2[1:], 333)
	binary.LittleEndian.PutUint32(op2[0x15:], uint32(len(acctCt)))
	op2 = append(op2, acctCt...)
	op2 = append(op2, fld(pwCt)...)
	op2 = append(op2, 0, 0, 0, 0)
	op2 = append(op2, fld(make([]byte, 16))...)
	op2 = append(op2, 0, 0, 0, 0)
	write(op2)
	if f := must(0x04); len(f) != 0x29 || binary.LittleEndian.Uint32(f[0x25:]) != 0 {
		t.Fatalf("no-role 0x04 len=%d", len(f))
	}
	write([]byte{0x03})
	must(0x05)
	createBody := func(name string) []byte {
		body := make([]byte, 0x48)
		for i, unit := range utf16.Encode([]rune(name)) {
			binary.LittleEndian.PutUint16(body[4+i*2:], unit)
		}
		for _, s := range []string{"book1", `icon\players\girl01_create.png`} {
			body = append(body, 6)
			body = binary.LittleEndian.AppendUint32(body, uint32(len(s)+1))
			body = append(body, s...)
			body = append(body, 0)
		}
		return body
	}
	chooseBody := func(name string) []byte {
		choose := make([]byte, 0x4B)
		for i, unit := range utf16.Encode([]rune(name)) {
			binary.LittleEndian.PutUint16(choose[i*2:], unit)
		}
		return choose
	}
	write(append([]byte{0x05}, createBody(roleName)...))
	list0 := must(0x04)
	if binary.LittleEndian.Uint32(list0[0x25:]) != 1 {
		t.Fatalf("one-role 0x04 count=%d", binary.LittleEndian.Uint32(list0[0x25:]))
	}
	loginSerial := binary.LittleEndian.Uint32(list0[0x21:])
	choose := chooseBody(roleName)
	write(append([]byte{0x04}, choose...))
	must(0x09)
	must(0x0A)
	readyLikeClient()
	first := entryProfile(drain(3 * time.Second))
	t.Logf("首次进场稳定后的帧: % x", first)
	if first[0x28] == 0 || first[0x0D] == 0 {
		t.Fatalf("首次进场没看到场景推送（NPC 物化 / 外观）: %v", first)
	}
	p1 := w.Players().FindByName(roleName)
	if p1 == nil || p1.State != fssoloworld.PlOnline {
		t.Fatalf("进场后玩家不在场: %v", p1)
	}

	// ---- 预检 [305,1]：零应答，人还在场 ----
	write(selectReturnCustom(305, entergen.CustomInt(1)))
	for _, b := range drain(700 * time.Millisecond) {
		if id := selectReturnCustomID(b); id == 176 || b[0] == 0x25 || b[0] == 0x04 {
			t.Fatalf("预检后收到了离场帧 / 清单: op=%#x m=%d", b[0], id)
		}
	}
	if p := w.Players().FindByName(roleName); p != p1 || p.State != fssoloworld.PlOnline {
		t.Fatalf("预检后玩家被动了: %v", p)
	}

	// ---- 确认 [305,0]：离场帧 → 0x04 角色清单 ----
	write(selectReturnCustom(305, entergen.CustomInt(0)))
	var leave [][]byte
	for {
		b := next(8 * time.Second)
		if b == nil {
			t.Fatalf("确认后 8 秒内没有等到 0x04 角色清单\nlogs:\n%s", logs)
		}
		leave = append(leave, b)
		if b[0] == 0x04 {
			break
		}
	}
	list := leave[len(leave)-1]
	if binary.LittleEndian.Uint32(list[0x25:]) != 1 {
		t.Fatalf("清单角色数 = %d, want 1", binary.LittleEndian.Uint32(list[0x25:]))
	}
	vl, err := proto.DecodeVarList(list[0x29:])
	if err != nil || vl == nil || len(vl.Values) != 6 || vl.Values[2].Text != roleName {
		t.Fatalf("清单角色行 err=%v", err)
	}
	// 清单帧 0x21 的会话流水号与登录时同值（官服：入门2 登录 / 退到选角都是
	// 0x4EB4E；跳过引导-男 退到选角 / 删角 / 建角三帧都是 0x94B）。
	if serial := binary.LittleEndian.Uint32(list[0x21:]); serial != loginSerial {
		t.Fatalf("清单会话流水号 = %#x, 登录时 %#x", serial, loginSerial)
	}
	// 骨架：m176 → … → 0x25 → 0x1F → 0x04；计数 / 倒计时两窗都在；没有 0x0C。
	var ops []byte
	saw := map[int32]bool{}
	unlinkAt, locAt := -1, -1
	for i, b := range leave {
		ops = append(ops, b[0])
		switch {
		case b[0] == 0x1E:
			saw[selectReturnCustomID(b)] = true
		case b[0] == 0x25:
			unlinkAt = i
		case b[0] == 0x1F:
			locAt = i
		}
	}
	if !saw[176] || !saw[254] || !saw[251] || unlinkAt < 0 || locAt < unlinkAt || locAt >= len(leave)-1 {
		t.Fatalf("离场帧骨架不对: m176=%t m254=%t m251=%t 0x25@%d 0x1F@%d of %d ops=% x",
			saw[176], saw[254], saw[251], unlinkAt, locAt, len(leave), ops)
	}
	// 服务端：旧对象出册、连接上挂的是选角对象。
	if p := w.Players().FindByName(roleName); p != nil {
		t.Fatalf("退到选角后旧对象还挂在名字上: %+v", p)
	}
	q := w.Players().FindByAccount(account)
	if q == nil || q == p1 || q.Name != "" || (q.State != fssoloworld.PlLogged && q.State != fssoloworld.PlGetting) {
		t.Fatalf("选角对象不对: %v", q)
	}

	// ---- op04 重选 → 再进场 → 就绪 ----
	write(append([]byte{0x04}, choose...))
	must(0x09)
	must(0x0A)
	readyLikeClient()
	second := entryProfile(drain(3 * time.Second))
	p2 := w.Players().FindByName(roleName)
	if p2 == nil || p2 == p1 || p2.State != fssoloworld.PlOnline || p2 != q {
		t.Fatalf("重进后玩家不对: p1=%p p2=%v", p1, p2)
	}
	if second[0x28] != first[0x28] || second[0x0D] != first[0x0D] {
		t.Fatalf("重进后的场景推送与首次进场不一致: 首次 0x28×%d 0x0D×%d，重进 0x28×%d 0x0D×%d",
			first[0x28], first[0x0D], second[0x28], second[0x0D])
	}

	// ---- 再退一次 → 删角 → 空清单 → 取世界信息 → 建角 → 清单 → 重选进场 ----
	// 官服 跳过引导-男 同序：16.953 确认 → 17.070 清单 → 20.476 op06 删角 →
	// 20.524 清单（41B、0 角色）→ 43.002 op03 → 0x05 → 62.921 op05 建角 →
	// 62.980 清单 → 64.474 op04 选角。
	until := func(want byte) []byte {
		t.Helper()
		deadline := time.Now().Add(8 * time.Second)
		for {
			b := next(time.Until(deadline))
			if b == nil {
				t.Fatalf("8 秒内没有等到 op %#x\nlogs:\n%s", want, logs)
			}
			if b[0] == want {
				return b
			}
		}
	}
	write(selectReturnCustom(305, entergen.CustomInt(0)))
	until(0x04)
	if p := w.Players().FindByName(roleName); p != nil {
		t.Fatalf("第二次退到选角后旧对象还挂在名字上: %+v", p)
	}
	// 删角：清单回执是 41B、0 角色（官服 20.524 的 0x04 就是 41B）。
	delName := make([]byte, 0x53)
	for i, unit := range utf16.Encode([]rune(roleName)) {
		binary.LittleEndian.PutUint16(delName[i*2:], unit)
	}
	write(append([]byte{0x06}, delName...))
	if f := until(0x04); len(f) != 0x29 || binary.LittleEndian.Uint32(f[0x25:]) != 0 {
		t.Fatalf("删角后的清单 len=%d roles=%d, want 41 / 0", len(f), binary.LittleEndian.Uint32(f[0x25:]))
	}
	if w.Names().FindName(roleName) {
		t.Fatal("删角后名字还在名册里")
	}
	// 清单回执与登录链同款：状态落到 Getting（storeRolesList）。
	q2 := w.Players().FindByAccount(account)
	if q2 == nil || q2 == q || q2.Name != "" || (q2.State != fssoloworld.PlLogged && q2.State != fssoloworld.PlGetting) {
		t.Fatalf("删角后选角对象不对: %v", q2)
	}
	// 取世界信息 → 建新角色 → 清单。换名建：删掉的角色名 store 不让重建（回执
	// duplicate）——官服样本也是换名（安庆 → 皇达）。
	write([]byte{0x03})
	until(0x05)
	write(append([]byte{0x05}, createBody(roleName2)...))
	if f := until(0x04); binary.LittleEndian.Uint32(f[0x25:]) != 1 {
		t.Fatalf("建角后的清单角色数 = %d, want 1\nlogs:\n%s", binary.LittleEndian.Uint32(f[0x25:]), logs)
	}
	if q3 := w.Players().FindByAccount(account); q3 != q2 {
		t.Fatalf("删角 / 建角换了连接对象: %p != %p", q3, q2)
	}
	write(append([]byte{0x04}, chooseBody(roleName2)...))
	until(0x09)
	until(0x0A)
	readyLikeClient()
	third := entryProfile(drain(3 * time.Second))
	p3 := w.Players().FindByName(roleName2)
	if p3 == nil || p3 == p2 || p3.State != fssoloworld.PlOnline || p3 != q2 {
		t.Fatalf("删角重建后进场玩家不对: p2=%p p3=%v", p2, p3)
	}
	if third[0x28] != first[0x28] || third[0x0D] != first[0x0D] {
		t.Fatalf("删角重建后的场景推送与首次进场不一致: 首次 0x28×%d 0x0D×%d，这次 0x28×%d 0x0D×%d",
			first[0x28], first[0x0D], third[0x28], third[0x0D])
	}
}
