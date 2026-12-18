package fssoloworld

// stance.go 架招（skill_static EffectType=3：1 实招 / 2 虚招 / 3 架招）。
//
// 架招与手动格挡是两回事。手动格挡是按住格挡键（C2S 54 → BuffInParry，parry.go）。EffectType=3
// 的招式按数据（要不要选目标）和招式描述分三类：
//
//	打击类   要选目标 / 锁定技（基础武学「反戈一击」「棒打双犬」那 17 个带 buff 的）：格挡反击的
//	         打击技，判定帧照常打目标，同名 buff 是命中挂给目标的减益。不进本文件的分支。
//	状态型   出招时给自己挂同名 buff（Buff_New 的 buf_<招式ID>）：逐级行不写 LifeTime 的没有
//	         时限、只被别的架招替换（抓包里的四个都是这样），写了的按它到期（「反守为攻」
//	         5 秒那一类）。这个 buff 在身时格挡成功，触发后续 buff。
//	效果型   同名 buff 自己带时限、招式描述里又是「格挡成功才添加」的（忿思难→「九思」、
//	         弥勒垂眉→「垂眉」、艮山→「山」）：出招只记架势、不挂 buff，格挡成功才把同名
//	         buff 挂给攻击者或自己。
//
// 后续 buff 可能是加属性、增加其它招式的伤害、回蓝回血，也可能是给攻击者挂减益。官服不是
// 靠 Lua 做的——361 份黑金脚本里没有一份实现架招。
//
// 官服帧序（三份抓包，tmp/jiazhao/dump）：
//
//	出架招（初始账号登陆-任务-入门 1037.088，CS_tm_jsc05）
//	    受理：CurSkillID → CurSkillTarget=自己 → 冷却行 → 蓝量 → m20
//	    判定帧（招式表 Hits=500ms）：
//	        CurTargetCount=1                        首次 / 换招才有，重出没有
//	        [m169 摘旧架招 buff → BufferInfoN=""]    身上有架招 buff 时（同一个或别的）
//	        BufferInfoN="静态号,自己,own,层,0,0" → m169 挂 buf_<招式>
//	        m205[自己, 招式, 自己] → CurSkillID="" → CurSkillTarget=0
//	    重出同一个（入门 1148.815）：m169 摘 → 槽串清空 → 槽串 → m169 挂，不带 CurTargetCount
//	    换招（队伍 1291.575，CS_wd_qfjf05 → CS_wd_tjj06）：摘 A → 槽串清空 → 槽串 → 挂 B
//	格挡成功、架招 buff 在身（入门 1543.803 / 1547.511，队伍 1099.302 / 1102.806）
//	    m24[自己,8,…] → 关系行 → 后续 buff 簇 → 怒 / 招架耐力 / 战意 / 血 → m24 17 …
//	    后续 buff 首挂：[面板变化位 → 招式参数变化位] → BufferInfoN → m169(0)
//	    不叠层的在身时再触发：m169(1) → BufferInfoN="" → BufferInfoN → m169(0)
//	    叠层（逐级行 OverlayCount>0）在身时再触发：m169(2) → BufferInfoN（末段＝层数）
//	        → 招式参数变化位（每层各一份）
//
// 规则：架招 buff 本身**不自动招架**（队伍包 1092–1130：没按格挡键时被怪打是 m24 17 普通
// 命中），招架仍只认手动格挡；出任何技能都先松手动格挡（parry.go releaseParryOnCastLocked）。
//
// 后续 buff 的关联、时长、效果各在哪：
//
//	关联（主 buff → 后续 buff）记在官服服务端专有的 EventProcess 表里，客户端树没有。这里按
//	    「抓包核实表 → 招式描述 → 主 buff 自己的描述」解析。招式描述（text/chineses/
//	    string_skill_desc.idres 的 desc_<招式>_<层>）最全：「招架 / 格挡成功」那一句之后，带
//	    「添加 / 获得 / 传递…」的分句里点名的状态 → 族内同显示名的 buff，可能不止一个；挂给谁
//	    看动词旁边写的是攻击者还是自身；「招架成功 N 次后」的是计数型（先叠计数 buff）。
//	    都说不清的不挂、留痕一次——宁可少一个效果，不乱挂。
//	时长在数据里：后续 buff 逐级行的 LifeTime。
//	效果：share 树带属性包 / 技能参数包的走通用 buff 通路（面板与招式参数自动生效、叠层
//	    按层数放大）；其余的记在那张专有表里（新号的「缠身」buf_CS_tm_jsc05_01 就是），只挂
//	    buff（图标与时长照常），数值效果待数据。

import (
	"bytes"
	"html"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/mpq/res"
	"github.com/lizhanyin/9yin-server-go/internal/rule"
	"github.com/lizhanyin/9yin-server-go/internal/script"
	"github.com/lizhanyin/9yin-server-go/internal/sharedata"
	"github.com/lizhanyin/9yin-server-go/internal/skilldata"
)

// ---- 招式 → 架招 buff ----

// stanceFallbackHit 招式表没有判定节拍的架招的判定时刻（官服缠身 Hits=500ms；skill.go
// planSkillCast 用它兜底排一拍）。
var stanceFallbackHit = rule.Duration("Skill", "FallbackHit", "MS", 500*time.Millisecond, "招式没有判定时刻时的命中时刻回落")

// stanceIsSelf 自身架招（出招后进入架势、格挡成功触发后续效果）：EffectType=3 且不选目标、
// 不是锁定技。EffectType=3 里另有一批格挡反击的打击技（要选目标 + 锁定技）：判定帧照常
// 打目标，不进架招分支——当成自身架招会把目标改成自己、吞掉伤害、把减益挂给出招的人。
func stanceIsSelf(def skilldata.Definition) bool {
	return def.EffectType == skilldata.SkillEffectTypeStance && !def.NeedsTarget() && def.Script != skilldata.ScriptLock
}

// stanceMainBuffOf 招式的架招 buff：Buff_New 里与招式同名的 buf_<招式ID>；武技变体
// wuji_<招式> 先找 buf_<招式>_wj、再找 buf_<招式>（技能.pcapng 829.398：wuji_CS_jz_lyfh04
// → buf_CS_jz_lyfh04_wj；真实树 12 个武技架招里 10 个用本体那一个）；_hide / _sky 形态行
// 用本体的。目录里没有返回 false——这一招只出招，不挂 buff。
func stanceMainBuffOf(catalog *skilldata.Catalog, skill string) (string, bool) {
	if catalog == nil {
		return "", false
	}
	for _, candidate := range stanceBuffCandidates(skill) {
		if catalog.BuffExists(candidate) {
			return candidate, true
		}
	}
	return "", false
}

// stanceBuffCandidates 招式的架招 buff 候选名，按优先序。
func stanceBuffCandidates(skill string) []string {
	out := []string{"buf_" + skill}
	if base, ok := strings.CutPrefix(skill, "wuji_"); ok {
		out = append(out, "buf_"+base+"_wj", "buf_"+base)
	}
	for _, form := range []string{"_hide", "_sky"} {
		if base, ok := strings.CutSuffix(skill, form); ok {
			out = append(out, "buf_"+base)
		}
	}
	return out
}

// ---- 出架招：判定帧 ----

