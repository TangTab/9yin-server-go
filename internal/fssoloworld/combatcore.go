package fssoloworld

// combatcore.go 战斗核心件：Lua 宿主懒建、玩家生存态、NPC 战斗体、帧汇
// （带可见性的帧收集与广播）、伤害落地与 buff 挂载。

import (
	"encoding/binary"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/actiondata"
	"github.com/lizhanyin/9yin-server-go/internal/attrspace"
	"github.com/lizhanyin/9yin-server-go/internal/bufftrigger"
	"github.com/lizhanyin/9yin-server-go/internal/clientdata"
	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/mpq/res"
	"github.com/lizhanyin/9yin-server-go/internal/npcfeed"
	"github.com/lizhanyin/9yin-server-go/internal/rule"
	"github.com/lizhanyin/9yin-server-go/internal/skilldata"

	"github.com/lizhanyin/9yin-server-go/internal/script"
)

// maxSPBase 怒气上限基值（规则表 FightAttribute.xml）：面板 MaxSP ≤ 0 时的回落，gmstate.go 的读数同用。
var maxSPBase = rule.Int("FightAttribute", "MaxSPBase", "Value", 50, "怒气上限基值（面板 MaxSP ≤ 0 时的回落）")

// combatLua 战斗用的 Lua 宿主与数据目录（每 Server 一份，首次用到时建）。
type combatLua struct {
	vm     *script.VM
	engine *script.Engine // 结算引擎：建在宿主 VM 上（calc_hit / settle_hit）
	// attrEngine 属性包公式行（mode 2）的求值引擎：独立的 Lua 状态与锁
	// （script.NewEvalEngine）。面板在宿主回调里也会重算（脚本持 VM 锁时经
	// nx_query_property / nx_add_buffer 回到宿主），求值若再向宿主 VM 加锁就是
	// 同协程自锁、事件循环整个挂死——公式闭包是纯函数，另起一台状态即可。
	attrEngine *script.Engine
	skills     *skilldata.Catalog
	actions    *actiondata.Catalog
	logf       func(format string, args ...any)
}

// combatLuaRoot 官方脚本根：NINEYIN_LUA_DIR > <数据根>/lua。
func combatLuaRoot() string {
	if v := strings.TrimSpace(os.Getenv("NINEYIN_LUA_DIR")); v != "" {
		return v
	}
	if root := npcfeed.ResolveRoot(); root != "" {
		dir := filepath.Join(root, "lua")
		if info, err := res.Stat(dir); err == nil && info.IsDir() {
			return dir
		}
	}
	return ""
}

// combatLua 懒建宿主：技能目录 → 公式闭包装载 → 招式节拍目录。
func (s *Server) combatLua() *combatLua {
	s.luaOnce.Do(func() {
		lua := &combatLua{skills: s.skillCatalog(), logf: s.trace}
		root := combatLuaRoot()
		lua.vm = script.New(&combatWorld{s: s}, script.Options{LuaDir: root, Logf: s.trace})
		// 伤害动作的兜底脚本随 exe 走（bufftrigger.go）；脚本根里有同名文件时以它为准。
		if !lua.vm.Has(bufftrigger.ExtraDamageLua) {
			if err := lua.vm.RunFileSource(bufftrigger.ExtraDamageLua, extraDamageSource); err != nil {
				s.trace("combat: 兜底脚本 %s 装载失败: %v", bufftrigger.ExtraDamageLua, err)
			}
		}
		var specs []script.FormulaSpec
		var untranslatable []int
		if lua.skills != nil {
			for _, formula := range lua.skills.Formulas() {
				body, err := formula.LuaBody()
				if err != nil {
					// 源表达式超出可转译子集（如括号不配平的脏数据）：该公式
					// 不装载，用到它的击走回退面。
					untranslatable = append(untranslatable, formula.ID)
					continue
				}
				spec := script.FormulaSpec{ID: formula.ID, Body: body}
				for i, param := range formula.Params {
					spec.Params[i] = script.FormulaParam{Source: param.Source, Prop: param.Prop}
				}
				specs = append(specs, spec)
			}
		}
		lua.engine = script.NewEngine(lua.vm, specs)
		installed, skipped := lua.engine.Installed()
		// 属性公式行的求值引擎与结算引擎用同一份 specs（内容不漂移），各在各的
		// Lua 状态里（attrformula.go 只在它上面调 EvalFormula）。
		lua.attrEngine = script.NewEvalEngine(specs, s.trace)
		beats := "无产物"
		if catalog, err := actiondata.Load(); err == nil {
			lua.actions = catalog
			// 命中节拍订正表叠了几行；写坏了是产物照用、订正弃用——在这里留痕。
			if n, overrideErr := catalog.BeatsOverride(); overrideErr != nil {
				beats = fmt.Sprintf("订正表弃用: %v", overrideErr)
			} else {
				beats = fmt.Sprintf("%d 行订正", n)
			}
		}
		s.lua = lua
		s.trace("combat lua: 公式 %d 条（装载期跳过 %d，不可转译 %d 条 %v）脚本根=%q 招式节拍=%t %s",
			installed, skipped, len(untranslatable), untranslatable, root, lua.actions != nil, beats)
	})
	return s.lua
}

// ---- 玩家生存态与面板 ----

// ensureLiveLocked 首次进入战斗时按登录面板口径初始化生存态（调用方持
// combatState.mu）。血上限 = 白板 + 五维系数推导 Add（entergen
// DerivedMaxHP——与 0x0D/0x10 帧同一取值面，书跟 CurNeiGong 匹配）；
// 当前血取存档持久值（CurHP，钳上限；0=未持久化按满值——官方重登恒满
// 血口径的旧档兼容）。
func (s *Server) ensureLiveLocked(st *combatState, pl *Player) {
	if st.live.ready {
		return
	}
	s.initLiveLocked(st, pl)
}

// initLiveLocked 生存态初值按当前面板与存档持久值写（当前血：存档值钳上限，0＝满值；招架
// 取满；buff 列表保留）。登录链在 buff 都挂完之后按它再取一次（enter.go storeLoadEnter）：
// 挂套装 / 特效 buff 之前 withBuffs 已按没有它们的面板建过一次。
func (s *Server) initLiveLocked(st *combatState, pl *Player) {
	// 系数层是属性分量，无装备书也生效（零书=纯系数，书分量缺席）。
	maxHP := int(entergen.DerivedMaxHP(pl.roleState, derefBookOrZero(runningBookOf(&pl.roleState))))
	if maxHP <= 0 {
		maxHP = 1
	}
	hp := maxHP
	if pl.roleState.CurHP > 0 {
		hp = clampInt(pl.roleState.CurHP, 1, maxHP)
	}
	maxSP := int(s.playerPanel(pl)["MaxSP"])
	if maxSP <= 0 {
		maxSP = maxSPBase
	}
	st.live.ready, st.live.hp, st.live.maxHP, st.live.maxSP = true, hp, maxHP, maxSP
	st.live.parry, st.live.logic, st.live.hitHP = int(s.parryValueTotal(pl)), logicNormal, maxHP
	st.live.hpShown, st.live.hitShown = hpRatio(hp, maxHP), hpRatio(maxHP, maxHP)
	// 公共生存值的镜像基线从这一刻起算（peermirror.go：建档帧已带过血蓝比值，之后变了
	// 才推 0x2D）。
	st.live.peerSeen = vitalsBaseline(nil, s.vitalsProps(pl, st))
}

