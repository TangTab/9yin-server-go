// doll.go 翡翠娃娃（NewTreasure，ItemType 193）入包烙印：娃娃件第一次进背包时掷全套属性行
// （RandomPropRec：行 0 基础属性 flag=0 不显示＋按品质追加 2–5 条附加行 flag=1——客户端娃娃
// 表单显示的就是附加行），登录时存量自愈；面板经 entergen 的娃娃属性名取面吃这些行的值。
// 规则表在 internal/doll（newtersure 六表＋boxlevel＋propstore，口径同参考仓 2433 rollWawa）。
//
// 用户 2026-12-03「娃娃没生成属性」「娃娃：参考 G:\pojie\ai\9yin-server-go-2433」：抓包
// 127-0-0-1-63802 里 newtreasure_1_6_01（NeedRandom=3 TemplateRandomID=1000）穿进 30 槽后
// 一件属性都没有——首版只掷了基础行，而基础行 flag=0 客户端不渲染。这里补齐附加行。
// 没接：淬炼 / 强化升级（C2S 688 子 14–22，参考仓也是「待真机」的近似）、任务娃娃
// （NeedRandom=4，行写死在 newtreasuretask.ini）、套装 buff。
package fssoloworld

import (
	"fmt"
	"strings"
	"sync"

	"github.com/lizhanyin/9yin-server-go/internal/doll"
	"github.com/lizhanyin/9yin-server-go/internal/entergen"
	"github.com/lizhanyin/9yin-server-go/internal/rolestate"
)

// needRandomDoll equipment.ini NeedRandom＝3：按模板掷属性的娃娃。
const needRandomDoll = 3

var (
	dollMu     sync.Mutex
	dollTried  string
	dollCached *doll.Tables
)

// dollTables 娃娃规则表（与装备目录同一胜出根；目录不可用返回 nil——娃娃不掷）。
// 单表缺席只降级（记 trace）。属性名取面跟着表走：没有 propstore 就没有属性名取面。
func (s *Server) dollTables() *doll.Tables {
	catalog := s.equipCatalogOf()
	if catalog == nil {
		return nil
	}
	root := catalog.Source
	dollMu.Lock()
	defer dollMu.Unlock()
	if root == dollTried {
		return dollCached
	}
	dollTried, dollCached = root, nil
	tables := doll.Load(root)
	dollCached = tables
	if len(tables.Missing) > 0 {
		s.trace("doll tables from %s: 缺 %v（缺基础表的娃娃不掷、缺附加行表的只有基础行）", root, tables.Missing)
	}
	entergen.SetDollPropName(tables.PropName)
	return dollCached
}

// resetDollTables 清娃娃规则表缓存（测试缝；连带撤销面板的属性名取面）。
func resetDollTables() {
	dollMu.Lock()
	dollTried, dollCached = "", nil
	dollMu.Unlock()
	entergen.SetDollPropName(nil)
}

// dollStamp 入包烙印：娃娃件第一次进背包时掷全套属性行。返回是否烙了。
// 非娃娃 / 已有权威行 / 规则表不可用 / 不是按模板掷的口径都不动。
func (s *Server) dollStamp(item *rolestate.BagItem) bool {
	if item.Treasure != nil || !doll.IsDoll(item.ConfigID, item.EquipType, item.ItemType) {
		return false
	}
	tables := s.dollTables()
	if tables == nil {
		return false
	}
	return s.dollRoll(tables, &item.ItemTraits, item.ConfigID)
}

// dollTemplate 这件娃娃掷值要用的装备模板列：须是按模板掷的口径（NeedRandom=3 且带
// 模板号）。装备目录要先装好（调用方先过 equipCatalogOf）。
func dollTemplate(configID string) (templateID, colorLevel, level int, ok bool) {
	tmpl, found := equipCatalogCached.Item(configID)
	if !found || tmpl.NeedRandom != needRandomDoll || tmpl.TemplateRandomID == 0 {
		return 0, 0, 0, false
	}
	return tmpl.TemplateRandomID, tmpl.ColorLevel, tmpl.Level, true
}