// stanceFrame 自身架招的判定帧（combathit.go resolveSkillHit 的架招分支，帧序见文件头）。
// 架招没有打击目标：以自己为那一个目标，挂架招 buff（状态型），随后收招（CurSkillID 与
// CurSkillTarget 同清）。
//
// 架招 buff 的时限跟数据走：逐级行不写 LifeTime 的是持久 buff（没有到期时刻，只被别的
// 架招 buff 替换——用户 2026-12-12 裁决；抓包里的四个都是这样，到期位发 0）；写了的按它
// 到期（「反守为攻」那一类 5 / 8 / 10 秒）。重出同一个、换招都先摘旧的（官服入门 1148.815、
// 队伍 1291.575）。效果型的只记架势、不挂 buff（combatState.stance / stanceLevel）。
func (s *Server) stanceFrame(pl *Player, def skilldata.Definition, sink *frameSink) {
	target := playerHandle(pl)
	main, _ := stanceMainBuffOf(s.skillCatalog(), def.ID)
	rules := s.stanceRulesOf()
	rule := rules.ruleOf(main)
	st := &pl.combat
	st.mu.Lock()
	s.ensureLiveLocked(st, pl)
	previous := st.stance
	var current *combatBuff
	if rules.ruleOf(previous).kind == stanceState {
		// 只摘在挂的架势。效果型同名的那个是格挡成功才给的效果，不是架势，出招不摘它。
		for i := range st.live.buffs {
			if b := st.live.buffs[i]; b.id == previous {
				taken := b // 拷出来：下面要把这一行从列表里摘掉
				current = &taken
			}
		}
	}
	st.mu.Unlock()
	first := previous != main // 重出同一个不算首次
	if rule.kind == stanceState {
		first = current == nil || current.id != main // 状态型看身上在挂的：到期了再出算首次
	}
	if first {
		// 首次 / 换招带 CurTargetCount=1（以自己为那一个目标）；重出同一个没有。
		view, row := skillView(pl, def)
		sink.pri(entergen.ObjectPropertyFrame(view, row, 1, []entergen.IndexedProperty{
			entergen.NamedProperty("CurTargetCount", entergen.Int32Value(1))}))
	}
	if current != nil {
		// 摘旧（重出同一个，或换招）：m169 摘 → 槽串清空。
		s.withBuffs(target, func(list *[]combatBuff) {
			for i := range *list {
				if (*list)[i].id == current.id {
					*list = append((*list)[:i], (*list)[i+1:]...)
					break
				}
			}
		})
		m169, own := s.buffDetachCluster(target, *current)
		s.sinkBuffCluster(sink, target, m169, own, true)
	}
	if rule.kind == stanceState {
		if bd, ok := s.stanceBuffDef(main, def.Level); ok {
			// LifeTime 没写＝持久：没有到期时刻、不排到期。
			buff := combatBuff{id: bd.ID, level: def.Level, category: bd.Category, lua: bd.LuaScript,
				caster: target, overlay: bd.OverlayCount}
			buffStaticOf(&buff, bd)
			_, buff.casterName, _ = s.identOf(target)
			life := time.Duration(bd.LifeTimeMS) * time.Millisecond
			if life == 0 {
				life = buffLifePersistent
			}
			_, m169, own := s.addBuff(target, buff, life, bd.EffectType, bd.EffectTimerMS, nil, s.combatLua().vm)
			s.sinkBuffCluster(sink, target, m169, own, false)
		}
	}
	st.mu.Lock()
	st.stance, st.stanceLevel = main, def.Level
	st.mu.Unlock()
	sink.pubCustom(205, sink.playerObject(), entergen.CustomString(def.ID), sink.playerObject())
	s.castEndFrames(pl, def, sink, true)
	s.trace("stance %s → buff %q (%v) client=%d", def.ID, main, rule.kind, pl.Conn1)
}

// stanceBuffDef 架招 buff 的逐级行。
func (s *Server) stanceBuffDef(id string, level int) (skilldata.BuffDefinition, bool) {
	lua := s.combatLua()
	if lua.skills == nil || id == "" {
		return skilldata.BuffDefinition{}, false
	}
	parsed, err := lua.skills.Buff(id, level)
	return parsed, err == nil
}

// sinkBuffCluster buff 簇入汇（保持次序，随本汇下发）：目标是本汇的玩家 → 本人帧私有、
// m169 公共；是别的玩家 → 整簇只给他本人（grantBuff 同口径，官服队伍包 2921.347）；
// 是 NPC → 只有 m169（广播给看得见它的人）。m169First＝m169 排在本人帧之前（摘、
// 叠层）；否则挂载序：本人帧在前、m169 收尾。
func (s *Server) sinkBuffCluster(sink *frameSink, target script.Handle, m169 []byte, own [][]byte, m169First bool) {
	if target.Kind != script.KindPlayer {
		sink.pub(m169, nil)
		return
	}
	pl := s.playerByKey(target.ID)
	if pl == nil {
		return
	}
	// 只有「本人帧给本汇的玩家」是私有下发；m169 恒公共，别的玩家的整簇都只给他本人。
	emit := func(frame []byte, ownFrame bool) {
		switch {
		case pl != sink.audience:
			sink.playerPrivate(pl, frame, nil)
		case ownFrame:
			sink.pri(frame, nil)
		default:
			sink.pub(frame, nil)
		}
	}
	if m169First {
		emit(m169, false)
	}
	for _, frame := range own {
		emit(frame, true)
	}
	if !m169First {
		emit(m169, false)
	}
}

// ---- 格挡成功：后续 buff ----

// stanceFollow 架招在身时格挡成功触发的后续 buff。
type stanceFollow struct {
	buff       string // 后续 buff 的 ConfigID
	onAttacker bool   // 挂到攻击者身上（招式描述里写的是目标 / 对方 / 攻击者）
	counter    string // 计数型（「招架成功 N 次后」）：非空时每次格挡先给它叠一层
	needs      int    // counter 叠满这么多层才挂 buff，并清掉 counter
}

// stanceManual 抓包核实（或人工订正）的规则，先于数据规则。官服的这张关联表在服务端专有
// 的 EventProcess 里，客户端树没有——数据规则解析不出或解析错了的架招，往这里加一行。
//
//	buf_CS_tm_jsc05        缠身     初始账号登陆-任务-入门 1543.803：挂 buf_CS_tm_jsc05_01（10 秒）
//	buf_CS_wd_qfjf05       独清独醒 队伍.pcapng 1099.302：挂 buf_CS_wd_qfjf05_01（叠 3 层）
//	buf_CS_jz_lyfh04_wj    落尘啸   技能.pcapng 830.017：给攻击者挂 buf_CS_jz_lyfh04_wj01（5 秒）
//	buf_CS_jz_lyfh04       落尘啸   本体：描述「反震目标，定身 5 秒」，族内 _01 与武技那一个同
//	                                Category、同 5 秒——按武技变体的抓包类比，不是单独抓包核实的
//	buf_CS_gb_lhz05_hide   借花献佛·霸绝 描述「化解**对方**之力转为莲花真气储存起来」挂给自己：
//	                                文字里的「对方」说的是被化解的力，按字面会判成攻击者
var stanceManual = map[string]stanceRule{
	"buf_CS_tm_jsc05":      {kind: stanceState, follows: []stanceFollow{{buff: "buf_CS_tm_jsc05_01"}}},
	"buf_CS_wd_qfjf05":     {kind: stanceState, follows: []stanceFollow{{buff: "buf_CS_wd_qfjf05_01"}}},
	"buf_CS_jz_lyfh04_wj":  {kind: stanceState, follows: []stanceFollow{{buff: "buf_CS_jz_lyfh04_wj01", onAttacker: true}}},
	"buf_CS_jz_lyfh04":     {kind: stanceState, follows: []stanceFollow{{buff: "buf_CS_jz_lyfh04_01", onAttacker: true}}},
	"buf_CS_gb_lhz05_hide": {kind: stanceEffect, follows: []stanceFollow{{buff: "buf_CS_gb_lhz05_hide"}}},
}

// stanceParryTrigger 格挡成功（m24 8）且架招在身：挂后续 buff。attacker 是被招架的那一击的
// 出手者（描述写「目标 / 对方 / 攻击者」的后续 buff 挂给他）。调用方把簇排在本击判定帧之后、
// 怒 / 招架耐力帧之前（官服入序，见文件头）。
func (s *Server) stanceParryTrigger(pl *Player, attacker script.Handle, sink *frameSink) {
	rules := s.stanceRulesOf()
	st := &pl.combat
	st.mu.Lock()
	s.ensureLiveLocked(st, pl)
	main, level := "", 0
	// 状态型看身上在挂的架招状态 buff（GM / 脚本挂上去的也算）；效果型没有 buff 可看，只认
	// 出招时记下的架势。
	for i := range st.live.buffs {
		if b := st.live.buffs[i]; rules.states[b.id] {
			main, level = b.id, b.level
		}
	}
	if main == "" && rules.effects[st.stance] {
		main, level = st.stance, st.stanceLevel
	}
	st.mu.Unlock()
	if main == "" {
		return
	}
	rule := rules.ruleOf(main)
	if len(rule.follows) == 0 {
		s.traceStanceUnresolved(main, rule.reason)
		return
	}
	self := playerHandle(pl)
	for _, follow := range rule.follows {
		if follow.counter != "" {
			if s.grantFollowUpBuff(sink, self, follow.counter, level, self) < follow.needs {
				continue
			}
			s.takeBuff(sink, self, follow.counter) // 计满：计数 buff 清掉，换正式的状态
		}
		target := self
		if follow.onAttacker {
			target = attacker
		}
		s.grantFollowUpBuff(sink, target, follow.buff, level, self)
	}
}

// rotateAfter 段落后移：mark 之后入汇的帧里，follow 之前的那一段挪到最后。架招后续簇
// （follow 之后入汇）要排在招架的生存值帧（mark..follow，锁内算的）之前。
func (k *frameSink) rotateAfter(mark, follow int) {
	if mark >= follow || follow >= len(k.frames) {
		return
	}
	moved := append([]combatFrame(nil), k.frames[mark:follow]...)
	n := copy(k.frames[mark:], k.frames[follow:])
	copy(k.frames[mark+n:], moved)
}

// grantFollowUpBuff 挂格挡触发的后续 buff，返回挂完后的层数（没挂＝0）。时长取逐级行
// LifeTime；首挂与「不叠层的再触发」走通用挂载簇，叠层（OverlayCount>0）的在身时再触发
// 叠一层（帧序见文件头）。没写时长的只有叠层计数 buff 挂得了（持久、靠层数办事）；其余
// 没有时长的挂不了——挂上就是永久的。效果（属性包 / 技能参数包）由通用通路带出，叠层按
// 层数放大。
func (s *Server) grantFollowUpBuff(sink *frameSink, target script.Handle, id string, level int, caster script.Handle) int {
	return s.grantFollowUpBuffFor(sink, target, id, level, caster, 0)
}

