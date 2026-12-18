package fssoloworld

// pkmode_test.go 攻击模式 / 攻击保护（pkmode.go）：C2S 291 / 293 受理后落档，帧形按官服钉——
// 本人 0x10 PKMode、看得到我的人 0x2D 只带 PKMode（切模式后旁观者收的就是单属性 0x2D）、
// 保护勾选只给自己；克隆人跟生成者；gm pk 读 / 设与 291 同一条链。

import (
	"encoding/binary"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/lizhanyin/9yin-server-go/internal/entergen"
)

// pkFramesOf 捕获里某一操作码的帧。
func pkFramesOf(frames [][]byte, op byte) [][]byte {
	var out [][]byte
	for _, f := range frames {
		if len(f) > 0 && f[0] == op {
			out = append(out, f)
		}
	}
	return out
}

// pkSelfProps 捕获里发给本人的 0x10 单属性帧逐帧解成属性表（对象号要对上本人）。
func pkSelfProps(t *testing.T, pl *Player, frames [][]byte) []map[string]string {
	t.Helper()
	id := pl.wireIdent()
	var out []map[string]string
	for _, f := range pkFramesOf(frames, 0x10) {
		if len(f) < 12 || binary.LittleEndian.Uint32(f[2:]) != id.objectID || binary.LittleEndian.Uint32(f[6:]) != id.ownerID {
			t.Fatalf("0x10 帧不是发给本人的对象：%x", f[:min(len(f), 12)])
		}
		out = append(out, cardFrameProps(t, f))
	}
	return out
}

// pkSaveCounter 数存档次数（落档断言：变了才存，没变不存）。
func pkSaveCounter(t *testing.T) (count *int, last *[]byte) {
	t.Helper()
	n, payload := 0, []byte(nil)
	prev := roleSaveObserver
	roleSaveObserver = func(p []byte) { n++; payload = append([]byte(nil), p...) }
	t.Cleanup(func() { roleSaveObserver = prev })
	return &n, &payload
}

// TestSetPKModeCustom C2S 291：切江湖落档、本人收一帧 0x10 PKMode=2（字节位 15 字节），没有别的帧；
// 模式没变也回一帧（客户端切换快捷键读的是自己对象上的值）但不再存档；切回和平、浮点形参都认；
// 阵营 / 戕屠 / 0 / 负数 / 串 / 缺参一律不落档零帧。
func TestSetPKModeCustom(t *testing.T) {
	s, pl := newCustomTestServer(t)
	if got := entergen.PKModeOf(&pl.roleState); got != 1 {
		t.Fatalf("没设过的档应按和平（1），得 %d", got)
	}
	saves, last := pkSaveCounter(t)
	frames := captureFrames(t)
	send := func(values ...entergen.CustomInboundValue) [][]byte {
		t.Helper()
		*frames = nil
		s.dispatchCustom(pl, customMsg(291, values...))
		return append([][]byte(nil), (*frames)...)
	}
	one := func(got [][]byte, mode string) {
		t.Helper()
		props := pkSelfProps(t, pl, got)
		if len(got) != 1 || len(props) != 1 || !maps.Equal(props[0], map[string]string{"PKMode": mode}) {
			t.Fatalf("本人应只收一帧 0x10 PKMode=%s，得 %d 帧 %v", mode, len(got), props)
		}
		if len(got[0]) != 15 || got[0][1] != 0 || binary.LittleEndian.Uint16(got[0][10:]) != 1 ||
			binary.LittleEndian.Uint16(got[0][12:]) != uint16(entergen.PKModeProp(0).Index) {
			t.Fatalf("0x10 PKMode 帧形应为 [10][0][obj][own][1][439][字节]，得 %x", got[0])
		}
	}
	one(send(customInt(2)), "2")
	if pl.roleState.PKMode != 2 {
		t.Fatalf("切江湖后档里 PKMode=%d", pl.roleState.PKMode)
	}
	if *saves != 1 {
		t.Fatalf("模式变了应存一次档，得 %d 次", *saves)
	}
	if !strings.Contains(string(*last), `"pkMode":2`) {
		t.Fatalf("存档载荷应带 pkMode=2（重登按它发 0x0D）：%s", *last)
	}
	one(send(customInt(2)), "2") // 模式没变：本人照样收，但不存档
	if *saves != 1 {
		t.Fatalf("模式没变不该存档，得 %d 次", *saves)
	}
	one(send(customInt(1)), "1")
	if pl.roleState.PKMode != 1 {
		t.Fatalf("切回和平后档里 PKMode=%d", pl.roleState.PKMode)
	}
	one(send(customDouble(2)), "2") // 参考仓那边的客户端把模式当 double 发，这里一并认
	if pl.roleState.PKMode != 2 {
		t.Fatalf("浮点形参应落档，得 PKMode=%d", pl.roleState.PKMode)
	}
	if *saves != 3 {
		t.Fatalf("两次换档应各存一次，得 %d 次", *saves)
	}
	for name, values := range map[string][]entergen.CustomInboundValue{
		"阵营（自动切的）": {customInt(3)},
		"戕屠（自动切的）": {customInt(4)},
		"0":        {customInt(0)},
		"负数":       {customInt(-1)},
		"非整浮点":     {customDouble(1.5)},
		"串":        {customStr("江湖")},
		"缺参":       nil,
	} {
		if got := send(values...); pl.roleState.PKMode != 2 || len(got) != 0 || *saves != 3 {
			t.Errorf("%s：不该落档、不该发帧、不该存档，得 PKMode=%d %d 帧 %x 存档 %d 次", name, pl.roleState.PKMode, len(got), got, *saves)
		}
	}
}

