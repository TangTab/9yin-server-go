package fssoloworld

// bufftrigger.go 内功 / 招式「事件触发」的通用引擎。数据在 ini/Skill 的 Buff_Trigger.xml
// （internal/bufftrigger；tools/datagen bufftrigger 按描述与配置产出），这里只在事件点
// 枚举载体、判条件 / 几率 / 冷却，再做行上写的动作。载体 ID 不出现在代码里。
//
// 官服把这类逻辑放在服务端专有的 EventProcess 表里（buff 逐级行只留编号），客户端树
// 拿不到；产物是按描述文本（几率、条件、百分比）与配置（状态逐级行的 LifeTime、冷却
// 状态的 LifeTime）重建的。
//
// 事件点（玩家当载体；NPC 身上的 buff 不枚举）：
//
//	hit    我打中目标   玩家打 NPC（combathit.go hitNPC）/ 打玩家（pvp.go hitPlayer）
//	behit  我被打中     同上两条 + NPC 打玩家（combatnpc.go npcResolveHit）
//	parry  我招架住     hitPlayer / npcResolveHit（架招 buff 的格挡触发归 stance.go，这里跳过）
//	dodge  我闪避开     同上两处（result.Miss）
//	cast   我出招       受理之后（luaskill.go skillLuaPrepare，与 600 SKILL_BEGIN 同刻）
//
// 载体：身上挂着的 buff（combatBuff）、运行内功的常驻 buff（书上的 BuffID × BufferLevel，
// 它不是真 combatBuff）、hit / cast 时的这一招（招式自己的行：命中所挂的状态等）。
//
// 一行的次序：条件 → 冷却 → 计次 → 几率 → 动作 → 起冷却。几率没掷中不起冷却。计次（Count）
// 记的是条件成立的事件次数，计满那一次才掷几率，没掷中这一轮就过去了（计数已归零）。
//
// Lua 兜底：行写 Lua= 时不走通用动作，调脚本的 on_trigger（triggerLua）。行上还写了
// Calc 的（伤害动作）先把伤害算好（triggerDamage：按那一条伤害计算行走招式命中的同一条
// 结算），连同伤害系传给脚本；随 exe 带的 bufftrigger/extra_damage.lua 把它打给对手方。
//
// 锁：本文件的函数都在事件循环上、各战斗锁之外调（行上的动作会调 Lua 钩子）；
// st.mu 内只动战斗列表、冷却表与计数表。

import (
	_ "embed"
	"math"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/bufftrigger"
	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/script"
	"github.com/lizhanyin/9yin-server-go/internal/skilldesc"
)

// extraDamageSource 伤害动作的兜底脚本（bufftrigger.ExtraDamageLua）的随 exe 份；脚本根里
// 有同名文件时以文件为准（combatLua 建宿主时装）。
//
//go:embed lua/bufftrigger/extra_damage.lua
var extraDamageSource string

// triggersOverride 测试缝：非 nil 时触发目录直接用它（不读数据根）。
var triggersOverride *bufftrigger.Catalog

// triggerChanceRoll 几率掷点 [0,1)（测试可替换；命中结算自己的掷点不受影响）。名字与事件总线
// 触发器的 triggerRoll（trigger.go）分开。
var triggerChanceRoll = combatRoll

// triggerLoadErrOnce 装载出错只留一次痕（目录按数据根缓存，出错后到重启都是空的）。
var triggerLoadErrOnce sync.Once

// triggers 触发目录（进程级缓存，bufftrigger.LoadDefault）；哪个数据根都没有产物时是
// 空目录——没有任何触发生效。表写坏了也是空的，那就留痕（LoadErr）。
func (s *Server) triggers() *bufftrigger.Catalog {
	if triggersOverride != nil {
		return triggersOverride
	}
	cat := bufftrigger.LoadDefault()
	if err := bufftrigger.LoadErr(); err != nil {
		triggerLoadErrOnce.Do(func() {
			s.trace("combat: 事件触发表装载出错，没有任何触发生效: %v", err)
		})
	}
	return cat
}

