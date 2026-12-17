package fssoloworld

import (
	"encoding/binary"
	"sync"
	"sync/atomic"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/bufftrigger"
	"github.com/lizhanyin/9yin-server-go/internal/eventbus"
	"github.com/lizhanyin/9yin-server-go/internal/placedata"
	"github.com/lizhanyin/9yin-server-go/internal/reactor"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
	"github.com/lizhanyin/9yin-server-go/internal/tiguandata"
)

// Options Server 装配项。
type Options struct {
	Config Config
	// AppName 覆盖 cfg.AppName()（空=缺省 "world_<sid>"）。合一形态
	// 官方 main.lua 置 world.AppName = "unite_"..server_id。
	AppName string
	// Logf 日志钩（官方 WriteLine/CORE_TRACE 呈现）。
	Logf func(format string, args ...any)
	// ManualTick true 时不启动 1s 定时器（测试手动 Tick）。
	ManualTick bool
	// OnClosed Closed 态 + QuitOnClosed 后的退出钩（官方 nx_quit）。
	OnClosed func()
	// Scenes scenes.ini 装配面（可空；Start 前注入）。
	Scenes []SceneSpec
}

// AppNameOf 本实体对广播自宣的 app name（Options.AppName > 缺省）。
func (o Options) AppNameOf() string {
	if o.AppName != "" {
		return o.AppName
	}
	return o.Config.AppName()
}

// SceneSpec AddScene/AddPrototypeScene 装配参数（main.lua load_scene_config）。
type SceneSpec struct {
	Index    int
	Member   int
	Script   string
	Config   string
	Clonable bool
}

// chargeAgent charge 代理观测面（复用 internal/charge 由宿主接线；此处仅
// 连接态供 PlayerStateLogging 回退判定）。
type chargeAgent interface {
	Connected() bool
}