// TestSetPKModePeers 看得到我的人：切模式收一帧只带 PKMode 的 0x2D（官服形）；模式没变不再打扰；
// 之后进视口的人建档里就是新值；切回和平同样。
func TestSetPKModePeers(t *testing.T) {
	s, a, b := presencePair(t)
	s.presenceEnter(a)
	s.presenceEnter(b)
	var toA, toB [][]byte
	toA = cardCapture(t, a, func() {
		toB = cardCapture(t, b, func() { s.dispatchCustom(a, customMsg(291, customInt(2))) })
	})
	if props := pkSelfProps(t, a, toA); len(toA) != 1 || len(props) != 1 || !maps.Equal(props[0], map[string]string{"PKMode": "2"}) {
		t.Fatalf("甲本人应只收一帧 0x10 PKMode=2：%v", props)
	}
	if len(toB) != 1 {
		t.Fatalf("乙应只收甲的一帧 0x2D，得 %d 帧：%x", len(toB), toB)
	}
	if props := presenceDelta(t, toB[0], presenceIDA); !maps.Equal(props, map[string]string{"PKMode": "2"}) {
		t.Fatalf("乙收的应是只带 PKMode=2 的单对象增量：%v", props)
	}
	if len(pkFramesOf(toB, 0x10)) != 0 {
		t.Fatalf("乙自己的对象不该被改：%x", toB)
	}
	// 模式没变：旁观者零帧。
	if toB = cardCapture(t, b, func() { s.dispatchCustom(a, customMsg(291, customInt(2))) }); len(toB) != 0 {
		t.Fatalf("模式没变不该再推旁观者：%x", toB)
	}
	// 之后进视口的人：甲的建档里 PKMode=2，不带保护项。（丙放在甲的视口内：缺省 50 米，原
	// (50, 0, 60) 离甲 56.6 米——2026-12-18 互见加视口后不再建档。）
	c := presenceJoin(s, 11, "Gamma", presenceIDC, [4]float64{40, 0, 50, 3})
	toC := cardCapture(t, c, func() { s.presenceEnter(c) })
	builds := presenceBuildsOf(toC, presenceIDA)
	if len(builds) != 1 {
		t.Fatalf("丙应收甲的一份建档，得 %d", len(builds))
	}
	got := presenceBuild(t, builds[0], presenceIDA, [4]float32{10, 0, 20, 1})
	if got["PKMode"] != "2" {
		t.Fatalf("甲在江湖，丙看到的建档应带 PKMode=2：%v", got)
	}
	// 切回和平：乙收 PKMode=1。
	toB = cardCapture(t, b, func() { s.dispatchCustom(a, customMsg(291, customInt(1))) })
	if len(toB) != 1 || !maps.Equal(presenceDelta(t, toB[0], presenceIDA), map[string]string{"PKMode": "1"}) {
		t.Fatalf("切回和平乙应收 PKMode=1：%x", toB)
	}
}

