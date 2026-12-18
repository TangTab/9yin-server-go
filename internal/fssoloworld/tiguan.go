package fssoloworld

// tiguan.go 踢馆（参考服 cmd/protocol-probe/tiguan.go 的口径；全部是参考服自推——
// 参考仓里没有 865 / 868 / 287 / 250 的官服抓包，未真机）。
//
//	入口      入口 NPC（tgnpc 奇数号）主对话多一行「挑战」[878000000] → 选择窗
//	          （挑战 [878000001] / 加入 [878000002] / 离开）；或客户端直接发
//	          C2S 865/6 [865,6,馆ID]
//	准备      CurGuanID=馆号、TeamCaptain=本人名（客户端的队长门要它）→ [287,4,0,馆ID,入口NPC]
//	轮盘      [865,4,0] 开 → [287,4,1,馆ID,入口NPC]；[865,4,1] / [868,1] 压 → [287,4,2,
//	          馆ID,入口NPC,组号]（10 秒不压服务端兜底压）
//	开打      m1 [2,"ui_tiguan_npcname_<馆主小写>]；馆主 + 小怪现生成在馆界重心（只有
//	          挑战者自己看得到——运行时对象按生成者登记）；限时表行 tiguanchallenge_fight
//	          30 分钟 ＋ [250]
//	胜负      条件节的 Must 行（击杀馆主）全满足＝成功（击杀咽喉点里只记进度，出结果
//	          推到战斗时钟下一拍——死亡簇还在给尸体排清尸 / 生成掉落）；30 分钟到＝超时；
//	          出口 NPC「结算」[878000003] 按当时进度判＝成功 / 失败。结果 [287,0,0成功|1失败|
//	          2超时] → 成功把拜服奖励箱（tool_item 里的箱子道具）发进背包（背包放不下的
//	          留着等 [865,5] 再发）→ 限时表行 tiguanchallenge_leave 60 秒，到点自动离馆
//	离馆      [865,7] / 出口 NPC「离开」[878000004]：撤限时行＋[250]、CurGuanID=0、
//	          TeamCaptain 复位、还活着的怪清掉（尸体留给正常清尸流程）、同图传送到出馆
//	          落点 TransOut
//	切图/下线 会话作废（切图前还活着的怪发移除帧清掉；尸体随拥有者的运行时对象在离场时清）
//
// 与参考服的差别：参考服是原地阶段切换（场景 SubSceneNo 相位过滤），本仓的静态目录把
// bosstg / montg 族闸掉了（SubSceneNo 非零不进公共场景），所以怪改成按条件节现生成；
// 没做：组队（加入 / 3 TEAM_STATE / 多人）、1 ONE_INFO / 2 ALL_INFO 应答、每日次数限
// 制、快递拜服扣道具、ForceRec 行、馆界越界 40 秒自动离馆。

import (
	"fmt"
	"math"
	"math/rand"
	"net"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/npcfeed"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
	"github.com/lizhanyin/9yin-server-go/internal/rule"
	"github.com/lizhanyin/9yin-server-go/internal/tiguandata"
)

// C2S 865 的子令（form_tiguan_util.lua；参考服同名常量）。
const (
	clientCustomTiguan     int32 = 865
	clientCustomTiguanRoll int32 = 868 // 轮盘到点的数值请求（Lua 按钮走 865/4）

	tiguanSubOneInfo   int32 = 1
	tiguanSubAllInfo   int32 = 2
	tiguanSubTeamState int32 = 3
	tiguanSubSelectNPC int32 = 4
	tiguanSubBoxOpen   int32 = 5
	tiguanSubSwitch    int32 = 6
	tiguanSubLeave     int32 = 7
	tiguanSubFast      int32 = 8
)

// S2C 287（tiguan_all_msg；客户端消息槽 589=2×287+15 的数值号）。
const (
	serverTiguanMsg        int32 = 287
	tiguanMsgFinishResult  int32 = 0
	tiguanMsgEnterGuanStep int32 = 4
	tiguanStepInit         int32 = 0
	tiguanStepStart        int32 = 1
	tiguanStepStop         int32 = 2
	tiguanResultOK         int32 = 0
	tiguanResultFail       int32 = 1
	tiguanResultTimeout    int32 = 2

	tiguanFightRow   = "tiguanchallenge_fight"
	tiguanFightTitle = 30336
	tiguanLeaveRow   = "tiguanchallenge_leave"
	tiguanLeaveTitle = 30325

	tiguanTalkOpen      int32 = 878000000 // 入口主对话的「挑战」行
	tiguanTalkChallenge int32 = 878000001 // 选择窗「挑战」
	tiguanTalkJoin      int32 = 878000002 // 选择窗「加入」（组队，未做）
	tiguanTalkSettle    int32 = 878000003 // 出口「结算」
	tiguanTalkLeave     int32 = 878000004 // 出口「离开」
)

