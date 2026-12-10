package fssoloworld

// jiuyinzhi.go 九阴志（C2S 770 CLIENT_CUSTOMMSG_JIUYINZHI_GET_INFO；S2C 416 域消息、
// 419 阶段）。章节表在 internal/jyzdata（jiuyinzhi.idres 的开启条件 / 完成结果条数）。
//
// 客户端契约（form_9yinzhi_main.lua、define/jiuyinzhi_define.lua；参考服
// ninjiuzhi.go 同源）：
//
//	C2S 770  [770, 玩家名, 子令, 参数…]——子令在第三位：
//	         1 打开｜2 取某一章 [章下标（0 基）]｜3 取某一章详情 [章下标]｜4 查高亮｜
//	         5 点主界面九阴志按钮｜6 人物面板查当前阶段｜7 领奖 [奖励号]
//	S2C 416  [416, "DomainJiuYinZhi", 子消息, 载荷…]（主表单不在时客户端丢弃）：
//	         2 章节数 [N]——客户端收到后自己逐章发 770/2，收齐 N 条 3 才显示
//	         3 某一章 [章下标, 键干 "sow_chapter_1", 状态 0 未开启 / 1 进行中 / 2 已完成]
//	         4 详情 [章下标, "0,1,…", 完成结果条数, 必要 ";…" , 上限 ";…", 当前 ";…" ,
//	            率先门派 ";…", 关联 "", 依赖 ";…"]——九个参数，少一个客户端不解；
//	            分号串必须带尾分号（客户端 parseEventString 拿「段数 − 1」当有效条数，
//	            不带尾分号最后一条会被补成空）
//	         5 开奖励窗 / 6 关奖励窗
//	S2C 419  [419, 阶段]：写 client_player.jyz_step——人物面板（宝物栏 / 一步换装）的
//	         宝箱锁拿它查 share/Rule/RandomEquipRule/BoxLevel.ini 的 [下档, 上档] 区间；
//	         缺省 1＝只开第一档。属性商城 / 师徒商店的档位走它们自己的消息，不读它。
//	         阶段夹到宝箱表的末档再发（jyzClientStepMax）：新宝箱格那组只到 6，发 7
//	         以上一行都不中。
//
// 官服形（2026-11 抓包 19 份，tmp/sys16/pcap/all_*.bin）：416 / 419 都是 770/6 的应答，
// 登录 / 切图序列里没有不请自来的 m416——客户端没开人物面板的那些流（车夫 / 技能 /
// 群战）一帧都没有。开人物面板 / 宝物栏 → C2S [770, "", 6]（名字位是空串）→ S2C
// [416, "DomainJiuYinZhi", 6]（关奖励窗；主表单不在时客户端丢弃）＋本次进场第一次查才有
// 的 [419, 阶段]；同一次进场里重查只回 416/6，退到选角再进又回一次。
//
// 阶段是每个区服一个全局数（本服进程级，不落库）：官服同时有 4 / 5 / 6 三个进度的服
// （网关指向 :8030 → 4、:7110 → 5、:7070 → 6，同服所有号一致）。阶段 s 时第 1..s−1 章
// 已完成，第 s 章进行中（active＝s 时）或未开启。没开启的章不下发——客户端会把状态 0
// 的章渲染成空白卡。缺省阶段 4（「初始账号登陆-任务-入门」那个服；NINEYIN_JYZ_STAGE 或
// gm jyz 改）：二内 / 三内 / 镇派三章已完成、四内进行中。
// m414 "gamestep" 是新手引导阶段（entergen/guide.go），与这里的阶段不是一回事，不动。

import (
	"fmt"
	"net"
	"os"
	"strconv"
	"strings"
	"sync"

	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/jyzdata"
	"github.com/lizhanyin/9yin-server-go/internal/npcfeed"
)

// 消息号与域。
const (
	serverJiuYinZhiDomain int32 = 416 // 九阴志域消息（form_9yinzhi_main.custom_message_callback）
	serverJiuYinZhiStep   int32 = 419 // custom_jiuyinzhi_current_step_msg：当前阶段
	jyzDomain                   = "DomainJiuYinZhi"
)

