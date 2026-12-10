package fssoloworld

// chat_test.go 聊天（chat.go）：说话帧的字节形（CKernel::Speech 口径：对象键＋
// NUL 结尾 UTF-16LE，无频道位）、C2S 1 的防御式解析与频道号闸、附近频道的可视
// 半径、场景 / 私聊的受众、刷屏 / 禁言 / 字数闸门、GM 命令方言。

import (
	"encoding/binary"
	"strings"
	"testing"
	"time"
	"unicode/utf16"

	"github.com/lizhanyin/9yin-server-go/internal/entergen"
)

// chatSent 一帧被捕获的 0x1A 说话帧：收件人＋解出的对象键与文本。
type chatSent struct {
	pl   *Player
	obj  uint32
	own  uint32
	text string
}

// chatCapture 按收件人记下全部 0x1A 说话帧（其余帧丢弃）。
func chatCapture(t *testing.T) *[]chatSent {
	t.Helper()
	var sent []chatSent
	prev := clientSendObserver
	clientSendObserver = func(pl *Player, frame []byte) {
		if len(frame) < 11 || frame[0] != 0x1A {
			return
		}
		obj, own, text := decodeSpeech(t, frame)
		sent = append(sent, chatSent{pl, obj, own, text})
	}
	t.Cleanup(func() { clientSendObserver = prev })
	return &sent
}

// decodeSpeech 0x1A 说话帧 →（对象号, 序列号, 文本）；末单元必须是 NUL。
func decodeSpeech(t *testing.T, f []byte) (obj, own uint32, text string) {
	t.Helper()
	if len(f) < 11 || f[0] != 0x1A || (len(f)-9)%2 != 0 {
		t.Fatalf("不是说话帧：op=0x%02X len=%d", f[0], len(f))
	}
	obj, own = binary.LittleEndian.Uint32(f[1:]), binary.LittleEndian.Uint32(f[5:])
	units := make([]uint16, 0, (len(f)-9)/2)
	for off := 9; off < len(f); off += 2 {
		units = append(units, binary.LittleEndian.Uint16(f[off:]))
	}
	if units[len(units)-1] != 0 {
		t.Fatalf("说话帧没有 NUL 结尾")
	}
	return obj, own, string(utf16.Decode(units[:len(units)-1]))
}

// chatNames 捕获的说话帧按序落到谁身上。
func chatNames(sent []chatSent) []string {
	names := make([]string, len(sent))
	for i, item := range sent {
		names[i] = item.pl.Name
	}
	return names
}

// chatFix 四个在线真人：甲乙丙在场景 alpha（甲 x=1000、乙离甲 10 米、丙离甲 500
// 米），丁在场景 beta。
func chatFix(t *testing.T) (s *Server, alpha, beta, gamma, delta *Player, sent *[]chatSent) {
	t.Helper()
	s, alpha = newCustomTestServer(t)
	sent = chatCapture(t)
	beta = s.Players().AddPlayer(8, 1, "acct-b")
	gamma = s.Players().AddPlayer(9, 1, "acct-c")
	delta = s.Players().AddPlayer(10, 1, "acct-d")
	for i, pl := range []*Player{alpha, beta, gamma} {
		pl.State = PlOnline
		pl.Name = []string{"甲", "乙", "丙"}[i]
		pl.setWeatherSceneForTest("SceneAlpha")
		pl.roleState.Position = [4]float64{[...]float64{1000, 1010, 1500}[i], 0, 0, 0}
	}
	delta.State, delta.Name = PlOnline, "丁"
	delta.setWeatherSceneForTest("SceneBeta")
	return s, alpha, beta, gamma, delta, sent
}

// TestSpeechFrameLayout 说话帧：[0x1A][对象号 u32][序列号 u32][UTF-16LE + NUL]，
// 没有频道位。
func TestSpeechFrameLayout(t *testing.T) {
	f := speechFrame(0x11223344, 0x10, "Hi你")
	want := []byte{0x1A, 0x44, 0x33, 0x22, 0x11, 0x10, 0, 0, 0, 'H', 0, 'i', 0, 0x60, 0x4F, 0, 0}
	if string(f) != string(want) {
		t.Fatalf("speechFrame = % X，want % X", f, want)
	}
	if _, _, text := decodeSpeech(t, f); text != "Hi你" {
		t.Fatalf("解回 %q", text)
	}
}

// TestParseChatValues 防御式解析：频道取第一个整数位（含 double 编码的数值位），
// 文本取第一个串值，私聊目标取第二个串值。
func TestParseChatValues(t *testing.T) {
	channel, text, target := parseChatValues([]entergen.CustomInboundValue{
		customDouble(2), customStr("场景喊话"), customInt(0), customInt(1), customInt(0), customInt(0),
	})
	if channel != chatChannelScene || text != "场景喊话" || target != "" {
		t.Fatalf("= %d %q %q", channel, text, target)
	}
	channel, text, target = parseChatValues([]entergen.CustomInboundValue{
		customInt(chatChannelWhisper), {Type: 7, Text: "在吗"}, customStr("乙"),
	})
	if channel != chatChannelWhisper || text != "在吗" || target != "乙" {
		t.Fatalf("私聊 = %d %q %q", channel, text, target)
	}
	if channel, text, _ = parseChatValues(nil); channel != 0 || text != "" {
		t.Fatalf("空 = %d %q", channel, text)
	}
}

