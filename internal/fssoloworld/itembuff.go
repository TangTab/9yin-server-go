package fssoloworld

// itembuff.go 物品行显式 buff 列的使用效果面（「用了给 buff」的消耗品：菜肴 / 药丸 /
// 酒 / 刺探奖励 / 擂台小吃 / 烟花……）。
//
// 数据面＝物品行上的三列（逗号 / 分号混隔，值是 buff_new.ini 的节名；客户端树 76,902 行
// 里 AddBufferList 389 件 / BufferID 121 件 / Bufferid 117 件＝酒，全部对得上 buff 表）：
//
//	AddBufferList  菜肴（血豆腐 → buff_csmeiwei1）、药丸（百草药丸 → buff_yaowan3;buf_yaowan2）
//	BufferID       刺探奖励（buf_ctjiangli001）、擂台小吃、烟花……、礼盒（红包 → buf_shp_20250109）
//	Bufferid       酒（buf_wine_3,buf_skill_uselimit：酒劲＋「不能使用武学」）
//
// 这些物品多数另带 UseSkillPack（使用技能），技能的事件效果包（EventProcess）不在客户端
// 树里、黑金 Lua 语料里也没有物品技能脚本——效果无从求出，只有显式 buff 列是确定的，
// 所以这一面只认显式列。毒药的 Buffid 是涂在武器上的毒（镶嵌用法），不在这里。
//
// 显式 buff 列是叠加面：物品只有这一种效果时它就是效果面（带 UseCondition 门槛）；别的
// 效果面已成立（礼盒开包）时把它并进那份计划（itemuse.go mergeItemBuffs）。
//
// 时长＝buff 自己的生命期（buff_new / 逐级行 LifeTime）。不带生命期的「伴随 buff」取本件
// 里最长的生命期（酒后的不能使用武学随酒劲走）——全件都没有生命期就不受理（不挂永久
// buff）。作用类型 / 触发间隔取 buff 定义（与技能通路 grantBuff 同参）。挂载帧序与通用
// 通路同款（combatbuff.go addBuff：属性位变化 → BufferInfoN 槽串 → m169 挂）；属性效果
// 走 buff 的两层属性包（面板来源），依赖脚本钩子的效果不生效（这种 buff 没有脚本对象）。
// 跨登录保留按 buff 自己的 OffLineClear（裁决 Q3，buffpanel.go）。

import (
	"strings"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/itemdata"
	"github.com/lizhanyin/9yin-server-go/internal/script"
)

// itemBuff 要挂的一个 buff（物品行显式 buff 列的一节）。
type itemBuff struct {
	id     string // buff ConfigID
	lifeMS int    // 挂载时长（毫秒）
}

// itemBuffColumns 物品行上「使用即挂」的 buff 列。
var itemBuffColumns = []string{"AddBufferList", "BufferID", "Bufferid"}

// itemBuffSkipClasses 这些类的同名列不是「使用即挂」：毒药（Buffid＝涂在武器上的毒）、
// 比赛用物（MatchItem，未释义）。
var itemBuffSkipClasses = map[string]bool{"poison": true, "matchitem": true}

// itemBuffIDs 物品行显式 buff 列里的 buff ConfigID（去重、保持列出顺序）；不是「使用即挂」
// 的类、或没写列，给 nil。
func itemBuffIDs(def *itemdata.Definition) []string {
	if itemBuffSkipClasses[strings.ToLower(strings.TrimSpace(def.Script()))] {
		return nil
	}
	seen := map[string]bool{}
	var out []string
	for _, column := range itemBuffColumns {
		for _, id := range strings.FieldsFunc(def.Str(column), func(r rune) bool { return r == ',' || r == ';' }) {
			if id = strings.TrimSpace(id); id != "" && !seen[id] {
				seen[id] = true
				out = append(out, id)
			}
		}
	}
	return out
}

