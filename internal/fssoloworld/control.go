package fssoloworld

// control.go 招式命中附带的受控：通用引擎。
//
// 数据不在代码里，在数据根 ini/Skill 的三张表（internal/hiteffect）：
//
//	ControlKind.xml        控制种类：封哪些动作、置哪些属性位、兜底载体 buff、State、
//	                       打断、位移参数
//	Skill_HitEffect.xml    一招（×等级）命中附带哪些控制：种类、时长、几率、拍号
//	HitEffect_Override.xml 手维护订正，按技能优先
//
// 受控的载体是 buff。命中把载体 buff 挂到受击者身上（招式族里对得上种类的 buff，没有
// 就用种类的兜底 buff），时长跟着它走；引擎在这个 buff 上打受控标记
// （combatBuff.ctrl）。于是：
//
//	服务端闸   出招 / 道具 / 轻功 / 行走上报看目标身上受控载体封了什么位
//	           （planSkillCast、useItemOnce、轻功受理、handleMovementUpload）
//	NPC        封位含出招 / 普攻 / 行走的受控在身时决策循环停摆（npcThink），最后一个
//	           载体被摘（到期 / 被摘 / 脱战清）时接回（controlEnded）
//	State      受控落地时推种类的 State（击晕 hurt_stun_2、击飞 hurt_spitout……），载体
//	           全部摘掉时复位
//	位移       击退 c56 → c78、击飞 c56 → c79，位置经 AllDest 记录广播（女号包 757.405
//	           → 758.248 的击退；群战包 1.967 的击飞）
//
// 三条命中链各一处接入：玩家打 NPC（combathit.go hitNPC）、NPC 打玩家
// （combatnpc.go npcResolveHit）、玩家打玩家（pvp.go hitPlayer）。帧形与证据强度见
// docs/combat/技能命中效果与控制建模.md。
//
// 单个受击者在一次命中里的帧序（女号包 731~800s 的任务技能「推—拉」，逐帧复原）：
//
//	m169 挂载体 → [m169 摘 / 挂随行 buff……] → [State＝种类的 State] →
//	[打断在途施放：NPC  State="" → CurSkillID="" → m189 → c56
//	              玩家  CurSkillID="" → …（收招的清法，cancelCastLocked）] →
//	[首击：m169 挂命中硬直 buff] →
//	[位移：c56 → c78（击退）| c79（击飞）→ 位移记录 →（到位）停止记录]
//
// 同一招对同一受击者的后续各击：载体重挂（只续时长），随行 buff 先摘再挂，位移按效果行
// 的起始拍与变体。

import (
	"math"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/hiteffect"
	"github.com/lizhanyin/9yin-server-go/internal/modifypack"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
	"github.com/lizhanyin/9yin-server-go/internal/script"
	"github.com/lizhanyin/9yin-server-go/internal/skilldata"
	"github.com/lizhanyin/9yin-server-go/internal/skilldesc"
)

// knockSpeedMark c78 尾值：官服恒为 1e+08，含义未定。
const knockSpeedMark = 1e+08

// controlTag 受控标记：打在载体 buff 上（combatBuff.ctrl）。受控在不在、封什么，都从
// 目标身上的标记读——载体被摘（到期 / 被摘 / 脱战清 / 死亡清）受控就结束，不另排定时器。
type controlTag struct {
	kind  string          // 种类 ID
	block hiteffect.Block // 封哪些动作
	move  bool            // 受控位移（击退 / 击飞）：位移期间照收行走上报
	state string          // 受控期间推的 State（空 = 不推）
}

// ---- 目录 ----

// hitEffectsOverride 测试缝：非 nil 时命中控制目录直接用它（不读数据根）。
var hitEffectsOverride *hiteffect.Catalog

var hitEffectsWarned atomic.Bool

// hitEffects 命中控制目录（进程级缓存，hiteffect.LoadDefault）；数据根里没有种类表或
// 表坏了返回 nil——没有任何受控生效，只 trace 一次。
func (s *Server) hitEffects() *hiteffect.Catalog {
	if hitEffectsOverride != nil {
		return hitEffectsOverride
	}
	cat, err := hiteffect.LoadDefault()
	if err == nil {
		return cat
	}
	if !hitEffectsWarned.Swap(true) {
		s.trace("combat: 命中控制表不可用，招式命中不带受控: %v", err)
	}
	return nil
}

