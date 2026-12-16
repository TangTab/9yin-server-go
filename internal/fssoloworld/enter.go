package fssoloworld

// 进场链双模式（NINEYIN_ENTER_MODE=native|replay，默认 native）：
//
//	native（2433 方言原生生成，2026-11-21 决策）：0x02 回执 ok 后下发
//	  0x09/0x0A 官方表（official2433 方言）→ entergen.PreReadyFrames
//	  （0x0B/记录对/0x29/0x28 化身/物理流/基础属性批，数据源=store 回执
//	  RST1 尾段的 role_state_json——建号 rolestate.BuildRoleState 同源）；
//	  ClientReady 后 entergen.ReadyFrames（视图簇/登录信息帧/位置）。
//	replay（回退）：真机镜像 golden bins 整段透传（初始账号教程态快照，
//	  见 docs/official/透传数据清单.md 处置台账）。RST1 缺席（官方
//	  store/旧档）自动回落 replay。
//
// 表前 0x32 推送（inner_push_golden ×2）两模式共用（会话票据透传保留）。

import (
	_ "embed"
	"encoding/binary"
	"os"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/clientdata"
	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/npcdata"
	"github.com/lizhanyin/9yin-server-go/internal/npcfeed"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

//go:embed enter_golden.bin
var enterGoldenFrames []byte

//go:embed inner_push_golden.bin
var innerPushGoldenFrames []byte // 表前 0x32 LZ 域配置块×2（INNER 推送）

//go:embed ready_golden.bin
var readyGoldenFrames []byte

//go:embed login_reply_golden.bin
var loginReplyGolden []byte // 外服 op02 登录应答镜像（369B：会话锚 0xB8B8 + 反外挂校验码段——客户端场景对象表/校验初始化源；2026-11-21 ter0 报错定位的缺失帧）

// nativeEnterEnabled 进场模式开关（运行时读 env——测试可 t.Setenv 切换）。
func nativeEnterEnabled() bool {
	return os.Getenv("NINEYIN_ENTER_MODE") != "replay"
}

// propertyTableFrame 0x09 属性表：默认 official2433 方言（2433+61 尾追
// = 2494 项，fork/7074 线客户端，b-line 真机跑通）；NINEYIN_TABLE_DIALECT
// =golden 时逐字节透传真机镜像帧（2086 项，回退开关）。
func propertyTableFrame() []byte {
	if clientdata.GoldenTableActive() {
		return clientdata.GoldenPropertyTableFrame()
	}
	return clientdata.OfficialPropertyTableFrame()
}

// homeRecordsFrame 0x0A 记录表：默认官方 446 schema 镜像帧（外服登录链
// 实证形态，帧头 16B 兼作 C2S 0x0A 信封头回显；编码侧 447 schema 的
// recId≤446 与其完全兼容）；golden 方言透传 344 帧。
func homeRecordsFrame() []byte {
	if clientdata.GoldenTableActive() {
		return clientdata.GoldenRecordTableFrame()
	}
	return clientdata.HomeRecordsMirrorFrame()
}

// sendLoginReplyGolden op02 登录应答镜像回放（golden 方言模式；
// accountLogonReply 过门后紧跟，外服时序=登录应答位）。
func (s *Server) sendLoginReplyGolden(pl *Player) {
	if !clientdata.GoldenTableActive() {
		return // 2433/native 模式不需要（fork 0x04 方言已完整）
	}
	s.sendToClient(pl, loginReplyGolden)
}

// replayGoldenFrames 长度前缀包（[u32 len][plain]×N）逐帧下行。
func (s *Server) replayGoldenFrames(pl *Player, blob []byte) int {
	sent := 0
	for off := 0; off+4 <= len(blob); {
		n := int(binary.LittleEndian.Uint32(blob[off:]))
		off += 4
		if n <= 0 || off+n > len(blob) {
			break
		}
		s.sendToClient(pl, blob[off:off+n])
		off += n
		sent++
	}
	return sent
}

// roleContext 进场生成上下文的存档侧输入（身份/会话/角色状态/场景 NPC 目录）
// ——不含会话怒气（SP 恒 0）。身份只读自会话（ident.go：obj/own=进场分配的
// wire ident，Sequence=登录会话 serial）——本函数一次进场会被调用多次，不得
// 在此分配。playerPanel 在持 combatState.mu 时取它解码面板，所以这里不能进
// 那把锁（会话怒气在 enterContext 里取）。
// NPC 物化不再走 PreReady（2026-11-22 晚定案：客户端 stage_main lua
// scene_obj:RegisterCallBack 注册前收到的对象只建视觉层（game_visual）、
// 不进逻辑层（game_client）——form_talk.open_npc_talk 的 GetSceneObj 与
// 点击判定全在逻辑层，PreReady 物化=看得见点不中）；改由 clientReady
// 后延迟下发（npcEnterDefer，见 clientReady）。
func (s *Server) roleContext(pl *Player) entergen.Context {
	return entergen.Context{
		Identity: pl.entergenIdentity(),
		Session: entergen.Session{
			ServerID:   int32(s.cfg.ServerID),
			ServerName: s.cfg.ServerName,
			Account:    pl.Account,
		},
		RoleName:   pl.Name,
		State:      pl.roleState,
		Tasks:      s.npcTaskCatalogOf(),                        // 任务三表行推的任务目录（taskrecords.go）
		SceneIndex: s.sceneGlobalIndexOf(pl.roleState.Resource), // 开图位图/迷雾行（-1=scenes.ini 缺席）
		// 引导阶段簇（guide.go）：m655 后、0x0B 前下发——黑幕窗弹出时机，
		// 迟到不弹（真机实证）。值=已定档值或待选性别默认。
		GuideStep: guideEntryStep(pl),
		// 装备内功 buff 槽串（appearance.go BufferInfo4；215 换书运行时
		// 同源合成，neigonguse.go equipBuffInfo4）＋运行内功五行（按
		// CurNeiGong 目录取，0=缺档降级）。重登血蓝缺省取存档持久值
		//（enterContext 再用战斗会话态覆盖——切图重入带当前值）。
		BuffInfo4: equipBuffInfo4(s.neiGongCatalogOf(), pl.entergenIdentity(),
			equipBookOf(&pl.roleState, pl.roleState.CurNeiGong)),
		NeiGongWuXing: s.neiGongCatalogOf().WuXingOf(pl.roleState.CurNeiGong),
		// 内功点数四件（0x0D 属性区：PhaseNeiGongLevel / YinLevel / YangLevel /
		// TaijiLevel；neigongpoints.go）。
		NeiGongPoints: s.neiGongPointsOf(&pl.roleState),
		// 实力点数 / 称号两件（0x0D 属性区：PowerLevel / LevelTitle；已学内功
		// 单门最高点数＋facultylevel.ini 称号，powerlevel.go）。
		PowerLevel: s.powerLevelOf(pl),
		CurHP:      pl.roleState.CurHP,
		CurMP:      pl.roleState.CurMP,
		// 待选态补黑幕窗门控属性（FinishFreshmanRecStr 初值——引擎本地
		// 弹窗条件，缺发＝待选卡死）。guideEntryStep 同判据的无锁形；完整
		// 引导链核查在 readyTail（guideChoicePending）。
		GuideChoicePending: guideEntryChoicePending(pl),
		HelpStep:           guideEntryHelpStep(pl),
		// 功能开关表（m414 ["sync", …]，0x0B 后下发——switchsync.go）。
		SwitchSyncIDs: switchSyncIDs(),
		// 身上 buff 的 BufferInfo 槽串（0x0D / 人物数据批的 BufferInfo3/5..24；
		// buffpanel.go）。
		BuffSlots: buffSlotArchive(pl),
		// 骑乘中的坐骑覆盖（0x0D 属性区；mount.go——切图重入带着坐骑时官服
		// 形态 489.247）。
		Ride: s.rideContextOf(pl),
		// CurRiderType 的持久值：只有旁观者建档用（entergen/bystander.go），自己的帧不从这取。
		RiderType: pl.ride.lastRiderType,
	}
}

// rideContextOf 骑乘中的 0x0D 覆盖；不骑乘 nil。
func (s *Server) rideContextOf(pl *Player) *entergen.RideInfo {
	if !pl.ride.mounted {
		return nil
	}
	mount, ok := s.mountCatalogOf().Lookup(pl.ride.artPack)
	if !ok {
		return nil
	}
	model := ""
	if look, ok := s.equipCatalogOf().Look(int(pl.ride.artPack)); ok {
		model = look.Model(pl.roleState.Sex)
	}
	return &entergen.RideInfo{Mount: model, NewRideID: mount.ArtPack,
		CurRiderType: mount.MountType, Speed: mount.Speed, Jump: mount.Jump,
		Swim: mount.Swim, Fall: mount.Fall}
}

// enterContext 发帧用的进场生成上下文 = 存档侧输入 + 会话怒气/血蓝（SP：
// 战斗会话态的当前值，没进过战斗 = 0；HP/MP：会话态当前值覆盖存档缺省——
// 切场景重入带当前血蓝，客户端血条不闪回满值）。调用方不得持
// combatState.mu（持锁的路径用 roleContext）。materializeNPC 是兼容参数：
// 物化时机已挪 clientReady 后。
func (s *Server) enterContext(pl *Player, materializeNPC bool) entergen.Context {
	_ = materializeNPC
	ctx := s.roleContext(pl)
	// View40 行的数据面（skillrows.go）在技能目录首次装载时登记——建帧前先确保目录已装载，
	// 否则进程刚起、还没人碰过技能目录时，登录的技能行只有存档列（UseLimit / VarPropNo /
	// Quality…全 0、每行 CanUse=1）。
	s.skillCatalog()
	// 梳妆阁图纸取面（blend_collect_rec 整推 / 行帧 ReplacePack / 模型图纸层，attire.go）
	// 同理要在建帧前登记：目录首次装载后登记一次，之后是缓存命中。
	s.registerAttire()
	// 风物志 / 身份装的装饰层取面与 View40 卡牌技能行（card.go）同理。
	s.registerCosmetic()
	// 大轻功的 View46 行数据面、QingGongRec 六行开关与 ActiveQGSkillRec 行源
	//（qinggong.go）同理——此前只在就绪簇的 pushQingGongActiveRec 里首次装载，
	// 进程启动后第一个登录的号建帧时数据面还没登记：View46 只有 ConfigID 列、
	// QingGongRec 没有高阶六行，客户端按初级链处理（要重登才好）。
	s.qingGongCatalogOf()
	// View40 技能行上有加成的参数（宝物每击 / 装备与 buff 的招式威力；skillparam.go）——就绪簇
	// 在玩家对象属性帧之前逐参数发单属性帧（官服 A-登陆 #1835..#1843）。放发帧侧：
	// roleContext 还被 playerPanel 重建面板时调用，那里用不着。
	ctx.SkillParams = s.skillParamValues(&pl.roleState)
	st := &pl.combat
	st.mu.Lock()
	if st.live.ready {
		ctx.SP = st.live.sp
		ctx.CurHP = st.live.hp
	}
	if st.mpReady {
		ctx.CurMP = st.mp
	}
	st.mu.Unlock()
	// 离线化身（offlineavatar.go）：建档 / 0x0D 带打工面（LogicState 106/
	// 110＋OfflineJobId＋工作服覆盖）。
	if pl.State == PlShadow && pl.offlineSh != nil {
		ctx.Shadow = s.shadowInfoOf(pl)
	}
	return ctx
}

// shadowInfoOf 化身的进场覆盖（LogicState / 打工号 / 工作服按性别选）。
func (s *Server) shadowInfoOf(pl *Player) *entergen.ShadowInfo {
	info := &entergen.ShadowInfo{JobStep: 2, OffLineState: 21, LogicState: 106}
	off := pl.roleState.Offline
	if off == nil {
		return info
	}
	info.JobID = off.JobID
	if off.Abducted {
		info.IsAbducted = 1
	}
	if off.Trustee != nil {
		info.LogicState, info.OffLineState = 110, 23
		if remain := (off.Trustee.EndUnix - time.Now().Unix()) / 60; remain > 0 {
			info.TrusteeTime = int32(remain)
		}
	}
	catalog := s.offlineCatalogOf()
	if catalog == nil {
		return info
	}
	if job, ok := catalog.Job(off.JobID); ok {
		if w, has := catalog.WorkClothOf(job); has {
			cloth := w.Male
			if pl.roleState.Sex == 1 {
				cloth = w.Female
			}
			info.WorkCloth = cloth
		}
	}
	return info
}

// sceneGlobalIndexOf 场景 resource → 客户端 scenes.ini 全局段号（npcdata
// 装载缓存）。缺席 -1：开图降级只发基线位图，不阻塞进场。
func (s *Server) sceneGlobalIndexOf(resource string) int {
	if resource == "" {
		return -1
	}
	root := npcfeed.ResolveRoot()
	if root == "" {
		return -1
	}
	if index, ok := npcdata.SceneGlobalIndex(root, resource); ok {
		return int(index)
	}
	return -1
}

// storeLoadEnter 0x02 Load 回执 {client,serial,u32 ok,arch-wstr para
// [,RST1 扩展尾段]}：ok → 0x32×2 → 0x09/0x0A 表 → 进场段（native 或
// golden 回放）→ PlOnline（等 op09 ClientReady）。
func (s *Server) storeLoadEnter(id1 uint32, p []byte) bool {
	if len(p) < 12 {
		return false
	}
	clientID := binary.LittleEndian.Uint32(p[0:])
	serial := binary.LittleEndian.Uint32(p[4:])
	ok := binary.LittleEndian.Uint32(p[8:])
	pl := s.players.FindByConnect(clientID, serial)
	if pl == nil {
		if clientID >= offlineSynthClientBase && len(p) > 12 {
			// 合成段回执两用（离线邮件补信 / 离线化身建档）：先认化身，再回落邮件。
			if _, pending := s.offline.pending[clientID]; pending {
				s.offlineSpawn(clientID, p[12:])
				return true
			}
			s.offlineMailReply(clientID, p[12:])
		}
		return true
	}
	if ok == 0 {
		s.trace("(SoloWorld::StoreMsgLoad)load denied client=%d", clientID)
		return true
	}
	// RST1 尾段（Go store 扩展）：role_state_json → 原生生成数据源。
	if rest := parseRST1(p[12:]); rest != nil {
		if state, err := rolestate.UnmarshalRoleState(*rest); err != nil {
			s.trace("role state unmarshal failed client=%d: %v", clientID, err)
		} else {
			// 怒气是会话值：旧档里存的建号初值（80）不再随档，进场帧下发
			// 的是战斗会话态（enterContext），没进过战斗 = 0。
			state.SP = 0
			// 书 varprop 效果按目录刷新（2433 restoreFaculty →
			// refreshAllModernEffects 口径）：五维 Add/BuffID 随（StaticData,
			// Level）档行重取——旧档 StarterSet 兜底值/换书后未重算的加成
			// 在此对齐，登录 buff 串/BufferInfo4/面板加成即随运行书。
			refreshNeiGongBooks(s.neiGongCatalogOf(), &state)
			pl.roleState, pl.haveRoleState = state, true
			// 存档守卫（clonescene.go §6.4）：存档里的场景是副本配置
			//（锚点机制生效前的旧档 / 手改档）→ 回落出生点并留痕。
			s.cloneLoginGuard(&state, clientID)
			// 离线期间到点的限时任务在进场帧生成之前收掉（taskrepeat.go）——不重放它的
			// 目标行 / 时限行，也免得登录先出一窗倒计时。
			if n := taskExpireLoginPrepare(&state, time.Now()); n > 0 {
				s.trace("npc task: 进场收掉离线期间到点的限时任务 %d 条 client=%d", n, clientID)
			}
			pl.roleState = state
			// 按小时计时的扩容包从本次进场起算在线时长；属性更新排期。
			rolestate.StartBagAnchorClocks(state.BagAnchors, time.Now().Unix())
			s.scheduleAnchorTick(pl)
			pl.entryReady = false     // 新一次进场：0x09 之前的 107 转储不落库
			s.normalizeTaskTracks(pl) // 旧流程只记了任务号的已接任务补进度行（taskrecord.go）
		}
	}
	// 进场段写的是 LogicState=0（entergen PreReadyFrames）：同一个玩家对象再走
	// 一次进场（退到选角没断连又选角）时，上一次战斗留下的逻辑态、脱战计时与
	// 关系行一并收束，免得服务端停在警戒态、此后常态出招不补拔刀帧。
	s.endFightSession(pl, "重新进场")
	// 新手保护结算（freshman.go）：规则上线前的旧档在这里一次性把内功抬到达标、按档置位
	// FreshManProtect——排在经脉 / 实力点数之前，那些都按内功层数推；进场帧按结算后的档建。
	s.freshManLoginPrepare(pl)
	// 经脉系统登记（internal/jingmai；连带登记五维模型的经脉分量来源与经脉档
	// 目录）：进场帧里的经脉八件套、穴位行、珍宝记录与五维都经它，须在下面
	// 生成进场帧之前。进程级装载一次；装载的同时按内功开穴规则补开穴位
	//（只增不减，帧由随后的经脉记录簇携带）。
	s.jingMaiSystemOf()
	s.jingMaiLoginPrepare(pl)
	// 实力点数对齐推导值：0x0D 的 PowerLevel / LevelTitle 与真气配额
	//（ZQPLValue 按存档的实力等级查表）同源（powerlevel.go）。
	s.powerLevelLogin(pl)
	// 声望行第三格对齐等级表（旧档存的是 1 / 2 的标志口径；整表重放与 Lua 记录镜像
	// 都从这格读，condview.go）。
	s.reputeLevelLogin(pl)
	// 头衔登录核销：限时称号到期删行（title.go；静默修剪——任何行下发
	// 之前的窗口，重放整表在 ClientReady 尾）。
	s.titleLoginPrepare(pl)
	// 身份登录准备：激活集按条件重算并落档（originrule.go；四表整表重放在
	// ClientReady 尾）。
	s.originLoginPrepare(pl)
	// 异宝登录自愈：存量宝物缺权威行重掷一次、战斗轨按权威行对齐（treasure.go）。
	s.treasureLoginPrepare(pl)
	// 开光登录自愈：开光上线前入包的可开光件补链头、已开次数归零（equipbuild.go）。
	s.equipBuildLoginPrepare(pl)
	// 普攻登录自愈：快捷栏普攻条目改 func/normal_attack、错穿在武器槽的暗器挪到 23 槽
	//（normalattack.go）。
	s.normalAttackLoginPrepare(pl)
	// 绑定登录自愈：已穿件 / 包里的拾取绑定件补 BindStatus（itembind.go）。
	s.bindLoginPrepare(pl)
	// 风物志登录自愈：背包里的卡牌道具收进收集集、穿戴表剔目录外卡号（card.go；记录表在
	// ClientReady 尾整推）。
	s.cardLoginPrepare(pl)
	// 大轻功登录自愈：旧档把技能实例记成了类别行的挪回已学实例、去重、清非法激活态
	//（qinggong.go——进场帧的 QingGongRec / ActiveQGSkillRec / View46 都按 healed 后的档建）。
	s.qingGongLoginPrepare(pl)
	// 技能行修炼上限对齐配置：老档按目录逐级行数记的 20 夹到可修炼满层、没记的补上
	//（skillmax.go——进场帧的 View40 行按夹后的档建）。
	s.skillMaxLoginPrepare(pl)
	// 一招的形态行登录对齐：主招的 <招式>_hide* / _sky 没学的补上、层与上限对到主招
	//（skillhide.go——进场帧的 View40 行按对齐后的档建）。
	s.skillFormLoginPrepare(pl)
	// 新坐骑时效结算（mount.go A1）：按日切收 DaysLeft、过期行在记录海下发
	// 前删掉（登录不上马，无需下马帧）。
	rolestate.SettleMountDays(&pl.roleState, rolestate.OLEDayOf(time.Now()))
	// player:OnEntry（官方 player 类生命周期；档装载完、进场帧未发）——静默
	// 发射：行为的帧丢弃，效果随进场 / 就绪簇整推（events.go firePlayerEntry）。
	s.firePlayerEntry(pl)
	if nativeEnterEnabled() && pl.haveRoleState {
		// 重登序对齐 2433 fork 官服（2026-11-22 晚五轮终案，capture 对拍
		// 61036）：`09→0a→0b→0d→0x11 海`——**不发 0x0C/0x0E 拆除批**
		//（重登后客户端场景本空，2491 个无效 0x0E 反成进场风暴，
		// all_msg[276] 积压之源）、**不发 0x32×2/0x14×48**（aow 遗物，
		// fork 客户端错误消费致 Out range 越界族）。fork 客户端重登自清，
		// 无需服务端清场。
		s.sendToClient(pl, propertyTableFrame())
		s.sendToClient(pl, homeRecordsFrame())
		// 进场分配先于本次进场的任何帧；生成失败回退 golden 时撤销
		//（golden 帧内嵌固定身份，其后实时帧须同源）。
		prevIdent := pl.wireIdent()
		s.assignPlayerIdent(pl)
		// 存档里跨登录保留的 buff 重挂（OffLineClear=0，裁决 Q3）：下面的进场帧整推
		// 里带上它们的属性位、槽串与登录 m169。
		s.reattachBuffs(pl)
		// 装备带来的 buff（套装 / 特效）按身上的装备对账挂上（equipbuff.go）：进场帧整推里
		// 同样带上它们的属性位、槽串与登录 m169。
		s.syncEquipBuffs(pl, false)
		// 生存态随进场建起（vitalsync.go）：当前血蓝取存档持久值（0＝满值），与下面
		// 进场帧下发的当前值同口径。此后换书 / 经脉抬上限时才有「当前值」可保留；
		// 不建的话要等首次进战斗才建，那之前抬过上限的号打坐没有东西可回。要建在 buff
		// 都挂完之后：上面两步里 withBuffs 已按挂套装 buff 之前的面板建过一次，这里按完整
		// 面板重取（否则上限里没有套装那部分，穿套装的号登录血条只剩一成）。
		pl.panel = nil
		st := &pl.combat
		st.mu.Lock()
		s.initLiveLocked(st, pl)
		st.mpReady = false
		st.ensureVitals(pl)
		st.mu.Unlock()
		ctx := s.enterContext(pl, true)
		frames, err := entergen.PreReadyFrames(ctx, time.Now())
		if err != nil {
			pl.setWireIdent(prevIdent)
			s.trace("native enter generate failed client=%d: %v（回退 golden）", clientID, err)
			s.npcEnterAborted(pl) // 物化未落地：撤销视口簿记（golden 回放无 NPC，防幽灵 0x21）
			n := s.replayGoldenFrames(pl, enterGoldenFrames)
			s.players.SetPlayerState(pl, PlOnline)
			s.trace("enter golden replay %d frames client=%d name=%q", n, clientID, pl.Name)
			return true
		}
		for _, frame := range frames {
			s.sendToClient(pl, frame)
		}
		// 场景天气行（WeatherRec，全局域；weather.go）：记录挂载帧已在上面
		// 的进场段里发出，这里补行——位次同参考服（玩家建档之后、NPC 物化之前）。
		s.weatherEnterPush(pl)
		s.bodyEnterPush(pl) // 小体格的号补推体型属性批（bodysize.go）
		// 客户端认定的面板＝进场帧发出去的这一份（此后换书 / 升级 / 经脉激活只
		// 推相对它的变化位，paneldelta.go）。
		s.markPanelSynced(pl)
		s.lifeEnterPush(pl) // 学过生活职业的号补推 HasLearnJob / Ene 属性批（lifejob.go）
		jyzEnterReset(pl)   // 九阴志：下次 770/6 重新回阶段（官服登录序列里不推；jiuyinzhi.go）
		s.wujiEnterSync(pl) // 记下记录海推了的武技穿戴记录行数（wuji.go）
		// 开图位图回写（玩家级累积）：生效位（存档/基线 + 当前场景位）落
		// roleState.OpenMaps，随位置节流/下线存档持久化——重登/切图后
		// 走过的场景保持点亮（2433 线无此持久化，每次重派生基线）。
		bits := entergen.EffectiveOpenMapBits(pl.roleState, ctx.SceneIndex)
		pl.roleState.OpenMaps = bits[:]
		s.players.SetPlayerState(pl, PlOnline)
		s.trace("enter native %d frames client=%d name=%q scene=%s", len(frames), clientID, pl.Name, pl.roleState.Scene)
		return true
	}
	s.replayGoldenFrames(pl, innerPushGoldenFrames) // 0x32 域配置块（外服序位于表前）
	s.sendToClient(pl, propertyTableFrame())
	s.sendToClient(pl, homeRecordsFrame())
	n := s.replayGoldenFrames(pl, enterGoldenFrames)
	s.players.SetPlayerState(pl, PlOnline)
	s.trace("enter golden replay %d frames client=%d name=%q", n, clientID, pl.Name)
	return true
}

// clientReady op09 ClientReady → 就绪段（native：视图簇+登录信息帧；
// 回放：ready_golden）。切图重入（sceneSwitch 在途）走 reentryReady 分支。
// 0x09 之后的 107 上传才是玩家编辑，此前的登录期转储不落库。
func (s *Server) clientReady(pl *Player) {
	pl.entryReady = true
	if pending := s.pendingSceneSwitch(pl); pending != nil {
		s.reentryReady(pl, pending)
		return
	}
	if nativeEnterEnabled() && pl.haveRoleState {
		ctx := s.enterContext(pl, false)
		// 就绪簇的 m496（游戏历对齐，weather.go）：老号登录发；官服新建角色的第一次
		// 进场（人在新手场景）不发——建号抓包、队伍包首进都没有这一帧。
		ctx.SceneTime = s.weatherLoginSceneTime(pl, time.Now())
		frames, err := entergen.ReadyFrames(ctx, time.Now())
		if err != nil {
			s.trace("native ready generate failed client=%d: %v（回退 golden）", pl.Conn1, err)
			n := s.replayGoldenFrames(pl, readyGoldenFrames)
			s.trace("ready golden replay %d frames client=%d", n, pl.Conn1)
			return
		}
		for _, frame := range frames {
			s.sendToClient(pl, frame)
		}
		// 就绪簇收尾：新手副本的引导阶段（待选态锁输入）+ 刷新任务追踪栏
		// m390（guide.go）。
		s.readyTail(pl)
		// 邮箱整表重放（2433 线 ClientReady 后、View43/40 前窗口；空表零帧）。
		letters := s.pushLetterRows(pl)
		// 头衔整表重放：title_rec 行们 + 佩戴位 0x10（title.go；空表且未
		// 佩戴零帧）。
		titles := s.pushTitleRows(pl)
		// 身份位图四表整表重放（origin.go；空集合也整表——客户端按行数
		// 判状态，缺行=未激活）。
		origins := s.pushOriginRecords(pl)
		// 就绪簇之后全量重判一遍（去抖）：可领取而没通知过的身份报给客户端（挂「身份」
		// 请求），任务标记也补一遍差额（condchanged.go）。
		s.condChangedAll(pl)
		// 风物志 / 身份装四张记录表整推 + 面具 buff（card.go；空集时只有面具 diff 零帧）。
		cardRows := s.pushCardRecords(pl)
		// 大轻功高阶池三帧（qinggong.go；ActiveQGSkillRec 整块在进场帧里紧跟 QingGongRec，
		// 官服登录位，不在这里）。
		qgRows := s.pushQingGongVitals(pl)
		// 离线江湖：修炼收尾（重启丢了化身也没漏结算）→ 结算折算待领清单＋
		// 三张记录表整推＋113 领奖窗（offlineprize.go；离线 ≥1 小时才有窗口）。
		s.offlineTrusteeFinalize(&pl.roleState)
		// 离线修炼这一下若恰好把内功抬到新手保护的门槛（freshman.go）：进场帧已经发出去了，
		// 本人 436 跟着补清（没过门槛零帧）。
		s.syncFreshManProtect(pl)
		s.offlineSettle(pl, time.Now())
		offRows := s.offlineLoginPush(pl, time.Now())
		s.trace("ready native %d frames client=%d letters=%d titles=%d origins=%d cardRows=%d qgRows=%d offRows=%d",
			len(frames), pl.Conn1, letters, titles, origins, cardRows, qgRows, offRows)
		// player:OnReady（就绪簇尾；切图重入的 reentryReady 不发）：登录类
		// 触发器在这里落——邮件 / 入包 / 开脉的帧都在整表重放之后直推。
		s.firePlayerEvent(pl, eventOnReady, nil)
		// NPC 物化挂账：等客户端首条上行活动消息（stage_main lua
		// scene_obj:RegisterCallBack 注册完成的就绪屏障——逻辑层
		// game_client 才收对象）触发；30s 兜底强制。
		s.npcMaterializeArm(pl)
		return
	}
	n := s.replayGoldenFrames(pl, readyGoldenFrames)
	s.trace("ready golden replay %d frames client=%d", n, pl.Conn1)
}

// parseRST1 从 0x02 回执 para 之后的尾段解出 role_state_json。
// 布局：para 宽串（u32 码元数+NUL）后 [magic 'RST1' u32][len u32][json]。
func parseRST1(rest []byte) *string {
	for off := 0; off+8 <= len(rest); off++ {
		if binary.LittleEndian.Uint32(rest[off:]) != 0x31545352 { // 'RST1'
			continue
		}
		ln := int(binary.LittleEndian.Uint32(rest[off+4:]))
		if ln <= 0 || off+8+ln > len(rest) {
			return nil
		}
		v := string(rest[off+8 : off+8+ln])
		return &v
	}
	return nil
}
