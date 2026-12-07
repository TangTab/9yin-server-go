package fssoloworld

// bookorder.go 书的生效上限与页序 / 篇序（msg31 学书链共用：itembook.go 内功、
// itemuse.go planLearnSkill 武学 / 轻功实例）。
//
// 数据形态（ini/Item/SkillBook.xml 3.2 万行，script 族 SkillPage / SkillBook /
// SkillScroll）：
//
//	页   script=SkillPage、SkillMaxLevel=N＝第 N 页。未学只能用第 1 页（学会、上限
//	     1 层）；已学须「当前上限 == N-1」才抬到 N——每页 +1 层上限，不能跳页。页号
//	     超出目标可修炼满层的页（金蝉脱壳 05 / 06、浮香暗度第九~十二页）恒不生效。
//	     轻功页书（ItemType 27 且写了 SkillMaxLevel：「通天步法01…05」等 5 个可修炼
//	     轻功各 5 页）script 写的是 SkillBook，同按页序。
//	篇   script=SkillBook：入门篇 / 进阶篇 / 中阶篇 / 高阶篇…（内功 9/18/30/36…、
//	     武学 3/6/8…）。上限写在 SkillMaxLevel；没写的取 share/skill/skill_maxlevel.ini
//	     （官服建号抓包：tbook_CS_jh_cqgf03 表值 1=3，学会帧正是 MaxLevel=3）。
//
// 顺序的官方编码是 condition.ini Type 3 Container（内功 NeiGongContainer、武学
// SkillContainer、轻功实例 QingGongContainer；Para2=MaxLevel，min/max＝当前上限区间）：
// 页＝min=max=N-1；篇＝[上一篇档, 本档-1]。官方门槛行在表里时以它为准（itembook.go
// bookGateCheck）；写了条件号但 condition.ini 里缺这一节（部署根 4,198 行）的，按这里
// 的档位规则兜底：
//
//	页   恒按序（与官方门槛窗口同口径；School / Force 这类非上限门槛不表达顺序）。
//	篇   须「上一篇档上限 <= 当前上限 < 本书上限」。上一篇档＝同目标非页书（篇 / 手卷）
//	     里上限更低的最高一档；没有更低的篇＝首档（入门篇），未学可直接用。
//
// 完全没写条件的书官方不限顺序，不套篇序（部署根非页书 1,400 余行：入门篇 826、
// 奇遇 / 活动手卷 / notfc 一类）——入门篇是首学书，未学必须能用。页例外：没写
// 条件的页也按序（用户口径）。
//
// 整本摇值书（概率表多行：基础武学 3~8 层、门派一内 11~36 层一类）没有固定档位，
// 不进档位序：只管新学（上限＝摇值），已学的目标再用不生效（沿用「已学的书再用
// 不动」；摇出更高才抬、摇低不扣件等于免费重摇，没有数据支撑——待裁决）。
//
// 招式 / 轻功的层数靠主修炼位（内修 / 丹药灌注，facultytarget.go）：页 / 篇只抬 View40 /
// View46 行的 MaxLevel，层数不动；书的上限夹到目标的可修炼满层（skillmax.go）。传承
// 心法（SkillScroll 的 AddLevel 直升层）未接：按 AddMaxLevel 抬上限。

import (
	"fmt"
	"math/rand"
	"path/filepath"
	"strconv"
	"strings"
	"sync"

	"github.com/lizhanyin/9yin-server-go/internal/fskit"
	"github.com/lizhanyin/9yin-server-go/internal/itemdata"
	"github.com/lizhanyin/9yin-server-go/internal/mpq/res"
)

// bookProductType 书类模板档在 path_config.xml 登记的 Type（SkillBook.xml：
// script ∈ SkillBook/SkillPage/SkillScroll/SkillBookTag/SuperBook）。
const bookProductType = "SkillBook"

// bookPageItemType 书页的物品类型：逐页 +1 的书页绝大多数 script=SkillPage；部署根
// 有 202 行 script 写成了 SkillBook（「断念（第六页）」「神闲气定9」「疯魔噬日6」一类，
// 编号与上限都接着前后的页），按物品类型一并算页。
const bookPageItemType = 2017

// bookQingGongItemType 轻功书的物品类型（27）：其中写了 SkillMaxLevel 的是页书——通天
// 步法 / 登萍渡水 / 八步登空 / 追云赶月 / 秘策·云行九霄各 01~05，上限 1~5；没写的是
// 一遍学会的轻功（轻烟身法一类，概率表 1=1）。
const bookQingGongItemType = 27

// bookRoll / bookRollInt 概率表摇值（测试缝）。
var (
	bookRoll    = rand.Float64
	bookRollInt = rand.Intn
)