// planBuffColumns 物品行显式 buff 列要挂的 buff（不看使用条件）：列出的 buff 全在 buff
// 目录里、且至少一个带生命期才成立；有一个求不出就不成立（不白吃）。不带生命期的伴随
// buff 取本件里最长的生命期。
func (s *Server) planBuffColumns(def *itemdata.Definition) ([]itemBuff, bool) {
	ids := itemBuffIDs(def)
	if len(ids) == 0 {
		return nil, false
	}
	lua := s.combatLua()
	if lua.skills == nil {
		return nil, false
	}
	buffs := make([]itemBuff, 0, len(ids))
	longest := 0
	for _, id := range ids {
		buff, err := lua.skills.Buff(id, 1)
		if err != nil {
			s.trace("item use: %s 的 buff %s 求不出定义（%v）", def.ID(), id, err)
			return nil, false
		}
		longest = max(longest, buff.LifeTimeMS)
		buffs = append(buffs, itemBuff{id: id, lifeMS: buff.LifeTimeMS})
	}
	if longest <= 0 {
		s.trace("item use: %s 的 buff %v 都没有生命期，不挂永久 buff", def.ID(), ids)
		return nil, false
	}
	for i := range buffs {
		if buffs[i].lifeMS <= 0 {
			buffs[i].lifeMS = longest
		}
	}
	return buffs, true
}

// planBuffItems 效果预检（显式 buff 列是这件物品唯一的效果面）：buff 列成立、且物品行
// UseCondition 过（不过记下文案键由受理处回 m1[1, Desc]——与名俊卡 / 穿戴同口径，
// vip.go itemUseGate）。
func (s *Server) planBuffItems(pl *Player, def *itemdata.Definition) (itemUsePlan, bool) {
	buffs, ok := s.planBuffColumns(def)
	if !ok {
		return itemUsePlan{}, false
	}
	plan := itemUsePlan{buffs: buffs}
	if pass, desc := s.itemUseGate(pl, def); !pass {
		plan.deny = desc
		return plan, false
	}
	return plan, true
}

// mergeItemBuffs 别的效果面已成立时，把物品行的显式 buff 列并进那份计划（礼盒开包另送
// buff 这类）：只认 buff 列——使用条件由那个效果面自己把（它受理了，附带的 buff 就跟着
// 给），这里不另设门槛。
func (s *Server) mergeItemBuffs(pl *Player, def *itemdata.Definition, plan *itemUsePlan) {
	if plan.lua != "" || len(plan.buffs) > 0 {
		return
	}
	if buffs, ok := s.planBuffColumns(def); ok {
		plan.buffs = buffs
	}
}

// applyItemBuffs 挂 buff（帧并进调用方的帧序、排在扣件帧之前）：每个 buff 属性位变化 →
// BufferInfoN 槽串 → m169 挂。已在身上的同 ConfigID 重挂＝刷新时长。作用类型 / 触发
// 间隔取定义（周期触发的 buff 才会排触发事件——与技能通路 grantBuff 同参）。带读条的
// 物品在读条结束才调（itemuse.go：酒 10 秒饮态＋酒劲 45 秒，受理即挂会白掉读条那一段）。
func (s *Server) applyItemBuffs(pl *Player, configID string, buffs []itemBuff, b *frameBuilder) {
	target := playerHandle(pl)
	lua := s.combatLua()
	for _, want := range buffs {
		def, err := lua.skills.Buff(want.id, 1)
		if err != nil || want.lifeMS <= 0 {
			continue
		}
		buff := combatBuff{id: def.ID, level: 1, category: def.Category, lua: def.LuaScript,
			caster: target, casterName: pl.Name}
		buffStaticOf(&buff, def)
		// 作用类型 / 触发间隔按定义排（周期型每拍进 buffTick）；没有脚本对象（handle 0）时
		// 钩子不跑、持续掉血也没编进定义，那一拍没有实际效果——与技能通路的 buff 同行为。
		_, m169, own := s.addBuff(target, buff, time.Duration(want.lifeMS)*time.Millisecond,
			def.EffectType, def.EffectTimerMS, nil, script.Reentrant{VM: lua.vm})
		b.frames = append(b.frames, own...)
		if m169 != nil {
			b.frames = append(b.frames, m169)
		}
		s.trace("item use: %s 挂 buff %s %ds client=%d", configID, def.ID, want.lifeMS/1000, pl.Conn1)
	}
}
