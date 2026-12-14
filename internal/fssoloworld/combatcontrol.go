package fssoloworld

// combatcontrol.go 命中受控的 buff 侧入口：挂载体 buff（grantBuff / grantBuffWith）、
// 摘随行 buff（takeBuff）与 buff 的触发判定（rollBuffRatio）。受控本身在 control.go——
// 数据在 ini/Skill 的三张表（internal/hiteffect），帧序依据见 control.go 文件头与
// docs/combat/技能命中效果与控制建模.md。
//
// m169 官服帧方言（抓包）：[169, 0 挂/1 摘, buffID, 目标, 施法者, 目标名, 施法者名,
// 到期毫秒(1601 纪元), Category]；玩家本人另收属性位变化与 BufferInfoN 槽串
// （buffpanel.go）。

import (
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/script"
)

// grantBuff 给目标挂 buff 并把挂载簇入汇（life ≤ 0 取定义里的生命期）：玩家本人
// 的属性位变化与槽串帧在前（pri），m169 挂帧在后（pub）。EffectRatio 触发
// 成功率不中则整簇不发。目标是别的玩家（玩家打玩家的破架，pvp.go）时整簇只给
// 受击者本人：官服队伍.pcapng 2921.347 攻方线路上受击者的 buf_CantParry 挂载簇
// 一帧都没有（受击者自己线路上挂 / 摘的 m169 都有）。目标就是出招的人自己
// （buff 静态表里出招时给自己挂的那类）照旧——属性位私有、m169 公共。
func (s *Server) grantBuff(sink *frameSink, target script.Handle, id string, life time.Duration, caster script.Handle, lua script.Caller) {
	s.grantBuffWith(sink, target, id, life, caster, lua, nil)
}

// grantBuffWith 同 grantBuff；decorate 在落挂载点之前改这份 buff（受控载体打标记、
// 补合成属性行——control.go）。返回是否挂上了（脚本没装载、buff 没定义、触发判定没过都是否）。
func (s *Server) grantBuffWith(sink *frameSink, target script.Handle, id string, life time.Duration, caster script.Handle,
	lua script.Caller, decorate func(*combatBuff)) bool {
	skills := s.combatLua().skills
	if skills == nil {
		return false
	}
	def, err := skills.Buff(id, 1)
	if err != nil {
		return false
	}
	if !rollBuffRatio(def.EffectRatio) {
		return false
	}
	if life <= 0 {
		life = time.Duration(def.LifeTimeMS) * time.Millisecond
	}
	buff := combatBuff{id: def.ID, level: 1, category: def.Category, lua: def.LuaScript, caster: caster}
	buffStaticOf(&buff, def)
	_, buff.casterName, _ = s.identOf(caster)
	if decorate != nil {
		decorate(&buff)
	}
	_, m169, own := s.addBuff(target, buff, life, def.EffectType, def.EffectTimerMS, nil, lua)
	if pl := s.playerByKey(target.ID); target.Kind == script.KindPlayer && pl != nil && pl != sink.audience {
		for _, frame := range own {
			sink.playerPrivate(pl, frame, nil)
		}
		sink.playerPrivate(pl, m169, nil)
		return true
	}
	for _, frame := range own {
		sink.pri(frame, nil)
	}
	sink.pub(m169, nil)
	return true
}

// rollBuffRatio buff 的触发成功率判定（EffectRatio 百分比，官方 BUFF 函数
// 说明的列义；≤0 与 ≥100 按必中）。真实树 28,880 个 buff 里 17 个是部分概率
// （buf_hiddenwp_* 50、buf_clone004_judu 30、buf_wood_stun 18…），都不在抓包
// 复原的那几行挂的 buff 里（buf_CantParry、锁定技的 buf_<技能> 全是 100）。
func rollBuffRatio(ratio int) bool {
	if ratio <= 0 || ratio >= 100 {
		return true
	}
	return combatRoll()*100 < float64(ratio)
}

// takeBuff 从目标身上摘下指定 ConfigID 的 buff，摘除簇入汇（不发）：m169 摘帧、
// 玩家本人的槽串清空与属性位重推（只给它自己，与 grantBuff 的挂载簇同一口径）。
func (s *Server) takeBuff(sink *frameSink, target script.Handle, id string) {
	var removed *combatBuff
	s.withBuffs(target, func(list *[]combatBuff) {
		for i := range *list {
			if (*list)[i].id == id {
				taken := (*list)[i]
				removed = &taken
				*list = append((*list)[:i], (*list)[i+1:]...)
				return
			}
		}
	})
	if removed == nil {
		return
	}
	s.buffBreakHook(target, *removed) // 状态被打断：buffer_break → on_buffer_remove（luabuff.go）
	s.buffRemoveHook(target, *removed)
	m169, own := s.buffDetachCluster(target, *removed)
	if pl := s.playerByKey(target.ID); target.Kind == script.KindPlayer && pl != nil {
		for _, frame := range own {
			sink.playerPrivate(pl, frame, nil)
		}
		sink.playerPrivate(pl, m169, nil)
	} else {
		sink.pub(m169, nil)
	}
	s.controlEnded(sink, target, *removed)
}