// dollRoll 按装备模板掷全套属性行落进实例；没有可用模板或该品质 / 等级查不到基础值时不烙。
func (s *Server) dollRoll(tables *doll.Tables, traits *rolestate.ItemTraits, configID string) bool {
	s.equipCatalogOf()
	templateID, colorLevel, level, ok := dollTemplate(configID)
	if !ok {
		return false
	}
	props, ok := tables.Roll(templateID, colorLevel, level)
	if !ok {
		s.trace("doll roll: %s 模板 %d 品质 %d 等级 %d 没有可用基础属性", configID, templateID, colorLevel, level)
		return false
	}
	traits.Treasure = &rolestate.TreasureState{RandomProps: props}
	s.trace("doll rolled config=%s %s", configID, dollPropsText(tables, props))
	return true
}

// dollHeal 存量娃娃（已有权威行）缺附加行的补掷：首版只落了基础行（flag=0 不显示），
// 客户端表单仍是空的。按品质应带的条数补齐；只对按模板掷的口径（NeedRandom=3）。
func (s *Server) dollHeal(tables *doll.Tables, traits *rolestate.ItemTraits, configID string) bool {
	s.equipCatalogOf()
	_, colorLevel, _, ok := dollTemplate(configID)
	if !ok || traits.Treasure == nil {
		return false
	}
	state := traits.Treasure
	have := 0
	for _, prop := range state.RandomProps {
		if doll.IsAddRow(prop) {
			have++
		}
	}
	missing := tables.AddCount(colorLevel) - have
	if missing <= 0 {
		return false
	}
	state.RandomProps = append(state.RandomProps, tables.RollAdds(colorLevel, missing)...)
	s.trace("doll healed config=%s 补 %d 条附加行 → %s", configID, missing, dollPropsText(tables, state.RandomProps))
	return true
}

// dollPropsText 行集的可读形（日志用）：「2(HPUpSpeedAdd)=114 0(MaxHPAdd)=80[品质2] …」。
func dollPropsText(tables *doll.Tables, props []rolestate.TreasureProp) string {
	parts := make([]string, 0, len(props))
	for _, prop := range props {
		name, _ := tables.PropName(prop.ID)
		if doll.IsAddRow(prop) {
			parts = append(parts, fmt.Sprintf("%d(%s)=%g[品质%d 等级%d]", prop.ID, name, prop.Value, prop.ReviseLevel, prop.RevisePower))
		} else {
			parts = append(parts, fmt.Sprintf("%d(%s)=%g", prop.ID, name, prop.Value))
		}
	}
	return strings.Join(parts, " ")
}

// dollLoginPrepare 存量娃娃（背包与已穿）：没有属性行的补掷一次；只有基础行、缺附加行
// 的按品质补齐。
func (s *Server) dollLoginPrepare(pl *Player) {
	st := &pl.roleState
	tables := s.dollTables()
	if tables == nil {
		return
	}
	for i := range st.BagItems {
		item := &st.BagItems[i]
		if !doll.IsDoll(item.ConfigID, item.EquipType, item.ItemType) {
			continue
		}
		if item.Treasure == nil {
			s.dollRoll(tables, &item.ItemTraits, item.ConfigID)
		} else {
			s.dollHeal(tables, &item.ItemTraits, item.ConfigID)
		}
	}
	for i := range st.Equips {
		item := &st.Equips[i]
		if !doll.IsDoll(item.ConfigID, item.EquipType, item.ItemType) {
			continue
		}
		if item.Treasure == nil {
			s.dollRoll(tables, &item.ItemTraits, item.ConfigID)
		} else {
			s.dollHeal(tables, &item.ItemTraits, item.ConfigID)
		}
	}
}