// grantFollowUpBuffFor 同 grantFollowUpBuff；durMS > 0 覆写时长（事件触发表的 DurMS 列，
// bufftrigger.go），0 取逐级行 LifeTime。
func (s *Server) grantFollowUpBuffFor(sink *frameSink, target script.Handle, id string, level int, caster script.Handle,
	durMS int) int {
	lua := s.combatLua()
	if lua.skills == nil {
		return 0
	}
	if top := lua.skills.BuffTopLevel(id); top > 0 && level > top {
		level = top // 状态只有几档、载体层数更高：按最高档挂（超了属性包取不到等级层那一份，见 skilldata.BuffTopLevel）
	}
	def, err := lua.skills.Buff(id, level)
	if err != nil {
		s.trace("stance follow-up buff %s: %v", id, err)
		return 0
	}
	if !rollBuffRatio(def.EffectRatio) {
		return 0
	}
	life := time.Duration(durMS) * time.Millisecond
	if life <= 0 {
		life = time.Duration(def.LifeTimeMS) * time.Millisecond
	}
	if life == 0 {
		if def.OverlayCount == 0 {
			s.trace("stance follow-up buff %s: 逐级行没有 LifeTime、也不叠层，挂不了", id)
			return 0
		}
		life = buffLifePersistent
	}
	var current *combatBuff
	s.withBuffs(target, func(list *[]combatBuff) {
		for i := range *list {
			if (*list)[i].id == id {
				taken := (*list)[i]
				current = &taken
			}
		}
	})
	buff := combatBuff{id: def.ID, level: level, category: def.Category, lua: def.LuaScript, caster: caster,
		overlay: def.OverlayCount}
	buffStaticOf(&buff, def)
	_, buff.casterName, _ = s.identOf(caster)
	if def.OverlayCount > 0 {
		buff.stacks = 1
	}
	if current != nil && def.OverlayCount > 0 {
		if current.slot != 0 {
			buff.slot = current.slot
		}
		buff.stacks = min(current.stacks+1, def.OverlayCount) // 叠到上限后只刷新到期
		s.stackBuff(sink, target, buff, life)
		return buff.stacks
	}
	if current != nil {
		// 不叠层：摘了重挂（官服入门 1547.511：两帧 m169 带同一个新到期时刻）。
		current.expireAt = combatNow().Add(life)
		s.withBuffs(target, func(list *[]combatBuff) {
			for i := range *list {
				if (*list)[i].id == id {
					*list = append((*list)[:i], (*list)[i+1:]...)
					break
				}
			}
		})
		m169, own := s.buffDetachCluster(target, *current)
		s.sinkBuffCluster(sink, target, m169, own, true)
	}
	_, m169, own := s.addBuff(target, buff, life, def.EffectType, def.EffectTimerMS, nil, lua.vm)
	s.sinkBuffCluster(sink, target, m169, own, false)
	return max(buff.stacks, 1)
}

// stackBuff 叠层 buff 在身时再挂一层（后续 buff）：层数 +1、到期刷新。帧序（官服队伍.pcapng
// 1102.806）：m169(2) → BufferInfoN（末段＝层数）→ 面板变化位 → 招式参数变化位。持久计数
// buff 没有到期时刻、不排到期；NPC 目标只有 m169，属性容器按新层数重算。
func (s *Server) stackBuff(sink *frameSink, target script.Handle, buff combatBuff, life time.Duration) {
	def, _ := s.combatLua().skills.Buff(buff.id, buff.level)
	if life > 0 {
		buff.expireAt = combatNow().Add(life)
	}
	if def.EffectType == 3 && def.EffectTimerMS > 0 {
		// 周期拍从头排：名义时刻同 addBuff（整倍数的那一拍与到期同刻，expireBuff 补发）。
		buff.periodMS, buff.tickAt = def.EffectTimerMS, combatNow().Add(time.Duration(def.EffectTimerMS)*time.Millisecond)
	}
	s.withBuffs(target, func(list *[]combatBuff) {
		for i := range *list {
			if (*list)[i].id == buff.id {
				(*list)[i] = buff
			}
		}
	})
	if life > 0 {
		s.after(life, func() { s.expireBuff(target, buff) })
	}
	if def.EffectType == 3 && def.EffectTimerMS > 0 {
		s.after(time.Duration(def.EffectTimerMS)*time.Millisecond, func() { s.buffTick(target, buff, def.EffectTimerMS) })
	}
	m169 := s.buffFrameFlag(buffFlagStack, target, buff)
	if target.Kind != script.KindPlayer {
		if f := s.fighterByHandle(target.ID); f != nil {
			s.syncNPCBuffAttach(f, buff)
		}
		sink.pub(m169, nil)
		return
	}
	pl := s.playerByKey(target.ID)
	if pl == nil {
		return
	}
	own := s.buffAttachOwnFrames(pl, &buff) // 面板变化位 → 招式参数变化位 → 槽串帧
	if n := len(own); n > 0 && buff.slot != 0 {
		own = append([][]byte{own[n-1]}, own[:n-1]...) // 槽串帧提到最前
	}
	s.sinkBuffCluster(sink, target, m169, own, true)
}

// ---- 规则：分类与后续 buff 的解析 ----

// stanceKind 一个架招主 buff 的类别（文件头）。
type stanceKind uint8

const (
	stanceNone   stanceKind = iota // 打击类：不进架招分支
	stanceState                    // 状态型：出招给自己挂同名 buff
	stanceEffect                   // 效果型：同名 buff 是格挡成功才挂的效果
)

func (k stanceKind) String() string {
	switch k {
	case stanceState:
		return "状态型"
	case stanceEffect:
		return "效果型"
	default:
		return "打击类"
	}
}

// stanceRule 一个架招主 buff的规则；没有后续 buff 时 reason 记原因（留痕 / 清单）。
type stanceRule struct {
	kind    stanceKind
	follows []stanceFollow
	reason  string
	via     string // 解析依据：点名 / 计数 / 对得上 / 同名 / 计数 buff / 主 buff 描述 / 核实表
}

// stanceRules 全量架招的规则，按数据根缓存。
type stanceRules struct {
	texts     map[string]*stanceBuffText // buff 文案
	skillText map[string]*stanceBuffText // 招式文案
	rules     map[string]*stanceRule     // 主 buff → 规则
	states    map[string]bool            // 状态型的主 buff
	effects   map[string]bool            // 效果型的主 buff
}

func (r *stanceRules) ruleOf(main string) *stanceRule {
	if rule := r.rules[main]; rule != nil {
		return rule
	}
	return &stanceRule{}
}

var stanceRuleCache struct {
	mu    sync.Mutex
	roots string
	rules *stanceRules
}

// resetStanceRules 丢掉缓存（测试缝：换了文案表后重新解析）。
func resetStanceRules() {
	stanceRuleCache.mu.Lock()
	stanceRuleCache.roots, stanceRuleCache.rules = "", nil
	stanceRuleCache.mu.Unlock()
}

// stanceTextsOverride 文案表取面的替换点（测试缝；线上恒 nil，走 loadStanceTexts）。
var stanceTextsOverride func(catalog *skilldata.Catalog) (buffs, skills map[string]*stanceBuffText)

// stanceRulesOf 取（或首用时装）全量架招的规则。
func (s *Server) stanceRulesOf() *stanceRules {
	roots := strings.Join(skillDataRoots(), "\x00")
	stanceRuleCache.mu.Lock()
	defer stanceRuleCache.mu.Unlock()
	if stanceRuleCache.roots == roots && stanceRuleCache.rules != nil {
		return stanceRuleCache.rules
	}
	rules := &stanceRules{rules: map[string]*stanceRule{}, states: map[string]bool{}, effects: map[string]bool{}}
	for main, fixed := range stanceManual {
		fixed.via = "核实表"
		rules.rules[main] = &fixed
	}
	if catalog := s.skillCatalog(); catalog != nil {
		if override := stanceTextsOverride; override != nil {
			rules.texts, rules.skillText = override(catalog) // 测试缝：数据根没有文案表时由用例给
		} else {
			rules.texts, rules.skillText = s.loadStanceTexts(catalog)
		}
		for main, skills := range stanceMains(catalog) {
			if _, fixed := rules.rules[main]; fixed {
				continue
			}
			rules.rules[main] = classifyStance(catalog, rules.texts, rules.skillText, main, skills)
		}
	}
	for main, rule := range rules.rules {
		switch rule.kind {
		case stanceState:
			rules.states[main] = true
		case stanceEffect:
			rules.effects[main] = true
		}
	}
	stanceRuleCache.roots, stanceRuleCache.rules = roots, rules
	return rules
}