var (
	tiguanScoreBoss    = rule.Int32("Tiguan", "ScoreBoss", "Value", 120, "击杀首领的积分") // 参考服 killScoreBossNPC
	tiguanScoreTrash   = rule.Int32("Tiguan", "ScoreTrash", "Value", 10, "击杀小怪的积分")
	tiguanFightSeconds = rule.Int("Tiguan", "FightSeconds", "Value", 30*60, "一局战斗时长（秒）")
	tiguanLeaveSeconds = rule.Int("Tiguan", "LeaveSeconds", "Value", 60, "离场倒计时（秒）")
	tiguanRouletteWait = rule.Duration("Tiguan", "RouletteWait", "MS", 10*time.Second, "轮盘到点的等待时长")
	tiguanSpawnCap     = rule.Int("Tiguan", "SpawnCap", "Value", 10, "一局最多现生成几只怪")
	tiguanTrashEach    = rule.Int("Tiguan", "TrashEach", "Value", 2, "可选行每行至多生成几只")
	tiguanSpawnRadius  = rule.Float("Tiguan", "SpawnRadius", "Value", 5.0, "小怪围着馆界重心几米")
)

// npcMarkTiguan 踢馆菜单行的 mark（funcID / 文案走 npcService 的显式列，mark 只作标识）。
// 取在服务 mark 族（0x1001–0x1009）与火浣台族（0x100A–0x100C、兑换行 0x1010–0x104F）
// 之外：落进兑换行段会被 treasureMenuFuncID 当成第几条兑换行。
const npcMarkTiguan uint16 = 0x1100

// tiguanPhase 一局走到哪了。
type tiguanPhase uint8

const (
	tiguanReady    tiguanPhase = iota // 已 INIT，等开轮盘
	tiguanRoulette                    // 轮盘转着
	tiguanFight                       // 打斗中（限时走着）
	tiguanDone                        // 已出结果，等离馆
)

func (ph tiguanPhase) String() string {
	switch ph {
	case tiguanRoulette:
		return "roulette"
	case tiguanFight:
		return "fight"
	case tiguanDone:
		return "done"
	}
	return "ready"
}

// tiguanProgress 一条成功条件的进度。
type tiguanProgress struct {
	def     tiguandata.Condition
	current int
}

// tiguanSession 一个玩家的一局（Player.tiguan；事件循环上读写，不落库）。
type tiguanSession struct {
	guan          *tiguandata.Guan
	entrance      wireIdent // 入口 NPC 的对象号（287 里带）
	group         int32     // 轮盘选中的组
	condition     int       // 成功条件节号
	conds         []tiguanProgress
	score         int32
	spawns        []uint32 // 本局现生成的怪
	phase         tiguanPhase
	result        int32     // 已出的结果
	award         []string  // 还没发出去的奖励箱（背包放不下 / 没有目录条目；[865,5] 再试）
	timerRow      string    // 当前挂着的限时表行键（""＝没挂）
	rouletteAt    time.Time // 轮盘兜底压的时刻
	fightDeadline time.Time
	closeAt       time.Time // 出结果后自动离馆的时刻
}

// tiguanLoad 读表的缝（测试换成合成目录）。
var tiguanLoad = func(root string) (*tiguandata.Catalog, error) {
	return tiguandata.Load(filepath.Join(root, "share", "war"), filepath.Join(root, "share", "rule"),
		filepath.Join(root, "ini", "ui"))
}

// tiguanPick 轮盘从候选组里选一个（测试缝）。
var tiguanPick = func(groups []int) int { return groups[rand.Intn(len(groups))] }

// tiguanCatalog 馆表（每个 Server 按数据根读一次；读不出来＝nil，865 整体不接，
// 且不再重试——每次点 NPC 都会问一次，失败重读只会刷日志）。
func (s *Server) tiguanCatalog() *tiguandata.Catalog {
	if s.tiguanCat == nil && !s.tiguanCatTried {
		s.tiguanCatTried = true
		cat, err := tiguanLoad(npcfeed.ResolveRoot())
		if err != nil {
			s.trace("tiguan: 馆表读不出来，865 不接: %v", err)
			return nil
		}
		s.tiguanCat = cat
		if len(cat.Missing) > 0 {
			s.trace("tiguan: 缺表（对应功能降级）: %v", cat.Missing)
		}
		s.trace("tiguan: 馆 %d 奖励 %d 条件节 %d 入口 %d 出口 %d 馆界 %d", len(cat.Guans), len(cat.Awards),
			len(cat.Conditions), len(cat.Entrances), len(cat.Exits), len(cat.Borders))
	}
	return s.tiguanCat
}

// ---- C2S ----