// hitBeat 一击在招里的位置（受控查表用）：beat 1 基；beats 这一招的总击数（0 = 不知道，
// 「最后一击」的行不认）。
type hitBeat struct{ beat, beats int }

// castControl 一招打在某一击上的受控行（命中链入口查一次，各目标共用）。
type castControl struct {
	effects  []hiteffect.Effect // 走通用引擎的
	lua      []hiteffect.Effect // 指向兜底脚本的
	skillObj uint64             // 这次施放的技能脚本对象（兜底脚本的 skill 参数）
}

// beatOn 效果行的拍号对不对得上这一击：空 = 缺省拍（首击）；all 每击；last 末击；
// 数字 = 第几击。
func beatOn(beat string, pos hitBeat) bool {
	switch beat {
	case "":
		return pos.beat <= 1
	case skilldesc.BeatAll:
		return true
	case skilldesc.BeatLast:
		return pos.beats > 0 && pos.beat == pos.beats
	}
	n, err := strconv.Atoi(beat)
	return err == nil && n == pos.beat
}

// castSkillLevel 出招人这一招的等级：学过的取学到的等级（形态技 _hide / _sky 跟主招）；
// 没学过、或没有出招人（脚本查询）按 1 级。
func castSkillLevel(pl *Player, skill string) int {
	base := skill
	for _, mark := range []string{"_hide", "_sky"} {
		if i := strings.Index(base, mark); i > 0 {
			base = base[:i]
		}
	}
	if pl == nil {
		return 1
	}
	for i := range pl.roleState.Skills {
		if learned := pl.roleState.Skills[i]; (learned.ConfigID == skill || learned.ConfigID == base) && learned.Level > 0 {
			return learned.Level
		}
	}
	return 1
}

// controlAt 一招（按出招人的技能等级）打在指定一击上的受控行；作用对象只认受击者。
// 没有行返回 nil。
func (s *Server) controlAt(pl *Player, skill string, pos hitBeat) *castControl {
	cat := s.hitEffects()
	if cat == nil {
		return nil
	}
	level := castSkillLevel(pl, skill)
	var out castControl
	for _, e := range cat.Controls(skill, level) {
		if e.Target == skilldesc.TargetVictim && beatOn(e.Beat, pos) {
			out.effects = append(out.effects, e)
		}
	}
	for _, e := range cat.LuaEffects(skill, level) {
		if e.Target == skilldesc.TargetVictim && beatOn(e.Beat, pos) {
			out.lua = append(out.lua, e)
		}
	}
	if out.effects == nil && out.lua == nil {
		return nil
	}
	if out.lua != nil { // 只有兜底脚本要它
		pl.combat.mu.Lock()
		if pl.combat.curSkill == skill {
			out.skillObj = pl.combat.skillObj
		}
		pl.combat.mu.Unlock()
	}
	return &out
}

// controlBreaksParry 这一击的受控里有没有破架行（受击者在招架中就松架）；没有受控行
// （nil）为假。
func controlBreaksParry(control *castControl) bool {
	if control == nil {
		return false
	}
	for _, e := range control.effects {
		if e.BreakParry {
			return true
		}
	}
	return false
}

// ---- 服务端闸 ----

// controlBlock 一串 buff 里受控载体封的动作位之和。
func controlBlock(buffs []combatBuff) (block hiteffect.Block) {
	for i := range buffs {
		if tag := buffs[i].ctrl; tag != nil {
			block |= tag.block
		}
	}
	return block
}

// playerControlled 玩家身上受控封的动作位（0 = 没受控）。调用方不持 combatState.mu。
//
// 不在这里建生存态：载体 buff 只挂在建好的生存态上（没建好就不可能有受控），闸不该
// 替玩家触发面板构建——那是进场的活，冷着的时候要整块现算（秒级）。
func (s *Server) playerControlled(pl *Player) hiteffect.Block {
	st := &pl.combat
	st.mu.Lock()
	defer st.mu.Unlock()
	if !st.live.ready {
		return 0
	}
	return controlBlock(st.live.buffs)
}

// playerRooted 玩家被定在原地：身上有封行走的受控，且不是受控位移（击退 / 击飞是客户端
// 自驱的位移，期间的上报照收）。行走上报遇到它不收编——服务端位置不动、不回显。
// 同 playerControlled：不建生存态。
func (s *Server) playerRooted(pl *Player) bool {
	st := &pl.combat
	st.mu.Lock()
	defer st.mu.Unlock()
	if !st.live.ready {
		return false
	}
	for i := range st.live.buffs {
		if tag := st.live.buffs[i].ctrl; tag != nil && tag.block&hiteffect.BlockMove != 0 && !tag.move {
			return true
		}
	}
	return false
}

