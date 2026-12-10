package fssoloworld

// clonescene.go 副本（禁地 CloneScene）实例维——M1：场景键、实例目录、
// 生命周期与存档锚点（设计书 docs/combat/副本系统模型设计书.md §6.2/§6.5）。
// 揭示引擎与关推进在 M3 接（cloneProgress 字段预留）。
//
// 场景键：世界场景＝摆放目录名（现状不变，实例号 0）；副本实例＝
// 「目录名#实例号」（clone003#7）。pl.npcScene / presence 分组 /
// dynamicObject.scene / fighterFor 的目录键全部用场景键——实例目录是原型
// npcCatalog 的浅拷贝（spawns 复制切片、ident/owners/combat/dead 自有），
// 互见、战斗体、死亡集天然按实例隔离，41 处 npcScene 比较不用改。
//
// 存档锚点：进本期间 roleState.Scene/Resource/Position 照常反映副本场景
// （运行期读它的地方不用改），sendRoleSave 落库时换成锚点（进本前位置，
// §6.4）；重登不回副本。断线销毁实例不回跳。

import (
	"fmt"
	"net"
	"strconv"
	"strings"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/clonedata"
	"github.com/lizhanyin/9yin-server-go/internal/npcfeed"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

// cloneAnchor 进本前位置（存档锚点；§6.4 落库替换用）。
type cloneAnchor struct {
	scene    string     // roleState.Scene 形态（ini\scene\<dir>）
	resource string     // 摆放目录名
	position [4]float64 // 落位（x, y, z, 朝向）
}

// cloneInstance 一份副本实例（字段名照官方框架 schema struct\scene\
// clone_scene.xml 取，方便以后接 Lua 面）。单人一期：成员只有本人
// （CloneOwnerType=1 个人）。推进态内嵌 cloneProgressState（cloneprogress.go）。
type cloneInstance struct {
	cloneProgressState
	no           int    // 实例号（场景键 '#' 后的数字）
	key          string // 场景键 clone003#7
	dir          string // 原型摆放目录名 clone003
	config       string // ini\scene\clone003（roleState.Scene 用）
	resource     string // clone003（roleState.Resource 用）
	level        int    // 难度 1..4（CloneDifficulty=level-1）
	owner        uint64 // 归属玩家连接键（persistKey）
	enterAt      time.Time
	colStartedAt time.Time // 当前关开始时刻（col_award 按本关用时落区间；进本／每次关推进重置）
	timerRow     bool      // 倒计时行 0 已推（进场簇单推；cloneentry.go）
	deadline     time.Time // 倒计时截止（enterAt＋Timer 秒）
	anchor       cloneAnchor
	members      map[uint64]*Player

	// ---- 三张表与心跳（cloneforms.go；事件循环串行访问） ----
	useTime   int64           // 0x0F CloneUseTime 累进秒（120、240…）
	useTimer  *time.Timer     // 心跳定时器（实例销毁撤）
	prepRows  []npcfeed.Spawn // 365 预显示挡板（Block* 摆放，行序；开闸删首行）
	countRows []cloneCountRow // 363 计数行（行号＝追加序）
	stageRow  bool            // 362 行 1 阶段计时在场
}

// sceneKeyParts 场景键 → (目录名, 实例号)；无 '#' 或尾段非正整数＝世界场景
// （实例号 0）。
func sceneKeyParts(key string) (string, int) {
	if i := strings.LastIndexByte(key, '#'); i > 0 {
		if n, err := strconv.Atoi(key[i+1:]); err == nil && n > 0 {
			return key[:i], n
		}
	}
	return key, 0
}

// sceneKeyOf 目录名 + 实例号 → 场景键（实例号 ≤0＝目录名本身）。
func sceneKeyOf(dir string, no int) string {
	if no <= 0 {
		return dir
	}
	return dir + "#" + strconv.Itoa(no)
}

// playerCloneInstance 玩家当前所在的副本实例（nil＝世界场景）。只在事件
// 循环上读写（cloneEnter/Leave/断线清理同线程），不加锁。
func (pl *Player) playerCloneInstance() *cloneInstance { return pl.cloneInst }

// playerSceneKey 玩家此刻的场景键（sceneNPCEnter / allocSceneIdent 的取键
// 口）：目录照 resolveSceneDir(roleState.Scene, scene) 解析（scene 参数
// 优先于 roleState.Resource——无 roleState 的会话全靠它），玩家挂着实例
// 且正进的就是该实例的资源时拼实例号。
func (s *Server) playerSceneKey(pl *Player, scene string) string {
	return playerSceneKeyIn(s.resolveSceneDir(pl.roleState.Scene, scene), pl, scene)
}

// playerSceneKeyIn 目录已经解析好的 playerSceneKey。目录解析要读摆放目录树
// （npcfeed.CanonicalSceneDir），拿一个场景去比对全部玩家的地方按场景解析一次、
// 逐人只拼实例号（weather.go weatherSceneKeys）。
func playerSceneKeyIn(dir string, pl *Player, scene string) string {
	if inst := pl.cloneInst; inst != nil && strings.EqualFold(inst.resource, scene) {
		return sceneKeyOf(dir, inst.no)
	}
	return dir
}

// playerInstanceNo 玩家当前实例号（世界场景 0）。
func (pl *Player) playerInstanceNo() int {
	if inst := pl.cloneInst; inst != nil && strings.EqualFold(inst.resource, pl.roleState.Resource) {
		return inst.no
	}
	return 0
}

// ---- 实例表 ----

// cloneInstancesOf 实例表懒建（cloneMu 保护）。
func (s *Server) cloneInstancesOf() map[string]*cloneInstance {
	s.cloneMu.Lock()
	defer s.cloneMu.Unlock()
	if s.cloneInsts == nil {
		s.cloneInsts = map[string]*cloneInstance{}
	}
	return s.cloneInsts
}

// cloneCreate 建一份实例并登记（不切图——切图由调用方走 transferPlayer）。
// 调用前提：玩家不在另一个实例里（先 cloneLeave）。
func (s *Server) cloneCreate(pl *Player, dest sceneDestination, level int) *cloneInstance {
	dir := s.resolveSceneDir(dest.Config, dest.Resource)
	s.cloneMu.Lock()
	s.cloneNext++
	inst := &cloneInstance{
		no:           s.cloneNext,
		dir:          dir,
		config:       dest.Config,
		resource:     dest.Resource,
		level:        level,
		owner:        persistKey(pl.Conn1, pl.Conn2),
		enterAt:      time.Now(),
		colStartedAt: time.Now(),
		anchor: cloneAnchor{
			scene:    pl.roleState.Scene,
			resource: pl.roleState.Resource,
			position: pl.roleState.Position,
		},
		members: map[uint64]*Player{},
	}
	inst.key = sceneKeyOf(dir, inst.no)
	if s.cloneInsts == nil {
		s.cloneInsts = map[string]*cloneInstance{}
	}
	s.cloneInsts[inst.key] = inst
	s.cloneMu.Unlock()
	inst.members[inst.owner] = pl
	pl.cloneInst = inst
	return inst
}

// cloneDropInstance 摘除玩家与实例的关联（离开 / 断线 / 销毁的第一步）。
func cloneDropInstance(pl *Player) {
	if inst := pl.cloneInst; inst != nil {
		delete(inst.members, persistKey(pl.Conn1, pl.Conn2))
		pl.cloneInst = nil
	}
}

// cloneDestroyInstance 销毁一份实例：成员已摘、战斗体退役、实例目录出缓存。
// 后续按同键查目录会重建出一份新目录（无人引用，无害）。
func (s *Server) cloneDestroyInstance(inst *cloneInstance) {
	if inst.useTimer != nil {
		inst.useTimer.Stop()
		inst.useTimer = nil
	}
	s.cloneMu.Lock()
	delete(s.cloneInsts, inst.key)
	s.cloneMu.Unlock()
	catalog := s.sceneNPCCatalog(inst.key)
	catalog.combatMu.Lock()
	fighters := make([]*npcFighter, 0, len(catalog.combat))
	for _, f := range catalog.combat {
		fighters = append(fighters, f)
	}
	catalog.combat = nil
	catalog.combatMu.Unlock()
	for _, f := range fighters {
		s.combatMu.Lock()
		delete(s.fighters, f.handle)
		s.combatMu.Unlock()
		s.retireFighter(f)
	}
	npcCatalogMu.Lock()
	delete(npcCatalogCache, strings.ToLower(inst.key))
	npcCatalogMu.Unlock()
	s.weatherForget(inst.key) // 天气簿里这个实例键的那一行（weather.go）
	s.trace("clone: 实例 %s 销毁（fighters=%d）", inst.key, len(fighters))
}

// cloneEnter 进本（gm clone enter / C2S 112 / 84-4 共用执行器）：建实例 →
// 锚点定格 → 完整切图（transferPlayer）。旧的切换在途时拒绝。
func (s *Server) cloneEnter(pl *Player, dest sceneDestination, level int, source string) error {
	return s.cloneEnterResume(pl, dest, level, 0, source)
}

// cloneEnterResume 带续打进度的进本（客户端路径传检查点的已通关关数，
// GM 路径走 cloneEnter 恒新开）：进度写进实例后建揭示初值（§6.3 续打
// 已通关的关 Boss 不出现）。
func (s *Server) cloneEnterResume(pl *Player, dest sceneDestination, level, resume int, source string) error {
	if !pl.haveRoleState {
		return fmt.Errorf("no role state (not entered)")
	}
	if pl.cloneInst != nil {
		return fmt.Errorf("已在副本实例 %s 里（先离开）", pl.cloneInst.key)
	}
	if dest.Config == "" || dest.Resource == "" {
		return fmt.Errorf("bad destination (config=%q resource=%q)", dest.Config, dest.Resource)
	}
	inst := s.cloneCreate(pl, dest, level)
	inst.progress, inst.colIndex = resume, resume
	s.clonePrepareInstance(inst) // 难度过滤＋补位 Boss＋held 集（M3）
	s.clonePrepShowCollect(inst) // Block* 挡板进预显示簿记（恒 held 不物化；cloneforms.go）
	leave := sceneDestination{Config: inst.config, Resource: inst.resource, Position: dest.Position, Instance: inst.no}
	if err := s.transferPlayer(pl, leave, source); err != nil {
		cloneDropInstance(pl)
		s.cloneDestroyInstance(inst)
		return err
	}
	s.cloneEventEnter(pl, inst) // 玩法层：总线＋clone/<目录> Lua（clonelua.go）
	s.trace("clone enter: client=%d %s 难度%d 实例=%s 锚点=%s(%.1f,%.1f,%.1f)",
		pl.Conn1, inst.resource, inst.level, inst.key,
		inst.anchor.resource, inst.anchor.position[0], inst.anchor.position[1], inst.anchor.position[2])
	return nil
}

// cloneLeave 离开（C2S 84-5 / GM / 超时共用）：撤倒计时行 → 摘关联 →
// 销毁实例 → 回锚点。检查点保留语义在 M5 接（本步不动存档行）。
func (s *Server) cloneLeave(pl *Player, source string) error {
	inst := pl.cloneInst
	if inst == nil {
		return fmt.Errorf("不在副本里")
	}
	s.cloneEventLeave(pl, inst) // 玩法层：销毁之前的最后一拍（clonelua.go）
	s.cloneClearTimer(pl, inst)
	cloneDropInstance(pl)
	s.cloneDestroyInstance(inst)
	back := sceneDestination{
		Config: inst.anchor.scene, Resource: inst.anchor.resource,
		Position: inst.anchor.position,
	}
	s.trace("clone leave: client=%d %s → %s (%s)", pl.Conn1, inst.key, inst.anchor.resource, source)
	return s.transferPlayer(pl, back, source)
}

// cloneLeaveOnDisconnect 断线（entryClientClosed）：锚点存档已发（sendRoleSave
// 的锚点替换），这里只销毁实例——断线销毁不回跳（§6.5）。
func (s *Server) cloneLeaveOnDisconnect(pl *Player) {
	if inst := pl.cloneInst; inst != nil {
		s.cloneEventLeave(pl, inst)
		cloneDropInstance(pl)
		s.cloneDestroyInstance(inst)
		s.trace("clone disconnect: client=%d 实例 %s 销毁", pl.Conn1, inst.key)
	}
}

// cloneLoginGuard 存档守卫（§6.4）：存档里的场景是副本配置（锚点机制
// 生效前的旧档 / 手改档）→ 原地改写成出生点（场景 / 资源 / 落位），留痕。
// 不是副本配置＝不动。返回是否改写。
func (s *Server) cloneLoginGuard(state *rolestate.RoleState, clientID uint32) bool {
	if !s.cloneCatalog().IsCloneScene(state.Scene) {
		return false
	}
	opts := rolestate.BirthSceneOptions()
	if len(opts) == 0 {
		s.trace("login guard: 存档场景 %s 是副本配置且无出生点表可回落 client=%d", state.Scene, clientID)
		return false
	}
	s.trace("login guard: 存档场景 %s 是副本配置，回落 %s client=%d", state.Scene, opts[0].Key, clientID)
	state.Scene, state.Resource = opts[0].Config, opts[0].Key
	state.Position = opts[0].Position
	return true
}

// ---- GM 子命令（M1 面：enter/leave/destroy/info/list） ----

// gmCloneCommand gm clone <who> …：进本调试与生命周期面（fields[0]="clone"、
// fields[1]=who，动作从 fields[2] 起——与 dummy/scene 族同序）。
//
//	gm clone <who> enter <基名> <难度 1-4> [x y z [朝向]]
//	gm clone <who> leave          离开回锚点
//	gm clone <who> destroy        只销毁实例（紧急；人还留在场景里）
//	gm clone <who> info           当前实例状态
//	gm clone <who> list           实例表
func (s *Server) gmCloneCommand(nc net.Conn, pl *Player, who string, fields []string) {
	if len(fields) < 3 {
		fmt.Fprint(nc, ">usage: gm clone <who> <enter|leave|destroy|info|list> …\r")
		return
	}
	switch fields[2] {
	case "anchor":
		s.gmCloneAnchorCommand(nc, pl, who, fields)
	case "enter":
		if len(fields) < 6 {
			fmt.Fprint(nc, ">usage: gm clone <who> enter <基名> <难度1-4> [x y z [朝向]]\r")
			return
		}
		base := strings.ToLower(fields[3])
		level, err := strconv.Atoi(fields[4])
		if err != nil || level < 1 || level > 4 {
			fmt.Fprintf(nc, ">gm clone enter: bad level %q (1-4)\r", fields[4])
			return
		}
		dest, ok := s.cloneSceneDestination(base)
		if !ok {
			fmt.Fprintf(nc, ">gm clone enter: unknown scene %q\r", base)
			return
		}
		if len(fields) >= 8 {
			var pos [4]float64
			bad := false
			for i := 0; i < 3; i++ {
				f, ferr := strconv.ParseFloat(fields[5+i], 64)
				if ferr != nil {
					fmt.Fprintf(nc, ">gm clone enter: bad coord %q\r", fields[5+i])
					bad = true
					break
				}
				pos[i] = f
			}
			if bad {
				return
			}
			if len(fields) >= 9 {
				if f, ferr := strconv.ParseFloat(fields[8], 64); ferr == nil {
					pos[3] = f
				}
			}
			dest.Position = pos
		} else if dest.Position == [4]float64{} {
			fmt.Fprint(nc, ">gm clone enter: 该场景没有已知落点，须显式 x y z\r")
			return
		}
		if err := s.cloneEnter(pl, dest, level, "gm clone"); err != nil {
			fmt.Fprintf(nc, ">gm clone enter: %v\r", err)
			return
		}
		fmt.Fprintf(nc, ">gm clone enter %s: %s 难度%d → %s 落(%.2f,%.2f,%.2f) switching\r",
			who, dest.Resource, level, pl.cloneInst.key,
			dest.Position[0], dest.Position[1], dest.Position[2])
	case "leave":
		if err := s.cloneLeave(pl, "gm clone"); err != nil {
			fmt.Fprintf(nc, ">gm clone leave: %v\r", err)
			return
		}
		fmt.Fprintf(nc, ">gm clone leave %s: 回锚点 switching\r", who)
	case "destroy":
		inst := pl.cloneInst
		if inst == nil {
			fmt.Fprintf(nc, ">gm clone destroy %s: 不在副本里\r", who)
			return
		}
		cloneDropInstance(pl)
		s.cloneDestroyInstance(inst)
		fmt.Fprintf(nc, ">gm clone destroy %s: %s destroyed\r", who, inst.key)
	case "info":
		inst := pl.cloneInst
		if inst == nil {
			fmt.Fprintf(nc, ">gm clone info %s: 不在副本里（npcScene=%s）\r", who, func() string {
				pl.npcMu.Lock()
				defer pl.npcMu.Unlock()
				return pl.npcScene
			}())
			return
		}
		fmt.Fprintf(nc, ">instance=%s 难度=%d 进入=%s 成员=%d %s\r",
			inst.key, inst.level, inst.enterAt.Format("15:04:05"), len(inst.members), s.cloneInstanceInfo(inst))
		fmt.Fprintf(nc, ">anchor=%s(%.2f,%.2f,%.2f)\r",
			inst.anchor.resource, inst.anchor.position[0], inst.anchor.position[1], inst.anchor.position[2])
		fmt.Fprintf(nc, ">spawns=%d held=%d\r", len(s.sceneNPCCatalog(inst.key).spawns), catalogHeldSnapshot(s.sceneNPCCatalog(inst.key)))
	case "list":
		// 副本配置与各难度开放状态（设计书 §十一：门槛哪一条没过）。
		c := s.cloneCatalog()
		defs := c.Definitions()
		if len(defs) == 0 {
			fmt.Fprint(nc, ">clone configs: (none——share\\clone 表缺席？)\r")
			return
		}
		for _, def := range defs {
			line := def.Dir
			if def.Desc != "" {
				line += " " + def.Desc
			}
			if def.Entry == nil {
				line += " [无入口门]"
			}
			fmt.Fprintf(nc, ">%s\r", line)
			for lv := 1; lv <= 4; lv++ {
				if def.Levels[lv] == nil || len(def.Levels[lv].Cols) == 0 {
					continue
				}
				ok, why := c.LevelOpen(def, lv)
				mark := "开"
				if !ok {
					mark = "关:" + why
				}
				fmt.Fprintf(nc, ">  档%d 门槛%d 关数%d → %s\r", lv, def.Levels[lv].PowerLevel, len(def.Levels[lv].Cols), mark)
			}
		}
		fmt.Fprint(nc, ">（实例表：gm clone <who> insts）\r")
	case "insts":
		s.cloneMu.Lock()
		insts := make([]*cloneInstance, 0, len(s.cloneInsts))
		for _, inst := range s.cloneInsts {
			insts = append(insts, inst)
		}
		s.cloneMu.Unlock()
		if len(insts) == 0 {
			fmt.Fprint(nc, ">clone instances: (none)\r")
			return
		}
		for _, inst := range insts {
			fmt.Fprintf(nc, ">%s 难度%d 成员%d 进入%s\r",
				inst.key, inst.level, len(inst.members), inst.enterAt.Format("15:04:05"))
		}
	default:
		fmt.Fprintf(nc, ">gm clone: unknown sub %q\r", fields[2])
	}
}

// cloneCatalog 副本数据层（按数据根缓存；容缺——数据没铺的机器上入口
// 自然全关）。
func (s *Server) cloneCatalog() *clonedata.Catalog {
	return clonedata.Of(npcfeed.ResolveRoot())
}

// cloneSceneDestination 按基名解析副本场景目的地：clonedata 定义优先
// （落点＝door_data 入口门）；定义没有的场景回落场景预设 / 摆放目录直认
// （须显式坐标）。
func (s *Server) cloneSceneDestination(base string) (sceneDestination, bool) {
	if def := s.cloneCatalog().ByDir(base); def != nil {
		dest := sceneDestination{Config: def.Config, Resource: def.Dir}
		if def.Entry != nil {
			dest.Position = def.Entry.Pos
		}
		return dest, true
	}
	if dest, ok := resolveSceneDestination(base); ok {
		return dest, true
	}
	root := npcfeed.ResolveRoot()
	if root == "" || npcfeed.CanonicalSceneDir(root, base) == "" {
		return sceneDestination{}, false
	}
	return sceneDestination{Config: `ini\scene\` + base, Resource: base}, true
}