// playerPanel 玩家登录面板的数值属性视图（进场帧同源：换书 / 书升级 / 经脉
// 激活后作废重建；战斗公式与脚本按属性名取值）。
//
// 取数走 entergen.NumericPanel——直接取 0x0D 与人物数据批两帧的属性表，其中
// 面板两位出自属性容器（internal/attrspace，entergen.PanelOf）。此前是「编码
// 这两帧、再按线型解码自己发的帧」：线型漏一个属性就截断后面的全部（登录批
// 的 int64 货币曾让 MaxSP 解不出来、怒气上限回退 50），每次重建还要白编码两
// 帧。现在不再解码（设计书 §一 缺陷 3、§七 M1）；decodePropertyFrame 只留给
// 测试取证。与旧回读逐键相等：panelview_test.go。
func (s *Server) playerPanel(pl *Player) map[string]float64 {
	if pl.panel != nil {
		return pl.panel
	}
	// roleContext 而非 enterContext：ensureLiveLocked 持 combatState.mu 调到这里，
	// 进不了那把锁。面板里的 SP 无人消费（生存值一律读 live），取不到会话怒气无妨。
	// CombatPanel：两帧属性表之上再叠容器快照的全部位——官服没推过、只进快照的
	// 位（爆伤加成、概率加成…）结算时也读得到（M5）。
	pl.panel = entergen.CombatPanel(s.roleContext(pl))
	return pl.panel
}

// decodePropertyFrame 解 0x0D/0x10 属性帧的数值属性（countOffset = 属性数
// 所在偏移：0x0D 为 61，0x10 为 10）。
func decodePropertyFrame(frame []byte, countOffset int) map[string]float64 {
	out := map[string]float64{}
	if len(frame) < countOffset+2 {
		return out
	}
	count := int(binary.LittleEndian.Uint16(frame[countOffset:]))
	offset := countOffset + 2
	for i := 0; i < count && offset+2 <= len(frame); i++ {
		index := int(binary.LittleEndian.Uint16(frame[offset:]))
		offset += 2
		entry, ok := clientdata.PropertyByIndex(index)
		if !ok {
			break
		}
		var value float64
		switch entry.Type {
		case clientdata.WireByte:
			if offset >= len(frame) {
				return out
			}
			value = float64(frame[offset])
			offset++
		case clientdata.WireWord:
			if offset+2 > len(frame) {
				return out
			}
			value = float64(binary.LittleEndian.Uint16(frame[offset:]))
			offset += 2
		case clientdata.WireInt32:
			if offset+4 > len(frame) {
				return out
			}
			value = float64(int32(binary.LittleEndian.Uint32(frame[offset:])))
			offset += 4
		case clientdata.WireInt64:
			// 登录大批的 CapitalType1 是 int64：漏掉这一线型会在它处收尾，
			// 排在其后的 MaxSP 等全解不出来（怒气上限曾因此回退 50）。
			if offset+8 > len(frame) {
				return out
			}
			value = float64(int64(binary.LittleEndian.Uint64(frame[offset:])))
			offset += 8
		case clientdata.WireFloat32:
			if offset+4 > len(frame) {
				return out
			}
			value = float64(math.Float32frombits(binary.LittleEndian.Uint32(frame[offset:])))
			offset += 4
		case clientdata.WireString:
			if offset+4 > len(frame) {
				return out
			}
			offset += 4 + int(binary.LittleEndian.Uint32(frame[offset:]))
		case clientdata.WireWideString:
			if offset+4 > len(frame) {
				return out
			}
			offset += 4 + int(binary.LittleEndian.Uint32(frame[offset:]))
		case clientdata.WireObject:
			offset += 8
		default:
			return out
		}
		if entry.Type != clientdata.WireString && entry.Type != clientdata.WireWideString && entry.Type != clientdata.WireObject {
			out[entry.Name] = value
		}
	}
	return out
}

// ---- NPC 战斗体 ----

// attackable 是否可被攻击（战斗类且模板未标 CantBeAttack）。
func attackable(spawn npcfeed.Spawn) bool {
	return combatClass(spawn.Script) && strings.TrimSpace(spawn.Template["CantBeAttack"]) != "1"
}

// passive 不还手的 NPC（模板 CantAttack=1）：被击不进战斗 AI，脱战也不
// 归位回血（训练木桩）。
func passive(spawn npcfeed.Spawn) bool {
	return strings.TrimSpace(spawn.Template["CantAttack"]) == "1"
}

// fighterFor 取/建场景 NPC 的战斗体（同场景共享；scene = 摆放目录名）。
func (s *Server) fighterFor(scene string, spawn npcfeed.Spawn) *npcFighter {
	catalog := s.sceneNPCCatalog(scene)
	catalog.combatMu.Lock()
	defer catalog.combatMu.Unlock()
	if f := catalog.combat[spawn.ObjectID]; f != nil {
		return f
	}
	if catalog.combat == nil {
		catalog.combat = map[uint32]*npcFighter{}
	}
	s.combatMu.Lock()
	s.nextHandle++
	handle := s.nextHandle
	s.combatMu.Unlock()
	space := newNPCSpace(spawn, &attrspace.EvalContext{Expr: true, Formula: s.attrFormulaEval})
	f := &npcFighter{
		handle: handle, spawn: spawn, scene: catalog.dir, catalog: catalog, logic: logicNormal,
		pos:     [4]float64{float64(spawn.X), float64(spawn.Y), float64(spawn.Z), float64(spawn.Orient)},
		space:   space,
		hurtBy:  map[uint64]bool{},
		hpShown: -1, hitShown: -1, // 掉血帧还没发过（npcHurtAllProps）
	}
	f.hp = f.maxHPLocked()
	catalog.combat[spawn.ObjectID] = f
	s.combatMu.Lock()
	s.fighters[handle] = f
	s.combatMu.Unlock()
	return f
}

