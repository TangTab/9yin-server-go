package fssoloworld

// sceneswitch.go 场景切换（2433 scene_transition.go SwitchScene 真机时序
// 移植，2026-11 定版三坑照抄）：
//
//	0x0C 单字节退出（客户端原生拆除对象/记录，服务端不逐个发 0x0E）
//	→ 750ms 间隙（旧 stage Lua on_exit_scene ClearAll 异步，紧跟的
//	  0x0B/0x0D 会被清掉——sceneSwitchGap）
//	→ 0x0B 进场（新场景 config/resource，seq 自增）
//	→ 0x0D 玩家重物化（目标 stage_main 需要本地 1-1 对象才能开图；
//	  0x1F 必须推迟，否则坐标被投影到旧地形）
//	→ 等客户端目标场景自己的 0x09（期间旧场景过期 0x0A 全丢弃）
//	→ 0x1F+vitals 大批 → 开图双记录 → 0x0C 清场重建簇（AutoTrace 寻路
//	  闸门/基础属性/Task·轻功记录行/就绪信息/buff/View 40/43/46/战斗
//	  属性/键位·快捷栏）→ NPC AOI 首拍 → 邮箱重放 → 存档。
//
// 同场景传送（gm tp/传送门 gotodoor 族）只发 0x1F，不走本序列。

import (
	"errors"
	"fmt"
	"net"
	"strconv"
	"strings"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
	"github.com/lizhanyin/9yin-server-go/internal/rule"
)

// sceneSwitchGap 0x0C→0x0B 间隙（包级变量：测试可调短；2433 实测 750ms）。
var sceneSwitchGap = rule.Duration("World", "SwitchGap", "MS", 750*time.Millisecond, "两次切图之间的最小间隔")

// sceneSwitchTimeout 就绪屏障兜底：0x0D 后该窗口内客户端未回 0x09 则
// 丢弃切换态（位移收编恢复；玩家可重走 GM 命令）。
var sceneSwitchTimeout = rule.Duration("World", "SwitchTimeout", "MS", 30*time.Second, "切图超时")

// sceneSwitchState 一次切换的进行态（player.sceneSwitch 挂点）。
type sceneSwitchState struct {
	dest       sceneDestination
	startedAt  time.Time
	awaitReady bool   // 0x0B/0x0D 已发，等目标场景 0x09
	source     string // 触发源（gm scene/portal）——trace 用
}

// sceneSwitchInFlight 切换在途（位移收编守卫：旧场景过期 0x0A 丢弃）。
func (s *Server) sceneSwitchInFlight(pl *Player) bool {
	pl.sceneSwitchMu.Lock()
	defer pl.sceneSwitchMu.Unlock()
	return pl.sceneSwitch != nil
}

// pendingSceneSwitch 就绪屏障查询（clientReady 分支：awaitReady 才接管）。
func (s *Server) pendingSceneSwitch(pl *Player) *sceneSwitchState {
	pl.sceneSwitchMu.Lock()
	defer pl.sceneSwitchMu.Unlock()
	if pl.sceneSwitch != nil && pl.sceneSwitch.awaitReady {
		return pl.sceneSwitch
	}
	return nil
}