// stanceMains 带同名 buff 的架招：主 buff → 用它的招式（StanceSkillIDs 的次序）。
func stanceMains(catalog *skilldata.Catalog) map[string][]string {
	mains := map[string][]string{}
	for _, skill := range catalog.StanceSkillIDs() {
		if main, ok := stanceMainBuffOf(catalog, skill); ok {
			mains[main] = append(mains[main], skill)
		}
	}
	return mains
}

// loadStanceTexts 架招的文案表：buff 的显示名与描述（string_buff_desc.idres）、招式的描述
// （string_skill_desc.idres），只留用得上的条目。数据根没有 text/chineses（仓内 testdata
// 就没有）两个都是 nil——此后只有 stanceManual 表里的架招有后续 buff。
func (s *Server) loadStanceTexts(catalog *skilldata.Catalog) (buffs, skills map[string]*stanceBuffText) {
	wantBuffs, wantSkills := map[string]bool{}, map[string]bool{}
	for main, list := range stanceMains(catalog) {
		wantBuffs[main] = true
		prefixes := []string{main + "_"}
		if base, ok := strings.CutPrefix(main, "buf_wuji_"); ok && catalog.BuffExists("buf_"+base) {
			prefixes = append(prefixes, "buf_"+base+"_") // 后续 buff 在本体族里的（stanceFamily）
		}
		for _, prefix := range prefixes {
			for _, id := range catalog.BuffIDsWithPrefix(prefix) {
				wantBuffs[id] = true
			}
		}
		for _, skill := range list {
			wantSkills[skill] = true
		}
	}
	for _, root := range skillDataRoots() {
		dir := filepath.Join(root, "text", "chineses")
		path := filepath.Join(dir, "string_buff_desc.idres")
		if info, err := res.Stat(path); err != nil || info.IsDir() {
			continue
		}
		buffs = scanStanceTexts(path, wantBuffs)
		skills = scanStanceTexts(filepath.Join(dir, "string_skill_desc.idres"), wantSkills)
		s.trace("stance texts loaded from %s（buff %d / %d，招式 %d / %d）", root, len(buffs), len(wantBuffs),
			len(skills), len(wantSkills))
		break
	}
	return buffs, skills
}

// scanStanceTexts 一遍扫文案表，只取 want 里的条目的显示名与各层描述（desc_<ID>_<层>）。
// 键不分大小写匹配（表里 CS_ / cs_ 混写，botconfig.go botIDresSubset 同口径）。
func scanStanceTexts(path string, want map[string]bool) map[string]*stanceBuffText {
	data, err := sharedata.ReadTextFile(path)
	if err != nil {
		return nil
	}
	lower := make(map[string]string, len(want))
	for id := range want {
		lower[strings.ToLower(id)] = id
	}
	table := map[string]*stanceBuffText{}
	entry := func(id string) *stanceBuffText {
		if table[id] == nil {
			table[id] = &stanceBuffText{descs: map[int]string{}}
		}
		return table[id]
	}
	for len(data) > 0 {
		line := data
		if end := bytes.IndexByte(data, '\n'); end >= 0 {
			line, data = data[:end], data[end+1:]
		} else {
			data = nil
		}
		key, value, found := bytes.Cut(line, []byte("="))
		if !found {
			continue
		}
		name := strings.TrimSpace(string(key))
		text := strings.TrimSpace(stancePlain(string(value)))
		// 没写的条目值就是键自己（desc_buf_CS_wd_qfjf05_0=desc_buf_CS_wd_qfjf05_0），或指向
		// 另一个没写的键。
		if text == "" || strings.EqualFold(text, name) || (strings.HasPrefix(name, "desc_") && strings.HasPrefix(text, "desc_")) {
			continue
		}
		if id, ok := lower[strings.ToLower(name)]; ok && want[id] {
			entry(id).name = text
			continue
		}
		rest, isDesc := strings.CutPrefix(name, "desc_")
		if !isDesc {
			continue
		}
		cut := strings.LastIndexByte(rest, '_')
		if cut <= 0 {
			continue
		}
		id, ok := lower[strings.ToLower(rest[:cut])]
		if !ok || !want[id] {
			continue
		}
		level := 0
		for _, c := range rest[cut+1:] {
			if c < '0' || c > '9' {
				level = -1
				break
			}
			level = level*10 + int(c-'0')
		}
		if level >= 0 && level <= 64 {
			entry(id).descs[level] = text
		}
	}
	return table
}

var (
	stanceTagRe   = regexp.MustCompile(`<[^>]*>`)
	stanceSpaceRe = regexp.MustCompile(`\s+`)
)

// stancePlain 文案去标签、解实体、连续空白并成一个空格（<font color=…>名字</font><br/>描述
// →「名字 描述」）。
func stancePlain(text string) string {
	plain := html.UnescapeString(stanceTagRe.ReplaceAllString(strings.ReplaceAll(text, "<br", " <br"), " "))
	return strings.TrimSpace(stanceSpaceRe.ReplaceAllString(plain, " "))
}

// classifyStance 按数据与招式描述给一个架招主 buff 定类、解析后续 buff（文件头）。
func classifyStance(catalog *skilldata.Catalog, texts, skillText map[string]*stanceBuffText, main string, skills []string) *stanceRule {
	var self []string
	for _, skill := range skills {
		def, err := catalog.RowDefinition(skill, 1)
		if err == nil && stanceIsSelf(def) {
			self = append(self, skill)
		}
	}
	if len(self) == 0 {
		return &stanceRule{kind: stanceNone, reason: "打击类（格挡反击）：判定帧打目标，不进架招分支"}
	}
	desc := stanceSkillDesc(skillText, main, self)
	timed := false
	if def, err := catalog.Buff(main, 1); err == nil && def.LifeTimeMS > 0 {
		timed = true
	}
	if timed && desc != "" {
		// 效果型：格挡成功那句里点名给了同名 buff（「招架成功时，自身获得“风飞”状态」↔ 带时限的
		// buf_CS_th_bhcs05 风飞），或者描述里压根没有出招时进入状态的句子（山劲、九思）。反守为攻
		// 那一类有「使自身进入“X”状态」的句子、格挡那句说的是反击——状态型。
		if _, named := stanceParryNames(desc, stanceMainName(main, texts)); named || !stanceCastState(desc) {
			return &stanceRule{kind: stanceEffect, via: "同名·格挡成功才给",
				follows: []stanceFollow{{buff: main, onAttacker: stanceEffectOnAttacker(main, texts, desc)}}}
		}
	}
	rule := &stanceRule{kind: stanceState}
	follows, why, via, informed := stanceSkillFollows(catalog, texts, main, desc)
	switch {
	case len(follows) > 0:
		rule.follows, rule.via = follows, via
	case informed:
		// 招式描述已经把格挡后该发生什么说清了：解析不出就是真没有（反击 / 数值效果 /
		// 点名的状态不在数据里），不退回主 buff 描述去猜。
		rule.reason = why
	default:
		if follow, ok := resolveStanceFollowUp(catalog, texts, main); ok {
			rule.follows, rule.via = []stanceFollow{follow}, "主 buff 描述"
		} else {
			rule.reason = why
		}
	}
	return rule
}

// stanceSkillDesc 一个架招主 buff 的招式描述：本体招式的优先（武技 / 形态行的描述常在本体
// 上追加文字），没有再取用它的招式里第一个有的。
func stanceSkillDesc(skillText map[string]*stanceBuffText, main string, skills []string) string {
	for _, skill := range append([]string{strings.TrimPrefix(main, "buf_")}, skills...) {
		if text := skillText[skill]; text != nil {
			if desc := text.desc(1); desc != "" {
				return desc
			}
		}
	}
	return ""
}