// maxLevelRow skill_maxlevel.ini 的一行：概率 → 该书可提升到的等级（右侧逗号
// 列表；表头「左侧为概率，概率之和要为1，右边是对应概率的技能书可提升等级」）。
type maxLevelRow struct {
	weight float64
	levels []int
}

// bookTier 同目标的一本书在档位序里的位置。
type bookTier struct {
	cap  int  // 声明上限（SkillMaxLevel / AddMaxLevel / 概率表单行）
	page bool // 页族（SkillPage）：每页 +1、须按序
}

// bookOrder 书档位序数据面：同目标的书（页序 / 篇序兜底用）＋概率表。
type bookOrder struct {
	targets   map[string][]bookTier
	maxLevels map[string][]maxLevelRow
}

var (
	bookOrderMu      sync.Mutex
	bookOrderCatalog *itemdata.Catalog
	bookOrderRoots   string
	bookOrderCached  *bookOrder
)

// bookOrderOf 书档位序（进程级缓存；物品目录或数据根换了重建）。物品目录是 ini
// 回退来源（无模板行 / 静态包）时只有概率表，档位序按「没有同目标其它书」退化。
func (s *Server) bookOrderOf() *bookOrder {
	catalog := s.itemCatalogOf()
	roots := strings.Join(skillDataRoots(), "\x00")
	bookOrderMu.Lock()
	defer bookOrderMu.Unlock()
	if bookOrderCached != nil && bookOrderCatalog == catalog && bookOrderRoots == roots {
		return bookOrderCached
	}
	order := buildBookOrder(catalog)
	bookOrderCatalog, bookOrderRoots, bookOrderCached = catalog, roots, order
	return order
}

// resetBookOrder 清书档位序缓存（测试缝）。
func resetBookOrder() {
	bookOrderMu.Lock()
	bookOrderCatalog, bookOrderRoots, bookOrderCached = nil, "", nil
	bookOrderMu.Unlock()
}

// buildBookOrder 概率表（数据根 share/skill/skill_maxlevel.ini，缺缺席）＋同目标书
// 索引（书类模板档顺序扫一遍，每行一本；页只记是不是页，整本摇值书的上限未定、不进
// 档位）。
func buildBookOrder(catalog *itemdata.Catalog) *bookOrder {
	order := &bookOrder{targets: map[string][]bookTier{}, maxLevels: map[string][]maxLevelRow{}}
	for _, root := range skillDataRoots() {
		raw, err := res.ReadFile(filepath.Join(root, "share", "skill", "skill_maxlevel.ini"))
		if err != nil {
			continue
		}
		order.maxLevels = parseMaxLevels(raw)
		break
	}
	if catalog == nil {
		return order
	}
	catalog.EachByType(bookProductType, func(def *itemdata.Definition) {
		targets := def.LearnTargets()
		if len(targets) == 0 {
			return
		}
		cap := def.Int("SkillMaxLevel")
		if cap <= 0 {
			cap = def.Int("AddMaxLevel")
		}
		// 概率表单行单等级＝固定档（入门篇 1=4、进阶篇 1=5 一类）。
		if cap <= 0 {
			if rows := order.maxLevels[def.ID()]; len(rows) == 1 && len(rows[0].levels) == 1 {
				cap = rows[0].levels[0]
			}
		}
		if cap <= 0 {
			return
		}
		tier := bookTier{cap: cap, page: isSkillPageItem(def)}
		for _, target := range targets {
			order.targets[target] = append(order.targets[target], tier)
		}
	})
	return order
}

// parseMaxLevels skill_maxlevel.ini → 物品 ID → 概率表行（概率 / 等级解析不了或等级
// 非正的行不收）。
func parseMaxLevels(raw []byte) map[string][]maxLevelRow {
	table := map[string][]maxLevelRow{}
	_ = fskit.ParseItems(raw, func(section, key, value string) error {
		if section == "" {
			return nil
		}
		weight, err := strconv.ParseFloat(strings.TrimSpace(key), 64)
		if err != nil || weight < 0 {
			return nil
		}
		var levels []int
		for _, field := range strings.Split(value, ",") {
			field = strings.TrimSpace(field)
			if n, err := strconv.Atoi(field); err == nil && n > 0 {
				levels = append(levels, n)
			}
		}
		if len(levels) == 0 {
			return nil
		}
		table[section] = append(table[section], maxLevelRow{weight: weight, levels: levels})
		return nil
	})
	return table
}