// npcCombatMaxHP 血量上限：运行时生成对象的自定义血量（Spawn.MaxHP）>
// 战斗行 MaxLife > 模板层兜底 1。
func npcCombatMaxHP(spawn npcfeed.Spawn) float64 {
	if spawn.MaxHP > 0 {
		return float64(spawn.MaxHP)
	}
	if spawn.Combat != nil {
		if life := spawn.Combat.Int("MaxLife"); life > 0 {
			return float64(life)
		}
	}
	return 1
}

// npcCombatProps 战斗行＋实力包 → 官方属性词汇（经 attrspace 容器聚合）。
func npcCombatProps(spawn npcfeed.Spawn) map[string]float64 {
	return npcSnapshotProps(newNPCSpace(spawn, nil).Snapshot(), spawn)
}

// ---- 帧汇 ----

// frameSink 带可见性的帧收集：私有帧只发本人（audience），公共帧同时
// 广播给同场景看得见任一相关 NPC 的其它玩家。
type frameSink struct {
	s        *Server
	audience *Player
	ident    wireIdent     // audience 的 wire ident
	subjects []*npcFighter // 公共帧的广播主体
	frames   []combatFrame
	// tail 收尾：这个汇下发完之后才做的事（AI 玩家补刀的任务帧要排在本汇的死亡帧
	// 之后出线路——给生成者另起一个汇，挂在这里；见 afterFlush）。
	tail []func()
}

// sinkFor 为玩家建帧汇（audience = 该玩家；广播主体经 subject 追加）。
func (s *Server) sinkFor(pl *Player) *frameSink {
	return &frameSink{s: s, audience: pl, ident: pl.wireIdent().orFixed()}
}

// afterFlush 挂一个收尾：flush 把本汇的帧下发完之后按挂的序调（没帧也会调——
// 收尾自己可能带帧）。
func (k *frameSink) afterFlush(fn func()) {
	k.tail = append(k.tail, fn)
}

func (k *frameSink) add(frame []byte, err error, private bool) {
	if err != nil {
		k.s.trace("combat: 帧编码失败: %v", err)
		return
	}
	k.frames = append(k.frames, combatFrame{data: frame, private: private})
}

// pri / pub 多返回值帧的入汇简写。
func (k *frameSink) pri(frame []byte, err error) { k.add(frame, err, true) }
func (k *frameSink) pub(frame []byte, err error) { k.add(frame, err, false) }

// subject 登记公共帧的广播主体。
func (k *frameSink) subject(f *npcFighter) {
	for _, seen := range k.subjects {
		if seen == f {
			return
		}
	}
	k.subjects = append(k.subjects, f)
}

// priv 本人属性帧。
func (k *frameSink) priv(name string, value entergen.PropertyValue) {
	k.pri(entergen.ObjectPropertyFrame(k.ident.objectID, k.ident.ownerID, 0,
		[]entergen.IndexedProperty{entergen.NamedProperty(name, value)}))
}

// ---- 玩家主体的帧（pvp.go）----

// player 公共帧，主体是玩家 who（受击的人）：本人、who 自己、互见对端都收。
func (k *frameSink) player(who *Player, frame []byte, err error) {
	k.addFor(who, frame, err, false, true, true)
}

// playerPrivate 只给主体 who 自己的帧（受击者的私有属性位）：不进 audience 的线路。
// who 就是 audience 时等同 priv。
func (k *frameSink) playerPrivate(who *Player, frame []byte, err error) {
	k.addFor(who, frame, err, true, true, false)
}

// peerProps 只给对端、主体本人不收的 who 的帧：官服 ~0.4s 后跟上的 0x2D 生存值（who 自己
// 已收过私有帧，不再收这一份；audience 是它的对端，照收）；破架提示 m24 12 给「其余人」的
// 那一份同走这里（pvp.go）。
func (k *frameSink) peerProps(who *Player, frame []byte, err error) {
	k.addFor(who, frame, err, false, false, true)
}

func (k *frameSink) addFor(who *Player, frame []byte, err error, private, toSelf, toPeers bool) {
	if err != nil {
		k.s.trace("combat: 帧编码失败: %v", err)
		return
	}
	k.frames = append(k.frames, combatFrame{data: frame, private: private, who: who, toSelf: toSelf, toPeers: toPeers})
}

// playerProp 玩家主体的公共属性帧（带 who 的对象号：官服给旁人看的 LogicState /
// InParry 就是这样的 0x10）。
func (k *frameSink) playerProp(who *Player, name string, value entergen.PropertyValue) {
	id := who.wireIdent()
	frame, err := entergen.ObjectPropertyFrame(id.objectID, id.ownerID, 0,
		[]entergen.IndexedProperty{entergen.NamedProperty(name, value)})
	k.player(who, frame, err)
}

// playerPriv 玩家主体的私有属性帧（只给 who 自己）。
func (k *frameSink) playerPriv(who *Player, name string, value entergen.PropertyValue) {
	id := who.wireIdent()
	frame, err := entergen.ObjectPropertyFrame(id.objectID, id.ownerID, 0,
		[]entergen.IndexedProperty{entergen.NamedProperty(name, value)})
	k.playerPrivate(who, frame, err)
}

// playerCustom 玩家主体的公共自定义帧。
func (k *frameSink) playerCustom(who *Player, messageID int32, values ...entergen.CustomValue) {
	frame, err := entergen.CustomMessageFrame(messageID, values...)
	k.player(who, frame, err)
}

// playerObject 玩家 who 的对象值（自定义消息里）。
func playerValue(who *Player) entergen.CustomValue {
	id := who.wireIdent()
	return entergen.CustomObject(id.objectID, id.ownerID)
}

// deliver 帧汇的投递：机器人走它的出口（白名单内的自己帧会转给对端；受众已经直收过的
// 公共帧不走到这里，见 flush）；真人直发
// ——不再过本人的镜像，带主体的公共帧由帧汇自己分发给对端，过镜像就是双份。私有帧
// 例外（mirror=true）：受击者的私有帧里夹着公开状态位（倒地清招的 CurSkillTarget /
// CurSkillCanNoLimit、摘 buff 的 CantBeSkillLocked，pvp.go cancelCastOnFall），私有帧
// 不经别的路径到对端，只这一条路能把它们带过去——与攻方自己的收招帧同一口径。
func (k *frameSink) deliver(pl *Player, frame []byte, mirror bool) {
	if pl.bot != nil || mirror {
		k.s.sendToClient(pl, frame)
		return
	}
	k.s.sendToClientRaw(pl, frame)
}

