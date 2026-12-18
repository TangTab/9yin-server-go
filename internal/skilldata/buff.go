package skilldata

// buff.go buff 定义的只读联查（Buff_New/<逻辑类>.xml → buff_static.xml →
// Buff_VarProp/Buffer.xml），与技能同模型：对象行（ID=ConfigID）→ 静态包行
// （ID=StaticData，Min/MaxVarPropNo 选逐级行）→ 逐级行。
//
// 关键列（官方 SKILL常用函数.txt / BUFF常用函数.txt 的说明）：
//
//	Category        类别（m169 buff 加删帧的末位 int）
//	EffectType      0 瞬时 / 1 X 秒内有效 / 2 X 秒内 Y 次事件有效 / 3 X 秒内每 Y 秒触发
//	LifeTimeType    0 只计在线时间 / 1 计全部时间（含下线）
//	LifeTime        生命期毫秒（逐级行；0 = 持久）
//	EffectTimer     计时间隔或计次次数（毫秒）
//	EffectRatio     每次触发成功率（百分比）
//	LuaScript       buff 钩子脚本（buffer_active/deactive/timer/break）

import (
	"fmt"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/lizhanyin/9yin-server-go/internal/mpq/res"
)

// 产物文件名（相对 ini/Skill）。
const (
	fileBuffStatic = "buff_static.xml"
	dirBuffNew     = "Buff_New"
	fileBuffVar    = "Buff_VarProp/Buffer.xml"
)

// BuffDefinition 一份 buff 定义：对象行 + 静态包行 + 逐级行。
type BuffDefinition struct {
	ID         string // ConfigID
	Script     string // 逻辑类（现均为 Buffer）
	StaticData int
	Level      int

	Category         int    // 静态包 Category
	EffectType       int    // 作用类型
	LifeTimeType     int    // 生命期类型
	Visible          bool   // 客户端可见
	IsDamage         bool   // 效果显示为伤害
	Immunity         int    // 免疫类别
	CantCustomRemove bool   // 不可由脚本移除
	OffLineClear     bool   // 下线清除
	DeadClear        bool   // 死亡清除
	EndFightClear    bool   // 脱战清除
	LeaveSceneClear  bool   // 离场清除
	EventProcess     int    // 事件包 ID
	LuaScript        string // 钩子脚本路径

	LifeTimeMS    int // 生命期（毫秒，0 = 持久）
	EffectTimerMS int // 触发间隔/次数
	EffectRatio   int // 成功率（百分比）
	OverlayCount  int // 叠加上限
	HitCount      int
	EffectRange   int
	// CCQGP 每拍持续修改的轻功点（逐级行；官方 Buffer 对象的「持续修改轻功点」）：
	// 轻功状态 buff 在身时每 EffectTimer 按它扣（负）／回（正）轻功值——神行
	// buf_qg_fast L1 是 −7 / 1000ms，轻身 buf_qg_light 是 −10。0＝不碰轻功值。
	CCQGP float64
	// CCMP 每拍增减的内力（逐级行；EffectType=3 时每 EffectTimer 一次），正回负扣：
	// CCMPType=0 定点（buff_yaopinmp0001「每2秒回复内力3」）、1 当前内力的百分比
	// （buff_tg05_085「损失90%当前内力」）、2 内力上限的百分比（三环套月 buf_CS_wd_tjj03
	// L1 是 3 / 1000ms：队伍.pcapng 3037.361 起每秒 +⌊331×3%⌋＝9）。0＝不碰内力。
	// 类型列在静态包行，数值在逐级行。
	CCMP     float64
	CCMPType int
	// CCHP 每拍增减的气血（逐级行；EffectType=3 时每 EffectTimer 一次），正回负扣——
	// 周期回血（上清无极功 buf_ng_wd_003_1 金丹渡劫 L1 是 5 / 1000ms，6 秒回 30% 上限）
	// 与持续伤害都在这一列。CCHPType 的三个取值同 CCMPType（0 定点 / 1 当前值的百分比 /
	// 2 上限的百分比）。0＝不碰气血。
	CCHP     float64
	CCHPType int
}

type buffKey struct {
	id    string
	level int
}

type buffEntry struct {
	def BuffDefinition
	err error
}

// Buff 按 ConfigID + 等级取 buff 定义（等级 <1 按 1）。结果含错误一并缓存。
func (c *Catalog) Buff(id string, level int) (BuffDefinition, error) {
	if level < 1 {
		level = 1
	}
	key := buffKey{id, level}
	c.buffsMu.Lock()
	entry, cached := c.buffs[key]
	c.buffsMu.Unlock()
	if cached {
		return entry.def, entry.err
	}
	def, err := c.compileBuff(id, level)
	entry = buffEntry{def, err}
	c.buffsMu.Lock()
	if _, raced := c.buffs[key]; !raced {
		c.buffs[key] = entry
	} else {
		entry = c.buffs[key]
	}
	c.buffsMu.Unlock()
	return entry.def, entry.err
}

// BuffExists buff ConfigID 是否在对象行里（技能的 buf_<技能> 关联 buff 判定）。
func (c *Catalog) BuffExists(id string) bool {
	_, err := c.Buff(id, 1)
	return err == nil
}