// rollMaxLevel 概率表定上限：单行＝固定值；多行＝按概率摇一行。行内列了多个等级时
// 等概率取一个（表头没有给行内分布；全表 28,998 行里多等级行 32 行）。
func rollMaxLevel(rows []maxLevelRow) int {
	total := 0.0
	for _, row := range rows {
		total += row.weight
	}
	if len(rows) == 1 || total <= 0 {
		return rows[0].levels[bookRollInt(len(rows[0].levels))]
	}
	threshold := bookRoll() * total
	last := rows[0]
	for _, row := range rows {
		if row.weight <= 0 {
			continue
		}
		last = row
		if threshold -= row.weight; threshold < 0 {
			return row.levels[bookRollInt(len(row.levels))]
		}
	}
	// 浮点误差把阈值剩在最后一行之后：取最后一个有权重的行。
	return last.levels[bookRollInt(len(last.levels))]
}

// declaredCap 书行声明的生效上限（未夹目录满层；0＝声明不了）与它是不是整本摇值
// 书（rolled：上限按概率摇、没有固定档位）。
//
//	SkillMaxLevel → AddMaxLevel → skill_maxlevel.ini（单行固定档；多行 / 行内多等级摇）。
func (o *bookOrder) declaredCap(def *itemdata.Definition) (cap int, rolled bool) {
	if cap := def.Int("SkillMaxLevel"); cap > 0 {
		return cap, false
	}
	if cap := def.Int("AddMaxLevel"); cap > 0 {
		return cap, false
	}
	rows := o.maxLevels[def.ID()]
	if len(rows) == 0 {
		return 0, false
	}
	if len(rows) == 1 && len(rows[0].levels) == 1 {
		return rows[0].levels[0], false
	}
	return rollMaxLevel(rows), true
}

// isSkillPageItem 书是不是页族：物品类型是书页（bookPageItemType），逻辑类沿继承链属于
// SkillPage（类树在时；缺席按字面），或轻功页书（轻功书类型且写了 SkillMaxLevel）。
func isSkillPageItem(def *itemdata.Definition) bool {
	return def.ItemType() == bookPageItemType ||
		def.ItemType() == bookQingGongItemType && def.Int("SkillMaxLevel") > 0 ||
		classIsA(def.Script(), "SkillPage", func(s string) bool { return strings.EqualFold(s, "SkillPage") })
}

// reject 页序 / 篇序不成立的原因（空串＝成立）：这本书（声明上限 declared、夹目录满层后
// cap）用在当前上限 current（未学 0）的目标上。
//
//	cap <= current   无生效目标（不抬上限）。
//	页               declared == current+1：按页号判（未学只认第 1 页，已学恰好下一页，恒判）；
//	                 篇抬过上限也照接（篇 5 → 第 6 页 → 6，第 7 页要等上限 6）。页号超出可修炼
//	                 满层的（金蝉脱壳 05 / 06、浮香暗度第九~十二页一类 5 个目标）不拿夹后的
//	                 上限判：满层前一格时它恰好等于「当前 + 1」，会冒充缺的那一页被用掉。
//	非页、tiered     须先到上一篇档（floor）——只给「写了条件号但条件表缺节」的书
//	                 （itembook.go bookTiered）。
//	其余非页         官方门槛行已判过（以它为准），或官方没写条件（不限顺序）。
//
// 页与篇互不垫档：页只看当前上限，篇只看同目标非页书的档位——两种混用时谁先谁后
// 都成立，只要上限是逐级上去的。
func (o *bookOrder) reject(target string, page, tiered bool, declared, cap, current int) string {
	switch {
	case cap <= current:
		return fmt.Sprintf("无生效目标：书上限 %d 不高于当前上限 %d", cap, current)
	case page && declared != current+1:
		return fmt.Sprintf("页不按序：第 %d 页、当前上限 %d（页只能用在恰好下一页）", declared, current)
	case !page && tiered:
		if floor := o.floor(target, declared); floor > current {
			return fmt.Sprintf("篇不按序：须先到上一篇档上限 %d，当前上限 %d", floor, current)
		}
	}
	return ""
}

// allows 页序 / 篇序判定（reject 的布尔形）。
func (o *bookOrder) allows(target string, page, tiered bool, declared, cap, current int) bool {
	return o.reject(target, page, tiered, declared, cap, current) == ""
}

// floor 篇序的下限：用上限 cap 的非页书之前须先到的档位＝同目标非页书里上限更低的
// 最高一档；没有更低的篇＝首档（入门篇），下限 0。
//
// 不拿下面的页当档位：入门篇与逐页并存（内功「入门篇 9」下有「入门第 1~9篇」、武学
// 「入门篇」是第 1~4 页的合成品），官方给入门篇不配门槛、未学可直接用——部署根首档篇
// 406 行如此。混元功 5th（40，须先到 36）这类靠官方门槛行表达，缺行时按首档放行。
func (o *bookOrder) floor(target string, cap int) int {
	highest := 0
	for _, tier := range o.targets[target] {
		if !tier.page && tier.cap < cap && tier.cap > highest {
			highest = tier.cap
		}
	}
	return highest
}
