package fssoloworld

// chat.go 聊天（C2S 1 = CLIENT_CUSTOMMSG_CHAT；参考服 cmd/protocol-probe
// chat_player.go 移植，说话帧的布局按官服内核表订正）：
//
//	C2S	[1, 频道, 文本, 队长模式, 消息数, 动画序号, 消耗类型]——客户端
//		game_chat_manager:SendChatMsg 原生打包（lua/share/client_custom_define.lua
//		首行：int msgid int chat_type wstring content [wstring targetname 私聊]）。
//		频道（lua/share/chat_define.lua）：1 附近（可视范围）2 场景 3 私聊 4 队伍
//		5 GROUP 6 帮会 8 门派 9 世界 12 小喇叭…0–90（CHATTYPE_MAX）。数值位按
//		整数读，文本取第一个串值（参考服 parseChatValues 同款防御式解析）。
//	S2C	0x1A 说话帧 [0x1A][对象号 u32][序列号 u32][UTF-16LE 文本 + NUL]——官服
//		内核 IKernel 第 336 槽 `CKernel::Speech(const PERSISTID&, const wchar_t*)`
//		（tools/fsgame/ckernel_slots.txt）：说话帧带的是完整对象键，没有频道位。
//		参考服把第 5 字节当「聊天类型」发 1，是它所有对象的序列号恒为 1 的巧合
//		（它换个值气泡就变 NPC / 系统样式、面板不出行——对象 (1, x) 找不到人）。
//		客户端原生 on_speech 按对象键找到说话者 → 头顶气泡＋聊天面板「名字: 内容」。
//
// 投递：说给能解析说话者对象的客户端——同场景里的人（含说话者本人；附近频道
// 再加可视半径 chatVisualRange）。队伍 / 世界 / 私聊的跨场景投递没有官服样本
// （说话者的对象不在对方客户端上，说话帧无处落脚），暂只投同场景，其余记日志。
// 机器人 / 离线化身没有客户端，不投。闸门：禁言（gm chat mute）、每秒一条的
// 频率、chatTextLimit 字上限（超长截断）。
//
// 客户端 Lua 的聊天页 / 屏蔽发送者等子命令走的是另一条 761
// （CLIENT_CUSTOMMSG_CHAT_MSG：3 聊天页配置、2 屏蔽、4/5 喇叭榜），与 1 无关；
// 官服 ChatModule（internal/fsgame/chatmods.go）在 1 上多路的 95–106 / 121 / 22
// 聊天页子命令是旧口径——0 与 90 以外的频道号一律当子命令丢弃，不当聊天发。
// 761 本仓不落（到了走未处理分支，只记日志）。都在事件循环上跑。

import (
	"fmt"
	"math"
	"net"
	"strconv"
	"strings"
	"time"
	"unicode/utf16"

	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/rule"
)

const (
	clientCustomChat int32 = 1 // CLIENT_CUSTOMMSG_CHAT（lua/share/client_custom_define.lua）

	chatChannelNear    int32 = 1 // CHATTYPE_VISUALRANGE 附近（可视范围）
	chatChannelScene   int32 = 2 // CHATTYPE_SCENE 场景
	chatChannelWhisper int32 = 3 // CHATTYPE_WHISPER 私聊
	chatChannelTeam    int32 = 4 // CHATTYPE_TEAM 队伍
	chatChannelWorld   int32 = 9 // CHATTYPE_WORLD 世界

	chatChannelMin int32 = chatChannelNear // 频道号合法区间 [Min, Max]（chat_define.lua）
	chatChannelMax int32 = 90              // CHATTYPE_MAX
)

var (
	chatTextLimit      = rule.Int("chat", "Limit", "TextLimit", 200, "一条聊天的字数上限（超长截断）")
	chatMinInterval    = rule.Duration("chat", "Limit", "MinIntervalMS", time.Second, "两条聊天的最小间隔（刷屏闸）")
	chatMuteMaxMinutes = rule.Int("chat", "Limit", "MuteMaxMinutes", 24*60, "禁言时长上限（分钟）")
)

// chatVisualRange 附近频道的可视半径（米，平面距离）。官服口径未取证：按场景
// 可视距离量级取值，gm chat range 可调。
var chatVisualRange = float64(rule.Float("chat", "Limit", "VisualRange", 50, "附近频道的可视范围（米）"))

// chatSession 聊天会话态（Player.chat；事件循环上读写，不落库）。
type chatSession struct {
	lastAt    time.Time // 上一条发出的时刻（频率闸）
	muteUntil time.Time // 禁言到期（零值＝未禁言）
}