// transferPlayer 执行传送/切图（gm scene 与传送门共用执行器）：
// 同场景目标=仅 0x1F 落位；跨场景=完整重入序列（异步段 goroutine 发）。
func (s *Server) transferPlayer(pl *Player, dest sceneDestination, source string) error {
	if !pl.haveRoleState {
		return errors.New("no role state (not entered)")
	}
	if s.sceneSwitchInFlight(pl) {
		return errors.New("scene switch already in progress")
	}
	if dest.Config == "" || dest.Resource == "" {
		return fmt.Errorf("bad destination (config=%q resource=%q)", dest.Config, dest.Resource)
	}
	// 同场景判定比场景键（目录 + 实例号）：同一副本资源里的两个实例互为
	// 跨场景（销毁再进不能被当成同场景传送，clonescene.go §6.2）。
	sameScene := dest.Resource == pl.roleState.Resource && dest.Instance == pl.playerInstanceNo()
	if sameScene {
		s.closeCorpseLootBox(pl, true)
		// 同场景传送：0x1F 落位 + 存档（gm tp 同款；不动 NPC 视口）。
		pl.roleState.Position = dest.Position
		ident := pl.wireIdent()
		s.sendToClient(pl, entergen.LocationFrame(ident.objectID, ident.ownerID,
			float32(dest.Position[0]), float32(dest.Position[1]),
			float32(dest.Position[2]), float32(dest.Position[3])))
		s.presenceRelocate(pl, dest.Position) // 看得到我的人先收 0x1F 再收落位处的停止记录（presence.go）
		s.sendRoleSave(pl)
		s.trace("teleport %s client=%d → %.2f,%.2f,%.2f (0x1F)", source, pl.Conn1,
			dest.Position[0], dest.Position[1], dest.Position[2])
		return nil
	}
	if pl.bot != nil {
		// AI 玩家的跨场景重入要客户端回 op09 才收尾（reentryReady），虚拟客户端
		// M1 不履约——放行会让它永远停在「切图在途」（位移上报全丢）。随队进本
		// 在 M3。同场景落位（上面）不受影响。
		return errors.New("AI 玩家不支持跨场景传送（随队进本未支持）")
	}
	// 离场：关闭掉落箱视图并摘掉 LeaveSceneClear 的 buff（先于 0x0C 发出）；
	// 这场战斗也就此收束（combatcore.go endFightSession）。
	s.closeCorpseLootBox(pl, true)
	s.detachPlayerBuffsWhere(pl, func(buff combatBuff) bool { return buff.leaveSceneClear })
	s.endFightSession(pl, "切图离场")
	// 离开副本实例（gm scene / 传送门把人从副本里直接切走——不是走
	// cloneLeave 的回锚点，实例就地销毁；锚点已在玩家身上，roleState 马上
	// 被下面改写为目标场景，存档不再落回锚点＝就地离本，clonescene.go）。
	if inst := pl.cloneInst; inst != nil && dest.Instance != inst.no {
		cloneDropInstance(pl)
		s.cloneDestroyInstance(inst)
	}
	// 跨场景：先落权威态（重登/中断兜底也指向新场景），开图点亮新场景位。
	// 副本实例不写开图位（A12 裁决：副本不是「开图」；玩家级累积位保持
	// 进本前的值）。
	pl.roleState.Scene = dest.Config
	pl.roleState.Resource = dest.Resource
	pl.roleState.Position = dest.Position
	if dest.Instance == 0 {
		sceneIndex := s.sceneGlobalIndexOf(dest.Resource)
		openBits := entergen.EffectiveOpenMapBits(pl.roleState, sceneIndex)
		pl.roleState.OpenMaps = openBits[:]
		if sceneIndex >= 0 {
			pl.sceneID = sceneIndex
		}
	}
	state := &sceneSwitchState{dest: dest, startedAt: time.Now(), source: source}
	pl.sceneSwitchMu.Lock()
	if pl.sceneSwitch != nil {
		pl.sceneSwitchMu.Unlock()
		return errors.New("scene switch already in progress")
	}
	pl.sceneSwitch = state
	pl.sceneSwitchMu.Unlock()

	// 进本收尾簇（官服形，暮色抓包 §三）：切走进副本实例前关计数 / 倒计时
	// 两窗（m254 → m251，0x0C 之前）；离开副本回世界官服没拍到，不发。
	if dest.Instance != 0 {
		if frame, err := entergen.CountLimitCloseFrame(); err == nil {
			s.sendToClient(pl, frame)
		}
		if frame, err := entergen.TimeLimitCloseFrame(); err == nil {
			s.sendToClient(pl, frame)
		}
	}
	s.tiguanAbort(pl)                             // 踢馆这一局作废（撤限时行、属性复位要在 0x0C 之前；tiguan.go）
	s.taskSpawnAbort(pl)                          // 任务刷怪作废：还活着的怪发移除帧清掉（taskspawn.go）
	s.sendToClient(pl, entergen.ExitSceneFrame()) // 0x0C
	s.presenceLeave(pl)                           // 看得到我的客户端拆除我的对象（旧 ident 即将作废）
	s.sendRoleSave(pl)                            // 2433 切图即存档口径
	pl.entryReady = false                         // 新一次进场：0x09 之前的 107 转储不落库
	s.trace("scene switch start client=%d %s → %s (%s) 0x0C sent", pl.Conn1,
		pl.roleState.Resource, dest.Resource, source)

	// 间隙仍是异步等待（旧 stage 清理窗口）；等完后的进场簇要读 roleState
	//（enterContext / CustomizingFrame），投回事件循环做——不在切图协程上
	// 与消息处理无锁并发（serialize.go）。时序不变：仍是「间隙之后」。
	s.afterReal(sceneSwitchGap, func() {
		s.onEventLoop(func() {
			pl.sceneSwitchMu.Lock()
			current := pl.sceneSwitch
			pl.sceneSwitchMu.Unlock()
			if current != state {
				return // 已被超时清理/玩家离线
			}
			// 进场分配先于本次进场的任何帧；0x0B/0x0D 生成失败即撤销（客户端
			// 仍停在旧场景，旧 ident 继续有效）。
			prevIdent := pl.wireIdent()
			s.assignPlayerIdent(pl)
			ctx := s.enterContext(pl, false) // 新场景 config/resource + 本次进场 ident
			// 副本实例的 0x0B 是七属性官服形（Name 真名 / MaxVisuals=100 /
			// ID / SourceID / Level——暮色抓包 §四）；世界场景维持五属性。
			inst := pl.cloneInst
			var entry []byte
			var err error
			if inst != nil && inst.no == dest.Instance && inst.def != nil {
				entry, err = entergen.CloneEntrySceneFrame(ctx.Identity, s.cloneSceneInfoOf(inst))
			} else {
				entry, err = entergen.EntrySceneFrame(ctx.Identity, dest.Config, dest.Resource)
			}
			if err != nil {
				pl.setWireIdent(prevIdent)
				s.trace("scene switch 0x0B failed client=%d: %v", pl.Conn1, err)
				return
			}
			appearance, err := entergen.AppearanceFrame(ctx)
			if err != nil {
				pl.setWireIdent(prevIdent)
				s.trace("scene switch 0x0D failed client=%d: %v", pl.Conn1, err)
				return
			}
			// S2C 705 个性配置（有档）：官服口径每次完整进场登录段先发——
			// 0x0B 之前，先于客户端切图后的 107 转储（2026-11-24 官服抓包：
			// 切景 0x09 表重发 → 属性帧 → m705 → m414 → 0x0B）。旧「连接级
			// 不重发」致切图后个性配置不恢复。
			if customizing, cerr := entergen.CustomizingFrame(pl.roleState); cerr == nil && customizing != nil {
				s.sendToClient(pl, customizing)
			}
			// 新手引导阶段簇（m705 后、0x0B 前——上方官服切景序实证；建号
			// 首登同位，见 entergen.GuideEntryFrames。黑幕窗弹出时机，缺发/
			// 迟到客户端已入正常场景态不再弹）。
			if guide, gerr := entergen.GuideEntryFrames(ctx); gerr == nil {
				for _, frame := range guide {
					s.sendToClient(pl, frame)
				}
			}
			s.sendToClient(pl, entry) // 0x0B
			// 倒计时行 0 紧跟 0x0B、玩家 0x0D 之前（官服形，单推不配 250；
			// 暮色抓包 §三）。
			if inst != nil && inst.no == dest.Instance {
				s.cloneStartTimer(pl, inst)
			}
			s.sendToClient(pl, appearance) // 0x0D（0x1F 推迟到 0x09 后）
			// 0x0D 后补推引导属性（HelpStepID 等）：重入同样重建玩家对象，0x0B 前
			// 单发的 0x10 到不了场内对象（entergen.GuideMaterializeFrames）。
			if guide, gerr := entergen.GuideMaterializeFrames(ctx); gerr == nil {
				for _, frame := range guide {
					s.sendToClient(pl, frame)
				}
			}
			pl.sceneSwitchMu.Lock()
			state.awaitReady = true
			pl.sceneSwitchMu.Unlock()
			s.afterReal(sceneSwitchTimeout, func() {
				pl.sceneSwitchMu.Lock()
				stale := pl.sceneSwitch == state
				if stale {
					pl.sceneSwitch = nil
				}
				pl.sceneSwitchMu.Unlock()
				if stale {
					s.trace("scene switch timeout client=%d (no 0x09 in %s), state cleared", pl.Conn1, sceneSwitchTimeout)
				}
			})
		})
	})
	return nil
}

