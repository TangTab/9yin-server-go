package fssoloworld

// combatbuff.go buff 挂载/到期/周期触发，以及脚本侧入口（nx_add_buffer /
// nx_find_buffer / nx_remove_buffer / nx_damage_target / nx_break_any_flow）。
//
// 官服 buff 帧方言（抓包）：
//
//	m169[0 挂/1 摘, buffID, 目标, 施法者, 目标名, 施法者名, 到期毫秒(1601
//	     纪元), Category]   Category = buff_static.Category；到期 = 挂载
//	     时刻 + LifeTime（女号包 buf_CS_jh_cqgf01：+5000ms、尾值 73）
//	m24[目标, 22, 伤害, 0, 0, buffID, "Buffer", 目标名, 施法者名]
//	     buff 伤害，到施法者名为止（没有 17 帧那样的末位暴击标记）；
//	     挑战包 5.219 / 8.739：eqp_lzzy_003 每跳 1
//
// buff 记录表（官方 BUFF常用函数.txt）：DirectPropertyRec = 挂载即改的
// 属性（列 3 属性名、列 4 值），ContinuePropertyRec = 每次触发连续改
// （如连续扣血）。钩子 buffer_active / buffer_deactive / buffer_timer。
//
// 锁序：挂载点的锁（玩家 combatState.mu / NPC npcFighter.mu）只在
// withBuffs 内短暂持有；调 Lua 钩子与落帧都在锁外。

import (
	"math"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"

	"github.com/lizhanyin/9yin-server-go/internal/script"
)

// withBuffs 在持有挂载点锁的情况下读写 buff 列表；目标不存在返回 false。
func (s *Server) withBuffs(target script.Handle, fn func(list *[]combatBuff)) bool {
	switch target.Kind {
	case script.KindNPC:
		f := s.fighterByHandle(target.ID)
		if f == nil {
			return false
		}
		f.mu.Lock()
		defer f.mu.Unlock()
		fn(&f.buffs)
	case script.KindPlayer:
		pl := s.playerByKey(target.ID)
		if pl == nil {
			return false
		}
		st := &pl.combat
		st.mu.Lock()
		defer st.mu.Unlock()
		s.ensureLiveLocked(st, pl)
		fn(&st.live.buffs)
	default:
		return false
	}
	return true
}

// buffsOf 目标身上 buff 的快照（只读面：测试与查询）。
func (s *Server) buffsOf(target script.Handle) []combatBuff {
	var out []combatBuff
	s.withBuffs(target, func(list *[]combatBuff) { out = append(out, *list...) })
	return out
}

func upsertBuff(list []combatBuff, buff combatBuff) []combatBuff {
	for i := range list {
		if list[i].id == buff.id {
			list[i] = buff
			return list
		}
	}
	return append(list, buff)
}

// buffLifePersistent addBuff 的 life 入参哨兵：持久 buff（架招主 buff，stance.go）——没有到期时刻
// （m169 与槽串的到期位发 0）、不排到期事件，只被替换或清除标志摘掉。life==0 不是持久：
// 通用挂载（grantBuff）会把「逐级行没写 LifeTime」的 buff 也以 0 传进来，那种历来是挂上即到期。
const buffLifePersistent time.Duration = -1