// Server 复刻 SoloWorld 实体（§二/§三/§七）。
type Server struct {
	opt    Options
	cfg    Config
	r      *reactor.Reactor
	inner  *InnerLink
	echo   *EchoConsole
	charge chargeAgent

	mu        sync.Mutex
	state     WorldState
	session   uint32 // 本实例会话号（dc_accounts.logged 域；开机复位门）
	broadID   int
	timerID   int
	innerPort int
	tickCnt   int
	frameStr  string // AppRecord 心跳呈现

	// onTick 测试钩：timerCheck 开头调用（nil＝无）。测试用它探测 timerCheck
	// 跑在哪个协程上（tickloop_test.go）。非测试代码不设。
	onTick func()

	players       *WorldPlayers
	scenes        *WorldScenes
	names         *NameUid
	pendingCreate map[uint32]createReq
	roleLocks     map[string]time.Time // +0x244 角色锁表（200s 自动解锁）
	accountLocks  map[string]time.Time // +0x254 账号锁表

	stopOnce sync.Once
	// stopped 已停服（Stop 置位）：晚到的定时回调（bodysize.go 的 C 面板补推等）
	// 据此不再往客户端发帧。
	stopped  atomic.Bool
	ticker   *time.Ticker
	tickDone chan struct{}

	// realTimers 在途的真实时钟定时器（afterReal；realMu 保护）。零值可用。
	realMu     sync.Mutex
	realTimers map[*time.Timer]struct{}

	watchStop chan struct{} // 发现监督器停口（startDiscoveryWatch 建）
	watchOnce sync.Once

	// 战斗接入层（combat.go）：事件队列与泵、Lua 宿主懒建、对象注册表。
	combatQ    combatQueue
	pumpDone   chan struct{}
	luaOnce    sync.Once
	lua        *combatLua
	combatMu   sync.Mutex
	fighters   map[uint64]*npcFighter // NPC 战斗体（按句柄）
	aux        map[uint64]*auxObject  // 技能/buff 辅助对象
	nextHandle uint64
	// luaObjs Lua 宿主侧的容器 / 物品对象与钩子语境（luahost.go；零值可用，与
	// aux 共用 nextHandle 取号）。
	luaObjs luaObjectRegistry

	// lootBoxes 怪物死亡掉落箱辅助对象登记表（loot.go；零值可用）。
	lootMu    sync.Mutex
	lootBoxes map[uint64]*npcLootBox

	// dynamic 运行时生成的场景对象登记表（GM 训练木桩；gmdummy.go）。零值
	// 可用，不经 New 装配。
	dynamic dynamicRegistry

	// eventBus 九阴侧事件总线（events.go：官方回调总线的 Go 面，internal/
	// eventbus）与挂在它上面的触发器管线（trigger.go triggerHost）。New 装配
	// 总线；零值 Server 首次用到时懒建。
	eventsMu sync.Mutex
	eventBus *eventbus.Bus[*Server]
	trigger  triggerHost

	// cloneInsts 副本实例表（clonescene.go；cloneMu 保护）。零值可用，
	// 不经 New 装配。
	cloneMu    sync.Mutex
	cloneInsts map[string]*cloneInstance
	cloneNext  int

	// teams 队伍表（team.go；事件循环串行，不加锁。零值可用——teamCreate
	// 懒建 map）。TeamID 计数器 teamSeq。
	teams   map[int32]*gameTeam
	teamSeq int32

	// companion 江湖伙伴（companion.go；进程级单例文档实体，不是 AI 玩家。只在事件
	// 循环上碰，companionOf 懒建）。
	companion *companionEntity

	// tiguanCat 踢馆馆表（tiguan.go；按数据根懒读一次，读不出来 nil）；tiguanCatTried
	// 记「试过了」——读失败不再每次点 NPC 都重读重报。
	tiguanCat      *tiguandata.Catalog
	tiguanCatTried bool

	// offline 离线江湖簿（offlineavatar.go：化身表 / 查档待回 / 延时队列；
	// 零值可用，只在事件循环上碰）。
	offline offlineBook

	// cloneFill 补位表运行时编辑层（cloneanchor.go；零值可用）。
	cloneFill cloneFillOverlay

	// weather 场景天气簿（weather.go；mu 保护。New 按 env 定自动轮换基准周期；
	// 零值＝固定晴天）。
	weather weatherBook

	// 风水宝地（place.go）：placeCache 按权威摆放目录缓存的标记 / 城内判定（placeMu
	// 保护）；placeResolve / placeTable 是测试缝（nil＝从数据根装载）；placeErrOnce 让
	// 「加成表读坏了」只报一次。
	placeMu      sync.Mutex
	placeCache   map[string]*scenePlaces
	placeResolve func(dir string) *scenePlaces
	placeTable   *placedata.Table
	placeErrOnce sync.Once
}

// New 创建 Server（ctor 缺省对齐 DefaultConfig）。
func New(opt Options) *Server {
	if opt.Logf == nil {
		opt.Logf = func(string, ...any) {}
	}
	if opt.Config.InnerAddr == "" {
		opt.Config = DefaultConfig()
	}
	s := &Server{
		opt:           opt,
		cfg:           opt.Config,
		offline:       offlineBook{shadows: map[string]*Player{}, pending: map[uint32]*offlineAct{}},
		players:       NewWorldPlayers(opt.Config.MaxPlayers),
		scenes:        NewWorldScenes(),
		names:         NewNameUid(),
		pendingCreate: map[uint32]createReq{},
		roleLocks:     map[string]time.Time{},
		accountLocks:  map[string]time.Time{},
		tickDone:      make(chan struct{}),
		pumpDone:      make(chan struct{}),
		fighters:      map[uint64]*npcFighter{},
		aux:           map[uint64]*auxObject{},
		session:       uint32(time.Now().Unix()),               // 本实例会话号（dc_accounts.logged 域）
		eventBus:      newEventBus(),                           // 九阴侧事件总线（events.go）
		weather:       weatherBook{auto: weatherAutoFromEnv()}, // 场景天气：随机轮换（weather.go）
	}
	for _, sc := range opt.Scenes {
		typ := 0
		if sc.Clonable {
			typ = 1
		}
		s.scenes.AddScene(sc.Index, sc.Member, typ, sc.Script, sc.Config)
	}
	s.loadPushFlags()
	s.traceLogicClass()
	s.traceItemBoxes()
	s.traceTriggerConfig()
	// 声望等级：Repute_Record 第三格按 repute_level.ini 算——行累加（rolestate.ReputeAdd）、
	// 登录整推与统一取值面都走这个登记（condview.go）。
	rolestate.SetReputeLevel(s.reputeLevel)
	return s
}