// S2C 416 子消息（5 开奖励窗、1 错误码本服不发：各章没有真实进度，奖励窗不开）。
const (
	jyzMsgEventCount  int32 = 2
	jyzMsgEvent       int32 = 3
	jyzMsgEventDetail int32 = 4
	jyzMsgCloseAward  int32 = 6
)

// C2S 770 子令（define/jiuyinzhi_define.lua；1 打开 / 4 查高亮 / 5 点主界面按钮走
// default，只回章节数）。
const (
	jyzSubGetEvent    int32 = 2
	jyzSubEventDetail int32 = 3
	jyzSubCurrentStep int32 = 6
	jyzSubGetAward    int32 = 7
)

// 章节状态。
const (
	jyzStateNone      int32 = 0
	jyzStateProgress  int32 = 1
	jyzStateCompleted int32 = 2
)

// jyzClientStepMax 419 下发的阶段上限＝宝箱表（BoxLevel.ini）的末档：Treasure 一组
// 0–1 / 2 / 3–12 三档，NewTreasure 一组 3 / 4 / 5 / 6 四档——阶段 7 以上 NewTreasure
// 一行都不中，新宝箱格算成 0 个（GM 拨到 7 以上、或「全部完成」的章数 + 1 都要夹到 6）。
const jyzClientStepMax int32 = 6

// jyzDefaultStage 缺省阶段＝4：官服「初始账号登陆-任务-入门」那个区服的阶段（同服四个
// 号一致）——二内 / 三内 / 镇派三章已完成、四内进行中。章数不够的目录退到「全部完成」。
const jyzDefaultStage int32 = 4

// jyzStageEnv 区服阶段的起步值：NINEYIN_JYZ_STAGE=<阶段>（没设 / 非法＝jyzDefaultStage）。
const jyzStageEnv = "NINEYIN_JYZ_STAGE"

// 全服阶段簿记（jyzMu 保护）。
var (
	jyzMu     sync.Mutex
	jyzStage  int32       // 阶段；0＝没设（看 env NINEYIN_JYZ_STAGE，再退 jyzDefaultStage）
	jyzActive = int32(-1) // 进行中的章；-1＝没设（＝阶段那一章）；0＝没有；n＝第 n 章
)

func (s *Server) jyzCatalog() *jyzdata.Catalog {
	return jyzdata.Cached(npcfeed.ResolveRoot())
}

// jyzStageFromEnv NINEYIN_JYZ_STAGE：没设 / 非法 / 非正＝0（用缺省）。
func jyzStageFromEnv() int32 {
	value, err := strconv.Atoi(strings.TrimSpace(os.Getenv(jyzStageEnv)))
	if err != nil || value <= 0 {
		return 0
	}
	return int32(value)
}

// jyzStageOf 下发用的阶段与进行中的章：设了用设的（env 或 GM），没设＝jyzDefaultStage；
// 超过章数 + 1 夹回去。进行中的章没设时＝阶段那一章。
func jyzStageOf(total int) (stage, active int32) {
	jyzMu.Lock()
	stage, active = jyzStage, jyzActive
	jyzMu.Unlock()
	if stage <= 0 {
		stage = jyzStageFromEnv()
	}
	if stage <= 0 {
		stage = min(jyzDefaultStage, int32(total+1))
	}
	if stage > int32(total+1) {
		stage = int32(total + 1)
	}
	if active < 0 {
		active = stage
	}
	if active != 0 && (active != stage || active < 1 || active > int32(total)) {
		active = 0
	}
	return stage, active
}

// jyzChapterState 第 index 章（1 起）在给定阶段下的状态。
func jyzChapterState(index int, stage, active int32) int32 {
	switch {
	case int32(index) < stage:
		return jyzStateCompleted
	case int32(index) == stage && active != 0:
		return jyzStateProgress
	}
	return jyzStateNone
}

// jyzEmitted 本次下发的章节数＝已完成的章＋（有则）进行中的那章，不超过章数。
func jyzEmitted(total int, stage, active int32) int {
	count := int(stage - 1)
	if active != 0 {
		count++
	}
	if count > total {
		count = total
	}
	if count < 0 {
		count = 0
	}
	return count
}