// addBuff buff 落挂载点：到期事件与周期触发（effectType 3 且 timerMS>0）
// 排队，记录表效果落地；返回到期时刻、m169 挂载帧与玩家本人的前导帧（属性位
// 变化、BufferInfoN 槽串——排在 m169 之前，buffpanel.go；NPC 目标没有）。调用方
// 决定入汇还是直发。
func (s *Server) addBuff(target script.Handle, buff combatBuff, life time.Duration, effectType, timerMS int,
	direct []propEffect, lua script.Caller) (time.Time, []byte, [][]byte) {
	// 只有明确传 buffLifePersistent 的才是持久 buff；life==0 挂上即到期（见 buffLifePersistent）。
	persistent := life == buffLifePersistent
	if persistent {
		buff.expireAt = time.Time{}
	} else {
		buff.expireAt = combatNow().Add(life)
	}
	if effectType == 3 && timerMS > 0 {
		// 周期拍的名义时刻从挂载起算（整倍数的那一拍与到期同刻，expireBuff 补发）。
		buff.periodMS, buff.tickAt = timerMS, combatNow().Add(time.Duration(timerMS)*time.Millisecond)
	}
	s.withBuffs(target, func(list *[]combatBuff) {
		for i := range *list {
			if (*list)[i].id == buff.id {
				buff.slot = (*list)[i].slot // 重挂沿用原槽
			}
		}
		*list = upsertBuff(*list, buff)
	})
	var own [][]byte
	if pl := s.playerByKey(target.ID); target.Kind == script.KindPlayer && pl != nil {
		own = s.buffAttachOwnFrames(pl, &buff)
	} else if f := s.fighterByHandle(target.ID); target.Kind == script.KindNPC && f != nil {
		s.syncNPCBuffAttach(f, buff)
	}
	if fn := lua.Function(buff.lua, "buffer_active"); fn != nil && buff.handle != 0 {
		fn.Call(script.Ref(target), script.Ref(script.Handle{Kind: script.KindHelper, Helper: script.HelperBuffer, ID: buff.handle}))
	}
	for _, effect := range direct {
		s.applyProperty(buff.caster, target, effect)
	}
	if !persistent {
		s.after(life, func() { s.expireBuff(target, buff) })
	}
	expiry := buff.expireAt
	if effectType == 3 && timerMS > 0 {
		s.after(time.Duration(timerMS)*time.Millisecond, func() { s.buffTick(target, buff, timerMS) })
	}
	return expiry, s.buffFrame(true, target, buff), own
}

// expireBuff 到期摘除（到期时刻不符 = 已被刷新，丢弃）：钩子
// buffer_deactive → 摘除簇（m169 摘、槽串清空、属性位重推）。摘除簇按摘除那一刻
// 列表里的那一行走——定时器手里的 buff 是挂载时的副本，槽此后可能被挪过
// （buffpanel.go claimBuffSlot4）。
func (s *Server) expireBuff(target script.Handle, buff combatBuff) {
	removed := false
	var taken combatBuff
	s.withBuffs(target, func(list *[]combatBuff) {
		for i := range *list {
			if (*list)[i].id == buff.id && (*list)[i].expireAt.Equal(buff.expireAt) {
				taken = (*list)[i]
				*list = append((*list)[:i], (*list)[i+1:]...)
				removed = true
				return
			}
		}
	})
	if !removed {
		return
	}
	if taken.periodMS > 0 && !taken.tickAt.IsZero() && !taken.tickAt.After(taken.expireAt) {
		// 末拍与到期同刻（LifeTime 是 EffectTimer 的整倍数——三环套月 1 级 4000 / 1000 的第 4 拍，
		// 官服那一拍照发再摘）：到期事件排在拍之前出队，不补就少一拍。先发这一拍、再摘。
		s.buffTickFire(target, taken)
	}
	if fn := s.combatLua().vm.Function(buff.lua, "buffer_deactive"); fn != nil && buff.handle != 0 {
		fn.Call(script.Ref(target), script.Ref(script.Handle{Kind: script.KindHelper, Helper: script.HelperBuffer, ID: buff.handle}))
	}
	s.buffRemoveHook(target, buff) // on_buffer_remove（luabuff.go）
	m169, own := s.buffDetachCluster(target, taken)
	s.deliverBuffFrames(target, append([][]byte{m169}, own...)...)
	s.controlEnded(nil, target, taken) // 受控载体到期：State 复位、NPC 接回决策（control.go）
}

// buffTick 周期触发（EffectType 3：X 秒内每 EffectTimer 一次）：这一拍（buffTickFire）
// → 名义时刻加一个周期 → 排下一拍。到期与某一拍同刻的那一拍由 expireBuff 补发（到期
// 事件排在拍之前出队）。
func (s *Server) buffTick(target script.Handle, buff combatBuff, timerMS int) {
	var current combatBuff
	found := false
	s.withBuffs(target, func(list *[]combatBuff) {
		for _, item := range *list {
			if item.id == buff.id && item.expireAt.Equal(buff.expireAt) {
				current, found = item, true
			}
		}
	})
	if !found {
		return
	}
	s.buffTickFire(target, current)
	// 下一拍的名义时刻按上一拍累加：泵的节拍抖动不逐拍累积，整倍数的那一拍才落在到期时刻。
	current.tickAt = current.tickAt.Add(time.Duration(timerMS) * time.Millisecond)
	s.withBuffs(target, func(list *[]combatBuff) {
		for i := range *list {
			if item := (*list)[i]; item.id == buff.id && item.expireAt.Equal(buff.expireAt) {
				item.tickAt = current.tickAt
				(*list)[i] = item
			}
		}
	})
	s.after(time.Duration(timerMS)*time.Millisecond, func() { s.buffTick(target, buff, timerMS) })
}

