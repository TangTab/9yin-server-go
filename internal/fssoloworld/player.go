package fssoloworld

import (
	"sync"
	"sync/atomic"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/attrspace"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

// PlayerState 玩家状态机 14 态（SoloWorldPlayerState.obj rdata 顺序定案）。
type PlayerState int

const (
	PlUnknown PlayerState = iota
	PlWaitBreak
	PlLogging
	PlQueuing
	PlGetting
	PlLogged
	PlChoosing
	PlCreating
	PlDeleting
	PlReviving
	PlOnline
	PlOffline
	PlSaving
	PlLeaving
	PlShadow // 离线化身（offlineavatar.go）：没有连接的玩家对象
)

var playerStateNames = map[PlayerState]string{
	PlUnknown: "Unknown", PlWaitBreak: "WaitBreak", PlLogging: "Logging",
	PlQueuing: "Queuing", PlGetting: "Getting", PlLogged: "Logged",
	PlChoosing: "Choosing", PlCreating: "Creating", PlDeleting: "Deleting",
	PlReviving: "Reviving", PlOnline: "Online", PlOffline: "Offline",
	PlSaving: "Saving", PlLeaving: "Leaving", PlShadow: "Shadow",
}

func (s PlayerState) String() string { return playerStateNames[s] }

// Player 复刻 player_t（0x1A0，§八）：PERSISTID(conn1,conn2)=entry 客户端键。
type Player struct {
	Conn1, Conn2 uint32 // entry_client_id / entry idx 侧键（map key）
	Account      string // char[16]@+0x18C
	Name         string // wchar 区
	State        PlayerState
	loginAt      time.Time
	activeAt     time.Time
	sceneID      int
	queued       bool
	vip          bool
	// ident 当前场景的玩家 wire ident（PERSISTID：0x0B 宣告后本场景全部
	// 玩家帧同源，见 ident.go）。零值=fork 固定身份 1-1。
	identMu sync.Mutex
	ident   wireIdent
	// roleState（store 0x02 回执 RST1 尾段）：进场原生生成的数据源。
	// 缺席（官方 store/旧档）时 entergen 回退 replay 模式。
	roleState     rolestate.RoleState
	haveRoleState bool
	// entryReady 本次进场客户端是否已发 ClientReady（0x09）：登录起假、
	// 0x09 置真、切图 0x0C 复位（custom.go 个性配置上传闸）。客户端每次
	// 完整进场都会在 0x09 之前转储 2–3 份 107（本地态/应用 705 过程中的
	// 中间态，不是玩家编辑）——有档时这些登录期转储不落库。
	entryReady bool
	// keybindSeen 195 上传首传闸（连接生命周期，不落库）：登录期先上传
	// 默认键位转储（恢复帧未必已应用）——首传且库存有档时跳过落库防
	// 默认覆盖玩家配置（custom.go 首传闸）。
	keybindSeen bool
	// posSaveAt 位置节流存档水位（position.go absorbPlayerPosition；
	// 2s 窗口内只更新内存权威位，窗口到点/下线才发 store 0x04）。
	posSaveAt time.Time
	// NPC 视口/巡逻簿记（连接生命周期）：npcVisible=已物化 ident 集，
	// npcPos=当前平面位置（op0x0A 67B 位移包更新）——npcReconcile 按
	// 此 diff 增删；npcScene=当前场景**摆放目录名**（resolveSceneDir 解析
	// 的权威目录，目录/巡逻装载与交互查找共用；非 resource 短名）；
	// patrolReadyAt=巡逻首拍时刻（进场物化 +5s）；npcMoveState=巡逻 NPC
	// 最近一次下发的 State 水位（walk/stand/路点到达动作，翻转帧用）。
	npcMu         sync.Mutex
	npcVisible    map[uint32]bool
	npcPos        [4]float64
	npcScene      string
	patrolReadyAt time.Time
	npcMoveState  map[uint32]string
	// 风水宝地（place.go）：placeFixAt＝进场后到期纠正旧值的时刻（npcMu 保护；零值＝
	// 没排）；placePin＝gm place 钉住的位号（nil＝按位置判；只在事件循环上碰）。
	placeFixAt time.Time
	placePin   *int32
	// taskMu 串行化任务进度变更（taskrecord.go：消息线程与占位/影像定时
	// 器都会写 roleState 的任务字段）。
	taskMu sync.Mutex
	// taskMarks 已下发的 NPC 任务标记（taskrecord.go；objectID → state，
	// npcMu 保护）：只发与上次不同的 NPC；换场景时清空。
	taskMarks map[uint32]uint32
	// 条件变更刷新的待处理集（condchanged.go；npcMu 保护）：condSrcs＝这一窗里变了
	// 的取值来源，condTimer＝去抖定时器已排。到点在事件循环上合并刷一遍。
	condSrcs  map[string]bool
	condTimer bool
	// taskLifeAt 上一轮任务定时扫的时刻（tasklife.go）。只在事件循环上碰。
	taskLifeAt time.Time
	// taskMovie 在途的任务影像（taskmovie.go；taskMu 保护）：nil＝没有影像。
	// 影像是一场客户端剧情副本，期间位移上报不收编、自动步不推进。
	taskMovie *taskMovieState
	// taskAfter 本段 taskMu 里排下的锁外收尾（触发器 scene goto 的传送；事件循环
	// 没在跑时才排进来，serialize.go postAfterTaskLock）：npcTaskLocked 解锁后
	// 同一协程按序执行。taskMu 保护。
	taskAfter []func()
	// taskOut 击杀钩子在战斗帧汇里推进任务时的出口（taskobjective.go；
	// taskMu 保护）：非 nil 时任务帧进这个汇而不是直发线路——官服帧序是
	// 死亡帧之后才 task_ok，直发会抢在还没冲出去的死亡帧前面。
	taskOut *frameSink
	// taskCollectHold 任务采集物 / 来源怪给物品期间压住入包处的自动对账
	// （taskobjective.go；taskMu 保护）：对账改在 9645 提示之后显式做。
	taskCollectHold bool
	// taskCollectDirty 入包时 taskMu 已被占着（任务奖励发东西那一类链），对账没做成
	// ——记一笔，这段 npcTaskLocked 收尾时补（taskobjective.go；taskMu 保护）。
	taskCollectDirty bool
	// taskStubSeq 占位定时器的代数（任务号 → 最近一次排的号；taskrecord.go
	// npcTaskScheduleStub）。只在事件循环上碰。
	taskStubSeq map[uint32]uint32
	// jyzToldStep 本次进场已经告诉客户端的九阴志阶段（419 发出去的值；0＝还没告诉，
	// 下次 770/6 才回 419——jiuyinzhi.go）。只在事件循环上碰。
	jyzToldStep int32
	// wujiRecRows 客户端玩家对象上 SecondWearWuJiRec（官方 196）现挂的行数
	// （wuji.go）：进场随记录海整推后记成穿戴数，运行期穿戴变化按它倒序删后整推。
	wujiRecRows int
	// tiguan 踢馆进行中的一局（tiguan.go；nil＝不在馆里。只在事件循环上碰）。
	tiguan *tiguanSession
	// taskSpawns 任务刷怪的进行态（taskspawn.go；任务号 → 会话，nil＝没有。
	// 只在事件循环上碰，taskMu 保护）：引导任务杀怪步现生成的怪，步骤过了就撤。
	taskSpawns map[uint32]*taskSpawnSession
	// taskSpawnFlushSink 击杀簇里刷怪对账已经排进了哪个任务帧汇的收尾（taskspawn.go；
	// taskMu 保护）：同一个汇只排一次。
	taskSpawnFlushSink *frameSink
	// guidePending 新手引导待选态（guide.go；taskMu 保护）：身在新手副本、
	// 引导阶段未定且引导链未开始——已锁输入，等客户端 m972 点选（或兜底
	// 计时到期）。
	guidePending bool
	// sceneSwitch 切图在途态（sceneswitch.go；nil=不在切换）：0x0C 已发
	// 到目标场景 0x09 就绪屏障之间，位移上报全丢弃（旧场景过期 0x0A）。
	sceneSwitchMu sync.Mutex
	sceneSwitch   *sceneSwitchState
	// portalCoolAt 传送门触发冷却水位（portals.go；场景级 2s）。
	portalCoolAt time.Time
	// portalArmed 传送门已武装（portals.go 迟滞）：零值未武装——上报位置先
	// 落在全部触发圆之外才武装；传送落位后解除，走出触发圆重新武装。只在
	// 事件循环上读写。
	portalArmed bool
	// presence 玩家互见簿记（presence.go；presenceMu 保护）：对他人可见的场景、我客户端
	// 上已建档的别的玩家、客户端上有我的对象的别的玩家、上次广播给旁观者的外观快照。
	presence presenceState
	// move 位移上报镜像（moveecho.go：离地状态 / 朝向 / 跳跃参数，本人回显取值）。
	// 只在事件循环上读写，不加锁。
	move moveEchoState
	// rushHold 到位申报（m212）处理中：这次位置收编不触发冲锋进带授予（skillrush.go；事件循环上读写）。
	rushHold bool
	// 手动格挡会话态（parry.go；连接生命周期，不落库）：parryBaseline=
	// 官服族 m54 状态上报的基调值（0=未采集；首条上报即基调=未格挡）；
	// parrying=当前格挡权威位。双方言：0/1 直判（0=按下）与令牌上报
	//（按压=基调+parryTokenDelta）共用这两个字段；基调随副本切景轮换，
	// 由 K 形判别自动采纳。parrySlot=架中格挡 buff 占着的 BufferInfo 槽号
	//（0=没占到；松开时清同一槽并释放登记）。manualParryAck=InManualParry
	//（按键意图回执位）已置 1 未清——举架簇末帧、可移动招施放中的按压
	// 应答（sendManualParryAckDuringCast）置；松架簇末帧、施放中的松开
	// 单帧清（挑战包 tjj07：457.704 置、465.220 举架簇没重发）。
	parryMu        sync.Mutex
	parryBaseline  int64
	parrying       bool
	parrySlot      int
	manualParryAck bool
	// combat 技能/冷却会话态（skill.go；连接生命周期，不落库）：冷却表
	// 行镜像、进行中技能、MP、冲锋暂存。
	combat combatState
	// qinggong 大轻功链路会话态（qinggonglink.go；连接生命周期，不落库）。
	// 只在事件循环上读写（C2S 处理、combatAfterFunc 回调、msg15 钩子都经
	// onEventLoop），不加锁。
	qinggong qinggongLink
	// yufeng 御风两段流会话态（yufeng.go；连接生命周期，不落库）。
	yufeng yufengFlow
	// ride 新坐骑会话态（mount.go；连接生命周期，不落库——登录不上马）。
	// 只在事件循环上读写，不加锁。
	ride rideSession
	// chat 聊天会话态（chat.go；连接生命周期，不落库）：上一条发出的时刻
	//（频率闸）与禁言到期。只在事件循环上读写，不加锁。
	chat chatSession
	// openLoot 当前正打开的怪物尸体掉落箱与开箱时刻坐标（loot.go；事件循环读写）。
	openLoot    *npcLootBox
	openLootPos [4]float64
	// life 生活职业会话态（lifejob.go / lifegather.go / lifefishing.go；连接生命周期，
	// 不落库）：拜师 / 升级确认窗在途的职业、采集读条、钓鱼小游戏、挂着的生活工具
	// 特效。只在事件循环上读写，不加锁。
	life lifeSession
	// panel 登录面板数值属性视图（combatcore.go playerPanel 懒建；公式与
	// 脚本按属性名取值）。
	panel map[string]float64
	// panelSynced 客户端当前认定的面板快照：上次整推或上次按 diff 推送之后
	//（paneldelta.go）。nil＝客户端一无所知（没经过整推的会话）。
	panelSynced *attrspace.Snapshot
	// skillParamsSynced 客户端认定的 View40 技能行参数（有加成的 (行, 参数, 值)；登录
	// 整推 / 切图重入 / 学会技能 / 穿脱装备后更新——skillparam.go）。nil＝没推过。
	skillParamsSynced skillParamSet
	// skillCanUseSynced 客户端认定的 View40 技能行 CanUse（行号 → 可用；登录整推 / 切图重入 /
	// 学会技能建，换装后按变化推——skillrows.go）。nil＝没推过。
	skillCanUseSynced map[int]bool
	// freshManProtect 客户端此刻认定的 FreshManProtect（1＝新手保护中；登录准备按档置位，
	// 之后只由 syncFreshManProtect 改——改了就发帧，freshman.go）。进场帧带的就是这个值。
	freshManProtect byte
	// normalCanUseSynced 客户端认定的 View41 普攻容器行 CanUse（行号 → 可用；登录整推 /
	// 切图重入建，换装后按变化推——normalattack.go）。nil＝没推过。
	normalCanUseSynced map[int]bool
	// gmMotion GM 调试移动参数（gmdebug.go；连接生命周期，不落库）：gm move
	// 的会话覆写，零值 = 进场缺省。
	gmMotion gmMotionState
	// itemUse 使用读条流（itemuse.go；连接生命周期，不落库）：nil=无进行中
	// 的 msg31 读条；读条期间再按静默（官服连点零应答）。
	itemUseMu sync.Mutex
	itemUse   *itemUseFlow
	// roleSaveHeld / roleSaveMissed 连续使用期间压住存档（itemusebatch.go
	// withHeldRoleSave）：Held>0 时 sendRoleSave 只记 Missed，压下的那次在批末补存
	// 一次（单件受理每件都整档存一次，一批几百件就是几百次）。只在事件循环上读写。
	roleSaveHeld   int
	roleSaveMissed bool
	// anchorDeadline 扩容锚点下一次属性更新（按天每分钟的 LeftTime／按小时的
	// Hardness）的 unix 秒（bagtoolbox.go；0＝无排期）。combatTick（定时协程）
	// 只读它、到点投回事件循环推更新帧；写入只在事件循环与到点清排期那一刻——
	// 原子量免锁。
	anchorDeadline atomic.Int64
	// outSink 下行暂存（itemuse.go collectFrames；非 nil 时 sendToClient 把本
	// 玩家的帧收进这里而不落线路）：受理时跑的状态钩子「状态＋帧」一体，帧
	// 要并入调用方的帧序。只在事件循环上置/还原，不落库。
	outSink *[][]byte
	// itemHint 当前帮助窗正指向的物品（taskhint.go；itemHintMu 保护；连接
	// 生命周期，不落库）：空＝没有。hintSeq 每发一条引导提示加一，用来判断
	// 「自某时刻起有没有别的提示顶掉过帮助窗」。
	itemHintMu sync.Mutex
	itemHint   string
	hintSeq    uint64
	// jingMai 经脉结算的会话态（jingmai.go；连接生命周期，不落库）：真气
	// 零头累积、「修到当前上限」提示水位与进度存档节流。
	jingMai jingMaiSession
	// treasure 异宝火浣台预览态（treasure.go；连接生命周期，不落库）：属性洗炼 /
	// 属性值重制 / 技能洗炼三套待确认预览。
	treasure treasureSession
	// lua Lua 宿主侧会话态（luahost.go；连接生命周期，不落库）：nx_*_data 临时
	// 数据、脚本写的非镜像记录表（StateTaskRec 等）、脚本开过的菜单。
	lua luaSession
	// cosmetic 风物志 / 身份装的会话态（card.go；连接生命周期，不落库）：客户端
	// 对象上现挂的四张记录表行数、View40 预留段技能、面具 buff、被卡武器顶过的
	// WeaponMode、上次下发的装饰属性（Hair 恒为建角发型，不在这里管）。
	cosmetic cosmeticSession
	// offlineSh 离线化身会话态（offlineavatar.go；nil＝普通玩家。只在
	// 事件循环上读写，不落库——重启即失效，A2）。
	offlineSh *offlineShadowState
	// offlineOffer 打赏回礼待答复（offlinefee.go；117 发出后挂起，817 兑现
	// 一次。会话态不落库——掉线即失效）。
	offlineOffer *offlineOffer
	// offlineCarry 绑票携带的目标化身名（offlineabduct.go；会话态不落库，
	// 掉线＝放弃）。
	offlineCarry string
	// cloneInst 所在的副本实例（clonescene.go；nil＝世界场景）。只在事件
	// 循环上读写（进本 / 离开 / 切图 / 断线清理同线程），不加锁。进本期间
	// sendRoleSave 落库换成它身上的锚点（进本前位置）。
	cloneInst *cloneInstance
	// cloneFlow 进本读条在途（cloneentry.go；官服 m25 → 3 秒 → m26 → 切图）。
	// nil＝没有进行中的读条；断线摘除（到点的 AfterFunc 校验不过即空转）。
	cloneFlow *cloneFlowState
	// team 所在队伍（team.go；单人自成一队，nil＝不在队里）。只在事件循环上
	// 读写；断线静默清队。
	team *gameTeam
	// bot AI 玩家标记（botlogin.go；nil＝真人）：没有连接、但完整登录了的
	// 机器人。出口（sendToClient 分流）、存档（sendRoleSave 永不落库）、
	// 名额计数（CountBy / CountActive 不计）、下线簿记（不登记离线化身）都按
	// 它分流——除此之外它就是普通在线玩家（NPC 索敌 / 命中链 / 每秒 tick 对它
	// 原样生效）。下场后标记保留、只置 retired（在途定时器的帧仍要被丢弃）。
	bot *botState
	// atSelect 退到选角后的连接对象（selectreturn.go）：连接还在、角色已离场。
	// 置位期间按连接键找「这个玩家」的战斗 / 脚本路径（playerByKey）一律当
	// 不在线——与断线同义；选角（clientChooseRole）时清。只在事件循环上读写。
	atSelect bool
	// retired 角色已退到选角、对象已出册（selectreturn.go）：在途定时器经它发的
	// 帧和存档一律丢弃。断线路径靠连接已断挡住这类帧，退到选角时连接没断。
	// 写只在事件循环上；读还在两个定时器协程上（m26 看门狗、任务影像重发直接调
	// sendToClient，不经事件循环），所以用原子量。
	retired atomic.Bool
}

// jingMaiSession 经脉每秒结算的会话态。
type jingMaiSession struct {
	// points 最后一次下发的内功点数四件（neigongpoints.go；进场 0x0D 与
	// 内功层数变化后的单帧推同源）。只在与现算值不同时才重推。
	points ngPoints
	// powerPinned GM 钉住实力点数（gm jingmai power <n>；powerlevel.go）：钉住
	// 期间实力 / 配额按存档的 PowerLevel 走、不按已学内功推导；重登复位。
	powerPinned bool
	// credit 本秒结算累积的不足 1 点的真气。
	credit float64
	// cappedNoted 本次修炼已发过「修到当前上限」提示（m435 [3]）。
	cappedNoted bool
	// lastSave 上次进度存档时刻（jingMaiSaveInterval 节流；零值＝首次即存）。
	lastSave time.Time
}

// WorldPlayers 复刻 CWorldPlayers（0x48）：数组 + 空闲槽 + PERSISTID 索引。
type WorldPlayers struct {
	mu     sync.Mutex
	byKey  map[uint64]*Player
	byAcc  map[string]*Player
	byName map[string]*Player
	order  []*Player
	max    int
}

// NewWorldPlayers max=MaxPlayers（GetPlayerMax）。
func NewWorldPlayers(max int) *WorldPlayers {
	if max <= 0 {
		max = 8192
	}
	return &WorldPlayers{
		byKey:  map[uint64]*Player{},
		byAcc:  map[string]*Player{},
		byName: map[string]*Player{},
		max:    max,
	}
}

func persistKey(conn1, conn2 uint32) uint64 { return uint64(conn1)<<32 | uint64(conn2) }

// AddPlayer 官方 AddPlayer(conn1, conn2, account, flag)。
func (w *WorldPlayers) AddPlayer(conn1, conn2 uint32, account string) *Player {
	w.mu.Lock()
	defer w.mu.Unlock()
	key := persistKey(conn1, conn2)
	if p, ok := w.byKey[key]; ok {
		return p
	}
	now := time.Now()
	p := &Player{Conn1: conn1, Conn2: conn2, Account: account, State: PlUnknown,
		loginAt: now, activeAt: now}
	w.byKey[key] = p
	if account != "" {
		w.byAcc[account] = p
	}
	w.order = append(w.order, p)
	return p
}

// RemovePlayer by connect 键。
func (w *WorldPlayers) RemovePlayer(conn1, conn2 uint32) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.removeLocked(persistKey(conn1, conn2))
}