// BuffTopLevel buff 的逐级行一共几档：行上写了 Level 的取最大的，没写的按行数（等级 k 对第 k 行）；
// 没有逐级行的 0。挂状态的层别超出去——超了 Buff 回落第一档，属性包按（buff, 层）取不到等级层那一份
// （buffdata.Packs），状态只剩图标。
func (c *Catalog) BuffTopLevel(id string) int {
	c.buffsMu.Lock()
	if c.buffTop == nil {
		c.buffTop = map[string]int{}
	}
	top, cached := c.buffTop[id]
	c.buffsMu.Unlock()
	if cached {
		return top
	}
	if def, err := c.Buff(id, 1); err == nil {
		if static, ok := c.table(fileBuffStatic).lookup(strconv.Itoa(def.StaticData)); ok {
			minNo, maxNo := static.int("MinVarPropNo", 0), static.int("MaxVarPropNo", 0)
			numbered, count := 0, 0
			for no := minNo; no <= maxNo && no < minNo+varPropSpanLimit; no++ {
				varRow, ok := c.table(fileBuffVar).lookup(strconv.Itoa(no))
				if !ok {
					continue
				}
				count++
				if varRow.has("Level") {
					numbered++
					top = max(top, varRow.int("Level", 1))
				}
			}
			if numbered == 0 {
				top = count
			}
		}
	}
	c.buffsMu.Lock()
	c.buffTop[id] = top
	c.buffsMu.Unlock()
	return top
}

// BuffIDsWithPrefix Buff_New 对象行里 ID 以 prefix 开头的 buff ConfigID（字典序）。
// 「架招 buff 的族内后续 buff」按它找（fssoloworld/stance.go）。整个对象行表的 ID 索引
// 每份目录只建一次。
func (c *Catalog) BuffIDsWithPrefix(prefix string) []string {
	c.buffIndexOnce.Do(func() {
		seen := map[string]bool{}
		entries, err := res.ReadDir(filepath.Join(c.dir, filepath.FromSlash(dirBuffNew)))
		if err != nil {
			return
		}
		for _, entry := range entries {
			for _, id := range c.table(dirBuffNew + "/" + entry.Name()).ids() {
				if !seen[id] {
					seen[id] = true
					c.buffIDs = append(c.buffIDs, id)
				}
			}
		}
		sort.Strings(c.buffIDs)
	})
	start := sort.SearchStrings(c.buffIDs, prefix)
	end := start
	for end < len(c.buffIDs) && strings.HasPrefix(c.buffIDs[end], prefix) {
		end++
	}
	return c.buffIDs[start:end]
}

// compileBuff 对象行 → 静态包行 → 逐级行。
func (c *Catalog) compileBuff(id string, level int) (def BuffDefinition, err error) {
	var object row
	// Buff_New 按逻辑类分档（现只有 Buffer 一类；缺省行归 Unknown）。
	entries, derr := res.ReadDir(filepath.Join(c.dir, filepath.FromSlash(dirBuffNew)))
	if derr == nil {
		for _, entry := range entries {
			if candidate, ok := c.table(dirBuffNew + "/" + entry.Name()).lookup(id); ok {
				object = candidate
				def.Script = strings.TrimSuffix(entry.Name(), filepath.Ext(entry.Name()))
				break
			}
		}
	}
	if object == nil {
		return def, fmt.Errorf("%w: buff %s", ErrNotFound, id)
	}
	def.ID, def.Level = id, level
	def.StaticData = object.int("StaticData", 0)
	if def.StaticData == 0 {
		return def, fmt.Errorf("skilldata: buff %s 缺 StaticData", id)
	}
	static, ok := c.table(fileBuffStatic).lookup(strconv.Itoa(def.StaticData))
	if !ok {
		return def, fmt.Errorf("skilldata: buff %s 的静态包行 %d 缺失: %w", id, def.StaticData, ErrNotFound)
	}
	def.Category = static.int("Category", 0)
	def.EffectType = static.int("EffectType", 0)
	def.LifeTimeType = static.int("LifeTimeType", 0)
	def.Visible = static.flag("Visible")
	def.IsDamage = static.flag("IsDamage")
	def.Immunity = static.int("Immunity", 0)
	def.CantCustomRemove = static.flag("CantCustomRemove")
	def.OffLineClear = static.flag("OffLineClear")
	def.DeadClear = static.flag("DeadClear")
	def.EndFightClear = static.flag("EndFightClear")
	def.LeaveSceneClear = static.flag("LeaveSceneClear")
	def.EventProcess = static.int("EventProcess", 0)
	def.LuaScript = static.text("LuaScript")
	def.CCMPType = static.int("CCMPType", 0)
	def.CCHPType = static.int("CCHPType", 0)

	// 逐级行：静态行 Min..MaxVarPropNo 内取 Level 相符者。
	if varPropNo, _, ok := pickVarProp(c.table(fileBuffVar),
		static.int("MinVarPropNo", 0), static.int("MaxVarPropNo", 0), level); ok {
		properties, _ := c.table(fileBuffVar).lookup(varPropNo)
		def.LifeTimeMS = properties.int("LifeTime", 0)
		def.EffectTimerMS = properties.int("EffectTimer", 0)
		def.EffectRatio = properties.int("EffectRatio", 100)
		def.OverlayCount = properties.int("OverlayCount", 0)
		def.HitCount = properties.int("HitCount", 0)
		def.EffectRange = properties.int("EffectRange", 0)
		def.CCQGP = properties.float("CCQGP", 0)
		def.CCMP = properties.float("CCMP", 0)
		def.CCHP = properties.float("CCHP", 0)
		// 事件包逐级行才带（真实树 Buff_VarProp 20,186 行、buff_static 全表
		// 0 行），静态行的值作回落。
		def.EventProcess = properties.int("EventProcess", def.EventProcess)
	}
	// 对象行自带的值优先（buf_Relive_2 等把生命期直接写在对象行）。
	if life := object.int("LifeTime", 0); life > 0 {
		def.LifeTimeMS = life
	}
	if timer := object.int("EffectTimer", 0); timer > 0 {
		def.EffectTimerMS = timer
	}
	if ratio := object.int("EffectRatio", 0); ratio > 0 {
		def.EffectRatio = ratio
	}
	return def, nil
}