// handleTiguanCommand C2S 865 / 868（custom.go 分发；id 是消息号）。
func (s *Server) handleTiguanCommand(pl *Player, id int32, message entergen.CustomInbound) {
	if !s.requireRoleState(pl, clientCustomTiguan) {
		return
	}
	v := message.Values
	arg := func(i int) int32 {
		if len(v) > i {
			if n, ok := v[i].ExactInt32(); ok {
				return n
			}
		}
		return 0
	}
	if id == clientCustomTiguanRoll {
		s.tiguanSelect(pl, arg(1)) // [868,1]＝压轮盘
		return
	}
	switch arg(1) {
	case tiguanSubSelectNPC:
		s.tiguanSelect(pl, arg(2))
	case tiguanSubSwitch:
		s.tiguanStart(pl, pl.wireIdent(), int(arg(2)))
	case tiguanSubFast:
		// 快递拜服＝直接算成功（扣道具没做）。只对这一条刚开出来的局：馆号不对时开不成，
		// 不能拿上一局来强转（已出结果的局再转一次就重发奖励）。
		if ss := s.tiguanStart(pl, pl.wireIdent(), int(arg(2))); ss != nil {
			ss.phase = tiguanFight // 没经过轮盘直接进「打斗中」，出结果那一套照走
			s.tiguanFinish(pl, ss, tiguanResultOK)
		}
	case tiguanSubLeave:
		s.tiguanLeave(pl)
	case tiguanSubBoxOpen:
		// [865,5,0,馆ID]：拜服箱——成功时已经发过一轮，这里只补上次没发出去的
		// （背包放不下之类）。
		if ss := pl.tiguan; ss != nil && ss.phase == tiguanDone && ss.result == tiguanResultOK &&
			len(ss.award) > 0 {
			s.tiguanAward(pl, ss)
		}
	case tiguanSubOneInfo, tiguanSubAllInfo, tiguanSubTeamState:
		s.trace("tiguan: 865/%d 未做（详情 / 总览 / 队伍状态）client=%d", arg(1), pl.Conn1)
	default:
		s.trace("tiguan: 865/%d 不认识 client=%d", arg(1), pl.Conn1)
	}
}

// ---- 状态机 ----

// tiguanStart 开一局（865/6，或入口 NPC 的「挑战」）：上一局先收掉，推 INIT。开不成
// 返回 nil，上一局不动。
func (s *Server) tiguanStart(pl *Player, entrance wireIdent, guanID int) *tiguanSession {
	cat := s.tiguanCatalog()
	if cat == nil {
		return nil
	}
	g, ok := cat.Get(guanID)
	if !ok {
		s.trace("tiguan: 没有馆 %d client=%d", guanID, pl.Conn1)
		return nil
	}
	if len(g.ChallengeGroups) == 0 {
		s.trace("tiguan: 馆 %d 没有轮盘组 client=%d", g.ID, pl.Conn1)
		return nil
	}
	// 人得在馆的那座场景里：怪是按馆界重心现生成在挑战者跟前的，别处发 865/6 就是凭空刷怪。
	// 只比查得到场景号的——scenes.ini 没收录的场景目录（馆 8 / 9 / 10 / 14 / 34 / 35 的）
	// 号是 -1，拿它比就把这些馆闸死了。
	scene := playerScene(pl)
	if scene == "" {
		return nil
	}
	if id := s.sceneNPCCatalog(scene).sceneID; id >= 0 && id != g.SceneID {
		s.trace("tiguan: 馆 %d 在场景 %d，client=%d 在 %s（场景 %d），不开", g.ID, g.SceneID, pl.Conn1, scene, id)
		return nil
	}
	if old := pl.tiguan; old != nil {
		s.tiguanClearTimer(pl, old)
		s.tiguanDespawn(pl, old)
	}
	pl.tiguan = &tiguanSession{guan: g, entrance: entrance}
	s.tiguanProps(pl, int32(g.ID), pl.Name)
	s.tiguanStep(pl, tiguanStepInit)
	s.trace("tiguan: INIT 馆=%d 候选组=%v client=%d", g.ID, g.ChallengeGroups, pl.Conn1)
	return pl.tiguan
}

// tiguanSelect 轮盘：0 开、1 压（865/4 或 868）。
func (s *Server) tiguanSelect(pl *Player, action int32) {
	ss := pl.tiguan
	if ss == nil {
		s.trace("tiguan: 没有进行中的一局，轮盘 %d 不理 client=%d", action, pl.Conn1)
		return
	}
	switch action {
	case 0:
		if ss.phase != tiguanReady {
			return
		}
		if ss.group == 0 {
			ss.group = int32(tiguanPick(ss.guan.ChallengeGroups))
		}
		ss.phase, ss.rouletteAt = tiguanRoulette, combatNow().Add(tiguanRouletteWait)
		s.tiguanStep(pl, tiguanStepStart)
		s.after(tiguanRouletteWait, func() { s.tiguanTick(pl, ss) })
		s.trace("tiguan: 轮盘开 馆=%d 选中组=%d client=%d", ss.guan.ID, ss.group, pl.Conn1)
	case 1:
		if ss.phase != tiguanRoulette {
			s.trace("tiguan: 轮盘没在转，压轮盘不理 client=%d", pl.Conn1)
			return
		}
		s.tiguanStop(pl, ss)
	default:
		s.trace("tiguan: 轮盘动作 %d 不认识 client=%d", action, pl.Conn1)
	}
}

// tiguanStop 压轮盘：[287,4,2,馆,入口,组] 之后进打斗（客户端压与 10 秒兜底共用）。
func (s *Server) tiguanStop(pl *Player, ss *tiguanSession) {
	s.tiguanStep(pl, tiguanStepStop, entergen.CustomInt(ss.group))
	s.tiguanEnterFight(pl, ss)
}