// 三道闸的简写（调用点各自只关心一个位）。

// castControlledLocked 封出招的受控在身（出招闸）。调用方持 combatState.mu。
func castControlledLocked(st *combatState) bool {
	return controlBlock(st.live.buffs)&hiteffect.BlockSkill != 0
}

// itemControlled 封道具的受控在身（道具闸）。
func (s *Server) itemControlled(pl *Player) bool {
	return s.playerControlled(pl)&hiteffect.BlockItem != 0
}

// qgControlled 禁轻功的受控在身（轻功闸）。
func (s *Server) qgControlled(pl *Player) bool {
	return s.playerControlled(pl)&hiteffect.BlockQingGong != 0
}

// npcControlledLocked NPC 身上有让它停手的受控（封位含出招 / 普攻 / 行走的：击晕、定身、
// 封招、缴械、击退、击飞、击倒；只封招架 / 轻功的对 NPC 没有动作可封）。调用方持 f.mu。
func npcControlledLocked(f *npcFighter) bool {
	const acting = hiteffect.BlockSkill | hiteffect.BlockAttack | hiteffect.BlockMove
	return controlBlock(f.buffs)&acting != 0
}

// ---- 受击者的受控面 ----

// controlVictim 受击者（NPC 与玩家二选一）：引擎对两种目标走同一份流程，差别都收在
// 这几个小函数里。
type controlVictim struct {
	handle script.Handle
	npc    *npcFighter
	pl     *Player
}

func npcVictim(f *npcFighter) *controlVictim {
	return &controlVictim{handle: npcHandle(f), npc: f}
}

func playerVictim(pl *Player) *controlVictim {
	return &controlVictim{handle: playerHandle(pl), pl: pl}
}

// shownState 此刻由受控推着的 State（空 = 没推）。
func (s *Server) shownState(v *controlVictim) string {
	if v.npc != nil {
		v.npc.mu.Lock()
		defer v.npc.mu.Unlock()
		return v.npc.ctrlState
	}
	st := &v.pl.combat
	st.mu.Lock()
	defer st.mu.Unlock()
	return st.live.ctrlState
}

// showState 推受控期间的 State 并记下它。
func (s *Server) showState(sink *frameSink, v *controlVictim, state string) {
	if v.npc != nil {
		v.npc.mu.Lock()
		v.npc.ctrlState = state
		v.npc.mu.Unlock()
		sink.npcProp(v.npc, "State", entergen.StringValue(state))
		return
	}
	st := &v.pl.combat
	st.mu.Lock()
	s.ensureLiveLocked(st, v.pl)
	st.live.ctrlState = state
	st.mu.Unlock()
	sink.playerProp(v.pl, "State", entergen.StringValue(state))
}

// victimCasting 受击者是否正在出招。
func (s *Server) victimCasting(v *controlVictim) bool {
	if v.npc != nil {
		v.npc.mu.Lock()
		defer v.npc.mu.Unlock()
		return v.npc.cast != nil
	}
	st := &v.pl.combat
	st.mu.Lock()
	defer st.mu.Unlock()
	return st.curSkill != "" || st.staged != nil || st.channel != nil || st.locked
}

// victimAlive 受击者还能不能受控（延后生效的那一处到点时再看）。
func (s *Server) victimAlive(v *controlVictim) bool {
	if v.npc != nil {
		v.npc.mu.Lock()
		alive := !v.npc.dead
		v.npc.mu.Unlock()
		return alive
	}
	return v.pl.State == PlOnline && playerDownState(v.pl) == 0
}

// victimProp 受击者身上一个属性位的当前值：NPC 读属性容器，玩家读面板快照（内部属性
// 位——霸体 CantHitEffect——不在战斗面板视图里，直接读容器）。
func (s *Server) victimProp(v *controlVictim, name string) float64 {
	if v.npc != nil {
		return v.npc.combatProps()[name]
	}
	return currentPanelSnapshot(v.pl).Slot(name)
}

// controlImmune 受击者对这一种控制免疫：霸体位 CantHitEffect，或种类自己的免疫位（击退
// CantHitBackEffect、击飞 CantHitOutEffect、击倒 CantHitDownEffect）。
func (s *Server) controlImmune(v *controlVictim, kind hiteffect.Kind) bool {
	if s.victimProp(v, "CantHitEffect") > 0 {
		return true
	}
	return kind.Immune != "" && s.victimProp(v, kind.Immune) > 0
}