// RemovePlayerByName 官方 RemovePlayerByName(wchar)。
func (w *WorldPlayers) RemovePlayerByName(name string) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	p, ok := w.byName[name]
	if !ok {
		return false
	}
	return w.removeLocked(persistKey(p.Conn1, p.Conn2))
}

func (w *WorldPlayers) removeLocked(key uint64) bool {
	p, ok := w.byKey[key]
	if !ok {
		return false
	}
	delete(w.byKey, key)
	// 名字 / 账号索引只在还指向本人时才摘：被同名 / 同账号的后到者顶掉的那份是
	// 别人的（AI 玩家的名字避得开名册却避不开它存活期间新建的同名角色；顶号时
	// 新旧两个对象同理）。
	if p.Account != "" && w.byAcc[p.Account] == p {
		delete(w.byAcc, p.Account)
	}
	if p.Name != "" && w.byName[p.Name] == p {
		delete(w.byName, p.Name)
	}
	for i, q := range w.order {
		if q == p {
			w.order = append(w.order[:i], w.order[i+1:]...)
			break
		}
	}
	return true
}

// SetupPlayerName / CleanPlayerName 官方对（名字索引维护）。
func (w *WorldPlayers) SetupPlayerName(conn1, conn2 uint32, name string) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	p, ok := w.byKey[persistKey(conn1, conn2)]
	if !ok {
		return false
	}
	if p.Name != "" && w.byName[p.Name] == p {
		delete(w.byName, p.Name)
	}
	p.Name = name
	if name != "" {
		w.byName[name] = p
	}
	return true
}