// tiguanEnterFight 压轮盘之后：馆主名提示、按条件节生成怪、起限时。
func (s *Server) tiguanEnterFight(pl *Player, ss *tiguanSession) {
	cat := s.tiguanCatalog()
	if cat == nil {
		return
	}
	guan := ss.guan
	ss.condition = int(ss.group)
	if mapped := guan.ChallengeConditions[int(ss.group)]; mapped > 0 {
		ss.condition = mapped
	}
	defs := cat.ConditionsFor(ss.condition)
	if len(defs) == 0 {
		// 条件节缺＝不能白给成功：退回「杀掉馆表里的馆主各一次」。
		for _, boss := range guan.BossList {
			defs = append(defs, tiguandata.Condition{Type: 0, Identifier: boss, Need: 1, Must: true})
		}
	}
	ss.conds = nil
	for _, def := range defs {
		ss.conds = append(ss.conds, tiguanProgress{def: def})
		if def.Must && def.Type == 0 {
			s.lifeTip(pl, "ui_tiguan_npcname_"+strings.ToLower(def.Identifier))
		}
	}
	s.tiguanSpawn(pl, ss)
	if s.tiguanTimerRow(pl, ss, tiguanFightRow, tiguanFightTitle, tiguanFightSeconds) {
		s.trace("tiguan: 开打 馆=%d 组=%d 条件=%d 目标=%d 怪=%d client=%d", guan.ID, ss.group, ss.condition,
			len(ss.conds), len(ss.spawns), pl.Conn1)
		ss.phase, ss.fightDeadline = tiguanFight, combatNow().Add(time.Duration(tiguanFightSeconds)*time.Second)
		s.after(time.Duration(tiguanFightSeconds)*time.Second, func() { s.tiguanTick(pl, ss) })
		return
	}
	s.trace("tiguan: 限时行没发出去，馆=%d 这一局作废 client=%d", guan.ID, pl.Conn1)
	s.tiguanDespawn(pl, ss)
	pl.tiguan = nil
	s.tiguanProps(pl, 0, tiguanCaptainReset(pl))
}

// tiguanSpawn 按条件节的击杀行现生成怪：必须行各生成 Need 只（馆主，站馆界重心），可选
// 行每行至多 tiguanTrashEach 只（围着站一圈），总数不超过 tiguanSpawnCap。
func (s *Server) tiguanSpawn(pl *Player, ss *tiguanSession) {
	x, y, z, ok := s.tiguanCatalog().Borders.Center(ss.guan.ID)
	if !ok {
		x, y, z = float64(ss.guan.TransOut[0]), float64(ss.guan.TransOut[1]), float64(ss.guan.TransOut[2])
	}
	ss.spawns = nil
	ring := 0
	for _, c := range ss.conds {
		if c.def.Type != 0 {
			continue
		}
		count := c.def.Need
		if !c.def.Must {
			count = min(c.def.Need, tiguanTrashEach)
		}
		for i := 0; i < count && len(ss.spawns) < tiguanSpawnCap; i++ {
			px, pz := x, z
			if !c.def.Must || i > 0 {
				angle := float64(ring) * 2 * math.Pi / 8
				px, pz = x+tiguanSpawnRadius*math.Sin(angle), z+tiguanSpawnRadius*math.Cos(angle)
				ring++
			}
			id, err := s.tiguanSpawnOne(pl, c.def.Identifier, float32(px), float32(y), float32(pz))
			if err != nil {
				s.trace("tiguan: 生成 %s 失败: %v", c.def.Identifier, err)
				continue
			}
			ss.spawns = append(ss.spawns, id)
		}
	}
}

// tiguanSpawnOne 给玩家现生成一只怪：对象号取场景分配器，登记成它的
// 运行时对象（只有它看得到、离场随清），物化帧即时下发。
func (s *Server) tiguanSpawnOne(pl *Player, configID string, x, y, z float32) (uint32, error) {
	root := npcfeed.ResolveRoot()
	if root == "" {
		return 0, fmt.Errorf("NPC 数据根缺席")
	}
	templates, combat, err := npcfeed.LoadStore(root)
	if err != nil {
		return 0, err
	}
	spawn, err := npcfeed.SpawnFromTemplate(templates, combat, configID, nil, nil, 0, x, y, z, 0)
	if err != nil {
		return 0, err
	}
	if !attackable(spawn) {
		return 0, fmt.Errorf("模板 %s 不可被攻击（script=%s）", configID, spawn.Script)
	}
	pl.npcMu.Lock()
	scene, entered := pl.npcScene, pl.npcVisible != nil
	pl.npcMu.Unlock()
	if scene == "" || !entered {
		return 0, fmt.Errorf("角色尚未进入场景")
	}
	if spawn.ObjectID, spawn.OwnerID, err = s.allocDynamicIdent(scene); err != nil {
		return 0, err
	}
	frames, err := npcfeed.Frames([]npcfeed.Spawn{spawn}, npcForm())
	if err != nil {
		return 0, err
	}
	owner := persistKey(pl.Conn1, pl.Conn2)
	// 登记与视口簿记在同一把 npcMu 下落地：期间玩家已换场景就不落地。
	pl.npcMu.Lock()
	if pl.npcScene != scene || pl.npcVisible == nil {
		pl.npcMu.Unlock()
		return 0, fmt.Errorf("角色已离开场景")
	}
	s.dynamic.add(&dynamicObject{spawn: spawn, owner: owner, scene: scene})
	pl.npcVisible[spawn.ObjectID] = true
	pl.npcMu.Unlock()
	for _, frame := range frames {
		s.sendToClient(pl, frame)
	}
	return spawn.ObjectID, nil
}