// ---- 落地 ----

// applyHitControl 一次命中落在受击者身上的受控（三条命中链共用；受击者活着才调）。
//
//	control        这一招打在这一击上的受控行（controlAt）
//	caster         攻击者（载体 buff 的施法者；位移从它推开）
//	attacker       攻击者是玩家时给上（延后生效的那一处另起帧汇用）；NPC 打人给 nil
//	from           攻击者的位置
//	attackerValue  位移帧里的攻击者对象
//	pos            这一击在招里的位置（pushpull 的推离 / 拉回按拍号交替）
//	parried        这一击被受击者招架住了：不受控（破架技、写了无视招架的除外）
func (s *Server) applyHitControl(sink *frameSink, v *controlVictim, control *castControl, caster script.Handle,
	attacker *Player, from [4]float64, attackerValue entergen.CustomValue, pos hitBeat, parried bool) {
	cat := s.hitEffects()
	if control == nil || cat == nil {
		return
	}
	for _, e := range control.effects {
		kind, _ := cat.Kind(e.Kind)
		if parried && !e.IgnoreParry {
			s.trace("combat: %s 的 %s 被招架住，不落到受击者身上", e.Skill, e.Kind)
			continue
		}
		if s.controlImmune(v, kind) {
			s.trace("combat: %v 免疫 %s（%s）", v.handle, e.Kind, e.Skill)
			continue
		}
		if e.Chance < 100 && combatRoll()*100 >= float64(e.Chance) {
			s.trace("combat: %s 的 %s 几率 %d%% 未中", e.Skill, e.Kind, e.Chance)
			continue
		}
		if e.DelayMS <= 0 {
			s.applyControlOne(sink, v, e, kind, caster, attackerValue, from, pos)
			continue
		}
		// 延后生效：到点再落，帧另起汇；受击者已死 / 已倒地就不落。
		s.after(time.Duration(e.DelayMS)*time.Millisecond, func() {
			if !s.victimAlive(v) {
				return
			}
			late := &frameSink{s: s}
			if attacker != nil {
				late = s.sinkFor(attacker)
			} else if v.pl != nil {
				late = s.sinkFor(v.pl)
			}
			if v.npc != nil {
				late.subject(v.npc)
			}
			s.applyControlOne(late, v, e, kind, caster, attackerValue, from, pos)
			late.flush()
		})
	}
	if len(control.lua) > 0 {
		s.luaHitControl(v, control, attacker, pos)
	}
}

// applyControlOne 一处受控落到受击者身上（帧序见文件头）。
func (s *Server) applyControlOne(sink *frameSink, v *controlVictim, e hiteffect.Effect, kind hiteffect.Kind,
	caster script.Handle, attackerValue entergen.CustomValue, from [4]float64, pos hitBeat) {
	lua := s.combatLua()
	if lua.skills == nil {
		return
	}
	// 位移：种类自带（击退 / 击飞），或效果行在别的种类上挂的变体（任务技能的推—拉：
	// 击晕行上 Knock=pushpull，偶数拍推离、奇数拍拉回）。
	move := kind.Move.Merge(e.Move)
	pull := false
	if e.Knock != "" {
		if move.Kind == "" {
			move.Kind = hiteffect.MovePush
		}
		pull = e.Knock == "pushpull" && pos.beat%2 == 1
		if pull {
			move = move.Merge(e.Alt)
		}
	}
	displace := move.Kind != "" && pos.beat >= e.FromBeat

	carrier := e.Buff
	if carrier == "" {
		carrier = kind.Buff
	}
	tag := &controlTag{kind: kind.ID, block: kind.Block,
		move:  kind.Move.Kind != "" || (e.Knock != "" && pos.beat >= e.FromBeat),
		state: s.controlState(e, kind, carrier)}

	// 载体：挂上（已在身的重挂，只续时长）。种类要的属性位里载体 buff 自己没带的补成
	// 合成行；受控不跨登录（下线即清——重挂回来的是没有受控标记的空壳）。
	rows := s.controlRows(carrier, kind)
	s.grantBuffWith(sink, v.handle, carrier, s.carrierLife(e, kind, carrier), caster, lua.vm, func(buff *combatBuff) {
		buff.ctrl = tag
		buff.scriptRows = append(buff.scriptRows, rows...)
		buff.offLineClear = true
	})
	if !s.controlOn(v.handle, carrier) {
		return // 载体 buff 没定义或触发判定没过：这处受控不落地
	}
	// 随行 buff：首击全挂，其后每次先摘再挂（女号包 6000ms：重加 41 → 摘 42 → 挂 42）。
	for _, id := range e.Riders {
		if pos.beat > 1 {
			s.takeBuff(sink, v.handle, id)
		}
		s.grantBuff(sink, v.handle, id, 0, caster, lua.vm)
	}

	pushed := tag.state != "" && tag.state != s.shownState(v)
	if pushed {
		s.showState(sink, v, tag.state)
	}
	if kind.Interrupt && s.victimCasting(v) {
		s.interruptVictim(sink, v, pushed, displace)
	}
	// 命中硬直 buff：首击挂到受击者身上的「被这一招打中」标记（抓包：buf_<命中动作> 3 秒）。
	if pos.beat == 1 && e.HitBuff != "" {
		s.grantBuff(sink, v.handle, e.HitBuff, time.Duration(e.HitBuffMS)*time.Millisecond, caster, lua.vm)
	}
	if displace {
		s.knockVictim(sink, v, from, attackerValue, move, !pull)
	}
}

