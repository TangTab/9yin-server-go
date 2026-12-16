package fssoloworld

// selfland.go 以自己为目标、非伤害的普技落在出招人自己身上（架招以外的那一类；架招在
// stance.go）。
//
// 这一类招的静态行：TargetType 含「自己」位、IsDamage=0、作用范围「仅影响作用目标」，m211
// 不带目标。以前命中链对它们没有出口（判定帧索敌为空，只清技能）——太极剑三环套月 / 天马行空
// 「没有生效」就是它。官服帧序（队伍.pcapng，A 线 7073；《太极剑天马行空与三环套月官服抓包
// 定版》）：
//
//	受理（3035.482）    CurSkillID → CurSkillTarget=自己 → 冷却行 → m20[自己,招式,自己]
//	                    （没有 0x1F / m337——skill.go planSkillCast 的 selfAimCast）
//	判定帧（3036.350）  技能行 CurTargetCount=1（值变才发）→ [槽串 → m169 挂] →
//	                    m205[自己,招式,自己] → CurSkillID="" → CurSkillTarget=None
//	三环套月 CS_wd_tjj03  挂 buf_CS_wd_tjj03（1 级 4 秒、每秒一拍）：每拍 MPRatio → MP →
//	                    m24[自己,18,回复量,0,0,buff,"Buffer",名,名]；第 4 拍与到期同刻，
//	                    先发拍再 m169 摘 → 槽串清空（3040.416）
//	天马行空 CS_wd_tjj02  气血 / 内力的比例互换，各乘流失系数（3044.395：861/331 → 674/239）
//
// 哪些招这样落，按数据定：与招式同名的 buf_<招式>（武技 / 形态行的候选序同架招）带时限的
// 按逐级行挂（时限 / 周期跟数据；部署根 509 招）；效果只在官服专有表里的按招式记在
// selfLandEffects（现只有天马行空）。同名 buff 没有时限的不挂（没有样本，挂上没有摘的点），
// 两者都没有的照旧——受理完就清，不造落点。
//
// 同一个文件里还有周期型 buff 每拍的内力增减（buffTickMP：BuffDefinition.CCMP）。

import (
	"math"
	"time"

	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/script"
	"github.com/lizhanyin/9yin-server-go/internal/skilldata"
)

// selfAimCast 以自己为目标、不带目标 / 地面点的出招（TargetType 含「自己」位；自身架招同理）。
// 官服这一类受理簇 CurSkillTarget=自己、m20 的目标位是自己、不回显位置，收招清 CurSkillTarget。
func selfAimCast(def skilldata.Definition, cast skillCast) bool {
	return !cast.hasTarget && !cast.hasGround && def.Script != skilldata.ScriptLock &&
		(stanceIsSelf(def) || def.TargetType&2 != 0)
}

// selfLandSkill 能落在自己身上的那一类：自身架招以外的自身目标普技，非伤害、非架招、作用
// 范围「仅影响作用目标」（范围形状的照常索敌，不进这里）。
func selfLandSkill(def skilldata.Definition) bool {
	return def.Script == skilldata.ScriptNormal && def.TargetType&2 != 0 && def.IsDamage == 0 &&
		def.EffectType != skilldata.SkillEffectTypeStance && def.HitShape.Kind == 0
}

// selfLandKind 落在自己身上之后做什么。
type selfLandKind uint8

const (
	selfLandNone selfLandKind = iota // 不落（照旧）
	selfLandBuff                     // 挂同名 buff
	selfLandSwap                     // 天马行空：气血 / 内力的比例互换
)

// selfLandKindOf 这一招落在自己身上之后做什么。调用方不持 combatState.mu（要查技能目录）。
func (s *Server) selfLandKindOf(def skilldata.Definition) selfLandKind {
	if !selfLandSkill(def) {
		return selfLandNone
	}
	if _, ok := selfLandEffects[def.ID]; ok {
		return selfLandSwap
	}
	if _, ok := s.selfLandBuff(def); ok {
		return selfLandBuff
	}
	return selfLandNone
}

// landsOnSelf 这一招的判定帧落在自己身上（有同名 buff 或专有效果）。
func (s *Server) landsOnSelf(def skilldata.Definition, cast skillCast) bool {
	return !stanceIsSelf(def) && selfAimCast(def, cast) && s.selfLandKindOf(def) != selfLandNone
}

// selfLandBuff 落在自己身上时挂的同名 buff：带时限的才算（0 = 持久的不挂，见文件头）。
func (s *Server) selfLandBuff(def skilldata.Definition) (skilldata.BuffDefinition, bool) {
	catalog := s.skillCatalog()
	if catalog == nil {
		return skilldata.BuffDefinition{}, false
	}
	for _, candidate := range stanceBuffCandidates(def.ID) {
		if !catalog.BuffExists(candidate) {
			continue
		}
		bd, err := catalog.Buff(candidate, def.Level)
		return bd, err == nil && bd.LifeTimeMS > 0
	}
	return skilldata.BuffDefinition{}, false
}