// reentryReady 目标场景 0x09 → 重入簇（clientReady 分支接管）：0x1F+vitals
// → 开图双记录 → 0x0C 清场重建簇（AutoTrace/基础属性/记录行/就绪信息/
// buff/视图族/战斗属性/键位快捷栏）→ NPC AOI 首拍 → 邮箱重放 → 存档。
func (s *Server) reentryReady(pl *Player, pending *sceneSwitchState) {
	pl.sceneSwitchMu.Lock()
	pl.sceneSwitch = nil
	pl.sceneSwitchMu.Unlock()

	ctx := s.enterContext(pl, false)
	pos := pl.roleState.Position
	sent := 0
	// 0x1F 落位 + 0x10 人物数据大批（0x0D→0x1F→vitals 登录实证序）。
	s.sendToClient(pl, entergen.LocationFrame(ctx.Identity.ObjectID, ctx.Identity.OwnerID,
		float32(pos[0]), float32(pos[1]), float32(pos[2]), float32(pos[3])))
	sent++
	if vital, err := entergen.PlayerVitalBatchFrame(ctx); err == nil {
		s.sendToClient(pl, vital)
		sent++
	} else {
		s.trace("reentry vital frame failed client=%d: %v", pl.Conn1, err)
	}
	// 开图双记录：新场景迷雾行 + 玩家级累积位图（当前场景位已点亮）。
	if maps, err := entergen.MapRecordsFrames(ctx, ctx.SceneIndex); err == nil {
		for _, frame := range maps {
			s.sendToClient(pl, frame)
			sent++
		}
	} else {
		s.trace("reentry map records failed client=%d: %v", pl.Conn1, err)
	}
	// ★0x0C 清场重建簇（参考端 stable re-entry 整表定案：ServerExitScene
	// 连玩家对象一起拆除，挂对象的一切——属性视图/记录行/View 40/43/46——
	// 全部随清，重入后须按登录就绪簇同序整推重建）。各域缺席的真机症状：
	// AutoTrace 缺=点地图不发起寻路（msg266 不发）；View43 缺=faculty
	// 普通开始按钮禁用；战斗属性簇缺=角色栏信息空白；键位/快捷栏缺=自定义
	// 配置全丢。705 已在 0x0B 之前随本次进场下发（transferPlayer），
	// 本簇不重发。
	// 登录物理流（0x10 单属性 ×36：外功招架 / 内功化解 50%、回复间隔 5000、
	// 轻功 / 冲刺 / 水下速度族、InteractStatus=-1…）：0x0C 连玩家对象一起拆，
	// 这些位随之清零，重入按登录段同位重推（官服重进 0x0D 自带
	// PhyParryDamRes / MagicParryDamRes=50 与同一组速度常量，取证文档 §4.2）。
	// 此前按「连接级存活」不重发——2026-11-29 真机：出场景后外功招架 / 内功
	// 化解两栏归零。
	if physics, err := entergen.PhysicsLoginStreamFrames(ctx.Identity.ObjectID, ctx.Identity.OwnerID); err == nil {
		for _, frame := range physics {
			s.sendToClient(pl, frame)
			sent++
		}
	} else {
		s.trace("reentry physics stream failed client=%d: %v", pl.Conn1, err)
	}
	if autoTrace, err := entergen.AutoTraceFrame(ctx); err == nil {
		s.sendToClient(pl, autoTrace)
		sent++
	}
	if base, err := entergen.BasePropertyFrames(ctx); err == nil {
		for _, frame := range base {
			s.sendToClient(pl, frame)
			sent++
		}
	} else {
		s.trace("reentry base props failed client=%d: %v", pl.Conn1, err)
	}
	// 记录行族（Task_Completed 位图=功能解锁域 / Task_Accepted / QingGongRec
	// 18 行——参考端 grantFunctionUnlock+grantStarterQingGong 对应物）。
	if rows, err := entergen.MountSequenceFrames(ctx); err == nil {
		for _, frame := range rows {
			s.sendToClient(pl, frame)
			sent++
		}
	} else {
		s.trace("reentry record rows failed client=%d: %v", pl.Conn1, err)
	}
	// 场景天气行（WeatherRec，全局域）：0x0C 清场后随记录行族的重挂补行
	//（weather.go；位次同登录进场段）。
	sent += s.weatherEnterPush(pl)
	sent += s.bodyEnterPush(pl) // 小体格的号补推体型属性批（bodysize.go）
	// 就绪信息簇 m496/m586/m52/m2 + 登录 buff m169（官方切图=第二爆发整段
	// 重演，wholesale 两相位定案——随 0x0C 清对象丢失，整推重建）。m496 是游戏历
	// 对齐（切图重入必发，weather.go）；官服切图重入簇不发 m607。
	ctx.SceneTime = s.weatherSceneTimeOf(pl, time.Now())
	if info, err := entergen.ReadyInfoFrames(ctx, time.Now(), false); err == nil {
		for _, frame := range info {
			s.sendToClient(pl, frame)
			sent++
		}
	} else {
		s.trace("reentry ready info failed client=%d: %v", pl.Conn1, err)
	}
	if buffs, err := entergen.LoginBuffFrames(ctx); err == nil {
		for _, frame := range buffs {
			s.sendToClient(pl, frame)
			sent++
		}
	} else {
		s.trace("reentry login buffs failed client=%d: %v", pl.Conn1, err)
	}
	// 视图族重建（每帧自带容器声明）：View40 武学 / View41 普攻 / View43 内功 /
	// View45 经脉 / View46 轻功。
	for _, build := range []func(rolestate.RoleState) ([][]byte, error){
		entergen.SkillViewFrames, entergen.NormalAttackViewFrames, entergen.NeiGongViewFrames,
		entergen.JingMaiViewFrames, entergen.QingGongViewFrames,
	} {
		frames, err := build(pl.roleState)
		if err != nil {
			s.trace("reentry view frames failed client=%d: %v", pl.Conn1, err)
			continue
		}
		for _, frame := range frames {
			s.sendToClient(pl, frame)
			sent++
		}
	}
	// 经脉域（jingmai.go）：有已打通的穴位才重建 View44（容器＋行）；经脉
	// 记录（各经脉行的珍宝记录 plug_record＋玩家的已激活经脉表）随视图族
	// 之后整推。零穴位 / 零记录零帧。
	if len(pl.roleState.JingMaiState.XueWei) > 0 {
		if frames, err := entergen.JingMaiXueWeiViewFrames(pl.roleState); err == nil {
			for _, frame := range frames {
				s.sendToClient(pl, frame)
				sent++
			}
		}
	}
	if frames, err := entergen.JingMaiRecordFrames(ctx.Identity, pl.roleState); err == nil {
		for _, frame := range frames {
			s.sendToClient(pl, frame)
			sent++
		}
	}
	// 武技点两项（穴位冲开的奖励；随玩家对象清掉，重推）。
	if frames, err := entergen.JingMaiWuJiFrames(ctx.Identity, pl.roleState); err == nil {
		for _, frame := range frames {
			s.sendToClient(pl, frame)
			sent++
		}
	}
	// 梳妆阁图纸记录表（blend_collect_rec）：玩家对象随 0x0C 重建，就绪簇同位重推
	//（attire.go；没有图纸目录零帧）。
	if frames, err := entergen.BlendCollectFramesFor(ctx.Identity, pl.roleState.Sex, pl.roleState.AttireOwned); err == nil {
		for _, frame := range frames {
			s.sendToClient(pl, frame)
			sent++
		}
	} else {
		s.trace("reentry blend collect failed client=%d: %v", pl.Conn1, err)
	}
	// View40 技能行参数帧：有加成的招式参数单属性帧，就绪簇同位（视图族之后、
	// 玩家对象属性帧之前；官服 A-登陆 #1835..#1843，skillparam.go）。
	if frames, err := entergen.SkillParamFrames(ctx.SkillParams); err == nil {
		for _, frame := range frames {
			s.sendToClient(pl, frame)
			sent++
		}
	} else {
		s.trace("reentry skill params failed client=%d: %v", pl.Conn1, err)
	}
	// 战斗属性单帧族（真机「切图后角色栏信息没有下发」定案：随 0x0C 丢失）。
	if combat, err := entergen.CombatAttributeFrames(ctx); err == nil {
		for _, frame := range combat {
			s.sendToClient(pl, frame)
			sent++
		}
	} else {
		s.trace("reentry combat attrs failed client=%d: %v", pl.Conn1, err)
	}
	// 玩家对象随 0x0C 重建、面板随上面的整推重发：客户端认定的面板重置为这一份
	//（paneldelta.go）。
	s.markPanelSynced(pl)
	sent += s.lifeEnterPush(pl) // 学过生活职业的号补推 HasLearnJob / Ene 属性批（lifejob.go）
	jyzEnterReset(pl)           // 九阴志：下次 770/6 重新回阶段（官服切图不推；jiuyinzhi.go）
	s.wujiEnterSync(pl)         // 记下记录海重推的武技穿戴记录行数（wuji.go）
	// 键位域 + 快捷栏行（挂玩家对象；705 已在 0x0B 前下发）。
	if cfg, err := entergen.PlayerObjectConfigFrames(ctx); err == nil {
		for _, frame := range cfg {
			s.sendToClient(pl, frame)
			sent++
		}
	} else {
		s.trace("reentry player config failed client=%d: %v", pl.Conn1, err)
	}
	// GM 调试移动参数（gmdebug.go）会话内跨场景保持：本次进场的 0x0D 与上面
	// 的人物数据大批带的都是进场缺省值（后者含 Gravity），这里重推覆写
	//（未改 = 零帧）。
	for _, frame := range s.gmMoveFrames(pl) {
		s.sendToClient(pl, frame)
		sent++
	}
	// 就绪簇收尾：引导阶段（新手副本待选态锁输入）+ 刷新任务追踪栏 m390
	//（guide.go；官服每次进场就绪簇末尾都发）——须在任务记录行之后，客户端
	// 按已接表的追踪标志重建追踪列表。
	s.readyTail(pl)
	// NPC AOI 首拍：视口/巡逻簿记重置（patrolReadyAt+5s 首拍缓冲）。
	for _, frame := range s.sceneNPCEnter(pl, pl.roleState.Resource, pos) {
		s.sendToClient(pl, frame)
		sent++
	}
	s.presenceEnter(pl)     // 玩家互见：新场景里的别人建档到我这儿、我（新 ident）建档到他们那儿
	s.npcTaskEnterScene(pl) // NPC 任务标记 + 本场景引导链根的延时自动接取
	// 表帧（0x09 属性/记录全表）与 0x28 化身不重发（连接级存活，61036#8499
	// 实证无表重发）；物理流挂玩家对象，已在上方重推。705 每次进场重发（已在
	// 0x0B 前）。挂玩家对象的域已由上方清场重建簇整推。
	// 邮箱重放（0x0C 清玩家对象上挂的记录，邮件行随重入簇恢复）。
	sent += s.pushLetterRows(pl)
	// 头衔重放：title_rec 行们 + 佩戴位 0x10 同窗口恢复（title.go）。
	sent += s.pushTitleRows(pl)
	// 身份位图四表整表重放（origin.go；客户端清场后按行数判状态）。
	sent += s.pushOriginRecords(pl)
	// 风物志 / 身份装四张记录表整推 + 面具 buff 重挂（card.go；玩家对象随 0x0C 重建，
	// memo 先清再推）。View40 预留段的卡牌技能行已在上面的视图族里。
	s.pushCardRecords(pl)
	// 大轻功高阶池三帧（qinggong.go）。ActiveQGSkillRec 整块不在这里——它登记在
	// 挂载计划里（紧跟 QingGongRec，官服位），已随上面的记录行族 MountSequenceFrames
	// 重推过，再发一遍客户端记录会翻倍。
	s.pushQingGongVitals(pl)
	// 骑乘中切图重入（mount.go）：就绪后 m239 ×2 → 挂 3 秒禁骑 buff → 到期下马
	//（官服 496.691 → 499.733；A3 建议面——禁骑区数据缺，一律按样本走）。
	// NewRideRec 行已随上面的 MountSequenceFrames 重推。
	s.rideReentryForbid(pl)
	// 副本进场尾簇（cloneforms.go）：0x0F 五属性重推（官服在记录行族之后）、
	// 预显示挡板行 365、CloneUseTime 心跳起搏。倒计时行 0 已在进场簇
	//（0x0B 后）推过，这里不重推。
	s.cloneSceneEnterTail(pl)
	// 在队玩家的重入重推（team.go）：team_rec 行 0（含现场景——官服暮色包
	// 就绪簇的 0x13 rec=91 c1=… 即此路）＋属性块六条（随 0x0C 清场丢）。
	s.teamReentryPush(pl)
	s.sendRoleSave(pl)
	s.trace("scene switch reentry ready client=%d scene=%s (%s) %d frames",
		pl.Conn1, pl.roleState.Resource, pending.source, sent)
}