// tiguanOnNpcDeath 击杀咽喉点（gmdummy.go afterNpcDeath）：打斗中杀的怪按条件节记进度；
// 条件就此全满足时出结果推到战斗时钟的下一拍（见 tiguanKill 的 deferFinish）。
func (s *Server) tiguanOnNpcDeath(f *npcFighter, killer *Player) {
	if f == nil {
		return
	}
	if killer == nil {
		// 不是哪个玩家打死的（攻击者不是玩家的伤害结算）：怪是谁现生成的算谁的——
		// 必须行的怪是一次性的，漏记这一杀这一局就再也凑不齐。
		if owner, ok := s.dynamic.ownerOf(f.spawn.ObjectID); ok {
			killer = s.playerByKey(owner)
		}
	}
	if killer == nil {
		return
	}
	ss := killer.tiguan
	if ss == nil || ss.phase != tiguanFight {
		return
	}
	s.tiguanKill(killer, ss, f.spawn.ConfigID, true)
}

// tiguanKill 记一次击杀：ConfigID 与条件行完全相等（不分大小写）才算；必须行全满足
// ＝成功。GM 的 kill 也走这里。
//
// deferFinish 用在击杀簇里（afterNpcDeath 的调用栈上）：那一栈还在给尸体排清尸 /
// 生成掉落、击杀帧还在缓冲里没发——在那里同步出结果，会把刚死的馆主连着战斗体一起
// 注销（掉落挂到已注销的战斗体上）、按下标删的关系行与缓冲里的那次删行错位、结果
// 帧抢在死亡帧前面。进度当场记（紧接着的「结算」看到的是已完成），结果等这一栈走完。
func (s *Server) tiguanKill(pl *Player, ss *tiguanSession, configID string, deferFinish bool) {
	key := strings.ToLower(strings.TrimSpace(configID))
	boss, changed := false, false
	for i := range ss.conds {
		c := &ss.conds[i]
		if c.def.Type != 0 || c.current >= c.def.Need || strings.ToLower(c.def.Identifier) != key {
			continue
		}
		c.current, changed = c.current+1, true
		boss = boss || c.def.Must
	}
	if !changed {
		return
	}
	if boss {
		ss.score += tiguanScoreBoss
	} else {
		ss.score += tiguanScoreTrash
	}
	done := tiguanCondsDone(ss)
	s.trace("tiguan: 进度 馆=%d 杀=%s 馆主=%t 积分=%d 完成=%t client=%d", ss.guan.ID, configID, boss,
		ss.score, done, pl.Conn1)
	if !done {
		return
	}
	if !deferFinish {
		s.tiguanFinish(pl, ss, tiguanResultOK)
		return
	}
	s.after(0, func() {
		if pl.tiguan == ss && ss.phase == tiguanFight {
			s.tiguanFinish(pl, ss, tiguanResultOK)
		}
	})
}

// tiguanCondsDone 必须行全满足；没有必须行时要求击杀行全满足。
func tiguanCondsDone(ss *tiguanSession) bool {
	hasMust, any := false, false
	for _, c := range ss.conds {
		any = true
		if !c.def.Must {
			continue
		}
		hasMust = true
		if c.def.Type != 0 || c.current < c.def.Need {
			return false
		}
	}
	if hasMust {
		return true
	}
	for _, c := range ss.conds {
		if c.def.Type == 0 && c.current < c.def.Need {
			return false
		}
	}
	return any
}

// tiguanFinish 出结果：撤打斗限时行、活着的怪清掉、成功发奖励箱、[287,0,结果]、起 60 秒
// 离馆限时。
func (s *Server) tiguanFinish(pl *Player, ss *tiguanSession, result int32) {
	if ss.phase != tiguanFight {
		return
	}
	ss.phase, ss.result = tiguanDone, result
	s.tiguanClearTimer(pl, ss)
	s.tiguanDespawn(pl, ss)
	if result == tiguanResultOK {
		ss.award = s.tiguanCatalog().AwardFor(ss.guan).LootBoxes(ss.score)
		s.tiguanAward(pl, ss)
	}
	if frame, err := entergen.CustomMessageFrame(serverTiguanMsg, entergen.CustomInt(tiguanMsgFinishResult),
		entergen.CustomInt(result)); err == nil {
		s.sendToClient(pl, frame)
	}
	if s.tiguanTimerRow(pl, ss, tiguanLeaveRow, tiguanLeaveTitle, tiguanLeaveSeconds) {
		ss.closeAt = combatNow().Add(time.Duration(tiguanLeaveSeconds) * time.Second)
		s.after(time.Duration(tiguanLeaveSeconds)*time.Second, func() { s.tiguanTick(pl, ss) })
	}
	s.trace("tiguan: 出结果 馆=%d 结果=%d 积分=%d client=%d", ss.guan.ID, result, ss.score, pl.Conn1)
}

