package fssoloworld

// attrformula.go 属性包公式行（mode 2）的求值回调：内功三层来源里延后行的求值器
//（设计书 §2.2、裁决 Q2「接公式引擎」）。
//
// proppack 行 r=,<属性>,<damage_calculate 行号>,2 → damage_calculate[行号] 给出公式
// 号与位置实参 → formula.ini 的公式以玩家属性为输入。本服的公式引擎就是技能伤害
// 用的那套（internal/script 的 Lua 闭包，skilldata 转译）；这里只走它的「只算原
// 值」入口（Engine.EvalFormula），结算管线不介入——与技能公式同一份 specs 和参数
// 绑定，不会两处漂移。
//
// 求值走 attrEngine（script.NewEvalEngine：独立的 Lua 状态与锁），不走结算引擎：
// 面板重算会发生在宿主回调里（脚本持 VM 锁时经 nx_query_property 查属性、
// nx_add_buffer 挂 buff 触发面板重算），在结算引擎上求值等于向已持有的 VM 锁再
// 加锁——同协程自锁，事件循环整个挂死。
//
// 位置实参按参数序号对位（客户端 tips_func_skill.lua 的 process_formula 同款；
// 全表 50,607 行 96.3% 自洽）。公式里 Src 是攻方属性（0 / 3 / 11 / 15）或 #直接
// 引用的属性名从 self 取——延后行求值前的面板值。

import (
	"regexp"
	"strconv"

	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/modifypack"
	"github.com/lizhanyin/9yin-server-go/internal/neigongdata"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
	"github.com/lizhanyin/9yin-server-go/internal/script"
	"github.com/lizhanyin/9yin-server-go/internal/skilldata"
)

// hashRef 公式表达式里的 #属性 直接引用。
var hashRef = regexp.MustCompile(`#([A-Za-z_][A-Za-z0-9_]*)`)

// attrFormulaEval 属性包公式行的求值：damageCalcID 是 damage_calculate.ini 的行号；
// self 按属性名取自身属性。公式缺席、产物缺席、引擎不可用或求值失败返回 false
// （该行不计入、计 Deferred）。首次调用会建战斗 Lua 宿主（公式闭包装载一次）。
func (s *Server) attrFormulaEval(damageCalcID string, self func(name string) float64) (float64, bool) {
	if self == nil {
		return 0, false
	}
	id, err := strconv.Atoi(damageCalcID)
	if err != nil {
		return 0, false
	}
	lua := s.combatLua()
	if lua.skills == nil || !lua.attrEngine.Enabled() {
		return 0, false
	}
	entries := lua.skills.DamageCalculate(id)
	if len(entries) == 0 {
		return 0, false
	}
	entry := entries[0]
	formula, ok := lua.skills.Formula(entry.Formula)
	if !ok {
		return 0, false
	}
	props := map[string]float64{}
	for _, param := range formula.Params {
		if param.Prop == "" || !propSource(param.Source) {
			continue
		}
		props[param.Prop] = self(param.Prop)
	}
	for _, name := range hashRef.FindAllStringSubmatch(formula.Expr, -1) {
		props[name[1]] = self(name[1])
	}
	return lua.attrEngine.EvalFormula(script.HitContext{FormulaID: entry.Formula, Params: entry.Args, Attacker: props})
}

// propSource 公式参数的来源是否是「按属性名取值」（攻方或目标属性；属性包公式
// 只会用到攻方）。
func propSource(source int) bool {
	switch source {
	case skilldata.SrcSelfProp, skilldata.SrcSelfVital, skilldata.SrcSelfPropAlt,
		skilldata.SrcTargetProp, skilldata.SrcTargetHP:
		return true
	}
	return false
}

// registerAttrSources 内功目录装载成功后登记属性系统的进程级取值面：运行书
// 当前层的属性包（档行包＋常驻 buff 档包）、公式行求值回调、身上 buff 的两层属性
// 包（buffpanel.go）；并把数据根的属性包装成进程级缺省包集（进场帧生成不带数据
// 根，从那里取行）。catalog 为 nil＝全部撤销。
func registerAttrSources(s *Server, catalog *neigongdata.Catalog) {
	if catalog == nil {
		entergen.SetNeiGongPacks(nil)
		entergen.SetNeiGongEquipPacks(nil)
		entergen.SetFormulaEval(nil)
		registerBuffPacks(nil)
		resetBuffCatalog()
		entergen.SetEquipItems(nil)
		entergen.SetEquipBuffs(nil)
		entergen.SetCondEval(nil)
		entergen.SetEquipLooks(nil)
		entergen.SetItemArtPack(nil)
		resetEquipCatalog()
		return
	}
	registerBuffPacks(s.buffCatalogOf())
	s.registerEquipPanel()
	// 档行 @SkillModifyPackRec 的落点判别用：skillpack.ini 有此节的是技能参数包（归
	// 技能系统，不进容器）；没有的才是写在 proppack 里的属性包。装备目录缺席时单独装
	// 一份招式包——落点判别不依赖装备目录。
	skillPacks := s.skillPacksOf()
	if skillPacks == nil {
		skillPacks, _ = modifypack.Load(catalog.Source(), modifypack.Skill)
	}
	entergen.SetNeiGongPacks(func(book rolestate.NeiGongBook) ([]string, []string, bool) {
		staticData := int32(book.StaticData)
		if staticData == 0 {
			if meta, found := catalog.BookMetaOf(book.ConfigID); found {
				staticData = meta.StaticData
			}
		}
		row, buff, ok := catalog.RunningPacks(staticData, int32(book.Level))
		if !ok {
			return nil, nil, false
		}
		// 内功档的 @SkillModifyPackRec：客户端树 24,016 行全部指向 2893 / 2894 / 2895——
		// 不在 skillpack.ini，落在 proppack 的「刚伤害 +965 / 970 / 975」。用户 2026-12-02
		// 裁决按数据接进面板：并进档行包（设计书 §2.1 的解析规则：按键名查对应表，
		// 未命中再查 proppack）。
		for _, pid := range catalog.RunningSkillPacks(staticData, int32(book.Level)) {
			if _, isSkillPack := skillPacks.Pack(modifypack.Skill, pid); !isSkillPack {
				row = append(row, pid)
			}
		}
		return row, buff, true
	})
	entergen.SetNeiGongEquipPacks(func(book rolestate.NeiGongBook) ([]string, bool) {
		staticData := int32(book.StaticData)
		if staticData == 0 {
			if meta, found := catalog.BookMetaOf(book.ConfigID); found {
				staticData = meta.StaticData
			}
		}
		return catalog.RunningEquipPacks(staticData, int32(book.Level)), true
	})
	entergen.SetFormulaEval(s.attrFormulaEval)
		if packs, err := modifypack.Load(catalog.Source(), modifypack.Prop, modifypack.Equip, modifypack.NpcInit); err == nil { // 条件属性包（equippack）与 NPC 实力包（proppack_fornpcinit）一并
		modifypack.SetDefault(packs)
	} else {
		modifypack.SetDefault(nil)
		s.trace("attr sources: 属性包装载失败，运行书属性包按资源四件回退: %v", err)
	}
}