// selfLandEffects 效果在官服专有表里、按招式记的落点效果。
var selfLandEffects = map[string]bool{"CS_wd_tjj02": true} // 天马行空

// selfLandFrame 落点帧（combathit.go resolveSkillHit 的自身落点分支，帧序见文件头）。
func (s *Server) selfLandFrame(pl *Player, def skilldata.Definition, sink *frameSink) {
	st := &pl.combat
	st.mu.Lock()
	s.ensureLiveLocked(st, pl)
	st.ensureVitals(pl)
	// 技能行 CurTargetCount=1 按招记值、值变才发（官服首次出招有 3036.350，同一招再出没有 3061.761）。
	first := st.tgtCount[def.ID] != 1
	if st.tgtCount == nil {
		st.tgtCount = map[string]int32{}
	}
	st.tgtCount[def.ID] = 1
	st.mu.Unlock()
	if first {
		view, row := skillView(pl, def)
		sink.pri(entergen.ObjectPropertyFrame(view, row, 1, []entergen.IndexedProperty{
			entergen.NamedProperty("CurTargetCount", entergen.Int32Value(1))}))
	}
	switch s.selfLandKindOf(def) {
	case selfLandSwap:
		s.swapVitalsFrame(pl, def, sink)
	case selfLandBuff:
		if bd, ok := s.selfLandBuff(def); ok {
			s.selfLandBuffFrame(pl, def, bd, sink)
		}
	}
	sink.pubCustom(205, sink.playerObject(), entergen.CustomString(def.ID), sink.playerObject())
	s.castEndFrames(pl, def, sink, true)
	// 变了的生存值经 0x2D 给对端（天马行空：官服 B 线的 HitHPRatio / HPRatio / MPRatio）。
	s.vitalsMirror(pl, sink)
}

// selfLandBuffFrame 挂同名 buff：槽串 → m169 挂（官服 3036.350；时限 / 周期跟逐级行）。
func (s *Server) selfLandBuffFrame(pl *Player, def skilldata.Definition, bd skilldata.BuffDefinition, sink *frameSink) {
	if !rollBuffRatio(bd.EffectRatio) {
		return // 成功率没过：招照常落（m205），buff 不挂
	}
	target := playerHandle(pl)
	buff := combatBuff{id: bd.ID, level: def.Level, category: bd.Category, lua: bd.LuaScript,
		caster: target, overlay: bd.OverlayCount}
	buffStaticOf(&buff, bd)
	_, buff.casterName, _ = s.identOf(target)
	_, m169, own := s.addBuff(target, buff, time.Duration(bd.LifeTimeMS)*time.Millisecond, bd.EffectType,
		bd.EffectTimerMS, nil, s.combatLua().vm)
	s.sinkBuffCluster(sink, target, m169, own, false)
}

// swapLossFactor 天马行空的流失系数：互换后的比例乘它。1 级 0.75（官服 3044.395 / 3070.267
// 两条样本），每升一级少流失 5%、5 级 0.95——2～5 级官服没有样本，按用户 2026-12-16 裁决
// 「每层 + 5%」。
func swapLossFactor(level int) float64 {
	return 0.75 + 0.05*float64(min(max(level, 1), 5)-1)
}

// swapValue 比例互换后的一个值：上限 × 对方的比例 × 流失系数，向上取整（官服四个数全中，
// 向下取整四个全差 1）；至少 1 点——内力见底时不会把气血换成 0。
func swapValue(limit, other, otherLimit int, factor float64) int {
	if limit <= 0 {
		return 0
	}
	if otherLimit <= 0 {
		return 1
	}
	return max(int(math.Ceil(float64(limit)*float64(other)/float64(otherLimit)*factor)), 1)
}