// triggerEvent 一次事件。owner 是载体所在的人；other 是对手方（hit：目标；behit / parry /
// dodge：攻击者），没有就是零值句柄。
type triggerEvent struct {
	event   string
	owner   *Player
	other   script.Handle
	skill   string // hit / cast：自己这一招；behit / parry / dodge：攻击者的招（不知道就空）
	dealt   int    // 这一击的实际掉血
	parried bool
	crit    bool
	dmg     int // 这一招（自己的或对手的）的伤害系：0 外功 / 1 刚 / 2 柔 / 3 阴 / 4 阳。shortcut: 取招式静态包的
	// DamageType，不跟伤害计算包里逐行的伤害系——多段异系的招按整招算，要对拍出官服按段判再改
}

// triggerCarrier 一个载体：ID 与它的等级（buff 的档 / 招式的等级）。buff 为真是身上的 buff
// （脚本对象可现建），否则是招式。
type triggerCarrier struct {
	id    string
	level int
	buff  bool
}

// fireTriggers 在事件点对 owner 枚举载体并触发行。帧进 sink（各命中链自己的汇）。
func (s *Server) fireTriggers(sink *frameSink, ev triggerEvent) {
	pl := ev.owner
	if pl == nil || sink == nil || s.luaObjs.inTrigger() {
		return
	}
	cat := s.triggers()
	carriers := s.triggerCarriers(pl, ev, cat)
	if len(carriers) == 0 {
		return
	}
	s.luaObjs.triggerDepth++
	defer func() { s.luaObjs.triggerDepth-- }()
	for _, c := range carriers {
		for _, t := range cat.For(c.id, c.level, ev.event) {
			if !s.triggerCondOK(pl, t, ev) || s.triggerCooling(pl, c.id, t) || !s.triggerCounted(pl, c.id, t) {
				continue
			}
			if t.Chance < 100 && triggerChanceRoll()*100 >= float64(t.Chance) {
				continue
			}
			s.triggerApply(sink, ev, t, c)
			s.triggerArmCooldown(sink, pl, c, t)
		}
	}
}

// triggerCarriers owner 身上有行的载体：hit / cast 先看这一招，再看身上的 buff（架招 buff
// 的格挡触发归 stance.go），最后是运行内功的常驻 buff。同一个 ID 只算一次。
func (s *Server) triggerCarriers(pl *Player, ev triggerEvent, cat *bufftrigger.Catalog) []triggerCarrier {
	var out []triggerCarrier
	seen := map[string]bool{}
	add := func(id string, level int, buff bool) {
		if id == "" || seen[id] || !cat.Has(id) {
			return
		}
		seen[id] = true
		out = append(out, triggerCarrier{id: id, level: max(level, 1), buff: buff})
	}
	if ev.event == bufftrigger.EventHit || ev.event == bufftrigger.EventCast {
		add(ev.skill, castSkillLevel(pl, ev.skill), false)
	}
	st := &pl.combat
	st.mu.Lock()
	s.ensureLiveLocked(st, pl)
	buffs := append([]combatBuff(nil), st.live.buffs...)
	st.mu.Unlock()
	states := s.stanceRulesOf().states
	for i := range buffs {
		if ev.event == bufftrigger.EventParry && states[buffs[i].id] {
			continue
		}
		add(buffs[i].id, buffs[i].level, true)
	}
	if book := runningBookOf(&pl.roleState); book != nil {
		add(book.BuffID, book.BuffLevel, true)
	}
	return out
}

// triggerCondOK 行的机器条件（逗号分隔，全要成立）。比例条件按触发这一刻的当前值算。
func (s *Server) triggerCondOK(pl *Player, t bufftrigger.Trigger, ev triggerEvent) bool {
	conds := t.CondList()
	if len(conds) == 0 {
		return true
	}
	st := &pl.combat
	st.mu.Lock()
	s.ensureLiveLocked(st, pl)
	st.ensureVitals(pl)
	hp, maxHP, mp, maxMP := st.live.hp, st.live.maxHP, st.mp, playerMaxMP(pl)
	st.mu.Unlock()
	for _, cond := range conds {
		switch {
		case cond == bufftrigger.CondUnparried:
			if ev.parried {
				return false
			}
		case cond == bufftrigger.CondParried:
			if !ev.parried {
				return false
			}
		case cond == bufftrigger.CondPlayer:
			if ev.other.Kind != script.KindPlayer {
				return false
			}
		case cond == bufftrigger.CondCrit:
			if !ev.crit {
				return false
			}
		case strings.HasPrefix(cond, bufftrigger.CondDmg):
			if strconv.Itoa(ev.dmg) != cond[len(bufftrigger.CondDmg):] {
				return false
			}
		case strings.HasPrefix(cond, bufftrigger.CondBuff):
			if !s.buffOn(playerHandle(pl), cond[len(bufftrigger.CondBuff):]) {
				return false
			}
		default:
			// hp<N / mp<N / mp>N：「低于、不足」是小于，「高于」是不小于——内丹术的「不足 40%」
			// 与「高于 40%」互补，40% 整归后一句。
			value, limit, below, ok := 0, 1, true, false
			var rest string
			switch {
			case strings.HasPrefix(cond, bufftrigger.CondHPBelow):
				value, limit, rest, ok = hp, maxHP, cond[len(bufftrigger.CondHPBelow):], true
			case strings.HasPrefix(cond, bufftrigger.CondMPBelow):
				value, limit, rest, ok = mp, maxMP, cond[len(bufftrigger.CondMPBelow):], true
			case strings.HasPrefix(cond, bufftrigger.CondMPAbove):
				value, limit, below, rest, ok = mp, maxMP, false, cond[len(bufftrigger.CondMPAbove):], true
			}
			percent, err := strconv.Atoi(rest)
			if !ok || err != nil || limit <= 0 {
				return false
			}
			if below != (value*100 < percent*limit) {
				return false
			}
		}
	}
	return true
}