// controlState 受控期间推的 State：效果行写了取行的；没写取种类缺省（击晕 hurt_stun_2、
// 击飞 hurt_spitout 有抓包依据）；种类没有缺省的（击倒、定身……）取载体 buff 自己的动作行
// ——buff 的 EventProcess → 流程包的 PrepareAction / HitAction，如 interact035。
func (s *Server) controlState(e hiteffect.Effect, kind hiteffect.Kind, carrier string) string {
	if e.State != "" {
		return e.State
	}
	if kind.State != "" {
		return kind.State
	}
	return s.buffAction(carrier)
}

// buffAction buff 的动作行（EventProcess → 流程包）；没有返回空串。
func (s *Server) buffAction(id string) string {
	lua := s.combatLua()
	if lua.skills == nil {
		return ""
	}
	def, err := lua.skills.Buff(id, 1)
	if err != nil || def.EventProcess == 0 {
		return ""
	}
	pack, ok := lua.skills.EventPackOf(skilldata.Definition{EventProcess: def.EventProcess})
	if !ok {
		return ""
	}
	if pack.PrepareAction != "" {
		return pack.PrepareAction
	}
	if len(pack.HitActions) > 0 {
		return pack.HitActions[0]
	}
	return ""
}

// carrierLife 载体 buff 的挂载时长：效果行写了取行的（按种类上限截）；没写取 buff 自带
// 的生命期；再没有取种类缺省。必须是正数——0 生命期的 buff 挂上即到期。
func (s *Server) carrierLife(e hiteffect.Effect, kind hiteffect.Kind, carrier string) time.Duration {
	ms := 0
	if e.DurMS > 0 {
		ms = kind.Duration(e.DurMS, e.Brief)
	} else if lua := s.combatLua(); lua.skills != nil {
		if def, err := lua.skills.Buff(carrier, 1); err == nil {
			ms = def.LifeTimeMS
		}
	}
	if ms <= 0 {
		ms = kind.Duration(0, false)
	}
	if ms <= 0 {
		ms = 3000
	}
	return time.Duration(ms) * time.Millisecond
}

// controlRows 载体 buff 的属性包里没有、种类却要置位的属性位：补成合成行（兜底 buff
// buf_cant_disarm_01 自身没有属性行，缴械的 CantAttack 由这里给）。
func (s *Server) controlRows(carrier string, kind hiteffect.Kind) []rolestate.BuffScriptRow {
	have := s.buffControlProps(carrier)
	var rows []rolestate.BuffScriptRow
	for _, name := range kind.Props {
		if !have[name] {
			rows = append(rows, rolestate.BuffScriptRow{Prop: name, Value: 1})
		}
	}
	return rows
}

// buffControlProps buff 两层属性包（定义层 + 等级层）里置位的 Cant* 属性。
func (s *Server) buffControlProps(id string) map[string]bool {
	props := map[string]bool{}
	catalog, packs := s.buffCatalogOf(), modifypack.Default()
	if catalog == nil || packs == nil {
		return props
	}
	definition, level, ok := catalog.Packs(id, 1)
	if !ok {
		return props
	}
	seen := map[string]bool{}
	for _, group := range [2][]string{definition, level} {
		for _, pid := range group {
			if pid == "" || seen[pid] {
				continue
			}
			seen[pid] = true
			pack, found := packs.Prop(pid)
			if !found {
				continue
			}
			for _, row := range pack.Rows {
				if strings.HasPrefix(row.Prop, "Cant") && row.Value > 0 {
					props[row.Prop] = true
				}
			}
		}
	}
	return props
}