// autoSelectCombatTarget 战斗自动选中目标：仅在玩家被攻击后或主动释放非锁定技打中目标、
// 且玩家当前完全没有选中目标（combat.selected == 0）时自动选中该存活目标并同步 LastObject +
// AutoSelectObject 双 0x10 属性帧；已有任何选中目标（存活怪 / 待拾取尸体 / 功能 NPC）时
// 绝不切换选中。调用方不得持有 pl.combat.mu 或 f.mu。
func (s *Server) autoSelectCombatTarget(pl *Player, f *npcFighter, sink *frameSink) {
	if pl == nil || f == nil || sink == nil || f.isDead() {
		return
	}
	key := uint64(f.spawn.ObjectID) | uint64(f.spawn.OwnerID)<<32
	if key == 0 {
		return
	}
	pl.npcMu.Lock()
	scene := pl.npcScene
	pl.npcMu.Unlock()
	if scene == "" || scene != f.scene {
		return
	}
	st := &pl.combat
	st.mu.Lock()
	if st.selected != 0 {
		st.mu.Unlock()
		return
	}
	st.selected = key
	st.mu.Unlock()
	obj := entergen.ObjectValue(f.spawn.ObjectID, f.spawn.OwnerID)
	sink.priv("LastObject", obj)
	sink.priv("AutoSelectObject", obj)
}

// custom 本人自定义帧。
func (k *frameSink) custom(messageID int32, values ...entergen.CustomValue) {
	k.pri(entergen.CustomMessageFrame(messageID, values...))
}

// npcProp 相关 NPC 的属性帧（公共）。
func (k *frameSink) npcProp(f *npcFighter, name string, value entergen.PropertyValue) {
	k.pub(entergen.ObjectPropertyFrame(f.spawn.ObjectID, f.spawn.OwnerID, 0,
		[]entergen.IndexedProperty{entergen.NamedProperty(name, value)}))
}

// killNpcLocked 把 NPC 战斗体切进死亡态并作废在途起手 / 受控位移 / 追击标志。
// 调用方持 f.mu；返回死亡前是否处于移动、巡逻或受控状态（需清 State=""）以及
// 是否正在施法（需清 CurSkillID="" / CurSkillTarget=0）。
func killNpcLocked(f *npcFighter, now time.Time) (clearState, wasCasting bool) {
	clearState = f.moving || f.spawn.Schedule != nil || f.ctrlState != ""
	wasCasting = f.cast != nil
	f.dead, f.deathAt = true, now
	f.cast, f.moving, f.target, f.wakeDue = nil, false, 0, false
	f.ctrlState = ""
	f.castSeq++
	f.knockSeq++
	f.deathSeq++
	return clearState, wasCasting
}

// npcDeathClearFrames 死亡前清理在途状态/施法属性（官服女号包 #10280：硬直中
// 致死先清 State="" 再 m24 29；起手中致死清 CurSkillID="" / CurSkillTarget=0）。
func (k *frameSink) npcDeathClearFrames(f *npcFighter, clearState, wasCasting bool) {
	if clearState {
		k.npcProp(f, "State", entergen.StringValue(""))
	}
	if wasCasting {
		k.npcProp(f, "CurSkillID", entergen.StringValue(""))
		k.npcProp(f, "CurSkillTarget", entergen.ObjectValue(0, 0))
	}
}

// npcDeathAllProps 击杀后经 0x2D 同步死亡与归零属性（官服女号包 #3162 / 挑战包
// #1134：HPRatio=0、HitHPRatio=0、Dead=1、LastObject=0）。客户端由 Dead=1 触发
// on_dead → Fight::DeadChange → 切 STATE_DEAD 播 diedown / diedownloop。
func (k *frameSink) npcDeathAllProps(killed []*npcFighter) {
	if len(killed) == 0 {
		return
	}
	entries := make([]entergen.AllPropEntry, 0, len(killed))
	for _, f := range killed {
		if f == nil {
			continue
		}
		k.subject(f)
		props := []entergen.IndexedProperty{
			entergen.NamedProperty("HPRatio", entergen.Int32Value(0)),
			entergen.NamedProperty("HitHPRatio", entergen.Int32Value(0)),
			entergen.NamedProperty("Dead", entergen.ByteValue(1)),
			entergen.NamedProperty("LastObject", entergen.ObjectValue(0, 0)),
		}
		f.mu.Lock()
		lootBox := f.loot
		f.mu.Unlock()
		if lootBox != nil && lootBox.itemCount() > 0 {
			props = append(props,
				entergen.NamedProperty("PickMember", entergen.WideValue(lootBox.pickMemberString())),
				entergen.NamedProperty("CanPick", entergen.ByteValue(1)),
			)
		}
		entries = append(entries, entergen.AllPropEntry{
			ObjectID: f.spawn.ObjectID,
			OwnerID:  f.spawn.OwnerID,
			Props:    props,
		})
	}
	if len(entries) == 0 {
		return
	}
	k.pub(entergen.ServerAllPropFrame(entries))
}

// noteHurtLocked NPC 挨了非致死的一击（dealt＝实际掉血）之后的淤血线：每击下移实际掉血的
// 一半、不低于当前血；线还没建过（0）取挨打前的血。对打引擎自己记的那条线（npcduel.go
// npcDuel.bruise）比这条高就接上去——同一个 NPC 只有一条淤血线。调用方持 f.mu。
func (f *npcFighter) noteHurtLocked(dealt int) {
	if f.duel != nil && f.duel.bruise > f.bruise {
		f.bruise = f.duel.bruise
	}
	if f.bruise <= 0 {
		f.bruise = float64(f.hp + dealt)
	}
	f.bruise = max(f.bruise-float64(dealt)/2, float64(f.hp))
}

// hpRatioOf 血量比值（0–100，向下取整）：淤血线带半点（单数伤害的一半），按浮点算再截断；
// 先把线截成整数会低一格。
func hpRatioOf(hp float64, maxHP int) int32 {
	if maxHP <= 0 {
		return 0
	}
	return int32(hp * 100 / float64(maxHP))
}