// speechFrame 0x1A 说话帧：对象键 + NUL 结尾的 UTF-16LE 文本（CKernel::Speech）。
func speechFrame(objectID, ownerID uint32, text string) []byte {
	units := utf16.Encode([]rune(text))
	msg := make([]byte, 9+(len(units)+1)*2)
	msg[0] = 0x1A
	msg[1] = byte(objectID)
	msg[2] = byte(objectID >> 8)
	msg[3] = byte(objectID >> 16)
	msg[4] = byte(objectID >> 24)
	msg[5] = byte(ownerID)
	msg[6] = byte(ownerID >> 8)
	msg[7] = byte(ownerID >> 16)
	msg[8] = byte(ownerID >> 24)
	for i, unit := range units {
		msg[9+i*2] = byte(unit)
		msg[10+i*2] = byte(unit >> 8)
	}
	return msg
}

// handleChat C2S 1：解析频道 / 文本 /（私聊）目标 → 闸门 → 投递。
func (s *Server) handleChat(pl *Player, message entergen.CustomInbound) {
	if !s.requireRoleState(pl, clientCustomChat) {
		return
	}
	channel, text, target := parseChatValues(message.Values[1:])
	if channel < chatChannelMin || channel > chatChannelMax {
		s.trace("chat: 频道 %d 不在聊天范围（聊天页子命令？），丢弃 client=%d", channel, pl.Conn1)
		return
	}
	if text == "" {
		return
	}
	if channel == chatChannelWhisper && target == "" {
		s.trace("chat: 私聊缺目标名 client=%d", pl.Conn1)
		return
	}
	s.speak(pl, channel, text, target)
}

// parseChatValues 频道（第一个整数位）、文本（第一个串值）、私聊目标名（第二个
// 串值；没有私聊目标时空）。
func parseChatValues(values []entergen.CustomInboundValue) (channel int32, text, target string) {
	intSeen := false
	for _, v := range values {
		switch v.Type {
		case 2, 3, 4, 5:
			if n, ok := v.ExactInt32(); ok && !intSeen {
				channel, intSeen = n, true
			}
		case 6, 7:
			if text == "" {
				text = v.Text
			} else if target == "" {
				target = v.Text
			}
		}
	}
	return channel, text, target
}

// speak 让 pl 说话（C2S 1 与 GM say 共用）：闸门 → 截断 → 投递。返回送达人数。
func (s *Server) speak(pl *Player, channel int32, text, target string) int {
	now := time.Now()
	if now.Before(pl.chat.muteUntil) {
		s.trace("chat: %s 禁言中（剩 %s），丢弃 client=%d", pl.Name,
			time.Until(pl.chat.muteUntil).Round(time.Second), pl.Conn1)
		return 0
	}
	if text = strings.TrimSpace(text); text == "" {
		return 0
	}
	if !pl.chat.lastAt.IsZero() && now.Sub(pl.chat.lastAt) < chatMinInterval {
		s.trace("chat: %s 发得太快，丢弃 client=%d", pl.Name, pl.Conn1)
		return 0
	}
	pl.chat.lastAt = now
	if runes := []rune(text); len(runes) > chatTextLimit {
		text = string(runes[:chatTextLimit])
	}
	sent := s.chatDeliver(pl, channel, text, target)
	s.trace("chat: %s 频道 %d %q → %d 人 client=%d", pl.Name, channel, text, sent, pl.Conn1)
	return sent
}

// chatDeliver 投递：说话帧一帧，发给能解析说话者对象的客户端。返回送达人数。
func (s *Server) chatDeliver(pl *Player, channel int32, text, target string) int {
	id := pl.wireIdent()
	frame := speechFrame(id.objectID, id.ownerID, text)
	scene := s.weatherKeyOf(pl) // 场景键（与天气同一口径：roleState 现解析）
	keys := s.weatherSceneKeys()
	sent := 0
	for _, other := range s.players.Snapshot() {
		if key, online := keys[other]; !online || key != scene { // 不在线 / 机器人不在表里
			continue
		}
		if !s.chatReceives(pl, other, channel, target) {
			continue
		}
		s.sendToClient(other, frame)
		sent++
	}
	return sent
}

// chatReceives other 在不在这一条的受众里（调用方已保证同场景）。
func (s *Server) chatReceives(speaker, other *Player, channel int32, target string) bool {
	switch channel {
	case chatChannelNear:
		return chatInRange(speaker, other, chatVisualRange)
	case chatChannelScene, chatChannelWorld, chatChannelTeam:
		return true
	case chatChannelWhisper:
		return other == speaker || other.Name == target
	default:
		// 没建模的频道（好友 / 帮会 / 小喇叭…）按附近处理——比丢掉强，官服的
		// 好友 / 帮会名单本仓没有。
		return chatInRange(speaker, other, chatVisualRange)
	}
}