// buffTickFire 周期触发的这一拍（不排下一拍）：钩子 buffer_timer（计次型返回 0 = 本次不计）
// → 持续变化的 HP 增减 → 每拍的内力增减（selfland.go buffTickMP）。
func (s *Server) buffTickFire(target script.Handle, buff combatBuff) {
	counted := true
	if fn := s.combatLua().vm.Function(buff.lua, "buffer_timer"); fn != nil && buff.handle != 0 {
		if out, err := fn.Call(script.Ref(target),
			script.Ref(script.Handle{Kind: script.KindHelper, Helper: script.HelperBuffer, ID: buff.handle})); err == nil && len(out) > 0 {
			counted = out[0].Number() != 0
		}
	}
	if !counted {
		return
	}
	if buff.dotHP != 0 {
		s.applyDamage(buff.caster, target, script.HitResult{Damage: -buff.dotHP},
			damageSource{skill: buff.id, class: "Buffer", byBuff: true})
	}
	// 逐级行的 CCHP（周期回血 / 持续伤害；正回负扣）——数据驱动的 buff 没有 Lua 的
	// ContinuePropertyRec，dotHP 只有脚本挂的 buff 才有。
	if buff.cchp != 0 {
		if hp, maxHP, ok := s.buffVitalsOf(target); ok {
			if delta := cchpDelta(buff.cchp, buff.cchpType, hp, maxHP); delta != 0 {
				s.applyDamage(buff.caster, target, script.HitResult{Damage: float64(-delta)},
					damageSource{skill: buff.id, class: "Buffer", byBuff: true})
			}
		}
	}
	if buff.ccmp != 0 {
		s.buffTickMP(target, buff)
	}
}

// buffVitalsOf 目标当前的气血与上限（倒地的、已不在的没有）。
func (s *Server) buffVitalsOf(target script.Handle) (hp, maxHP int, ok bool) {
	switch target.Kind {
	case script.KindNPC:
		if f := s.fighterByHandle(target.ID); f != nil {
			f.mu.Lock()
			defer f.mu.Unlock()
			if !f.dead {
				return f.hp, f.maxHPLocked(), true
			}
		}
	case script.KindPlayer:
		if pl := s.playerByKey(target.ID); pl != nil && pl.State == PlOnline {
			st := &pl.combat
			st.mu.Lock()
			defer st.mu.Unlock()
			s.ensureLiveLocked(st, pl)
			if st.live.down == 0 {
				return st.live.hp, st.live.maxHP, true
			}
		}
	}
	return 0, 0, false
}

// cchpDelta 一拍的气血增减（向下取整、带符号）：CCHPType=0 定点、1 当前气血的百分比、
// 2 气血上限的百分比。
func cchpDelta(cchp float64, cchpType, hp, maxHP int) int {
	switch cchpType {
	case 1:
		return int(math.Copysign(math.Floor(math.Abs(cchp)/100*float64(hp)), cchp))
	case 2:
		return int(math.Copysign(math.Floor(math.Abs(cchp)/100*float64(maxHP)), cchp))
	}
	return int(cchp)
}

// propEffect 记录表里的一条属性效果。
type propEffect struct {
	name  string
	value float64
}

// applyProperty 记录表效果落地：当前只接 HP（正 = 治疗、负 = 伤害）。
func (s *Server) applyProperty(caster, target script.Handle, effect propEffect) {
	if effect.name != "HP" || effect.value == 0 {
		return
	}
	s.applyDamage(caster, target, script.HitResult{Damage: -effect.value},
		damageSource{class: "Buffer", byBuff: true})
}

// buffFrame m169 加/摘帧：[169, 0 挂/1 摘, buffID, 目标, 施法者, 目标名,
// 施法者名, 到期毫秒(1601 纪元), Category]。
func (s *Server) buffFrame(add bool, target script.Handle, buff combatBuff) []byte {
	var flag int32 = buffFlagRemove
	if add {
		flag = buffFlagAdd
	}
	return s.buffFrameFlag(flag, target, buff)
}

// m169 首参的标志：0 挂 / 1 摘 / 2 叠层或刷新（叠层 buff 在身时再挂，官服
// 队伍.pcapng 1102.806 / 1108.047）。
const (
	buffFlagAdd    = 0
	buffFlagRemove = 1
	buffFlagStack  = 2
)

