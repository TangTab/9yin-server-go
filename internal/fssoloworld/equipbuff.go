package fssoloworld

// equipbuff.go 装备带来的 buff——套装凑件与单件特效包——真挂在玩家身上（2026-12-17 裁决，
// 改 11-30 的 Q-E2「只做面板来源」）。官服口径（rule/taozhuang.ini 表头注释）：「玩家身上加
// 一张表，不保存、不可视；穿装备和脱装备的时候去更新，更新结束后起一个心跳，心跳命中时
// 查表：有老 buff 删掉，要加新 buff 加新 buff」；官服线路流里玩家的 BufferInfo 槽带着 26 种
// eqp_* 装备 buff。挂上之后属性走通用 buff 通路（state.Buffs → buffSource）。
//
// 对账两处：登录重挂存档 buff 之后（静默——属性位、槽串、登录 m169 由进场帧整推带上；生存态
// 由进场链在对账之后建）、每次穿脱 / 换装的面板推送之前（pushEquipPanel，挂 / 摘簇发完后
// 当前血蓝钳进新上限）。装备 buff 是持久 buff（没有到期时刻），不吃清除标志（脱战 / 离场 /
// 下线 / 重伤都不摘），不存档——重登按身上的装备重算。buff 的 EventProcess 脚本表是官服
// 服务端专有的，本仓没有：这类 proc 效果（「被攻击有可能使对手眼花」）挂上也不跑，只有
// 属性包的那部分生效。
//
// shortcut: 别的来源已经挂着同名 buff 时不重复挂、脱装也不摘它，等那个来源自己摘；官服同名
// 叠加的口径没有样本。

import (
	"slices"

	"github.com/lizhanyin/9yin-server-go/internal/equipdata"
	"github.com/lizhanyin/9yin-server-go/internal/script"
)

// syncEquipBuffs 按已穿装备对账：身上不该再有的装备 buff 摘掉、缺的挂上。send＝挂 / 摘簇
// 发给客户端，发完当前血蓝钳进新上限（syncVitals：保留不回满）；false 只在登录整推前（生存
// 态由 enter.go 在对账之后按完整面板建）。buff_new 里没有的 buff 挂不上（跳过）。
func (s *Server) syncEquipBuffs(pl *Player, send bool) {
	target := playerHandle(pl)
	worn := make([]equipdata.Worn, 0, len(pl.roleState.Equips))
	for i := range pl.roleState.Equips {
		worn = append(worn, equipdata.Worn{ConfigID: pl.roleState.Equips[i].ConfigID})
	}
	want := s.equipCatalogOf().EquipmentBuffs(worn)
	on := s.buffsOf(target)
	onPlayer := func(id string) bool {
		return slices.ContainsFunc(on, func(b combatBuff) bool { return b.id == id })
	}
	changed := false
	for _, b := range on {
		if b.equip && !slices.ContainsFunc(want, func(ref equipdata.BuffRef) bool { return ref.ConfigID == b.id }) {
			s.removeEquipBuff(target, b.id, send)
			changed = true
		}
	}
	buffs := s.buffCatalogOf()
	for _, ref := range want {
		if onPlayer(ref.ConfigID) {
			continue
		}
		def, ok := buffs.Static(ref.ConfigID)
		if !ok || def.StaticData == 0 {
			continue
		}
		buff := combatBuff{id: ref.ConfigID, level: max(ref.Level, 1), category: def.Category, caster: target,
			casterName: pl.Name, staticData: int(def.StaticData), lifeTimeType: def.LifeTimeType, equip: true}
		_, m169, own := s.addBuff(target, buff, buffLifePersistent, def.EffectType, 0, nil, s.combatLua().vm)
		changed = true
		if send {
			s.deliverBuffFrames(target, append(own, m169)...)
		}
	}
	if send && changed {
		s.sendFrames(pl, s.syncVitals(pl))
	}
}

// removeEquipBuff 摘掉身上的装备 buff：摘除簇（m169 摘 → 槽串清空 → 属性位重推）。
func (s *Server) removeEquipBuff(target script.Handle, id string, send bool) {
	var removed *combatBuff
	s.withBuffs(target, func(list *[]combatBuff) {
		for i := range *list {
			if b := (*list)[i]; b.id == id && b.equip {
				taken := b
				removed = &taken
				*list = append((*list)[:i], (*list)[i+1:]...)
				return
			}
		}
	})
	if removed == nil {
		return
	}
	m169, own := s.buffDetachCluster(target, *removed)
	if send {
		s.deliverBuffCluster(target, m169, own)
	}
}