// npcHurtAllProps 非致死命中后经 0x2D 同步血量与淤血线（官服完整引导-女：1343 第三只
// 护院 46 血挨 16 / 8 / 8 / 8，m205 之后依次 HPRatio 65 / 47 / 30 / 13、HitHPRatio
// 82 / 73 / 65 / 56；1341 打手 46 血每击 8：82 / 65 / 47，淤血线 91 / 82 / 73）。比值与上次下发的
// 相同的不重发；已死亡的跳过（死亡帧另走 npcDeathAllProps）。回血（combatdamage.go 的治疗）
// 也走这里把血条带回去；满血又没发过掉血帧的不发（没掉过血就被治疗）。
func (k *frameSink) npcHurtAllProps(struck []*npcFighter) {
	if len(struck) == 0 {
		return
	}
	var entries []entergen.AllPropEntry
	for _, f := range struck {
		if f == nil {
			continue
		}
		f.mu.Lock()
		if f.dead {
			f.mu.Unlock()
			continue
		}
		maxHP := f.maxHPLocked()
		ratio, hit := hpRatioOf(float64(f.hp), maxHP), hpRatioOf(f.bruise, maxHP)
		hit = max(hit, ratio) // 淤血线不低于当前血
		if ratio == 100 && hit == 100 && f.hpShown < 0 {
			f.mu.Unlock()
			continue // 满血、也没发过掉血帧：客户端只知道物化帧里的满血，不用发
		}
		changed := ratio != f.hpShown || hit != f.hitShown
		if changed {
			f.hpShown, f.hitShown = ratio, hit
		}
		f.mu.Unlock()
		if !changed {
			continue
		}
		k.subject(f)
		entries = append(entries, entergen.AllPropEntry{
			ObjectID: f.spawn.ObjectID,
			OwnerID:  f.spawn.OwnerID,
			Props: []entergen.IndexedProperty{
				entergen.NamedProperty("HPRatio", entergen.Int32Value(ratio)),
				entergen.NamedProperty("HitHPRatio", entergen.Int32Value(hit)),
			},
		})
	}
	if len(entries) == 0 {
		return
	}
	k.pub(entergen.ServerAllPropFrame(entries))
}

// engageFrames 玩家与 NPC 的交手帧：首次交手 = NPC 进战斗态 → 关系行加行 →
// 玩家进战斗态 → 发现目标（抓包 215.577）；否则只刷新关系行。行号与各项
// 标志由调用方在 combatState.mu 内定好。
func (k *frameSink) engageFrames(f *npcFighter, first, entered, added bool, row int, key uint64, now time.Time) {
	if first {
		k.npcProp(f, "LogicState", entergen.ByteValue(logicFighting))
	}
	if added {
		k.relationAdd(uint16(row), key, now)
	} else {
		k.relationTouch(uint16(row), now)
	}
	if entered {
		k.priv("LogicState", entergen.ByteValue(logicFighting))
	}
	if first {
		k.pubCustom(24, k.npcValue(f), entergen.CustomInt(37), entergen.CustomString("npc_foundplayer"))
	}
}

// engageBroadcast 锁定技受理簇里要广播给旁人的公共帧：NPC 进战斗态那一帧。
type engageBroadcast struct {
	npc    *npcFighter
	frames [][]byte
}

// lockEngageLocked 锁定技受理即交手。官服锁定技的首次交手三件套不在首击，而在
// 受理簇里（技能包 157.836：m284 → NPC.LogicState=1 → 关系行加行 →
// LogicState=1 → [其余目标：NPC.LogicState=1 → 关系行加行]；暂存冲锋在落地
// 释放簇的 m26 之后，技能4 包 20.538），首击只刷新关系行，也没有 m24 37。
// 已在同该目标交手中的不重发（技能包 166.866）、也不动它：只在把对手从非战斗态
// 拉进来的那一次登记「还手决策留到首击」（npcFighter.wakeDue）与它的交手时刻——
// 已在战斗里的对手（重复受理、或在追打别人）的首次命中不算首次交手，不重排
// 还手决策、「只发首次」的受击帧也不发（技能包 166.910 再放锁定技：首击 FP →
// SP → 关系行刷新 → m24 17）。帧按上述次序追加进 b，返回值给调用方在锁外
// 广播（broadcastEngagement）。调用方持 combatState.mu；没有可交手的存活目标时
// 不动状态、返回 nil。
func (s *Server) lockEngageLocked(pl *Player, st *combatState, b *frameBuilder, targets []*npcFighter, now time.Time) []engageBroadcast {
	if len(targets) == 0 {
		return nil
	}
	ident, key := b.playerIdent(), persistKey(pl.Conn1, pl.Conn2)
	var broadcast []engageBroadcast
	var engaged int
	for _, f := range targets {
		f.mu.Lock()
		if f.dead {
			f.mu.Unlock()
			continue
		}
		if f.logic != logicFighting {
			frame, err := entergen.ObjectPropertyFrame(f.spawn.ObjectID, f.spawn.OwnerID, 0,
				[]entergen.IndexedProperty{entergen.NamedProperty("LogicState", entergen.ByteValue(logicFighting))})
			b.add(frame, err)
			if err == nil {
				broadcast = append(broadcast, engageBroadcast{npc: f, frames: [][]byte{frame}})
			}
			f.logic = logicFighting
			if !f.heldLocked() {
				f.target = key // 延时指令在身的只进战斗态，不把玩家当对手（npcduel.go npcHoldOrder）
			}
			f.fightAt, f.wakeDue = now, true
		}
		f.mu.Unlock()
		if engaged == 0 {
			s.ensureLiveLocked(st, pl)
		}
		target := uint64(f.spawn.ObjectID) | uint64(f.spawn.OwnerID)<<32
		if relationIndex(st.live.relations, target) < 0 {
			frame, err := relationAddFrame(ident, uint16(len(st.live.relations)), target, now)
			b.add(frame, err)
			st.live.relations = append(st.live.relations, fightRelation{target: target, at: now})
		}
		if noteFightLocked(st, now) {
			frame, err := entergen.ObjectPropertyFrame(ident.objectID, ident.ownerID, 0,
				[]entergen.IndexedProperty{entergen.NamedProperty("LogicState", entergen.ByteValue(logicFighting))})
			b.add(frame, err)
		}
		engaged++
	}
	if engaged == 0 {
		return nil
	}
	s.armCalmLocked(st, pl, now)
	return broadcast
}

// broadcastEngagement 锁定技受理簇发给本人之后，把其中 NPC 进战斗态的公共帧
// 广播给同场景看得见该 NPC 的其它玩家。
func (s *Server) broadcastEngagement(skip *Player, broadcast []engageBroadcast) {
	for _, item := range broadcast {
		s.broadcastNPC(skip, item.npc, item.frames)
	}
}

// pubCustom 公共自定义帧。
func (k *frameSink) pubCustom(messageID int32, values ...entergen.CustomValue) {
	k.pub(entergen.CustomMessageFrame(messageID, values...))
}

// npcValue / playerObject 自定义消息里的对象值。
func (k *frameSink) npcValue(f *npcFighter) entergen.CustomValue {
	return entergen.CustomObject(f.spawn.ObjectID, f.spawn.OwnerID)
}

func (k *frameSink) playerObject() entergen.CustomValue {
	return entergen.CustomObject(k.ident.objectID, k.ident.ownerID)
}