// trace 官方 WriteLine/CORE_TRACE 呈现。
func (s *Server) trace(format string, args ...any) {
	s.opt.Logf("(world)"+format, args...)
}

// State 当前状态名（GetState 语义）。
func (s *Server) State() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.state.String()
}

// setState SetWorldState（+0x164）。
func (s *Server) setState(st WorldState) {
	s.mu.Lock()
	old := s.state
	if st <= old {
		// 只前进不倒退（13 态单调序：装载链与关闭链均为递增编号）：
		// 早到回执已直迁后，迟到的低态 setState 不得把状态打回。
		s.mu.Unlock()
		return
	}
	s.state = st
	s.mu.Unlock()
	if old != st {
		s.trace("world state %s -> %s", old, st)
	}
}

// InnerPort 实际内网端口（Start 后有效；0=未启）。
func (s *Server) InnerPort() int { return s.innerPort }

// Inner 公开 InnerLink（宿主接线 SendTo* 用）。
func (s *Server) Inner() *InnerLink { return s.inner }

// Players / Scenes / Names 公开数据面。
func (s *Server) Players() *WorldPlayers { return s.players }
func (s *Server) Scenes() *WorldScenes   { return s.scenes }
func (s *Server) Names() *NameUid        { return s.names }

// SetChargeAgent 注入 charge 代理观测面。
func (s *Server) SetChargeAgent(c chargeAgent) { s.charge = c }

// Start 官方 SoloWorld::Start（§三装配序）。
func (s *Server) Start() error {
	s.r = reactor.New()
	s.r.Start()

	s.inner = NewInnerLink(s.r, InnerEvents{
		OnMessage:    s.onInnerMessage,
		OnConnected:  s.onInnerConnected,
		OnDisconnect: s.onInnerDisconnect,
	}, s.opt.AppNameOf(), s.opt.Logf)

	// 广播受发面
	bid, err := s.r.CreateBroadcast(s.cfg.BroadAddr, s.cfg.BroadPort, s.onBroadcast)
	if err != nil {
		return err
	}
	s.broadID = bid

	// 内网受面（InnerPort==0 → 分配回填）
	port, err := s.inner.Listen(s.cfg.InnerAddr, s.cfg.InnerPort)
	if err != nil {
		return err
	}
	s.innerPort = port

	// echo 维护口
	if err := s.StartEcho(s.cfg.EchoAddr, s.cfg.EchoPort); err != nil {
		s.trace("(SoloWorld::Start)start echo failed: %v", err)
	}

	if !s.opt.ManualTick {
		// 触发表（2.4 MB）开服时读完：不然第一次命中才装载，事件循环要停几十毫秒
		bufftrigger.LoadDefault()
		s.ticker = time.NewTicker(tickInterval())
		go s.tickLoop()
		if combatEnabled() {
			go s.combatPumpLoop()
		}
	}
	s.startDiscoveryWatch()
	s.trace("game server %d starting...", s.cfg.ServerID)
	s.setState(WsUnknown)
	return nil
}