// controlOn 目标身上这一项 buff 在，且带着受控标记。
func (s *Server) controlOn(target script.Handle, id string) bool {
	on := false
	s.withBuffs(target, func(list *[]combatBuff) {
		for i := range *list {
			if (*list)[i].id == id && (*list)[i].ctrl != nil {
				on = true
			}
		}
	})
	return on
}

// interruptVictim 受控落地时打断在途施放。pushed = 本击刚推过受控的 State。
//
// NPC（抓包 731.440 的 350001e3）：正在出招 → State="" → CurSkillID="" → m189 → m24 56；
// 本击随后有位移时 c56 归位移那一簇，这里不发。出招对象清空、序号推进（余击与收招回调
// 落空）；决策循环不在这里接——受控结束时接（controlEnded）。
//
// 玩家：受击者自己线路上的帧没有官服样本，按收招的清法（cancelCastLocked）并补发
// skill_break 钩子。
func (s *Server) interruptVictim(sink *frameSink, v *controlVictim, pushed, displace bool) {
	if v.npc != nil {
		s.interruptNpc(sink, v.npc, pushed, displace)
		return
	}
	vst := &v.pl.combat
	vst.mu.Lock()
	frames, active, skillID := s.cancelCastLocked(v.pl, vst, true)
	vst.mu.Unlock()
	for _, frame := range frames {
		sink.playerPrivate(v.pl, frame, nil)
	}
	if active {
		if def, ok := s.skillDefinition(v.pl, skillID); ok {
			s.skillLuaFinish(v.pl, def, true) // skill_break（锁外）
		}
	}
}

func (s *Server) interruptNpc(sink *frameSink, f *npcFighter, pushed, displace bool) {
	f.mu.Lock()
	if f.cast == nil {
		f.mu.Unlock()
		return
	}
	// 与 breakFlow 同款：出招对象清空、序号推进让余击落空。
	f.cast, f.castSeq = nil, f.castSeq+1
	if pushed {
		f.ctrlState = ""
	}
	f.mu.Unlock()
	if pushed {
		sink.npcProp(f, "State", entergen.StringValue(""))
	}
	sink.npcProp(f, "CurSkillID", entergen.StringValue(""))
	sink.pubCustom(189, sink.npcValue(f))
	if !displace {
		sink.pubCustom(24, sink.npcValue(f), entergen.CustomInt(56))
	}
}

// ---- 受控位移 ----

// knockDest 受控位移的终点：沿「攻击者 → 受击者」连线。
//
//	缺省        从受击者站的地方再挪 move.Dist 米（招式描述「击退 N 米」：站多远都退 N 米）
//	DistAbs    停在离攻击者 move.Dist 处（女号包 757.405 → 758.248：推离后停在 5.3 米外；
//	            拉回停在身前 0.7 米）——只给抓包复原的推—拉用：站得比 Dist 远的目标按它算
//	            会被「击退」成拉近
//
// 朝向不动——推离 / 击飞要转向运动方向的由调用方改（抓包 738.264 停止记录 o=3.888；拉回
// 不变）。
func knockDest(from, at [4]float64, move hiteffect.Move) (to [4]float64, dx, dz float64) {
	dx, dz = at[0]-from[0], at[2]-from[2]
	if dist := math.Hypot(dx, dz); dist > 0.05 {
		dx, dz = dx/dist, dz/dist
	} else {
		// 贴身无法定向：沿攻击者朝向。
		dx, dz = math.Sin(from[3]), math.Cos(from[3])
	}
	to = at
	if move.DistAbs {
		to[0], to[2] = from[0]+dx*move.Dist, from[2]+dz*move.Dist
	} else {
		to[0], to[2] = at[0]+dx*move.Dist, at[2]+dz*move.Dist
	}
	return to, dx, dz
}

// knockFrames 受控位移帧的值表（各一帧，消息号 24）：c56 → c79（击飞，带动作名）|
// c78（击退，带叠加计数 N）。
func knockFrames(victim, attacker entergen.CustomValue, move hiteffect.Move, count int) [][]entergen.CustomValue {
	out := [][]entergen.CustomValue{{victim, entergen.CustomInt(56)}}
	if move.Kind == hiteffect.MoveLaunch {
		return append(out, []entergen.CustomValue{victim, entergen.CustomInt(79), attacker, entergen.CustomString(move.Action)})
	}
	return append(out, []entergen.CustomValue{victim, entergen.CustomInt(78), attacker, entergen.CustomString(""),
		entergen.CustomString(""), entergen.CustomInt(int32(count)), entergen.CustomFloat32(knockSpeedMark)})
}

