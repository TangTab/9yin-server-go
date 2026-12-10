package fssoloworld

// equippanel.go 装备的属性面、实例属性面的取值与条件求值（装备系统模型设计书
// §三 / §七，M4 + E2–E5）。
//
// 装备目录（internal/equipdata，share/item/equipment.ini 直读）登记进面板：
//
//	固定属性   每件已穿装备一个来源——直列落 X 位（外防、武器区间），属性包的修改行
//	           交给容器（模板 @PropModifyPackRec＋实例词条 Props，重复引用按次数累加）
//	套装 / 特效  catalog.EquipmentBuffs：特效包各自生效、套装按「同一套装同一品级」凑件数
//	           → 作为面板来源的 buff（走 M3 的 buff 行通路；裁决 Q-E2：不发 m169、不占槽）
//	招式加成   @SkillModifyPackRec（模板＋实例词条 Skills）→ skillpack 行；不进属性容器，
//	           出招时按招式现查（裁决 Q-E8：不同招式分开、同一招式累加）
//	破防       数据里就是 AIPhyDefAdd 族，走普通属性包行，照常下发（用户 2026-11-30）
//
// 穿 / 脱 / 换装走面板 diff（官服脱布衣推 PhyDef=0）；行级条件由 internal/condrule
// 求值（只认 Type 1「玩家属性比较」，求不了的一律不满足）。
//
// 实例：物品获取时生成唯一 ID（rolestate.NewItemUID，裁决 Q-E7）；品质 / 耐久 / 开光
// 在获取时取模板写进实例，行帧按实例发；幻化（实例 Skin）只替换外观（裁决 Q-E6）。