// relationAddFrame / relationTouchFrame fight_relation_rec 加行 / 刷新行的帧
// （官服方言：加行 = 0x11 整行，刷新 = 0x13 只写第 2 列）。
func relationAddFrame(ident wireIdent, row uint16, target uint64, now time.Time) ([]byte, error) {
	record := clientdata.MustRecordIndexByName("fight_relation_rec")
	return entergen.RecordAddRowFrame(ident.objectID, ident.ownerID, record, row, []entergen.RecordCell{
		entergen.RecordInt64(int64(target)), entergen.RecordInt(uint32(fightRelationWord(now))),
	})
}

func relationTouchFrame(ident wireIdent, row uint16, now time.Time) ([]byte, error) {
	record := clientdata.MustRecordIndexByName("fight_relation_rec")
	return entergen.RecordGridFrame(ident.objectID, ident.ownerID, record, row,
		entergen.GridWord(1, fightRelationWord(now)))
}

func (k *frameSink) relationAdd(row uint16, target uint64, now time.Time) {
	k.pri(relationAddFrame(k.ident, row, target, now))
}

func (k *frameSink) relationTouch(row uint16, now time.Time) {
	k.pri(relationTouchFrame(k.ident, row, now))
}

// relationDel 删行帧（0x12）。
func (k *frameSink) relationDel(row uint16) {
	record := clientdata.MustRecordIndexByName("fight_relation_rec")
	k.add(entergen.RecordDelRowFrame(k.ident.objectID, k.ident.ownerID, record, row), nil, true)
}

// fightRelationWord fight_relation_rec 第 2 列取值。
func fightRelationWord(now time.Time) uint16 {
	return uint16(int64(now.UnixMilli()+fightRelationLeadMS) & 0xFFFF)
}

// flush 依序下发。没有主体（who 为空）的帧是老口径：本人收全部（私有帧只发本人），公共帧
// 另随 NPC 主体广播。带玩家主体的帧（pvp.go）由帧汇自己分发：
//
//	主体是本人     只收 toSelf 的（本人的私有帧；peerProps 的 0x2D 不给本人——本人收过
//	               私有帧）；
//	主体是别人     公共帧发本人（受击者的 m24 17 / m18），私有帧不发本人、只到主体；
//	主体本人       收 toSelf 的（它才是受击者；私有帧走 deliver 的镜像）；
//	互见对端       收 toPeers 的（跳过 audience），机器人主体不转（出口 botmirror.go 自己会转）。
//
// 本人那一份走 sendToClient：它自己的 m19 / m20 / m205、公开状态位由那里的镜像转给对端，
// 这些帧就不再随 NPC 的可见性广播（同一批人，否则双份）。
func (k *frameSink) flush() {
	if len(k.frames) == 0 && len(k.tail) == 0 {
		return
	}
	mirror := k.audience != nil && k.s.selfMirrorOn(k.audience)
	var public [][]byte
	for _, frame := range k.frames {
		if frame.who != nil && frame.noMirror && frame.who.bot != nil {
			// 主体是机器人（AI 玩家）且调用方标了不走它的出口（control.go victimFrame）：
			// 受众直收，其余对端直接发（经出口会把这一帧再转给受众一遍）。
			if !frame.private && k.audience != nil && k.audience != frame.who {
				k.s.sendToClient(k.audience, frame.data)
			}
			if frame.toSelf {
				k.s.presenceSendExcept(frame.who, frame.data, k.audience)
			}
			continue
		}
		if frame.who == nil {
			// 老口径：本人收全部（私有帧也只到本人）。
			if k.audience != nil {
				k.s.sendToClient(k.audience, frame.data)
			}
			if frame.private || (mirror && mirrorSelfFrame(k.audience, frame.data)) {
				continue
			}
			public = append(public, frame.data)
			continue
		}
		if frame.who == k.audience {
			if frame.toSelf && k.audience != nil {
				k.s.sendToClient(k.audience, frame.data)
				if mirror && mirrorSelfFrame(k.audience, frame.data) {
					// 主体是本人的公共状态位：sendToClient 的本人镜像已转给对端，下面不再发一遍
					//（只给对端的帧——0x2D 生存值——不经镜像，照走下面）。
					continue
				}
			}
		} else {
			if !frame.private && k.audience != nil {
				k.s.sendToClient(k.audience, frame.data)
			}
			if frame.toSelf {
				if frame.who.bot != nil && !frame.private && k.audience != nil && botMirrorForwards(frame.who, frame.data) {
					// 主体是机器人（AI 玩家）、受众刚直收了这一帧：出口会转的那些（白名单内、关于它
					// 自己的）只发给其余对端——经出口会把同一帧再转给受众一遍（命中帧双份）。
					k.s.presenceSendExcept(frame.who, frame.data, k.audience)
				} else {
					k.deliver(frame.who, frame.data, frame.private)
				}
			}
		}
		if frame.toPeers && frame.who.bot == nil {
			for _, other := range k.s.peersOf(frame.who) {
				if other != k.audience && other.State == PlOnline {
					k.deliver(other, frame.data, false)
				}
			}
		}
	}
	for _, f := range k.subjects {
		if f != nil {
			k.s.broadcastNPC(k.audience, f, public)
		}
	}
	k.frames = nil
	tail := k.tail
	k.tail = nil
	for _, fn := range tail {
		fn()
	}
}

// peersOf 看得到 pl 的玩家（互见对端的快照）。
func (s *Server) peersOf(pl *Player) []*Player {
	presenceMu.Lock()
	peers := make([]*Player, 0, len(pl.presence.peers))
	for _, other := range pl.presence.peers {
		peers = append(peers, other)
	}
	presenceMu.Unlock()
	return peers
}

// broadcastNPC 把 NPC 相关帧广播给同场景其它看得见该 NPC 的玩家。
func (s *Server) broadcastNPC(skip *Player, npc *npcFighter, frames [][]byte) {
	if npc == nil || len(frames) == 0 {
		return
	}
	for _, pl := range s.players.Snapshot() {
		if pl == skip || pl.State != PlOnline {
			continue
		}
		pl.npcMu.Lock()
		sameScene, visible := pl.npcScene == npc.scene, pl.npcVisible == nil || pl.npcVisible[npc.spawn.ObjectID]
		pl.npcMu.Unlock()
		if !sameScene || !visible {
			continue
		}
		for _, frame := range frames {
			s.sendToClient(pl, frame)
		}
	}
}

// ---- 战斗活动与脱战 ----

// noteFightLocked 记一次战斗活动并刷新脱战计时；返回是否刚进入战斗态
// （LogicState 帧由调用方按帧序入汇）。调用方持 combatState.mu。
func noteFightLocked(st *combatState, now time.Time) (entered bool) {
	if st.live.fightAt.IsZero() {
		entered = true
	}
	st.live.fightAt = now
	if st.live.logic != logicFighting {
		st.live.logic = logicFighting
		entered = true
	}
	return entered
}