var (
	// 触发词：「招架 / 格挡 / 抵挡」后面必须紧跟这些字之一才是「格挡成功」的触发
	// （招架成功 / 招架时 / 处于招架状态被敌人攻击时…）；诗词与说明里的不算——「横刀格挡，
	// 借力弹刃」「无视招架拉近敌方」「招架耐力」「格挡记数」。前面的 未 / 非 / 不 / 取消
	// 另判（stanceTriggerAt）。
	stanceTriggerRe = regexp.MustCompile(`(招架|格挡|抵挡)(成|状|时|敌|后|对|攻|则|都|住|目|有|为|获|使|反|来)`)
	// 一句的边界；句内分号的两侧是两段陈述；分句的边界。
	stanceSentenceRe  = regexp.MustCompile(`[。！!？?\n]+`)
	stanceSegmentRe   = regexp.MustCompile(`[；;]`)
	stanceClauseRe    = regexp.MustCompile(`[，、：,]`)
	stanceContinuRe   = regexp.MustCompile(`^\s*(同时|并且|并|且|额外|也|还有|再|另外)`)
	stanceCountRe     = regexp.MustCompile(`^(招架|格挡|抵挡)[^，。；：]{0,4}?(\d+|[一二三四五六七八九十两]+)次`)
	stanceSecondsRe   = regexp.MustCompile(`(\d+)\s*(?:秒|s)`) // 「持续 10 秒」「持续15s」
	stanceStacksRe    = regexp.MustCompile(`(\d+)\s*层`)
	stanceCounterRe   = regexp.MustCompile(`计次|计数`)
	stanceVerbRe      = regexp.MustCompile(`添加|获得|叠加|激活|激发|赋予|传递|传送|打入|积攒|积蓄|汲取|进入|陷入|使|令|让`)
	stanceCondRe      = regexp.MustCompile(`若|如果|当|处于|存在|叠加至|叠加到|叠满|叠至|叠加\d+层[后时]|叠加[一二三四五六七八九十]+层[后时]|爆发|之后|结束后|暴击|则不|不再`)
	stanceCastStateRe = regexp.MustCompile(`(进入|添加|获得)[^，。；：]{0,8}?[“"]?([^”"：:，。；（(【\s]{1,14})[”"]?\s*(状态|意境|架势)`)
	// 对敌人做即时动作的词（驱散增益 / 削怒气）：没有对应的 buff 可挂，也不拿族里同名的
	// 那个去凑。
	stanceDrainRe = regexp.MustCompile(`清除|消减|削减`)
	// 防反反击类：格挡后的效果是反击。
	stanceCounterLikeRe = regexp.MustCompile(`反击|反守为攻|拆解敌招`)
	// 没带引号的状态名：「进入 泣血 状态」「获得 五行汇聚 状态」。
	stanceStateNameRe = regexp.MustCompile(`(?:添加|获得|叠加|激活|激发|赋予|进入|陷入|积攒|积蓄)[^，。；：“”\s]{0,4}\s*([^，。；：“”、\s]{2,10})\s*状态`)
	// 效果描述用词。
	stanceEffectRe = regexp.MustCompile(`状态|获得|添加|提升|提高|降低|增加|减少|进入|无法|抵御|抵挡|激发|点燃|叠加|一层|令|使`)
	// 指代敌人的词里，点明是「吃这一下的人」的：攻击者 / 敌人 / 目标 / 之敌 / 来敌。对方 / 对手
	// 常指被招架的那一方（「借对方之力」），不算数。
	stanceEnemyRe = regexp.MustCompile("攻击者|敌人|敌方|目标|之敌|来敌")
	// 「招架 / 格挡成功」那一句里指代对方的词；指代自己的词。
	stanceOtherRe = regexp.MustCompile("目标|对方|对手|攻击者|敌人|敌方|之敌|来敌")
	stanceSelfRe  = regexp.MustCompile("自身|自己")
	stanceWordRe  = regexp.MustCompile("目标|对方|对手|攻击者|敌人|敌方|之敌|来敌|自身|自己")
	// 括号注释与【招式名】：不属于触发句的本体。
	stanceParenRe   = regexp.MustCompile(`[（(][^（）()]*[）)]`)
	stanceBracketRe = regexp.MustCompile(`[【\[][^】\]]*[】\]]`)
	// 内部标记 buff：调息 / 内置冷却 / 计时 / NPC 用的同名副本——不是格挡触发的效果
	// （_mark 结尾的有真状态，如 buf_CS_em_lbc05_hide_mark「离多会少」）。
	stanceMarkIDRe   = regexp.MustCompile(`_(cd|cd\d+|npc|jt)$`)
	stanceMarkTextRe = regexp.MustCompile("调息|冷却|CD|计时")
)

// stanceTriggerAt text 里第一个「格挡成功」触发的字节下标（规则见 stanceTriggerRe）；
// 前面是 未 / 非 / 不 / 取消 的（「未招架」「取消招架」）不算。没有返回 -1。
func stanceTriggerAt(text string) int {
	for _, m := range stanceTriggerRe.FindAllStringIndex(text, -1) {
		prev, _ := utf8.DecodeLastRuneInString(text[:m[0]])
		if strings.ContainsRune("未非不", prev) || strings.HasSuffix(text[:m[0]], "取消") {
			continue
		}
		return m[0]
	}
	return -1
}

// stanceTriggerTail 招式描述里第一个触发句：从触发词起到句末（括号注释与【招式名】已
// 去掉）。没有返回空。
func stanceTriggerTail(desc string) string {
	for _, raw := range stanceSentenceRe.Split(desc, -1) {
		sentence := stanceStrip(raw)
		if at := stanceTriggerAt(sentence); at >= 0 {
			return sentence[at:]
		}
	}
	return ""
}

// stanceStrip 去掉括号注释（…）与【招式名】——那是补充说明，不是触发句的本体。引号内侧的
// 空白一并去掉（表里常写成「“ 混元 ”之气」，按「“X”」找名字才找得到）。
func stanceStrip(text string) string {
	for {
		next := stanceBracketRe.ReplaceAllString(stanceParenRe.ReplaceAllString(text, ""), "")
		if next == text {
			break
		}
		text = next
	}
	return strings.NewReplacer("“ ", "“", " ”", "”", "“\u3000", "“", "\u3000”", "”", "\" ", "\"", " \"", "\"").Replace(text)
}

// stanceCastState 招式描述里有没有「出招时就进入的状态」（第一个触发词之前写了「使自身进入
// “X” 状态」）。有＝同名 buff 是出招挂的状态（反守为攻那一类）；带时限、又没有这句的＝
// 效果型（文件头）。
func stanceCastState(desc string) bool {
	prefix := desc
	if at := stanceTriggerAt(desc); at >= 0 {
		prefix = desc[:at]
	}
	if !strings.Contains(prefix, "自身") && !strings.Contains(prefix, "自己") {
		return false
	}
	return stanceCastStateRe.MatchString(prefix)
}

// stanceParryNames 格挡成功的那一句里是不是点名给了这个状态（「招架成功时，自身获得“风飞”
// 状态」）；给了的话挂给谁。
func stanceParryNames(desc, name string) (onAttacker, found bool) {
	if name == "" {
		return false, false
	}
	for _, clause := range stanceClauseRe.Split(stanceTriggerTail(desc), -1) {
		if !strings.Contains(clause, name) {
			continue
		}
		if onAttacker, ok := stanceClauseTarget(clause, name); ok {
			return onAttacker, true
		}
	}
	return false, false
}

// stanceMainName 主 buff 的显示名（去掉括号注释，便于在描述里找）；没有文案返回空。
func stanceMainName(main string, texts map[string]*stanceBuffText) string {
	if mine := texts[main]; mine != nil {
		return stanceParenRe.ReplaceAllString(mine.name, "")
	}
	return ""
}

// stanceEffectOnAttacker 效果型的同名 buff 挂给谁：触发句里点名它的那个分句写的是对方还是
// 自身；没点名看整句。
func stanceEffectOnAttacker(main string, texts map[string]*stanceBuffText, desc string) bool {
	if onAttacker, found := stanceParryNames(desc, stanceMainName(main, texts)); found {
		return onAttacker
	}
	tail := stanceTriggerTail(desc)
	return stanceOtherRe.MatchString(tail) && !stanceSelfRe.MatchString(tail)
}

// stanceNamed 族内一个可当后续 buff 的候选。
type stanceNamed struct {
	id      string
	name    string // 显示名（去掉括号注释，便于在描述里找）
	raw     string // 显示名原文
	lifeMS  int
	overlay int
}

// stanceFamily 主 buff 的族内 buff（buf_<主>_…）：调息 / 冷却 / 计时标记与 NPC 用的副本不算；
// 既没时长也不叠层的也不算（挂上就是永久的）。named＝还有显示名的（能在描述里点名找到）。
// 武技变体自己的主 buff（buf_wuji_<招式>）族里往往什么都没有，后续 buff 在本体的族里
// （buf_wuji_CS_gm_ynsxj07「小径轻荫」→ 本体族里的 buf_CS_gm_ynsxj07_01「柳荫」）：一并找。
func stanceFamily(catalog *skilldata.Catalog, texts map[string]*stanceBuffText, main string) (all, named []stanceNamed) {
	prefixes := []string{main + "_"}
	if base, ok := strings.CutPrefix(main, "buf_wuji_"); ok && catalog.BuffExists("buf_"+base) {
		prefixes = append(prefixes, "buf_"+base+"_")
	}
	seen := map[string]bool{}
	for _, prefix := range prefixes {
		for _, id := range catalog.BuffIDsWithPrefix(prefix) {
			if seen[id] {
				continue
			}
			seen[id] = true
			def, err := catalog.Buff(id, 1)
			if err != nil || stanceMarkIDRe.MatchString(id) {
				continue
			}
			text := texts[id]
			if text != nil && (stanceMarkTextRe.MatchString(text.name) || stanceMarkTextRe.MatchString(text.desc(1))) {
				continue
			}
			if def.LifeTimeMS <= 0 && def.OverlayCount == 0 {
				continue
			}
			item := stanceNamed{id: id, lifeMS: def.LifeTimeMS, overlay: def.OverlayCount}
			all = append(all, item)
			if text != nil && text.name != "" {
				item.name, item.raw = stanceParenRe.ReplaceAllString(text.name, ""), text.name
				named = append(named, item)
			}
		}
	}
	return all, named
}