// Stop 官方 SoloWorld::Stop + Shut。
func (s *Server) Stop() {
	s.stopOnce.Do(func() {
		s.stopped.Store(true)
		s.offlineFlushAll() // 离线化身全部存档下场（offlineavatar.go）
		s.cloneStopTimers() // 副本实例的 CloneUseTime 心跳定时器撤销（cloneforms.go）
		s.realStop()        // 在途的真实时钟定时器撤销（afterReal）
		// npcCatalogCache 是进程级的，本服建过的战斗体经属性求值回调（attrFormulaEval）
		// 引用本服：停服不从目录摘掉，本服连同 Lua 宿主（约 80MB）就被目录缓存永久钉住。
		s.combatMu.Lock()
		fighters := make([]*npcFighter, 0, len(s.fighters))
		for _, f := range s.fighters {
			fighters = append(fighters, f)
		}
		s.combatMu.Unlock()
		for _, f := range fighters {
			if f.catalog != nil {
				f.catalog.combatMu.Lock()
				delete(f.catalog.combat, f.spawn.ObjectID)
				f.catalog.combatMu.Unlock()
			}
		}
		s.watchOnce.Do(func() {
			if s.watchStop != nil {
				close(s.watchStop)
			}
		})
		if s.ticker != nil {
			s.ticker.Stop()
			select {
			case <-s.tickDone:
			case <-time.After(time.Second):
			}
		}
		if s.echo != nil {
			s.echo.Stop()
		}
		if s.r != nil {
			s.r.Stop()
		}
	})
}

// afterReal 真实时钟定时器（不走战斗队列）；拿 s 或玩家的延时回调一律走这里。
// 回调持着 Server，不记句柄的话停服后定时器仍把整台 Server 连同 Lua 宿主（约
// 80MB）钉到到点——30s 物化兜底、3 分钟任务影像超时、测试里调到 1 小时的选靶
// 看门狗都这样把世界包测试内存堆高。到点自动销账，realStop（Stop）撤销在途的。
func (s *Server) afterReal(d time.Duration, run func()) {
	s.realMu.Lock()
	defer s.realMu.Unlock()
	if s.realTimers == nil {
		s.realTimers = map[*time.Timer]struct{}{}
	}
	var t *time.Timer
	t = time.AfterFunc(d, func() {
		s.realMu.Lock() // d 为 0 时回调先于本函数返回启动：锁保证它读到已赋值的 t
		delete(s.realTimers, t)
		s.realMu.Unlock()
		run()
	})
	s.realTimers[t] = struct{}{}
}

// realStop 撤销在途的真实时钟定时器（Stop）。
func (s *Server) realStop() {
	s.realMu.Lock()
	defer s.realMu.Unlock()
	for t := range s.realTimers {
		t.Stop()
	}
	s.realTimers = nil
}

// Tick 手动驱动一次 TimerCheck（ManualTick 模式）。
func (s *Server) Tick() { s.timerCheck() }

// tickInterval 定时器周期：缺省 1 秒（官方 TimerCheck）；测试可经
// setTickInterval 缩短以驱动真实 tickLoop。
var tickInterval = func() time.Duration { return time.Second }

func (s *Server) tickLoop() {
	defer close(s.tickDone)
	for range s.ticker.C {
		// 定时器只负责投递，TimerCheck 本体在 reactor 事件循环上跑——与全部
		// C2S / store 消息处理同在一个协程。此前它跑在 tick 协程上，与消息
		// 处理无锁并发读写 roleState（存档 JSON 编码同时读同一 map/slice，
		// 命中即整个 world 进程致命的 concurrent map write；2026-11-29 用户
		// 裁决加锁）。见 serialize.go。事件循环没在跑（测试）就地执行。
		s.onEventLoop(s.timerCheck)
	}
}