// parryRegen 招架耐力回复：进入过战斗且未在招架中，每秒 +1 至上限，变化
// 即推 ParryRatio/ParryValue（抓包 226.834 → 232.883：67 → 72）。
func (s *Server) parryRegen(pl *Player) [][]byte {
	st := &pl.combat
	st.mu.Lock()
	defer st.mu.Unlock()
	if !st.live.ready {
		return nil
	}
	pl.parryMu.Lock()
	parrying := pl.parrying
	pl.parryMu.Unlock()
	maxParry := int(s.parryValueTotal(pl))
	if parrying || st.live.parry >= maxParry {
		return nil
	}
	st.live.parry++
	b := newFrameBuilder(pl)
	b.prop("ParryRatio", entergen.Int32Value(hpRatio(st.live.parry, maxParry)))
	b.prop("ParryValue", entergen.Int32Value(int32(st.live.parry)))
	return b.frames
}

// playerCalm 脱战检查（由 armCalmLocked 排在最后一次战斗活动 playerLeaveFight
// 之后）。官服口径（技能 / 技能1 / 挑战包的击杀段，技能1 包 641.855 的非击杀段）：
//
//	对手都不在了  活动停满 playerLeaveFight → 警戒态，战意 / 怒气清零；
//	对手还在     玩家保持战斗态；活动停满 playerCalmDelay → 关系行全删，
//	             再过 npcCalmDelay → 对手归位与玩家进警戒态同一刻；删行时已
//	             没有还在追打本人的对手 → 不等这 2s，同刻进警戒态；
//	警戒态       常驻，不自动回常态（收刀走 Z：warning.go；翻找掉落箱关箱、
//	             离场 / 重新进场也回常态：loot.go sendLootCloseProps、
//	             endFightSession）。
//
// calmAt 记本条计时最近排到的那一拍（活动后 3s / 等关系行超时的 5s / 删行后的
// 7s），同一条计时的重复到点靠它去重。击杀后 3.0s 进警戒态的那批之外，官服
// 还有 4.0s 的一小批（击杀后招式还在收尾），帧里看不到续计时的锚，未建模。
//
// 玩家对手（pvp.go）：关系行的超时是 10s 而不是 5s（官服队伍.pcapng 10.04s / 9.96s
// 删行、12.0～13.1s 进警戒态），删行后照例再等 npcCalmDelay；在场的玩家当作还在打
// 的对手（calmDelayLocked / relationIsPlayer）。
func (s *Server) playerCalm(pl *Player) {
	st := &pl.combat
	st.mu.Lock()
	if !st.live.ready || st.live.fightAt.IsZero() {
		st.calmAt = time.Time{}
		st.mu.Unlock()
		return
	}
	fightAt := st.live.fightAt
	delay := s.calmDelayLocked(pl, st)
	idle := combatNow().Sub(fightAt)
	if idle < playerLeaveFight || st.calmAt.Equal(fightAt.Add(delay+npcCalmDelay)) {
		// 更晚的活动已另排检查（calmAt 记的是那一次），或关系行已删、归位那一拍
		// 已排（relationCalm 收尾）——本次作废。
		st.mu.Unlock()
		return
	}
	b := newFrameBuilder(pl)
	// 活动停满关系行超时 → 关系行全删；否则只清对手已死（别人击杀）的行——玩家
	// 对手的行等到超时（不在场的玩家对手视同已走）。发现关系（只有发现、还没
	// 交手）例外：对手还在战斗态就不回收——官服 1341 那场打手发现玩家后 12.6 秒
	// 没交手，关系行一直在（npcduel.go npcFoundPlayer）。
	dropped := dropRelationsLocked(pl, st, b, func(row fightRelation) bool {
		if idle >= delay {
			return !s.npcFoundHeld(row)
		}
		if s.relationIsPlayer(pl, row.target) {
			return false
		}
		f := s.npcByKey(row.target)
		return f == nil || f.isDead()
	})
	if len(st.live.relations) > 0 {
		// 对手还在（含只剩发现关系）：保持战斗态。没到关系行超时的排到名义时刻再
		// 查（检查晚到不顺延）；只剩发现关系的不排计时——它们由对手脱战 / 死亡
		// 回收（npcFoundReleased / npcFoundTick）。
		if idle < delay {
			if at := fightAt.Add(delay); !st.calmAt.Equal(at) {
				st.calmAt, st.live.calmDelay = at, delay
				s.after(at.Sub(combatNow()), func() { s.playerCalm(pl) })
			}
		}
		st.mu.Unlock()
		s.sendFrames(pl, b.frames)
		return
	}
	if idle >= delay && len(dropped) > 0 {
		// 删行后 npcCalmDelay：还在追打本人的对手归位、玩家同刻进警戒态
		// （relationCalm）。没有这样的对手（已自行脱战、或转去追打别人）就没有
		// 要等的归位，删行同刻进警戒态。
		targets := make([]uint64, 0, len(dropped))
		for _, row := range dropped {
			if s.relationIsPlayer(pl, row.target) {
				targets = append(targets, row.target)
				continue
			}
			if f := s.npcByKey(row.target); f != nil && f.fights(persistKey(pl.Conn1, pl.Conn2)) {
				targets = append(targets, row.target)
			}
		}
		if len(targets) > 0 {
			st.calmAt, st.live.calmDelay = fightAt.Add(delay+npcCalmDelay), delay
			// 排到名义时刻（不是「此刻 + 2s」）：检查晚到时归位拍不跟着顺延。
			s.after(st.calmAt.Sub(combatNow()), func() { s.relationCalm(pl, targets) })
			st.mu.Unlock()
			s.sendFrames(pl, b.frames)
			return
		}
	}
	warnLocked(pl, st, b)
	st.mu.Unlock()
	s.warnPlayer(pl, b)
}

// calmDelayLocked 这场战斗关系行的超时时长：有在场玩家对手 10s（pvp.go
// playerPvPCalmDelay），只有 NPC 对手 playerCalmDelay。调用方持 combatState.mu。
func (s *Server) calmDelayLocked(pl *Player, st *combatState) time.Duration {
	for _, row := range st.live.relations {
		if s.relationIsPlayer(pl, row.target) {
			return playerPvPCalmDelay
		}
	}
	return playerCalmDelay
}

// relationIsPlayer 关系行的对手是不是在场的玩家（pvp.go）。
func (s *Server) relationIsPlayer(pl *Player, target uint64) bool {
	return s.playerTargetByKey(pl, target) != nil
}