// buffFrameFlag 带标志的 m169 帧。持久 buff（没有到期时刻）到期位发 0（官服架招
// 主 buff：初始账号登陆-任务-入门 1037.686）。
func (s *Server) buffFrameFlag(flag int32, target script.Handle, buff combatBuff) []byte {
	targetIdent, targetName, _ := s.identOf(target)
	casterIdent, casterName, _ := s.identOf(buff.caster)
	expiry := int64(0)
	if !buff.expireAt.IsZero() {
		expiry = filetimeMS(buff.expireAt)
	}
	frame, err := entergen.CustomMessageFrame(169, entergen.CustomInt(flag), entergen.CustomString(buff.id),
		entergen.CustomObject(targetIdent.objectID, targetIdent.ownerID),
		entergen.CustomObject(casterIdent.objectID, casterIdent.ownerID),
		entergen.CustomString(targetName), entergen.CustomString(casterName),
		entergen.CustomInt64(expiry), entergen.CustomInt(int32(buff.category)))
	if err != nil {
		return nil
	}
	return frame
}

// deliverBuffFrames 直发挂 / 摘簇（调用方给好次序）：目标是玩家 → 只发本人；
// 是 NPC → 广播给看得见它的玩家。
func (s *Server) deliverBuffFrames(target script.Handle, frames ...[]byte) {
	if target.Kind == script.KindPlayer {
		if pl := s.playerByKey(target.ID); pl != nil {
			s.sendFrames(pl, frames)
		}
		return
	}
	if f := s.fighterByHandle(target.ID); f != nil {
		s.npcBroadcast(f, frames...)
	}
}

// identOf 句柄的 wire 身份与显示名（第三个返回值：玩家本人，非玩家为 nil）。
func (s *Server) identOf(h script.Handle) (ident wireIdent, name string, pl *Player) {
	switch h.Kind {
	case script.KindPlayer:
		if p := s.playerByKey(h.ID); p != nil {
			return p.wireIdent().orFixed(), p.Name, p
		}
	case script.KindNPC:
		if f := s.fighterByHandle(h.ID); f != nil {
			return wireIdent{objectID: f.spawn.ObjectID, ownerID: f.spawn.OwnerID}, f.spawn.ConfigID, nil
		}
	}
	return wireIdent{}, "", nil
}

// ---- 脚本侧入口 ----

// attachBuffAux nx_add_buffer：把脚本建好并设置过的 buff 对象挂到目标。
func (s *Server) attachBuffAux(target, caster script.Handle, auxID uint64) bool {
	aux := s.auxByHandle(auxID)
	lua := s.combatLua()
	if aux == nil || aux.kind != script.HelperBuffer || !target.Valid() || lua.skills == nil {
		return false
	}
	aux.mu.Lock()
	config, scriptPath := aux.config, aux.script
	number := func(name string) int { return int(aux.props[name].Number()) }
	level, life, effectType, timerMS := number("Level"), number("LifeTime"), number("EffectType"), number("EffectTimer")
	var direct []propEffect
	dot := 0.0
	var rows []rolestate.BuffScriptRow
	for _, record := range []string{"DirectPropertyRec", "ContinuePropertyRec"} {
		for row := 0; row < len(aux.records[record]); row++ {
			cells := aux.records[record][row]
			if len(cells) < 5 || cells[3].Text == "" {
				continue
			}
			if cells[3].Text != "HP" && record == "DirectPropertyRec" {
				// 非 HP 的持续属性行（CantMove / DodgeProb…）：进面板来源，随 buff 生效
				// 与消失（luabuff.go；entergen.buffSource 的 ScriptRows）。ContinuePropertyRec
				// 是「每次触发改一次」，不是持续属性——非 HP 的没有对应通路，不收。
				rows = append(rows, rolestate.BuffScriptRow{Prop: cells[3].Text, Value: cells[4].Number()})
				continue
			}
			if cells[3].Text != "HP" {
				continue
			}
			if record == "DirectPropertyRec" {
				direct = append(direct, propEffect{name: "HP", value: cells[4].Number()})
			} else {
				dot += cells[4].Number()
			}
		}
	}
	// RolePropRec（官方 BUFF常用函数：BUFFER 持续改变的属性）：(属性名, 数值)。
	for _, cells := range aux.records["RolePropRec"] {
		if len(cells) >= 2 && cells[0].Text != "" && cells[0].Text != "HP" {
			rows = append(rows, rolestate.BuffScriptRow{Prop: cells[0].Text, Value: cells[1].Number()})
		}
	}
	// EventEffectRec：脚本登记的命令号（COMMAND_*，command_define.lua）——命令驱动
	// 的 buffer_timer（luabuff.go fireBuffCommand）。
	var cmds []int
	for _, cells := range aux.records["EventEffectRec"] {
		if len(cells) >= 1 && cells[0].Number() > 0 {
			cmds = append(cmds, int(cells[0].Number()))
		}
	}
	aux.owner = caster
	aux.mu.Unlock()
	if level < 1 {
		level = 1
	}
	def, err := lua.skills.Buff(config, level)
	if err != nil {
		return false
	}
	if life <= 0 {
		life = def.LifeTimeMS
	}
	buff := combatBuff{id: config, level: level, category: def.Category, lua: scriptPath,
		dotHP: dot, handle: auxID, caster: caster, scriptRows: rows, cmdSubs: cmds}
	if effectType == 2 {
		buff.cmdLimit = timerMS // X 秒内 Y 次事件有效：LifeTime 秒内计满 Y 次即失效
	}
	buffStaticOf(&buff, def)
	_, buff.casterName, _ = s.identOf(caster)
	// 本函数运行在 nx_add_buffer 的回调里（VM 锁已由外层脚本调用持有）：
	// 钩子经回调语境调用面取。
	_, m169, own := s.addBuff(target, buff, time.Duration(max(life, 1))*time.Millisecond, effectType, timerMS, direct,
		script.Reentrant{VM: lua.vm})
	s.deliverBuffFrames(target, append(own, m169)...) // 属性位 → 槽串 → m169 挂
	return true
}