// tiguanAward 发 ss.award 里的奖励箱（拜服箱＋够档的评价箱，当道具发进背包——它们是
// share/item/tool_item.ini 里的箱子道具，玩家在包里点开，不是场景对象）。背包放不下 /
// 没有目录条目的那一件留在 ss.award 里，[865,5] 再试；发不出去的不算给过。
func (s *Server) tiguanAward(pl *Player, ss *tiguanSession) {
	boxes := ss.award
	ss.award = nil
	granted := 0
	for _, box := range boxes {
		if !s.grantItemUnits(pl, box, 1, "tiguan award", func(row rolestate.BagItem, _ string) {
			s.pushBagRow(pl, row, box)
		}) {
			ss.award = append(ss.award, box)
			continue
		}
		granted++
		if frame, err := entergen.TaskItemGainNotice(box, 1); err == nil {
			s.sendToClient(pl, frame)
		}
	}
	if granted > 0 {
		s.sendRoleSave(pl)
	}
	s.trace("tiguan: 奖励 馆=%d 箱=%v 发出 %d 积分=%d client=%d", ss.guan.ID, boxes, granted, ss.score, pl.Conn1)
}

func (s *Server) tiguanSettle(pl *Player) {
	ss := pl.tiguan
	if ss == nil {
		s.trace("tiguan: 没有一局可结算 client=%d", pl.Conn1)
		return
	}
	switch ss.phase {
	case tiguanFight:
		if tiguanCondsDone(ss) {
			s.tiguanFinish(pl, ss, tiguanResultOK)
		} else {
			s.tiguanFinish(pl, ss, tiguanResultFail)
		}
	case tiguanDone:
		if frame, err := entergen.CustomMessageFrame(serverTiguanMsg, entergen.CustomInt(tiguanMsgFinishResult),
			entergen.CustomInt(ss.result)); err == nil {
			s.sendToClient(pl, frame)
		}
	default:
		s.trace("tiguan: 轮盘还没压，不能结算 client=%d", pl.Conn1)
	}
}

// tiguanLeave 离馆（[865,7] / 出口「离开」/ 出结果 60 秒后）：撤限时行、清怪、属性
// 复位、同图传送到出馆落点（走传送执行器：真 ident 的 0x1F ＋ 落位停止记录 ＋ 存档）。
func (s *Server) tiguanLeave(pl *Player) {
	ss := pl.tiguan
	if ss == nil {
		s.trace("tiguan: 不在馆里 client=%d", pl.Conn1)
		return
	}
	s.tiguanClearTimer(pl, ss)
	s.tiguanDespawn(pl, ss)
	pl.tiguan = nil
	s.tiguanProps(pl, 0, tiguanCaptainReset(pl))
	if out := ss.guan.TransOut; out[0] != 0 || out[2] != 0 {
		err := s.transferPlayer(pl, sceneDestination{
			Config: pl.roleState.Scene, Resource: pl.roleState.Resource, Instance: pl.playerInstanceNo(),
			Position: [4]float64{float64(out[0]), float64(out[1]), float64(out[2]), float64(out[3])},
		}, "tiguan leave")
		if err != nil {
			s.trace("tiguan: 离馆传送没做成: %v", err)
		}
	}
	s.trace("tiguan: 离馆 馆=%d 没发出的奖励箱 %d client=%d", ss.guan.ID, len(ss.award), pl.Conn1)
}

// tiguanCaptainReset 会话收尾时 TeamCaptain 该回到的值：局中建过队就还是队长名
// （队伍属性块归 team.go），否则清空。
func tiguanCaptainReset(pl *Player) string {
	if pl.team != nil {
		return pl.team.captainName
	}
	return ""
}

// tiguanAbort 切图前作废这一局（帧还发得出去：还活着的怪发移除帧清掉，尸体随拥有者的
// 运行时对象在离场时清）。
func (s *Server) tiguanAbort(pl *Player) {
	ss := pl.tiguan
	if ss == nil {
		return
	}
	s.tiguanClearTimer(pl, ss)
	s.tiguanDespawn(pl, ss)
	pl.tiguan = nil
	s.tiguanProps(pl, 0, tiguanCaptainReset(pl))
	s.trace("tiguan: 切图作废 馆=%d client=%d", ss.guan.ID, pl.Conn1)
}

// tiguanDrop 下线：不发帧，只丢会话。
func (s *Server) tiguanDrop(pl *Player) {
	if ss := pl.tiguan; ss != nil {
		pl.tiguan = nil
		s.trace("tiguan: 下线作废 馆=%d client=%d", ss.guan.ID, pl.Conn1)
	}
}

// tiguanTick 挂在战斗时钟上的三个到点：轮盘兜底压 / 打斗超时 / 出结果后自动离馆。
func (s *Server) tiguanTick(pl *Player, ss *tiguanSession) {
	if pl.tiguan != ss || pl.State != PlOnline {
		return
	}
	now := combatNow()
	switch {
	case ss.phase == tiguanRoulette && !now.Before(ss.rouletteAt):
		s.tiguanStop(pl, ss)
	case ss.phase == tiguanFight && !now.Before(ss.fightDeadline):
		s.tiguanFinish(pl, ss, tiguanResultTimeout)
	case ss.phase == tiguanDone && !now.Before(ss.closeAt):
		s.tiguanLeave(pl)
	}
}

// tiguanDespawn 本局现生成的怪：还活着的发移除帧注销。尸体不动——留给死亡簇排好的
// 清尸流程：提前注销会让那次清尸回调作废（尸体永远留在客户端上），刚被打死的那只
// 更是还在 afterNpcDeath 的栈里（掉落还没生成）。它们都是一次性对象，清尸之后自己注销。
func (s *Server) tiguanDespawn(pl *Player, ss *tiguanSession) {
	scene := playerScene(pl)
	for _, id := range ss.spawns {
		if f := s.existingFighter(scene, id); f != nil && f.isDead() {
			continue
		}
		s.releaseDynamic(id, true)
	}
	ss.spawns = nil
}