// TestSetPKProtectCustom C2S 293：勾 / 取消落档、本人收 0x10 IsProtect*（int32）；不广播；重进时
// 自己的 0x0D 带当前模式与勾着的保护项。
func TestSetPKProtectCustom(t *testing.T) {
	s, a, b := presencePair(t)
	s.presenceEnter(a)
	s.presenceEnter(b)
	saves, last := pkSaveCounter(t)
	frames := captureFrames(t)
	send := func(values ...entergen.CustomInboundValue) ([]map[string]string, [][]byte) {
		t.Helper()
		*frames = nil
		s.dispatchCustom(a, customMsg(293, values...))
		all := append([][]byte(nil), (*frames)...)
		return pkSelfProps(t, a, pkFramesOf(all, 0x10)), pkFramesOf(all, 0x2D)
	}
	one := func(values []entergen.CustomInboundValue, want map[string]string) [][]byte {
		t.Helper()
		props, deltas := send(values...)
		if len(props) != 1 || !maps.Equal(props[0], want) {
			t.Fatalf("%v：本人应只收一帧 0x10 %v，得 %v", values, want, props)
		}
		return deltas
	}
	one([]entergen.CustomInboundValue{customInt(1), customInt(1)}, map[string]string{"IsProtectGuild": "1"})
	if a.roleState.PKProtect != 1<<1 {
		t.Fatalf("勾帮会后 PKProtect=%#x", a.roleState.PKProtect)
	}
	if *saves != 1 {
		t.Fatalf("勾选变了应存一次档，得 %d 次", *saves)
	}
	one([]entergen.CustomInboundValue{customInt(10), customInt(1)}, map[string]string{"IsProtectActivityCamp": "1"})
	one([]entergen.CustomInboundValue{customInt(1), customInt(0)}, map[string]string{"IsProtectGuild": "0"})
	if a.roleState.PKProtect != 1<<10 {
		t.Fatalf("取消帮会后 PKProtect=%#x", a.roleState.PKProtect)
	}
	// 帧形：IsProtect* 是 int32（12 字节头＋下标 2＋值 4＝18 字节）。
	*frames = nil
	s.dispatchCustom(a, customMsg(293, customInt(7), customInt(1)))
	all := append([][]byte(nil), (*frames)...)
	if sent := pkFramesOf(all, 0x10); len(sent) != 1 || len(sent[0]) != 18 ||
		binary.LittleEndian.Uint16(sent[0][12:]) != uint16(entergen.PKProtectPropValue(entergen.PKProtectProp{Name: "IsProtectGuildLeague"}, true).Index) {
		t.Fatalf("0x10 IsProtectGuildLeague 帧形应为 [10][0][obj][own][1][451][int32 1]，得 %x", sent)
	}
	if *saves != 4 {
		t.Fatalf("三次换勾应各存一次，得 %d 次", *saves)
	}
	// 重复勾同一项：本人照样收一帧，但不存档。
	one([]entergen.CustomInboundValue{customInt(7), customInt(1)}, map[string]string{"IsProtectGuildLeague": "1"})
	if *saves != 4 {
		t.Fatalf("没变不该存档，得 %d 次", *saves)
	}
	for _, bad := range [][]entergen.CustomInboundValue{
		{customInt(0), customInt(1)}, {customInt(11), customInt(1)}, {customInt(-1), customInt(1)},
		{customInt(1), customInt(2)}, {customInt(1), customInt(-1)}, {customInt(1)}, nil,
		{customStr("1"), customInt(1)},
	} {
		if p, d := send(bad...); len(p) != 0 || len(d) != 0 || a.roleState.PKProtect != 1<<7|1<<10 || *saves != 4 {
			t.Errorf("%v：不该落档不该发帧不该存档，得 PKProtect=%#x %v %v 存档 %d 次", bad, a.roleState.PKProtect, p, d, *saves)
		}
	}
	// 不广播：同场景的乙一帧都收不到（官服旁观者建档从不带 IsProtect*）。
	toB := cardCapture(t, b, func() { s.dispatchCustom(a, customMsg(293, customInt(3), customInt(1))) })
	if len(toB) != 0 {
		t.Fatalf("保护勾选不该广播：%x", toB)
	}
	if *saves != 5 {
		t.Fatalf("勾阵营应存档，得 %d 次", *saves)
	}
	if !strings.Contains(string(*last), `"pkProtect":1160`) {
		t.Fatalf("存档载荷应带 pkProtect=1160（帮会取消；阵营 8 ＋ 联盟 128 ＋ 同服 1024）：%s", *last)
	}
	// 重进：自己的 0x0D 带当前模式与勾着的保护项。
	s.dispatchCustom(a, customMsg(291, customInt(2)))
	frame, err := entergen.AppearanceFrame(s.enterContext(a, false))
	if err != nil {
		t.Fatal(err)
	}
	got := decodePropsAt(t, frame, 61, 63)
	for name, want := range map[string]string{"PKMode": "2", "IsProtectActivityCamp": "1", "IsProtectCamp": "1"} {
		if got[name] != want {
			t.Errorf("0x0D %s=%q want %q", name, got[name], want)
		}
	}
	for _, name := range []string{"IsProtectGuild", "IsProtectSchool", "IsProtectFriend", "IsProtectGood"} {
		if _, has := got[name]; has {
			t.Errorf("没勾的 %s 不该进 0x0D", name)
		}
	}
}