// findBuff nx_find_buffer：目标身上该 ConfigID 的 buff 对象句柄。
func (s *Server) findBuff(target script.Handle, configID string) (script.Handle, bool) {
	var found *combatBuff
	s.withBuffs(target, func(list *[]combatBuff) {
		for i := range *list {
			if (*list)[i].id == configID {
				found = &(*list)[i]
			}
		}
	})
	if found == nil {
		return script.NullHandle, false
	}
	if found.handle == 0 {
		// 锁定技挂的 buff 没有脚本对象：按需补建，脚本可查可摘。
		aux := &auxObject{kind: script.HelperBuffer, config: found.id, script: found.lua, owner: found.caster,
			props:   map[string]script.Value{"ConfigID": script.String(found.id), "Level": script.Int(int64(found.level))},
			records: map[string][][]script.Value{}}
		s.withBuffs(target, func(list *[]combatBuff) {
			for i := range *list {
				if (*list)[i].id == configID {
					(*list)[i].handle = s.registerAux(aux).ID
					found = &(*list)[i]
				}
			}
		})
	}
	return script.Handle{Kind: script.KindHelper, Helper: script.HelperBuffer, ID: found.handle}, true
}

// detachBuffByHandle 按脚本对象摘 buff（nx_remove_buffer / nx_destroy_self）。
func (s *Server) detachBuffByHandle(auxID uint64) {
	for _, f := range s.allFighters() {
		s.detachBuffWhere(npcHandle(f), func(buff combatBuff) bool { return buff.handle == auxID })
	}
	for _, pl := range s.players.Snapshot() {
		s.detachBuffWhere(playerHandle(pl), func(buff combatBuff) bool { return buff.handle == auxID })
	}
}

// detachBuffWhere 摘除目标身上满足条件的 buff，逐个发摘除簇（m169 摘 → 槽串清空
// → 属性位重推）。
func (s *Server) detachBuffWhere(target script.Handle, match func(combatBuff) bool) {
	for {
		var removed *combatBuff
		s.withBuffs(target, func(list *[]combatBuff) {
			for i := range *list {
				if match((*list)[i]) {
					taken := (*list)[i] // 先拷出来：删行会把后面的元素前移
					removed = &taken
					*list = append((*list)[:i], (*list)[i+1:]...)
					return
				}
			}
		})
		if removed == nil {
			return
		}
		s.buffRemoveHook(target, *removed) // on_buffer_remove（luabuff.go）
		m169, own := s.buffDetachCluster(target, *removed)
		s.deliverBuffFrames(target, append([][]byte{m169}, own...)...)
		s.controlEnded(nil, target, *removed) // 受控载体被摘（control.go）
	}
}