// FindByConnect / FindByName / FindByAccount / FindByAccountId 查询族。
func (w *WorldPlayers) FindByConnect(conn1, conn2 uint32) *Player {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.byKey[persistKey(conn1, conn2)]
}

func (w *WorldPlayers) FindByName(name string) *Player {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.byName[name]
}

func (w *WorldPlayers) FindByAccount(acc string) *Player {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.byAcc[acc]
}

// Snapshot 有序遍历（GetPlayers 语义）。
func (w *WorldPlayers) Snapshot() []*Player {
	w.mu.Lock()
	defer w.mu.Unlock()
	out := make([]*Player, len(w.order))
	copy(out, w.order)
	return out
}

// Count 族（GetPlayerCount 等九计数的实现基准）。
// Count 是总表人数（含 AI 玩家——关服清场 WsClearPlayers 靠它判清空，不能漏）；
// CountBy / CountActive 是「占名额的真人」：AI 玩家不计（botlogin.go 红线 R6——
// 排队放行 / 登录满员 / 自宣 / 心跳四处都走这两个）。
func (w *WorldPlayers) Count() int {
	w.mu.Lock()
	defer w.mu.Unlock()
	return len(w.order)
}

// CountBy 按状态计数（不计 AI 玩家）。
func (w *WorldPlayers) CountBy(st PlayerState) int {
	w.mu.Lock()
	defer w.mu.Unlock()
	n := 0
	for _, p := range w.order {
		if p.bot == nil && p.State == st {
			n++
		}
	}
	return n
}

// CountActive Active 语义：Online+Offline+Saving+Leaving（在册）。
func (w *WorldPlayers) CountActive() int {
	w.mu.Lock()
	defer w.mu.Unlock()
	n := 0
	for _, p := range w.order {
		if p.bot != nil {
			continue
		}
		switch p.State {
		case PlOnline, PlOffline, PlSaving, PlLeaving:
			n++
		}
	}
	return n
}

// CountOnline / CountOffline / CountQueue 五计数（echo players）。
func (w *WorldPlayers) CountOnline() int  { return w.CountBy(PlOnline) }
func (w *WorldPlayers) CountOffline() int { return w.CountBy(PlOffline) }
func (w *WorldPlayers) CountQueue() int   { return w.CountBy(PlQueuing) }

// SetPlayerState / SetPlayerActive 状态维护（§八 SoloWorldPlayer.obj）。
func (w *WorldPlayers) SetPlayerState(p *Player, st PlayerState) {
	w.mu.Lock()
	p.State = st
	w.mu.Unlock()
}

func (w *WorldPlayers) SetPlayerActive(p *Player) {
	w.mu.Lock()
	p.activeAt = time.Now()
	w.mu.Unlock()
}