// handleJiuYinzhiQuery C2S 770 [770, 玩家名, 子令, 参数…]。人物面板那一路（子令 6）
// 兼作小体格的 BodyScale 补推（bodysize.go）。
func (s *Server) handleJiuYinzhiQuery(pl *Player, message entergen.CustomInbound) {
	v := message.Values
	if len(v) < 3 {
		s.trace("jiuyinzhi: 770 参数不足 client=%d values=%d", pl.Conn1, len(v))
		return
	}
	sub, ok := v[2].ExactInt32()
	if !ok {
		s.trace("jiuyinzhi: 770 子令不是整数 client=%d", pl.Conn1)
		return
	}
	switch sub {
	case jyzSubCurrentStep:
		// 官服形：回 416/6（关奖励窗——主表单不在时客户端丢弃）＋本次进场第一次查才回 419。
		if frame, err := jyzDomainFrame(jyzMsgCloseAward); err == nil {
			s.sendToClient(pl, frame)
		}
		s.jyzAnswerStep(pl, false)
		s.bodyScaleRedelay(pl)
	case jyzSubGetEvent, jyzSubEventDetail:
		index := 0
		if len(v) > 3 {
			if n, ok := v[3].ExactInt32(); ok {
				index = int(n)
			}
		}
		if sub == jyzSubGetEvent {
			s.jyzPushEvent(pl, index)
		} else {
			s.jyzPushDetail(pl, index)
		}
	case jyzSubGetAward:
		// 领奖：本服各章事件条目没有真实进度，奖励窗不开；只留痕。
		award := ""
		if len(v) > 3 {
			award = v[3].Text
		}
		s.trace("jiuyinzhi: 领奖 %q 未实装 client=%d", award, pl.Conn1)
	default: // 打开 / 查高亮 / 点主界面按钮：都只给章节数（客户端自己逐章来取）
		s.jyzPushCount(pl)
	}
}

// jyzDomainFrame S2C 416 [416, 域, 子消息, 载荷…]。
func jyzDomainFrame(sub int32, values ...entergen.CustomValue) ([]byte, error) {
	args := make([]entergen.CustomValue, 0, len(values)+2)
	args = append(args, entergen.CustomString(jyzDomain), entergen.CustomInt(sub))
	return entergen.CustomMessageFrame(serverJiuYinZhiDomain, append(args, values...)...)
}

// jyzPushCount 416/2 章节数。
func (s *Server) jyzPushCount(pl *Player) {
	c := s.jyzCatalog()
	stage, active := jyzStageOf(c.Len())
	if frame, err := jyzDomainFrame(jyzMsgEventCount, entergen.CustomInt(int32(jyzEmitted(c.Len(), stage, active)))); err == nil {
		s.sendToClient(pl, frame)
	}
}

// jyzPushEvent 416/3 某一章的键干与状态（index 0 基；不在下发范围内的不回）。
func (s *Server) jyzPushEvent(pl *Player, index int) {
	c := s.jyzCatalog()
	stage, active := jyzStageOf(c.Len())
	if index < 0 || index >= jyzEmitted(c.Len(), stage, active) {
		return
	}
	chapter, _ := c.Chapter(index + 1)
	frame, err := jyzDomainFrame(jyzMsgEvent, entergen.CustomInt(int32(index)),
		entergen.CustomString(chapter.ResName), entergen.CustomInt(jyzChapterState(index+1, stage, active)))
	if err != nil {
		s.trace("jiuyinzhi: 416/3 帧编码失败 client=%d: %v", pl.Conn1, err)
		return
	}
	s.sendToClient(pl, frame)
}