// swapVitalsFrame 天马行空（官服 3044.395 / 3070.267）：新 HP = ceil(MaxHP × MP/MaxMP × 系数)、
// 新 MP = ceil(MaxMP × HP/MaxHP × 系数)；淤血线取交换前的 HP（两条样本都相容；换出来的 HP
// 比它高时取换出来的，血不越过淤血线）。帧序 HitHP → HitHPRatio → HitHP → HPRatio → HP →
// MPRatio → MP：头一帧是交换前的淤血线数值原样重发；比值帧两位发的都是交换后 HP 的比值
// （官服如此，不是淤血线的）——淤血线的比值水印跟着记成它，下次真变了才重发。
func (s *Server) swapVitalsFrame(pl *Player, def skilldata.Definition, sink *frameSink) {
	st := &pl.combat
	st.mu.Lock()
	s.ensureLiveLocked(st, pl)
	st.ensureVitals(pl)
	live := &st.live
	factor := swapLossFactor(def.Level)
	maxMP := playerMaxMP(pl)
	oldHP, oldHit := live.hp, live.hitHP
	live.hp = swapValue(live.maxHP, st.mp, maxMP, factor)
	st.mp = swapValue(maxMP, oldHP, live.maxHP, factor)
	live.hitHP = max(oldHP, live.hp)
	sink.priv("HitHP", entergen.Int32Value(int32(oldHit)))
	ratio := hpRatio(live.hp, live.maxHP)
	sink.priv("HitHPRatio", entergen.Int32Value(ratio))
	live.hitShown = ratio
	sink.priv("HitHP", entergen.Int32Value(int32(live.hitHP)))
	if r, ok := live.hpRatioChange(); ok {
		sink.priv("HPRatio", entergen.Int32Value(r))
	}
	sink.priv("HP", entergen.Int32Value(int32(live.hp)))
	sink.priv("MPRatio", entergen.Int32Value(mpRatio(st.mp, maxMP)))
	sink.priv("MP", entergen.Int32Value(int32(st.mp)))
	st.mu.Unlock()
}

// buffTickMP 周期型 buff 一拍的内力增减（BuffDefinition.CCMP，正回负扣）。官服（队伍.pcapng
// 3037.361）：MPRatio → MP → m24[自己,18,回复量,0,0,buff,"Buffer",名,名]；撞上限的那一拍
// m24 是 [18,实际回复,名义值,0,…]（3040.416）。只对玩家（NPC 没有内力的会话态）；扣内力
// 没有官服样本，只同步数值、不发飘字。对端经 0x2D 只收 MPRatio（B 线 3037.515）。
func (s *Server) buffTickMP(target script.Handle, buff combatBuff) {
	if target.Kind != script.KindPlayer {
		return
	}
	pl := s.playerByKey(target.ID)
	if pl == nil || pl.State != PlOnline {
		return
	}
	st := &pl.combat
	st.mu.Lock()
	s.ensureLiveLocked(st, pl)
	st.ensureVitals(pl)
	maxMP := playerMaxMP(pl)
	nominal := ccmpDelta(buff.ccmp, buff.ccmpType, st.mp, maxMP)
	before, after := st.mp, clampInt(st.mp+nominal, 0, maxMP)
	st.mp = after
	var frames [][]byte
	if after != before {
		b := &frameBuilder{ident: pl.wireIdent()}
		b.prop("MPRatio", entergen.Int32Value(mpRatio(after, maxMP)))
		b.prop("MP", entergen.Int32Value(int32(after)))
		frames = b.frames
	}
	st.mu.Unlock()
	if len(frames) == 0 {
		return
	}
	s.sendFrames(pl, frames)
	if buff.ccmp > 0 {
		actual := after - before
		shown := int32(0) // 第 4 位：只有被上限截掉时才是名义值
		if actual != nominal {
			shown = int32(nominal)
		}
		if frame, err := entergen.CustomMessageFrame(24, playerValue(pl), entergen.CustomInt(18),
			entergen.CustomInt(int32(actual)), entergen.CustomInt(shown), entergen.CustomInt(0),
			entergen.CustomString(buff.id), entergen.CustomString("Buffer"),
			entergen.CustomWideString(pl.Name), combatNameValue(buff.caster, buff.casterName)); err == nil {
			s.sendFrames(pl, [][]byte{frame})
		}
	}
	s.vitalsMirror(pl, nil)
}

// combatNameValue m24 里一个名字的编码：玩家名是宽串（官服 m24 17 / 18 的两位都是类型 7，
// UTF-16LE），NPC 名是窄串。
func combatNameValue(who script.Handle, name string) entergen.CustomValue {
	if who.Kind == script.KindPlayer {
		return entergen.CustomWideString(name)
	}
	return entergen.CustomString(name)
}

// ccmpDelta 一拍的内力增减（向下取整、带符号）：CCMPType=0 定点、1 当前内力的百分比、
// 2 内力上限的百分比。
func ccmpDelta(ccmp float64, ccmpType, mp, maxMP int) int {
	switch ccmpType {
	case 1:
		return int(math.Copysign(math.Floor(math.Abs(ccmp)/100*float64(mp)), ccmp))
	case 2:
		return int(math.Copysign(math.Floor(math.Abs(ccmp)/100*float64(maxMP)), ccmp))
	}
	return int(ccmp)
}