// chatInRange 两人平面距离是否在 radius 内（任一方没有坐标＝算在内：站着没动
// 过的人不该听不见）。
func chatInRange(a, b *Player, radius float64) bool {
	if radius <= 0 {
		return true
	}
	pa, pb := a.roleState.Position, b.roleState.Position
	if pa == [4]float64{} || pb == [4]float64{} {
		return true
	}
	dx, dz := pa[0]-pb[0], pa[2]-pb[2]
	return dx*dx+dz*dz <= radius*radius
}

// chatChannelName 频道名（GM 回显 / 日志）。
func chatChannelName(channel int32) string {
	switch channel {
	case chatChannelNear:
		return "附近"
	case chatChannelScene:
		return "场景"
	case chatChannelWhisper:
		return "私聊"
	case chatChannelTeam:
		return "队伍"
	case chatChannelWorld:
		return "世界"
	}
	return "频道 " + strconv.Itoa(int(channel))
}

// gmChatCommand gm chat <who> [say [频道] <文本…> | mute [分钟|off] | range [米]]：
// 让 <who> 说话（文本下划线转空格，gm mail 同方言）、禁言 / 解禁、附近频道的
// 可视半径。
func (s *Server) gmChatCommand(nc net.Conn, pl *Player, who string, fields []string) {
	if len(fields) < 3 {
		s.gmChatStatus(nc, pl, who)
		return
	}
	switch strings.ToLower(fields[2]) {
	case "mute":
		if len(fields) < 4 || strings.EqualFold(fields[3], "off") {
			pl.chat.muteUntil = time.Time{}
			fmt.Fprintf(nc, ">gm chat mute: %s 解禁\r", who)
			return
		}
		minutes, err := strconv.Atoi(fields[3])
		if err != nil || minutes <= 0 || minutes > chatMuteMaxMinutes {
			fmt.Fprintf(nc, ">gm chat mute: bad minutes %q (1-%d)\r", fields[3], chatMuteMaxMinutes)
			return
		}
		pl.chat.muteUntil = time.Now().Add(time.Duration(minutes) * time.Minute)
		fmt.Fprintf(nc, ">gm chat mute: %s 禁言 %d 分钟（到 %s）\r", who, minutes, pl.chat.muteUntil.Format("15:04:05"))
	case "range":
		if len(fields) >= 4 {
			radius, err := strconv.ParseFloat(fields[3], 64)
			if err != nil || radius < 0 || radius > 100000 || math.IsNaN(radius) {
				fmt.Fprintf(nc, ">gm chat range: bad radius %q\r", fields[3])
				return
			}
			chatVisualRange = radius
		}
		fmt.Fprintf(nc, ">gm chat range: 附近频道可视半径 %.1f 米\r", chatVisualRange)
	case "say":
		s.gmChatSay(nc, pl, who, fields)
	default:
		fmt.Fprint(nc, ">usage: gm chat <who> [say [频道] <文本…> | mute [分钟|off] | range [米]]\r")
	}
}

// gmChatStatus 裸命令：禁言 / 频率 / 半径读数。
func (s *Server) gmChatStatus(nc net.Conn, pl *Player, who string) {
	mute := "否"
	if time.Now().Before(pl.chat.muteUntil) {
		mute = "到 " + pl.chat.muteUntil.Format("15:04:05")
	}
	fmt.Fprintf(nc, ">gm chat %s: 禁言 %s；最小间隔 %s；字数上限 %d；附近频道可视半径 %.1f 米\r",
		who, mute, chatMinInterval, chatTextLimit, chatVisualRange)
}

// gmChatSay gm chat <who> say [频道] <文本…>：首位是数字＝频道（缺省 1 附近），其余
// 拼回一行、下划线转空格。
func (s *Server) gmChatSay(nc net.Conn, pl *Player, who string, fields []string) {
	if len(fields) < 4 {
		fmt.Fprint(nc, ">usage: gm chat <who> say [频道] <文本…>（下划线转空格）\r")
		return
	}
	channel := chatChannelNear
	rest := fields[3:]
	if n, err := strconv.Atoi(rest[0]); err == nil && len(rest) >= 2 {
		channel, rest = int32(n), rest[1:]
	}
	text := strings.TrimSpace(strings.ReplaceAll(strings.Join(rest, " "), "_", " "))
	if text == "" {
		fmt.Fprint(nc, ">gm chat say: 文本为空\r")
		return
	}
	pl.chat.lastAt = time.Time{} // GM 代说不吃频率闸
	sent := s.speak(pl, channel, text, "")
	fmt.Fprintf(nc, ">gm chat say: %s 在%s频道说 %q → %d 人（0x1A）\r", who, chatChannelName(channel), text, sent)
}