// jyzPushDetail 416/4 某一章详情（index 0 基）。开启条件逐条：文案序号（0 基）、
// 必要 1、上限 1、当前 0 / 1、率先门派 0（无）、依赖 0（未锁）。
func (s *Server) jyzPushDetail(pl *Player, index int) {
	c := s.jyzCatalog()
	stage, active := jyzStageOf(c.Len())
	if index < 0 || index >= jyzEmitted(c.Len(), stage, active) {
		return
	}
	chapter, _ := c.Chapter(index + 1)
	if chapter.Events <= 0 {
		return
	}
	done := jyzChapterState(index+1, stage, active) == jyzStateCompleted
	// 分号串带尾分号：客户端 parseEventString 把「段数 − 1」当有效条数，少了它最后
	// 一条会被补成空。
	repeat := func(value string) string {
		return strings.Repeat(value+";", chapter.Events)
	}
	serial := make([]string, 0, chapter.Events)
	for i := 0; i < chapter.Events; i++ {
		serial = append(serial, strconv.Itoa(i)) // 客户端取值后 +1 → _ep_<i+1>
	}
	current := "0"
	if done {
		current = "1"
	}
	frame, err := jyzDomainFrame(jyzMsgEventDetail,
		entergen.CustomInt(int32(index)),
		entergen.CustomString(strings.Join(serial, ",")),
		entergen.CustomInt(int32(chapter.Results)),
		entergen.CustomString(repeat("1")),
		entergen.CustomString(repeat("1")),
		entergen.CustomString(repeat(current)),
		entergen.CustomString(repeat("0")),
		entergen.CustomString(""),
		entergen.CustomString(repeat("0")),
	)
	if err != nil {
		s.trace("jiuyinzhi: 416/4 帧编码失败 client=%d: %v", pl.Conn1, err)
		return
	}
	s.sendToClient(pl, frame)
}

// jyzClientStep 419 该发的阶段：夹到宝箱表末档（416 的章节下发仍按真实阶段）。
func jyzClientStep(stage int32) int32 {
	return min(stage, jyzClientStepMax)
}

// jyzAnswerStep 770/6 的 419：本次进场还没告诉过客户端当前阶段（或阶段变了）才发——官服
// 同一次进场里重查只回 416/6，退到选角再进又回一次（jyzEnterReset 清）。force 用于 GM
// 改了阶段：不管告诉过没有都重发。
func (s *Server) jyzAnswerStep(pl *Player, force bool) {
	stage, _ := jyzStageOf(s.jyzCatalog().Len())
	step := jyzClientStep(stage)
	if pl.jyzToldStep == step && !force {
		return
	}
	if frame, err := entergen.CustomMessageFrame(serverJiuYinZhiStep, entergen.CustomInt(step)); err == nil {
		s.sendToClient(pl, frame)
		pl.jyzToldStep = step
	}
}

// jyzEnterReset 登录就绪 / 切图重入：下次 770/6 重新回 419。官服在这里不主动推阶段
// （客户端没开人物面板时收到 419 也不落 jyz_step——refresh_step 见表单不在就返回）。
func jyzEnterReset(pl *Player) {
	pl.jyzToldStep = 0
}

// ---- GM ----

// gmJyzCommand gm jyz <who> [status | stage <阶段> | active <章>]：区服阶段的读数与测试
// 动作（进程级，不落库；没设＝NINEYIN_JYZ_STAGE，再退缺省 4）。
func (s *Server) gmJyzCommand(nc net.Conn, pl *Player, who string, fields []string) {
	c := s.jyzCatalog()
	if len(fields) >= 4 {
		value, err := strconv.ParseInt(fields[3], 10, 32)
		if err != nil {
			fmt.Fprintf(nc, ">gm jyz: %q 不是整数\r", fields[3])
			return
		}
		jyzMu.Lock()
		switch fields[2] {
		case "stage":
			jyzStage = int32(value) // 0＝回到缺省
		case "active":
			jyzActive = int32(value) // 0＝没有进行中的章；-1＝回到缺省（＝阶段那一章）
		default:
			jyzMu.Unlock()
			fmt.Fprintf(nc, ">usage: gm jyz %s [status | stage <阶段> | active <章>]\r", who)
			return
		}
		jyzMu.Unlock()
	}
	stage2, active2 := jyzStageOf(c.Len())
	jyzMu.Lock()
	stage, active := jyzStage, jyzActive // 动作之后的设值（回显要打新的）
	jyzMu.Unlock()
	envText := strings.TrimSpace(os.Getenv(jyzStageEnv))
	if envText == "" {
		envText = "未设"
	}
	fmt.Fprintf(nc, ">gm jyz: %s 目录 %d 章；阶段 %d（设 %d，env %s，419 发 %d）进行中章 %d（设 %d）；下发 %d 章\r",
		who, c.Len(), stage2, stage, envText, jyzClientStep(stage2), active2, active, jyzEmitted(c.Len(), stage2, active2))
	if len(fields) >= 4 && fields[2] == "stage" {
		s.jyzAnswerStep(pl, true) // 人物面板宝箱锁跟着阶段走
	}
}