// gmSceneCommand gm scene 子命令：gm scene <who> <key> [x y z [orient]]。
// key=别名/resource 短名/config|resource 直填；裸 `gm scene` 列可用 key。
func (s *Server) gmSceneCommand(nc net.Conn, pl *Player, who string, fields []string) {
	if len(fields) < 3 {
		for _, line := range strings.Split(scenePresetKeys(), "\n") {
			fmt.Fprintf(nc, ">%s\r", line)
		}
		return
	}
	dest, ok := resolveSceneDestination(fields[2])
	if !ok {
		fmt.Fprintf(nc, ">gm scene: unknown key %q (bare `gm scene` lists keys)\r", fields[2])
		return
	}
	// 坐标覆盖：x y z [orient]（直填形态必须给全三轴）。
	if len(fields) >= 6 {
		var pos [4]float64
		for i := 0; i < 3; i++ {
			f, err := strconv.ParseFloat(fields[3+i], 64)
			if err != nil {
				fmt.Fprintf(nc, ">gm scene: bad coord %q\r", fields[3+i])
				return
			}
			pos[i] = f
		}
		pos[3] = dest.Position[3]
		if len(fields) >= 7 {
			if f, err := strconv.ParseFloat(fields[6], 64); err == nil {
				pos[3] = f
			}
		}
		dest.Position = pos
	} else if strings.Contains(fields[2], "|") && dest.Position == [4]float64{} {
		fmt.Fprint(nc, ">gm scene: direct config|resource form requires explicit x y z\r")
		return
	}
	if err := s.transferPlayer(pl, dest, "gm scene"); err != nil {
		fmt.Fprintf(nc, ">gm scene: %v\r", err)
		return
	}
	pl.portalArmed = true // 传送门迟滞不拦 GM：落到触发圆里当场能触发（portals.go）
	fmt.Fprintf(nc, ">gm scene %s: → %s (%s) %.2f,%.2f,%.2f switching (0x0C→0x0B→0x0D→0x09)\r",
		who, dest.Resource, dest.Config, dest.Position[0], dest.Position[1], dest.Position[2])
}
