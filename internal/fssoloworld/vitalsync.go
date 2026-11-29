package fssoloworld

// vitalsync.go 上限变化后的生存态同步（换书 / 书升级 / 经脉激活·取消·升层·珍宝）。
//
// 规则：当前血蓝「保留不回满」，只钳进新上限。要保留就得有当前值——生存态在
// 进场链里就按进场帧同口径建起来（enter.go storeLoadEnter：存档持久值，0＝满值，
// 钳进当时的上限），之后上限怎么变都有当前值可钳。
//
// 2026-11-29 真机「打坐调息没有效果」的成因之一就是没有这一步：经脉把上限从
// 162 抬到 407 时生存态还没建（只有进过战斗才建），客户端血条停在进场时的
// 当前值；随后首次打坐按「新上限的满值」建生存态，服务端认为满血、一帧回复
// 都不出。另一个成因是基础属性批发白板 70/40 盖掉当前血蓝（entergen 已改）。

import (
	"github.com/lizhanyin/9yin-server-go/internal/entergen"
)

// ensureVitalsLocked 生存态与蓝的就地初始化（进场帧同口径：存档持久值，0＝满值）。
// 已建过的不动。调用方持 combatState.mu。
func (s *Server) ensureVitalsLocked(st *combatState, pl *Player) {
	s.ensureLiveLocked(st, pl)
	st.ensureVitals(pl)
}

// syncVitalsLocked 上限变了之后对齐生存态并返回当前血蓝：血上限 / MP 上限按当前
// 存档重取，当前值钳进新上限（保留不回满）。没建过生存态的会话（未经进场链——
// 测试夹具、GM 离线档）就地按当前上限建，当前值取满，与随后下发的当前血蓝帧
// 一致。调用方持 combatState.mu。
func (s *Server) syncVitalsLocked(pl *Player, st *combatState) (hp, maxHP, mp int) {
	s.ensureVitalsLocked(st, pl)
	book := derefBookOrZero(runningBookOf(&pl.roleState))
	if v := int(entergen.DerivedMaxHP(pl.roleState, book)); v > 0 {
		st.live.maxHP = v
		st.live.hp = clampInt(st.live.hp, 1, v)
	}
	if v := playerMaxMP(pl); v > 0 {
		st.mp = clampInt(st.mp, 0, v)
	}
	return st.live.hp, st.live.maxHP, st.mp
}

// syncVitals 上限变了之后对齐生存态并返回当前血蓝帧（HPRatio → HP → MPRatio
// → MP）：面板缓存作废，当前血蓝钳进新上限。调用方不持 combatState.mu，按自己
// 的帧序把返回的帧插进去下发。
func (s *Server) syncVitals(pl *Player) [][]byte {
	pl.combat.mu.Lock()
	defer pl.combat.mu.Unlock()
	pl.panel = nil
	hp, maxHP, mp := s.syncVitalsLocked(pl, &pl.combat)
	return vitalsFrames(pl, hp, maxHP, mp)
}

// pushLevelUpPanel 书升级后的面板重推（书的五维 Add 随档行变，运行书升级则
// 上限与推导位跟着变）：当前血蓝帧（当前值保留不回满）→ 加成位单帧族 → 推导位
// 单帧族。演武选卡与普通内修两条升级路径共用。
func (s *Server) pushLevelUpPanel(pl *Player) {
	s.sendFrames(pl, s.syncVitals(pl))
	for _, spec := range entergen.CombatAttributeValues(pl.roleState) {
		if frame, err := playerPropertyFrame(pl,
			entergen.NamedProperty(spec.Name, entergen.Int32Value(spec.Value))); err == nil {
			s.sendToClient(pl, frame)
		}
	}
	s.sendFrames(pl, derivedPanelFrames(pl))
}

// vitalsFrames 当前血蓝帧：HPRatio → HP → MPRatio → MP（HP / MP 各自的比例按
// 当前上限现算）。
func vitalsFrames(pl *Player, hp, maxHP, mp int) [][]byte {
	maxMP := playerMaxMP(pl)
	b := &frameBuilder{ident: pl.wireIdent()}
	b.prop("HPRatio", entergen.Int32Value(hpRatio(hp, maxHP)))
	b.prop("HP", entergen.Int32Value(int32(hp)))
	b.prop("MPRatio", entergen.Int32Value(mpRatio(mp, maxMP)))
	b.prop("MP", entergen.Int32Value(int32(mp)))
	return b.frames
}

// derivedPanelFrames 战斗面板推导位（X）单帧族：随五维总量变的 MaxHP / MaxMP、
// 威力 / 命中 / 闪避 / 暴击值、VaDef / MinMagicDef。加成位变了之后跟着推
// （官服运行内功后同拍重推受推导影响的 X 位，取证文档 §7.2）。
func derivedPanelFrames(pl *Player) [][]byte {
	ctx := entergen.Context{Identity: pl.entergenIdentity(), State: pl.roleState}
	frames, err := entergen.DerivedAttributeFrames(ctx)
	if err != nil {
		return nil
	}
	return frames
}