// ---- 冷却 ----

// triggerCDKey 冷却表的键：载体 + 行。
func triggerCDKey(carrier string, t bufftrigger.Trigger) string {
	return strings.Join([]string{carrier, t.Event, t.Target, t.Add, t.Lua}, "\x00")
}

// triggerCooling 冷却中：冷却状态在身，或引擎内冷却没到。
func (s *Server) triggerCooling(pl *Player, carrier string, t bufftrigger.Trigger) bool {
	if t.CD != "" && s.buffOn(playerHandle(pl), t.CD) {
		return true
	}
	if t.CDMS <= 0 {
		return false
	}
	st := &pl.combat
	st.mu.Lock()
	defer st.mu.Unlock()
	return combatNow().Before(st.trigCD[triggerCDKey(carrier, t)])
}

// triggerCounted 计次（Count=N）：满 N 次才执行，执行后归零；Count=0 的每次都执行。
// shortcut: 计数按载体 + 行记在内存里，不存档、载体摘掉再挂上也不归零，官服若按 buff 自己的
// Counter 走（重挂归零）再改成跟 buff 走。
func (s *Server) triggerCounted(pl *Player, carrier string, t bufftrigger.Trigger) bool {
	if t.Count <= 0 {
		return true
	}
	st := &pl.combat
	st.mu.Lock()
	defer st.mu.Unlock()
	s.ensureLiveLocked(st, pl)
	if st.trigCount == nil {
		st.trigCount = map[string]int{}
	}
	key := triggerCDKey(carrier, t)
	if st.trigCount[key]++; st.trigCount[key] < t.Count {
		return false
	}
	st.trigCount[key] = 0
	return true
}

// triggerArmCooldown 触发过了：冷却状态挂上身（官服的做法，「丹气过盛」这类图标就是它），
// 时长取它逐级行的 LifeTime；没有冷却状态、或它挂不上的，按 CDMS 记引擎内冷却。
func (s *Server) triggerArmCooldown(sink *frameSink, pl *Player, c triggerCarrier, t bufftrigger.Trigger) {
	ms := t.CDMS
	if t.CD != "" && s.combatLua().skills != nil {
		level := max(c.level, 1)
		if def, err := s.combatLua().skills.Buff(t.CD, level); err == nil {
			s.grantFollowUpBuffFor(sink, playerHandle(pl), t.CD, level, playerHandle(pl), 0)
			ms = max(ms, def.LifeTimeMS)
		}
	}
	if ms <= 0 {
		return
	}
	st := &pl.combat
	st.mu.Lock()
	s.ensureLiveLocked(st, pl)
	if st.trigCD == nil {
		st.trigCD = map[string]time.Time{}
	}
	st.trigCD[triggerCDKey(c.id, t)] = combatNow().Add(time.Duration(ms) * time.Millisecond)
	st.mu.Unlock()
}

// buffOn 目标身上有没有这个 buff。
func (s *Server) buffOn(target script.Handle, id string) bool {
	found := false
	s.withBuffs(target, func(list *[]combatBuff) {
		for i := range *list {
			found = found || (*list)[i].id == id
		}
	})
	return found
}

// ---- 动作 ----