// TestChatNearChannelRadius 附近频道：可视半径内的人收到（含说话者本人），远处与
// 别的场景收不到；帧的对象键是说话者的会话 ident。
func TestChatNearChannelRadius(t *testing.T) {
	s, alpha, _, _, _, sent := chatFix(t)
	s.dispatchCustom(alpha, customMsg(clientCustomChat, customInt(chatChannelNear), customStr("附近你好")))
	if got := strings.Join(chatNames(*sent), ","); got != "甲,乙" {
		t.Fatalf("附近收到 %q，want 甲,乙", got)
	}
	id := alpha.wireIdent()
	for _, item := range *sent {
		if item.obj != id.objectID || item.own != id.ownerID || item.text != "附近你好" {
			t.Fatalf("说话帧 = (%d, %d) %q，want (%d, %d) 附近你好", item.obj, item.own, item.text, id.objectID, id.ownerID)
		}
	}
	// 半径放到 1000：丙也听见。
	prev := chatVisualRange
	chatVisualRange = 1000
	t.Cleanup(func() { chatVisualRange = prev })
	*sent = nil
	alpha.chat.lastAt = time.Time{}
	s.dispatchCustom(alpha, customMsg(clientCustomChat, customInt(chatChannelNear), customStr("远一点")))
	if got := strings.Join(chatNames(*sent), ","); got != "甲,乙,丙" {
		t.Fatalf("半径 1000 收到 %q，want 甲,乙,丙", got)
	}
}

// TestChatSceneAndWhisperAudience 场景频道投全场景（别场景不投）；私聊只投说话者
// 与目标；私聊缺目标不发；频道号不在聊天范围（0 / 超 CHATTYPE_MAX）不当聊天发。
func TestChatSceneAndWhisperAudience(t *testing.T) {
	s, alpha, _, _, _, sent := chatFix(t)
	s.dispatchCustom(alpha, customMsg(clientCustomChat, customInt(chatChannelScene), customStr("全场景")))
	if got := strings.Join(chatNames(*sent), ","); got != "甲,乙,丙" {
		t.Fatalf("场景收到 %q，want 甲,乙,丙", got)
	}
	*sent = nil
	alpha.chat.lastAt = time.Time{}
	s.dispatchCustom(alpha, customMsg(clientCustomChat, customInt(chatChannelWhisper), customStr("密语"), customStr("丙")))
	if got := strings.Join(chatNames(*sent), ","); got != "甲,丙" {
		t.Fatalf("私聊收到 %q，want 甲,丙", got)
	}
	*sent = nil
	alpha.chat.lastAt = time.Time{}
	s.dispatchCustom(alpha, customMsg(clientCustomChat, customInt(chatChannelWhisper), customStr("没人收")))
	if len(*sent) != 0 {
		t.Fatalf("私聊缺目标发了 %d 帧", len(*sent))
	}
	// 22 是 CHATTYPE_SCHOOL_FIGHT（真频道）；官服聊天页子命令 22 与它同号，但本
	// 客户端的聊天页命令走 761，不会到 1 上来。
	for _, sub := range []int32{0, 100, 121, 91} {
		alpha.chat.lastAt = time.Time{}
		s.dispatchCustom(alpha, customMsg(clientCustomChat, customInt(sub), customStr("页面配置")))
	}
	if len(*sent) != 0 {
		t.Fatalf("聊天页子命令被当聊天发了 %d 帧", len(*sent))
	}
	// 世界 / 队伍：没有跨场景投递的官服样本，暂只投同场景。
	alpha.chat.lastAt = time.Time{}
	s.dispatchCustom(alpha, customMsg(clientCustomChat, customInt(chatChannelWorld), customStr("世界")))
	if got := strings.Join(chatNames(*sent), ","); got != "甲,乙,丙" {
		t.Fatalf("世界收到 %q，want 甲,乙,丙", got)
	}
	// 没有 roleState 的会话拒收。
	*sent = nil
	alpha.haveRoleState = false
	s.dispatchCustom(alpha, customMsg(clientCustomChat, customInt(chatChannelScene), customStr("太早")))
	if len(*sent) != 0 {
		t.Fatalf("无 roleState 发了 %d 帧", len(*sent))
	}
}