// stanceHit 触发句里点名到的一个族内 buff。
type stanceHit struct {
	cand       stanceNamed
	onAttacker bool
	quoted     bool // 名字带引号（“X”）：点得准
	fuzzy      bool // 引号里的状态名是 buff 显示名的一段（「混元」之气 ↔ 凝神混元）
}

// stanceHits 分句里「动词 → 状态名」点名到的族内 buff。名字得紧挨在给状态的动作词前后
// （「击退自身同时为攻击者添加“蝶舞”」里的「击退」离动词远，不算）；挂给谁看动词旁边写的
// 是对方还是自身。
func stanceHits(clause string, named []stanceNamed) []stanceHit {
	if !stanceVerbRe.MatchString(clause) {
		return nil
	}
	var hits []stanceHit
	exact := map[string]bool{}
	for _, cand := range named {
		exact[cand.name] = true
	}
	for _, cand := range named {
		key, fuzzy := cand.name, false
		quoted := strings.Contains(clause, "“"+key+"”") || strings.Contains(clause, "\""+key+"\"")
		if !strings.Contains(clause, key) {
			// 族里没有与引号里的状态名同名的，但有名字带着它的（「添加1层“混元”之气」↔
			// 凝神混元）。族里有同名的就不这样凑（「“龙威”」不去认「龙威虎震」）。
			for _, token := range stanceQuoteRe.FindAllString(clause, -1) {
				token = strings.TrimSpace(strings.Trim(token, "“”\""))
				if utf8.RuneCountInString(token) >= 2 && !exact[token] && strings.Contains(cand.name, token) {
					key, fuzzy, quoted = token, true, true
					break
				}
			}
			if !fuzzy {
				continue
			}
		}
		if utf8.RuneCountInString(key) < 2 && !quoted {
			continue // 单字名（权 / 威 / 逆）没有引号时太容易误中
		}
		if onAttacker, ok := stanceClauseTarget(clause, key); ok {
			hits = append(hits, stanceHit{cand: cand, onAttacker: onAttacker, quoted: quoted, fuzzy: fuzzy})
		}
	}
	return hits
}

func stanceFirstWord(text string) string {
	return stanceWordRe.FindString(text)
}

func stanceLastWord(text string) string {
	words := stanceWordRe.FindAllString(text, -1)
	if len(words) == 0 {
		return ""
	}
	return words[len(words)-1]
}

// stanceClauseTarget 分句里「动词 → 状态名」这一处写的是挂给谁（攻击者 / 自身）。名字在动词
// 后：先看动词前（同一分句里）最近的指代词，没有再看名字后；名字在动词前：看动词后。都没
// 有看整个分句。found＝这个名字确实挨着一个给状态的动作词。
func stanceClauseTarget(clause, name string) (onAttacker, found bool) {
	clause = stanceUnparried(clause)
	verbs := stanceVerbRe.FindAllStringIndex(clause, -1)
	other, self := false, false
	note := func(word string) {
		switch {
		case word == "":
			self = true
		case stanceOtherRe.MatchString(word):
			other = true
		default:
			self = true
		}
	}
	for at := 0; ; {
		n := strings.Index(clause[at:], name)
		if n < 0 {
			break
		}
		n += at
		end := n + len(name)
		at = end
		for _, verb := range verbs {
			v, vEnd := verb[0], verb[1]
			after := n >= vEnd && utf8.RuneCountInString(clause[vEnd:n]) <= 6
			before := end <= v && utf8.RuneCountInString(clause[end:v]) <= 4
			if !after && !before {
				continue
			}
			found = true
			word := ""
			switch {
			case after:
				if word = stanceLastWord(clause[:v]); word == "" {
					word = stanceFirstWord(clause[end:])
				}
			default:
				word = stanceFirstWord(clause[vEnd:])
			}
			if word == "" {
				word = stanceFirstWord(clause)
			}
			note(word)
		}
	}
	return other && !self, found
}

// stanceNumber 「15」「十五」「三」「二十」→ 数值（认不出的返回 0）。
func stanceNumber(text string) int {
	if n, err := strconv.Atoi(text); err == nil {
		return n
	}
	digits := []rune("一二三四五六七八九")
	digit := func(r rune) int {
		if r == '两' {
			return 2
		}
		for i, d := range digits {
			if d == r {
				return i + 1
			}
		}
		return 0
	}
	n, tens := 0, false
	for _, r := range text {
		d := digit(r)
		switch {
		case r == '十':
			n = max(n, 1) * 10
			tens = true
		case d == 0:
			return 0
		case tens:
			n += d
		default:
			n = n*10 + d
		}
	}
	return n
}

func stanceNumbers(re *regexp.Regexp, text string) map[int]bool {
	out := map[int]bool{}
	for _, m := range re.FindAllStringSubmatch(text, -1) {
		if n, err := strconv.Atoi(m[1]); err == nil {
			out[n] = true
		}
	}
	return out
}

// stanceMask 把不参与条件判断的字换成「□」，位置不变：引号里的、括号注释里的、族内 buff 显示名
// 里的（「虚怀若谷」里有个「若」字，不是条件）。
func stanceMask(text string, named []stanceNamed) string {
	runes := []rune(text)
	hide := make([]bool, len(runes))
	depth, closing := 0, rune(0)
	for i, r := range runes {
		switch {
		case closing != 0:
			hide[i] = true
			if r == closing {
				closing = 0
			}
		case r == '“' || r == '「' || r == '『':
			closing, hide[i] = map[rune]rune{'“': '”', '「': '」', '『': '』'}[r], true
		case r == '"':
			closing, hide[i] = '"', true
		case r == '（' || r == '(' || r == '【' || r == '[':
			depth++
			hide[i] = true
		case r == '）' || r == ')' || r == '】' || r == ']':
			depth = max(depth-1, 0)
			hide[i] = true
		default:
			hide[i] = depth > 0
		}
	}
	for _, cand := range named {
		if utf8.RuneCountInString(cand.name) < 2 {
			continue
		}
		for at := 0; ; {
			n := strings.Index(text[at:], cand.name)
			if n < 0 {
				break
			}
			n += at
			end := n + len(cand.name)
			at = end
			for k := utf8.RuneCountInString(text[:n]); k < utf8.RuneCountInString(text[:end]); k++ {
				hide[k] = true
			}
		}
	}
	for i := range runes {
		if hide[i] {
			runes[i] = '□'
		}
	}
	return string(runes)
}

// stanceCondAt 第一个条件词的位置（按字计；口径见 stanceMask）。没有返回 -1。
func stanceCondAt(text string, named []stanceNamed) int {
	masked := stanceMask(text, named)
	if at := stanceCondRe.FindStringIndex(masked); at != nil {
		return utf8.RuneCountInString(masked[:at[0]])
	}
	return -1
}

// stanceCutCond 一句原文里第一个条件词之前的部分：后面的数字（「叠满 9 层后触发… 7 秒内
// 防御降低」）说的是爆发出来的那个状态，不是每次格挡给的。括号里的条件词不算（「（受影响
// 目标 2 秒内不会重复触发）」），括号里的秒数 / 层数留在外面用得上。
func stanceCutCond(raw string, named []stanceNamed) string {
	if at := stanceCondAt(raw, named); at >= 0 {
		return string([]rune(raw)[:at])
	}
	return raw
}

// stanceTargetWord 挂给谁：点明了吃这一下的人（攻击者 / 敌人 / 目标）且没点自己 → 攻击者；
// 点了自己且没点敌人 → 自身；只有「对方 / 对手」或什么都没点 → 不表态（ok=false）。
func stanceTargetWord(text string) (onAttacker, ok bool) {
	enemy, self := stanceEnemyRe.MatchString(text), stanceSelfRe.MatchString(text)
	switch {
	case enemy && !self:
		return true, true
	case self && !enemy:
		return false, true
	}
	return false, false
}

// stanceParriedRe 触发句开头「招架 / 格挡 X（的）攻击」里的 X：被招架的那一方，是这句的主语。
var stanceParriedRe = regexp.MustCompile(`^(招架|格挡|抵挡)(成功|住|状态)?(目标|对方|对手|敌人|敌方)(的)?攻击`)

// stanceUnparried 把触发句开头「招架 / 格挡 X 攻击」里的 X 抹掉（位置不变）：X 是被招架的一方、
// 这句的主语，不是效果的接受者（「招架目标攻击都会令防御更加坚不可摧」说的是自己更硬）。动词
// 后面跟着指代他的「其 / 之」时除外（「格挡敌方攻击时使其“不虚不实”」是给他的），不抹。
func stanceUnparried(clause string) string {
	m := stanceParriedRe.FindStringSubmatchIndex(clause)
	if m == nil {
		return clause
	}
	for _, verb := range stanceVerbRe.FindAllStringIndex(clause, -1) {
		if rest := clause[verb[1]:]; strings.HasPrefix(rest, "其") || strings.HasPrefix(rest, "之") {
			return clause
		}
	}
	return clause[:m[6]] + strings.Repeat("　", utf8.RuneCountInString(clause[m[6]:m[7]])) + clause[m[7]:]
}