// triggerApply 一行的通用动作：挂状态（给 self 或对手方）、直接回血 / 回内力。
func (s *Server) triggerApply(sink *frameSink, ev triggerEvent, t bufftrigger.Trigger, c triggerCarrier) {
	if t.Lua != "" {
		s.triggerLua(ev, t, c)
		return
	}
	self := playerHandle(ev.owner)
	target := self
	if t.Target != skilldesc.TargetSelf {
		target = ev.other
	}
	if t.Add != "" && target.Valid() {
		level := t.AddLevel
		if level == 0 {
			level = c.level
		}
		s.grantFollowUpBuffFor(sink, target, t.Add, max(level, 1), self, t.DurMS)
	}
	if t.Heal != "" {
		s.triggerRestore(sink, ev.owner, c.id, t.Heal, false)
	}
	if t.MP != "" {
		s.triggerRestore(sink, ev.owner, c.id, t.MP, true)
	}
}

// triggerRestore 行上的直接回复（Heal / MP）：数值在锁里结、帧进本汇，排在触发它的那一击
// 之后。回血吃淤血线（pvp.go bruiseLine）；回内力的帧形同周期型 buff 的内力回复
// （selfland.go buffTickMP：MPRatio → MP → m24[自己,18,回复量,0,0,来源,"Buffer",名,名]，
// 飘字只给本人）。倒地的人不回。
func (s *Server) triggerRestore(sink *frameSink, pl *Player, source, amount string, mp bool) {
	st := &pl.combat
	st.mu.Lock()
	s.ensureLiveLocked(st, pl)
	st.ensureVitals(pl)
	var frames func()
	if st.live.down == 0 {
		if mp {
			maxMP := playerMaxMP(pl)
			nominal := triggerAmount(amount, st.mp, maxMP)
			before, after := st.mp, clampInt(st.mp+nominal, 0, maxMP)
			st.mp = after
			frames = func() {
				if after == before {
					return
				}
				sink.playerPriv(pl, "MPRatio", entergen.Int32Value(mpRatio(after, maxMP)))
				sink.playerPriv(pl, "MP", entergen.Int32Value(int32(after)))
				if nominal > 0 {
					actual := after - before
					shown := int32(0) // 第 4 位：只有被上限截掉时才是名义值
					if actual != nominal {
						shown = int32(nominal)
					}
					frame, err := entergen.CustomMessageFrame(24, playerValue(pl), entergen.CustomInt(18),
						entergen.CustomInt(int32(actual)), entergen.CustomInt(shown), entergen.CustomInt(0),
						entergen.CustomString(source), entergen.CustomString("Buffer"),
						entergen.CustomWideString(pl.Name), entergen.CustomWideString(pl.Name))
					sink.playerPrivate(pl, frame, err)
				}
			}
		} else {
			nominal := triggerAmount(amount, st.live.hp, st.live.maxHP)
			before := st.live.hp
			st.live.hp = min(st.live.hp+nominal, bruiseLine(&st.live))
			after := st.live.hp
			ratio, ratioOK := int32(0), false
			if after != before {
				ratio, ratioOK = st.live.hpRatioChange() // 有基线副作用：只在真要发帧时调
			}
			frames = func() {
				if after == before {
					return
				}
				if ratioOK {
					sink.playerPriv(pl, "HPRatio", entergen.Int32Value(ratio))
				}
				sink.playerPriv(pl, "HP", entergen.Int32Value(int32(after)))
			}
		}
	}
	st.mu.Unlock()
	if frames != nil {
		frames()
	}
	s.vitalsMirror(pl, sink)
}

// triggerAmount 回复量：「N」点、「N%max」上限的百分比、「N%cur」当前值的百分比（向下取整）。
func triggerAmount(amount string, current, limit int) int {
	base := limit
	if strings.HasSuffix(amount, "%cur") {
		base = current
	}
	if strings.HasSuffix(amount, "%max") || strings.HasSuffix(amount, "%cur") {
		percent, err := strconv.ParseFloat(strings.TrimSuffix(strings.TrimSuffix(amount, "%max"), "%cur"), 64)
		if err != nil || percent < 0 {
			return 0
		}
		return int(percent / 100 * float64(base))
	}
	n, err := strconv.Atoi(amount)
	if err != nil || n < 0 {
		return 0
	}
	return n
}