// knockVictim 受控位移。NPC：c56 → c78 | c79 → 位移记录，到位后服务端位置落终点并发停止
// 记录。玩家：帧给本人与对端，位移由受击者客户端自驱后上报（服务端不替它走），到位前
// 它一直没上报才认终点。
func (s *Server) knockVictim(sink *frameSink, v *controlVictim, from [4]float64, attacker entergen.CustomValue,
	move hiteffect.Move, turn bool) {
	if v.npc != nil {
		s.knockNPC(sink, v.npc, from, attacker, move, turn)
		return
	}
	s.knockPlayer(sink, v.pl, from, attacker, move, turn)
}

func (s *Server) knockNPC(sink *frameSink, f *npcFighter, from [4]float64, attacker entergen.CustomValue,
	move hiteffect.Move, turn bool) {
	f.mu.Lock()
	// knockbacks 自出生以来被击退的累计次数（c78 的 N；女号包 35000160 连续 8 次为 1~8，
	// 重生归零）；knockSeq 位移代次（到位回调防串）。
	f.knockbacks++
	count, seq := f.knockbacks, f.knockSeq+1
	f.knockSeq = seq
	start := f.pos
	f.mu.Unlock()
	to, dx, dz := knockDest(from, start, move)
	if turn {
		to[3] = math.Atan2(dx, dz)
	}
	for _, values := range knockFrames(sink.npcValue(f), attacker, move, count) {
		sink.pubCustom(24, values...)
	}
	sink.pub(entergen.ServerAllDestFrame([]entergen.AllDestEntry{
		allDestRecord(f, start, float32(move.Speed), float32(-2*math.Pi), move.Motion2, move.Motion3, move.MoveFlags)}), nil)
	s.after(time.Duration(move.MS)*time.Millisecond, func() { s.knockSettle(f, to, seq, move) })
}

// knockSettle 受控位移到位：服务端位置落到终点，发停止记录（抓包 758.248）。期间死过 /
// 又被位移过（代次不符）就不落。
func (s *Server) knockSettle(f *npcFighter, to [4]float64, seq int, move hiteffect.Move) {
	f.mu.Lock()
	if f.dead || f.knockSeq != seq {
		f.mu.Unlock()
		return
	}
	f.pos = to
	f.mu.Unlock()
	s.npcBroadcast(f, entergen.ServerAllDestFrame([]entergen.AllDestEntry{
		allDestRecord(f, to, 0, 0, move.Motion2, move.Motion3, move.StopFlags)}))
}

func (s *Server) knockPlayer(sink *frameSink, victim *Player, from [4]float64, attacker entergen.CustomValue,
	move hiteffect.Move, turn bool) {
	vst := &victim.combat
	vst.mu.Lock()
	s.ensureLiveLocked(vst, victim)
	vst.live.knocks++
	count := vst.live.knocks
	vst.mu.Unlock()
	start := victim.roleState.Position
	to, dx, dz := knockDest(from, start, move)
	if turn {
		to[3] = math.Atan2(dx, dz)
	}
	for _, values := range knockFrames(playerValue(victim), attacker, move, count) {
		sink.playerCustom(victim, 24, values...)
	}
	sink.player(victim, knockRecord(victim.wireIdent().orFixed(), start,
		float32(move.Speed), float32(-2*math.Pi), move.Motion2, move.Motion3, move.MoveFlags), nil)
	s.after(time.Duration(move.MS)*time.Millisecond, func() { s.knockPlayerSettle(victim, to, start, count, move) })
}

// knockPlayerSettle 玩家受控位移到位：发停止记录。机器人没有客户端替它走，位置直接落
// 终点；真人到这一刻还没上报过才认终点（上报过就以它的为准）。
func (s *Server) knockPlayerSettle(victim *Player, to, start [4]float64, count int, move hiteffect.Move) {
	if victim.State != PlOnline {
		return
	}
	vst := &victim.combat
	vst.mu.Lock()
	superseded := vst.live.knocks != count // 又被位移过：那一次的到位回调负责
	vst.mu.Unlock()
	if superseded {
		return
	}
	if victim.bot != nil || victim.roleState.Position == start {
		victim.roleState.Position = to
	}
	sink := s.sinkFor(victim)
	sink.player(victim, knockRecord(victim.wireIdent().orFixed(), to, 0, 0, move.Motion2, move.Motion3, move.StopFlags), nil)
	sink.flush()
}