// stanceOnAttacker 靠数据认下的后续 buff（没被点名）挂给谁。same＝这个 buff 与主 buff 同名
// （一毛不拔 / 野球拳·伍）：它是出招人自己的状态，只有触发词后第一个分句点明了「目标 /
// 攻击者」才给攻击者（「攻击无视目标招架减免」那样的不算）。否则（对得上秒数 / 层数的）：
// 触发词所在的分句先说（「招架成功后会震酥敌人」），再往后找第一个点明了的分句。都没点给
// 自己。
func stanceOnAttacker(tail string, same bool) bool {
	parts := stanceClauseRe.Split(stanceSegmentRe.Split(tail, -1)[0], -1)
	parts[0] = stanceUnparried(parts[0])
	headTarget, headOK := stanceTargetWord(parts[0])
	if !same && headOK {
		return headTarget
	}
	for _, part := range parts[min(1, len(parts)-1):] {
		if onAttacker, ok := stanceTargetWord(strings.TrimSpace(part)); ok {
			return onAttacker
		}
		if same {
			break
		}
	}
	return headTarget
}

// stanceNamesUnknown 触发句里点名给了、族里却没有的状态（「为自身添加“离苦”状态」「自身进入
// 泣血 状态」）：有就说明格挡给的是那个状态，不是族里别的什么。名字与族内 buff 的显示名
// 互为一段的算有（「血衣」↔ 血衣加身）。
func stanceNamesUnknown(tail string, named []stanceNamed) bool {
	tokens := []string{}
	for _, quote := range stanceQuoteRe.FindAllString(tail, -1) {
		tokens = append(tokens, strings.Trim(quote, "“”\""))
	}
	for _, m := range stanceStateNameRe.FindAllStringSubmatch(tail, -1) {
		tokens = append(tokens, m[1])
	}
	for _, token := range tokens {
		if utf8.RuneCountInString(token) < 2 {
			continue
		}
		known := false
		for _, cand := range named {
			if strings.Contains(cand.name, token) || strings.Contains(token, cand.name) {
				known = true
				break
			}
		}
		if !known {
			return true
		}
	}
	return false
}

// stanceHasEffect 触发句（已截到第一个条件词）里除了触发词本身还有没有效果描述。
func stanceHasEffect(head string) bool {
	return stanceEffectRe.MatchString(head)
}

// stanceSkillFollows 按招式描述解析格挡触发的后续 buff。informed＝描述里有「格挡成功」的
// 触发句（这种描述已经把格挡后该发生什么说清了，解析不出就是真没有，不再退回主 buff
// 描述去猜）。
//
// 规则：
//
//	点名   触发句里带「添加 / 获得 / 传递…」的分句点名的族内状态（挂给谁看动词旁边写的是
//	       对方还是自身）。分号两侧、分句之间是两段陈述；点到状态之后，后面只有「同时…」
//	       这样的续句或新的触发句才算数（其余是那个状态的说明）；带条件的分句从条件起
//	       截断（「格挡成功3层后爆发…」的「定身」不是每次都给）。
//	计数   「招架成功 N 次后」：每次格挡先叠族里的计数 buff，叠满 N 层才给点名的状态。
//	对得上 没点名的族内 buff，时长对得上触发句里的秒数、层数对得上「可叠加 N 层」，且这样
//	       的恰有一个；或与主 buff 同名、带时长的恰有一个。触发句写的是即时动作 / 数值效果
//	       （清除增益、回蓝、反伤、附加伤害）的不认。
func stanceSkillFollows(catalog *skilldata.Catalog, texts map[string]*stanceBuffText, main, desc string) (follows []stanceFollow, why, via string, informed bool) {
	if desc == "" {
		return nil, "没有招式描述", "", false
	}
	all, named := stanceFamily(catalog, texts, main)
	type pick struct {
		hit  stanceHit
		rank int // 0 时长对得上这句里的秒数；1 名字带引号；2 其余；3 名字只对上一段
	}
	byName := map[string]pick{}
	var order []string
	var vias []string // 用上的规则
	triggered, counting := false, false
	firstTail, firstSeconds, firstStacks := "", map[int]bool{}, map[int]bool{}
	for _, raw := range stanceSentenceRe.Split(desc, -1) {
		sentence := stanceStrip(raw)
		at := stanceTriggerAt(sentence)
		if at < 0 {
			continue
		}
		body := sentence[at:]
		seconds := stanceNumbers(stanceSecondsRe, stanceCutCond(raw, named)) // 原句到第一个条件词为止：括号里的「持续 N 秒」也算
		if firstTail == "" {
			effectText := stanceCutCond(raw, named)
			firstTail, firstSeconds, firstStacks = body, stanceNumbers(stanceSecondsRe, effectText), stanceNumbers(stanceStacksRe, effectText)
		}
		triggered = true
		if m := stanceCountRe.FindStringSubmatch(body); m != nil && stanceNumber(m[2]) > 0 {
			counting = true
			follow := stanceFollow{needs: stanceNumber(m[2])}
			for _, cand := range named {
				if stanceCounterRe.MatchString(cand.raw) {
					follow.counter, follow.buff = cand.id, cand.id
					break
				}
			}
			if follow.counter == "" {
				continue
			}
			// 叠满后给的状态：这句里点名的。触发词和它在同一个分句里时（「格挡成功3次可获得
			// 一层榴花妖状态」）从「N 次」之后找。
			clauses := stanceClauseRe.Split(stanceSegmentRe.Split(body, -1)[0], -1)
			for i := range clauses {
				clause := clauses[i]
				if i == 0 && len(clause) >= len(m[0]) {
					clause = clause[len(m[0]):]
				}
				if hits := stanceHits(clause, named); len(hits) > 0 {
					follow.buff, follow.onAttacker = hits[0].cand.id, hits[0].onAttacker
					break
				}
			}
			follows = append(follows, follow)
			vias = append(vias, "计数")
			continue
		}
		// 触发词前面（同一句里）带条件的（「同时激活全部武技则不再获得离苦，变更为：格挡成功时…」）：
		// 这句说的还是那个条件下的事。
		blocked, hitSeen := stanceCondAt(sentence[:at], named) >= 0, false
		for si, segment := range stanceSegmentRe.Split(body, -1) {
			for ci, clause := range stanceClauseRe.Split(segment, -1) {
				isTrigger := stanceTriggerAt(clause) >= 0
				if ci == 0 && si > 0 && isTrigger {
					blocked = false // 分号后另起一句
				}
				if blocked {
					continue
				}
				trimmed := strings.TrimSpace(clause)
				if hitSeen && !isTrigger && !stanceContinuRe.MatchString(trimmed) {
					continue // 已经点到状态了：后面是那个状态的说明
				}
				if cut := stanceCondAt(trimmed, named); cut >= 0 {
					clause = string([]rune(trimmed)[:cut]) // 带条件的分句：只认条件之前的那一段
					blocked = true
				}
				hits := stanceHits(clause, named)
				for _, hit := range hits {
					rank := 2
					switch {
					case hit.fuzzy:
						rank = 3
					case seconds[hit.cand.lifeMS/1000]:
						rank = 0
					case hit.quoted:
						rank = 1
					}
					// 同名的几个（_01 / _02 都叫「血刃」）只留最好的一个；平手留 ID 小的。
					if best, seen := byName[hit.cand.name]; seen && (rank > best.rank || rank == best.rank && hit.cand.id >= best.hit.cand.id) {
						continue
					} else if !seen {
						order = append(order, hit.cand.name)
					}
					byName[hit.cand.name] = pick{hit: hit, rank: rank}
				}
				hitSeen = hitSeen || len(hits) > 0
				if blocked {
					break
				}
			}
		}
	}
	// 名字是另一个名字的一段的，是误中（「惊天势」里的「惊天」、「逍遥自恃」里的「逍遥」）。
	// 那个长的得是自己被点名的（不是「凝神」被点名、「凝神混元」只是名字带着它）。
	for other := range byName {
		for name, best := range byName {
			if other != name && !best.hit.fuzzy && strings.Contains(name, other) {
				delete(byName, other)
				break
			}
		}
	}
	for _, name := range order {
		if best, ok := byName[name]; ok {
			follows = append(follows, stanceFollow{buff: best.hit.cand.id, onAttacker: best.hit.onAttacker})
		}
	}
	if len(follows) > 0 {
		vias = append(vias, "点名") // 走到这里，已有的只可能是点名的
	}
	picked := map[string]bool{}
	for _, follow := range follows {
		picked[follow.buff] = true
	}
	if triggered && !counting {
		// 没点名的只有「数据与文字对得上」才认：还没点名的族内 buff 里，时长对得上触发句里的
		// 秒数、层数对得上「可叠加 N 层」的恰有一个。已经点过名的那些的同名 / 近名变体不算
		// （「血刃」的爆发态、「威灵之力爆发」），与主 buff 同名的也不走这条（它有自己的一条）。
		var agree []stanceNamed
		for _, item := range all {
			if picked[item.id] || item.raw == stanceMainName(main, texts) {
				continue
			}
			related := false
			for id := range picked {
				for _, cand := range named {
					if cand.id == id && (strings.Contains(cand.name, item.name) || strings.Contains(item.name, cand.name)) {
						related = true
					}
				}
			}
			if related {
				continue
			}
			if firstSeconds[item.lifeMS/1000] || item.overlay > 0 && firstStacks[item.overlay] {
				agree = append(agree, item)
			}
		}
		switch {
		case len(agree) == 1:
			follows = append(follows, stanceFollow{buff: agree[0].id, onAttacker: stanceOnAttacker(firstTail, false)})
			vias = append(vias, "对得上")
		case len(follows) > 0:
		default:
			// 与主 buff 同名、带时长的族内 buff 恰有一个（一毛不拔 / 野球拳·伍 / 血衣加身）：格挡给的
			// 就是它自己那个状态。得同时满足——主 buff 是持久的（反守为攻那类带时限的同名 buff
			// 是升级版的架势，不是格挡后续）、描述没点名别的状态（离多会少点的是「离苦」）、触发词
			// 后面不是紧跟条件（魔邪分飞：「若自身处在…状态下」）。
			var same, counters []string
			for _, cand := range named {
				if cand.raw == stanceMainName(main, texts) {
					same = append(same, cand.id)
				}
				if stanceCounterRe.MatchString(cand.raw) {
					counters = append(counters, cand.id)
				}
			}
			persistent := false
			if def, err := catalog.Buff(main, 1); err == nil {
				persistent = def.LifeTimeMS == 0
			}
			head := stanceCutCond(firstTail, named)
			first := stanceSegmentRe.Split(head, -1)[0] // 只看分号前那一段：后面「还有一定几率为攻击者添加“追魂”」是另一件事
			switch {
			case len(same) == 1 && persistent && !stanceNamesUnknown(first, named) &&
				stanceHasEffect(first) && !stanceDrainRe.MatchString(first):
				follows = append(follows, stanceFollow{buff: same[0], onAttacker: stanceOnAttacker(firstTail, true)})
				vias = append(vias, "同名")
			case len(counters) == 1 && strings.Contains(firstTail, "层"):
				// 计数 buff：描述说「获得 1 层 X」而 X 不在族里，族里只有那个计数的——每次
				// 格挡叠的就是它（四面楚歌的「护持」）。
				follows = append(follows, stanceFollow{buff: counters[0]})
				vias = append(vias, "计数 buff")
			}
		}
	}
	if len(follows) > 0 {
		return follows, "", strings.Join(vias, "+"), true
	}
	switch {
	case !triggered:
		return nil, "描述里没有招架 / 格挡那一句", "", false
	case counting:
		return nil, "「招架成功 N 次后」才给，族里没有计数 buff", "", true
	case stanceCounterLikeRe.MatchString(firstTail):
		return nil, "防反反击类：格挡后的效果是反击（数值在官服专有表），没有后续 buff", "", true
	case stanceNamesUnknown(firstTail, named):
		return nil, "描述点名的状态不在客户端数据里（族里没有这个 buff）", "", true
	case len(all) == 0:
		return nil, "效果是数值 / 回复 / 反伤（官服专有表），没有后续 buff", "", true
	case stanceDrainRe.MatchString(firstTail):
		return nil, "效果是即时动作（驱散增益 / 削怒气），没有后续 buff", "", true
	case stanceCondAt(firstTail, named) >= 0:
		return nil, "带条件（暴击 / 自身处在某状态 / 叠满 N 层），不是每次格挡都给", "", true
	default:
		return nil, "族里有 buff，但描述没点名、数据也对不上（不猜）", "", true
	}
}