// warnPlayer 脱战 → 警戒态的帧下发，并摘掉 EndFightClear 的 buff（进警戒态＝
// 脱战；buff_static 标志表驱动，设计书 §2.8；buffpanel.go）。
func (s *Server) warnPlayer(pl *Player, b *frameBuilder) {
	s.sendFrames(pl, b.frames)
	s.detachPlayerBuffsWhere(pl, func(buff combatBuff) bool { return buff.endFightClear })
	// 战意 / 怒归零、掉架之后变了的那几项给对端（0x2D；peermirror.go）。
	s.vitalsMirror(pl, nil)
}

// endFightSession 这场战斗到此为止、不发脱战帧——本人离场（切图 / 下线）或
// 重新进场（enter.go storeLoadEnter）：进场帧写的就是 LogicState=0、切图后客户端
// 的玩家对象随场景重建，服务端若还留在警戒态，此后常态出招就不补拔刀帧
// （warning.go）；战斗中的战意 / 怒气清零（原由 3s 后的脱战帧清，同归）、脱战
// 计时与关系行一并清掉。没在战斗里时战意 / 怒气原样带过去（重入簇带会话怒气，
// gmdebug_test）。在途的脱战定时器到点见 fightAt 已清即空转。
func (s *Server) endFightSession(pl *Player, reason string) {
	st := &pl.combat
	st.mu.Lock()
	inFight := !st.live.fightAt.IsZero() || st.live.logic == logicFighting || st.live.logic == logicWarning
	if st.live.logic == logicFighting || st.live.logic == logicWarning {
		st.live.logic = logicNormal
	}
	if !st.live.fightAt.IsZero() {
		st.live.fp, st.live.sp = 0, 0
	}
	st.live.fightAt, st.calmAt = time.Time{}, time.Time{}
	st.live.relations = nil
	// 在途的冲锋一并作废（不发帧）：切图 / 重进后客户端对象重建，落地兜底不能再对旧目标释放。
	if stage := st.staged; stage != nil {
		stopStageTimers(stage)
		dropRushSyncLocked(st)
		st.staged, st.curSkill, st.locked, st.rushDash, st.castAir = nil, "", false, false, false
	}
	st.mu.Unlock()
	if inFight {
		s.releasePendingEngagements(pl)
		s.trace("combat: %s 战斗会话收束（%s）", pl.Name, reason)
	}
}

// releasePendingEngagements 锁定技受理时被拉进战斗态、首击还没来的对手
// （npcFighter.wakeDue）脱战：它们的还手决策留到首击、没有决策循环，平时由
// 本人的脱战链到点收尾（relationCalm）；链被 endFightSession 收掉之后没人替
// 它们归位，会一直挂在战斗态。
func (s *Server) releasePendingEngagements(pl *Player) {
	key := persistKey(pl.Conn1, pl.Conn2)
	for _, f := range s.allFighters() {
		f.mu.Lock()
		pending := !f.dead && f.wakeDue && f.target == key
		f.mu.Unlock()
		if pending {
			s.npcCalm(f, "fight session ended")
		}
	}
}

// relationCalm 关系行超时删除后的 npcCalmDelay：还在追打本人、且这段时间没有
// 新交手的对手脱战归位；本人没有更新的战斗活动（calmAt 仍是删行时记的那一拍）、
// 对手也不在了 → 同刻进警戒态（技能1 包：641.855 删行 → 643.910
// NPC.LogicState=0 → LogicState=2）。更晚的活动另排了检查，这里不动（它的检查
// 若恰与本拍同刻，补跑一次）。
func (s *Server) relationCalm(pl *Player, targets []uint64) {
	key := persistKey(pl.Conn1, pl.Conn2)
	for _, target := range targets {
		if f := s.npcByKey(target); f != nil {
			s.npcCalmFor(f, key)
		}
	}
	st := &pl.combat
	st.mu.Lock()
	delay := st.live.calmDelay
	if delay <= 0 {
		delay = playerCalmDelay
	}
	pending := st.live.ready && !st.live.fightAt.IsZero() &&
		st.calmAt.Equal(st.live.fightAt.Add(delay+npcCalmDelay)) && len(st.live.relations) == 0
	if !pending {
		st.mu.Unlock()
		s.playerCalm(pl) // 更晚的活动：它的检查若恰与本拍同刻（armCalmLocked 去重），由这里补跑
		return
	}
	b := newFrameBuilder(pl)
	warnLocked(pl, st, b)
	st.mu.Unlock()
	s.warnPlayer(pl, b)
}

// warnLocked 脱战 → 警戒态：LogicState=2 在前、战意 / 怒气归零在后（官服两帧
// 各自晚于 LogicState=2，间隔无规律，这里同簇发）；翻找尸体掉落箱时只改状态不发帧
// (客户端停在翻找态 104)。礼盒开出来的箱（itemboxopen.go）不进翻找态，照发。
// 调用方持 combatState.mu。
func warnLocked(pl *Player, st *combatState, b *frameBuilder) {
	st.live.logic = logicWarning
	st.live.fightAt, st.calmAt = time.Time{}, time.Time{}
	if pl.openLoot == nil || pl.openLoot.item != nil {
		b.prop("LogicState", entergen.ByteValue(logicWarning))
	}
	if st.live.fp > 0 {
		b.prop("FP", entergen.Int32Value(0))
	}
	if st.live.sp > 0 {
		b.prop("SP", entergen.Int32Value(0))
	}
	st.live.fp, st.live.sp = 0, 0
}

// dropRelationsLocked 删 fight_relation_rec 的行：0x12 倒序发（每删一行余行
// 前移），返回被删的行。调用方持 combatState.mu。
func dropRelationsLocked(pl *Player, st *combatState, b *frameBuilder, drop func(fightRelation) bool) []fightRelation {
	record := clientdata.MustRecordIndexByName("fight_relation_rec")
	ident := pl.wireIdent().orFixed()
	var dropped []fightRelation
	for i := len(st.live.relations) - 1; i >= 0; i-- {
		if !drop(st.live.relations[i]) {
			continue
		}
		b.frames = append(b.frames, entergen.RecordDelRowFrame(ident.objectID, ident.ownerID, record, uint16(i)))
		dropped = append(dropped, st.live.relations[i])
		st.live.relations = append(st.live.relations[:i], st.live.relations[i+1:]...)
	}
	return dropped
}

// npcByKey fight_relation_rec 行里的对手（对象键 → 战斗体）。
func (s *Server) npcByKey(key uint64) *npcFighter {
	objID, owner := uint32(key), uint32(key>>32)
	s.combatMu.Lock()
	defer s.combatMu.Unlock()
	for _, f := range s.fighters {
		if f.spawn.ObjectID == objID && f.spawn.OwnerID == owner {
			return f
		}
	}
	return nil
}