// timerCheck 官方 TimerCheck（§四九步）。
func (s *Server) timerCheck() {
	if s.onTick != nil {
		s.onTick()
	}
	s.mu.Lock()
	s.tickCnt++
	s.mu.Unlock()

	// 排队放行（CheckQueue：满员判定随下线自然回退）
	s.checkQueue()

	// 锁超时（≈200s，天单位 0.002315）
	now := time.Now()
	for name, t := range s.roleLocks {
		if now.Sub(t) > 200*time.Second {
			delete(s.roleLocks, name)
			s.trace("(SoloWorld::TimerCheck)role %s auto unlocked", name)
		}
	}
	for acc, t := range s.accountLocks {
		if now.Sub(t) > 200*time.Second {
			delete(s.accountLocks, acc)
			s.trace("(SoloWorld::TimerCheck)account %s auto unlocked", acc)
		}
	}

	// AppRecord 心跳呈现（XML info）
	s.frameStr = s.appRecordInfo()

	// 广播自宣
	s.broadcastWorldInfo()

	// 世界状态机驱动
	s.worldStateMachine()

	// NPC 巡逻广播（0x21 批量 + State 翻转）
	s.npcPatrolTick(time.Now())

	// 战斗会话每秒驱动（MP 回复、招架耐力回复；skill.go）+ NPC 主动索敌
	// （combatnpc.go）
	s.combatTick()
	s.npcAggroTick()
	// 任务刷怪：到点刷怪等玩家在触发器里停下、漏记的重刷到点（taskspawn.go）
	s.taskSpawnTick()

	// 修炼结算（普通内修整分钟推进；faculty.go）+ 内修历练层（100s 步进
	// 累积/转化）。
	s.facultyTick()
	s.livepointTick()

	// 经脉修炼结算（jingmai.go：按 wuxuelevelinfo 速度逐秒累积真气、升层）。
	s.jingMaiTick()

	// 离线江湖（offlineavatar.go：延时激活队列 + 化身打工循环）。
	s.offlineTick(time.Now())

	// 场景天气自动轮换（weather.go：到点且有人在线的场景再掷一档）。
	s.weatherTick(now)

	// 任务生命周期（tasklife.go：每个在线玩家每分钟一轮的定时扫）。
	s.taskLifeTick(now)
}

// checkQueue CheckQueue/CheckVipQueue：排队者放行进 Logging。
func (s *Server) checkQueue() {
	for _, p := range s.players.Snapshot() {
		if p.State == PlQueuing && s.players.CountActive() < s.cfg.MaxPlayers {
			s.players.SetPlayerState(p, PlLogging)
		}
	}
}

// appRecordInfo `<info state=.. scenes=.. clones=.. player=.. .../>`。
func (s *Server) appRecordInfo() string {
	return "<info state=\"" + s.State() + "\" scenes=\"" +
		itoa(s.scenes.CountNormal()) + "\" clones=\"" +
		itoa(s.scenes.CountClone()) + "\" player=\"" +
		itoa(s.players.Count()) + "\" online=\"" +
		itoa(s.players.CountOnline()) + "\" offline=\"" +
		itoa(s.players.CountOffline()) + "\" active=\"" +
		itoa(s.players.CountActive()) + "\" queue=\"" +
		itoa(s.players.CountQueue()) + "\"/>"
}

// AppRecordInfo 心跳快照（测试/宿主呈现）。
func (s *Server) AppRecordInfo() string { return s.frameStr }

// broadcastWorldInfo 官方自宣帧（§五 0x84B）。
func (s *Server) broadcastWorldInfo() {
	if s.r == nil || s.broadID < 0 {
		return
	}
	s.mu.Lock()
	opened := s.state == WsOpened
	s.mu.Unlock()
	pkt := buildWorldAnnounce(s.cfg.InnerAddr, uint32(s.innerPort),
		uint32(s.cfg.DistrictID), uint32(s.cfg.ServerID), s.cfg.ServerName,
		s.cfg.MaxPlayers, 0, opened, uint32(s.players.CountOnline()))
	s.r.SendBroadcast(s.broadID, pkt)
}

// onBroadcast 广播接收五分支（§五接收表）。
func (s *Server) onBroadcast(data []byte, fromAddr string, fromPort int) {
	h, ok := parseAnnounceHead(data)
	if !ok {
		return
	}
	if h.district != uint32(s.cfg.DistrictID) || h.server != uint32(s.cfg.ServerID) {
		return // 同区同服判定
	}
	if s.inner == nil {
		return
	}
	switch h.kind {
	case KindPublic:
		s.inner.CheckPublicConnect(h.addr, int(h.port))
	case KindStore:
		s.inner.CheckStoreConnect(int(h.idx), h.addr, int(h.port))
	case KindMember:
		if h.idx >= memberNumMax {
			return
		}
		s.inner.CheckMemberConnect(int(h.idx), h.addr, int(h.port))
	case KindEntry:
		if h.idx >= entryIndexMax {
			return
		}
		s.inner.CheckEntryConnect(int(h.idx), h.addr, int(h.port))
	case KindAuction:
		s.inner.CheckAuctionConnect(h.addr, int(h.port))
	}
}