// TestBotsFollowOwnerPKMode 克隆人跟生成者的攻击模式：生成者切了，名下克隆人一并切、各推一条 0x2D；
// 生成者在江湖时生成的克隆人出生建档就是江湖。
func TestBotsFollowOwnerPKMode(t *testing.T) {
	f := newCombatFixture(t, 8, nil)
	bf := botOwnerPrep(t, f)
	f.take()
	s := f.s
	bot, err := s.botSpawn(f.pl, botFollow, "", botSpawnAhead, 0)
	if err != nil {
		t.Fatalf("生成 %v", err)
	}
	t.Cleanup(func() { s.botRetire(bot) })
	id := bot.wireIdent()
	build := func(bot *Player) map[string]string {
		t.Helper()
		p := bot.roleState.Position
		builds := presenceBuildsOf(f.take(), bot.wireIdent())
		if len(builds) != 1 {
			t.Fatalf("生成者应收到克隆人的 1 份建档，得 %d", len(builds))
		}
		return presenceBuild(t, builds[0], bot.wireIdent(), [4]float32{float32(p[0]), float32(p[1]), float32(p[2]), float32(p[3])})
	}
	if got := build(bot); got["PKMode"] != "1" {
		t.Fatalf("生成者在和平，克隆人出生建档应带 PKMode=1：%v", got)
	}
	switchTo := func(mode int32, want string) {
		t.Helper()
		s.dispatchCustom(f.pl, customMsg(291, customInt(mode)))
		sent := f.take()
		if props := pkSelfProps(t, f.pl, sent); len(props) != 1 || !maps.Equal(props[0], map[string]string{"PKMode": want}) {
			t.Fatalf("生成者本人应只收一帧 0x10 PKMode=%s：%v", want, props)
		}
		deltas := pkFramesOf(sent, 0x2D)
		if len(deltas) != 1 || !maps.Equal(presenceDelta(t, deltas[0], id), map[string]string{"PKMode": want}) {
			t.Fatalf("生成者应收到克隆人的一条 PKMode=%s 增量：%x", want, deltas)
		}
		if got := entergen.PKModeOf(&bot.roleState); got != byte(mode) {
			t.Fatalf("克隆档 PKMode=%d，want %d（克隆人跟生成者）", got, mode)
		}
	}
	switchTo(2, "2")
	// 模式没变：克隆人那条不再推。
	s.dispatchCustom(f.pl, customMsg(291, customInt(2)))
	if sent := f.take(); len(pkFramesOf(sent, 0x2D)) != 0 {
		t.Fatalf("模式没变不该再推克隆人的增量：%x", sent)
	}
	switchTo(1, "1")
	switchTo(2, "2")
	// 生成者在江湖时生成的克隆人：出生就是江湖，不再推增量。
	bot2, err := s.botSpawn(f.pl, botFollow, "", botSpawnAhead, 0)
	if err != nil {
		t.Fatalf("生成 %v", err)
	}
	t.Cleanup(func() { s.botRetire(bot2) })
	if got := build(bot2); got["PKMode"] != "2" {
		t.Fatalf("生成者在江湖，后生成的克隆人建档应带 PKMode=2：%v", got)
	}
	bf.s.botClear(f.pl)
}