// triggerLua 行指向兜底脚本：on_trigger(self, carrier, event, other, skill, dealt, parried,
// damage, damage_type)——self 载体所在的人、carrier 载体对象（buff 对象或技能对象）、other
// 对手方、skill 对手的招（hit / cast 是自己这一招）、dealt 这一击的掉血、parried 是否被
// 招架住；行上写了 Calc 的 damage / damage_type 是按那条伤害计算行结算出的附加伤害与伤害
// 系（triggerDamage），没写是 0。语境玩家是 self（脚本里 nx_* 的施法者）。脚本出错只留痕。
func (s *Server) triggerLua(ev triggerEvent, t bufftrigger.Trigger, c triggerCarrier) {
	lua := s.combatLua()
	if lua == nil || lua.vm == nil {
		return
	}
	fn := lua.vm.Function(t.Lua, "on_trigger")
	if fn == nil {
		s.trace("combat: 兜底脚本 %s 没有 on_trigger（%s 的 %s）", t.Lua, c.id, t.Event)
		return
	}
	// 伤害要在进脚本之前算好：公式引擎与脚本同一把 VM 锁，回调里再调引擎会自锁。
	var damage float64
	var damageType int
	if t.Calc != 0 {
		damage, damageType = s.triggerDamage(lua, ev, t.Calc)
	}
	self := playerHandle(ev.owner)
	carrier := script.NullHandle
	if c.buff {
		carrier, _ = s.findBuff(self, c.id) // 脚本对象没有就现建；运行内功的常驻 buff 不在列表里，拿到空句柄
	} else if def, ok := s.skillDefinition(ev.owner, c.id); ok {
		_, carrier = s.ensureSkillAux(ev.owner, def)
	}
	prev := s.luaObjs.context()
	s.luaObjs.setContext(self)
	_, err := fn.Call(script.Ref(self), script.Ref(carrier), script.String(t.Event), script.Ref(ev.other),
		script.String(ev.skill), script.Int(int64(ev.dealt)), script.Bool(ev.parried),
		script.Float(damage), script.Int(int64(damageType)))
	s.luaObjs.setContext(prev)
	if err != nil {
		s.trace("combat: 兜底脚本 %s on_trigger 出错 client=%d: %v", t.Lua, ev.owner.Conn1, err)
	}
}

// triggerDamage 伤害动作行（行上的 Calc）的附加伤害与伤害系：攻方是载体所在的人、守方是
// 对手方，走招式命中的同一条结算（combathit.go rollHitOn 的行循环：伤害计算行 × 公式
// 引擎，引擎回退的行走 Go 面板）。算的是一次附加伤害：不除段数，不吃兵录 / 娃娃位；hit
// 那一击被招架住的按招架算。没接数据、对手方不在、这一下未中都是 0（脚本拿到 0 不打）。
// 只能在事件循环上、各战斗锁之外调（要拿 VM 锁）。
func (s *Server) triggerDamage(lua *combatLua, ev triggerEvent, calc int) (damage float64, damageType int) {
	if lua.skills == nil {
		return 0, 0
	}
	entries := lua.skills.DamageCalculate(calc)
	target, tpos := s.fighterView(ev.other)
	if len(entries) == 0 || target == nil {
		return 0, 0
	}
	opos := ev.owner.roleState.Position
	ctx := s.hitContext(playerCombatProps(ev.owner, s), target, 1, 1,
		math.Hypot(opos[0]-tpos[0], opos[2]-tpos[2]), ev.event == bufftrigger.EventHit && ev.parried)
	for _, entry := range entries {
		damageType = entry.DamageType
		ctx.FormulaID, ctx.Params = entry.Formula, entry.Args
		applyDamageType(&ctx, entry.DamageType)
		result := lua.engine.CalcHit(ctx)
		if result.Miss {
			return 0, damageType
		}
		if result.Fallback {
			damage += legacyDamage(ctx.Attacker, entry, 1)
			continue
		}
		damage += result.Damage
	}
	return damage, damageType
}

// fighterView 一个战斗体（玩家 / NPC）的战斗属性视图与位置；不在的是 nil。
func (s *Server) fighterView(h script.Handle) (map[string]float64, [4]float64) {
	switch h.Kind {
	case script.KindPlayer:
		if pl := s.playerByKey(h.ID); pl != nil {
			return playerCombatProps(pl, s), pl.roleState.Position
		}
	case script.KindNPC:
		if f := s.fighterByHandle(h.ID); f != nil {
			return f.combatProps(), f.pos
		}
	}
	return nil, [4]float64{}
}