// onInnerConnected 五类连接事件（InnerXXXConnected）。
func (s *Server) onInnerConnected(comm uint32) {
	switch {
	case comm == commPublic:
		s.trace("public connected")
		// 名册已装载而 public 后连：补推 RoleInfo(type10)（+0x176 门源）
		if s.rolesLoaded() {
			s.pushRoleInfoToPublic()
		}
	case comm == commAuction:
		s.trace("auction connected")
	case comm >= commStoreMin && comm < commStoreMax:
		s.trace("store %d connected", comm-commStoreMin)
	case comm >= commEntryMin && comm < commEntryMax:
		s.trace("entry %d connected", comm-commEntryMin)
	case comm >= commMemberMin && comm < commMemberMax:
		idx := int(comm - commMemberMin)
		s.trace("member %d connected", idx)
		// 名册已装载而 member 后连：补推 CommandRoleInfo（+0x43C 闩源）
		if s.rolesLoaded() {
			s.inner.SendToMember(idx, 0, 0x0B, s.buildRoleInfoPayload())
		}
	}
}

// sendSceneCreate CommandCreateScene(0x00) 下发：{scene u32, type u32,
// name cstr}（member 端 worldCreateScene 装载序；name=Script 逻辑类名）。
func (s *Server) sendSceneCreate(index, member, typ int, name string) bool {
	b := make([]byte, 8+len(name)+1)
	binary.LittleEndian.PutUint32(b[0:], uint32(index))
	binary.LittleEndian.PutUint32(b[4:], uint32(typ))
	copy(b[8:], name)
	return s.inner.SendToMember(member, 0, 0x00, b)
}

// ConnectMember 宿主直连口（合一形态确定性启动）：绕过广播发现，
// 以已知地址幂等拨 member（已连则 no-op）。返回是否已在线。
func (s *Server) ConnectMember(addr string, port int) bool {
	if s.inner == nil {
		return false
	}
	s.inner.CheckMemberConnect(0, addr, port) // 幂等：已连/dialing 中即跳过
	return s.MemberConnected()
}

// MemberConnected world↔member 0 号边是否在线（宿主启动门用）。
func (s *Server) MemberConnected() bool {
	if s.inner == nil {
		return false
	}
	s.inner.mu.Lock()
	_, ok := s.inner.commConn[uint32(commMemberMin)]
	s.inner.mu.Unlock()
	return ok
}

// rolesLoaded 角色名册装载完毕（WsLoadScenes..WsOpened 运行区间）。
func (s *Server) rolesLoaded() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.state >= WsLoadScenes && s.state <= WsOpened
}

// syncRoleInfoToMembers CommandRoleInfo(0x0B) 全量推所有已连 member。
func (s *Server) syncRoleInfoToMembers() {
	s.inner.SendToAllMember(0, 0x0B, s.buildRoleInfoPayload())
}

func (s *Server) onInnerDisconnect(comm uint32) {
	s.trace("comm %d disconnected", comm)
}

// onInnerMessage ProcessInnerMsg（§十分发中枢：按 comm 源路由）。
func (s *Server) onInnerMessage(comm, id1, id2 uint32, payload []byte) {
	switch {
	case comm >= commMemberMin && comm < commMemberMax:
		s.ProcessMemberMsg(id1, id2, payload)
	case comm >= commEntryMin && comm < commEntryMax:
		s.ProcessEntryMsg(id1, id2, payload)
	case comm >= commStoreMin && comm < commStoreMax:
		s.ProcessStoreMsg(id1, id2, payload)
	case comm == commPublic:
		// ProcessPublicMsg：角色增删同步对端确认（框架层记录）
	case comm == commAuction:
		// ProcessAuctionMsg：同上
	default:
		s.trace("(CSoloWorld::ProcessInnerMsg)world message source error! comm:%d", comm)
	}
}