// TestGmPKCommand gm pk：读一行（模式 / 保护）；设走与 C2S 291 同一条链（本人 0x10、克隆人跟着切）；
// 阵营 / 戕屠、多余参数各自报错。
func TestGmPKCommand(t *testing.T) {
	f := newCombatFixture(t, 8, nil)
	botOwnerPrep(t, f)
	f.take()
	s := f.s
	t.Cleanup(func() { s.botClear(f.pl) })
	if got := botGM(t, s, "pk", "机器人主"); !strings.Contains(got, ">gm pk 机器人主: 攻击模式=1（和平） 保护=无\r") {
		t.Fatalf("读：%q", got)
	}
	if got := botGM(t, s, "pk", "机器人主", "3"); !strings.Contains(got, "模式只认") || f.pl.roleState.PKMode != 0 {
		t.Fatalf("阵营不该收：%q PKMode=%d", got, f.pl.roleState.PKMode)
	}
	if got := botGM(t, s, "pk", "机器人主", "江湖", "多余"); !strings.Contains(got, ">usage: gm pk") {
		t.Fatalf("多余参数应报用法：%q", got)
	}
	// 有一只克隆人时设：与 291 同链。
	bot, err := s.botSpawn(f.pl, botFollow, "", botSpawnAhead, 0)
	if err != nil {
		t.Fatalf("生成 %v", err)
	}
	f.take()
	if got := botGM(t, s, "pk", "机器人主", "江湖"); !strings.Contains(got, "攻击模式=2（江湖）") {
		t.Fatalf("设江湖：%q", got)
	}
	sent := f.take()
	if props := pkSelfProps(t, f.pl, pkFramesOf(sent, 0x10)); len(props) != 1 || !maps.Equal(props[0], map[string]string{"PKMode": "2"}) {
		t.Fatalf("gm 设应给本人推 0x10 PKMode=2：%v", props)
	}
	if deltas := pkFramesOf(sent, 0x2D); len(deltas) != 1 || !maps.Equal(presenceDelta(t, deltas[0], bot.wireIdent()), map[string]string{"PKMode": "2"}) {
		t.Fatalf("gm 设应给克隆人推 PKMode=2：%x", deltas)
	}
	if got := botGM(t, s, "pk", "机器人主", "1"); !strings.Contains(got, "攻击模式=1（和平）") {
		t.Fatalf("设 1（和平）：%q", got)
	}
	s.dispatchCustom(f.pl, customMsg(293, customInt(1), customInt(1)))
	s.dispatchCustom(f.pl, customMsg(293, customInt(7), customInt(1)))
	if got := botGM(t, s, "pk", "机器人主"); !strings.Contains(got, "保护=帮会、联盟\r") {
		t.Fatalf("保护项读数：%q", got)
	}
}

// TestPKModeNeverCarriesProtectToPeers 断言用的清单：旁观者 / 克隆人那边只有 PKMode 一项变化。
func TestPKModeNeverCarriesProtectToPeers(t *testing.T) {
	s, a, b := presencePair(t)
	s.presenceEnter(a)
	s.presenceEnter(b)
	toB := cardCapture(t, b, func() {
		s.dispatchCustom(a, customMsg(291, customInt(2)))
		for index := int32(1); index <= 10; index++ {
			s.dispatchCustom(a, customMsg(293, customInt(index), customInt(1)))
		}
	})
	deltas := pkFramesOf(toB, 0x2D)
	if len(toB) != 1 || len(deltas) != 1 || len(presenceDelta(t, deltas[0], presenceIDA)) != 1 {
		t.Fatalf("十项全勾也不该给旁观者推任何东西：%x", toB)
	}
	if names := slices.Collect(maps.Keys(presenceDelta(t, deltas[0], presenceIDA))); len(names) != 1 || names[0] != "PKMode" {
		t.Fatalf("旁观者只该看到 PKMode：%v", names)
	}
}