// TestChatFloodMuteAndLimit 一秒内第二条丢弃；禁言期丢弃；超长截到 200 字；空白
// 文本不发。
func TestChatFloodMuteAndLimit(t *testing.T) {
	s, alpha, _, _, _, sent := chatFix(t)
	say := func(text string) {
		s.dispatchCustom(alpha, customMsg(clientCustomChat, customInt(chatChannelNear), customStr(text)))
	}
	say("第一条")
	if len(*sent) != 2 {
		t.Fatalf("第一条 %d 帧，want 2", len(*sent))
	}
	say("刷屏")
	if len(*sent) != 2 {
		t.Fatalf("一秒内第二条没被频率闸挡住：%d 帧", len(*sent))
	}
	*sent = nil
	alpha.chat.lastAt = time.Now().Add(-2 * time.Second)
	long := strings.Repeat("字", chatTextLimit+50)
	say(long)
	if len(*sent) != 2 || (*sent)[0].text != strings.Repeat("字", chatTextLimit) {
		t.Fatalf("超长 = %d 帧 %q", len(*sent), (*sent)[0].text)
	}
	*sent = nil
	alpha.chat.lastAt = time.Time{}
	say("   ")
	if len(*sent) != 0 {
		t.Fatalf("空白文本发了 %d 帧", len(*sent))
	}
	alpha.chat.muteUntil = time.Now().Add(time.Minute)
	say("被禁言")
	if len(*sent) != 0 {
		t.Fatalf("禁言期发了 %d 帧", len(*sent))
	}
	alpha.chat.muteUntil = time.Time{}
	alpha.chat.lastAt = time.Time{}
	say("解禁")
	if len(*sent) != 2 {
		t.Fatalf("解禁 %d 帧，want 2", len(*sent))
	}
}

// TestChatInRange 平面距离：任一方没有坐标算在内；半径 0 不限。
func TestChatInRange(t *testing.T) {
	a, b := &Player{}, &Player{}
	a.roleState.Position = [4]float64{0, 7, 0, 0}
	b.roleState.Position = [4]float64{30, 100, 40, 0} // 平面 50 米
	if !chatInRange(a, b, 50) || chatInRange(a, b, 49) {
		t.Fatalf("50 米边界判错")
	}
	b.roleState.Position = [4]float64{}
	if !chatInRange(a, b, 1) {
		t.Fatalf("没坐标的人听不见")
	}
	if !chatInRange(a, b, 0) {
		t.Fatalf("半径 0 该不限")
	}
}

// TestChatGMCommand gm chat：裸命令读数、代说（频道缺省 1；首位数字＝频道；下划线
// 转空格；不吃频率闸）、禁言 / 解禁、可视半径。
func TestChatGMCommand(t *testing.T) {
	_, pl, frames, gm := newGmDebugFixture(t)
	pl.setWeatherSceneForTest("SceneAlpha")
	if got := gm("chat", "acct"); !strings.Contains(got, "禁言 否") || !strings.Contains(got, "可视半径 50.0 米") {
		t.Fatalf("status = %q", got)
	}
	if got := gm("chat", "acct", "say"); !strings.Contains(got, "usage") {
		t.Fatalf("say 缺文本 = %q", got)
	}
	if got := gm("chat", "acct", "say", "大家好"); !strings.Contains(got, "附近频道说 \"大家好\" → 1 人") {
		t.Fatalf("say = %q", got)
	}
	if len(*frames) != 1 {
		t.Fatalf("say 发了 %d 帧，want 1", len(*frames))
	}
	if _, _, text := decodeSpeech(t, (*frames)[0]); text != "大家好" {
		t.Fatalf("文本 = %q", text)
	}
	// 紧接着再代说：GM 代说不吃频率闸；下划线转空格；首位数字＝频道。
	*frames = nil
	if got := gm("chat", "acct", "say", "9", "世界_频道的_话"); !strings.Contains(got, "世界频道说") {
		t.Fatalf("say 频道 = %q", got)
	}
	if _, _, text := decodeSpeech(t, (*frames)[0]); text != "世界 频道的 话" {
		t.Fatalf("下划线文本 = %q", text)
	}
	if got := gm("chat", "acct", "mute", "5"); !strings.Contains(got, "禁言 5 分钟") {
		t.Fatalf("mute = %q", got)
	}
	if !time.Now().Before(pl.chat.muteUntil) {
		t.Fatalf("禁言没落下")
	}
	if got := gm("chat", "acct", "mute", "5000"); !strings.Contains(got, "bad minutes") {
		t.Fatalf("mute 越界 = %q", got)
	}
	*frames = nil
	if got := gm("chat", "acct", "say", "还在吗"); !strings.Contains(got, "→ 0 人") || len(*frames) != 0 {
		t.Fatalf("禁言期 say = %q（%d 帧）", got, len(*frames))
	}
	if got := gm("chat", "acct", "mute", "off"); !strings.Contains(got, "解禁") || !pl.chat.muteUntil.IsZero() {
		t.Fatalf("mute off = %q until=%v", got, pl.chat.muteUntil)
	}
	// 可视半径是包级变量：先把还原挂上，下面断言挂了也不留给后面的用例。
	prevRange := chatVisualRange
	t.Cleanup(func() { chatVisualRange = prevRange })
	if got := gm("chat", "acct", "range", "30"); !strings.Contains(got, "30.0 米") || chatVisualRange != 30 {
		t.Fatalf("range = %q（%v）", got, chatVisualRange)
	}
	if got := gm("chat", "acct", "range", "-1"); !strings.Contains(got, "bad radius") {
		t.Fatalf("range 越界 = %q", got)
	}
	if got := gm("chat", "acct", "nope"); !strings.Contains(got, "usage") {
		t.Fatalf("未知子动作 = %q", got)
	}
}