// worldStateMachine 13 态驱动（§七）。
func (s *Server) worldStateMachine() {
	s.mu.Lock()
	st := s.state
	s.mu.Unlock()
	switch st {
	case WsUnknown:
		// SendToStore(load roles 请求) → LoadRoles
		if s.inner != nil && s.inner.SendToAllStore(0, 0, encodeLoadRoles(s.cfg.ServerID)) {
			// 0x38 AccountReset 开机复位（logged=session 清零）
			s.mu.Lock()
			session := s.session
			s.mu.Unlock()
			s.inner.SendToAllStore(0, 0x38, sessionFrame(session))
			s.setState(WsLoadRoles)
		}
	case WsLoadRoles:
		// 等 StoreMsgRoleInfo 同步（storeRoleInfo 推进）
	case WsLoadScenes:
		// SendSceneAdd（AddScene 装配后逐场景下发 member）→ 等 SceneState。
		// member 未连时 SendToMember 失败、ScUnknown 保持，下一拍重试。
		for _, sc := range s.scenes.Snapshot() {
			if sc.State != ScUnknown || sc.Member < 0 {
				continue
			}
			if s.sendSceneCreate(sc.Index, sc.Member, sc.Type, sc.Script) {
				s.scenes.SetState(sc.Index, ScStarting)
			} else {
				s.trace("send scene %d to member %d failed", sc.Index, sc.Member)
			}
		}
		if s.scenes.CountNormal() == 0 && s.scenes.CountClone() == 0 {
			s.setState(WsCanOpen)
		}
	case WsCanOpen:
		if s.cfg.AutoOpen {
			s.OpenServer()
		}
	case WsOpened:
		// CheckAllScene + CheckAllPlayer + 逐玩家驱动（省略——玩家由消息驱动）
	case WsCloseEntry:
		s.inner.SendToAllEntry(0, entryClose, nil)
		s.setState(WsClearPlayers)
	case WsClearPlayers:
		if s.players.Count() == 0 {
			s.setState(WsClearScenes)
		} else {
			s.clearPlayerBatch()
		}
	case WsClearScenes:
		if s.scenes.CountNormal()+s.scenes.CountClone() == 0 {
			s.setState(WsCloseMember)
		} else {
			s.clearSceneBatch()
		}
	case WsCloseMember:
		s.inner.SendToAllMember(0, 0x1F, nil)
		s.setState(WsClosePublic)
	case WsClosePublic:
		s.inner.SendToPublic(0, 0, nil)
		s.setState(WsCloseAuction)
	case WsCloseAuction:
		s.inner.SendToAuction(0, 0, nil)
		s.setState(WsCloseStore)
	case WsCloseStore:
		s.inner.SendToAllStore(0, 0xE, nil)
		// 等 StoreMsgCloseStore 应答或直进
		s.setState(WsClosed)
	case WsClosed:
		if s.cfg.QuitOnClosed {
			// worldStateMachine 跑在 reactor 事件循环上（tickLoop 投递），而
			// Stop → r.Stop() 要等事件循环退出（loopWG.Wait）——在事件循环
			// 里同步调就是自连接死锁。另起协程收尾；Stop 幂等（stopOnce）。
			go func() {
				s.Stop()
				if s.opt.OnClosed != nil {
					s.opt.OnClosed()
				}
			}()
		}
	}
}

// clearPlayerBatch ClearPlayerBatchSize 批量下线。
func (s *Server) clearPlayerBatch() {
	batch := 10
	for _, p := range s.players.Snapshot() {
		if batch <= 0 {
			break
		}
		s.playerLeave(p)
		batch--
	}
}

func (s *Server) clearSceneBatch() {
	for _, sc := range s.scenes.Snapshot() {
		s.scenes.RemoveScene(sc.Index)
		break // ClearSceneBatchSize=1 官方缺省
	}
}