// ---- 帧 ----

// tiguanStep [287,4,step,馆ID,入口NPC(,组号)]。
func (s *Server) tiguanStep(pl *Player, step int32, extra ...entergen.CustomValue) {
	e := pl.tiguan.entrance
	values := []entergen.CustomValue{entergen.CustomInt(tiguanMsgEnterGuanStep), entergen.CustomInt(step),
		entergen.CustomInt(int32(pl.tiguan.guan.ID)), entergen.CustomObject(e.objectID, e.ownerID)}
	if frame, err := entergen.CustomMessageFrame(serverTiguanMsg, append(values, extra...)...); err == nil {
		s.sendToClient(pl, frame)
	} else {
		s.trace("tiguan: 287 编码失败: %v", err)
	}
}

// tiguanProps CurGuanID / TeamCaptain 两个属性各推一帧（参考服同：单属性帧）。
func (s *Server) tiguanProps(pl *Player, guanID int32, captain string) {
	id := pl.wireIdent()
	for _, prop := range []entergen.IndexedProperty{
		entergen.NamedProperty("CurGuanID", entergen.Int32Value(guanID)),
		entergen.NamedProperty("TeamCaptain", entergen.WideValue(captain)),
	} {
		if frame, err := entergen.ObjectPropertyFrame(id.objectID, id.ownerID, 0, []entergen.IndexedProperty{prop}); err == nil {
			s.sendToClient(pl, frame)
		} else {
			s.trace("tiguan: 属性帧编码失败: %v", err)
		}
	}
}

// tiguanTimerRow 挂一条限时表行（Time_Limit_Form_Rec 行 0，全局域）＋ [250]。
func (s *Server) tiguanTimerRow(pl *Player, ss *tiguanSession, key string, title, seconds int) bool {
	frame, err := entergen.CloneTimeLimitRowFrame(key, title, seconds, 1, combatNow().Add(time.Duration(seconds)*time.Second))
	if err != nil {
		s.trace("tiguan: 限时行编码失败: %v", err)
		return false
	}
	s.sendToClient(pl, frame)
	s.tiguanShowLimit(pl)
	ss.timerRow = key
	return true
}

// tiguanClearTimer 撤限时行＋[250]（没挂过＝零帧）。
func (s *Server) tiguanClearTimer(pl *Player, ss *tiguanSession) {
	if ss.timerRow == "" {
		return
	}
	s.sendToClient(pl, entergen.CloneTimeLimitRowDelFrame())
	s.tiguanShowLimit(pl)
	ss.timerRow = ""
}

func (s *Server) tiguanShowLimit(pl *Player) {
	if show, err := entergen.TimeLimitShowFrame(); err == nil {
		s.sendToClient(pl, show)
	}
}

// ---- NPC 菜单 ----

// tiguanMenuServices 踢馆 NPC 的菜单行：入口 NPC 主对话多一行「挑战」；出口 NPC 只在
// 有一局进行中时给「结算 / 离开」。
func (s *Server) tiguanMenuServices(pl *Player, configID string) []npcService {
	cat := s.tiguanCatalog()
	if cat == nil {
		return nil
	}
	key := strings.ToLower(strings.TrimSpace(configID))
	if e, ok := cat.Entrances[key]; ok {
		return []npcService{{mark: npcMarkTiguan, funcID: tiguanTalkOpen, textID: e.MenuID, value: key}}
	}
	if x, ok := cat.Exits[key]; ok && pl != nil && pl.tiguan != nil {
		return []npcService{
			{mark: npcMarkTiguan, funcID: tiguanTalkSettle, textID: x.SettleID, value: key},
			{mark: npcMarkTiguan, funcID: tiguanTalkLeave, textID: x.LeaveID, value: key},
		}
	}
	return nil
}

// tiguanMenuSelect 踢馆菜单行的回执（handleNPCMenuSelect 在服务域路由之前调）：
// 不是踢馆的行回 false。
func (s *Server) tiguanMenuSelect(pl *Player, menu *npcActiveMenu, funcID int32) bool {
	if funcID < tiguanTalkOpen || funcID > tiguanTalkLeave {
		return false
	}
	cat := s.tiguanCatalog()
	if cat == nil {
		return false
	}
	npcMenuMu.Lock()
	services := menu.services
	npcMenuMu.Unlock()
	key := ""
	for _, svc := range services {
		if svc.mark == npcMarkTiguan {
			key = svc.value
		}
	}
	if key == "" {
		return false
	}
	switch funcID {
	case tiguanTalkOpen:
		e := cat.Entrances[key]
		if e == nil {
			return true
		}
		// 主窗收掉 → 选择窗（标题＋挑战 / 加入 / 离开）。菜单簿记不动：选择窗两项的
		// 馆键与主对话那一行相同，回执照旧从它取。
		s.closeNPCTalk(pl)
		for _, frame := range tiguanChoiceFrames(menu.objectID, menu.ownerID, e) {
			s.sendToClient(pl, frame)
		}
	case tiguanTalkChallenge:
		s.closeNPCTalk(pl)
		s.clearNPCMenu(pl)
		if e := cat.Entrances[key]; e != nil {
			s.tiguanStart(pl, wireIdent{objectID: menu.objectID, ownerID: menu.ownerID}, e.GuanID)
		}
	case tiguanTalkJoin:
		s.closeNPCTalk(pl)
		s.clearNPCMenu(pl)
		s.trace("tiguan: 「加入」别人的馆没做 client=%d", pl.Conn1)
	case tiguanTalkSettle:
		s.closeNPCTalk(pl)
		s.clearNPCMenu(pl)
		s.tiguanSettle(pl)
	case tiguanTalkLeave:
		s.closeNPCTalk(pl)
		s.clearNPCMenu(pl)
		s.tiguanLeave(pl)
	}
	return true
}