// allFighters 全部 NPC 战斗体快照。
func (s *Server) allFighters() []*npcFighter {
	s.combatMu.Lock()
	defer s.combatMu.Unlock()
	out := make([]*npcFighter, 0, len(s.fighters))
	for _, f := range s.fighters {
		out = append(out, f)
	}
	return out
}

// damageByBuffer nx_damage_target：buff 脚本的 get_damage（5 系伤害求和）。
func (s *Server) damageByBuffer(attacker, target, buffer script.Handle) float64 {
	aux := s.auxByHandle(buffer.ID)
	if aux == nil {
		return 0
	}
	fn := script.Reentrant{VM: s.combatLua().vm}.Function(aux.script, "get_damage")
	if fn == nil {
		return 0
	}
	out, err := fn.Call(script.Ref(attacker), script.Ref(buffer), script.Ref(target))
	if err != nil || len(out) < 5 {
		return 0
	}
	raw := 0.0
	for _, v := range out[:5] {
		raw += v.Number()
	}
	return s.applyDamage(attacker, target, script.HitResult{Damage: raw},
		damageSource{skill: aux.config, class: "Buffer", byBuff: true})
}

// breakFlow nx_break_any_flow / nx_stop：打断当前施放。
func (s *Server) breakFlow(h script.Handle) {
	switch h.Kind {
	case script.KindPlayer:
		pl := s.playerByKey(h.ID)
		if pl == nil {
			return
		}
		st := &pl.combat
		st.mu.Lock()
		skillID := st.curSkill
		var frames [][]byte
		if st.channel != nil {
			// 闪击通道里被打断：只清出招对象，通道的收束留给它自己的下一拍（skillflash.go；
			// 帧序有专门用例）。
			frames = s.breakFlowChannelLocked(pl, st)
			st.mu.Unlock()
		} else {
			// 其余按收招的清法清干净：出招锁位（CantMove / CantParry）、腾空标志、出招
			// 目标、暂存冲锋与施放期的自身 buff 一并放开——原来只清 CurSkillID，锁位留在
			// 客户端身上（pvp.go cancelCastLocked）。
			active := skillID != ""
			frames, _, _ = s.cancelCastLocked(pl, st, false)
			if len(frames) == 0 && st.canNoLimit {
				// 没有在途的施放可作废、只剩本次施放留下的 NoLimit 标志：照旧补一帧。
				st.canNoLimit = false
				b := newFrameBuilder(pl)
				b.prop("CurSkillCanNoLimit", entergen.ByteValue(0))
				frames = b.frames
			}
			st.mu.Unlock()
			s.sendFrames(pl, frames)
			if active {
				s.skillBreakHook(pl, skillID)
			}
			return
		}
		s.sendFrames(pl, frames)
		if skillID != "" {
			s.skillBreakHook(pl, skillID)
		}
	case script.KindNPC:
		f := s.fighterByHandle(h.ID)
		if f == nil {
			return
		}
		f.mu.Lock()
		active := f.cast != nil
		f.cast, f.castSeq = nil, f.castSeq+1
		f.mu.Unlock()
		if active {
			s.npcBroadcast(f, npcProperty(f, "CurSkillID", entergen.StringValue("")))
		}
	}
}

// breakFlowChannelLocked 闪击通道里被打断：只清出招对象（通道的收束留给它自己的下一拍，
// skillflash.go）。返回要发给本人的帧。调用方持 combatState.mu。
func (s *Server) breakFlowChannelLocked(pl *Player, st *combatState) [][]byte {
	active := st.curSkill != ""
	st.curSkill, st.castSeq = "", st.castSeq+1
	canNoLimit := st.takeCanNoLimit()
	if !active && !canNoLimit {
		return nil
	}
	b := newFrameBuilder(pl)
	if active {
		b.prop("CurSkillID", entergen.StringValue(""))
	}
	if canNoLimit {
		b.prop("CurSkillCanNoLimit", entergen.ByteValue(0))
	}
	return b.frames
}

// skillBreakHook 被作废的那次施放补发 skill_break（luaskill.go；锁外）。
func (s *Server) skillBreakHook(pl *Player, skillID string) {
	if def, ok := s.skillDefinition(pl, skillID); ok {
		s.skillLuaFinish(pl, def, true)
	}
}