// knockRecord 玩家的 AllDest 记录（entergen.ServerAllDestFrame 的单条）。
func knockRecord(id wireIdent, at [4]float64, speed, rotate, motion2, motion3 float32, flags uint32) []byte {
	return entergen.ServerAllDestFrame([]entergen.AllDestEntry{{
		ObjectID: id.objectID, OwnerID: id.ownerID,
		DestX: float32(at[0]), DestY: float32(at[1]), DestZ: float32(at[2]), DestOrient: float32(at[3]),
		Speed: speed, Rotate: rotate, Motion2: motion2, Motion3: motion3, MoveFlags: flags}})
}

// allDestRecord NPC 的 AllDest 记录（entergen.ServerAllDestFrame 的单条）。
func allDestRecord(f *npcFighter, at [4]float64, speed, rotate, motion2, motion3 float32, flags uint32) entergen.AllDestEntry {
	return entergen.AllDestEntry{ObjectID: f.spawn.ObjectID, OwnerID: f.spawn.OwnerID,
		DestX: float32(at[0]), DestY: float32(at[1]), DestZ: float32(at[2]), DestOrient: float32(at[3]),
		Speed: speed, Rotate: rotate, Motion2: motion2, Motion3: motion3, MoveFlags: flags}
}

// ---- 受控结束 ----

// controlEnded 一项受控载体被摘之后（摘除簇已入汇 / 已发）：State 复位、NPC 接回决策
// 循环。sink 为 nil 时另起直发（到期 / 脚本摘除）。
func (s *Server) controlEnded(sink *frameSink, target script.Handle, removed combatBuff) {
	if removed.ctrl == nil {
		return
	}
	own := sink == nil
	if own {
		sink = &frameSink{s: s}
		if target.Kind == script.KindPlayer {
			if pl := s.playerByKey(target.ID); pl != nil {
				sink = s.sinkFor(pl)
			}
		} else if f := s.fighterByHandle(target.ID); f != nil {
			sink.subject(f)
		}
	}
	s.controlEndedInto(sink, target, removed.ctrl)
	if own {
		sink.flush()
	}
}

// controlEndedInto 见 controlEnded；帧进调用方给的汇（紧跟在摘除簇之后）。
func (s *Server) controlEndedInto(sink *frameSink, target script.Handle, tag *controlTag) {
	// 还在身的受控里最后一个带 State 的，决定现在该显示什么（空 = 复位）。
	want := ""
	s.withBuffs(target, func(list *[]combatBuff) {
		for i := range *list {
			if other := (*list)[i].ctrl; other != nil && other.state != "" {
				want = other.state
			}
		}
	})
	if target.Kind == script.KindPlayer {
		pl := s.playerByKey(target.ID)
		if pl == nil {
			return
		}
		st := &pl.combat
		st.mu.Lock()
		s.ensureLiveLocked(st, pl)
		shown, down := st.live.ctrlState, st.live.down != 0
		st.live.ctrlState = want
		st.mu.Unlock()
		// 倒地的人 State 归倒地流程（重伤 hurt_spitout → 起身清空），这里只对账。
		if !down && shown != want {
			sink.playerProp(pl, "State", entergen.StringValue(want))
		}
		return
	}
	f := s.fighterByHandle(target.ID)
	if f == nil {
		return
	}
	f.mu.Lock()
	shown, moving := f.ctrlState, f.moving
	// 被摘的是让它停手的受控、身上已没有别的：决策循环从这里接上（原先只在「打断时它
	// 正在出招」才接，站着挨了硬直的 NPC 硬直完了就再也不动）。
	resume := tag.block&(hiteffect.BlockSkill|hiteffect.BlockAttack|hiteffect.BlockMove) != 0 &&
		!npcControlledLocked(f) && !f.dead && f.logic == logicFighting && f.cast == nil
	f.ctrlState = want
	f.mu.Unlock()
	if want == "" && moving {
		want = enterRUN // 受控前在追击（State=run）：复位成跑
	}
	if shown != want {
		sink.npcProp(f, "State", entergen.StringValue(want))
	}
	if resume {
		s.npcReact(f)
	}
}