// tiguanChoiceFrames 入口 NPC 的选择窗（m4 / m5 标题 / m6×3 / m7；离开行照参考服
// 「ui_form_talk_leave」）。
func tiguanChoiceFrames(objectID, ownerID uint32, e *tiguandata.Entrance) [][]byte {
	out := make([][]byte, 0, 6)
	add := func(frame []byte, err error) {
		if err == nil {
			out = append(out, frame)
		}
	}
	add(entergen.CustomMessageFrame(4))
	add(entergen.CustomMessageFrame(5, entergen.CustomString(e.TitleID)))
	add(entergen.CustomMessageFrame(6, entergen.CustomInt(tiguanTalkChallenge), entergen.CustomString(e.ChallengeID)))
	add(entergen.CustomMessageFrame(6, entergen.CustomInt(tiguanTalkJoin), entergen.CustomString(e.JoinID)))
	add(entergen.CustomMessageFrame(6, entergen.CustomInt(600000000), entergen.CustomString("ui_form_talk_leave")))
	add(entergen.CustomMessageFrame(7, entergen.CustomObject(objectID, ownerID)))
	return out
}

// ---- GM ----

// gmTiguanCommand gm tiguan <who> [status | list | start <馆ID> | roll | stop | kill <ConfigID>
// | settle | leave]。
func (s *Server) gmTiguanCommand(nc net.Conn, pl *Player, who string, fields []string) {
	cat := s.tiguanCatalog()
	if cat == nil {
		fmt.Fprint(nc, ">gm tiguan: 馆表缺席（数据根里没有 share/war/tiguan.ini）\r")
		return
	}
	usage := ">usage: gm tiguan " + who + " [status | list | start <馆ID> | roll | stop | kill <ConfigID> | settle | leave]\r"
	if len(fields) >= 3 {
		ss := pl.tiguan
		switch fields[2] {
		case "start":
			if len(fields) < 4 {
				fmt.Fprint(nc, usage)
				return
			}
			id, err := strconv.Atoi(fields[3])
			if _, ok := cat.Get(id); err != nil || !ok {
				fmt.Fprintf(nc, ">gm tiguan: 没有馆 %s\r", fields[3])
				return
			}
			if s.tiguanStart(pl, pl.wireIdent(), id) == nil {
				fmt.Fprintf(nc, ">gm tiguan: 馆 %d 没开成（人不在馆的那座场景里，看 trace）\r", id)
				return
			}
			fmt.Fprintf(nc, ">gm tiguan: 开馆 %d（已推 INIT；roll 开轮盘、stop 压轮盘开打）\r", id)
		case "roll":
			s.tiguanSelect(pl, 0)
		case "stop":
			s.tiguanSelect(pl, 1)
		case "kill":
			if len(fields) < 4 || ss == nil {
				fmt.Fprint(nc, usage)
				return
			}
			s.tiguanKill(pl, ss, fields[3], false)
			fmt.Fprintf(nc, ">gm tiguan: 记一次击杀 %s（积分 %d）\r", fields[3], ss.score)
		case "settle":
			s.tiguanSettle(pl)
		case "leave":
			s.tiguanLeave(pl)
		case "list":
			for _, id := range cat.Order {
				g := cat.Guans[id]
				fmt.Fprintf(nc, ">gm tiguan: 馆 %d 场景 %d 组 %v 馆主 %v 入口 %s\r", g.ID, g.SceneID,
					g.ChallengeGroups, g.BossList, tiguandata.EntryNPCOf(g.ID))
			}
		case "status":
		default:
			fmt.Fprint(nc, usage)
			return
		}
	}
	if ss := pl.tiguan; ss != nil {
		var goals []string
		for _, c := range ss.conds {
			goals = append(goals, fmt.Sprintf("%s %d/%d%s", c.def.Identifier, c.current, c.def.Need,
				map[bool]string{true: "*", false: ""}[c.def.Must]))
		}
		fmt.Fprintf(nc, ">gm tiguan: 馆 %d 阶段 %d 组 %d 条件 %d 积分 %d 结果 %d 怪 %d 限时行 %q 目标 %v\r",
			ss.guan.ID, ss.phase, ss.group, ss.condition, ss.score, ss.result, len(ss.spawns), ss.timerRow, goals)
		return
	}
	fmt.Fprintf(nc, ">gm tiguan: %s 不在馆里（共 %d 座馆；gm tiguan %s list 列馆）\r", who, len(cat.Guans), who)
}