import (
	"sort"
	"strconv"
	"strings"
	"sync"

	"github.com/lizhanyin/9yin-server-go/internal/condrule"
	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/equipdata"
	"github.com/lizhanyin/9yin-server-go/internal/modifypack"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

// ensurePanelBaseline 面板 diff 的基线（客户端认定的面板）还没建立时，以此刻的面板
// 为基线——要在改动装备之前调。登录整推与切图重入都会建基线；没经过整推的会话
// （测试夹具、异常路径）此前相对 nil 推送，脱下装备后 PhyDef=0 这类「归零」的位不推。
func (s *Server) ensurePanelBaseline(pl *Player) {
	if pl.panelSynced == nil {
		s.markPanelSynced(pl)
	}
}

// pushEquipPanel 穿 / 脱 / 换装后的面板推送：相对客户端认定的面板只推变化的位
// （官服脱掉布衣推 PhyDef=0；带属性的装备还会推武器区间、五维 Add、受推导影响的位）。
// 招式加成不进面板、挂在 View40 技能行上，另推变化的 (行, 参数)（skillparam.go）；
// 手持武器 / 暗器变了，使用限制跟着变的技能行另推 CanUse（skillrows.go View40、
// normalattack.go View41）。穿脱主链（equip.go）已在外观帧之前推过 CanUse 差分，
// 这里再调一次只处理别的入口（梳妆阁、宝物）与残留。
func (s *Server) pushEquipPanel(pl *Player) {
	s.pushEquipCanUse(pl)
	s.sendFrames(pl, s.panelDeltaFrames(pl, false))
	s.sendFrames(pl, s.skillParamDeltaFrames(pl))
}

// ---- 数据目录 ----

var (
	equipCatalogMu     sync.Mutex
	equipCatalogCached *equipdata.Catalog
	skillPacksCached   *modifypack.Set
	condEvalCached     *condrule.Evaluator
	equipCatalogTried  string
)

// equipCatalogOf 装备目录（进程级缓存，数据根锚定与内功目录同款；全缺返回 nil——
// 面板回退「布衣族每件 +6」）。连带装一次招式包（modifypack/skillpack.ini）与条件
// 求值器（全量模式，建树按需；倚天剑的华山论剑开关族登记为恒真——specialweapon.go）。
func (s *Server) equipCatalogOf() *equipdata.Catalog {
	roots := skillDataRoots()
	if len(roots) == 0 {
		return nil
	}
	key := strings.Join(roots, "\x00")
	equipCatalogMu.Lock()
	defer equipCatalogMu.Unlock()
	if key == equipCatalogTried {
		return equipCatalogCached
	}
	equipCatalogTried, equipCatalogCached, skillPacksCached, condEvalCached = key, nil, nil, nil
	for _, root := range roots {
		catalog, err := equipdata.Load(root)
		if err != nil {
			continue
		}
		equipCatalogCached = catalog
		s.trace("equip catalog loaded from %s（%d 件）", root, catalog.Stats.Items)
		if packs, err := modifypack.Load(root, modifypack.Skill); err == nil {
			skillPacksCached = packs
		}
		if evaluator, err := condrule.Load(root, nil, specialWeaponSwitchCond); err == nil {
			condEvalCached = evaluator
		}
		break
	}
	if equipCatalogCached == nil {
		s.trace("equip catalog unavailable（候选根 %v）：装备属性回退布衣 +6", roots)
	}
	return equipCatalogCached
}

// resetEquipCatalog 清装备目录缓存（测试缝；连带撤销面板登记面与模板装备
// 的词条池/兵器闸门缓存）。
func resetEquipCatalog() {
	equipCatalogMu.Lock()
	equipCatalogTried, equipCatalogCached = "", nil
	skillPacksCached, condEvalCached = nil, nil
	equipCatalogMu.Unlock()
	equipTmplMu.Lock()
	equipTmplTried, seniorRandCached, equipSkillGateCchd, equipTaoluCchd = "", nil, nil, nil
	equipTmplMu.Unlock()
	resetDollTables()
}

// registerEquipPanel 给面板登记装备的三个取值面：装备属性、套装 / 特效 buff、行级条件
// （另登记特殊武器的模板包取面——specialweapon.go）。数据根里没有装备目录时全部撤销
// （面板回退 EquipPhyDef，带条件的行不计入）。
func (s *Server) registerEquipPanel() {
	if s.equipCatalogOf() == nil {
		entergen.SetEquipItems(nil)
		entergen.SetEquipBuffs(nil)
		entergen.SetCondEval(nil)
		entergen.SetEquipLooks(nil)
		entergen.SetItemArtPack(nil)
		entergen.SetSpecialWeaponPacks(nil)
		return
	}
	entergen.SetSpecialWeaponPacks(specialWeaponPacksOf)
	entergen.SetEquipItems(func(configID string) (entergen.EquipItemAttrs, bool) {
		item, ok := equipCatalogCached.Item(configID)
		if !ok {
			return entergen.EquipItemAttrs{}, false
		}
		attrs := entergen.EquipItemAttrs{Direct: map[string]float64{}}
		for _, prop := range item.Direct {
			attrs.Direct[prop.Name] += prop.Value
		}
		attrs.Packs = item.Packs
		attrs.EffectPack, _ = strconv.Atoi(item.EffectPackID) // 装备行的 EffectPackID（模板值）
		return attrs, true
	})
	entergen.SetEquipBuffs(func(state rolestate.RoleState) []rolestate.ActiveBuff {
		worn := make([]equipdata.Worn, 0, len(state.Equips))
		for _, equip := range state.Equips {
			worn = append(worn, equipdata.Worn{ConfigID: equip.ConfigID})
		}
		refs := equipCatalogCached.EquipmentBuffs(worn)
		out := make([]rolestate.ActiveBuff, 0, len(refs))
		for _, ref := range refs {
			level := ref.Level
			if level < 1 {
				level = 1
			}
			out = append(out, rolestate.ActiveBuff{ConfigID: ref.ConfigID, Level: level})
		}
		return out
	})
	evaluator := condEvalCached
	entergen.SetCondEval(func(id string, state rolestate.RoleState) bool {
		return evaluator != nil && evaluator.Satisfied(playerCondView{s: s, state: state}, id)
	})
	// 外观：ArtPack → itemartstatic 的模型 / 动作集（按性别）；幻化件也走这里。
	entergen.SetEquipLooks(func(configID string, sex int) (entergen.EquipLook, bool) {
		look, ok := equipCatalogCached.LookOf(configID, sex)
		if !ok {
			return entergen.EquipLook{}, false
		}
		return entergen.EquipLook{Model: look.Model(sex), ActionSet: look.ActionSet}, true
	})
	// 行帧的 ArtPack（客户端按它查装备图标；官服戴帽抓包的纸娃娃行带 ArtPack=1304）。
	entergen.SetItemArtPack(func(configID string) (int, bool) {
		item, ok := equipCatalogCached.Item(configID)
		if !ok || item.ArtPack <= 0 {
			return 0, false
		}
		return item.ArtPack, true
	})
}

// playerCondView 条件求值器看得到的玩家属性。
type playerCondView struct {
	s     *Server
	state rolestate.RoleState
}

func (v playerCondView) Prop(name string) (string, bool) {
	switch name {
	case "PowerLevel":
		return strconv.Itoa(int(v.state.JingMaiState.PowerLevel)), true
	case "CurNeiGongWuXing":
		return strconv.Itoa(int(v.s.neiGongCatalogOf().WuXingOf(v.state.CurNeiGong))), true
	case "Sex":
		return strconv.Itoa(v.state.Sex), true
	case "Level":
		return "1", true // 建号等级（0x0D 的 Level 字节）
	case "VipStatus":
		return strconv.Itoa(btoi(v.s.vipActiveOf(&v.state, rolestate.VipTypeNormal))), true
	case "SuperVipStatus":
		return strconv.Itoa(btoi(v.state.VipActive(rolestate.VipTypeJingXiu, combatNow().Unix()))), true
	}
	return "", false
}

// ---- 实例 ----

// itemTraitsOf 物品获取时的实例属性面：品质 / 耐久 / 开光上限取装备模板（share 目录
// 可用时）；开光玩法后置，先写成满。不是装备或目录缺席＝全零（行帧回落旧口径）。
func (s *Server) itemTraitsOf(configID string) rolestate.ItemTraits {
	item, ok := s.equipCatalogOf().Item(configID)
	if !ok {
		return rolestate.ItemTraits{}
	}
	return rolestate.ItemTraits{ColorLevel: item.ColorLevel, Hardiness: item.Hardiness, MaxHardiness: item.MaxHardiness,
		BuildCount: item.MaxBuildCount, MaxBuildCount: item.MaxBuildCount}
}

// canWear 穿戴门槛（装备系统模型设计书 §3.4）：性别（NeedSex：0 男 / 1 女 / 2 不限）、
// 穿戴条件（EquipConditionID → condrule）。返回拒穿原因，空串＝可穿。角色等级系统
// 未建，等级门槛暂不做；目录里没有的件不限。
//
// 穿戴条件走 condrule.Blocked（只拦求得了且不满足的部分），不走 Satisfied：
// EquipConditionID 多数是 Type 19 活动函数门（60501 家族的 200202；全树 5267 件带
// 条件的里 5215 件是它），服务端求不了，客户端拖拽 / 右键前自己判过——此前按
// 「求不了＝不满足」拒收，定制武器拖进装备栏零应答（2026-12-03 抓包 m30
// [121,1,1,22]）。
func (s *Server) canWear(st *rolestate.RoleState, configID string) string {
	s.equipCatalogOf()
	item, ok := equipCatalogCached.Item(configID)
	if !ok {
		return ""
	}
	if item.NeedSex < 2 && item.NeedSex != st.Sex-1 { // 存档 Sex：1 男 / 2 女
		return "性别不符"
	}
	id := item.EquipConditionID
	if id == "" || id == "-1" || id == "0" || condEvalCached == nil {
		return ""
	}
	if condEvalCached.Blocked(playerCondView{s: s, state: *st}, id) {
		return "穿戴条件不满足（" + id + "）"
	}
	return ""
}

// ---- 招式加成（E4）----

// skillPacksOf 招式包集（modifypack/skillpack.ini，装备目录装载时装入；nil＝没有）。
func (s *Server) skillPacksOf() *modifypack.Set {
	s.equipCatalogOf()
	return skillPacksCached
}

// equippedSkillPacks 已穿装备引用的招式加成包：模板 @SkillModifyPackRec＋实例词条
// Skills；同一包重复引用重复出现（累加按引用次数）。次序稳定（按穿戴顺序）。
// 实例权威：实例已烙招式词条（生成时含模板默认包）就不再叠模板包，防双计。
func (s *Server) equippedSkillPacks(st *rolestate.RoleState) []string {
	s.equipCatalogOf()
	var out []string
	for _, equip := range st.Equips {
		out = append(out, equip.Skills...)
		if len(equip.Skills) > 0 {
			continue
		}
		if item, ok := equipCatalogCached.Item(equip.ConfigID); ok {
			out = append(out, item.SkillPacks...)
		}
	}
	return out
}

// SkillBonus 一条招式加成：某参数的直加值（mode 0）或百分比（mode 1，单位 %）。
type SkillBonus struct {
	Param string
	Mode  modifypack.Mode
	Value float64
	// Raw 值不是数字的行（字符串参数）：原值，Value 为 0；这类行各列一条不合并。
	Raw string
}

// equippedSkillBonus 已穿装备给某一招的加成：把该招式涉及的 skillpack 行按（参数, mode）
// 累加——不同招式分开、同一招式累加（裁决 Q-E8）。消费在技能引擎（M5）：出招时现查，
// 不进技能定义的缓存（参考服把加成烤进缓存、卸装后残留）。
func (s *Server) equippedSkillBonus(st *rolestate.RoleState, skillID string) []SkillBonus {
	s.equipCatalogOf()
	return s.skillBonusFromPacks(s.equippedSkillPacks(st), skillID)
}

// buffSkillPacks 身上 buff 给招式的技能参数包（buff 两层的 @SkillModifyPackRec：定义层 buff_new、
// 等级层 buff_varprop，都指 modifypack 的 Skill 包——「两仪剑法令阳技能伤害提高5%」这类挂在 buff
// 上的招式加成）。同一个 buff 的两层同指一个包只算一份（客户端树里两层都带包的 72 个 buff
// 有 70 个如此：包 84 两层都写，不去重会成 10%）；不同 buff 各算各的（42 个包被 ≥2 个 buff
// 引用，各是独立的来源——与装备「按引用次数累加」同理）。身上没 buff / 没有 buff 目录返回 nil。
func (s *Server) buffSkillPacks(st *rolestate.RoleState) []string {
	if len(st.Buffs) == 0 {
		return nil
	}
	catalog := s.buffCatalogOf()
	if catalog == nil {
		return nil
	}
	var out []string
	for _, buff := range st.Buffs {
		def, level, ok := catalog.SkillPacks(buff.ConfigID, buff.Level)
		if !ok {
			continue
		}
		seen := map[string]bool{}
		for _, group := range [2][]string{def, level} {
			for _, pid := range group {
				if pid != "" && !seen[pid] {
					seen[pid] = true
					out = append(out, pid)
				}
			}
		}
	}
	return out
}

// activeSkillBonus 身上全部来源（已穿装备＋身上 buff）给某一招的加成——出招时的
// applySkillBonus 与技能行参数下发（skillParamValues）同用这一份，两处必须一致。
func (s *Server) activeSkillBonus(st *rolestate.RoleState, skillID string) []SkillBonus {
	bonus := s.equippedSkillBonus(st, skillID)
	return append(bonus, s.skillBonusFromPacks(s.buffSkillPacks(st), skillID)...)
}

// skillBonusFromPacks 一组技能参数包里以 skillID 为目标的行，按（参数, mode）累加。
func (s *Server) skillBonusFromPacks(packIDs []string, skillID string) []SkillBonus {
	s.equipCatalogOf()
	if skillPacksCached == nil || skillID == "" {
		return nil
	}
	type key struct {
		param string
		mode  modifypack.Mode
	}
	sums := map[key]float64{}
	var raws []SkillBonus
	for _, pid := range packIDs {
		pack, ok := skillPacksCached.Pack(modifypack.Skill, pid)
		if !ok {
			continue
		}
		for _, row := range pack.Rows {
			if row.Target != skillID {
				continue
			}
			if row.Value == 0 && row.Raw != "" {
				raws = append(raws, SkillBonus{Param: row.Prop, Mode: row.Mode, Raw: row.Raw})
				continue
			}
			sums[key{row.Prop, row.Mode}] += row.Value
		}
	}
	keys := make([]key, 0, len(sums))
	for k := range sums {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		if keys[i].param != keys[j].param {
			return keys[i].param < keys[j].param
		}
		return keys[i].mode < keys[j].mode
	})
	out := make([]SkillBonus, 0, len(keys)+len(raws))
	for _, k := range keys {
		out = append(out, SkillBonus{Param: k.param, Mode: k.mode, Value: sums[k]})
	}
	return append(out, raws...)
}