// playerLeave 官方离线链（Offline 态清理语义）。所有离场路径的公共段（断线 / 退到选角 /
// 非法客户端 / 批量下线 / 机器人下场）——会话型的收尾都挂在这里，别只挂断线那一条：
// 退到选角再重登会把队伍表项和「伙伴在谁队里」的链接留成死对象。
func (s *Server) playerLeave(p *Player) {
	s.teamDropOnDisconnect(p) // 队伍静默自散（team.go；官服离线行为未拍）；江湖伙伴在队里的话回回程点
	s.tiguanDrop(p)           // 踢馆这一局作废（tiguan.go；怪随下面的运行时对象清）
	s.taskSpawnDrop(p)        // 任务刷怪会话作废（taskspawn.go；怪同下）
	s.lifeLeaveScene(p)       // 采集 / 钓鱼会话作废（lifegather.go）：到点回调见空会话就空转，不白给采集物
	s.closeCorpseLootBox(p, false)
	s.endFightSession(p, "下线") // 脱战计时随之作废；等首击的对手就地脱战（combatcore.go）
	s.releasePlayerDummies(p)
	s.releasePlayerBots(p)    // AI 玩家：生成者的机器人一并下场（botlogin.go）
	s.releaseLuaObjects(p)    // Lua 宿主侧对象与会话态（luahost.go）
	s.npcMaterializeDisarm(p) // 撤物化挂账：30s 兜底不能再给已移除的玩家物化（npcinteract.go）
	s.presenceLeave(p)        // 看得到他的客户端拆除他的对象（presence.go；下线即离场）
	s.offlineSchedule(p)      // 离线江湖：登记延时激活（offlineavatar.go）
	s.offlineDropWatcher(p)   // 从化身的观看表摘掉（本人化身不受影响）
	s.offlineReleaseCarry(p)  // 绑票：携带清空＋目标释放（绑匪掉线≠人质永远被绑）
	s.players.RemovePlayer(p.Conn1, p.Conn2)
}

// leaveWorld 角色离场（断线 entryClientClosed / 退到选角 selectreturn.go 共用）：
// 存档 → 离开副本实例 → 公共离线链（playerLeave）。retire＝退到选角：连接不断，
// 出册后旧对象上在途定时器的帧 / 存档都要丢（断线靠连接已断挡）。
func (s *Server) leaveWorld(pl *Player, retire bool) {
	// 0x04 下线存档（GM 热改后的 roleState 权威快照落库；无 roleState
	// 的未进场会话跳过）。存档发出后不等待回执（0x03 trace 簿记）。
	if pl.haveRoleState {
		s.taskResetExitDrop(pl) // 真怪在场时下线：可重置的引导战斗任务这一场作废，只改档（taskreset.go）
		s.sendRoleSave(pl)      // 副本实例内：锚点替换在此生效（gmsave.go）
	}
	pl.retired.Store(retire)
	s.cloneLeaveOnDisconnect(pl) // 副本实例销毁（断线不回跳，clonescene.go）
	pl.cloneFlow = nil           // 进本读条在途的到点 AfterFunc 校验不过即空转
	s.playerLeave(pl)            // 队伍自散 / 踢馆作废 / 采集收尾都在里面
}

// OpenServer 官方 OpenServer：CanOpen→Opened + SendOpenConnect(entry id2=0)。
func (s *Server) OpenServer() bool {
	s.mu.Lock()
	ready := s.state == WsCanOpen
	s.mu.Unlock()
	if !ready {
		return false
	}
	// entry_forw_init_connect_t ==8 {flag,window}：flag≠0 → entry 开闸
	// （Unknown→Opened、SetClosed(false)——客户端面自此收连）。
	ic := make([]byte, 8)
	binary.LittleEndian.PutUint32(ic[0:], 1)
	binary.LittleEndian.PutUint32(ic[4:], uint32(time.Now().Unix()))
	s.inner.SendToAllEntry(0, entryInitConnect, ic)
	s.setState(WsOpened)
	s.trace("game server opened")
	return true
}

// CloseServer 官方 CloseServer：Opened→CloseEntry（关闭链启动）。
func (s *Server) CloseServer() bool {
	s.mu.Lock()
	opened := s.state == WsOpened
	s.mu.Unlock()
	if !opened {
		return false
	}
	s.setState(WsCloseEntry)
	s.trace("waiting server close...")
	return true
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var b [12]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		b[i] = '-'
	}
	return string(b[i:])
}