// stanceBuffText 一个条目的文案（text/chineses 下的 *.idres）。
type stanceBuffText struct {
	name  string         // 显示名（键＝ConfigID）
	descs map[int]string // 层 → 去标签的描述（键＝desc_<ConfigID>_<层>）
}

// desc 描述：先认这一层，再退到 1 层、0 层，最后任取一层（最小的层号）。没写的条目不留；
// 只有显示名、没有正文的也跳过（0 层常是「叠影」这样的占位，真描述在 1 层）。
func (t *stanceBuffText) desc(level int) string {
	if t == nil {
		return ""
	}
	for _, lv := range append([]int{level, 1, 0}, []int{2, 3, 4, 5, 6, 7, 8, 9, 10}...) {
		if text := t.descs[lv]; text != "" && text != t.name {
			return text
		}
	}
	for lv := 1; lv <= 64; lv++ {
		if text := t.descs[lv]; text != "" && text != t.name {
			return text
		}
	}
	return ""
}

// resolveStanceFollowUp 按主 buff 自己的描述解析后续 buff——招式描述里没有「格挡成功」那一句
// 时的退路。候选都得是带时长的、不是内部标记的。主 buff 没有描述、或描述里也没有那一句
// 时解析不出——不知道格挡后该发生什么，不猜。
func resolveStanceFollowUp(catalog *skilldata.Catalog, texts map[string]*stanceBuffText, main string) (stanceFollow, bool) {
	mine := texts[main]
	sentence := stanceTriggerSentence(mine.desc(1))
	if sentence == "" {
		return stanceFollow{}, false
	}
	usable := func(id string) bool {
		def, err := catalog.Buff(id, 1)
		if err != nil || def.LifeTimeMS <= 0 || stanceMarkIDRe.MatchString(id) {
			return false
		}
		text := texts[id]
		return text == nil || (!stanceMarkTextRe.MatchString(text.name) && !stanceMarkTextRe.MatchString(text.desc(1)))
	}
	family := catalog.BuffIDsWithPrefix(main + "_")
	var pick string
	// ① 描述里点名的状态（整段描述里找引号，不限于那一句：「成功招架敌人暴击，自身获得
	// “壮怀激烈”状态」）。
	var named []string
	for _, quote := range stanceQuoteRe.FindAllStringSubmatch(mine.desc(1), -1) {
		for _, id := range family {
			if text := texts[id]; text != nil && text.name == quote[1] && !stanceMarkIDRe.MatchString(id) && usable(id) {
				named = append(named, id)
			}
		}
	}
	if len(named) == 1 {
		pick = named[0]
	}
	// ② 族内与主 buff 同显示名的。
	if pick == "" && mine.name != "" {
		var same []string
		for _, id := range family {
			if text := texts[id]; text != nil && text.name == mine.name && usable(id) {
				same = append(same, id)
			}
		}
		if len(same) == 1 {
			pick = same[0]
		}
	}
	// ③ _01 / _1。
	for _, id := range []string{main + "_01", main + "_1"} {
		if pick == "" && usable(id) {
			pick = id
		}
	}
	if pick == "" {
		return stanceFollow{}, false
	}
	// 挂给谁：那一句里点了对方（且没点自己）→ 攻击者；否则给自己。
	return stanceFollow{buff: pick, onAttacker: stanceOtherRe.MatchString(sentence) && !stanceSelfRe.MatchString(sentence)}, true
}

var (
	// 主 buff 描述里点名的状态：获得“X”状态 / 添加"X"。
	stanceQuoteRe = regexp.MustCompile("[“\"]([^”\"]+)[”\"]")
	// 主 buff 描述里的触发词：不挑后面的字（见 stanceTriggerSentence）。
	stanceTriggerWordRe = regexp.MustCompile("招架|格挡|抵挡")
	// 一句的边界（句号 / 分号 / 叹号 / 问号 / 换行；逗号不算——「招架成功，使目标不能移动」
	// 的「目标」在下一个分句里）。
	stanceSentenceTextRe = regexp.MustCompile(`[。；;！!？?\n]+`)
)

// stanceTriggerSentence 主 buff 描述里含「招架 / 格挡」的那一句（没有返回空）。buff 描述说的
// 就是这个架招，不必像招式描述那样挑剔触发形态（「每次招架给对方添加」「成功招架，降低
// 攻击者体魄」）；「未招架」「取消招架」不算。
func stanceTriggerSentence(desc string) string {
	for _, sentence := range stanceSentenceTextRe.Split(desc, -1) {
		for _, m := range stanceTriggerWordRe.FindAllStringIndex(sentence, -1) {
			prev, _ := utf8.DecodeLastRuneInString(sentence[:m[0]])
			if !strings.ContainsRune("未非不", prev) && !strings.HasSuffix(sentence[:m[0]], "取消") {
				return sentence
			}
		}
	}
	return ""
}

// traceStanceUnresolved 解析不出后续 buff 的架招，留痕一次。
func (s *Server) traceStanceUnresolved(main, reason string) {
	if _, said := stanceTraceOnce.LoadOrStore("stance-follow:"+main, true); !said {
		s.trace("stance %s: 格挡触发的后续 buff 解析不出（%s），不挂", main, reason)
	}
}

// stanceTraceOnce 「解析不出」每个架招 buff 只留痕一次。
var stanceTraceOnce sync.Map
